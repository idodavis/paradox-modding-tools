// Package agent is the service of the coding agents: which there are, what they follow, and the
// review of what they change.
//
// Settings is given the agents by [Service.ListAgents], and asks their servers for the newest
// versions with [Service.FetchNewestVersions]. [Service.InstallAgent], [Service.UninstallAgent] and
// [Service.InstallNode] change what is installed, as jobs, and [EventAgentsChanged] tells of every
// change of an agent. [Service.ListAgentFiles] gives the files the agents follow, which
// [Service.CreateAgentFile] and [Service.MoveAgentFile] make and move.
//
// An app window runs an agent by opening the stream [StreamAgent]. It sends a [StartRequest] and
// receives a [StartedAgent], and from then on each message is one line of the Agent Client
// Protocol, which the page alone speaks. The last message is an [EndedAgent] where the agent ended
// by itself. Closing the stream ends the agent.
//
// The page calls [Service.BeginTurn] before each prompt, [Service.NoteFiles] as the agent names the
// files it changes, and [Service.EndTurn] once it has answered. What changed on disk in between is
// the agent's, and what the user typed meanwhile is not. Those changes are under review until the
// user answers them with [Service.KeepChanges] or [Service.UndoChanges]. [Service.ListReviews] and
// [Service.OpenReview] show them, and [EventReviewsChanged] tells of each change of them. The
// reviews of a workspace are kept on disk, and a change of the game or of an external mod is put
// back at once where PMT can.
//
// An error that no call waits for is written to the app's own log, as is what an agent writes to
// its error output. Why an agent last ended or did not start is in its LastError too.
package agent

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"paradox-modding-tools/internal/fetch"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

// StreamAgent is the name of the stream that runs an agent for an app window.
const StreamAgent = "agent"

const (
	// EventAgentsChanged is sent when an agent was installed or uninstalled or is being, when a
	// newer version of one is known, and when one ended or did not start. It carries no data.
	EventAgentsChanged = "agent:agents-changed"

	// EventReviewsChanged is sent when a file came under review, or its changes are others. It
	// carries no data.
	EventReviewsChanged = "agent:reviews-changed"
)

func init() {
	application.RegisterEvent[application.Void](EventAgentsChanged)
	application.RegisterEvent[application.Void](EventReviewsChanged)
}

// The keys of the settings that hold how the shell commands begin that an agent may run without
// asking, and those it may never run.
const (
	ShellAllowedSetting = "agents.shellAllowed"
	ShellDeniedSetting  = "agents.shellDenied"
)

// A Service installs and runs the agents, and keeps the reviews of the open workspace.
type Service struct {
	app       *application.App
	config    *app.ConfigFile
	jobs      *app.RunningJobs
	folders   app.Folders
	client    *fetch.Client
	workspace *workspace.Service
	reviews   *openReviews

	mu         sync.Mutex
	installing map[string]bool   // by the agent's id, guarded by mu
	running    []*runningAgent   // guarded by mu
	lastErrors map[string]string // by the agent's id, guarded by mu

	working sync.WaitGroup
}

// NewService returns a Service with no agent running.
func NewService(
	wailsApp *application.App, config *app.ConfigFile, jobs *app.RunningJobs, folders app.Folders,
	client *fetch.Client, workspaceService *workspace.Service,
) *Service {
	return &Service{
		app: wailsApp, config: config, jobs: jobs, folders: folders, client: client, workspace: workspaceService,
		reviews:    &openReviews{app: wailsApp, workspace: workspaceService, folders: folders},
		installing: map[string]bool{}, lastErrors: map[string]string{},
	}
}

// ServiceStartup serves StreamAgent and starts following what changes the reviews, until ctx is
// canceled.
func (s *Service) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	s.app.HandleStream(StreamAgent, s.serveAgent)
	s.working.Go(func() { s.followReviews(ctx) })

	return nil
}

// ServiceShutdown waits until every agent has ended and the reviews are kept.
func (s *Service) ServiceShutdown() error {
	s.working.Wait()
	s.keepReviews()

	return nil
}

// followReviews brings the reviews up to date as files and workspaces change, and keeps them on
// disk.
func (s *Service) followReviews(ctx context.Context) {
	// Typing changes a file many times a second, and the reviews follow it twice a second.
	const interval = time.Second / 2

	filesChanged, configChanged := make(chan struct{}, 1), make(chan struct{}, 1)
	followed := map[string]chan struct{}{
		workspace.EventFilesChanged: filesChanged, workspace.EventOpenWorkspaceChanged: filesChanged,
		EventReviewsChanged: filesChanged, app.EventConfigChanged: configChanged,
	}
	for name, changed := range followed {
		defer s.app.Event.On(name, func(*application.CustomEvent) {
			select {
			case changed <- struct{}{}:
			default: // one that waits already tells of this too
			}
		})()
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-configChanged:
			// Not before: a config that could not be read names no workspace, and is never edited.
			if err := s.reviews.deleteGone(s.config.Config().Workspaces); err != nil {
				s.app.Logger.Error("delete the reviews of a workspace that is gone", "error", err)
			}
		case <-filesChanged:
			s.keepReviews()

			select {
			case <-ctx.Done():
			case <-time.After(interval):
			}
		}
	}
}

// keepReviews brings the reviews up to date and writes them.
func (s *Service) keepReviews() {
	err := s.reviews.run(func(*workspace.OpenWorkspace) error { return s.reviews.write() })
	if err != nil && s.workspace.FindOpenWorkspace() != nil {
		s.app.Logger.Error("keep the reviews", "error", err)
	}
}

// An Agent is an agent PMT offers, with what is true of it on this computer.
type Agent struct {
	OfferedAgent

	Description string `json:"description"`

	// NewestVersion is the one its server last named, and "" where PMT has not heard of one.
	NewestVersion string `json:"newestVersion"`

	// InstalledVersion is "" where it is not installed.
	InstalledVersion string `json:"installedVersion"`

	// UserProgramPath is the path of the program the user has of it, and "" where they have none.
	// UsesUserProgram is whether what PMT installed runs on that.
	UserProgramPath string `json:"userProgramPath"`
	UsesUserProgram bool   `json:"usesUserProgram"`

	IsInstalling bool `json:"isInstalling"`

	// LastError is why it ended by itself or did not start when it last ran, and "" for neither.
	LastError string `json:"lastError"`
}

// ListAgents returns the agents, in the order to show them. It asks no server.
func (s *Service) ListAgents() []Agent {
	var agents []Agent
	for _, agent := range offeredAgents {
		listed := Agent{OfferedAgent: agent}
		if kept, ok := s.client.ReadKept(resolveNewestAddress(&agent)); ok {
			// One that cannot be read is as one not heard of. Installing the agent says why.
			newest, _ := parseNewest(&agent, kept.Content)
			listed.Description, listed.NewestVersion = newest.description, newest.version
		}

		listed.UserProgramPath, _ = findUserProgram(&agent)
		if installed, ok := s.findInstall(agent.ID); ok {
			listed.InstalledVersion, listed.UsesUserProgram = installed.Version, installed.UsesUserProgram
			if installed.Program == "" && listed.UserProgramPath != "" {
				listed.InstalledVersion = s.readProgramVersion(listed.UserProgramPath) // the user renews it
			}
		}

		s.mu.Lock()
		listed.IsInstalling, listed.LastError = s.installing[agent.ID], s.lastErrors[agent.ID]
		s.mu.Unlock()
		agents = append(agents, listed)
	}

	return agents
}

// FetchNewestVersions asks the servers of the agents for the newest version of each, where the last
// answer is over a day old.
func (s *Service) FetchNewestVersions() error {
	asked := map[string]bool{}
	var fetchErrors []error
	for _, agent := range offeredAgents {
		address := resolveNewestAddress(&agent)
		if asked[address] {
			continue
		}
		asked[address] = true

		_, err := s.client.FetchKept(s.app.Context(), address, newestMaxAge)
		fetchErrors = append(fetchErrors, err)
	}
	s.app.Event.Emit(EventAgentsChanged)

	return errors.Join(fetchErrors...)
}
