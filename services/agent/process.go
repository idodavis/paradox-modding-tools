package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/program"
)

const (
	streamName  = "agent"
	plansFolder = "plans"
)

type streamOpening struct {
	Agent string `json:"agent"`
	Path  string `json:"path"`
}

// Start is Go's initial message on the "agent" stream: the working folders and session metadata
// given to the started agent, or the error that prevented startup.
type Start struct {
	Folder       string         `json:"folder"`
	Folders      []string       `json:"folders"`
	PlanFolder   string         `json:"planFolder"`
	Meta         map[string]any `json:"meta"`
	Instructions string         `json:"instructions"`
	Error        string         `json:"error"`
}

type runningProgram struct {
	process *program.Process
	agent   Agent
	folder  string
}

// ServiceStartup registers the "agent" stream handler for chat and tab-completion connections.
func (s *Service) ServiceStartup(context.Context, application.ServiceOptions) error {
	application.Get().HandleStream(streamName, s.serve)

	return nil
}

func (s *Service) serve(conn *application.StreamConn) {
	defer func() { _ = conn.Close() }()

	var opening streamOpening
	if conn.ReceiveJSON(&opening) != nil {
		return
	}

	started := make(chan struct{})
	running, start, err := s.startProgram(conn, opening, started)
	if err != nil {
		_ = conn.SendJSON(Start{Error: err.Error()})

		return
	}

	s.programs.Store(running, struct{}{})
	defer func() {
		s.programs.Delete(running)
		running.process.Stop()
	}()

	if conn.SendJSON(start) != nil {
		close(started)

		return
	}
	close(started)

	go func() {
		_ = running.process.Wait()
		_ = conn.Close()
	}()

	for {
		message, err := conn.Receive()
		if err != nil {
			return
		}

		if _, err := running.process.Write(append(message, '\n')); err != nil {
			return
		}
	}
}

func (s *Service) startProgram(
	conn *application.StreamConn, opening streamOpening, started <-chan struct{},
) (*runningProgram, Start, error) {
	node := s.DescribeNode()
	agent, err := s.findAgent(opening.Agent, node)
	if err != nil {
		return nil, Start{}, err
	}

	start, args := s.placeTabCompletion(opening.Path), agent.Args
	if !agent.Completion {
		var extra []string
		if start, extra, err = s.placeChat(agent); err != nil {
			return nil, Start{}, err
		}

		args = slices.Concat(args, extra)
	}

	var variables []string
	if node.Path != "" {
		variables = append(variables, pathVariable(filepath.Dir(node.Path)))
	}

	skills := strings.NewReplacer("{skills}", strings.Join(listSkillFolders(start.Folders), ","))
	for _, line := range agent.Env {
		variables = append(variables, skills.Replace(line))
	}

	proc, err := program.Start(context.Background(), program.Program{
		Path:         agent.Program,
		Args:         args,
		Folder:       start.Folder,
		Variables:    variables,
		EndsChildren: true, // its MCP servers, and the commands it left running
		OnOutput: func(line []byte) {
			<-started
			if conn.Send(line) != nil {
				_ = conn.Close()
			}
		},
		OnError: func(line []byte) {
			application.Get().Logger.Info(string(line), "agent", opening.Agent)
		},
	})
	if err != nil {
		return nil, Start{}, err
	}

	return &runningProgram{process: proc, agent: agent, folder: start.Folder}, start, nil
}

func (s *Service) placeChat(agent Agent) (Start, []string, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return s.placeTabCompletion(""), nil, nil
	}

	folder, err := s.Workspace.CreateAgentFolder()
	if err != nil {
		return Start{}, nil, err
	}

	start := Start{
		Folder:     folder,
		PlanFolder: filepath.Join(folder, plansFolder),
		Folders:    []string{},
	}
	for _, mod := range s.Workspace.ListMods() {
		if !mod.Broken && !mod.External {
			start.Folders = append(start.Folders, mod.Folder)
		}
	}

	for _, added := range ws.Folders[1:] {
		if files.IsFolder(added.Folder) {
			start.Folders = append(start.Folders, added.Folder)
		}
	}

	start.Instructions = describeAskedAgentFiles(s.ListAgentFiles(), agent.ID)

	var args []string
	if agent.FolderArg != "" {
		for _, dir := range start.Folders {
			args = append(args, agent.FolderArg, dir)
		}
	}

	readOnly := s.Workspace.ListReadOnlyFolders()
	switch {
	case agent.DenyArg != "":
		// Copilot CLI ends a deny rule at ")", so path parentheses become "?" wildcards.
		plain := strings.NewReplacer("(", "?", ")", "?")
		for _, root := range readOnly {
			escaped := plain.Replace(filepath.ToSlash(root.Folder))
			args = append(args, fmt.Sprintf(agent.DenyArg, escaped))
		}

	case agent.Guards:
		var allowed, denied []string
		if agent.ShellRules {
			config := s.Workspace.Config
			allowed = config.ListSetting("", "agents.shellAllowed")
			denied = config.ListSetting("", "agents.shellDenied")
		}

		skillFolders := listSkillFolders(append([]string{folder}, start.Folders...))
		start.Meta = buildClaudeSettings(readOnly, allowed, denied, skillFolders)
	}

	return start, args, nil
}

func buildClaudeSettings(
	readOnly []game.Root, allowPrefixes, denyPrefixes, skillFolders []string,
) map[string]any {
	deny := make([]string, len(readOnly), len(readOnly)+len(denyPrefixes))
	for pos, root := range readOnly {
		path := filepath.ToSlash(root.Folder)
		if volume := filepath.VolumeName(root.Folder); len(volume) == 2 {
			path = "/" + strings.ToLower(volume[:1]) + path[2:]
		}

		deny[pos] = "Edit(/" + path + "/**)"
	}

	allow := make([]string, len(allowPrefixes))
	for pos, prefix := range allowPrefixes {
		allow[pos] = "Bash(" + prefix + ":*)"
	}

	for _, prefix := range denyPrefixes {
		deny = append(deny, "Bash("+prefix+":*)")
	}

	plugins := make([]map[string]any, len(skillFolders))
	for pos, skills := range skillFolders {
		plugins[pos] = map[string]any{"type": "local", "path": filepath.Dir(skills)}
	}

	options := map[string]any{
		"settings": map[string]any{
			"permissions":    map[string]any{"allow": allow, "deny": deny},
			"plansDirectory": plansFolder,
		},
		"env":     map[string]any{"CLAUDE_CODE_ADDITIONAL_DIRECTORIES_CLAUDE_MD": "1"},
		"plugins": plugins,
	}

	return map[string]any{"claudeCode": map[string]any{"options": options}}
}

func (s *Service) placeTabCompletion(path string) Start {
	folder, origin := s.Workspace.ResolveFolder(path)
	start := Start{Folder: folder, Folders: []string{}}
	for _, mod := range s.Workspace.ListMods() {
		if !mod.Broken && mod.ID != origin {
			start.Folders = append(start.Folders, mod.Folder)
		}
	}

	return start
}

// ListRunningIn names the agents with a session that runs in a folder, each once.
//
//wails:ignore
func (s *Service) ListRunningIn(folder string) []string {
	var names []string
	s.programs.Range(func(key, _ any) bool {
		if proc := key.(*runningProgram); files.IsWithin(folder, proc.folder) {
			names = append(names, proc.agent.Name)
		}

		return true
	})
	slices.Sort(names)

	return slices.Compact(names)
}

func (s *Service) listPrograms(id string) []*runningProgram {
	var running []*runningProgram
	s.programs.Range(func(key, _ any) bool {
		if proc := key.(*runningProgram); proc.agent.ID == id {
			running = append(running, proc)
		}

		return true
	})

	return running
}

func pathVariable(dir string) string {
	return "PATH=" + dir + string(os.PathListSeparator) + os.Getenv("PATH")
}
