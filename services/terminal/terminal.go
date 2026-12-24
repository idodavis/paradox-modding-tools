// Package terminal is the service of Code's Terminal: it runs the shells the user starts, each
// under a pseudo-terminal, and keeps their output, so that no app window keeps a screen.
//
// [Service.StartShell] starts a shell and [Service.CloseShell] ends one. [Service.ListShells]
// lists those that run, and [EventShellsChanged] tells when that list has changed, also when a
// shell's program ended by itself. A shell starts in the folder of the origin asked for, else of
// the file the user works in, else of the first mod, and with no workspace open in the user's
// home folder. Its program is the one asked for, else the "Default shell" setting's, the open
// workspace's own where it has one.
//
// An app window that shows a shell opens the stream [StreamShell] and sends a [ShellInput] that
// names the shell. It is sent the output the shell keeps and then what follows, as the bytes the
// program wrote, and sends a ShellInput for what is typed, for a new size and for how much it
// has drawn. A shell's program waits while a window has drawn too little. The stream closes when
// the shell ends.
//
// [Service.ListSites] finds the sites a line of output names, and [Service.SendFile] types the
// text that names a file to an agent running in a shell.
//
// A shell ends when the workspace it was started in closes, as when another opens, and with PMT.
// A shell that cannot be started is the call's error.
package terminal

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/program"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

// StreamShell is the name of the stream that shows a shell in an app window.
const StreamShell = "shell"

// EventShellsChanged is sent when a shell has started or ended. It carries no data.
const EventShellsChanged = "terminal:shells-changed"

func init() {
	application.RegisterEvent[application.Void](EventShellsChanged)
}

// A Shell is a shell that runs, with its program's name, as PowerShell 7, and its file.
type Shell struct {
	program.InstalledShell

	ID string `json:"id"`

	// Folder is where it started, and Origin the mod or the agent folder whose folder that is,
	// "" where it is the user's home folder.
	Folder string `json:"folder"`
	Origin string `json:"origin"`

	// ConsoleBuild is the build of Windows whose pseudo-terminal it runs under, which the terminal
	// that draws it must know, and 0 on Linux.
	ConsoleBuild int `json:"consoleBuild"`
}

// A NewShell says what shell to start.
type NewShell struct {
	// Path is the shell's program, and "" for the default shell.
	Path string `json:"path"`

	// Origin is the mod or the agent folder to start in, and "" for where the file the user works
	// in is, which ActivePath names.
	Origin     string `json:"origin"`
	ActivePath string `json:"activePath"`

	// Columns and Rows are the size of the terminal that will show it, in characters.
	Columns int `json:"columns"`
	Rows    int `json:"rows"`
}

// A ShellInput is what an app window sends on the stream of a shell. The first names the shell
// and the terminal's size. Each later one has what was typed, a new size, or how many bytes more
// of the output the window has drawn, and leaves the rest empty.
type ShellInput struct {
	ShellID string `json:"shellId"`
	Typed   string `json:"typed"`
	Columns int    `json:"columns"`
	Rows    int    `json:"rows"`
	Drawn   int    `json:"drawn"`
}

// A ShellSite is a site that a line of a shell's output names.
type ShellSite struct {
	// Start and End are where the line names it, in UTF-16 code units from 0, as a terminal in an
	// app window counts a line's text.
	Start int `json:"start"`
	End   int `json:"end"`

	Path string `json:"path"`

	// Line and Column are where the output points in the file, each counted from 1.
	Line   int `json:"line"`
	Column int `json:"column"`
}

// A Service runs the shells of the Terminal.
type Service struct {
	app       *application.App
	config    *app.ConfigFile
	workspace *workspace.Service

	mu     sync.Mutex
	shells []*runningShell // in the order they started, guarded by mu
	lastID int             // guarded by mu

	working sync.WaitGroup
}

type runningShell struct {
	Shell
	process     *program.Shell
	workspaceID string // of the workspace open when it started, "" for none
}

// NewService returns a Service that starts its shells in the folders of the workspace that is
// open in another.
func NewService(wailsApp *application.App, config *app.ConfigFile, workspaceService *workspace.Service) *Service {
	return &Service{app: wailsApp, config: config, workspace: workspaceService}
}

// ServiceStartup serves StreamShell, and ends a workspace's shells each time it closes, until PMT
// ends.
func (s *Service) ServiceStartup(context.Context, application.ServiceOptions) error {
	s.app.HandleStream(StreamShell, s.serveShell)
	s.app.Event.On(workspace.EventOpenWorkspaceChanged, func(*application.CustomEvent) {
		var openID string
		if open := s.workspace.FindOpenWorkspace(); open != nil {
			openID = open.ID
		}

		s.mu.Lock()
		closed := slices.DeleteFunc(slices.Clone(s.shells), func(running *runningShell) bool {
			return running.workspaceID == openID
		})
		s.mu.Unlock()

		for _, running := range closed {
			running.process.Close()
		}
	})

	return nil
}

// ServiceShutdown ends every shell and waits until each has ended and no app window shows one.
func (s *Service) ServiceShutdown() error {
	for _, shell := range s.ListShells() {
		s.working.Go(func() { s.CloseShell(shell.ID) })
	}
	s.working.Wait()

	return nil
}

// ListShells returns the shells that run, in the order they started.
func (s *Service) ListShells() []Shell {
	s.mu.Lock()
	defer s.mu.Unlock()

	shells := make([]Shell, len(s.shells))
	for position, running := range s.shells {
		shells[position] = running.Shell
	}

	return shells
}

// StartShell starts a shell and returns it running.
func (s *Service) StartShell(started NewShell) (Shell, error) {
	open := s.workspace.FindOpenWorkspace()
	installed, ok := s.findShell(open, started.Path)
	if !ok {
		return Shell{}, errors.New("PMT found no shell on this computer: pick one in Settings, under Code")
	}

	folder, origin := s.findStartFolder(open, started.Origin, started.ActivePath)
	process, err := program.StartShell(
		program.Program{Path: installed.Path, Args: installed.Args, Folder: folder}, started.Columns, started.Rows,
	)
	if err != nil {
		return Shell{}, err
	}

	s.mu.Lock()
	s.lastID++
	running := &runningShell{
		Shell: Shell{
			InstalledShell: installed, ID: strconv.Itoa(s.lastID), Folder: folder, Origin: origin,
			ConsoleBuild: program.ConsoleBuild(),
		},
		process: process,
	}
	if open != nil {
		running.workspaceID = open.ID
	}
	s.shells = append(s.shells, running)
	s.mu.Unlock()

	s.working.Go(func() {
		process.Wait()

		s.mu.Lock()
		s.shells = slices.DeleteFunc(s.shells, func(other *runningShell) bool { return other == running })
		s.mu.Unlock()

		s.app.Event.Emit(EventShellsChanged)
	})
	s.app.Event.Emit(EventShellsChanged)

	return running.Shell, nil
}

// CloseShell ends a shell and every program it runs, and returns once they are asked to end. A
// shell that has ended already is left as it is.
func (s *Service) CloseShell(id string) {
	if running, ok := s.lookupShell(id); ok {
		running.process.Close()
	}
}

// SendFile types into a shell the text that names a file to an agent running there: an @, the
// file's path from the folder the shell started in, or its whole path where it is not below that,
// and a space.
func (s *Service) SendFile(shellID, path string) error {
	running, ok := s.lookupShell(shellID)
	if !ok {
		return errors.New("the shell has ended")
	}

	if relativePath, ok := files.ToRelativePath(running.Folder, path); ok {
		path = relativePath
	}
	_, err := running.process.Write([]byte("@" + path + " "))

	return err
}

// siteRegexp finds a file's name with a line number after it, in the forms a compiler and an
// agent write: path:12:3, path#12:3, path(12,3), path[12,3] and "path, line 12, col 3". The
// column may be left out of each. Its groups are the name, then a line and a column for each form.
var siteRegexp = regexp.MustCompile(`((?:[A-Za-z]:)?[\w.\\/~+@-]+\.\w+)` +
	`(?::(\d+)(?::(\d+))?|#(\d+)(?::(\d+))?|\((\d+)(?:,\s*(\d+))?\)|\[(\d+)(?:,\s*(\d+))?\]` +
	`|, line (\d+)(?:, col(?:umn)? (\d+))?)`)

// ListSites returns the sites a line of a shell's output names with a line number, ten at most.
// Only a file of the open workspace is one, and a line of over 2,000 bytes has none.
func (s *Service) ListSites(shellID, line string) []ShellSite {
	const lineLimit, siteLimit, forms = 2000, 10, 5

	open := s.workspace.FindOpenWorkspace()
	running, ok := s.lookupShell(shellID)
	if open == nil || !ok || len(line) > lineLimit {
		return nil
	}

	var sites []ShellSite
	for _, groups := range siteRegexp.FindAllStringSubmatchIndex(line, -1) {
		path, ok := findSiteFile(open, running.Folder, line[groups[2]:groups[3]])
		if !ok {
			continue
		}

		site := ShellSite{Start: jomini.CountUnits(line[:groups[0]]), End: jomini.CountUnits(line[:groups[1]]), Path: path}
		for form := range forms {
			lineGroup := 4 + 4*form
			if groups[lineGroup] < 0 {
				continue
			}

			// The groups hold digits alone, which parse but past an int's size, and then stay 0.
			site.Line, _ = strconv.Atoi(line[groups[lineGroup]:groups[lineGroup+1]])
			site.Column = 1
			if groups[lineGroup+2] >= 0 {
				site.Column, _ = strconv.Atoi(line[groups[lineGroup+2]:groups[lineGroup+3]])
			}
		}

		if sites = append(sites, site); len(sites) == siteLimit {
			break
		}
	}

	return sites
}

// findShell returns the shell a path names, and for no path the default shell: the one the
// "Default shell" setting names for the open workspace, else the first this computer has. A path
// that is none of the computer's shells is a program of the user's, named for its file. It
// returns false where the computer has no shell to start.
func (s *Service) findShell(open *workspace.OpenWorkspace, path string) (program.InstalledShell, bool) {
	installed := program.ListInstalledShells()

	var workspaceID string
	if open != nil {
		workspaceID = open.ID
	}

	path = cmp.Or(path, app.ReadWorkspaceSetting[string](s.config.Config(), workspaceID, app.ShellSetting))
	if path == app.ShellFoundByPMT {
		if len(installed) == 0 {
			return program.InstalledShell{}, false
		}

		return installed[0], true
	}

	isAtPath := func(shell program.InstalledShell) bool { return files.IsSamePath(shell.Path, path) }
	if position := slices.IndexFunc(installed, isAtPath); position >= 0 {
		return installed[position], true
	}

	return program.InstalledShell{Name: strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)), Path: path}, true
}

// findStartFolder returns the folder a shell starts in, with the origin whose folder it is: that
// of the origin asked for; else of the origin that holds the file the user works in; else of the
// first mod that has its folder. With none of them, and with no workspace open, it is the user's
// home folder, which is of no origin.
func (s *Service) findStartFolder(open *workspace.OpenWorkspace, origin, activePath string) (folder, startOrigin string) {
	// With no home folder a shell starts where PMT did.
	home, _ := os.UserHomeDir()
	if open == nil {
		return home, ""
	}

	// A path that is no file of the workspace's has no origin, and is passed over.
	active, _ := s.workspace.FindPlace(activePath)
	mods := slices.DeleteFunc(slices.Clone(open.Mods), func(mod workspace.Mod) bool { return mod.IsMissing })
	for _, wanted := range []string{origin, active.Origin} {
		if wanted == workspace.OriginAgentFolder && files.IsFolder(open.AgentFolder) {
			return open.AgentFolder, wanted
		}
		if position := slices.IndexFunc(mods, func(mod workspace.Mod) bool { return mod.ID == wanted }); position >= 0 {
			return mods[position].Folder, wanted
		}
	}

	if len(mods) > 0 {
		return mods[0].Folder, mods[0].ID
	}

	return home, ""
}

// serveShell shows a shell to one app window, until that closes the stream or the shell ends.
func (s *Service) serveShell(conn *application.StreamConn) {
	s.working.Add(1)
	defer s.working.Done()
	// The window takes the close for the shell's end.
	defer func() { _ = conn.Close() }()

	var first ShellInput
	if err := conn.ReceiveJSON(&first); err != nil {
		return // the window has gone
	}

	running, ok := s.lookupShell(first.ShellID)
	if !ok {
		return
	}
	_ = running.process.Resize(first.Columns, first.Rows) // a size it cannot take stays as it was

	reader := running.process.NewReader()
	// The reader's close ends the read below, and has no error a window could be told.
	defer func() { _ = reader.Close() }()

	s.working.Go(func() {
		// It ends the wait for input below once the shell has ended.
		defer func() { _ = conn.Close() }()

		for {
			// The stream keeps what it is sent, so each piece is a slice of its own.
			chunk := make([]byte, 32<<10)
			count, err := reader.Read(chunk)
			if err != nil || conn.Send(chunk[:count]) != nil {
				return
			}
		}
	})

	for {
		var input ShellInput
		if err := conn.ReceiveJSON(&input); err != nil {
			return
		}

		if input.Typed != "" {
			// It fails once the shell has ended, which closes the stream.
			_, _ = running.process.Write([]byte(input.Typed))
		}
		_ = running.process.Resize(input.Columns, input.Rows)
		reader.Acknowledge(input.Drawn)
	}
}

func (s *Service) lookupShell(id string) (*runningShell, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	position := slices.IndexFunc(s.shells, func(running *runningShell) bool { return running.ID == id })
	if position < 0 {
		return nil, false
	}

	return s.shells[position], true
}

// findSiteFile returns the file of the open workspace that a name in a shell's output means: the
// name as a whole path, then from the folder the shell started in, then as the relative path of a
// file the game reads. Its path is spelled as the workspace has it, however the shell wrote it. It
// returns false where none of them is a file of the workspace's.
func findSiteFile(open *workspace.OpenWorkspace, shellFolder, name string) (string, bool) {
	mounts := open.LoadOrder.Mounts
	paths := []string{files.Join(shellFolder, name)}
	if filepath.IsAbs(name) {
		paths = []string{name}
	}
	if loaded, _, ok := mounts.FindLoaded(name); ok {
		paths = append(paths, loaded.Path)
	}

	for _, path := range paths {
		if position, ok := mounts.FindFile(path); ok {
			path = mounts.Files[position].Path
		}

		_, isInRoot := mounts.FindRoot(path)
		if (isInRoot || files.IsWithin(open.AgentFolder, path)) && files.IsFile(path) {
			return path, true
		}
	}

	return "", false
}
