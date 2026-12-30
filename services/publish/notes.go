package publish

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/services/workspace"
)

// ChangeNote is one drafted Workshop change note built from git commits or a mod's changelog file.
type ChangeNote struct {
	Origin string    `json:"origin"`
	Text   string    `json:"text"`
	Count  int       `json:"count"`
	Since  time.Time `json:"since"`
}

const originGit = "git"

var (
	changelogFiles = []string{"CHANGELOG.md", "CHANGELOG.txt", "changelog.md", "changelog.txt"}
	headingRegexp  = regexp.MustCompile(`^(#{1,6})\s+(.*)$`)
)

// ListChangeNotes drafts change notes for modID's listing from git commit history and any
// CHANGELOG file in the mod's folder.
func (s *Service) ListChangeNotes(modID, listingKey string) ([]ChangeNote, error) {
	ws, mod, listing, err := s.findListing(modID, listingKey)
	if err != nil {
		return nil, err
	}

	notes := []ChangeNote{}
	gitNote, hasGitNote, err := s.draftGitNote(ws, mod.Folder, listing)
	if err != nil {
		return nil, err
	}

	if hasGitNote {
		notes = append(notes, gitNote)
	}

	changeNote, ok, err := findChangelogNote(mod.Folder, listing.Version)
	if ok {
		notes = append(notes, changeNote)
	}

	return notes, err
}

func (s *Service) draftGitNote(
	ws *workspace.Workspace, dir string, listing Listing,
) (ChangeNote, bool, error) {
	if s.Git == nil {
		return ChangeNote{}, false, nil
	}

	commits, err := s.Git.ListCommits(dir, 1, nil)
	if err != nil || len(commits) == 0 {
		return ChangeNote{}, false, err
	}

	cutoff := s.resolveSince(ws, listing.WorkshopID)
	subjects, err := s.Git.ListSubjects(dir, cutoff)
	if err != nil {
		return ChangeNote{}, false, err
	}

	lines := make([]string, 0, len(subjects)+1)
	lines = append(lines, "Version "+listing.Version)
	for _, subject := range subjects {
		lines = append(lines, "- "+subject)
	}

	return ChangeNote{
		Origin: originGit,
		Text:   strings.Join(lines, "\n"),
		Count:  len(subjects),
		Since:  cutoff,
	}, true, nil
}

func (s *Service) resolveSince(ws *workspace.Workspace, workshopID string) time.Time {
	if workshopID == "" {
		return time.Time{}
	}

	if answer := s.resolveAnswer(ws, workshopID); answer.Steam != nil {
		return answer.Steam.UpdatedAt
	}

	snapshot, _ := lookupSnapshot(s.Workspace.Config.Folders.Cache, workshopID)

	return snapshot.UpdatedAt
}

func findChangelogNote(dir, version string) (ChangeNote, bool, error) {
	children, err := os.ReadDir(dir)
	if err != nil || version == "" {
		return ChangeNote{}, false, err
	}

	position := slices.IndexFunc(changelogFiles, func(fileName string) bool {
		return slices.ContainsFunc(children, func(child os.DirEntry) bool {
			return child.Name() == fileName
		})
	})
	if position < 0 {
		return ChangeNote{}, false, nil
	}

	file := changelogFiles[position]
	text, err := files.ReadText(files.Join(dir, file))
	if err != nil {
		return ChangeNote{}, false, err
	}

	section, ok := findVersionSection(text.Text, version)

	return ChangeNote{Origin: file, Text: section}, ok, nil
}

func findVersionSection(text, version string) (string, bool) {
	whole := regexp.MustCompile(`(?:^|[^\d.])` + regexp.QuoteMeta(version) + `\.?(?:$|[^\d.])`)
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	start, end, headingLevel := -1, len(lines), 0

	for position, line := range lines {
		match := headingRegexp.FindStringSubmatch(strings.TrimSpace(line))
		if match == nil {
			continue
		}

		if start < 0 && whole.MatchString(match[2]) {
			start, headingLevel = position, len(match[1])
		} else if start >= 0 && len(match[1]) <= headingLevel {
			end = position

			break
		}
	}

	if start < 0 {
		return "", false
	}

	return strings.TrimSpace(strings.Join(lines[start+1:end], "\n")), true
}
