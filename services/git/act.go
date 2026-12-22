package git

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/services/app"
)

// An Act is one thing source control does to a repository, as a row of the acts names it.
type Act string

// The acts.
const (
	ActInit              Act = "init"
	ActAdd               Act = "add"
	ActAddAll            Act = "addAll"
	ActUnstage           Act = "unstage"
	ActUnstageAll        Act = "unstageAll"
	ActDiscard           Act = "discard"
	ActDiscardAll        Act = "discardAll"
	ActCommit            Act = "commit"
	ActCommitAndPush     Act = "commitAndPush"
	ActAmend             Act = "amend"
	ActAmendFiles        Act = "amendFiles"
	ActFetch             Act = "fetch"
	ActPull              Act = "pull"
	ActPullFrom          Act = "pullFrom"
	ActPush              Act = "push"
	ActPublish           Act = "publish"
	ActSync              Act = "sync"
	ActSwitch            Act = "switch"
	ActTrack             Act = "track"
	ActCreateBranch      Act = "createBranch"
	ActDetach            Act = "detach"
	ActMerge             Act = "merge"
	ActDeleteBranch      Act = "deleteBranch"
	ActForceDeleteBranch Act = "forceDeleteBranch"
	ActAddRemote         Act = "addRemote"
	ActAddFirstRemote    Act = "addFirstRemote"
	ActSetRemote         Act = "setRemote"
	ActRemoveRemote      Act = "removeRemote"
)

// An ActRequest names an act and what it acts on. An act reads only the fields its row names.
type ActRequest struct {
	Act Act `json:"act"`

	// Folder is the repository's folder, and for ActInit the folder that becomes one.
	Folder string   `json:"folder"`
	Paths  []string `json:"paths"`

	// Name is the branch, git tag, commit or remote the act is about, and Target the second it
	// needs: the branch a new one starts from, a remote's address, the remote a branch is
	// published to or pulled from.
	Name          string `json:"name"`
	Target        string `json:"target"`
	CommitMessage string `json:"commitMessage"`

	// IsConfirmed is whether the user said yes to the act's question.
	IsConfirmed bool `json:"isConfirmed"`
}

// An ActQuestion is what the user is asked before an act that loses work. On a yes its Act is
// run with the same request, confirmed.
type ActQuestion struct {
	Act          Act    `json:"act"`
	Title        string `json:"title"`
	Description  string `json:"description"`
	ConfirmLabel string `json:"confirmLabel"`
}

// An actRow says how one act is run.
type actRow struct {
	// steps are the git commands it runs, in order, each as git's arguments. {name}, {target} and
	// {message} stand for the request's, and an argument that is {paths}, {tracked} or
	// {untracked} for every path of the request, for those git tracks and for those it does not.
	// A step with none of the paths it names is passed over.
	steps [][]string

	// title is the job's while it runs, and "" for an act that is no job since it ends at once.
	title string

	// question is asked before the act is run, with {name} and {files} for the request's.
	question *ActQuestion

	// refusedAct is the act whose question is asked where git refuses this one.
	refusedAct Act

	// stopsOnMergeConflict is whether a failure that leaves merge conflicts is no error: the
	// markers are in the files, for the editor.
	stopsOnMergeConflict bool
}

// acts are the acts of source control. git's arguments are read from its documentation, at
// git-scm.com.
var acts = map[Act]actRow{
	ActAdd:        {steps: [][]string{{"add", "--", "{paths}"}}},
	ActAddAll:     {steps: [][]string{{"add", "--all"}}},
	ActAddRemote:  {steps: [][]string{{"remote", "add", "{name}", "{target}"}}},
	ActAmend:      {title: "Committing", steps: [][]string{{"commit", "--amend", "--message={message}"}}},
	ActAmendFiles: {title: "Committing", steps: [][]string{{"commit", "--amend", "--no-edit"}}},
	ActAddFirstRemote: {
		title: "Publishing the branch",
		steps: [][]string{{"remote", "add", "{name}", "{target}"}, {"push", "--set-upstream", "{name}", "HEAD"}},
	},
	ActCommit: {title: "Committing", steps: [][]string{{"commit", "--message={message}"}}},
	ActCommitAndPush: {
		title: "Committing and pushing",
		steps: [][]string{{"commit", "--message={message}"}, {"push"}},
	},
	ActCreateBranch: {steps: [][]string{{"switch", "--create", "{name}", "{target}"}}},
	ActDeleteBranch: {steps: [][]string{{"branch", "--delete", "{name}"}}, refusedAct: ActForceDeleteBranch},
	ActDetach:       {steps: [][]string{{"switch", "--detach", "{name}"}}},
	ActDiscard: {
		// A file that was added is untracked once it is out of the index.
		steps: [][]string{
			{"reset", "--quiet", "--", "{paths}"},
			{"checkout", "--", "{tracked}"},
			{"clean", "--force", "--quiet", "--", "{untracked}"},
		},
		question: &ActQuestion{
			Title:        "Discard the changes?",
			Description:  "The changes to {files} go, and a file git does not track yet is deleted. This cannot be undone.",
			ConfirmLabel: "Discard",
		},
	},
	ActDiscardAll: {
		steps: [][]string{{"reset", "--hard", "--quiet"}, {"clean", "--force", "-d", "--quiet"}},
		question: &ActQuestion{
			Title:        "Discard all changes?",
			Description:  "Every change goes, and every file git does not track yet is deleted. This cannot be undone.",
			ConfirmLabel: "Discard all",
		},
	},
	ActFetch: {title: "Fetching", steps: [][]string{{"fetch"}}},
	ActForceDeleteBranch: {
		steps: [][]string{{"branch", "--delete", "--force", "{name}"}},
		question: &ActQuestion{
			Title:        "Delete {name}?",
			Description:  "{name} has commits no other branch has. Deleting it loses them.",
			ConfirmLabel: "Delete",
		},
	},
	ActInit:  {steps: [][]string{{"init"}}},
	ActMerge: {title: "Merging", steps: [][]string{{"merge", "{name}"}}, stopsOnMergeConflict: true},
	ActPublish: {
		title: "Publishing the branch",
		steps: [][]string{{"push", "--set-upstream", "{target}", "HEAD"}},
	},
	ActPull:         {title: "Pulling", steps: [][]string{{"pull"}}, stopsOnMergeConflict: true},
	ActPullFrom:     {title: "Pulling", steps: [][]string{{"pull", "{target}", "{name}"}}, stopsOnMergeConflict: true},
	ActPush:         {title: "Pushing", steps: [][]string{{"push"}}},
	ActRemoveRemote: {steps: [][]string{{"remote", "remove", "{name}"}}},
	ActSetRemote:    {steps: [][]string{{"remote", "set-url", "{name}", "{target}"}}},
	ActSwitch:       {steps: [][]string{{"switch", "{name}"}}},
	ActSync:         {title: "Syncing", steps: [][]string{{"pull"}, {"push"}}, stopsOnMergeConflict: true},
	ActTrack:        {steps: [][]string{{"switch", "--track", "{name}"}}},
	ActUnstage:      {steps: [][]string{{"reset", "--quiet", "--", "{paths}"}}},
	ActUnstageAll:   {steps: [][]string{{"reset", "--quiet"}}},
}

// RunAct runs an act in a repository and returns once git has ended. It returns a question and
// runs nothing where the act loses work and the request is not confirmed, and where git refused
// the act and another, which loses work, would do it. A job the user stopped and a merge that
// stopped on a merge conflict are no error. Any other failure is what git wrote.
func (s *Service) RunAct(request ActRequest) (*ActQuestion, error) {
	acting, ok := acts[request.Act]
	if !ok {
		return nil, fmt.Errorf("source control has no act %q", request.Act)
	}
	if _, err := s.verifyRepository(request.Folder); err != nil {
		return nil, err
	}
	if err := cmp.Or(verifyName(request.Name), verifyName(request.Target)); err != nil {
		return nil, err
	}
	if acting.question != nil && !request.IsConfirmed {
		return askAct(request.Act, request), nil
	}

	defer s.app.Event.Emit(EventChanged)

	var err error
	if acting.title == "" {
		err = s.runSteps(s.app.Context(), acting.steps, request)
	} else {
		job := app.JobProgress{Title: acting.title, CanStop: true}
		err = s.jobs.Run(s.app.Context(), job, func(ctx context.Context, _ func(string, int)) error {
			return s.runSteps(ctx, acting.steps, request)
		})
	}

	switch {
	case err == nil, app.IsStopped(err):
		return nil, nil
	case !isRefusal(err):
		return nil, err
	case acting.stopsOnMergeConflict && s.hasMergeConflict(request.Folder):
		return nil, nil
	case acting.refusedAct != "":
		return askAct(acting.refusedAct, request), nil
	}

	return nil, err
}

func (s *Service) runSteps(ctx context.Context, steps [][]string, request ActRequest) error {
	for _, step := range steps {
		args, err := s.fillStep(step, request)
		if err != nil {
			return err
		}
		if args == nil {
			continue
		}

		if err := s.runStep(ctx, request.Folder, args); err != nil {
			return err
		}
	}

	return nil
}

// fillStep returns a step's arguments with the request's in place of what stands for them, and
// nil for a step that has none of the paths it names.
func (s *Service) fillStep(step []string, request ActRequest) ([]string, error) {
	values := []string{"{name}", request.Name, "{target}", request.Target, "{message}", request.CommitMessage}
	filled := strings.NewReplacer(values...)

	var args []string
	for _, arg := range step {
		paths, isPaths, err := s.listStepPaths(arg, request)
		if err != nil {
			return nil, err
		}
		if isPaths && len(paths) == 0 {
			return nil, nil
		}
		if isPaths {
			args = append(args, paths...)

			continue
		}

		for position := 0; position < len(values); position += 2 {
			if strings.Contains(arg, values[position]) && values[position+1] == "" {
				return nil, fmt.Errorf("%s needs its %s", request.Act, strings.Trim(values[position], "{}"))
			}
		}

		args = append(args, filled.Replace(arg))
	}

	return args, nil
}

// listStepPaths returns the paths an argument of a step stands for, and false for one that stands
// for none.
func (s *Service) listStepPaths(arg string, request ActRequest) (paths []string, isPaths bool, err error) {
	if arg == "{paths}" {
		return request.Paths, true, nil
	}
	if arg != "{tracked}" && arg != "{untracked}" {
		return nil, false, nil
	}

	listing := append([]string{"ls-files", "--others", "--exclude-standard", "-z", "--"}, request.Paths...)
	output, err := s.read(request.Folder, listing...)
	if err != nil {
		return nil, false, err
	}

	untracked := map[string]bool{}
	for relativePath := range strings.SplitSeq(output, "\x00") {
		untracked[files.FoldPath(files.Join(request.Folder, relativePath))] = true
	}

	for _, path := range request.Paths {
		if untracked[files.FoldPath(path)] == (arg == "{untracked}") {
			paths = append(paths, path)
		}
	}

	return paths, true, nil
}

func (s *Service) hasMergeConflict(folder string) bool {
	unmerged, err := s.read(folder, "ls-files", "--unmerged")

	return err == nil && unmerged != ""
}

// askAct returns the question of an act, in the request's words.
func askAct(act Act, request ActRequest) *ActQuestion {
	described := fmt.Sprintf("%d files", len(request.Paths))
	if len(request.Paths) == 1 {
		described = filepath.Base(request.Paths[0])
	}
	words := strings.NewReplacer("{name}", request.Name, "{files}", described)

	question := *acts[act].question
	question.Act = act
	question.Title = words.Replace(question.Title)
	question.Description = words.Replace(question.Description)

	return &question
}
