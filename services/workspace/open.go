package workspace

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/engine/loc"
	"paradox-modding-tools/internal/engine/patch"
	"paradox-modding-tools/internal/engine/schema"
	"paradox-modding-tools/internal/files"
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

	// CollectionFolder holds the listing of the workspace's Workshop collection, once there is one.
	CollectionFolder string

	updatedFrom     string
	patchFolder     string
	installVersions []string
	caches          string
	titles          func() map[index.Site]string // a new one with each new Index
	state           *workspaceState
}

// workspaceState holds the mutable buffers, byte-budgeted document cache, watcher and reviews
// shared across snapshots of one open workspace.
type workspaceState struct {
	current   atomic.Pointer[Workspace]
	edits     atomic.Int64
	mu        sync.RWMutex
	buffers   map[string]buffer
	documents *documentCache
	watcher   *Watcher

	reviewsMu sync.Mutex
	reviews   map[string]fileReview
}

const (
	schemaFile   = "schema.gob"
	indexFile    = "index.gob"
	languageFile = "index-%s.gob"
)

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
		buffers:   make(map[string]buffer),
		documents: newDocumentCache(maxDocumentBytes),
		reviews:   make(map[string]fileReview),
	}
	ws := &Workspace{
		ID:               workspaceID,
		Game:             row,
		InstallPath:      install.Path,
		Language:         record.Language,
		AgentFolder:      resolveAgentFolder(record, records.Workspaces),
		CollectionFolder: resolveCollectionFolder(record, records.Workspaces),
		caches:           folder,
		patchFolder:      patch.ResolveFolder(s.Config.Folders.Cache, row),
		installVersions:  ListInstallVersions(records, row),
		state:            state,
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
	ws.titles = sync.OnceValue(ws.readTitles)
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
) ([]Mod, []game.Root, []string) {
	order := resolveOrderRanges(readMods(row, installVersion, records), patches, installVersion)
	var roots []game.Root
	var dirs []string
	for _, mod := range order {
		if !mod.Broken {
			root := game.Root{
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

func (w *Workspace) storeFolders(record app.Workspace, records []app.Workspace) {
	w.state.mu.Lock()
	defer w.state.mu.Unlock()

	next := *w.Current()
	next.AgentFolder = resolveAgentFolder(record, records)
	next.CollectionFolder = resolveCollectionFolder(record, records)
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

	mounts, err := game.Mount(roots)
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
		if err = install.Save(indexCache); err != nil {
			return err
		}
	}

	w.Schema, w.Install = language, install

	if !hasSchema || !hasInstall {
		current := patch.BuildSnapshot(own, install)
		err = patch.WriteSnapshot(w.patchFolder, version, current, w.installVersions, language)
		// A cached schema is the sign that the snapshot is written too, so it comes last.
		if err = errors.Join(err, files.WriteGob(schemaCache, language)); err != nil {
			return err
		}
	}

	return w.loadLanguage(progress)
}

func (w *Workspace) buildSchema(
	installPath, version string, listing []game.File,
) (*lang.Schema, *schema.Dumps, error) {
	dumpFolders := w.Game.FindDumpFolders(installPath)
	digest, _ := files.ReadGob[*schema.Dumps](patch.ResolveDumpsFile(w.patchFolder, version))

	return schema.Build(
		w.Game.ID, dumpFolders, digest, installPath, version, listing, index.ParseFile,
	)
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
	mod, _ := LookupMod(w.Order, modID)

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

func (w *Workspace) findReplaced(file game.File) (game.File, bool) {
	for _, other := range slices.Backward(w.Index.ListCopies(file.RelativePath)) {
		if other.Origin == game.OriginVanilla {
			return other, true
		}
	}

	return game.File{}, false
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

// readMods reads the recorded mods of one list, for an install of the given version.
func readMods(row *game.Game, version string, records []app.Mod) []Mod {
	roots, updated := row.ListWorkshopRoots(), row.ReadWorkshopTimes()
	mods := make([]Mod, len(records))
	for position, record := range records {
		mod := Mod{Workshop: game.IsWorkshopFolder(roots, record.Folder)}.withRecord(record)
		if mod.Workshop {
			mod.UpdatedAt = updated[filepath.Base(record.Folder)]
		}

		if files.IsFolder(record.Folder) {
			mod.Descriptor, _ = game.ReadDescriptor(row, record.Folder)
			mod.Thumbnail = findThumbnail(row, record.Folder, mod.Descriptor.Thumbnail)
		} else {
			mod.Broken = true
		}

		matches, judged := patch.MatchVersion(mod.Descriptor.SupportedVersion, version)
		mod.OtherVersion = judged && !matches
		mod.ItemID = mod.ResolveWorkshopID()
		mods[position] = mod
	}

	for position := range mods {
		mod := &mods[position]
		for _, dependency := range mod.Descriptor.Dependencies {
			other, ok := FindMod(mods, dependency)
			switch {
			case !ok:
				mod.Lacks = append(mod.Lacks, dependency)

			case other.ID != mod.ID && !slices.Contains(mod.Needs, other.ID):
				mod.Needs = append(mod.Needs, other.ID)
			}
		}
	}

	return mods
}

// refreshModsLocked reads every mod of the order again, since the descriptor of one also changes
// what the others need. A mod that is in records takes its record from there.
func (w *Workspace) refreshModsLocked(records []app.Mod) {
	next := *w.Current()
	latest := make([]app.Mod, len(next.Order))
	for position, mod := range next.Order {
		latest[position] = mod.Mod
		recorded := slices.IndexFunc(records, func(record app.Mod) bool { return record.ID == mod.ID })
		if recorded >= 0 {
			latest[position] = records[recorded]
		}
	}

	version := next.Schema.Version
	next.Order = resolveOrderRanges(readMods(next.Game, version, latest), next.Patches, version)
	w.state.current.Store(&next)
}

func (w *Workspace) refreshChanged(records []app.Mod) {
	w.state.mu.Lock()
	defer w.state.mu.Unlock()

	order := w.Current().Order
	isChanged := slices.ContainsFunc(records, func(record app.Mod) bool {
		mod, err := LookupMod(order, record.ID)

		return err == nil && !reflect.DeepEqual(mod.Mod, record)
	})
	if isChanged {
		w.refreshModsLocked(records)
	}
}

// putIndexLocked puts w, a snapshot with a new Index, in force and walks the open buffers over it.
func (w *Workspace) putIndexLocked() {
	w.titles = sync.OnceValue(w.readTitles)
	w.state.current.Store(w)

	w.state.documents.clear()
	for key, open := range w.state.buffers {
		if open.document.Records != nil {
			open.document = w.walk(open.document)
			w.state.buffers[key] = open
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
	preview.titles = sync.OnceValue(preview.readTitles)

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

// Languages returns the workspace's localization lookup order: its chosen language, then English.
func (w *Workspace) Languages() []string {
	if w.Language == "" || w.Language == loc.BaseLanguage {
		return []string{loc.BaseLanguage}
	}

	return []string{w.Language, loc.BaseLanguage}
}
