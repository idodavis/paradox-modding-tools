package git

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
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
	ActAbortMerge        Act = "abortMerge"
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

	// question is asked before the act is run. {name} stands for the request's, {changes} for what
	// happens to its files, and {commits} for how many commits its branch alone has.
	question *ActQuestion

	// refusedAct is the act that is run, once its question is asked, where git refuses this one.
	refusedAct Act

	// stopsOnMergeConflict is whether it may fail for a merge conflict, which the user is told to
	// settle: the markers are in the files, for the editor.
	stopsOnMergeConflict bool
}

// acts are the acts of source control. git's arguments are read from its documentation, at
// git-scm.com.
var acts = map[Act]actRow{
	ActAbortMerge: {
		steps: [][]string{{"merge", "--abort"}},
		question: &ActQuestion{
			Title:        "Abort the merge?",
			Description:  "Every file goes back to what it was before the merge, and what you settled of it is lost.",
			ConfirmLabel: "Abort the merge",
		},
	},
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
		// The files go back to what is staged of them, which stays.
		steps: [][]string{
			{"checkout", "--", "{tracked}"},
			{"clean", "--force", "--quiet", "--", "{untracked}"},
		},
		question: &ActQuestion{
			Title:        "Discard the changes?",
			Description:  "{changes} This cannot be undone.",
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
			Description:  "{name} has {commits} that no other branch has, here or on a remote. Deleting it loses them.",
			ConfirmLabel: "Delete",
		},
	},
	ActInit:  {steps: [][]string{{"init"}}},
	ActMerge: {title: "Merging", steps: [][]string{{"merge", "{name}"}}, stopsOnMergeConflict: true},
	ActPublish: {
		title: "Publishing the branch",
		steps: [][]string{{"push", "--set-upstream", "{target}", "HEAD"}},
	},
	ActPull:     {title: "Pulling", steps: [][]string{{"pull"}}, stopsOnMergeConflict: true},
	ActPullFrom: {title: "Pulling", steps: [][]string{{"pull", "{target}", "{name}"}}, stopsOnMergeConflict: true},
	ActPush:     {title: "Pushing", steps: [][]string{{"push"}}},
	ActRemoveRemote: {
		steps: [][]string{{"remote", "remove", "{name}"}},
		question: &ActQuestion{
			Title: "Remove {name}?",
			Description: "The repository no longer fetches from it or pushes to it. " +
				"What is on the remote stays there.",
			ConfirmLabel: "Remove",
		},
	},
	ActSetRemote:  {steps: [][]string{{"remote", "set-url", "{name}", "{target}"}}},
	ActSwitch:     {steps: [][]string{{"switch", "{name}"}}},
	ActSync:       {title: "Syncing", steps: [][]string{{"pull"}, {"push"}}, stopsOnMergeConflict: true},
	ActTrack:      {steps: [][]string{{"switch", "--track", "{name}"}}},
	ActUnstage:    {steps: [][]string{{"reset", "--quiet", "--", "{paths}"}}},
	ActUnstageAll: {steps: [][]string{{"reset", "--quiet"}}},
}

// RunAct runs an act in a repository and returns once git has ended. It returns a question and
// runs nothing where the act loses work and the request is not confirmed, and where git refused
// the act and another, which loses work, would do it. Where that one loses none it is run. A job
// the user stopped is no error, and a merge conflict is told as one to settle. Any other failure
// is what git wrote.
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
		question, err := s.askAct(request)
		if question != nil || err != nil {
			return question, err
		}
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
	case isRefusal(err) && acting.refusedAct != "":
		request.Act, request.IsConfirmed = acting.refusedAct, false

		return s.RunAct(request)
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

		err = s.runStep(ctx, request.Folder, args)
		if isRefusal(err) && acts[request.Act].stopsOnMergeConflict && s.hasMergeConflict(request.Folder) {
			return errors.New("a merge conflict is to be settled: choose in the files marked !, then commit")
		}
		if err != nil {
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

// askAct returns the question of an act, in the request's words, and nil for a branch to delete
// whose every commit another branch has.
func (s *Service) askAct(request ActRequest) (*ActQuestion, error) {
	var changes []string
	commits := "commits"

	switch request.Act {
	case ActDiscard:
		tracked, _, err := s.listStepPaths("{tracked}", request)
		if err != nil {
			return nil, err
		}
		untracked, _, err := s.listStepPaths("{untracked}", request)
		if err != nil {
			return nil, err
		}

		if len(tracked) == 1 {
			changes = append(changes, fmt.Sprintf("The changes to %s go.", filepath.Base(tracked[0])))
		} else if len(tracked) > 1 {
			changes = append(changes, fmt.Sprintf("The changes to %d files go.", len(tracked)))
		}
		if len(untracked) == 1 {
			changes = append(changes,
				filepath.Base(untracked[0])+" is deleted, since git does not track it.")
		} else if len(untracked) > 1 {
			changes = append(changes,
				fmt.Sprintf("%d files are deleted, since git does not track them.", len(untracked)))
		}

		isGiven := func(unsaved string) bool {
			return slices.ContainsFunc(request.Paths, func(path string) bool {
				return files.IsSamePath(path, unsaved)
			})
		}
		if slices.ContainsFunc(s.workspace.ListUnsavedTexts(), isGiven) {
			changes = append(changes, "What you typed and did not save stays open.")
		}
	case ActForceDeleteBranch:
		// The full name, since git takes a short one for a git tag of that name.
		count, err := s.read(request.Folder, "rev-list", "--count", "refs/heads/"+request.Name,
			"--not", "--exclude="+request.Name, "--branches", "--remotes")
		switch {
		case err != nil: // the question is asked with no number
		case count == "0":
			return nil, nil
		case count == "1":
			commits = "1 commit"
		default:
			commits = count + " commits"
		}
	}
	words := strings.NewReplacer(
		"{name}", request.Name, "{changes}", strings.Join(changes, " "), "{commits}", commits)

	question := *acts[request.Act].question
	question.Act = request.Act
	question.Title = words.Replace(question.Title)
	question.Description = words.Replace(question.Description)

	return &question, nil
}
