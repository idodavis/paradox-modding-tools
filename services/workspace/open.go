package workspace

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

	// Version is the version shown of the install, or "" while none is known.
	Version string

	// Installed is where the patches of a mod end: at Version, or at the build that Schema is of
	// where the install was updated since or has no known version.
	Installed string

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
	state           *workspaceState

	titles func() map[index.Site]string // of Index, and new with each new one
	views  *sync.Map                    // what SeeFrom and SeeAll returned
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

	folders := s.Config.Folders
	documents := folders.Documents
	version := resolveVersion(documents, row, install.Path)
	known := readInstall(documents, row, install)
	installed := known.Version
	if installed == "" || known.UpdatedSince {
		installed = version
	}

	folder, err := resolveCaches(folders, row, install.Path, version, s.Build)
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
		Version:          known.Version,
		Installed:        installed,
		Language:         record.Language,
		AgentFolder:      resolveAgentFolder(documents, record, records.Workspaces),
		CollectionFolder: resolveCollectionFolder(documents, record, records.Workspaces),
		caches:           folder,
		patchFolder:      patch.ResolveFolder(folders.App, row),
		installVersions:  ListInstallVersions(documents, records, row),
		state:            state,
	}
	if err := ws.loadInstall(documents, install.Path, version, progress); err != nil {
		return nil, err
	}

	ws.Patches = patch.Load(ws.patchFolder, ws.Game.ID)
	_ = removeChildren(filepath.Dir(folder), filepath.Base(folder))

	ws = ws.withRecords(record.Mods)
	roots := ws.listModRoots()

	const modStage = "Reading your mods"
	progress(modStage, 0)

	modIndex, err := index.ScanMods(ws.Schema, ws.Install, roots, func(percent int) {
		progress(modStage, percent)
	})
	if err != nil {
		return nil, err
	}

	ws.setIndex(modIndex)
	// The disabled mods are scanned too, so that enabling one reads few files.
	if len(ws.ListLoaded()) < len(roots) {
		ws.applyMods()
	}

	state.current.Store(ws)

	dirs := make([]string, len(roots))
	for position, root := range roots {
		dirs[position] = root.Folder
	}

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

// listModRoots returns the root of each mod whose folder is there, a disabled one's too.
func (w *Workspace) listModRoots() []game.Root {
	var roots []game.Root
	for _, mod := range w.Order {
		if !mod.Broken {
			roots = append(roots, game.Root{
				Folder:       mod.Folder,
				Origin:       mod.ID,
				Stages:       w.Game.Stages,
				ReplacePaths: mod.Descriptor.ReplacePaths,
			})
		}
	}

	return roots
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

// clone returns a new snapshot of w for a change to it. It has no views yet, since those of w lack
// the change.
func (w *Workspace) clone() *Workspace {
	next := *w
	next.views = &sync.Map{}

	return &next
}

// Edits returns the revision counter of open editor buffers.
func (w *Workspace) Edits() int64 {
	return w.state.edits.Load()
}

func (w *Workspace) storeFolders(
	documents string, record app.Workspace, records []app.Workspace,
) {
	w.state.mu.Lock()
	defer w.state.mu.Unlock()

	next := w.Current().clone()
	next.AgentFolder = resolveAgentFolder(documents, record, records)
	next.CollectionFolder = resolveCollectionFolder(documents, record, records)
	w.state.current.Store(next)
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
	folders app.Folders, row *game.Game, installPath, version, build string,
) (string, error) {
	dumpsAt, err := schema.FindDumpsAt(row.FindDumpFolders(folders.Documents, installPath))
	if err != nil {
		return "", err
	}

	var digestAt int64
	dumpsFile := patch.ResolveDumpsFile(patch.ResolveFolder(folders.App, row), version)
	if stat, err := os.Stat(dumpsFile); err == nil {
		digestAt = stat.ModTime().Unix()
	}

	checksum := game.ReadChecksum(installPath)
	folder := fmt.Sprintf("%s-%s-%d-%d-%s", version, checksum, dumpsAt.Unix(), digestAt, build)

	return filepath.Join(folders.Cache, row.ID, folder), nil
}

// readInstall returns a recorded install with the version that the game's files name, or with the
// recorded one if they name none.
func readInstall(documents string, row *game.Game, record app.Install) Install {
	version := row.ReadVersion(documents, record.Path)
	updatedAt := game.ReadInstallUpdatedAt(record.Path)
	if version != "" {
		record.Version, record.VersionAt = version, updatedAt
	}

	return Install{
		Install:      record,
		Found:        files.IsFolder(record.Path),
		NamesVersion: version != "",
		UpdatedSince: record.Version != "" && updatedAt.After(record.VersionAt),
	}
}

// resolveVersion returns what the caches and patches of an install are filed under: the version
// that the game's files name, or its build. Nothing goes by a recorded one, typed or old.
func resolveVersion(documents string, row *game.Game, installPath string) string {
	return cmp.Or(row.ReadVersion(documents, installPath), row.ReadBuild(documents, installPath))
}

// ListInstallVersions returns what the patches of each recorded install of row are filed under.
func ListInstallVersions(documents string, records app.Config, row *game.Game) []string {
	var versions []string
	for _, install := range records.Installs {
		version := resolveVersion(documents, row, install.Path)
		if install.Game == row.ID && version != "" && !slices.Contains(versions, version) {
			versions = append(versions, version)
		}
	}

	return versions
}

func (w *Workspace) loadInstall(
	documents, installPath, version string, progress func(stage string, percent int),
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

		language, own, err = w.buildSchema(documents, installPath, version, mounts.Files)
		if err != nil {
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
	documents, installPath, version string, listing []game.File,
) (*lang.Schema, *schema.Dumps, error) {
	dumpFolders := w.Game.FindDumpFolders(documents, installPath)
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

	next := w.Current().clone()
	next.Patches = patches
	next.Order = resolveOrderRanges(slices.Clone(next.Order), patches, next.Installed)
	w.state.current.Store(next)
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

	return w.Patches.ListRange(mod.Start, w.Installed)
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

// withRecords returns a snapshot of the mods in records as the disk has them, over w's index.
func (w *Workspace) withRecords(records []app.Mod) *Workspace {
	next := w.clone()
	next.Order = resolveOrderRanges(readMods(w.Game, w.Version, records), w.Patches, w.Installed)

	return next
}

// refreshModsLocked reads every mod of the order again, since the descriptor of one also changes
// what the others need.
func (w *Workspace) refreshModsLocked() {
	order := w.Current().Order
	records := make([]app.Mod, len(order))
	for position, mod := range order {
		records[position] = mod.Mod
	}

	w.putModsLocked(records)
}

// putModsLocked puts the recorded mods in force, and reports whether they stand in another order or
// others are loaded. It does nothing if one was added or removed, since the workspace opens again.
func (w *Workspace) putModsLocked(records []app.Mod) bool {
	current := w.Current()
	next := current.withRecords(records)
	if _, err := reorderMods(current.Order, ListIDs(next.Order), getID); err != nil {
		return false
	}

	isInPlace := slices.EqualFunc(next.Order, current.Order, func(mod, old Mod) bool {
		return mod.ID == old.ID && mod.Disabled == old.Disabled && mod.Broken == old.Broken &&
			slices.Equal(mod.Descriptor.ReplacePaths, old.Descriptor.ReplacePaths)
	})
	if isInPlace {
		w.state.current.Store(next)

		return false
	}

	next.applyMods()
	// This comes after, since applyMods gives the index the root of a mod that is back.
	for _, mod := range next.Order {
		if old, _ := LookupMod(current.Order, mod.ID); old.Broken && !mod.Broken {
			next.scanReturned(mod)
		}
	}

	next.putIndexLocked()

	return true
}

// scanReturned reads the files of a mod whose folder is back, since the index has none of them.
func (w *Workspace) scanReturned(mod Mod) {
	listed, _ := w.listChanged(w.Locate(mod.Folder), false)
	_ = w.Index.ScanFiles(w.Schema, listed) // it refuses files of the install alone
	if w.state.watcher != nil {
		_ = addFolders(w.state.watcher.notifier, mod.Folder)
	}
}

// ListLoaded returns the mods that the game loads: those neither disabled nor missing.
func (w *Workspace) ListLoaded() []Mod {
	return slices.DeleteFunc(slices.Clone(w.Order), func(mod Mod) bool {
		return mod.Disabled || mod.Broken
	})
}

// ListIDs returns the ids of mods in their order.
func ListIDs(mods []Mod) []string {
	ids := make([]string, len(mods))
	for position, mod := range mods {
		ids[position] = mod.ID
	}

	return ids
}

func getID(mod Mod) string { return mod.ID }

func (w *Workspace) setIndex(next *index.Index) {
	w.Index, w.titles = next, sync.OnceValue(w.readTitles)
}

// applyMods brings the index and the schema of w, a new snapshot, to its order. It is the one place
// where a mod is left out: Arrange has the index answer for the loaded ones alone, and ScanFiles
// has the schema know what these declare.
func (w *Workspace) applyMods() {
	// Arrange shares its tables with the index before, which is still read.
	next := w.Index.Arrange(w.listModRoots(), ListIDs(w.ListLoaded())).Clone()
	_ = next.ScanFiles(w.Schema, nil) // it refuses files of the install alone
	w.setIndex(next)
}

// SeeFrom returns the snapshot that a file of origin is judged in: w, or for a file of a disabled
// mod, w with that mod loaded.
func (w *Workspace) SeeFrom(origin string) *Workspace {
	if mod, err := LookupMod(w.Order, origin); err != nil || !mod.Disabled {
		return w
	}

	return w.seeWith(origin, func(mod Mod) bool { return mod.ID == origin })
}

// SeeAll returns w with its disabled mods loaded too.
func (w *Workspace) SeeAll() *Workspace {
	return w.seeWith("", func(Mod) bool { return true })
}

// seeWith returns w with the matching mods enabled, made once for each key.
func (w *Workspace) seeWith(key string, matches func(mod Mod) bool) *Workspace {
	view, _ := w.views.LoadOrStore(key, sync.OnceValue(func() *Workspace {
		next := w.clone()
		next.Order = slices.Clone(w.Order)
		for position, mod := range next.Order {
			next.Order[position].Disabled = mod.Disabled && !matches(mod)
		}

		next.Schema = w.Schema.Fork()
		next.applyMods()

		return next
	}))

	return view.(func() *Workspace)()
}

// putIndexLocked puts w, a snapshot with a new Index, in force and walks the open buffers over it.
func (w *Workspace) putIndexLocked() {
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
	ordered, err := reorderMods(w.Order, modIDs, getID)
	if err != nil {
		return nil, err
	}

	preview := w.clone()
	preview.Order = ordered
	preview.setIndex(w.Index.Arrange(preview.listModRoots(), ListIDs(preview.ListLoaded())))

	return preview, nil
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
