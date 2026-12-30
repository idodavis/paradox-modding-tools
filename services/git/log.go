package git

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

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
