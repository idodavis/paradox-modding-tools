package git

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"paradox-modding-tools/services/workspace"
)

var (
	fieldCounts = map[byte]int{'1': 8, '2': 9, 'u': 10, '?': 1, '!': 1}
	statusRows  = []struct{ letters, status string }{
		{"A", "added"},
		{"D", "deleted"},
		{"MT", "modified"},
		{"RC", "renamed"},
	}
	refKinds = map[string]string{
		"refs/heads/":   "branch",
		"refs/remotes/": "remote",
		"refs/tags/":    "tag",
	}
)

// A Change is one changed file entry reported by git status or git show.
type Change struct {
	Path     string          `json:"path"`
	From     string          `json:"from,omitempty"`
	Status   string          `json:"status"`
	Staged   bool            `json:"staged"`
	Unstaged bool            `json:"unstaged"`
	Place    workspace.Place `json:"place"`
}

// A Status summarizes one git repository's branch, ahead/behind counts, changes and ignored paths.
type Status struct {
	Branch    string            `json:"branch"`
	Upstream  string            `json:"upstream"`
	Initial   bool              `json:"initial"`
	Operation Operation         `json:"operation"` // what is under way, or ""
	Ahead     int               `json:"ahead"`
	Behind    int               `json:"behind"`
	Changes   []Change          `json:"changes"`
	Ignored   []workspace.Place `json:"ignored"`
}

// An Operation is a git command that stopped partway and is to be finished or aborted. Its value is
// the command's name.
type Operation string

// The operations that git status tells of.
const (
	OperationMerge  Operation = "merge"
	OperationRebase Operation = "rebase"
)

// A Ref is one branch, remote branch or git tag of a repository.
type Ref struct {
	Name    string    `json:"name"`
	Kind    string    `json:"kind"`
	Hash    string    `json:"hash"`
	Date    time.Time `json:"date"`
	Current bool      `json:"current"`
}

// ReadStatus returns the porcelain status of root, expanding untracked folders into individual
// files. An ignored folder stands for all that it holds.
func (s *Service) ReadStatus(root string) (Status, error) {
	stdout, err := s.run(
		root,
		"status",
		"--porcelain=v2",
		"-z",
		"--branch",
		"--ignored=matching",
		"--untracked-files=all",
	)
	if err != nil {
		return Status{}, err
	}

	status := Status{Changes: []Change{}}
	var ignored []string
	records := splitRecords(stdout)
	for i := 0; i < len(records); i++ {
		record := records[i]
		switch record[0] {
		case '#':
			parseHeader(&status, record)

		case '1', 'u', '?':
			status.Changes = append(status.Changes, parseChange(record))

		case '2':
			change := parseChange(record)
			i++
			change.From = records[i]
			status.Changes = append(status.Changes, change)

		case '!':
			ignored = append(ignored, record[2:])
		}
	}

	s.locateChanges(root, status.Changes)
	status.Ignored = s.locate(root, ignored)
	status.Operation, err = s.findOperation(root)

	return status, err
}

// findOperation tells an operation by the file or folder that git keeps while it is under way.
func (s *Service) findOperation(root string) (Operation, error) {
	stdout, err := s.run(root, "rev-parse", "--git-path", "rebase-merge",
		"--git-path", "rebase-apply/rebasing", "--git-path", "MERGE_HEAD")
	if err != nil {
		return "", err
	}

	for line := range strings.Lines(stdout) {
		path := strings.TrimRight(line, "\r\n")
		if !filepath.IsAbs(path) {
			path = filepath.Join(root, path)
		}

		if _, err := os.Stat(path); err != nil {
			continue
		}

		if filepath.Base(path) == "MERGE_HEAD" {
			return OperationMerge, nil
		}

		return OperationRebase, nil
	}

	return "", nil
}

// ListRefs returns the local branches, remote branches and git tags of folder.
func (s *Service) ListRefs(folder string) ([]Ref, error) {
	stdout, err := s.run(
		folder,
		"for-each-ref",
		"--format=%(refname)%00%(objectname)%00%(creatordate:iso-strict)%00%(HEAD)",
	)
	if err != nil {
		return nil, err
	}

	refs := []Ref{}
	for line := range strings.Lines(stdout) {
		fields := strings.Split(strings.TrimRight(line, "\r\n"), "\x00")
		if len(fields) < 4 {
			continue
		}

		date, _ := time.Parse(time.RFC3339, fields[2])
		if name, kind := classifyRef(fields[0]); kind != "" {
			refs = append(refs, Ref{
				Name:    name,
				Kind:    kind,
				Hash:    fields[1],
				Date:    date,
				Current: fields[3] == "*",
			})
		}
	}

	return refs, nil
}

func splitRecords(stdout string) []string {
	records := strings.Split(stdout, "\x00")

	return records[:len(records)-1]
}

func parseHeader(status *Status, record string) {
	fields := strings.Fields(record)
	switch fields[1] {
	case "branch.oid":
		status.Initial = fields[2] == "(initial)"

	case "branch.head":
		if fields[2] != "(detached)" {
			status.Branch = fields[2]
		}

	case "branch.upstream":
		status.Upstream = fields[2]

	case "branch.ab":
		status.Ahead, _ = strconv.Atoi(fields[2])
		status.Behind, _ = strconv.Atoi(strings.TrimPrefix(fields[3], "-"))
	}
}

func parseChange(record string) Change {
	fields := strings.SplitN(record, " ", fieldCounts[record[0]]+1)
	change := Change{Path: fields[len(fields)-1]}
	switch record[0] {
	case '?':
		change.Status, change.Unstaged = "untracked", true

	case 'u':
		change.Status = "conflict"

	default:
		xy := fields[1]
		change.Status = classifyStatus(xy)
		change.Staged, change.Unstaged = xy[0] != '.', xy[1] != '.'
	}

	return change
}

func classifyStatus(letters string) string {
	for _, letter := range letters {
		for _, row := range statusRows {
			if strings.ContainsRune(row.letters, letter) {
				return row.status
			}
		}
	}

	return ""
}

func classifyRef(fullRef string) (string, string) {
	for prefix, kind := range refKinds {
		if short, ok := strings.CutPrefix(fullRef, prefix); ok {
			return short, kind
		}
	}

	return fullRef, ""
}
