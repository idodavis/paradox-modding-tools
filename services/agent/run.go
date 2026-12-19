package agent

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/program"
	"paradox-modding-tools/services/app"
)

// A StartRequest is the first message of a window on StreamAgent: which agent to start.
type StartRequest struct {
	AgentID string `json:"agentId"`

	// ActiveFile is the path of the file the window shows. An agent that answers tab completion
	// starts in its mod.
	ActiveFile string `json:"activeFile"`
}

// A StartedAgent answers a StartRequest. With an Error the agent did not start, and no message
// follows.
type StartedAgent struct {
	Error string `json:"error"`

	// RunID is what BeginTurn is called with.
	RunID string `json:"runId"`

	// Folder is the folder it started in, and OtherFolders are those it may work in too. Each of
	// its sessions is given both.
	Folder       string   `json:"folder"`
	OtherFolders []string `json:"otherFolders"`

	// PlanFolders are the folders it writes its plans in, which are no change to review.
	PlanFolders []string `json:"planFolders"`

	// SessionSettings are what each session is given in the protocol's field for an agent's own.
	SessionSettings map[string]any `json:"sessionSettings"`

	// AskedFiles is the text that asks it to read the instruction files it does not load by
	// itself, for the first prompt of a session, and "" where there are none.
	AskedFiles string `json:"askedFiles"`
}

// An EndedAgent is the last message on StreamAgent, sent where the program ended by itself.
type EndedAgent struct {
	Ended string `json:"ended"` // the reason, for the user to read
}

// A runningAgent is a program an app window has open.
type runningAgent struct {
	id            string
	agent         *OfferedAgent
	installFolder string
	planFolders   []string
	process       *program.Process
}

// serveAgent runs an agent for one app window, until that closes the stream or the program ends.
func (s *Service) serveAgent(conn *application.StreamConn) {
	s.working.Add(1)
	defer s.working.Done()

	var request StartRequest
	if err := conn.ReceiveJSON(&request); err != nil {
		return // the window has gone, or is no page of PMT's
	}

	// The window takes the first message as the answer, so no line of the agent goes before it.
	answered := make(chan struct{})
	started, running, err := s.start(conn, request, func(line []byte) {
		<-answered

		// It fails once the window has closed the stream, which stops the program.
		_ = conn.Send(line)
	})
	s.setLastError(request.AgentID, err)
	if err != nil {
		started = StartedAgent{Error: err.Error()}
	}
	_ = conn.SendJSON(started)
	close(answered)
	if err != nil {
		return
	}

	s.working.Go(func() {
		reason := running.process.Wait()
		s.removeRunning(running)
		s.endTurns(running.id)
		if errors.Is(reason, program.ErrStopped) {
			return
		}

		if reason == nil {
			reason = fmt.Errorf("%s ended", running.agent.Name)
		}
		s.app.Logger.Error("an agent ended", "agent", running.agent.ID, "error", reason)
		s.setLastError(running.agent.ID, reason)
		_ = conn.SendJSON(EndedAgent{Ended: reason.Error()})
		_ = conn.Close()
	})

	for {
		line, err := conn.Receive()
		if err != nil {
			break
		}
		if _, err := running.process.Write(append(line, '\n')); err != nil {
			break // the program has ended, and the goroutine above says why
		}
	}
	running.process.Stop()
}

// start starts an agent for a window, with onOutput given each line it writes.
func (s *Service) start(
	conn *application.StreamConn, request StartRequest, onOutput func(line []byte),
) (StartedAgent, *runningAgent, error) {
	agent, err := lookupOffered(request.AgentID)
	if err != nil {
		return StartedAgent{}, nil, err
	}

	starting, installed, err := s.describeProgram(agent)
	if err != nil {
		return StartedAgent{}, nil, err
	}

	started, err := s.resolveFolders(agent, request.ActiveFile)
	if err != nil {
		return StartedAgent{}, nil, err
	}

	values := s.resolvePlaceholders(agent, started)
	if err := writeAgentFiles(agent, started.Folder, values); err != nil {
		return StartedAgent{}, nil, err
	}

	started.RunID, started.PlanFolders = rand.Text(), values.fillTexts(agent.planFolders)
	started.SessionSettings, _ = values.fill(agent.session).(map[string]any)
	if agent.CompletesFor == "" {
		started.AskedFiles = describeAskedFiles(s.ListAgentFiles(), agent.ID)
		s.working.Go(s.prepareCopy)
	}

	starting.Args = slices.Concat(starting.Args, installed.Arguments, values.fillTexts(agent.arguments))
	starting.Args = append(starting.Args, s.listHelpArguments(agent, starting, values)...)
	starting.Variables = append(starting.Variables, values.fillVariables(agent.variables)...)
	starting.Folder, starting.OnOutput = started.Folder, onOutput
	starting.OnError = func(line []byte) {
		s.app.Logger.Info("an agent's error output", "agent", agent.ID, "line", string(line))
	}

	process, err := program.Start(conn.Context(), starting)
	if err != nil {
		return StartedAgent{}, nil, err
	}

	running := &runningAgent{
		id: started.RunID, agent: agent, installFolder: installed.folder, planFolders: started.PlanFolders,
		process: process,
	}
	s.mu.Lock()
	s.running = append(s.running, running)
	s.mu.Unlock()

	return started, running, nil
}

func (s *Service) removeRunning(running *runningAgent) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.running = slices.DeleteFunc(s.running, func(other *runningAgent) bool { return other == running })
}

// listRunning returns what runs of the agent with an id.
func (s *Service) listRunning(id string) []*runningAgent {
	s.mu.Lock()
	defer s.mu.Unlock()

	return slices.DeleteFunc(slices.Clone(s.running), func(running *runningAgent) bool { return running.agent.ID != id })
}

// lookupRunning returns the running agent with the RunID its StartedAgent has.
func (s *Service) lookupRunning(runID string) (*runningAgent, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	position := slices.IndexFunc(s.running, func(running *runningAgent) bool { return running.id == runID })
	if position < 0 {
		return nil, false
	}

	return s.running[position], true
}

// setLastError keeps why an agent did not start or ended, for ListAgents. A nil error forgets it.
func (s *Service) setLastError(id string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.lastErrors, id)
	if err != nil {
		s.lastErrors[id] = err.Error()
	}
	s.app.Event.Emit(EventAgentsChanged)
}

// describeProgram returns the program an agent runs as, with the arguments and variables that
// every run of it needs, and the install it is of.
func (s *Service) describeProgram(agent *OfferedAgent) (program.Program, agentInstall, error) {
	installed, ok := s.findInstall(agent.ID)
	if !ok {
		return program.Program{}, installed, fmt.Errorf("%s is not installed", agent.Name)
	}

	userPath := ""
	if installed.UsesUserProgram {
		if userPath, ok = findUserProgram(agent); !ok {
			return program.Program{}, installed, fmt.Errorf(
				"%s ran on your own %s, which is gone: install %s again", agent.Name, agent.userProgram.name, agent.Name)
		}
	}

	if !agent.NeedsNode {
		if userPath == "" {
			userPath = installed.resolveProgram()
		}

		return program.Program{Path: userPath}, installed, nil
	}

	node := s.FindNode()
	if node.Path == "" {
		return program.Program{}, installed, fmt.Errorf("%s needs Node %d or newer", agent.Name, oldestNode)
	}

	described := program.Program{
		Path: node.Path, Args: []string{installed.resolveProgram()}, Variables: []string{describePath(node)},
	}
	if userPath != "" {
		described.Variables = append(described.Variables, agent.userProgram.variable+"="+userPath)
	}

	return described, installed, nil
}

// resolveFolders returns the folders an agent starts with. A session has the workspace's agent
// folder, with the user's own mods beside it and never the game or an external mod. Tab completion
// has the active file's mod with every other beside it, since it changes no file. With no workspace
// open an agent has an empty folder of PMT's own, where the user can still sign in.
func (s *Service) resolveFolders(agent *OfferedAgent, activeFile string) (StartedAgent, error) {
	open := s.workspace.FindOpenWorkspace()
	if open != nil && agent.CompletesFor == "" {
		folder, err := s.workspace.CreateAgentFolder()
		if err != nil {
			return StartedAgent{}, err
		}

		return StartedAgent{Folder: folder, OtherFolders: open.ListOwnFolders()[1:]}, nil
	}

	var folders []string
	if open != nil {
		for _, mod := range open.Mods {
			if !mod.IsMissing {
				folders = append(folders, mod.Folder)
			}
		}
	}
	if len(folders) == 0 {
		folder := s.resolveInstalls("no-workspace")

		return StartedAgent{Folder: folder}, os.MkdirAll(folder, 0o755)
	}

	first := max(0, slices.IndexFunc(folders, func(folder string) bool { return files.IsWithin(folder, activeFile) }))

	return StartedAgent{Folder: folders[first], OtherFolders: slices.Delete(slices.Clone(folders), first, first+1)}, nil
}

// resolvePlaceholders returns what the placeholders of an agent stand for where it starts.
func (s *Service) resolvePlaceholders(agent *OfferedAgent, started StartedAgent) placeholderValues {
	settings := s.config.Config().Settings
	lists := map[string][]string{
		"mods":    started.OtherFolders,
		"folders": append([]string{started.Folder}, started.OtherFolders...),
		"allowed": app.ReadSetting[[]string](app.ShellAllowedSetting, settings),
		"denied":  app.ReadSetting[[]string](app.ShellDeniedSetting, settings),
	}

	for name, regexpName := range map[string]string{"allowed": "allowed_regexp", "denied": "denied_regexp"} {
		lists[regexpName] = nil
		for _, command := range lists[name] {
			lists[regexpName] = append(lists[regexpName], regexp.QuoteMeta(command))
		}
	}

	lists["read_only"] = nil
	if open := s.workspace.FindOpenWorkspace(); open != nil {
		for _, readOnly := range open.ListReadOnlyFolders() {
			lists["read_only"] = append(lists["read_only"], toRulePath(agent, readOnly.Folder))
		}
	}

	// Without a home no agent finds its sign-in, and it says so itself.
	home, _ := os.UserHomeDir()

	return placeholderValues{texts: map[string]string{"agent_folder": started.Folder, "home": home}, lists: lists}
}

// listHelpArguments returns those of an agent's arguments that only some versions of it take, which
// are the ones the help of this one names.
func (s *Service) listHelpArguments(
	agent *OfferedAgent, starting program.Program, values placeholderValues,
) []string {
	if len(agent.helpArguments) == 0 {
		return nil
	}

	// Antigravity writes its help as an error, and another may write it to its output.
	var errorText strings.Builder
	starting.Args = append(slices.Clone(starting.Args), "--help")
	starting.OnError = func(line []byte) { fmt.Fprintf(&errorText, "%s\n", line) }

	// A help that fails names no argument.
	output, _ := program.Run(s.app.Context(), starting)
	help := string(output) + errorText.String()

	return slices.DeleteFunc(values.fillTexts(agent.helpArguments), func(argument string) bool {
		name, _, _ := strings.Cut(argument, "=")

		return !strings.Contains(help, name)
	})
}

// writeAgentFiles writes the files an agent reads its settings from into the folder it starts in.
// Each is JSON, and what else the agent keeps in one stays.
func writeAgentFiles(agent *OfferedAgent, folder string, values placeholderValues) error {
	for relativePath, settings := range agent.settingsFiles {
		path := files.Join(folder, relativePath)
		kept := map[string]any{}
		content, err := os.ReadFile(path)
		if err == nil {
			err = json.Unmarshal(content, &kept)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s: %w", path, err)
		}

		written, _ := values.fill(settings).(map[string]any)
		maps.Copy(kept, written)
		if content, err = json.MarshalIndent(kept, "", "  "); err != nil {
			return err
		}
		if err := files.WriteContent(path, append(content, '\n')); err != nil {
			return err
		}
	}

	return nil
}

// DeleteSession deletes a session with an agent whose protocol cannot, by the agent's own program,
// and the plans it wrote there. An agent that deletes its sessions itself is an error.
func (s *Service) DeleteSession(agentID, sessionID string) error {
	agent, err := lookupOffered(agentID)
	if err != nil {
		return err
	}
	if agent.deletion == nil {
		return fmt.Errorf("%s deletes its sessions itself", agent.Name)
	}

	// The id goes into a path, so it may name nothing but a folder right there.
	if !regexp.MustCompile(`^[A-Za-z0-9_-]+$`).MatchString(sessionID) {
		return fmt.Errorf("%q is no id of a session", sessionID)
	}

	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return err
	}

	deleting, _, err := s.describeProgram(agent)
	if err != nil {
		return err
	}

	values := s.resolvePlaceholders(agent, StartedAgent{Folder: open.AgentFolder})
	values.texts["session"] = sessionID
	deleting.Args = append(deleting.Args, values.fillTexts(agent.deletion.arguments)...)
	deleting.Variables = append(deleting.Variables, values.fillVariables(agent.deletion.variables)...)
	if _, err := program.Run(s.app.Context(), deleting); err != nil {
		return err
	}

	for _, folder := range values.fillTexts(agent.planFolders) {
		err = errors.Join(err, os.RemoveAll(filepath.Join(folder, sessionID)))
	}

	return err
}
