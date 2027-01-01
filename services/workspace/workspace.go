// Package workspace holds the one open workspace: a game install and the mods being edited, in
// load order. It also manages recorded installs, workspaces and mods, reads, writes and serves
// workspace files, tracks agent file reviews, and loads the game's patches for the open workspace.
//
// Opening a workspace loads the install's schema and index from a cache folder (or builds and
// writes them), scans the mods on top, and watches their folders. Every service calls
// [Service.OpenWorkspace] for a consistent [Workspace] snapshot carrying its current mod
// [index.Index], load order and patches.
//
// The game's own files and external mods (including Steam Workshop copies) are read-only. Errors
// encountered during background file watching or post-open install-record updates are passed over
// or emitted as [EventFailed] / [EventFileChanged] rather than crashing the app.
package workspace

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/engine/loc"
	"paradox-modding-tools/internal/engine/schema"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/program"
	"paradox-modding-tools/services/app"
)

// FileChange is a file of the open workspace that changed or was deleted on disk.
type FileChange struct {
	Path    string `json:"path"`
	Deleted bool   `json:"deleted"`

	// Descriptor is true for a mod's descriptor file.
	Descriptor bool `json:"descriptor"`

	// Root is true for the agent folder itself.
	Root bool `json:"root"`
}

// Service manages recorded installs and workspaces and holds the one open Workspace.
type Service struct {
	Config *app.ConfigFile
	Jobs   *app.Jobs

	// Build is PMT's release version, which names the install caches.
	Build string

	// ListRunningAgents names the agents with a session that runs in a folder.
	ListRunningAgents func(folder string) []string

	mu    sync.Mutex
	state *workspaceState

	// opening is true while a workspace that the user picked opens, all of which holds mu.
	opening atomic.Bool

	deleted sync.Map // a deletedMod by the path of its folder in PMT's trash
}

// State summarizes the open workspace, empty but for ColorSlots while none is open.
type State struct {
	// ColorSlots lists the theme's color slots a mod picks from.
	ColorSlots []string `json:"colorSlots"`

	Open     bool             `json:"open"`
	ID       string           `json:"id"`
	Game     *game.Game       `json:"game"`
	Install  Install          `json:"install"`
	Dumps    lang.SourceState `json:"dumps"`
	Effects  int              `json:"effects"`
	Triggers int              `json:"triggers"`
	Scopes   int              `json:"scopes"`
}

// Install is a recorded install as the game's files are now. Its Version is "" while none is known.
type Install struct {
	app.Install

	// Found is true while the install's folder is there.
	Found bool `json:"found"`

	// NamesVersion is true where the game's files name the Version, so that none can be typed.
	NamesVersion bool `json:"namesVersion"`

	// UpdatedSince is true for an install that was updated after its Version was last known.
	UpdatedSince bool `json:"updatedSince"`
}

// ListedWorkspace is one recorded workspace as the pages list it.
type ListedWorkspace struct {
	Record  app.Workspace `json:"record"`
	Install Install       `json:"install"`
	Game    *game.Game    `json:"game"`
	Mods    []Mod         `json:"mods"`

	// UpdatedFrom is the game's version when the user last left the workspace, or "" where the game
	// was not updated since.
	UpdatedFrom string `json:"updatedFrom"`

	AgentFolder        string `json:"agentFolder"`
	DefaultAgentFolder string `json:"defaultAgentFolder"`
}

// OwnFolders are the folders on the disk that a workspace alone uses, each "" where there is none.
type OwnFolders struct {
	Agents     string `json:"agents"`
	Collection string `json:"collection"`
}

// RenamedFolder is a workspace's own folder that got another path.
type RenamedFolder struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// OriginAgentFolder is the origin of files inside the agent folder that belong to no mod.
const OriginAgentFolder = "agentFolder"

// Events sent by the workspace service.
const (
	EventOpened         = "workspace:opened"
	EventFailed         = "workspace:failed"
	EventClosed         = "workspace:closed"
	EventInstallScanned = "workspace:install-scanned"
	EventFileChanged    = "workspace:file-changed"
	EventOrderChanged   = "workspace:order-changed" // no data, once a new order or choice of loaded mods is in force
	EventTextChanged    = "workspace:text-changed"  // the path of a file whose buffer changed or closed
	EventGameExited     = "workspace:game-exited"
	EventReviewChanged  = "workspace:review-changed"
	EventFolderRenamed  = "workspace:folder-renamed" // a workspace's own folder, open or not
)

// The folders in a workspace's own folder.
const (
	agentNotesFolder = "agent_notes"
	collectionFolder = "collection"
)

func init() {
	application.RegisterEvent[string](EventOpened)
	application.RegisterEvent[string](EventFailed)
	application.RegisterEvent[struct{}](EventClosed)
	application.RegisterEvent[string](EventInstallScanned)
	application.RegisterEvent[[]FileChange](EventFileChanged)
	application.RegisterEvent[struct{}](EventOrderChanged)
	application.RegisterEvent[string](EventTextChanged)
	application.RegisterEvent[bool](EventGameExited)
	application.RegisterEvent[string](EventReviewChanged)
	application.RegisterEvent[RenamedFolder](EventFolderRenamed)
}

// ServiceShutdown closes the open workspace. One that is still opening ends with PMT.
func (s *Service) ServiceShutdown() error {
	if s.mu.TryLock() {
		defer s.mu.Unlock()

		s.recordClosed(time.Now())
		s.closeOpen()
	}

	return nil
}

// ListGames returns the supported games in display order.
func (s *Service) ListGames() []game.Game {
	return game.ListGames()
}

// ListInstalls returns every recorded install of gameID.
func (s *Service) ListInstalls(gameID string) []Install {
	row := game.LookupGame(gameID)
	installs := []Install{}
	for _, install := range s.Config.Config().Installs {
		if row != nil && install.Game == gameID {
			installs = append(installs, readInstall(s.Config.Folders.Documents, row, install))
		}
	}

	return installs
}

// ListReadyInstalls returns the ids of recorded installs whose schema and index caches exist.
func (s *Service) ListReadyInstalls() []string {
	folders := s.Config.Folders
	ready := []string{}
	for _, install := range s.Config.Config().Installs {
		row := game.LookupGame(install.Game)
		if row == nil {
			continue
		}

		version := resolveVersion(folders.Documents, row, install.Path)
		folder, err := resolveCaches(folders, row, install.Path, version, s.Build)
		if err != nil {
			continue
		}

		_, schemaErr := os.Stat(filepath.Join(folder, schemaFile))
		_, indexErr := os.Stat(filepath.Join(folder, indexFile))
		if schemaErr == nil && indexErr == nil {
			ready = append(ready, install.ID)
		}
	}

	return ready
}

// DetectInstalls finds a game's installs on this machine.
func (s *Service) DetectInstalls(gameID string) []game.DetectedInstall {
	row := game.LookupGame(gameID)
	if row == nil {
		return nil
	}

	return row.FindInstalls(s.Config.Folders.Documents)
}

// AddInstall records an install of a game, filling a missing name. Where the game's files name no
// version, the given one holds until the install is updated.
func (s *Service) AddInstall(gameID, path, name, version string) (app.Install, error) {
	row := game.LookupGame(gameID)
	if row == nil {
		return app.Install{}, fmt.Errorf("the game %s is not supported", gameID)
	}

	install := readInstall(s.Config.Folders.Documents, row, app.Install{
		ID:        rand.Text(),
		Game:      gameID,
		Name:      cmp.Or(name, row.Name),
		Path:      path,
		Version:   version,
		VersionAt: game.ReadInstallUpdatedAt(path),
	}).Install
	err := s.Config.Update("installs", func(records *app.Config) error {
		records.Installs = append(records.Installs, install)

		return nil
	})

	return install, err
}

// UpdateInstall moves an install to another folder and reads its version there.
func (s *Service) UpdateInstall(id, path string) error {
	if !files.IsFolder(path) {
		return fmt.Errorf("%s is not a folder", path)
	}

	return s.changeInstall(id, func(install *app.Install) {
		install.Path, install.Version, install.VersionAt = path, "", time.Time{}
	})
}

// SetInstallVersion records the version that the user typed for an install, or forgets it if it
// is "". It holds while the game's files name none, until the install is updated.
func (s *Service) SetInstallVersion(id, version string) error {
	return s.changeInstall(id, func(install *app.Install) {
		install.Version, install.VersionAt = version, game.ReadInstallUpdatedAt(install.Path)
	})
}

// changeInstall changes the record of an install, reopening any open workspace using it.
func (s *Service) changeInstall(id string, change func(install *app.Install)) error {
	err := s.Config.Update("installs", func(records *app.Config) error {
		position := slices.IndexFunc(records.Installs, func(install app.Install) bool {
			return install.ID == id
		})
		if position < 0 {
			return fmt.Errorf("the install %s is not recorded", id)
		}

		install := &records.Installs[position]
		row := game.LookupGame(install.Game)
		if row == nil {
			return fmt.Errorf("the game %s is not supported", install.Game)
		}

		change(install)
		*install = readInstall(s.Config.Folders.Documents, row, *install).Install

		return nil
	})
	if err == nil {
		s.reopen(func(record app.Workspace) bool { return record.Install == id })
	}

	return err
}

// ListLanguages returns an install's localization languages.
func (s *Service) ListLanguages(installID string) ([]loc.Language, error) {
	install, row, err := findInstall(s.Config.Config(), installID)
	if err != nil {
		return nil, err
	}

	rel, _ := findLocalizationFolder(row)
	locPath := filepath.Join(install.Path, game.ScriptRoot, filepath.FromSlash(rel))
	children, _ := os.ReadDir(locPath)
	languages := []loc.Language{}
	for _, child := range children {
		if child.IsDir() && loc.IsLanguage(child.Name()) {
			languages = append(languages, loc.Language{
				Folder: child.Name(),
				Label:  loc.DescribeLanguage(child.Name()),
				Base:   child.Name() == loc.BaseLanguage,
			})
		}
	}

	return languages, nil
}

// DeleteInstall removes an install's record when no workspace uses it.
func (s *Service) DeleteInstall(id string) error {
	return s.Config.Update("installs", func(records *app.Config) error {
		inUse := slices.ContainsFunc(records.Workspaces, func(record app.Workspace) bool {
			return record.Install == id
		})
		if inUse {
			return fmt.Errorf("a workspace uses the install %s", id)
		}

		records.Installs = slices.DeleteFunc(records.Installs, func(install app.Install) bool {
			return install.ID == id
		})

		return nil
	})
}

// RescanInstall deletes an install's caches so its next open scans it again.
func (s *Service) RescanInstall(id string) error {
	records := s.Config.Config()
	install, row, err := findInstall(records, id)
	if err != nil {
		return err
	}

	folders := s.Config.Folders
	version := resolveVersion(folders.Documents, row, install.Path)
	folder, err := resolveCaches(folders, row, install.Path, version, s.Build)
	if err != nil {
		return err
	}

	if err := os.RemoveAll(folder); err != nil {
		return err
	}

	s.reopen(func(record app.Workspace) bool { return record.Install == id })

	return nil
}

func (s *Service) reopen(matches func(record app.Workspace) bool) {
	s.mu.Lock()
	if s.state != nil {
		ws := s.state.current.Load()
		if record, _, _, err := findRecords(s.Config.Config(), ws.ID); err == nil && matches(record) {
			s.open(record.ID)

			return
		}
	}

	s.mu.Unlock()
}

// ResetData closes the open workspace and clears every workspace, install record, layout and
// cache. The workspaces' own folders stay.
func (s *Service) ResetData() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.closeOpen()

	err := s.Config.Update("", func(records *app.Config) error {
		records.Installs, records.Workspaces = nil, nil

		return nil
	})
	if err != nil {
		return err
	}

	return errors.Join(
		removeChildren(s.Config.Folders.Cache, ""), os.RemoveAll(s.Config.Folders.Layouts),
	)
}

// ListWorkspaces returns every recorded workspace with its install and mods.
func (s *Service) ListWorkspaces() []ListedWorkspace {
	records := s.Config.Config()
	openID := ""
	var order []Mod
	if ws, err := s.OpenWorkspace(); err == nil {
		openID, order = ws.ID, ws.Order
	}

	documents := s.Config.Folders.Documents
	workspaces := make([]ListedWorkspace, len(records.Workspaces))
	for position, record := range records.Workspaces {
		install, row, _ := findInstall(records, record.Install)
		folder := resolveFolder(documents, record, records.Workspaces)
		workspaces[position] = ListedWorkspace{
			Record:             record,
			Game:               row,
			AgentFolder:        resolveAgentFolder(documents, record, records.Workspaces),
			DefaultAgentFolder: filepath.Join(folder, agentNotesFolder),
		}
		if row == nil {
			continue
		}

		listed := &workspaces[position]
		listed.Install = readInstall(documents, row, install)
		mods := readMods(row, listed.Install.Version, record.Mods)
		for modPosition, mod := range mods {
			if loaded, err := LookupMod(order, mod.ID); err == nil && record.ID == openID {
				mods[modPosition].Start, mods[modPosition].Judged = loaded.Start, loaded.Judged
			}
		}

		listed.Mods = mods
		listed.markUpdates()
	}

	return workspaces
}

// markUpdates marks what is newer than when the user last left the workspace. A mod that was added
// since is not.
func (l *ListedWorkspace) markUpdates() {
	closed := l.Record.Closed
	if closed == nil {
		return
	}

	version := l.Install.Version
	if closed.Version != "" && version != "" && (l.Install.UpdatedSince || version != closed.Version) {
		l.UpdatedFrom = closed.Version
	}

	for position := range l.Mods {
		mod := &l.Mods[position]
		before, isKnown := closed.WorkshopTimes[mod.ID]
		mod.Updated = isKnown && !mod.UpdatedAt.IsZero() && !mod.UpdatedAt.Equal(before)
	}
}

// resolveFolder returns a workspace's own folder: the one recorded, or one of its name that no
// other workspace has or keeps its agents in.
func resolveFolder(documents string, record app.Workspace, records []app.Workspace) string {
	if record.Folder != "" {
		return record.Folder
	}

	return nameFolder(documents, record, records, func(string) bool { return false })
}

// nameFolder returns the folder of a workspace's name, with a number where another workspace has
// that folder or keeps its agents in it, or where isTaken says so.
func nameFolder(
	documents string, record app.Workspace, records []app.Workspace, isTaken func(folder string) bool,
) string {
	name := cmp.Or(files.ToSlug(record.Name), record.ID)
	base := filepath.Join(documents, "Paradox Modding Tools", name)
	folder := base
	isOfOther := func(other app.Workspace) bool {
		return other.ID != record.ID &&
			(files.FoldPath(other.Folder) == files.FoldPath(folder) || files.IsWithin(folder, other.AgentFolder))
	}
	for number := 2; slices.ContainsFunc(records, isOfOther) || isTaken(folder); number++ {
		folder = fmt.Sprintf("%s (%d)", base, number)
	}

	return folder
}

func resolveAgentFolder(documents string, record app.Workspace, records []app.Workspace) string {
	folder := resolveFolder(documents, record, records)

	return cmp.Or(record.AgentFolder, filepath.Join(folder, agentNotesFolder))
}

func resolveCollectionFolder(
	documents string, record app.Workspace, records []app.Workspace,
) string {
	return filepath.Join(resolveFolder(documents, record, records), collectionFolder)
}

// RecordFolder records the open workspace's own folder, before the first write in it.
//
//wails:ignore
func (s *Service) RecordFolder() error {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return err
	}

	records := s.Config.Config()
	record, _, _, err := findRecords(records, ws.ID)
	if err != nil || record.Folder != "" {
		return err
	}

	return s.UpdateRecord(ws.ID, func(record *app.Workspace) error {
		record.Folder = resolveFolder(s.Config.Folders.Documents, *record, records.Workspaces)

		return nil
	})
}

// CreateAgentFolder returns the open workspace's agent folder, creating and recording it when
// missing.
//
//wails:ignore
func (s *Service) CreateAgentFolder() (string, error) {
	if err := s.RecordFolder(); err != nil {
		return "", err
	}

	ws, err := s.OpenWorkspace()
	if err != nil {
		return "", err
	}

	folder := ws.AgentFolder
	isNew := !files.IsFolder(folder)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return "", err
	}

	ws.watchAgentFolder()
	if isNew {
		ws.reportAgentFolder(folder)
	}

	return folder, nil
}

func (w *Workspace) reportAgentFolder(path string) {
	current := w.Current()
	if current.AgentFolder == "" || files.FoldPath(path) != files.FoldPath(current.AgentFolder) {
		return
	}

	current.watchAgentFolder()
	change := FileChange{
		Path:    current.AgentFolder,
		Deleted: !files.IsFolder(current.AgentFolder),
		Root:    true,
	}
	application.Get().Event.Emit(EventFileChanged, []FileChange{change})
}

// CreateWorkspace records a workspace with mods, makes those that are new, and returns the record,
// which has them in the order given. After an error nothing is recorded, and the disk is as it was.
func (s *Service) CreateWorkspace(
	name, installID, language string, mods []AddedMod,
) (app.Workspace, error) {
	record := app.Workspace{
		ID:           rand.Text(),
		Name:         strings.TrimSpace(name),
		Install:      installID,
		Language:     language,
		IgnoredPairs: [][2]string{},
	}
	made := madeFiles{launchers: map[string][]byte{}}
	err := s.Config.Update("workspaces", func(records *app.Config) error {
		isTaken := slices.ContainsFunc(records.Workspaces, func(other app.Workspace) bool {
			return strings.EqualFold(strings.TrimSpace(other.Name), record.Name)
		})
		if isTaken {
			return fmt.Errorf("there is a workspace named %s already; pick another name", record.Name)
		}

		install, row, err := findInstall(*records, installID)
		if err != nil {
			return err
		}

		record.Mods, err = made.addMods(s.Config.Folders.Documents, row, install, nil, mods)
		records.Workspaces = append(records.Workspaces, record)

		return err
	})
	if err != nil {
		return app.Workspace{}, made.takeBack(err)
	}

	return record, nil
}

// UpdateWorkspace replaces a workspace's editable record fields while preserving its mods, settings
// and ignored pairs. Another name renames the workspace's own folder too and emits
// EventFolderRenamed. Where a program holds the folder, nothing changes.
func (s *Service) UpdateWorkspace(workspace app.Workspace) error {
	records := s.Config.Config()
	var renamed RenamedFolder
	err := s.UpdateRecord(workspace.ID, func(record *app.Workspace) error {
		if workspace.AgentFolder != record.AgentFolder {
			if err := verifyAgentFolder(workspace.AgentFolder, record.Mods); err != nil {
				return err
			}
		}

		workspace.Mods = record.Mods
		workspace.Folder = record.Folder
		workspace.Settings = record.Settings
		workspace.IgnoredPairs = record.IgnoredPairs
		workspace.Closed = record.Closed
		if workspace.Closed != nil && workspace.Install != record.Install {
			workspace.Closed.Version = "" // another install is no update
		}

		if workspace.Name != record.Name {
			var err error
			if renamed, err = s.renameFolder(records, *record, workspace.Name); err != nil {
				return fmt.Errorf("the workspace keeps its name: %w", err)
			}

			workspace.Folder = renamed.To
			if files.IsWithin(renamed.From, workspace.AgentFolder) {
				rel, _ := files.ToRelativePath(renamed.From, workspace.AgentFolder)
				workspace.AgentFolder = files.Join(renamed.To, rel)
			}
		}

		*record = workspace

		return nil
	})
	if renamed.From == "" {
		return err
	}

	if err != nil {
		return errors.Join(err, s.moveOwn(workspace.ID, renamed.To, renamed.From))
	}

	application.Get().Event.Emit(EventFolderRenamed, renamed)

	return nil
}

// renameFolder gives a workspace's own folder the name that the workspace gets, unless it holds a
// mod or another workspace's agents. From is "" where nothing moved, and To where there is no
// folder yet.
func (s *Service) renameFolder(
	records app.Config, record app.Workspace, name string,
) (RenamedFolder, error) {
	documents := s.Config.Folders.Documents
	source := resolveFolder(documents, record, records.Workspaces)
	if !files.IsFolder(source) {
		return RenamedFolder{}, nil
	}

	record.Name = name
	target := nameFolder(documents, record, records.Workspaces, func(folder string) bool {
		_, err := os.Lstat(folder)

		return err == nil && files.FoldPath(folder) != files.FoldPath(source)
	})
	isShared := describeSharing(documents, records, record.ID, source) != ""
	if isShared || files.FoldPath(target) == files.FoldPath(source) {
		return RenamedFolder{To: source}, nil
	}

	if agents := s.ListRunningAgents(source); len(agents) > 0 {
		return RenamedFolder{}, fmt.Errorf(
			"close the sessions of %s first, which run in %s", strings.Join(agents, " and "), source,
		)
	}

	if err := s.moveOwn(record.ID, source, target); err != nil {
		return RenamedFolder{}, fmt.Errorf(
			"its folder cannot be renamed while a program, such as a shell, is in it: %w", err,
		)
	}

	return RenamedFolder{From: source, To: target}, nil
}

// moveOwn moves the own folder of a workspace, which is open or not.
func (s *Service) moveOwn(id, source, target string) error {
	if ws, err := s.OpenWorkspace(); err == nil && ws.ID == id {
		return ws.state.watcher.Move(source, target)
	}

	return move(source, target)
}

func verifyAgentFolder(folder string, mods []app.Mod) error {
	switch {
	case slices.ContainsFunc(mods, func(mod app.Mod) bool { return files.IsWithin(mod.Folder, folder) }):
		return errors.New("the agent folder cannot be a mod's folder or inside one: the game would load what agents write")

	case files.IsWithin(os.TempDir(), folder):
		return errors.New("the agent folder cannot be under the system's Temp folder: Claude reads no instructions there")
	}

	return nil
}

// UpdateRecord mutates a workspace's record, reopening it if its open inputs changed or refreshing
// its live mod descriptors, load order and agent folder otherwise.
//
//wails:ignore
func (s *Service) UpdateRecord(workspaceID string, change func(record *app.Workspace) error) error {
	reopens := false
	err := s.Config.Write(func(records *app.Config) error {
		position := slices.IndexFunc(records.Workspaces, func(record app.Workspace) bool {
			return record.ID == workspaceID
		})
		if position < 0 {
			return fmt.Errorf("the workspace %s is not recorded", workspaceID)
		}

		key := makeOpenKey(records.Workspaces[position])
		if err := change(&records.Workspaces[position]); err != nil {
			return err
		}

		reopens = makeOpenKey(records.Workspaces[position]) != key

		return nil
	})
	if err != nil {
		return err
	}

	if !reopens {
		s.refreshOpen(workspaceID)
	}

	// The frontend reads the open workspace again as soon as it hears of the record.
	application.Get().Event.Emit(app.EventConfigChanged, "workspaces")
	if reopens {
		s.reopen(func(record app.Workspace) bool { return record.ID == workspaceID })
	}

	return nil
}

func (s *Service) refreshOpen(workspaceID string) {
	ws, err := s.OpenWorkspace()
	if err != nil || ws.ID != workspaceID {
		return
	}

	records := s.Config.Config()
	if record, _, _, err := findRecords(records, workspaceID); err == nil {
		ws.storeFolders(s.Config.Folders.Documents, record, records.Workspaces)
		ws.Current().watchAgentFolder()
	}

	if s.applyRecord(ws) {
		application.Get().Event.Emit(EventOrderChanged, struct{}{})
	}
}

// applyRecord puts the recorded mods of ws in force, and reports whether their order or which of
// them are loaded changed.
func (s *Service) applyRecord(ws *Workspace) bool {
	ws.state.mu.Lock()
	defer ws.state.mu.Unlock()

	// It is read under the lock, so that the last of two records written at once stays in force.
	record, _, _, err := findRecords(s.Config.Config(), ws.ID)

	return err == nil && ws.putModsLocked(record.Mods)
}

// makeOpenKey returns what a workspace is opened from. The order of its mods is no part of it.
func makeOpenKey(record app.Workspace) string {
	mods := make([]string, len(record.Mods))
	for position, mod := range record.Mods {
		mods[position] = mod.ID + "\x00" + mod.Folder
	}

	slices.Sort(mods)

	return strings.Join(append(mods, record.Install, record.Language), "\x00")
}

// FindOwnFolders returns what [Service.DeleteWorkspace] can move to PMT's trash.
func (s *Service) FindOwnFolders(id string) OwnFolders {
	return findOwnFolders(s.Config.Folders.Documents, s.Config.Config(), id)
}

func findOwnFolders(documents string, records app.Config, id string) OwnFolders {
	// Without a record of its own folder, the one of its name may be an earlier workspace's.
	record, _, _, _ := findRecords(records, id)
	folders := OwnFolders{Agents: record.AgentFolder}
	if record.Folder != "" {
		folders.Agents = resolveAgentFolder(documents, record, records.Workspaces)
		folders.Collection = resolveCollectionFolder(documents, record, records.Workspaces)
	}

	for _, folder := range []*string{&folders.Agents, &folders.Collection} {
		if !files.IsFolder(*folder) {
			*folder = ""
		}
	}

	return folders
}

// DeleteWorkspace removes a workspace's record and layout, and moves its own folders to PMT's trash
// where withFolders is set. It returns why it kept one of them, or "".
func (s *Service) DeleteWorkspace(id string, withFolders bool) (string, error) {
	s.mu.Lock()
	if s.state != nil && s.state.current.Load().ID == id {
		s.closeOpen()
	}
	s.mu.Unlock()

	records := s.Config.Config()
	err := s.Config.Update("workspaces", func(next *app.Config) error {
		next.Workspaces = slices.DeleteFunc(next.Workspaces, func(record app.Workspace) bool {
			return record.ID == id
		})

		return nil
	})
	if err != nil {
		return "", err
	}

	// A workspace that never opened has no layout.
	_ = os.Remove(app.ResolveLayout(s.Config.Folders, id))
	if !withFolders {
		return "", nil
	}

	documents := s.Config.Folders.Documents
	folders := findOwnFolders(documents, records, id)
	var kept []string
	for _, folder := range []string{folders.Agents, folders.Collection} {
		if folder == "" {
			continue
		}

		if reason := describeSharing(documents, records, id, folder); reason != "" {
			kept = append(kept, reason)
		} else if moveErr := move(folder, s.trashPath(folder)); moveErr != nil {
			err = errors.Join(err, moveErr)
		}
	}

	// It goes only when it is empty.
	if record, _, _, _ := findRecords(records, id); record.ID != "" {
		_ = os.Remove(resolveFolder(documents, record, records.Workspaces))
	}

	return strings.Join(kept, "\n"), err
}

// describeSharing says why a workspace's folder has to stay where it is, or "" where it can go.
func describeSharing(documents string, records app.Config, id, folder string) string {
	for _, record := range records.Workspaces {
		sharesMod := slices.ContainsFunc(record.Mods, func(mod app.Mod) bool {
			return files.IsWithin(mod.Folder, folder) || files.IsWithin(folder, mod.Folder)
		})
		if sharesMod {
			return fmt.Sprintf("PMT kept the folder %s, since it holds a mod's files or is part of a mod.", folder)
		}

		otherFolder := resolveAgentFolder(documents, record, records.Workspaces)
		if record.ID != id && files.IsWithin(folder, otherFolder) {
			return fmt.Sprintf("PMT kept the folder %s, since another workspace's agents start in it.", folder)
		}
	}

	return ""
}

// Open opens a workspace in the background, closing any open one first, and emits EventOpened or
// EventFailed.
func (s *Service) Open(workspaceID string) {
	// Who leaves a workspace while it opens has not seen what was updated in it.
	wasOpening := s.opening.Load()
	s.mu.Lock()
	if s.state != nil && s.state.current.Load().ID == workspaceID {
		s.mu.Unlock()
		application.Get().Event.Emit(EventOpened, workspaceID)

		return
	}

	if !wasOpening {
		s.recordClosed(time.Now())
	}

	s.opening.Store(true)
	s.open(workspaceID)
}

func (s *Service) open(workspaceID string) {
	s.closeOpen()
	go func() {
		defer s.mu.Unlock()
		defer s.opening.Store(false)

		pmt := application.Get()
		var ws *Workspace
		job := app.Job{Kind: app.JobScan, Title: "Opening the workspace"}
		err := s.Jobs.Run(job, func(report func(step string, percent int)) error {
			var err error
			ws, err = s.openWorkspace(workspaceID, report, func(changes []FileChange) {
				pmt.Event.Emit(EventFileChanged, changes)
			})

			return err
		})
		if err != nil {
			pmt.Event.Emit(EventFailed, err.Error())

			return
		}

		s.state = ws.state
		_ = s.updateInstall(ws)
		pmt.Event.Emit(EventOpened, workspaceID)
	}()
}

func (s *Service) updateInstall(ws *Workspace) error {
	_, install, row, err := findRecords(s.Config.Config(), ws.ID)
	if err != nil {
		return err
	}

	stat, err := os.Stat(filepath.Join(ws.caches, indexFile))
	if err != nil {
		return err
	}

	latest := readInstall(s.Config.Folders.Documents, row, install)
	scannedAt := stat.ModTime()
	scanned := !install.ScannedAt.Equal(scannedAt)
	if !scanned && latest.VersionAt.Equal(install.VersionAt) {
		return nil
	}

	err = s.Config.Update("installs", func(records *app.Config) error {
		for position := range records.Installs {
			if record := &records.Installs[position]; record.ID == install.ID {
				record.Version, record.VersionAt = latest.Version, latest.VersionAt
				record.ScannedAt = scannedAt
			}
		}

		return nil
	})
	if err == nil && scanned {
		application.Get().Event.Emit(EventInstallScanned, install.ID)
	}

	return err
}

// recordClosed records how the open workspace is as the user leaves it. The caller holds mu. Where
// it cannot be written, the next opening is compared with the one before.
func (s *Service) recordClosed(at time.Time) {
	if s.state == nil {
		return
	}

	id := s.state.current.Load().ID
	_ = s.Config.Write(func(records *app.Config) error {
		record, install, row, err := findRecords(*records, id)
		if err != nil {
			return err
		}

		closed := &app.Closed{At: at, WorkshopTimes: map[string]time.Time{}}
		known := readInstall(s.Config.Folders.Documents, row, install)
		if !known.UpdatedSince {
			closed.Version = known.Version
		}

		for _, mod := range readMods(row, known.Version, record.Mods) {
			updatedAt := mod.UpdatedAt
			// Steam's file may be unreadable while Steam writes it.
			if updatedAt.IsZero() && record.Closed != nil {
				updatedAt = record.Closed.WorkshopTimes[mod.ID]
			}

			if !updatedAt.IsZero() {
				closed.WorkshopTimes[mod.ID] = updatedAt
			}
		}

		for position := range records.Workspaces {
			if records.Workspaces[position].ID == id {
				records.Workspaces[position].Closed = closed
			}
		}

		return nil
	})
}

func (s *Service) closeOpen() {
	if s.state == nil {
		return
	}

	s.state.current.Load().Close()
	s.state = nil
	application.Get().Event.Emit(EventClosed, struct{}{})
}

// OpenWorkspace returns the current open Workspace snapshot, or an error if none is open.
//
//wails:ignore
func (s *Service) OpenWorkspace() (*Workspace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.state == nil {
		return nil, errors.New("no workspace is open")
	}

	return s.state.current.Load(), nil
}

// OpenWorkspaceFor returns the open workspace as the file at filePath is judged in it, which for a
// file of a disabled mod has that mod loaded.
//
//wails:ignore
func (s *Service) OpenWorkspaceFor(filePath string) (*Workspace, error) {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return nil, err
	}

	return ws.SeeFrom(ws.Locate(filePath).Origin), nil
}

// State returns the state summary of the open workspace.
func (s *Service) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.state == nil {
		return State{ColorSlots: colorSlots}
	}

	ws := s.state.current.Load()
	_, install, _, _ := findRecords(s.Config.Config(), ws.ID)
	count := func(database string) int { return len(ws.Schema.ListKeys(database)) }

	return State{
		ColorSlots: colorSlots,
		Open:       true,
		ID:         ws.ID,
		Game:       ws.Game,
		Install:    readInstall(s.Config.Folders.Documents, ws.Game, install),
		Dumps:      ws.Schema.Dumps,
		Effects:    count(lang.EffectsDatabase),
		Triggers:   count(lang.TriggersDatabase),
		Scopes:     count(lang.ScopeTypesDatabase),
	}
}

// LookupMod returns a mod of the open workspace by id.
//
//wails:ignore
func (s *Service) LookupMod(modID string) (Mod, error) {
	return LookupMod(s.ListMods(), modID)
}

// LookupModFolder is LookupMod with an error for a mod whose folder is missing.
//
//wails:ignore
func (s *Service) LookupModFolder(modID string) (Mod, error) {
	mod, err := s.LookupMod(modID)
	if err == nil && mod.Broken {
		err = fmt.Errorf("the folder of the mod %s is missing", modID)
	}

	return mod, err
}

// ResolveFolder returns the folder a shell or completion agent starts in, paired with its mod id.
//
//wails:ignore
func (s *Service) ResolveFolder(path string) (string, string) {
	mods := s.ListMods()
	if path != "" {
		if mod, err := LookupMod(mods, s.Locate(path).Origin); err == nil && !mod.Broken {
			return mod.Folder, mod.ID
		}
	}

	for _, mod := range mods {
		if !mod.Broken {
			return mod.Folder, mod.ID
		}
	}

	home, _ := os.UserHomeDir()

	return home, ""
}

// ownPlayset begins the name of each playset that Launch writes.
const ownPlayset = "PMT: "

// Launch starts the game with its debug flag, and with the open workspace's mods or with none, and
// emits EventGameExited when it closes.
func (s *Service) Launch(withMods bool) error {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return err
	}

	programPath, args, ok := ws.Game.ResolveProgram(ws.InstallPath)
	if !ok {
		return fmt.Errorf("%s cannot be started on this system", ws.Game.Name)
	}

	if err := s.writeLoadOrder(ws, programPath, withMods); err != nil {
		return err
	}

	process, err := program.Start(context.Background(), program.Program{
		Path:       programPath,
		Args:       args,
		Folder:     filepath.Dir(programPath),
		Variables:  []string{"SteamAppId=" + strconv.Itoa(ws.Game.SteamAppID)},
		IsDetached: true,
	})
	if err != nil {
		return err
	}

	knownDumps := ws.Schema.Dumps.WrittenAt
	go func() {
		_ = process.Wait()
		dumpsAt, err := schema.FindDumpsAt(
			ws.Game.FindDumpFolders(s.Config.Folders.Documents, ws.InstallPath),
		)
		application.Get().Event.Emit(EventGameExited, err == nil && dumpsAt.After(knownDumps))
		s.reopenUpdated(ws)
	}()

	return nil
}

// reopenUpdated opens ws again if its install is of another version than it was opened with. The
// log of a run is the first to name the version of some games.
func (s *Service) reopenUpdated(ws *Workspace) {
	version := resolveVersion(s.Config.Folders.Documents, ws.Game, ws.InstallPath)
	if version != ws.Schema.Version {
		s.reopen(func(record app.Workspace) bool { return record.ID == ws.ID })
	}
}

// writeLoadOrder writes the mods the game starts with. It refuses while the launcher or the game at
// programPath runs, since either writes the same file.
func (s *Service) writeLoadOrder(ws *Workspace, programPath string, withMods bool) error {
	const launcher = "Paradox Launcher"

	switch {
	case program.IsRunning(launcher):
		return fmt.Errorf("close the %s first: it and PMT both write the mods that the game loads", launcher)

	case program.IsRunning(strings.TrimSuffix(filepath.Base(programPath), ".exe")):
		return fmt.Errorf("close %s first: it is running already", ws.Game.Name)
	}

	userFolder := ws.Game.FindUserDataFolder(s.Config.Folders.Documents, ws.InstallPath)
	if !withMods {
		return ws.Game.WriteLoadOrder(userFolder, ownPlayset+"without mods", nil)
	}

	var folders []string
	for _, mod := range ws.ListLoaded() {
		folders = append(folders, mod.Folder)
	}

	record, _, _, err := findRecords(s.Config.Config(), ws.ID)
	if err != nil {
		return err
	}

	return ws.Game.WriteLoadOrder(userFolder, ownPlayset+record.Name, folders)
}
