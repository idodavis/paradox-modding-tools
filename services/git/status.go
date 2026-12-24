package git

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/match"
)

// A Status is what git says of the open workspace's own folders.
type Status struct {
	// IsInstalled is whether this computer has git. Without it nothing else is told.
	IsInstalled bool `json:"isInstalled"`

	Repositories []Repository `json:"repositories"`

	// OtherFolders are the own folders that are in no repository.
	OtherFolders []string `json:"otherFolders"`
}

// A Repository is one git repository, with what it has checked out and what changed in it.
type Repository struct {
	Folder string `json:"folder"`

	// OwnFolders are the agent folder and the user's mods it holds, in load order.
	OwnFolders []string `json:"ownFolders"`

	// Branch is "" where a commit is checked out and no branch, and HeadHash the short hash of
	// the commit checked out, "" where the repository has none yet.
	Branch   string `json:"branch"`
	HeadHash string `json:"headHash"`

	// Upstream is the remote branch the branch follows, "" for a branch that is only on this
	// computer, with how many commits the branch is ahead of it and behind it.
	Upstream string `json:"upstream"`
	Ahead    int    `json:"ahead"`
	Behind   int    `json:"behind"`

	Remotes      []Remote      `json:"remotes"`
	ChangedFiles []ChangedFile `json:"changedFiles"`

	// IgnoredPaths are the files and folders an ignore rule of git's leaves out, a folder's path
	// with a slash at its end.
	IgnoredPaths []string `json:"ignoredPaths"`
}

// A Remote is where a repository fetches from and pushes to.
type Remote struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

// A ChangedFile is a file with what git says changed of it.
type ChangedFile struct {
	Path string `json:"path"`

	// OldPath is the path a renamed or copied file had, "" for any other.
	OldPath string `json:"oldPath"`

	// IndexStatus is git's letter for what the index has of it against the last commit, and
	// WorktreeStatus for what the folder has against the index: "" for nothing, and "?" for a
	// file git does not track. Of a commit's file, IndexStatus is what the commit did to it.
	IndexStatus    string `json:"indexStatus"`
	WorktreeStatus string `json:"worktreeStatus"`

	HasMergeConflict bool `json:"hasMergeConflict"`
}

// ReadStatus returns what git says of the open workspace's own folders. Untracked files are each
// listed, not their folder.
func (s *Service) ReadStatus() (Status, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil || s.gitPath == "" {
		return Status{}, err
	}

	status := Status{IsInstalled: true}
	for _, ownFolder := range open.ListOwnFolders() {
		topLevel, err := s.read(ownFolder, "rev-parse", "--show-toplevel")
		if err != nil {
			status.OtherFolders = append(status.OtherFolders, ownFolder)

			continue
		}

		folder := filepath.FromSlash(topLevel)
		position := slices.IndexFunc(status.Repositories, func(repository Repository) bool {
			return repository.Folder == folder
		})
		if position < 0 {
			repository, err := s.readRepository(folder)
			if err != nil {
				return Status{}, err
			}

			position = len(status.Repositories)
			status.Repositories = append(status.Repositories, repository)
		}

		repository := &status.Repositories[position]
		repository.OwnFolders = append(repository.OwnFolders, ownFolder)
	}

	return status, nil
}

// statusFieldCounts are how many fields, parted by a space, each sort of line of git's status has,
// by the line's first byte. The path is the last, and may hold spaces itself. From git-status's
// "Porcelain Format Version 2".
var statusFieldCounts = map[byte]int{'1': 9, '2': 10, 'u': 11, '?': 2, '!': 2}

func (s *Service) readRepository(folder string) (Repository, error) {
	repository := Repository{Folder: folder}

	output, err := s.read(folder,
		"status", "--porcelain=v2", "--branch", "-z", "--untracked-files=all", "--ignored=matching")
	if err != nil {
		return Repository{}, err
	}

	lines := strings.Split(output, "\x00")
	for position := 0; position < len(lines); position++ {
		line := lines[position]
		if line == "" {
			continue
		}

		fieldCount, isFile := statusFieldCounts[line[0]]
		if !isFile {
			readBranchLine(&repository, line)

			continue
		}

		fields := strings.SplitN(line, " ", fieldCount)
		path := files.Join(folder, fields[fieldCount-1])

		switch line[0] {
		case '!':
			if strings.HasSuffix(fields[fieldCount-1], "/") {
				path += "/"
			}
			repository.IgnoredPaths = append(repository.IgnoredPaths, path)
		case '?':
			repository.ChangedFiles = append(repository.ChangedFiles, ChangedFile{Path: path, WorktreeStatus: "?"})
		default:
			changedFile := ChangedFile{
				Path:        path,
				IndexStatus: strings.Trim(fields[1][:1], "."), WorktreeStatus: strings.Trim(fields[1][1:], "."),
				HasMergeConflict: line[0] == 'u',
			}
			if line[0] == '2' {
				position++ // the path a renamed file had comes as a line of its own
				changedFile.OldPath = files.Join(folder, lines[position])
			}
			repository.ChangedFiles = append(repository.ChangedFiles, changedFile)
		}
	}

	remotes, err := s.read(folder, "remote", "--verbose")
	if err != nil {
		return Repository{}, err
	}
	for remote := range strings.Lines(remotes) {
		name, rest, _ := strings.Cut(remote, "\t")
		if address, isFetched := strings.CutSuffix(strings.TrimSpace(rest), " (fetch)"); isFetched {
			repository.Remotes = append(repository.Remotes, Remote{Name: name, Address: address})
		}
	}

	return repository, nil
}

// readBranchLine reads one of the lines git's status opens with, which tell of the branch.
func readBranchLine(repository *Repository, line string) {
	fields := strings.Fields(line)
	if len(fields) < 3 {
		return
	}

	switch fields[1] {
	case "branch.oid":
		const shortLength = 7
		if fields[2] != "(initial)" {
			repository.HeadHash = fields[2][:shortLength]
		}
	case "branch.head":
		repository.Branch = strings.TrimPrefix(fields[2], "(detached)")
	case "branch.upstream":
		repository.Upstream = fields[2]
	case "branch.ab":
		// A line git wrote another way leaves both at 0.
		_, _ = fmt.Sscanf(line, "# branch.ab +%d -%d", &repository.Ahead, &repository.Behind)
	}
}

// A GitRef is a name git has for a commit: a branch, a remote's branch or a git tag.
type GitRef struct {
	// Name is as git writes it short: main, origin/main, v1.2.
	Name       string     `json:"name"`
	GitRefType GitRefType `json:"gitRefType"`

	Hash        string    `json:"hash"`
	CommittedAt time.Time `json:"committedAt"`

	// Upstream is the remote branch a branch follows, with how far the two are apart.
	Upstream string `json:"upstream"`
	Ahead    int    `json:"ahead"`
	Behind   int    `json:"behind"`

	// IsCurrent is whether it is the branch checked out.
	IsCurrent bool `json:"isCurrent"`
}

// A GitRefType is which of git's three sorts of name a GitRef is.
type GitRefType string

// The sorts of git ref.
const (
	GitRefBranch       GitRefType = "branch"
	GitRefRemoteBranch GitRefType = "remoteBranch"
	GitRefTag          GitRefType = "gitTag"
)

// ListRefs returns the branches, the remotes' branches and the git tags of a repository whose name
// fits what was typed, the best first, and with nothing typed all of them, each sort by name.
func (s *Service) ListRefs(folder, typed string) ([]GitRef, error) {
	if _, err := s.verifyRepository(folder); err != nil {
		return nil, err
	}

	const format = "%(refname)%00%(objectname:short)%00%(creatordate:unix)%00%(upstream:short)" +
		"%00%(upstream:track,nobracket)%00%(HEAD)"

	output, err := s.read(folder, "for-each-ref", "--format="+format, "refs/heads", "refs/remotes", "refs/tags")
	if err != nil {
		return nil, err
	}

	var gitRefs []GitRef
	for line := range strings.Lines(output) {
		fields := strings.Split(strings.TrimRight(line, "\r\n"), "\x00")
		gitRef, ok := toGitRef(fields[0])
		if !ok || len(fields) < 6 {
			continue
		}

		gitRef.Hash, gitRef.Upstream, gitRef.IsCurrent = fields[1], fields[3], fields[5] == "*"
		if seconds, err := strconv.ParseInt(fields[2], 10, 64); err == nil {
			gitRef.CommittedAt = time.Unix(seconds, 0)
		}
		for distance := range strings.SplitSeq(fields[4], ", ") {
			// "gone", for an upstream that was deleted, is neither and leaves both at 0.
			_, _ = fmt.Sscanf(distance, "ahead %d", &gitRef.Ahead)
			_, _ = fmt.Sscanf(distance, "behind %d", &gitRef.Behind)
		}

		gitRefs = append(gitRefs, gitRef)
	}

	listTexts := func(gitRef GitRef) []string { return []string{gitRef.Name} }
	hits := match.List(match.ParseSearch(typed), slices.Values(gitRefs), listTexts, nil, len(gitRefs))
	for position, hit := range hits {
		gitRefs[position] = hit.Choice
	}

	return gitRefs[:len(hits)], nil
}

// toGitRef returns the git ref of a full name, as refs/heads/main, and false for a name in none of
// git's three folders and for a remote's HEAD, as origin/HEAD, which only names a remote branch.
func toGitRef(fullName string) (GitRef, bool) {
	// gitRefFolders are where git keeps each sort of git ref, as its full name begins.
	gitRefFolders := map[string]GitRefType{
		"refs/heads/": GitRefBranch, "refs/remotes/": GitRefRemoteBranch, "refs/tags/": GitRefTag,
	}

	for folder, gitRefType := range gitRefFolders {
		name, ok := strings.CutPrefix(fullName, folder)
		if ok && (gitRefType != GitRefRemoteBranch || !strings.HasSuffix(name, "/HEAD")) {
			return GitRef{Name: name, GitRefType: gitRefType}, true
		}
	}

	return GitRef{}, false
}

// ListChangedLines returns what a file's text, as an editor has it, differs by from the last
// commit's, as hunks. It returns none for a file in no repository. Line endings are not compared,
// since git may store them another way than the folder has them.
func (s *Service) ListChangedLines(path string) ([]files.Hunk, error) {
	if _, _, ok := s.findRepository(path); !ok {
		return nil, nil
	}

	committed, err := s.ReadFile(path, "HEAD")
	if err != nil {
		return nil, err
	}

	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return nil, err
	}
	newest, err := open.ReadNewestText(path)
	if err != nil {
		return nil, err
	}

	endings := strings.NewReplacer("\r\n", "\n")

	return files.ListHunks(endings.Replace(committed.Text), endings.Replace(newest.Text)), nil
}

// findRepository returns the folder of the repository a file of the workspace's own is in, with
// the file's relative path from it, and false where it is in none.
func (s *Service) findRepository(path string) (folder, relativePath string, ok bool) {
	nearest, ok := files.FindNearestFolder(filepath.Dir(path))
	if !ok || s.gitPath == "" || s.workspace.VerifyWritable(path) != nil {
		return "", "", false
	}

	topLevel, err := s.read(nearest, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", "", false
	}

	folder = filepath.FromSlash(topLevel)
	if _, err := s.verifyRepository(folder); err != nil {
		return "", "", false
	}
	relativePath, ok = files.ToRelativePath(folder, path)

	return folder, relativePath, ok
}
