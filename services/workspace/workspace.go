// Package workspace is the service of the installs, the workspaces and the one that is open.
//
// The pages that set a workspace up are given the games, the installs and the workspaces with
// their mods, by the calls that list them, and change them by those that create, save and delete
// them. All of that is in the config, so [app.EventConfigChanged] tells of each change. A new
// workspace is filled from [Service.ListKnownMods] and [Service.ListPlaysets], and the question
// before an install or all of PMT's own files are deleted lists [Service.ListDeletedPaths].
//
// One workspace is open at a time. [Service.OpenWorkspace] reads the game and the mods, as a job,
// and [EventOpenWorkspaceChanged] tells that one opened, closed, failed to open or has other mods.
// [Service.FindOpenWorkspace] gives it to a page, and [Service.VerifyOpen] to every other service,
// whose answers come from its LoadOrder.
//
// An editor opens a file with [Service.OpenText], sends what is typed with [Service.EditText] and
// saves with [Service.SaveTexts]. The text is kept here, so what is typed counts in every answer
// before it is saved, and [EventTextChanged] brings each change to every editor of the file. Files
// are made, moved, copied, deleted and edited by [Service.ApplyEdit], any number as one act, which
// returns what undoes it. [EventFilesChanged] tells of a change by either way or by another
// program. A page draws a picture from the service's address, which [Service.ServeHTTP] answers.
//
// Nothing changes the game's files or an external mod's: [Service.VerifyWritable] says why, and
// [Service.VerifyCommand] tells whether a command names one of their folders.
//
// For the agents, [Service.ApplyAgentEdit] makes an edit that is not the user's own, and
// [Service.TakeUserEdits] gives each that is.
//
// An error that no call waits for, as one met while the disk is followed, is written to the app's
// own log.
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
	"sync"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/loadorder"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/services/app"
)

const (
	// EventOpenWorkspaceChanged is sent when a workspace opened, closed or failed to open, and when
	// what the user says of it or its mods changed. Every answer about the open workspace is then
	// stale. It carries no data.
	EventOpenWorkspaceChanged = "workspace:open-workspace-changed"

	// EventFilesChanged is sent when files of the open workspace changed, on disk or as an editor
	// has them, and with them what its load order answers. It carries no data.
	EventFilesChanged = "workspace:files-changed"

	// EventTextChanged is sent for each change of an open text or of its file. It carries the
	// change.
	EventTextChanged = "workspace:text-changed"

	// EventGameClosed is sent when a game PMT launched has closed. It carries whether it wrote new
	// dumps.
	EventGameClosed = "workspace:game-closed"
)

func init() {
	application.RegisterEvent[application.Void](EventOpenWorkspaceChanged)
	application.RegisterEvent[application.Void](EventFilesChanged)
	application.RegisterEvent[TextChange](EventTextChanged)
	application.RegisterEvent[ClosedGame](EventGameClosed)
}

// A ClosedGame is what EventGameClosed carries.
type ClosedGame struct {
	InstallID string `json:"installId"`

	// HasNewDumps is whether the game wrote other dumps while it ran, so that RescanInstall has
	// something to read.
	HasNewDumps bool `json:"hasNewDumps"`
}

// A Service keeps the installs, the workspaces and the open workspace.
type Service struct {
	app     *application.App
	config  *app.ConfigFile
	jobs    *app.RunningJobs
	folders app.Folders

	// open is read without a lock. mu is held by the one change that is being made.
	open atomic.Pointer[OpenWorkspace]
	mu   sync.Mutex

	// allowedPaths are the files and folders outside every workspace that may be changed. mu guards
	// them.
	allowedPaths []string

	// userEdits are those TakeUserEdits has not returned yet. mu guards them.
	userEdits []UserEdit

	openErrors sync.Map       // why a workspace did not open when it was last tried, by its id
	closing    sync.WaitGroup // the watches being closed
}

// NewService returns a Service with no workspace open. Beside the files of a workspace, those at
// and below the given paths may be changed, as the instructions of an agent in the user's home.
func NewService(
	app *application.App, config *app.ConfigFile, jobs *app.RunningJobs, folders app.Folders, allowedPaths []string,
) *Service {
	return &Service{app: app, config: config, jobs: jobs, folders: folders, allowedPaths: allowedPaths}
}

// ServiceStartup empties PMT's trash. A file there that another program holds open stays until the
// next time, since an error returned here would keep PMT from starting.
func (s *Service) ServiceStartup(context.Context, application.ServiceOptions) error {
	if err := os.RemoveAll(s.folders.Trash); err != nil {
		s.app.Logger.Error("empty the trash", "error", err)
	}

	return nil
}

// ServiceShutdown closes the open workspace.
func (s *Service) ServiceShutdown() error {
	s.CloseWorkspace()
	s.closing.Wait()

	return nil
}

// A Workspace is a workspace with what is true of it on disk.
type Workspace struct {
	app.Workspace

	// Game is the game of its install, and "" where PMT has that install no longer.
	Game install.ID `json:"game"`

	// Mods are its mods in load order, in place of those of the app.Workspace.
	Mods []Mod `json:"mods"`

	// OpenError is why it did not open when it was last tried, and "" where it did.
	OpenError string `json:"openError"`

	// HasAgentFolder is whether its agent folder is on disk, which ListWorkspaces alone tells.
	HasAgentFolder bool `json:"hasAgentFolder"`
}

// ListWorkspaces returns every workspace, the first that was made first. The AgentFolder of each is
// the one its agents start in, which may not be made yet.
func (s *Service) ListWorkspaces() []Workspace {
	config := s.config.Config()

	var workspaces []Workspace
	for _, workspace := range config.Workspaces {
		made := Workspace{Workspace: workspace}
		made.AgentFolder = resolveAgentFolder(workspace, config.Workspaces)
		made.HasAgentFolder = files.IsFolder(made.AgentFolder)
		if kept, game, err := s.lookupInstall(workspace.InstallID); err == nil {
			vanilla := loadorder.BuildOptions{InstallVersion: kept.Version}
			made.Game, made.Mods = game.ID, describeMods(game, workspace.Mods, vanilla)
		}
		if openError, ok := s.openErrors.Load(workspace.ID); ok {
			made.OpenError = openError.(string)
		}

		workspaces = append(workspaces, made)
	}

	return workspaces
}

// CreateWorkspace adds a workspace with the mods to add to it, in their load order, and returns its
// ID. Where it or one of the mods cannot be made, nothing is.
func (s *Service) CreateWorkspace(workspace app.Workspace, added []AddedMod) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	workspace.ID, workspace.Mods = rand.Text(), nil

	var created []install.NewMod
	err := s.config.Edit(app.SectionWorkspaces, func(config *app.Config) (err error) {
		if err := verifyWorkspace(workspace); err != nil {
			return err
		}

		created, err = s.addMods(&workspace, added)
		if err != nil {
			return err
		}

		config.Workspaces = append(config.Workspaces, workspace)

		return verifyAgentFolder(workspace.AgentFolder, workspace.Mods)
	})
	if err != nil {
		return "", errors.Join(err, deleteMods(created))
	}

	return workspace.ID, nil
}

// SaveWorkspace changes what the user says of a workspace, all but its mods, which SaveMods
// changes. An agent folder the game would read is an error.
func (s *Service) SaveWorkspace(saved app.Workspace) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	err := s.editWorkspace(saved.ID, func(config *app.Config, workspace *app.Workspace) error {
		// A page is given the folder PMT would make. Where that is what comes back, none is picked,
		// so that the folder goes on being named for the workspace.
		if workspace.AgentFolder == "" && saved.AgentFolder == resolveAgentFolder(*workspace, config.Workspaces) {
			saved.AgentFolder = ""
		}

		saved.Mods = workspace.Mods
		*workspace = saved

		return errors.Join(verifyWorkspace(saved), verifyAgentFolder(saved.AgentFolder, saved.Mods))
	})
	if err != nil {
		return err
	}

	return s.refreshOpen(saved.ID)
}

// DeleteOptions say what goes with a workspace.
type DeleteOptions struct {
	WithAgentFolder bool `json:"withAgentFolder"`
}

// DeleteWorkspace takes a workspace out of PMT, and closes it where it is open. The folders of its
// mods stay, and its agent folder goes to PMT's trash only where the options say so. It is an error
// to delete an agent folder that holds a mod, is in one or is another workspace's too.
func (s *Service) DeleteWorkspace(id string, options DeleteOptions) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	config := s.config.Config()
	workspace, err := config.LookupWorkspace(id)
	if err != nil {
		return err
	}

	agentFolder := resolveAgentFolder(*workspace, config.Workspaces)
	withAgentFolder := options.WithAgentFolder && files.IsFolder(agentFolder)
	if withAgentFolder {
		if err := verifyOwnFolder(agentFolder, id, config.Workspaces); err != nil {
			return err
		}
	}

	err = s.config.Edit(app.SectionWorkspaces, func(config *app.Config) error {
		config.Workspaces = slices.DeleteFunc(config.Workspaces, func(other app.Workspace) bool { return other.ID == id })

		return nil
	})
	if err != nil {
		return err
	}

	s.openErrors.Delete(id)

	// A folder that is watched is moved by its watch, so the workspace is closed after.
	move := files.Move
	if open := s.open.Load(); open != nil && open.ID == id {
		move = open.watch.Move
		defer s.closeOpen()
	}

	if !withAgentFolder {
		return nil
	}

	if err := move(agentFolder, s.makeTrashPath(agentFolder)); err != nil {
		return err
	}

	// The folder PMT made around it goes too. One that holds something else is not deleted, which
	// is the error passed over here.
	if filepath.Base(agentFolder) == agentNotes {
		_ = os.Remove(filepath.Dir(agentFolder))
	}

	return nil
}

// Reset takes every install and workspace out of PMT and deletes all it read and kept of them. The
// games, the mods and the agent folders stay.
func (s *Service) Reset() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.closeOpen()

	err := s.config.Edit("", func(config *app.Config) error {
		*config = app.Config{}

		return nil
	})
	if err != nil {
		return err
	}

	s.openErrors.Clear()

	return deleteFolders(s.ListDeletedPaths(""))
}

// ListDeletedPaths returns the folders DeleteInstall deletes with an install, and for "" those
// Reset deletes, for the question that is asked before either.
func (s *Service) ListDeletedPaths(installID string) []string {
	if installID != "" {
		return []string{s.resolveCacheFolder(installID)}
	}

	return []string{s.folders.Cache, s.folders.Patches, s.folders.Trash}
}

// CreateAgentFolder makes the open workspace's agent folder where it is missing, and returns it.
// From then on the workspace keeps that folder, whatever it is called later.
func (s *Service) CreateAgentFolder() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	open, err := s.VerifyOpen()
	if err != nil {
		return "", err
	}

	if err := os.MkdirAll(open.AgentFolder, 0o755); err != nil {
		return "", err
	}

	workspace, err := s.config.Config().LookupWorkspace(open.ID)
	if err != nil || workspace.AgentFolder != "" {
		return open.AgentFolder, err
	}

	return open.AgentFolder, s.editWorkspace(open.ID, func(_ *app.Config, workspace *app.Workspace) error {
		workspace.AgentFolder = open.AgentFolder

		return nil
	})
}

// editWorkspace changes one workspace of the config.
func (s *Service) editWorkspace(id string, edit func(config *app.Config, workspace *app.Workspace) error) error {
	return s.config.Edit(app.SectionWorkspaces, func(config *app.Config) error {
		workspace, err := config.LookupWorkspace(id)
		if err != nil {
			return err
		}

		return edit(config, workspace)
	})
}

// makeTrashPath returns the path a file or folder is given in PMT's trash, which nothing has yet.
func (s *Service) makeTrashPath(path string) string {
	return filepath.Join(s.folders.Trash, rand.Text(), filepath.Base(path))
}

func deleteFolders(folders []string) error {
	var err error
	for _, folder := range folders {
		err = errors.Join(err, os.RemoveAll(folder))
	}

	return err
}

// readLanguage returns the language a workspace's game and mods are read in.
func readLanguage(workspace app.Workspace) loc.Language {
	return app.ReadSetting[loc.Language](app.LanguageSetting, workspace.Settings)
}

func verifyWorkspace(workspace app.Workspace) error {
	if workspace.Name == "" {
		return errors.New("a workspace needs a name")
	}

	return nil
}

// agentNotes is the name of an agent folder that PMT makes.
const agentNotes = "agent_notes"

// resolveAgentFolder returns the folder a workspace's agents start in: the one it has, else
// agent_notes in a folder of the workspace's own in the user's Documents. That is named for the
// workspace, with a number after where another workspace has the folder of that name.
func resolveAgentFolder(workspace app.Workspace, all []app.Workspace) string {
	if workspace.AgentFolder != "" {
		return workspace.AgentFolder
	}

	// With no home folder the path is relative, and making it fails.
	home, _ := os.UserHomeDir()
	base := filepath.Join(home, "Documents", "Paradox Modding Tools", cmp.Or(files.ToSlug(workspace.Name), workspace.ID))
	folder := filepath.Join(base, agentNotes)
	isTaken := func(other app.Workspace) bool {
		return other.ID != workspace.ID && files.FoldPath(other.AgentFolder) == files.FoldPath(folder)
	}

	for number := 2; slices.ContainsFunc(all, isTaken); number++ {
		folder = filepath.Join(fmt.Sprintf("%s (%d)", base, number), agentNotes)
	}

	return folder
}

// verifyAgentFolder returns an error for a folder that agents cannot start in, and none for "".
func verifyAgentFolder(folder string, mods []app.Mod) error {
	if slices.ContainsFunc(mods, func(mod app.Mod) bool { return files.IsWithin(mod.Folder, folder) }) {
		return errors.New("the agent folder cannot be a mod's folder or inside one: the game would load what agents write")
	}
	if files.IsWithin(os.TempDir(), folder) {
		return errors.New("the agent folder cannot be under the system's Temp folder: Claude reads no instructions there")
	}

	return nil
}

// verifyOwnFolder returns an error unless an agent folder is the own one of the workspace with an
// id, and holds and is in no mod's folder.
func verifyOwnFolder(agentFolder, id string, all []app.Workspace) error {
	for _, workspace := range all {
		for _, mod := range workspace.Mods {
			if files.IsWithin(mod.Folder, agentFolder) || files.IsWithin(agentFolder, mod.Folder) {
				return fmt.Errorf("%s holds a mod's files or is part of a mod, so PMT does not delete it", agentFolder)
			}
		}

		if workspace.ID != id && files.FoldPath(resolveAgentFolder(workspace, all)) == files.FoldPath(agentFolder) {
			return fmt.Errorf("%s is the agent folder of the workspace %s too, so PMT does not delete it", agentFolder, workspace.Name)
		}
	}

	return nil
}
