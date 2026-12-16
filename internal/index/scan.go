package index

import (
	"path"
	"slices"
	"strings"
	"sync/atomic"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/schema"
)

// ScanOptions say what a scan reads and where it keeps it.
type ScanOptions struct {
	// Languages are the languages whose localization files are read, and none for every one.
	Languages []loc.Language

	// CacheFolder is the folder the index's cache is kept in.
	CacheFolder string

	// Progress is called after each file with how many are done, from several goroutines at once.
	// It may be nil.
	Progress func(done, total int)
}

// Scan returns the index of the root at a position among the mounts' roots, by one game version's
// schema. It reads only the files whose size or time of change is not what the root's cache has,
// and walks those whose content is not either. The size and the time are the mounts', so a file
// that changed after they were made may be missed, and is for ScanFiles.
func Scan(gameSchema *schema.Schema, mounts *files.Mounts, root int, options ScanOptions) *Index {
	list := slices.DeleteFunc(mounts.ListRootFiles(root), func(file files.File) bool {
		return !IsScanned(file, options.Languages)
	})

	// A cache is of one root by one schema, so what either changes has another cache.
	folder := mounts.Roots[root].Folder
	cachePath := files.Join(options.CacheFolder, "index-"+jomini.HashText(gameSchema.Hash+folder)+".gob")
	cached := &Index{}
	if files.ReadGob(cachePath, cached) != nil {
		cached = &Index{}
	}

	scanned := make([]scannedFile, len(list))
	var done atomic.Int64
	files.Each(len(list), func(_, position int) {
		scanned[position] = scanFile(gameSchema, list[position], cached)
		if options.Progress != nil {
			options.Progress(int(done.Add(1)), len(list))
		}
	})

	isCached := func(file scannedFile, kept File) bool { return file.index == cached && file.file.File == kept.File }
	if slices.EqualFunc(scanned, cached.Files, isCached) {
		cached.Root = mounts.Roots[root]

		// gob leaves room for more at a list's end, which an index never fills.
		cached.Occurrences = slices.Clone(cached.Occurrences)
		cached.sortOccurrences(gameSchema)

		return cached
	}

	// The index is whole where its cache cannot be written. The next scan walks the files again.
	index := joinFiles(gameSchema, mounts.Roots[root], scanned)
	_ = files.WriteGob(cachePath, index)

	return index
}

// ScanFiles returns the index of the given files of a root alone, as those that changed since the
// root was scanned. A file that is open has its document in documents, by its folded path, and any
// other is read and walked. It takes localization in every language, and neither reads nor writes
// a cache.
func ScanFiles(
	gameSchema *schema.Schema, root files.Root, list []files.File, documents map[string]*document.Document,
) *Index {
	scanned := make([]scannedFile, len(list))
	files.Each(len(list), func(_, position int) {
		file := list[position]
		if open, ok := documents[file.FoldedPath]; ok {
			scanned[position] = keepDocument(file, open)
		} else {
			scanned[position] = scanFile(gameSchema, file, &Index{})
		}
	})

	return joinFiles(gameSchema, root, scanned)
}

// A scannedFile is a file with the index its occurrences are in.
type scannedFile struct {
	index *Index
	file  File
}

// scanFile takes a file's occurrences from the cached index where that has the file as it is now,
// and by a walk where it does not.
func scanFile(gameSchema *schema.Schema, file files.File, cached *Index) scannedFile {
	// One that could not be read has no hash, and is read again.
	kept, isKept := cached.FindFile(file.RelativePath)
	if isKept && kept.Hash != "" && kept.ChangedAt == file.ChangedAt && kept.Size == file.Size {
		file.Hash = kept.Hash
		kept.File = file

		return scannedFile{index: cached, file: kept}
	}

	text, err := files.ReadText(file.Path)
	file.Hash = text.ContentHash
	if isKept && kept.Hash == file.Hash {
		kept.File = file

		return scannedFile{index: cached, file: kept}
	}

	if err != nil {
		return scannedFile{index: newIndex(files.Root{}), file: File{File: file}}
	}

	return keepDocument(file, document.Walk(gameSchema, file, text))
}

// keepDocument returns what an index keeps of a file's document. Its records are left out and its
// texts are copied, so that nothing of the file's text stays in memory.
func keepDocument(file files.File, walked *document.Document) scannedFile {
	file.Hash = walked.Text.ContentHash
	own := newIndex(files.Root{})
	for _, occurrence := range walked.Occurrences {
		own.keepOccurrence(occurrence)
	}

	for position, text := range own.Texts {
		own.Texts[position] = strings.Clone(text)
	}

	own.textPositions = nil

	return scannedFile{index: own, file: File{
		File: file, Findings: walked.Findings, Language: walked.Language, UnknownCounts: walked.CountUnknown(),
		End: int32(len(own.Occurrences)),
	}}
}

// joinFiles returns the index of a root that has the given files, each with its occurrences.
func joinFiles(gameSchema *schema.Schema, root files.Root, scanned []scannedFile) *Index {
	slices.SortFunc(scanned, func(file, other scannedFile) int {
		return strings.Compare(file.file.RelativePath, other.file.RelativePath)
	})

	joined := newIndex(root)

	// textPositions holds, for each index, where each of its texts is in the joined index's. It is
	// 0 for one not joined yet, and for "", which is first in both.
	textPositions := map[*Index][]uint32{}
	for _, next := range scanned {
		positions, ok := textPositions[next.index]
		if !ok {
			positions = make([]uint32, len(next.index.Texts))
			textPositions[next.index] = positions
		}

		file := next.file
		file.Start = int32(len(joined.Occurrences))
		for _, kept := range next.index.Occurrences[next.file.Start:next.file.End] {
			for position, text := range kept.Texts {
				if positions[text] == 0 {
					positions[text] = joined.intern(next.index.Texts[text])
				}

				kept.Texts[position] = positions[text]
			}

			joined.Occurrences = append(joined.Occurrences, kept)
		}

		file.End = int32(len(joined.Occurrences))
		joined.Files = append(joined.Files, file)
	}

	joined.sortOccurrences(gameSchema)

	return joined
}

// IsScanned reports whether a scan in the given languages reads a file: one of script, a table, or
// a localization file in one of the languages, or in any where none is given. A localization file
// whose path names no language is read with any.
func IsScanned(file files.File, languages []loc.Language) bool {
	switch file.Format {
	case files.FormatLocalization:
		language, ok := loc.ResolveLanguage("", file.RelativePath)

		return !ok || len(languages) == 0 || slices.Contains(languages, language)
	case files.FormatText:
		// The walk finds a localization file that stands in a misspelled folder.
		return strings.EqualFold(path.Ext(file.RelativePath), ".yml")
	}

	return file.Format.IsScript() || file.Format == files.FormatTable
}
