package loadorder

import (
	"slices"
	"sync"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
)

// FillRecords gives each of the definitions the records of its block, with those of the copies that
// are joined to it after, by walking the files they are in, each once. The files walked last are
// kept until it is asked for others.
func (l *LoadOrder) FillRecords(definitions []Definition) {
	var paths []string
	for position := range definitions {
		for _, current := range definitions[position].listTaken() {
			paths = append(paths, current.Site.Path)
		}
	}

	walked := l.walkFiles(paths)
	for position := range definitions {
		definition := &definitions[position]
		definition.Records = nil
		for _, current := range definition.listTaken() {
			definition.Records = append(definition.Records, walked[current.Site.Path].findRecords(current)...)
		}
	}
}

// walkedFiles are the files a load order walked last, by path.
type walkedFiles struct {
	mu     sync.Mutex
	byPath map[string]*walkedFile
}

// filter returns those of the files whose paths fit.
func (w *walkedFiles) filter(fits func(filePath string) bool) *walkedFiles {
	w.mu.Lock()
	defer w.mu.Unlock()

	filtered := &walkedFiles{byPath: map[string]*walkedFile{}}
	for filePath, walked := range w.byPath {
		if fits(filePath) {
			filtered.byPath[filePath] = walked
		}
	}

	return filtered
}

// A walkedFile is a file's document with the record of each definition in it, by the position of
// the occurrence that defines it.
type walkedFile struct {
	document    *document.Document
	definitions map[int32]*document.Record
}

// walkFiles returns the files at the given paths walked, with those it walked last time as they
// are, and keeps them for the next.
func (l *LoadOrder) walkFiles(paths []string) map[string]*walkedFile {
	l.walked.mu.Lock()
	defer l.walked.mu.Unlock()

	slices.Sort(paths)
	paths = slices.Compact(paths)
	walked := make([]*walkedFile, len(paths))
	files.Each(len(paths), func(_, position int) {
		walked[position] = l.walked.byPath[paths[position]]
		if walked[position] == nil {
			walked[position] = l.walkFile(paths[position])
		}
	})

	byPath := make(map[string]*walkedFile, len(paths))
	for position, walkedPath := range paths {
		byPath[walkedPath] = walked[position]
	}

	l.walked.byPath = byPath

	return byPath
}

// findWalked returns the file at a path walked, as it is where it was one of those walked last.
func (l *LoadOrder) findWalked(filePath string) *walkedFile {
	l.walked.mu.Lock()
	walked, ok := l.walked.byPath[filePath]
	l.walked.mu.Unlock()
	if ok {
		return walked
	}

	return l.walkFile(filePath)
}

// walkFile returns the file at a path walked, an open file's document as it is, and one with no
// record where it cannot be read.
func (l *LoadOrder) walkFile(filePath string) *walkedFile {
	walked := &walkedFile{document: l.Documents[files.FoldPath(filePath)], definitions: map[int32]*document.Record{}}
	if walked.document == nil {
		walked.document = &document.Document{}
		position, ok := l.Mounts.FindFile(filePath)
		text, err := files.ReadText(filePath)
		if !ok || err != nil {
			return walked
		}

		walked.document = document.Walk(l.Schema, l.Mounts.Files[position], text)
	}

	var add func(records []document.Record)
	add = func(records []document.Record) {
		for position := range records {
			record := &records[position]
			if record.Reference != nil && record.Reference.Role == document.RoleDefines {
				walked.definitions[record.Reference.Position] = record
			}

			add(record.Records)
		}
	}
	add(walked.document.Records)

	return walked
}

// findRecords returns the records of a copy's block. A file that is one definition is its own
// block, and is defined at its start.
func (w *walkedFile) findRecords(current Copy) []document.Record {
	if record, ok := w.definitions[current.Position]; ok {
		return record.Records
	}

	if current.Site.Range == jomini.ToLineRange(1) {
		return w.document.Records
	}

	return nil
}
