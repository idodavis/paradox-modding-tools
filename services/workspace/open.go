package workspace

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"time"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/loadorder"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/patch"
	"paradox-modding-tools/internal/schema"
	"paradox-modding-tools/services/app"
)

// An OpenWorkspace is the workspace that is open, as it is until the next change of it. A change
// makes another and leaves this one as it is, so it is safe for use by several goroutines.
type OpenWorkspace struct {
	Workspace

	Install app.Install `json:"install"`

	// UpdatedFrom is the version the install had when PMT last opened it, and "" where it has that
	// one still.
	UpdatedFrom install.Version `json:"updatedFrom"`

	// Dumps say whose documentation of the game PMT reads, with DumpsLabel as the words for that,
	// and DefinitionCounts how many effects, triggers and scope types it lists, by their database.
	Dumps            schema.Dumps   `json:"dumps"`
	DumpsLabel       schema.Label   `json:"dumpsLabel"`
	DefinitionCounts map[string]int `json:"definitionCounts"`

	// LoadOrder answers for the game and the mods, with every open text as it is typed.
	LoadOrder *loadorder.LoadOrder `json:"-"`

	game         *install.Game
	cacheFolder  string
	allowedPaths []string // the service's

	// vanilla is what a load order of the game alone is built from.
	vanilla loadorder.BuildOptions

	texts map[string]openText // by folded path

	watch        *files.Watcher
	watchedPaths []string // the paths it watches
}

// A progressReport is told what a job is at, and how many percent of that is done, or -1.
type progressReport func(description string, percent int)

// FindOpenWorkspace returns the workspace that is open, and nil where none is or one is still being
// opened.
func (s *Service) FindOpenWorkspace() *OpenWorkspace { return s.open.Load() }

// OpenWorkspace closes the open workspace and opens another, with the app windows and tabs it had
// when it was left, and returns once that is open. One that is open already is left as it is. The
// open is a job that can be stopped, and where it fails or is stopped no workspace is open.
func (s *Service) OpenWorkspace(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if open := s.open.Load(); open != nil && open.ID == id {
		return nil
	}

	s.closeOpen()

	if err := s.openFromDisk(id); err != nil || s.open.Load() == nil {
		return err
	}

	return s.layout.OpenLayout(id)
}

// CloseWorkspace closes the open workspace, if one is open. Its unsaved texts are lost.
func (s *Service) CloseWorkspace() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.closeOpen()
}

// VerifyOpen returns the open workspace, and an error where none is.
func (s *Service) VerifyOpen() (*OpenWorkspace, error) {
	open := s.open.Load()
	if open == nil {
		return nil, errors.New("no workspace is open")
	}

	return open, nil
}

// openFromDisk opens a workspace from the disk in place of the open one, which may be the same and
// stays open until then, and whose open texts are then kept. Where the open is stopped the open one
// stays as it is, which is no error, and where it fails no workspace is open. The caller holds mu.
func (s *Service) openFromDisk(id string) error {
	workspace, err := s.config.Config().LookupWorkspace(id)
	if err != nil {
		return err
	}

	before := s.open.Load()
	job := app.JobProgress{Title: "Opening " + workspace.Name, CanStop: true}
	if before != nil && before.ID == id {
		// An install PMT does not have is an error of readGame's.
		if kept, _, err := s.lookupInstall(workspace.InstallID); err == nil {
			job.Title = "Scanning " + kept.Name
		}
	}

	err = s.jobs.Run(s.app.Context(), job, func(ctx context.Context, report func(description string, percent int)) error {
		game, err := s.readGame(ctx, *workspace, report)
		if err != nil {
			return err
		}
		if before != nil && before.ID == id {
			game.texts = before.texts
		}

		return s.mountMods(ctx, game, *workspace, report)
	})

	switch {
	case app.IsStopped(err):
		return nil
	case err != nil:
		s.closeOpen()
		s.openErrors.Store(id, err.Error())
		s.app.Event.Emit(EventOpenWorkspaceChanged)

		return err
	}

	if before != nil {
		s.userEdits = nil
		s.closeWatch(before.watch)
	}

	s.openErrors.Delete(id)

	return nil
}

// closeOpen closes the open workspace, if one is open, with its app windows and tabs. The caller
// holds mu.
func (s *Service) closeOpen() {
	open := s.open.Swap(nil)
	if open == nil {
		return
	}

	s.userEdits = nil
	s.closeWatch(open.watch)
	s.app.Event.Emit(EventOpenWorkspaceChanged)
	_ = s.layout.OpenLayout("") // the layout of no workspace reads nothing, so it cannot fail
}

// refreshOpen opens a workspace by the config as it is now, where it is the open one. Only another
// install or another language has the game read again. The caller holds mu.
func (s *Service) refreshOpen(id string) error {
	open := s.open.Load()
	if open == nil || open.ID != id {
		return nil
	}

	workspace, err := s.config.Config().LookupWorkspace(id)
	if err != nil {
		return err
	}

	if workspace.InstallID != open.InstallID || readLanguage(*workspace) != open.vanilla.Languages[0] {
		return s.openFromDisk(id)
	}

	job := app.JobProgress{Title: "Scanning " + workspace.Name}

	return s.jobs.Run(s.app.Context(), job, func(ctx context.Context, report func(description string, percent int)) error {
		return s.mountMods(ctx, open, *workspace, report)
	})
}

// readGame returns an open workspace with the game of a workspace's install and no mod. Of a game
// version that is new to PMT it keeps the snapshot and the patch.
func (s *Service) readGame(ctx context.Context, workspace app.Workspace, report progressReport) (*OpenWorkspace, error) {
	kept, game, err := s.lookupInstall(workspace.InstallID)
	if err != nil {
		return nil, err
	}
	if err := install.VerifyInstall(game, kept.Folder); err != nil {
		return nil, err
	}

	report("Listing the game's files", -1)

	roots, err := install.ListInstallRoots(game, kept.Folder)
	if err != nil {
		return nil, err
	}

	mounts, err := files.Mount(roots)
	if err != nil {
		return nil, err
	}

	report("Reading the game's documentation", -1)

	version := readVersion(game, *kept)
	open := &OpenWorkspace{
		game: game, cacheFolder: s.resolveCacheFolder(kept.ID), allowedPaths: s.allowedPaths,
		DefinitionCounts: map[string]int{},
		vanilla: loadorder.BuildOptions{
			Game: game, Mounts: mounts, InstallVersion: version,
			Languages: slices.Compact([]loc.Language{readLanguage(workspace), loc.BaseLanguage}),
		},
	}

	own := readDumps(game, kept.Folder)
	if err := open.buildSchema(own, s.folders.Patches); err != nil {
		return nil, err
	}

	allRoots := make([]int, len(roots))
	for root := range roots {
		allRoots[root] = root
	}

	open.vanilla.Indexes, err = open.scan(ctx, mounts, allRoots, func(percent int) {
		report("Reading the game's files", percent)
	})
	if err != nil {
		return nil, err
	}

	if err := open.keepSnapshot(own, s.folders.Patches); err != nil {
		s.app.Logger.Error("keep what a game version changed", "game", game.ID, "version", version, "error", err)
	}

	open.Install, open.UpdatedFrom, err = s.setScanned(*kept, version)

	return open, err
}

// buildSchema gives the open workspace the game's schema and patches, given the dumps the game
// wrote and the folder PMT keeps the user's patches in.
func (o *OpenWorkspace) buildSchema(own schema.Dumps, patchesFolder string) error {
	version := o.vanilla.InstallVersion

	patches, err := patch.Read(patchesFolder, o.game.ID)
	if err != nil {
		return err
	}

	dumps := own
	if !own.IsCurrent {
		snapshot, err := patch.ReadSnapshot(patchesFolder, o.game.ID)
		if err != nil {
			return err
		}

		dumps = schema.ResolveDumps(own, schema.Dumps{
			Files: snapshot.Dumps, DumpsState: schema.DumpsSnapshot,
			IsCurrent: snapshot.HasDumps && snapshot.Version.Compare(version) == 0,
		})
	}

	gameSchema, err := schema.Build(o.game, version.String(), dumps.Files, o.vanilla.Mounts.Files, o.cacheFolder)
	if err != nil {
		return err
	}

	for _, database := range []string{schema.Effects, schema.Triggers, schema.ScopeTypes} {
		if declared, ok := gameSchema.Databases[database]; ok {
			o.DefinitionCounts[database] = len(declared.Definitions)
		}
	}

	dumps.Files = nil // the schema holds what they say
	o.vanilla.Schema, o.vanilla.Patches, o.Dumps = gameSchema, patches, dumps
	o.DumpsLabel = gameSchema.DumpsStates[dumps.DumpsState]

	return nil
}

// keepSnapshot keeps the snapshot and the patch of the install's version where PMT has none.
func (o *OpenWorkspace) keepSnapshot(own schema.Dumps, patchesFolder string) error {
	version := o.vanilla.InstallVersion
	if !o.vanilla.Patches.NeedsSnapshot(version, own.IsCurrent) {
		return nil
	}

	var dumps map[string][]byte
	if own.IsCurrent {
		dumps = own.Files
	}

	snapshot := patch.ToSnapshot(version, dumps, o.vanilla.Mounts, o.vanilla.Indexes)

	var err error
	o.vanilla.Patches, err = patch.Write(patchesFolder, o.vanilla.Schema, o.vanilla.Patches, snapshot)

	return err
}

// setScanned keeps in the config which version an install was read on. It returns the install, and
// the version it was on before where that is another.
func (s *Service) setScanned(
	kept app.Install, version install.Version,
) (scanned app.Install, updatedFrom install.Version, err error) {
	isUpdated := kept.Version.String() != version.String()
	if !isUpdated && !kept.ScannedAt.IsZero() {
		return kept, install.Version{}, nil
	}

	if isUpdated {
		updatedFrom = kept.Version
	}

	kept.Version, kept.ScannedAt = version, time.Now()
	err = s.config.Edit(app.SectionInstalls, func(config *app.Config) error {
		edited, err := config.LookupInstall(kept.ID)
		if err == nil {
			*edited = kept
		}

		return err
	})

	return kept, updatedFrom, err
}

// mountMods puts a workspace with the game of an open one in that one's place. The caller holds mu.
func (s *Service) mountMods(
	ctx context.Context, open *OpenWorkspace, workspace app.Workspace, report progressReport,
) error {
	next := *open
	next.Workspace = Workspace{
		Workspace: workspace, Game: open.game.ID,
		Mods: describeMods(open.game, open.Install.Folder, workspace.Mods, open.vanilla),
	}
	next.AgentFolder = resolveAgentFolder(workspace, s.config.Config().Workspaces)

	// The mods are watched before they are read, so that no change on disk is missed: it waits
	// for mu.
	if err := s.watchFolders(&next); err != nil {
		return err
	}

	loadOrder, err := open.buildLoadOrder(ctx, next.Mods, func(percent int) { report("Reading your mods", percent) })
	if err != nil {
		if next.watch != open.watch {
			s.closeWatch(next.watch)
		}

		return err
	}

	if next.watch != open.watch {
		s.closeWatch(open.watch)
	}

	next.LoadOrder = loadOrder
	s.open.Store(&next)
	s.app.Event.Emit(EventOpenWorkspaceChanged)

	return nil
}

// buildLoadOrder returns the load order of the game with mods, with the open texts as they are. It
// scans a mod only where the open workspace has no index of all its files.
func (o *OpenWorkspace) buildLoadOrder(
	ctx context.Context, mods []Mod, report func(percent int),
) (*loadorder.LoadOrder, error) {
	options := o.vanilla
	options.Indexes = slices.Clone(options.Indexes)

	var roots []files.Root
	for _, mod := range mods {
		options.Mods = append(options.Mods, mod.toLoadOrder())
		if !mod.IsMissing {
			roots = append(roots, files.Root{
				Folder: mod.Folder, Origin: mod.ID, Stages: o.game.Stages, ReplacePaths: mod.Descriptor.ReplacePaths,
			})
		}
	}

	var err error
	options.Mounts, err = o.vanilla.Mounts.Mount(roots)
	if err != nil {
		return nil, err
	}

	var unknown []int
	for position := range roots {
		root := len(o.vanilla.Mounts.Roots) + position
		if kept, ok := o.listIndexes(options.Mounts, root); ok {
			options.Indexes = append(options.Indexes, kept...)
		} else {
			unknown = append(unknown, root)
		}
	}

	scanned, err := o.scan(ctx, options.Mounts, unknown, report)
	if err != nil {
		return nil, err
	}

	options.Indexes = append(options.Indexes, scanned...)

	// A scan reads the disk, so the open texts are laid over it after.
	return loadorder.Build(options).Refresh(nil, listDocuments(o.texts)), nil
}

// listIndexes returns the indexes the open workspace has of a root of mounts, and whether they have
// every file that a scan of it would read.
func (o *OpenWorkspace) listIndexes(mounts *files.Mounts, root int) ([]*index.Index, bool) {
	if o.LoadOrder == nil {
		return nil, false
	}

	var indexes []*index.Index
	count := 0
	for _, rootIndex := range o.LoadOrder.Indexes {
		if rootIndex.Root.Origin == mounts.Roots[root].Origin && rootIndex.Root.Folder == mounts.Roots[root].Folder {
			indexes = append(indexes, rootIndex)
			count += len(rootIndex.Files)
		}
	}

	for _, file := range mounts.ListRootFiles(root) {
		if index.IsScanned(file, o.vanilla.Languages) {
			count--
		}
	}

	return indexes, count == 0
}

// scan returns the index of each of the roots of mounts at the given positions. It ends between two
// roots where the context does.
func (o *OpenWorkspace) scan(
	ctx context.Context, mounts *files.Mounts, roots []int, report func(percent int),
) ([]*index.Index, error) {
	total := 0
	for _, root := range roots {
		total += len(mounts.ListRootFiles(root))
	}

	var indexes []*index.Index
	before := 0
	for _, root := range roots {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		size := len(mounts.ListRootFiles(root))
		indexes = append(indexes, index.Scan(o.vanilla.Schema, mounts, root, index.ScanOptions{
			Languages: o.vanilla.Languages, CacheFolder: o.cacheFolder,
			Progress: func(done, count int) { report((before + size*done/count) * 100 / total) },
		}))
		before += size
	}

	return indexes, ctx.Err()
}

// refresh returns the open workspace after changes on disk, with the given open texts.
func (o *OpenWorkspace) refresh(changes []files.FileChange, texts map[string]openText) *OpenWorkspace {
	next := *o
	next.texts = texts
	next.LoadOrder = o.LoadOrder.Refresh(changes, listDocuments(texts))

	return &next
}

func listDocuments(texts map[string]openText) map[string]*document.Document {
	documents := map[string]*document.Document{}
	for foldedPath, text := range texts {
		documents[foldedPath] = text.document
	}

	return documents
}

// watchFolders has an open workspace that is being made watch its mods and its agent folder. It
// keeps the watch it has where that watches the same. The caller holds mu, and closes the watch
// that is no longer used.
func (s *Service) watchFolders(open *OpenWorkspace) error {
	paths := []string{open.AgentFolder}
	for _, mod := range open.Mods {
		if !mod.IsMissing {
			paths = append(paths, mod.Folder)
		}
	}

	slices.Sort(paths)
	if open.watch != nil && slices.Equal(paths, open.watchedPaths) {
		return nil
	}

	var watch *files.Watcher
	watch, err := files.NewWatcher(paths, dotFolders, func(changes []files.FileChange) {
		s.mu.Lock()
		defer s.mu.Unlock()

		open := s.open.Load()
		if open == nil || open.watch != watch {
			return
		}
		changes = slices.DeleteFunc(changes, open.isOwnSave)
		if len(changes) == 0 {
			return
		}

		// The tabs of a file that another program deleted close as those of one PMT deletes.
		var deletes []loadorder.EditPart
		for _, fileChange := range changes {
			if fileChange.Deleted {
				deletes = append(deletes, loadorder.EditPart{Work: loadorder.WorkDelete, Path: fileChange.Path})
			}
		}
		s.followDisk(open, changes, nil, deletes)
	})
	if err != nil {
		return err
	}

	open.watch, open.watchedPaths = watch, paths

	return nil
}

// closeWatch closes a watch in the background, since it may be waiting for mu to report a change.
func (s *Service) closeWatch(watch *files.Watcher) {
	if watch == nil {
		return
	}

	s.closing.Go(func() {
		if err := watch.Close(); err != nil {
			s.app.Logger.Error("stop watching a workspace", "error", err)
		}
	})
}

// followDisk puts an open workspace in place after changes on disk, tells of them and of the
// changes of its texts that came with them, and has the tabs follow them and the parts of the edit
// that made them, nil where no edit did. The caller holds mu.
func (s *Service) followDisk(
	open *OpenWorkspace, fileChanges []files.FileChange, textChanges []TextChange, editParts []loadorder.EditPart,
) {
	texts, diskChanges := open.refreshTexts(fileChanges)
	next := open.refresh(fileChanges, texts)
	s.open.Store(next)

	// A descriptor, a thumbnail or the folder of a mod may be what changed.
	config := s.config.Config()
	workspace, err := config.LookupWorkspace(open.ID)
	if err == nil &&
		!reflect.DeepEqual(describeMods(open.game, open.Install.Folder, workspace.Mods, open.vanilla), open.Mods) {
		err = s.mountMods(s.app.Context(), next, *workspace, func(string, int) {})
	}
	if err != nil {
		s.app.Logger.Error("follow the files of the workspace", "error", err)
	}

	s.sendTextChanges(slices.Concat(textChanges, diskChanges), editParts)
	s.app.Event.Emit(EventFilesChanged, FilesChange{IsOnDisk: true})
}
