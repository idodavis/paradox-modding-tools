package workspace

import (
	"cmp"
	"container/list"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/lang"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/patch"
	"paradox-modding-tools/internal/schema"
	"paradox-modding-tools/services/app"
)

// Workspace is a consistent snapshot of the open workspace: its game, schema, install index, mod
// overlay index, load order, patches, language and shared editor buffers.
//
// Rescans and descriptor refreshes publish a new Workspace snapshot atomically without mutating
// any snapshot already held by an in-flight request.
type Workspace struct {
	ID          string
	Game        *game.Game
	InstallPath string
	Schema      *lang.Schema
	Install     *index.Index
	Index       *index.Index
	Order       []Mod
	AgentFolder string
	Language    string
	Patches     patch.Patches

	updatedFrom     string
	patchFolder     string
	installVersions []string
	caches          string
	state           *workspaceState
}

// workspaceState holds the mutable buffers, byte-budgeted document cache, watcher and reviews
// shared across snapshots of one open workspace.
type workspaceState struct {
	current   atomic.Pointer[Workspace]
	edits     atomic.Int64
	mu        sync.RWMutex
	buffers   map[string]lang.Document
	documents *documentCache
	watcher   *Watcher

	reviewsMu sync.Mutex
	reviews   map[string]fileReview
}

const (
	schemaFile       = "schema.gob"
	indexFile        = "index.gob"
	languageFile     = "index-%s.gob"
	maxDocumentBytes = 24 << 20
)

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

func (s *Service) openWorkspace(
	workspaceID string,
	progress func(stage string, percent int),
	change func(changes []FileChange),
) (*Workspace, error) {
	records := s.Config.Config()
	record, install, row, err := findRecords(records, workspaceID)
	if err != nil {
		return nil, err
	}

	version := resolveVersion(row, install)
	folder, err := resolveCaches(s.Config.Folders.Cache, row, install.Path, version, s.Build)
	if err != nil {
		return nil, err
	}

	state := &workspaceState{
		buffers:   make(map[string]lang.Document),
		documents: newDocumentCache(maxDocumentBytes),
		reviews:   make(map[string]fileReview),
	}
	ws := &Workspace{
		ID:              workspaceID,
		Game:            row,
		InstallPath:     install.Path,
		Language:        record.Language,
		AgentFolder:     resolveAgentFolder(record, records.Workspaces),
		caches:          folder,
		patchFolder:     patch.ResolveFolder(s.Config.Folders.Cache, row),
		installVersions: ListInstallVersions(records, row),
		state:           state,
	}
	if err := ws.loadInstall(install.Path, version, progress); err != nil {
		return nil, err
	}

	ws.Patches = patch.Load(ws.patchFolder, ws.Game.ID)
	_ = removeChildren(filepath.Dir(folder), filepath.Base(folder))

	order, roots, dirs := buildModOrder(row, record.Mods, ws.Patches, ws.Schema.Version)
	ws.Order = order

	const modStage = "Reading your mods"
	progress(modStage, 0)

	modIndex, err := index.ScanMods(ws.Schema, ws.Install, roots, func(percent int) {
		progress(modStage, percent)
	})
	if err != nil {
		return nil, err
	}

	ws.Index = modIndex
	state.current.Store(ws)

	state.watcher, err = startWatcher(dirs, func(changes []FileChange) {
		_ = state.current.Load().Rescan(changes)
		state.current.Load().settleReviews(changes)
		change(changes)
	})
	if err != nil {
		return nil, err
	}

	ws.watchAgentFolder()

	return ws, nil
}

func buildModOrder(
	row *game.Game, records []app.Mod, patches patch.Patches, installVersion string,
) ([]Mod, []files.Root, []string) {
	order := make([]Mod, len(records))
	workshop := row.ListWorkshopRoots()
	var roots []files.Root
	var dirs []string

	for position := range records {
		mod := readMod(row, workshop, records[position])
		start, judged := patches.ResolveStart(
			mod.Descriptor.SupportedVersion, mod.Base, installVersion,
		)
		mod.Start, mod.Judged = start, judged
		order[position] = mod
		if !mod.Broken {
			root := files.Root{
				Folder:       mod.Folder,
				Origin:       mod.ID,
				Stages:       row.Stages,
				ReplacePaths: mod.Descriptor.ReplacePaths,
			}
			roots = append(roots, root)
			dirs = append(dirs, mod.Folder)
		}
	}

	return order, roots, dirs
}

// Current returns the latest published Workspace snapshot for this open workspace.
func (w *Workspace) Current() *Workspace {
	if w.state == nil {
		return w
	}

	if latest := w.state.current.Load(); latest != nil {
		return latest
	}

	return w
}

// Edits returns the revision counter of open editor buffers.
func (w *Workspace) Edits() int64 {
	return w.state.edits.Load()
}

func (w *Workspace) storeAgentFolder(record app.Workspace, records []app.Workspace) {
	folder := resolveAgentFolder(record, records)
	w.state.mu.Lock()
	defer w.state.mu.Unlock()

	next := *w.Current()
	next.AgentFolder = folder
	w.state.current.Store(&next)
}

func (w *Workspace) watchAgentFolder() {
	if w.state.watcher != nil && files.IsFolder(w.AgentFolder) {
		_ = addFolders(w.state.watcher.notifier, w.AgentFolder)
	}
}

func findRecords(
	records app.Config, workspaceID string,
) (app.Workspace, app.Install, *game.Game, error) {
	position := slices.IndexFunc(records.Workspaces, func(record app.Workspace) bool {
		return record.ID == workspaceID
	})
	if position < 0 {
		return app.Workspace{}, app.Install{}, nil, fmt.Errorf("the workspace %s is not recorded", workspaceID)
	}

	record := records.Workspaces[position]
	install, row, err := findInstall(records, record.Install)

	return record, install, row, err
}

func findInstall(records app.Config, installID string) (app.Install, *game.Game, error) {
	position := slices.IndexFunc(records.Installs, func(install app.Install) bool {
		return install.ID == installID
	})
	if position < 0 {
		return app.Install{}, nil, fmt.Errorf("the install %s is not recorded", installID)
	}

	install := records.Installs[position]
	row := game.LookupGame(install.Game)
	if row == nil {
		return app.Install{}, nil, fmt.Errorf("the game %s is not supported", install.Game)
	}

	return install, row, nil
}

func resolveCaches(
	cacheFolder string, row *game.Game, installPath, version, build string,
) (string, error) {
	dumpsAt, err := schema.FindDumpsAt(row.FindDumpFolders(installPath))
	if err != nil {
		return "", err
	}

	var digestAt int64
	dumpsFile := patch.ResolveDumpsFile(patch.ResolveFolder(cacheFolder, row), version)
	if stat, err := os.Stat(dumpsFile); err == nil {
		digestAt = stat.ModTime().Unix()
	}

	checksum := game.ReadChecksum(installPath)
	folder := fmt.Sprintf("%s-%s-%d-%d-%s", version, checksum, dumpsAt.Unix(), digestAt, build)

	return filepath.Join(cacheFolder, row.ID, folder), nil
}

func resolveVersion(row *game.Game, install app.Install) string {
	return cmp.Or(row.ReadVersion(install.Path), install.Version)
}

// ListInstallVersions returns the distinct versions of every recorded install of row.
func ListInstallVersions(records app.Config, row *game.Game) []string {
	var versions []string
	for _, install := range records.Installs {
		version := resolveVersion(row, install)
		if install.Game == row.ID && version != "" && !slices.Contains(versions, version) {
			versions = append(versions, version)
		}
	}

	return versions
}

func (w *Workspace) loadInstall(
	installPath, version string, progress func(stage string, percent int),
) error {
	schemaCache := filepath.Join(w.caches, schemaFile)
	indexCache := filepath.Join(w.caches, indexFile)
	language, hasSchema := files.ReadGob[*lang.Schema](schemaCache)
	install, hasInstall := index.LoadIndex(indexCache)
	if hasSchema && hasInstall {
		w.Schema, w.Install = language, install

		return w.loadLanguage(progress)
	}

	progress("Listing the game's files", -1)

	roots, err := w.Game.ListInstallRoots(installPath)
	if err != nil {
		return err
	}

	mounts, err := files.Mount(roots)
	if err != nil {
		return err
	}

	var own *schema.Dumps
	if !hasSchema {
		progress("Reading the game's documentation", -1)

		if language, own, err = w.buildSchema(installPath, version, mounts.Files); err != nil {
			return err
		}
	}

	if !hasInstall {
		install = index.Scan(language, mounts, progress)
		if err = files.WriteGob(indexCache, install); err != nil {
			return err
		}
	}

	w.Schema, w.Install = language, install

	if !hasSchema || !hasInstall {
		current := patch.BuildSnapshot(own, install)
		if err = patch.WriteSnapshot(w.patchFolder, version, current, w.installVersions, language); err != nil {
			return err
		}
	}

	return w.loadLanguage(progress)
}

func (w *Workspace) buildSchema(
	installPath, version string, listing []files.File,
) (*lang.Schema, *schema.Dumps, error) {
	dumpFolders := w.Game.FindDumpFolders(installPath)
	digest, _ := files.ReadGob[*schema.Dumps](patch.ResolveDumpsFile(w.patchFolder, version))
	language, own, err := schema.Build(
		w.Game.ID, dumpFolders, digest, installPath, version, listing, index.ParseFile,
	)
	if err != nil {
		return nil, nil, err
	}

	if err = files.WriteGob(filepath.Join(w.caches, schemaFile), language); err != nil {
		return nil, nil, err
	}

	return language, own, nil
}

// LoadPatches reloads the game's patches and recomputes each mod's patch start version.
func (w *Workspace) LoadPatches() {
	patches := patch.Load(w.patchFolder, w.Game.ID)

	w.state.mu.Lock()
	defer w.state.mu.Unlock()

	next := *w.Current()
	next.Patches = patches
	next.Order = resolveOrderRanges(slices.Clone(next.Order), patches, next.Schema.Version)
	w.state.current.Store(&next)
}

func resolveOrderRanges(order []Mod, patches patch.Patches, installVersion string) []Mod {
	for position, mod := range order {
		start, judged := patches.ResolveStart(
			mod.Descriptor.SupportedVersion, mod.Base, installVersion,
		)
		order[position].Start, order[position].Judged = start, judged
	}

	return order
}

// ListModPatches returns the patches in modID's version range up to the install's version.
func (w *Workspace) ListModPatches(modID string) patch.Patches {
	mod, _ := findMod(w.Order, modID)

	return w.Patches.ListRange(mod.Start, w.Schema.Version)
}

// FindGameChange returns what a mod's patch range did to the vanilla file beneath place.
func (w *Workspace) FindGameChange(place Place) (patch.GameFile, string, bool) {
	rel := place.RelativePath
	if replaced, ok := w.findReplaced(place.File); ok {
		rel = replaced.RelativePath
	}

	return w.ListModPatches(place.Origin).FindFile(rel)
}

func (w *Workspace) findReplaced(file files.File) (files.File, bool) {
	loaded, hidden, ok := w.Index.FindLoaded(file.RelativePath)
	if ok {
		hidden = append(hidden, loaded)
	}

	for _, other := range slices.Backward(hidden) {
		if other.Origin == files.OriginVanilla {
			return other, true
		}
	}

	return files.File{}, false
}

func (w *Workspace) loadLanguage(progress func(stage string, percent int)) error {
	if len(w.Languages()) < 2 {
		return nil
	}

	cachePath := filepath.Join(w.caches, fmt.Sprintf(languageFile, w.Language))
	if cached, ok := files.ReadGob[index.LanguageCache](cachePath); ok && w.Install.ApplyLanguage(cached) {
		return nil
	}

	progress("Reading the game's "+loc.DescribeLanguage(w.Language)+" texts", -1)

	return files.WriteGob(cachePath, w.Install.ScanLanguage(w.Schema, w.Language))
}

func removeChildren(dir, keepName string) error {
	children, err := os.ReadDir(dir)
	if err != nil {
		return err
	}

	var failure error
	for _, child := range children {
		if child.Name() != keepName {
			failure = errors.Join(failure, os.RemoveAll(filepath.Join(dir, child.Name())))
		}
	}

	return failure
}

func readMod(row *game.Game, roots []string, record app.Mod) Mod {
	mod := Mod{Workshop: game.IsWorkshopFolder(roots, record.Folder)}.withRecord(record)
	if files.IsFolder(record.Folder) {
		mod.Descriptor, _ = ReadDescriptor(row, record.Folder)
		mod.Thumbnail = findThumbnail(row, record.Folder, mod.Descriptor.Thumbnail)
	} else {
		mod.Broken = true
	}

	return mod
}

func (w *Workspace) refreshModLocked(record app.Mod) {
	current := w.Current()
	order := make([]Mod, len(current.Order))
	roots := current.Game.ListWorkshopRoots()
	for position, mod := range current.Order {
		if mod.ID == record.ID {
			mod = readMod(current.Game, roots, record)
		}

		order[position] = mod
	}

	next := *current
	next.Order = resolveOrderRanges(order, next.Patches, next.Schema.Version)
	w.state.current.Store(&next)
}

func (w *Workspace) refreshChanged(records []app.Mod) {
	w.state.mu.Lock()
	defer w.state.mu.Unlock()

	for _, record := range records {
		if mod, ok := findMod(w.Current().Order, record.ID); ok && !reflect.DeepEqual(mod.Mod, record) {
			w.refreshModLocked(record)
		}
	}
}

// WithOrder returns a Workspace snapshot whose mod index and order reflect modIDs without
// re-reading files from disk.
func (w *Workspace) WithOrder(modIDs []string) (*Workspace, error) {
	ordered, err := reorderMods(w.Order, modIDs, func(mod Mod) string { return mod.ID })
	if err != nil {
		return nil, err
	}

	preview := *w
	preview.Order = ordered
	preview.Index = w.Index.Reorder(modIDs)

	return &preview, nil
}

// Close stops the watcher and clears open buffers, cached documents and file reviews.
func (w *Workspace) Close() {
	if w.state.watcher != nil {
		w.state.watcher.Close()
	}

	w.state.mu.Lock()
	clear(w.state.buffers)
	w.state.documents.clear()
	w.state.mu.Unlock()

	w.state.reviewsMu.Lock()
	clear(w.state.reviews)
	w.state.reviewsMu.Unlock()
}

// WalkText parses and walks text at place.
func (w *Workspace) WalkText(place Place, text string) lang.Document {
	return w.walk(parseDocument(place, text))
}

func (w *Workspace) walk(document lang.Document) lang.Document {
	switch {
	case document.Entries != nil:
		document.EntryRecords = w.Schema.WalkEntries(document.Entries)

	case document.File.Format.IsScript():
		document.Records, document.Diagnostics = w.Schema.Walk(document.Tree, document.File, nil)
	}

	return document
}

func parseDocument(place Place, text string) lang.Document {
	if place.Format == files.FormatLocalization {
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
	if document, open := w.state.buffers[key]; open {
		return document, nil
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

// SetText updates the open editor buffer for path, walking only that single file.
func (w *Workspace) SetText(path, text string) {
	document := w.WalkText(w.Locate(path), text)

	w.state.mu.Lock()
	defer w.state.mu.Unlock()

	w.state.buffers[files.FoldPath(path)] = document
	w.state.edits.Add(1)
}

// CloseBuffer removes path's open editor buffer and cached Document so disk reads take over.
func (w *Workspace) CloseBuffer(path string) {
	w.state.mu.Lock()
	defer w.state.mu.Unlock()

	key := files.FoldPath(path)
	delete(w.state.buffers, key)
	w.state.documents.remove(key)
	w.state.edits.Add(1)
}

// LookupBuffer returns the open editor buffer text for path, or false if path is not open.
func (w *Workspace) LookupBuffer(path string) (string, bool) {
	w.state.mu.RLock()
	defer w.state.mu.RUnlock()

	document, open := w.state.buffers[files.FoldPath(path)]
	if !open {
		return "", false
	}

	return document.Tree.Src, true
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

// Languages returns the workspace's localization lookup order: its chosen language, then English.
func (w *Workspace) Languages() []string {
	if w.Language == "" || w.Language == loc.BaseLanguage {
		return []string{loc.BaseLanguage}
	}

	return []string{w.Language, loc.BaseLanguage}
}

// LookupLocalization returns the winning localization text and Winner for key in w.Languages().
func (w *Workspace) LookupLocalization(key string) (string, index.Winner, bool) {
	winner, ok := w.Index.FindLocalization(w.Schema, key, w.Languages())
	if !ok {
		return "", index.Winner{}, false
	}

	return w.Index.Text(winner.Site), winner, true
}

// FindBuiltKey returns the first pattern-built localization key for reference and role (TitleKey
// or DescriptionKey) that has a text.
func (w *Workspace) FindBuiltKey(reference lang.Reference, role string) (string, bool) {
	for _, textKey := range w.Schema.ListTextKeys(reference, role) {
		if text, _, _ := w.LookupLocalization(textKey); text != "" {
			return textKey, true
		}
	}

	return "", false
}

// ExpandSegments expands nested $key$ references in text up to maxTextDepth.
func (w *Workspace) ExpandSegments(text string) []loc.Segment {
	return w.expandSegments(text, 0)
}

func (w *Workspace) expandSegments(text string, depth int) []loc.Segment {
	var expanded []loc.Segment
	for _, segment := range loc.Segments(text, 0) {
		switch {
		case segment.Markup == loc.MarkupCall && segment.Text == spaceCall:
			segment.Markup, segment.Text, segment.DataCall = loc.MarkupText, "\u00a0", nil

		case segment.Markup == loc.MarkupKey && depth < maxTextDepth:
			if nested, _, ok := w.LookupLocalization(segment.Text); ok {
				expanded = append(expanded, w.expandSegments(nested, depth+1)...)

				continue
			}
		}

		expanded = append(expanded, segment)
	}

	return expanded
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

// Rescan updates the mod overlay index for a batch of disk file changes and publishes a new
// Workspace snapshot.
func (w *Workspace) Rescan(changes []FileChange) error {
	w.state.mu.Lock()
	defer w.state.mu.Unlock()

	current := w.Current()
	var changed []files.File
	var failure error
	for position, change := range changes {
		place := current.Locate(change.Path)
		changes[position].Root = place.Origin == OriginAgentFolder && place.RelativePath == ""
		if place.Root == "" || place.Origin == OriginAgentFolder {
			continue
		}

		descriptor := resolveDescriptor(current.Game, place.Root)
		if files.FoldPath(descriptor) == place.FoldedPath {
			mod, _ := findMod(current.Order, place.Origin)
			w.refreshModLocked(mod.Mod)
			current = w.Current()
			changes[position].Descriptor = true
		}

		isHidden := slices.ContainsFunc(strings.Split(place.RelativePath, "/"), func(folder string) bool {
			return slices.Contains(watchedFolders, folder)
		})
		if place.Origin == files.OriginVanilla || isHidden {
			continue
		}

		listed, err := current.listChanged(place, change.Deleted)
		changed = append(changed, listed...)
		failure = errors.Join(failure, err)
	}

	unique := uniqueFiles(changed)
	if len(unique) == 0 {
		return failure
	}

	nextIndex := current.Index.Clone()
	if err := nextIndex.ScanFiles(current.Schema, unique); err != nil {
		return errors.Join(failure, err)
	}

	next := *current
	next.Index = nextIndex
	w.state.current.Store(&next)

	w.state.documents.clear()
	for key, document := range w.state.buffers {
		if document.Records != nil {
			w.state.buffers[key] = next.walk(document)
		}
	}

	return failure
}

func uniqueFiles(changed []files.File) []files.File {
	seen := make(map[string]bool, len(changed))
	var unique []files.File
	for _, file := range changed {
		if !seen[file.FoldedPath] {
			seen[file.FoldedPath] = true
			unique = append(unique, file)
		}
	}

	return unique
}

func (w *Workspace) listChanged(place Place, deleted bool) ([]files.File, error) {
	switch {
	case deleted:
		var listed []files.File
		for _, position := range w.Index.ListOwnFiles() {
			file := w.Index.Files[position]
			if files.IsWithin(place.Path, file.Path) {
				listed = append(listed, file)
			}
		}

		return listed, nil

	case files.IsFolder(place.Path):
		listing, err := files.Walk(files.Root{Folder: place.Path})
		listed := make([]files.File, len(listing))
		for position, file := range listing {
			listed[position] = w.Locate(file.Path).File
		}

		return listed, err
	}

	return []files.File{place.File}, nil
}
