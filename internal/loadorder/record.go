package loadorder

import (
	"maps"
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
			record, _ := walked[current.Site.Path].findRecord(current.Occurrence)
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
		records[position], _ = walked[occurrence.Site.Path].findRecord(occurrence)
	}

	return records
}

// FindDocument returns the document of the file at a path, an open file's as it is typed, and an
// empty one where no file can be read there.
func (l *LoadOrder) FindDocument(filePath string) *document.Document {
	return l.findWalked(filePath).document
}

// FindDocuments returns the document of the file at each of the given paths, by path, each as
// FindDocument gives it. They are kept in place of the files walked last.
func (l *LoadOrder) FindDocuments(paths []string) map[string]*document.Document {
	documents := map[string]*document.Document{}
	for filePath, walked := range l.walkFiles(paths) {
		documents[filePath] = walked.document
	}

	return documents
}

// FindRecord returns the record of the copy the game uses of a key, and false where it uses none.
// askedFrom is as Lookup takes it.
func (l *LoadOrder) FindRecord(database, key, askedFrom string) (document.Record, bool) {
	taken, ok := l.findTaken(database, key, askedFrom)
	if !ok {
		return document.Record{}, false
	}

	return l.findWalked(taken.Site.Path).findRecord(taken.Occurrence)
}

// findTaken returns the copy the game uses of a key, the first of those it joins.
func (l *LoadOrder) findTaken(database, key, askedFrom string) (Copy, bool) {
	definition, ok := l.findDefinition(database, key, askedFrom)
	if !ok || len(definition.Copies) == 0 || !definition.Copies[0].isTaken {
		return Copy{}, false
	}

	return definition.Copies[0], true
}

// walkedFiles are the files a load order walked last, by path: those of the last definitions it was
// asked to fill, and each it was asked for by itself since.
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

	// findWalked adds to those that are kept while the caller reads these.
	l.walked.byPath = maps.Clone(byPath)

	return byPath
}

// findWalked returns the file at a path walked, and keeps it beside those walked last.
func (l *LoadOrder) findWalked(filePath string) *walkedFile {
	l.walked.mu.Lock()
	defer l.walked.mu.Unlock()

	walked, ok := l.walked.byPath[filePath]
	if !ok {
		walked = l.walkFile(filePath)
		l.walked.byPath[filePath] = walked
	}

	return walked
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

// findRecord returns the record of the statement an occurrence of the file defines, and false
// where the file's text has none by now. A file that is one definition is defined at its start,
// and its record is the whole file's, which holds the file's records.
func (w *walkedFile) findRecord(defining document.Occurrence) (document.Record, bool) {
	if record, ok := w.definitions[defining.Position]; ok {
		return *record, true
	}

	if defining.Site.Range != jomini.ToLineRange(1) {
		return document.Record{}, false
	}

	text := w.document.Text.Text
	whole := jomini.ToRange(text, w.document.SplitLines(), jomini.Span{End: len(text)})

	return document.Record{
		Reference: &defining, Site: document.Site{Path: defining.Site.Path, Range: whole},
		Records: w.document.Records,
	}, true
}

// findStatement returns the statement of the definition that an occurrence of the file defines,
// and false where the file's text has none by now.
func (w *walkedFile) findStatement(defining document.Occurrence) (int32, bool) {
	record, ok := w.definitions[defining.Position]
	if !ok || w.document.Tree == nil {
		return 0, false
	}

	return w.document.Tree.LookupStatementAt(record.Site.Range)
}
