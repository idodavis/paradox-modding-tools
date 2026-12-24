package loadorder

import (
	"maps"
	"slices"
	"sync"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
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
			record, _ := walked[current.Site.Path].FindDefinition(current.Occurrence)
			definition.Records = append(definition.Records, record.Records...)
		}
	}
}

// ListDefiningRecords returns the record of the statement each occurrence defines, in their order,
// by walking the files they are in, each once. A file that is one definition gives a record of the
// whole file. One its file no longer has gets the zero Record. The files walked are kept as
// FillRecords keeps them.
func (l *LoadOrder) ListDefiningRecords(defining []document.Occurrence) []document.Record {
	var paths []string
	for _, occurrence := range defining {
		paths = append(paths, occurrence.Site.Path)
	}

	walked := l.walkFiles(paths)
	records := make([]document.Record, len(defining))
	for position, occurrence := range defining {
		records[position], _ = walked[occurrence.Site.Path].FindDefinition(occurrence)
	}

	return records
}

// FindRecord returns the record of the copy the game uses of a key, and false where it uses none.
// askedFrom is as Lookup takes it.
func (l *LoadOrder) FindRecord(database, key, askedFrom string) (document.Record, bool) {
	taken, ok := l.findTaken(database, key, askedFrom)
	if !ok {
		return document.Record{}, false
	}

	return l.FindDocument(taken.Site.Path).FindDefinition(taken.Occurrence)
}

// findTaken returns the copy the game uses of a key, the first of those it joins.
func (l *LoadOrder) findTaken(database, key, askedFrom string) (Copy, bool) {
	definition, ok := l.findDefinition(database, key, askedFrom)
	if !ok || len(definition.Copies) == 0 || !definition.Copies[0].isTaken {
		return Copy{}, false
	}

	return definition.Copies[0], true
}

// walkedFiles are the documents of the files a load order walked last, by path: those of the last
// definitions it was asked to fill, and each it was asked for by itself since.
type walkedFiles struct {
	mu     sync.Mutex
	byPath map[string]*document.Document
}

// filter returns those of the files whose paths fit.
func (w *walkedFiles) filter(fits func(filePath string) bool) *walkedFiles {
	w.mu.Lock()
	defer w.mu.Unlock()

	filtered := &walkedFiles{byPath: map[string]*document.Document{}}
	for filePath, walked := range w.byPath {
		if fits(filePath) {
			filtered.byPath[filePath] = walked
		}
	}

	return filtered
}

// walkFiles returns the documents of the files at the given paths, with those it walked last time
// as they are, and keeps them for the next.
func (l *LoadOrder) walkFiles(paths []string) map[string]*document.Document {
	l.walked.mu.Lock()
	defer l.walked.mu.Unlock()

	slices.Sort(paths)
	paths = slices.Compact(paths)
	walked := make([]*document.Document, len(paths))
	files.Each(len(paths), func(_, position int) {
		walked[position] = l.walked.byPath[paths[position]]
		if walked[position] == nil {
			walked[position] = l.walkFile(paths[position])
		}
	})

	byPath := make(map[string]*document.Document, len(paths))
	for position, walkedPath := range paths {
		byPath[walkedPath] = walked[position]
	}

	// FindDocument adds to those that are kept while the caller reads these.
	l.walked.byPath = maps.Clone(byPath)

	return byPath
}

// FindDocument returns the document of the file at a path, an open file's as it is typed, and an
// empty one where no file can be read there. It is kept beside those walked last.
func (l *LoadOrder) FindDocument(filePath string) *document.Document {
	l.walked.mu.Lock()
	defer l.walked.mu.Unlock()

	walked, ok := l.walked.byPath[filePath]
	if !ok {
		walked = l.walkFile(filePath)
		l.walked.byPath[filePath] = walked
	}

	return walked
}

func (l *LoadOrder) walkFile(filePath string) *document.Document {
	if open, ok := l.Documents[files.FoldPath(filePath)]; ok {
		return open
	}

	position, ok := l.Mounts.FindFile(filePath)
	text, err := files.ReadText(filePath)
	if !ok || err != nil {
		return &document.Document{}
	}

	return document.Walk(l.Schema, l.Mounts.Files[position], text)
}
