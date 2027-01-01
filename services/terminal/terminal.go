// Package terminal is the service of Code's Terminal panel.
//
// [Service.Start] and [Service.Run] launch shells under a pseudo-terminal in the active file's
// workspace folder or in a folder the user picks, [Service.ListShells] lists running shells,
// [Service.ListInstalledShells] lists the shells installed on this computer,
// [Service.ListShellVariables] lists the environment variables added to every shell,
// [Service.SetScreen] records the last terminal size for window hand-off, and [Service.Close] ends
// a running shell. [Service.FindOutputSites] locates workspace file paths with line numbers in
// shell output, and [Service.ResolveReference] formats a file path for an agent prompt in the
// shell.
//
// When a shell starts or ends, the service sends [EventShellStarted] or [EventShellExited] with the
// shell's ID. Each window showing a shell opens the Wails stream "terminal", receives the shell's
// initial [Screen], and then streams raw output and input until either side closes the stream.
// Stream read, write and resize errors end or skip quietly since no call waits for them.
package terminal

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/program"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

// Events sent when a terminal shell starts or exits. Each carries the shell's ID.
const (
	EventShellStarted = "terminal:shell-started"
	EventShellExited  = "terminal:shell-exited"
)

func init() {
	application.RegisterEvent[string](EventShellStarted)
	application.RegisterEvent[string](EventShellExited)
}

// A Service manages the running pseudo-terminal shells of the Terminal panel.
type Service struct {
	Workspace      *workspace.Service
	Config         *app.ConfigFile
	ExtraVariables func() []ShellVariable

	mu     sync.Mutex
	shells []*runningShell
	count  int
}

// A Shell describes one running shell in the Terminal panel.
type Shell struct {
	ID string `json:"id"`

	// Name is the program's file name without its extension, such as pwsh.
	Name string `json:"name"`

	Program string   `json:"program"`
	Args    []string `json:"args"`
	Folder  string   `json:"folder"`
	Origin  string   `json:"origin"`
	Build   int      `json:"build"`
}

// A Screen is what a window drew of a shell, sent to the next window that attaches to its stream.
type Screen struct {
	Text    string `json:"text"`
	Offset  int64  `json:"offset"` // how much of all the shell wrote the text shows, in bytes
	Columns int    `json:"columns"`
	Rows    int    `json:"rows"`
}

type runningShell struct {
	info    Shell
	process *ptyShell

	mu     sync.Mutex
	screen Screen
}

type streamMessage struct {
	Shell   string `json:"shell"`
	Input   string `json:"input"`
	Binary  string `json:"binary"`
	Columns int    `json:"columns"`
	Rows    int    `json:"rows"`
	Offset  int64  `json:"offset"`
}

// ServiceStartup registers the "terminal" stream handler for terminal windows.
func (s *Service) ServiceStartup(context.Context, application.ServiceOptions) error {
	const streamName = "terminal"

	application.Get().HandleStream(streamName, s.serve)

	return nil
}

// ServiceShutdown closes every running shell.
func (s *Service) ServiceShutdown() error {
	for _, running := range s.listRunning() {
		running.process.Close()
	}

	return nil
}

// ListShells returns the running shells, the oldest first.
func (s *Service) ListShells() []Shell {
	running := s.listRunning()
	shells := make([]Shell, len(running))
	for i, item := range running {
		shells[i] = item.info
	}

	return shells
}

// ListShellVariables returns the environment variables every shell receives over PMT's own. Those
// of ExtraVariables have no value, since one is an access token.
func (s *Service) ListShellVariables() []ShellVariable {
	var extra []ShellVariable
	if s.ExtraVariables != nil {
		for _, variable := range s.ExtraVariables() {
			extra = append(extra, ShellVariable{Name: variable.Name, Help: variable.Help})
		}
	}

	return append(extra, listShellVariables()...)
}

// Start launches a shell running programPath as Run does, using the configured or system default
// shell when programPath is empty.
func (s *Service) Start(path, programPath string, columns, rows int) (Shell, error) {
	resolvedPath, args, err := s.resolveShellProgram(programPath)
	if err != nil {
		return Shell{}, err
	}

	return s.Run(path, append([]string{resolvedPath}, args...), columns, rows)
}

// Run launches command under a pseudo-terminal in the folder at path, or in the workspace folder
// of the file there.
func (s *Service) Run(path string, command []string, columns, rows int) (Shell, error) {
	if len(command) == 0 {
		return Shell{}, errors.New("no program was given to run")
	}

	folder, origin := s.Workspace.ResolveFolder(path)
	if files.IsFolder(path) {
		folder, origin = path, s.Workspace.Locate(path).Origin
	}

	var extra []string
	if s.ExtraVariables != nil {
		for _, variable := range s.ExtraVariables() {
			extra = append(extra, variable.Name+"="+variable.Value)
		}
	}

	cols, rowCount := max(columns, 1), max(rows, 1)
	process, err := startShell(program.Program{
		Path:      command[0],
		Args:      command[1:],
		Folder:    folder,
		Variables: extra,
	}, cols, rowCount)
	if err != nil {
		return Shell{}, fmt.Errorf("start %s: %w", command[0], err)
	}

	s.mu.Lock()
	s.count++
	running := &runningShell{
		info: Shell{
			ID:      strconv.Itoa(s.count),
			Name:    strings.TrimSuffix(filepath.Base(command[0]), filepath.Ext(command[0])),
			Program: command[0],
			Args:    slices.Clone(command[1:]),
			Folder:  folder,
			Origin:  origin,
			Build:   consoleBuild(),
		},
		process: process,
		screen:  Screen{Columns: cols, Rows: rowCount},
	}
	s.shells = append(s.shells, running)
	s.mu.Unlock()

	go func() {
		process.Wait()

		s.mu.Lock()
		s.shells = slices.DeleteFunc(s.shells, func(other *runningShell) bool {
			return other == running
		})
		s.mu.Unlock()

		application.Get().Event.Emit(EventShellExited, running.info.ID)
	}()

	application.Get().Event.Emit(EventShellStarted, running.info.ID)

	return running.info, nil
}

// Close ends the running shell with id and every process it started.
func (s *Service) Close(id string) error {
	running, err := s.findRunning(id)
	if err != nil {
		return err
	}

	running.process.Close()

	return nil
}

// SetScreen keeps what a window drew of a shell for the next app window that attaches to it.
func (s *Service) SetScreen(id string, screen Screen) error {
	running, err := s.findRunning(id)
	if err != nil {
		return err
	}

	running.mu.Lock()
	defer running.mu.Unlock()

	if screen.Columns <= 0 || screen.Rows <= 0 {
		screen.Columns, screen.Rows = running.screen.Columns, running.screen.Rows
	}

	running.screen = screen

	return nil
}

func (s *Service) resolveShellProgram(programPath string) (string, []string, error) {
	const settingShell = "terminal.shell"

	if programPath == "" && s.Config != nil {
		programPath, _ = s.Config.LookupSetting(s.Workspace.State().ID, settingShell)
	}

	installed := s.ListInstalledShells()
	for _, row := range installed {
		if row.Path == programPath {
			return row.Path, row.Args, nil
		}
	}

	if programPath != "" {
		return programPath, nil, nil
	}

	if len(installed) == 0 {
		return "", nil, errors.New("no shell was found on this system")
	}

	return installed[0].Path, installed[0].Args, nil
}

func (s *Service) listRunning() []*runningShell {
	s.mu.Lock()
	defer s.mu.Unlock()

	return slices.Clone(s.shells)
}

func (s *Service) findRunning(id string) (*runningShell, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, running := range s.shells {
		if running.info.ID == id {
			return running, nil
		}
	}

	return nil, fmt.Errorf("no shell %s is running", id)
}

func (s *Service) serve(conn *application.StreamConn) {
	defer func() { _ = conn.Close() }()

	var first streamMessage
	if conn.ReceiveJSON(&first) != nil {
		return
	}

	running, err := s.findRunning(first.Shell)
	if err != nil {
		return
	}

	running.mu.Lock()
	screen := running.screen
	running.mu.Unlock()

	reader, drawn := running.process.newReaderAt(screen.Offset)
	defer func() { _ = reader.Close() }()

	if drawn != screen.Offset {
		// The shell no longer keeps what followed the text.
		screen.Text, screen.Offset = "", drawn
	}

	if conn.SendJSON(screen) != nil {
		return
	}

	go sendOutput(conn, reader)

	for {
		var next streamMessage
		if conn.ReceiveJSON(&next) != nil {
			return
		}

		if next.Columns > 0 && next.Rows > 0 {
			running.mu.Lock()
			running.screen.Columns, running.screen.Rows = next.Columns, next.Rows
			running.mu.Unlock()
			_ = running.process.Resize(next.Columns, next.Rows)
		}

		if next.Offset > drawn {
			reader.Acknowledge(int(next.Offset - drawn))
			drawn = next.Offset
		}

		input := []byte(next.Input)
		for _, char := range next.Binary {
			input = append(input, byte(char))
		}

		if len(input) == 0 {
			continue
		}

		if _, err := running.process.Write(input); err != nil {
			return
		}
	}
}

func sendOutput(conn *application.StreamConn, reader *shellReader) {
	defer func() { _ = conn.Close() }()

	chunk := make([]byte, 32<<10)
	for {
		count, err := reader.Read(chunk)
		if count > 0 && conn.Send(chunk[:count]) != nil {
			return
		}

		if err != nil {
			return
		}
	}
}

var outputSiteRegexp = regexp.MustCompile(
	`([A-Za-z]:[\\/](?:[^\\/:*?"<>|\r\n]+[\\/])*[^\\/:*?"<>|\s]+\.\w+|[\\/]?(?:[^\s"'<>|:*?()\[\],]+[\\/])*` +
		`[^\s\\/"'<>|:*?()\[\],]+\.\w+)` +
		`(?::(\d+)(?:[:.](\d+))?|#(\d+)(?::(\d+))?|\((\d+)(?:,\s?(\d+))?\)|\[(\d+)(?:,\s?(\d+))?\]|` +
		`"?,? line (\d+)(?:,? col(?:umn)? (\d+))?)`,
)

// An OutputSite is a file path and line number detected in one line of a shell's output.
type OutputSite struct {
	Start int            `json:"start"`
	End   int            `json:"end"`
	Site  workspace.Site `json:"site"`
}

// FindOutputSites returns up to ten workspace file sites detected in one line of output from shell
// id, or nil for an unknown shell or a line over 2,000 bytes.
func (s *Service) FindOutputSites(id, text string) []OutputSite {
	const (
		maxLineBytes = 2000
		maxSites     = 10
	)

	running, err := s.findRunning(id)
	if err != nil || len(text) > maxLineBytes {
		return nil
	}

	var sites []OutputSite
	for _, match := range outputSiteRegexp.FindAllStringSubmatchIndex(text, maxSites) {
		place, ok := s.resolveOutputPlace(running.info.Folder, text[match[2]:match[3]])
		if !ok {
			continue
		}

		site := OutputSite{
			Start: jomini.CountUnits(text[:match[0]]),
			End:   jomini.CountUnits(text[:match[1]]),
			Site:  workspace.Site{Place: place},
		}

		for group := 4; group < len(match); group += 4 {
			if match[group] >= 0 {
				site.Site.Line, _ = strconv.Atoi(text[match[group]:match[group+1]])
				if match[group+2] >= 0 {
					column, _ := strconv.Atoi(text[match[group+2]:match[group+3]])
					site.Site.Range = jomini.Range{
						StartLine:   site.Site.Line,
						StartColumn: column,
						EndLine:     site.Site.Line,
						EndColumn:   column,
					}
				}

				break
			}
		}

		sites = append(sites, site)
	}

	return sites
}

// ResolveReference formats filePath as an "@path " token relative to shell id's working folder.
func (s *Service) ResolveReference(id, filePath string) (string, error) {
	running, err := s.findRunning(id)
	if err != nil {
		return "", err
	}

	if rel, err := filepath.Rel(running.info.Folder, filePath); err == nil && filepath.IsLocal(rel) {
		return "@" + filepath.ToSlash(rel) + " ", nil
	}

	return "@" + filePath + " ", nil
}

func (s *Service) resolveOutputPlace(shellFolder, rawPath string) (workspace.Place, bool) {
	fullPath := rawPath
	if !filepath.IsAbs(fullPath) {
		fullPath = filepath.Join(shellFolder, rawPath)
	}

	if files.IsFile(fullPath) {
		place := s.Workspace.Locate(fullPath)

		return place, place.Root != ""
	}

	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return workspace.Place{}, false
	}

	loaded, _, ok := ws.Index.FindLoaded(filepath.ToSlash(filepath.Clean(rawPath)))
	if !ok {
		return workspace.Place{}, false
	}

	return ws.Locate(loaded.Path), true
}
