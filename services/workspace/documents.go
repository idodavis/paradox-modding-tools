package workspace

import (
	"container/list"
	"fmt"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/engine/loc"
	"paradox-modding-tools/internal/files"
)

const maxDocumentBytes = 24 << 20

type cachedDocument struct {
	key      string
	document lang.Document
	bytes    int
}

// documentCache is an LRU cache of parsed Documents bounded by total estimated byte footprint.
type documentCache struct {
	mu       sync.Mutex
	maxBytes int
	used     int
	order    *list.List
	entries  map[string]*list.Element
}

func newDocumentCache(maxBytes int) *documentCache {
	return &documentCache{
		maxBytes: maxBytes,
		order:    list.New(),
		entries:  make(map[string]*list.Element),
	}
}

func estimateDocumentBytes(doc lang.Document) int {
	total := 64
	if doc.Tree != nil {
		total += len(doc.Tree.Src) + len(doc.Tree.Statements)*28
	}

	if doc.Entries != nil {
		total += len(doc.Entries.Entries) * 64
	}

	total += (len(doc.Records) + len(doc.EntryRecords)) * 48

	return max(total, 1)
}

func (c *documentCache) get(key string) (lang.Document, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	elem, ok := c.entries[key]
	if !ok {
		return lang.Document{}, false
	}

	c.order.MoveToBack(elem)

	return elem.Value.(*cachedDocument).document, true
}

func (c *documentCache) put(key string, doc lang.Document) {
	size := estimateDocumentBytes(doc)
	c.mu.Lock()
	defer c.mu.Unlock()

	if existing, ok := c.entries[key]; ok {
		c.removeElement(existing)
	}

	if size > c.maxBytes {
		return
	}

	elem := c.order.PushBack(&cachedDocument{key: key, document: doc, bytes: size})
	c.entries[key] = elem
	c.used += size
	for c.used > c.maxBytes && c.order.Front() != nil {
		c.removeElement(c.order.Front())
	}
}

func (c *documentCache) remove(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if elem, ok := c.entries[key]; ok {
		c.removeElement(elem)
	}
}

func (c *documentCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.order.Init()
	clear(c.entries)
	c.used = 0
}

func (c *documentCache) removeElement(elem *list.Element) {
	entry := c.order.Remove(elem).(*cachedDocument)
	delete(c.entries, entry.key)
	c.used -= entry.bytes
}

// WalkText parses and walks text at place.
func (w *Workspace) WalkText(place Place, text string) lang.Document {
	return w.walk(parseDocument(place, text))
}

func (w *Workspace) walk(document lang.Document) lang.Document {
	schema := w.SeeFrom(document.File.Origin).Schema
	switch {
	case document.Entries != nil:
		document.EntryRecords = schema.WalkEntries(document.Entries)

	case document.File.Format.IsScript():
		document.Records, document.Diagnostics = schema.Walk(document.Tree, document.File, nil)
	}

	return document
}

func parseDocument(place Place, text string) lang.Document {
	if place.Format == game.FormatLocalization {
		return lang.Document{
			File:    place.File,
			Tree:    jomini.NewTree(text),
			Entries: loc.Parse(text, place.Path),
		}
	}

	return lang.Document{File: place.File, Tree: jomini.Parse(text)}
}

// WalkDocument returns path's parsed and walked Document, walking and caching it on demand.
func (w *Workspace) WalkDocument(path string) (lang.Document, error) {
	w.state.mu.RLock()
	defer w.state.mu.RUnlock()

	document, err := w.findDocument(path)
	if err != nil || document.Records != nil || document.EntryRecords != nil {
		return document, err
	}

	document = w.walk(document)
	w.state.documents.put(files.FoldPath(path), document)

	return document, nil
}

// LoadDocument returns path's Document from open buffers, the document cache or disk.
func (w *Workspace) LoadDocument(path string) (lang.Document, error) {
	w.state.mu.RLock()
	defer w.state.mu.RUnlock()

	return w.findDocument(path)
}

func (w *Workspace) findDocument(path string) (lang.Document, error) {
	key := files.FoldPath(path)
	if typed, open := w.state.buffers[key]; open {
		return typed.document, nil
	}

	if document, ok := w.state.documents.get(key); ok {
		return document, nil
	}

	text, err := files.ReadText(path)
	if err != nil {
		return lang.Document{}, err
	}

	document := parseDocument(w.Locate(path), text.Text)
	w.state.documents.put(key, document)

	return document, nil
}

// LoadTree returns path's parsed Tree.
func (w *Workspace) LoadTree(path string) (*jomini.Tree, error) {
	document, err := w.LoadDocument(path)

	return document.Tree, err
}

// buffer is an open file's text as the editor sent it last.
type buffer struct {
	document lang.Document
	hash     string // the files.HashText of the disk's text it was typed on
}

// SetText updates the open editor buffer for path, walking only that single file, and emits
// EventTextChanged, unless the buffer has that text already. The hash is that of the disk's text
// the new text was typed on. It returns the files.HashText of the new text.
func (w *Workspace) SetText(path, text, hash string) string {
	typedHash := files.HashText(text)
	if typed, open := w.findBuffer(path); open && typed.hash == hash && typed.document.Tree.Src == text {
		return typedHash
	}

	document := w.WalkText(w.Locate(path), text)

	w.state.mu.Lock()
	w.state.buffers[files.FoldPath(path)] = buffer{document: document, hash: hash}
	w.state.edits.Add(1)
	w.state.mu.Unlock()

	application.Get().Event.Emit(EventTextChanged, path)

	return typedHash
}

// saveBuffer drops path's cached Document once a text was written to the disk, and brings its open
// editor buffer to that text. A buffer that holds other unsaved text is left alone.
func (w *Workspace) saveBuffer(path, text, hash string) {
	w.state.mu.Lock()
	defer w.state.mu.Unlock()

	key := files.FoldPath(path)
	w.state.documents.remove(key)
	saved, open := w.state.buffers[key]
	if !open {
		return
	}

	if typed := files.HashText(saved.document.Tree.Src); typed == hash || typed == saved.hash {
		w.state.buffers[key] = buffer{document: w.WalkText(w.Locate(path), text), hash: hash}
		w.state.edits.Add(1)
	}
}

// CloseBuffer removes path's open editor buffer and cached Document so disk reads take over. It
// emits EventTextChanged if there was a buffer.
func (w *Workspace) CloseBuffer(path string) {
	key := files.FoldPath(path)

	w.state.mu.Lock()
	_, open := w.state.buffers[key]
	delete(w.state.buffers, key)
	w.state.documents.remove(key)
	w.state.edits.Add(1)
	w.state.mu.Unlock()

	if open {
		application.Get().Event.Emit(EventTextChanged, path)
	}
}

// LookupBuffer returns the open editor buffer text for path, or false if path is not open.
func (w *Workspace) LookupBuffer(path string) (string, bool) {
	typed, open := w.findBuffer(path)
	if !open {
		return "", false
	}

	return typed.document.Tree.Src, true
}

func (w *Workspace) findBuffer(path string) (buffer, bool) {
	w.state.mu.RLock()
	defer w.state.mu.RUnlock()

	typed, open := w.state.buffers[files.FoldPath(path)]

	return typed, open
}

// LoadSource returns path's text from open buffers, cached documents or disk without parsing.
func (w *Workspace) LoadSource(path string) (string, error) {
	if source, open := w.LookupBuffer(path); open {
		return source, nil
	}

	if document, cached := w.state.documents.get(files.FoldPath(path)); cached {
		return document.Tree.Src, nil
	}

	text, err := files.ReadOptionalText(path)

	return text.Text, err
}

// FindStatement returns site's parsed Tree and defining statement index.
func (w *Workspace) FindStatement(site index.Site) (*jomini.Tree, int32, error) {
	path := w.Index.File(site).Path
	tree, err := w.LoadTree(path)
	if err != nil {
		return nil, 0, err
	}

	occurrence := w.Index.Occurrence(site)
	statement := occurrence.Statement
	if int(statement) < len(tree.Statements) &&
		tree.Statements[statement].Span.Contains(occurrence.Span.Start) {
		return tree, statement, nil
	}

	return nil, 0, fmt.Errorf("%s has no statement where the index read one", path)
}
