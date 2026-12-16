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
// that changed after they were made may be missed, and is for Rescan.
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

	scanned := scanFiles(gameSchema, list, cached, options.Progress)
	isCached := func(file scannedFile, kept File) bool { return file.index == cached && file.file.File == kept.File }
	if slices.EqualFunc(scanned, cached.Files, isCached) {
		cached.Root = mounts.Roots[root]

		// gob leaves room for more at a list's end, which an index never fills.
		cached.Occurrences = slices.Clone(cached.Occurrences)
		cached.sortOccurrences()

		return cached
	}

	// The index is whole where its cache cannot be written. The next scan walks the files again.
	index := joinFiles(mounts.Roots[root], scanned)
	_ = files.WriteGob(cachePath, index)

	return index
}

// Rescan returns the index of the same root after changes on disk: the files at and below each
// path that changed are read again, and the rest are taken as they are. A file whose content is
// what it was is not walked again. It reads localization in every language, and writes no cache,
// which the next scan does.
func (i *Index) Rescan(gameSchema *schema.Schema, changes []files.FileChange) *Index {
	changed := map[string]bool{}
	var list []files.File
	for _, fileChange := range changes {
		if files.IsWithin(i.Root.Folder, fileChange.Path) {
			changed[files.FoldPath(fileChange.Path)] = true
			list = append(list, listFilesAt(i.Root, fileChange.Path)...)
		}
	}

	slices.SortFunc(list, func(file, other files.File) int { return strings.Compare(file.RelativePath, other.RelativePath) })
	list = slices.Compact(list)

	scanned := scanFiles(gameSchema, list, i, nil)
	for _, file := range i.Files {
		if !isBelowAny(changed, file.FoldedPath) {
			scanned = append(scanned, scannedFile{index: i, file: file})
		}
	}

	return joinFiles(i.Root, scanned)
}

// A scannedFile is a file with the index its occurrences are in.
type scannedFile struct {
	index *Index
	file  File
}

// scanFiles takes each file's occurrences from the cached index where that has the file as it is
// now, and by a walk where it does not.
func scanFiles(gameSchema *schema.Schema, list []files.File, cached *Index, progress func(done, total int)) []scannedFile {
	scanned := make([]scannedFile, len(list))
	var done atomic.Int64
	files.Each(len(list), func(_, position int) {
		scanned[position] = scanFile(gameSchema, list[position], cached)
		if progress != nil {
			progress(int(done.Add(1)), len(list))
		}
	})

	return scanned
}

func scanFile(gameSchema *schema.Schema, file files.File, cached *Index) scannedFile {
	// A file no walk listed has no time, and one that could not be read has no hash. Both are read.
	kept, isKept := cached.FindFile(file.RelativePath)
	if isKept && kept.Hash != "" && file.ChangedAt != 0 && kept.ChangedAt == file.ChangedAt && kept.Size == file.Size {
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

	// The walk's records go with the document, and its texts are copied, so that nothing of the
	// file's text stays in memory.
	walked := document.Walk(gameSchema, file, text)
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
func joinFiles(root files.Root, scanned []scannedFile) *Index {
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

	joined.sortOccurrences()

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

// listFilesAt returns the files on disk at and below a path of a root that a scan reads.
func listFilesAt(root files.Root, changedPath string) []files.File {
	paths := []string{changedPath}
	if files.IsFolder(changedPath) {
		// A folder that went since it changed has no files.
		walked, _ := files.Walk(files.Root{Folder: changedPath})
		paths = nil
		for _, file := range walked {
			paths = append(paths, file.Path)
		}
	}

	var list []files.File
	for _, filePath := range paths {
		if file, ok := files.ToFile(root, filePath); ok && files.IsFile(filePath) && IsScanned(file, nil) {
			list = append(list, file)
		}
	}

	return list
}

// isBelowAny reports whether a folded path is one of the given ones, or is below one.
func isBelowAny(foldedPaths map[string]bool, foldedPath string) bool {
	for !foldedPaths[foldedPath] {
		above := path.Dir(foldedPath)
		if above == foldedPath {
			return false
		}

		foldedPath = above
	}

	return true
}
