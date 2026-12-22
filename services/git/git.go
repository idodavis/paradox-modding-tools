// Package git is the service of Code's source control: it runs the git this computer has in the
// repositories of the open workspace's own folders, and reads what git writes. PMT ships no git.
//
// [Service.ReadStatus] is the one answer of what git says of the workspace: its repositories, each
// with its branch, its remotes and its changed files, and the folders in none. The Source control
// view, the explorer's marks and the status bar's branch read it. The branch menu asks
// [Service.ListRefs], the Graph [Service.ListCommits] and [Service.ListCommitFiles], a compare's
// side at a commit [Service.ReadFile], and an editor's bars [Service.ListChangedLines].
//
// Everything that changes a repository is an [Act], which the frontend names in
// [Service.RunAct] with what it acts on, and never a git argument. An act that loses work answers
// with its question first. One that may take long runs as a job. [EventChanged] tells when an act
// has run, also when git failed, and [Service.ListOutput] then has what git wrote.
//
// git is never run in the game's folder or an external mod's. It runs with English messages, asks
// for no password, and takes no lock to read. An act that fails returns what git wrote.
package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/program"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

// EventChanged is sent when an act has run in a repository, whether git did it or failed. What
// git says of the workspace is then stale, and so is its output. It carries no data.
const EventChanged = "git:changed"

func init() {
	application.RegisterEvent[application.Void](EventChanged)
}

// A Service runs git for the open workspace.
type Service struct {
	app       *application.App
	jobs      *app.RunningJobs
	workspace *workspace.Service

	// gitPath is "" where this computer has no git.
	gitPath string

	mu     sync.Mutex
	output []string // the newest lines git wrote for an act, guarded by mu
}

// NewService returns a Service for the workspace that is open in another. It looks for git once,
// so a git installed later is found when PMT next starts.
func NewService(wailsApp *application.App, jobs *app.RunningJobs, workspaceService *workspace.Service) *Service {
	gitPath, _ := program.Find("git", nil) // the error is that there is none, which "" says

	return &Service{app: wailsApp, jobs: jobs, workspace: workspaceService, gitPath: gitPath}
}

// ListOutput returns the newest 300 lines git wrote while acts ran, the oldest first.
func (s *Service) ListOutput() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return slices.Clone(s.output)
}

// read runs git in a folder to its end and returns what it wrote, without its last line ending.
func (s *Service) read(folder string, args ...string) (string, error) {
	output, err := program.Run(s.app.Context(), s.makeProgram(folder, args))

	return strings.TrimRight(string(output), "\r\n"), err
}

// runStep runs git in a folder to its end for an act, and keeps each line it writes for ListOutput.
func (s *Service) runStep(ctx context.Context, folder string, args []string) error {
	step := s.makeProgram(folder, args)
	step.OnOutput, step.OnError = s.addOutput, s.addOutput
	_, err := program.Run(ctx, step)

	return err
}

func (s *Service) makeProgram(folder string, args []string) program.Program {
	return program.Program{
		Path: s.gitPath, Folder: folder,
		// A read then never waits for a git the user runs elsewhere, nor that one for PMT.
		Args: append([]string{"--no-optional-locks"}, args...),
		// The first is for messages PMT can tell apart, and the second keeps git from waiting for
		// a password that nobody sees it ask for.
		Variables: []string{"LC_ALL=C", "GIT_TERMINAL_PROMPT=0"},
	}
}

func (s *Service) addOutput(line []byte) {
	const outputLimit = 300

	s.mu.Lock()
	defer s.mu.Unlock()

	s.output = append(s.output, string(line))
	s.output = s.output[max(len(s.output)-outputLimit, 0):]
}

// verifyRepository returns the open workspace, or an error where git is not installed or a
// repository's folder is not the workspace's own alone, so that git changes no other folder.
func (s *Service) verifyRepository(folder string) (*workspace.OpenWorkspace, error) {
	if s.gitPath == "" {
		return nil, errors.New("git is not installed on this computer")
	}

	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return nil, err
	}

	// git acts on the whole repository a folder is in, as reset --hard does, so it is the
	// repository's folder that must hold the workspace's own alone. A folder in none is one to
	// init.
	if topLevel, err := s.read(folder, "rev-parse", "--show-toplevel"); err == nil {
		folder = filepath.FromSlash(topLevel)
	}

	ownFolders := open.ListOwnFolders()
	if !slices.ContainsFunc(ownFolders, func(own string) bool { return files.IsWithin(folder, own) }) {
		return nil, fmt.Errorf("%s holds no folder of the workspace's own", folder)
	}
	if !holdsOwnAlone(folder, ownFolders) {
		return nil, fmt.Errorf("%s holds folders that are not the workspace's own, as another author's mod, "+
			"which discarding would delete, so PMT runs no git there", folder)
	}

	return open, nil
}

// holdsOwnAlone reports whether a folder is one of the own folders, is in one, or holds nothing
// but loose files and folders that each are so. git's own folder and the other dot folders are
// passed over.
func holdsOwnAlone(folder string, ownFolders []string) bool {
	if slices.ContainsFunc(ownFolders, func(own string) bool { return files.IsWithin(own, folder) }) {
		return true
	}
	if !slices.ContainsFunc(ownFolders, func(own string) bool { return files.IsUnder(folder, own) }) {
		return false
	}

	entries, err := os.ReadDir(folder)
	if err != nil {
		return false
	}

	for _, entry := range entries {
		isPassed := !entry.IsDir() || strings.HasPrefix(entry.Name(), ".")
		if !isPassed && !holdsOwnAlone(filepath.Join(folder, entry.Name()), ownFolders) {
			return false
		}
	}

	return true
}

// isRefusal reports whether an error is git's own word that it will not do what was asked.
func isRefusal(err error) bool {
	_, ok := errors.AsType[*program.ExitError](err)

	return ok
}
