package git

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/program"
)

// A Commit is one commit of a repository, with where the Graph draws it.
type Commit struct {
	Hash      string   `json:"hash"`
	ShortHash string   `json:"shortHash"`
	Subject   string   `json:"subject"`
	Parents   []string `json:"parents"`

	// GitRefs are the branches and git tags that name it.
	GitRefs []GitRef `json:"gitRefs"`

	// Lane is where its dot stands. Joining are the lanes that come down to the dot, Passing those
	// that go by it, and Leaving those that go down from the dot to its parents.
	Lane    Lane   `json:"lane"`
	Joining []Lane `json:"joining"`
	Passing []Lane `json:"passing"`
	Leaving []Lane `json:"leaving"`
}

// A Lane is one line of the Graph through a commit's row: its column, counted from 0, and which
// of the Graph's seven colors it has.
type Lane struct {
	Column int `json:"column"`
	Color  int `json:"color"`
}

// ListCommits returns the newest commits of a repository's branch and its upstream, the newest
// first, a limit of them at most. A repository with no commit yet has none.
func (s *Service) ListCommits(folder string, limit int) ([]Commit, error) {
	if _, err := s.verifyRepository(folder); err != nil {
		return nil, err
	}

	args := []string{
		"log", "--topo-order", "--decorate=full", "--format=%H%x1f%h%x1f%P%x1f%D%x1f%s",
		"--max-count=" + strconv.Itoa(limit), "HEAD",
	}
	if _, err := s.read(folder, "rev-parse", "--verify", "--quiet", "@{upstream}"); err == nil {
		args = append(args, "@{upstream}")
	}

	output, err := s.read(folder, args...)
	if isRefusal(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var commits []Commit
	for line := range strings.Lines(output) {
		fields := strings.SplitN(strings.TrimRight(line, "\r\n"), "\x1f", 5)
		if len(fields) < 5 {
			continue
		}

		commit := Commit{Hash: fields[0], ShortHash: fields[1], Parents: strings.Fields(fields[2]), Subject: fields[4]}
		for decoration := range strings.SplitSeq(fields[3], ", ") {
			// The branch checked out comes after "HEAD -> ", and a git tag after "tag: ".
			_, fullName, _ := strings.Cut(" "+decoration, " refs/")
			if gitRef, ok := toGitRef("refs/" + fullName); ok {
				commit.GitRefs = append(commit.GitRefs, gitRef)
			}
		}

		commits = append(commits, commit)
	}
	placeCommits(commits)

	return commits, nil
}

// placeCommits gives each commit its lanes. A lane keeps its column from the commit that opens it
// down to the parent it leads to, and a column that is free again is the next one taken, so the
// Graph stays narrow.
func placeCommits(commits []Commit) {
	const colorCount = 7

	// awaited is, for each column, the hash of the commit its lane leads to, and "" for a free one.
	var awaited []string
	var colors []int
	opened := 0

	open := func(hash string) int {
		column := slices.Index(awaited, "")
		if column < 0 {
			column = len(awaited)
			awaited, colors = append(awaited, ""), append(colors, 0)
		}

		awaited[column], colors[column] = hash, opened%colorCount
		opened++

		return column
	}

	for position := range commits {
		commit := &commits[position]

		column := slices.Index(awaited, commit.Hash)
		if column < 0 {
			column = open(commit.Hash)
			awaited[column] = "" // no lane comes down to a commit that no child led to
		}
		commit.Lane = Lane{Column: column, Color: colors[column]}

		for other, hash := range awaited {
			switch {
			case hash == commit.Hash:
				commit.Joining = append(commit.Joining, Lane{Column: other, Color: colors[other]})
				awaited[other] = ""
			case hash != "":
				commit.Passing = append(commit.Passing, Lane{Column: other, Color: colors[other]})
			}
		}

		for parentPosition, parent := range commit.Parents {
			parentColumn := slices.Index(awaited, parent)
			switch {
			case parentColumn >= 0:
			case parentPosition == 0:
				parentColumn, awaited[column] = column, parent
			default:
				parentColumn = open(parent)
			}

			commit.Leaving = append(commit.Leaving, Lane{Column: parentColumn, Color: colors[parentColumn]})
		}
	}
}

// ListCommitFiles returns the files a commit changed, against its first parent.
func (s *Service) ListCommitFiles(folder, hash string) ([]ChangedFile, error) {
	if _, err := s.verifyRepository(folder); err != nil {
		return nil, err
	}
	if err := verifyName(hash); err != nil {
		return nil, err
	}

	output, err := s.read(folder, "show", "-m", "--first-parent", "--format=", "--name-status", "-z", hash)
	if err != nil {
		return nil, err
	}

	var changedFiles []ChangedFile
	fields := strings.Split(output, "\x00")
	for position := 0; position+1 < len(fields); position += 2 {
		changedFile := ChangedFile{IndexStatus: fields[position][:1]}
		if changedFile.IndexStatus == "R" || changedFile.IndexStatus == "C" {
			position++ // the path it was renamed or copied from comes first
			changedFile.OldPath = files.Join(folder, fields[position])
		}

		changedFile.Path = files.Join(folder, fields[position+1])
		changedFiles = append(changedFiles, changedFile)
	}

	return changedFiles, nil
}

// ReadFile returns a file's text as git has it at a revision: a commit, as HEAD or a hash, with ^
// after it for the commit before, or :0 for the index. A file the revision does not have is an
// empty text. It is an error where the file is in no repository of the workspace's own.
func (s *Service) ReadFile(path, revision string) (files.Text, error) {
	folder, relativePath, ok := s.findRepository(path)
	if !ok {
		return files.Text{}, fmt.Errorf("%s is in no git repository of the workspace's own", path)
	}
	if err := verifyName(revision); err != nil {
		return files.Text{}, err
	}

	showing := s.makeProgram(folder, []string{"show", revision + ":" + relativePath})
	content, err := program.Run(s.app.Context(), showing)
	if isRefusal(err) {
		return files.NewText(relativePath, ""), nil
	}
	if err != nil {
		return files.Text{}, err
	}

	return files.DecodeText(content), nil
}

// verifyName returns an error for a name that git would read as an option.
func verifyName(name string) error {
	if strings.HasPrefix(name, "-") {
		return errors.New("a name cannot begin with -")
	}

	return nil
}
