// Package git is Code's source control service, backed by the git binary installed on the system.
//
// [Service.IsInstalled] reports whether git is on the PATH, [Service.FindRepository] and
// [Service.ListRepositories] locate repositories across writable workspace folders,
// [Service.ReadStatus] and [Service.ListRefs] inspect working-tree changes and branches,
// [Service.ListCommits], [Service.ListSubjects] and [Service.ListCommitFiles] read history,
// [Service.ListRemotes] lists fetch remotes, [Service.ReadFile] reads a file at a git revision,
// [Service.DiffStaged] returns what is staged as a diff, and [Service.DiffFile] computes changed
// line hunks against HEAD.
//
// [Service.Run] executes a git command of the user's in a repository folder and emits
// [EventChanged] even when git fails, since a failed command can still alter working files;
// [Service.Discard], [Service.Merge], [Service.Pull] and [Service.DeleteBranch] run theirs by it. A
// command that stops at a merge conflict has not failed, and [Service.ReadStatus] has its files. A
// long command is a job of [app.Jobs]. Each command and what it prints are emitted on
// [EventOutput], and nothing of what the service asks git for itself.
package git

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/sergi/go-diff/diffmatchpatch"
	"github.com/wailsapp/wails/v3/pkg/application"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/program"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

const (
	// EventOutput carries a command of the user's as it starts, and then what it prints.
	EventOutput = "git:output"

	// EventChanged carries the folder a command of the user's ran in.
	EventChanged = "git:changed"
)

func init() {
	application.RegisterEvent[string](EventOutput)
	application.RegisterEvent[string](EventChanged)
}

var gitVariables = []string{
	"GIT_TERMINAL_PROMPT=0",
	"LC_ALL=C",
	"GIT_OPTIONAL_LOCKS=0",
	"GIT_LITERAL_PATHSPECS=1", // a file may be named x[1].txt, which is a pattern to git
	"GIT_EDITOR=:",            // a rebase goes on with the messages its commits have
}

var commandLabels = map[string]string{
	"commit": "Committing",
	"merge":  "Merging",
	"fetch":  "Fetching",
	"pull":   "Pulling",
	"push":   "Pushing",
	"rebase": "Rebasing",
}

// A Service runs the system git binary over writable workspace repositories.
type Service struct {
	Workspace *workspace.Service
	Jobs      *app.Jobs

	gitOnce sync.Once
	gitPath string
	gitErr  error
}

// A Repository is one git repository covering one or more writable workspace origins.
type Repository struct {
	Root    string   `json:"root"`
	Origins []string `json:"origins"`
}

// A Remote is one configured fetch remote of a repository.
type Remote struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// IsInstalled reports whether git is available on the system PATH.
func (s *Service) IsInstalled() bool {
	_, err := s.lookupGit()

	return err == nil
}

// Run executes a command of the user's in folder and returns what it printed. A command that stops
// at a merge conflict returns no error.
func (s *Service) Run(folder string, args ...string) (string, error) {
	defer application.Get().Event.Emit(EventChanged, folder)

	var stdout string
	work := func(func(string, int)) error {
		emitOutput("> git " + strings.Join(args, " "))
		var err error
		stdout, err = s.runGit(folder, args, func(line []byte) { emitOutput(string(line)) })
		emitOutput(stdout)
		if strings.Contains(stdout, "CONFLICT") {
			return nil
		}

		return err
	}

	title := describeCommand(args)
	if title == "" {
		err := work(nil)

		return stdout, err
	}

	err := s.Jobs.Run(app.Job{ID: folder, Kind: app.JobGit, Title: title}, work)

	return stdout, err
}

func emitOutput(text string) {
	if text = strings.TrimRight(text, " \r\n"); text != "" {
		application.Get().Event.Emit(EventOutput, text)
	}
}

// FindRepository returns the top-level repository folder containing folder, or false when folder is
// outside any git repository.
func (s *Service) FindRepository(folder string) (string, bool) {
	root, err := s.run(folder, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", false
	}

	return filepath.Clean(filepath.FromSlash(strings.TrimSpace(root))), true
}

// ListRepositories returns the repositories covering writable roots of the open workspace.
func (s *Service) ListRepositories() []Repository {
	var repositories []Repository
	for _, place := range s.Workspace.ListRoots() {
		if place.ReadOnly || place.Missing {
			continue
		}

		root, ok := s.FindRepository(place.Path)
		if !ok {
			continue
		}

		pos := slices.IndexFunc(repositories, func(repo Repository) bool {
			return repo.Root == root
		})
		if pos < 0 {
			repositories = append(repositories, Repository{Root: root})
			pos = len(repositories) - 1
		}

		repositories[pos].Origins = append(repositories[pos].Origins, place.Origin)
	}

	return repositories
}

// ReadFile returns filePath's decoded text at revision (such as "HEAD" or ":0" for staged) inside
// folder.
func (s *Service) ReadFile(folder, revision, filePath string) (string, error) {
	stdout, err := s.run(folder, "show", revision+":"+filepath.ToSlash(filePath))

	return files.DecodeText([]byte(stdout)).Text, err
}

// DiffStaged returns the diff between the last commit of root and what is staged.
func (s *Service) DiffStaged(root string) (string, error) {
	return s.run(root, "diff", "--cached")
}

// ListRemotes returns every fetch remote configured on root.
func (s *Service) ListRemotes(root string) ([]Remote, error) {
	stdout, err := s.run(root, "remote", "-v")
	if err != nil {
		return nil, err
	}

	remotes := []Remote{}
	for line := range strings.Lines(stdout) {
		label, rest, _ := strings.Cut(strings.TrimRight(line, "\r\n"), "\t")
		if address, ok := strings.CutSuffix(rest, " (fetch)"); ok {
			remotes = append(remotes, Remote{Label: label, URL: address})
		}
	}

	return remotes, nil
}

// Discard restores tracked paths to what is staged of them, or to the last commit, deletes
// untracked paths, and clears any pending agent review on each path. The paths are root's own.
func (s *Service) Discard(root string, paths []string) error {
	if len(paths) == 0 {
		return nil
	}

	stdout, err := s.run(root, slices.Concat([]string{"ls-files", "-z", "--"}, paths)...)
	if err != nil {
		return err
	}

	tracked := splitRecords(stdout)
	if len(tracked) > 0 {
		_, err = s.Run(root, slices.Concat([]string{"restore", "--worktree", "--"}, tracked)...)
		if err != nil {
			return err
		}
	}

	untracked := slices.DeleteFunc(slices.Clone(paths), func(rel string) bool {
		return slices.Contains(tracked, rel)
	})
	if len(untracked) > 0 {
		_, err = s.Run(root, slices.Concat([]string{"clean", "-f", "--"}, untracked)...)
		if err != nil {
			return err
		}
	}

	for _, rel := range paths {
		// A review ends only in an open workspace, and there is none to end without one.
		_ = s.Workspace.KeepFile(filepath.Join(root, rel))
	}

	return nil
}

// Merge merges branch name into the current branch.
func (s *Service) Merge(root, name string) error {
	_, err := s.Run(root, "merge", "--no-edit", name)

	return err
}

// Pull pulls a remote branch formatted as "remote/branch" into the current branch.
func (s *Service) Pull(root, gitRef string) error {
	remote, branch, _ := strings.Cut(gitRef, "/")
	_, err := s.Run(root, "pull", remote, branch)

	return err
}

// DeleteBranch returns how many commits branch name has that no other branch, remote branch or git
// tag has. It deletes the branch where there are none, or where force is true.
func (s *Service) DeleteBranch(root, name string, force bool) (int, error) {
	stdout, err := s.run(root, "rev-list", "--count", "refs/heads/"+name,
		"--not", "--exclude="+name, "--branches", "--remotes", "--tags")
	if err != nil {
		return 0, err
	}

	count, err := strconv.Atoi(strings.TrimSpace(stdout))
	if err != nil || count > 0 && !force {
		return count, err
	}

	_, err = s.Run(root, "branch", "-D", name)

	return count, err
}

func (s *Service) lookupGit() (string, error) {
	s.gitOnce.Do(func() {
		found, err := exec.LookPath("git")
		if err != nil {
			s.gitErr = fmt.Errorf("git is not installed: %w", err)

			return
		}

		s.gitPath = found
	})

	return s.gitPath, s.gitErr
}

func (s *Service) run(folder string, args ...string) (string, error) {
	return s.runGit(folder, args, nil)
}

func (s *Service) runGit(folder string, args []string, onError func([]byte)) (string, error) {
	gitPath, err := s.lookupGit()
	if err != nil {
		return "", err
	}

	output, err := program.Run(context.Background(), program.Program{
		Path:      gitPath,
		Args:      slices.Concat([]string{"-C", folder}, args),
		Variables: gitVariables,
		OnError:   onError,
	})

	return string(output), err
}

func describeCommand(args []string) string {
	if len(args) == 0 {
		return ""
	}

	if args[0] == "push" && slices.Contains(args, "-u") {
		return "Publishing the branch"
	}

	return commandLabels[args[0]]
}

func (s *Service) locateChanges(root string, changes []Change) {
	paths := make([]string, len(changes))
	for i, change := range changes {
		paths[i] = change.Path
	}

	for i, place := range s.locate(root, paths) {
		changes[i].Place = place
	}
}

func (s *Service) locate(root string, paths []string) []workspace.Place {
	places := make([]workspace.Place, len(paths))
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return places
	}

	for i, relPath := range paths {
		places[i] = ws.Locate(filepath.Join(root, relPath))
		places[i].IsDir = strings.HasSuffix(relPath, "/")
	}

	return places
}

// A Commit is one commit entry in a repository's log.
type Commit struct {
	Hash    string    `json:"hash"`
	Short   string    `json:"short"`
	Parents []string  `json:"parents"`
	Date    time.Time `json:"date"`
	Subject string    `json:"subject"`
	Refs    []Ref     `json:"refs"`
}

// ListCommits returns up to limit commits reachable from refs (or HEAD when refs is empty), newest
// first, or an empty slice in a repository with no commits yet.
func (s *Service) ListCommits(folder string, limit int, refs []string) ([]Commit, error) {
	args := slices.Concat([]string{
		"log",
		fmt.Sprintf("--max-count=%d", limit),
		"--decorate=full",
		"--format=%H%x00%h%x00%P%x00%aI%x00%s%x00%D%x1e",
	}, refs, []string{"--"})
	stdout, err := s.run(folder, args...)
	if err != nil {
		if _, headErr := s.run(folder, "rev-parse", "--verify", "-q", "HEAD"); headErr != nil {
			return []Commit{}, nil
		}

		return nil, err
	}

	commits := []Commit{}
	for record := range strings.SplitSeq(stdout, "\x1e") {
		if record = strings.TrimSpace(record); record == "" {
			continue
		}

		fields := strings.Split(record, "\x00")
		date, err := time.Parse(time.RFC3339, fields[3])
		if err != nil {
			return nil, err
		}

		decorated := []Ref{}
		for decoration := range strings.SplitSeq(fields[5], ", ") {
			name, current := strings.CutPrefix(decoration, "HEAD -> ")
			name, kind := classifyRef(strings.TrimPrefix(name, "tag: "))
			isRemoteHead := kind == "remote" && strings.HasSuffix(name, "/HEAD")
			if name != "" && !isRemoteHead {
				decorated = append(decorated, Ref{Name: name, Kind: kind, Current: current})
			}
		}

		commits = append(commits, Commit{
			Hash:    fields[0],
			Short:   fields[1],
			Parents: strings.Fields(fields[2]),
			Date:    date,
			Subject: fields[4],
			Refs:    decorated,
		})
	}

	return commits, nil
}

// ListSubjects returns commit subjects affecting folder since cutoff (or all commits when cutoff is
// zero), newest first.
func (s *Service) ListSubjects(folder string, cutoff time.Time) ([]string, error) {
	args := []string{"log", "--format=%s"}
	if !cutoff.IsZero() {
		args = append(args, "--since="+cutoff.Format(time.RFC3339))
	}

	stdout, err := s.run(folder, append(args, "--", ".")...)
	if err != nil {
		return nil, err
	}

	lines := strings.Split(strings.ReplaceAll(stdout, "\r\n", "\n"), "\n")

	return slices.DeleteFunc(lines, func(subject string) bool { return subject == "" }), nil
}

// ListCommitFiles returns the files changed by commit hash in root.
func (s *Service) ListCommitFiles(root, hash string) ([]Change, error) {
	stdout, err := s.run(root, "show", "--name-status", "--format=", "-z", hash)
	if err != nil {
		return nil, err
	}

	changes := []Change{}
	records := splitRecords(stdout)
	for len(records) >= 2 {
		change := Change{Status: classifyStatus(records[0]), Path: records[1]}
		records = records[2:]
		if change.Status == "renamed" {
			change.From, change.Path = change.Path, records[0]
			records = records[1:]
		}

		changes = append(changes, change)
	}

	s.locateChanges(root, changes)

	return changes, nil
}

// A Hunk is one contiguous run of lines changed against a file's last commit. Removed runs mark the
// preceding line.
type Hunk struct {
	Kind  string `json:"kind"`
	Start int    `json:"start"`
	End   int    `json:"end"`
}

// DiffFile returns the changed line hunks between text and filePath's HEAD version, or an empty
// slice when git does not track filePath yet.
func (s *Service) DiffFile(filePath, text string) ([]Hunk, error) {
	folder, rel := filepath.Dir(filePath), "./"+filepath.Base(filePath)
	committed, err := s.ReadFile(folder, "HEAD", rel)
	if err != nil {
		return []Hunk{}, nil
	}

	differ := diffmatchpatch.New()
	first, second, _ := differ.DiffLinesToRunes(
		strings.ReplaceAll(committed, "\r\n", "\n"),
		strings.ReplaceAll(text, "\r\n", "\n"),
	)

	hunks := []Hunk{}
	line, added, removed := 1, 0, 0
	for _, piece := range differ.DiffMainRunes(first, second, false) {
		count := utf8.RuneCountInString(piece.Text)
		switch piece.Type {
		case diffmatchpatch.DiffInsert:
			added += count
		case diffmatchpatch.DiffDelete:
			removed += count
		case diffmatchpatch.DiffEqual:
			hunks = appendHunk(hunks, line, added, removed)
			line, added, removed = line+added+count, 0, 0
		}
	}

	return appendHunk(hunks, line, added, removed), nil
}

func appendHunk(hunks []Hunk, line, added, removed int) []Hunk {
	switch {
	case added > 0:
		kind := "added"
		if removed > 0 {
			kind = "changed"
		}

		return append(hunks, Hunk{Kind: kind, Start: line, End: line + added - 1})

	case removed > 0:
		marked := max(line-1, 1)

		return append(hunks, Hunk{Kind: "removed", Start: marked, End: marked})
	}

	return hunks
}
