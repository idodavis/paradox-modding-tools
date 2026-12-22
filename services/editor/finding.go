package editor

import (
	"slices"
	"strings"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/loadorder"
	"paradox-modding-tools/internal/schema"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

// A FileFinding is a finding of a file, with what a list and an editor show of it.
type FileFinding struct {
	document.Finding

	// Title is the title of its check, which Settings lists the check by, and Advice what the
	// check says to do about it.
	Title    string `json:"title"`
	Advice   string `json:"advice"`
	Severity string `json:"severity"`

	// Lines are the lines of code its sites begin on, in their order, without the white space
	// around them.
	Lines []string `json:"lines"`
}

// A FindingList is the findings of the files asked, counted.
type FindingList struct {
	Findings []FileFinding `json:"findings"`

	// Severities are the severities a finding has, the worst first, and Tally how many of the
	// findings have each.
	Severities []schema.Label `json:"severities"`
	Tally      map[string]int `json:"tally"`
}

// ListFindings returns the findings of the files at the given paths as their texts are now, in the
// order of the paths and then of their sites. It leaves out those of the checks that Settings has
// not ticked. A file of the game has none.
func (s *Service) ListFindings(paths []string) (FindingList, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return FindingList{}, err
	}

	return s.listFindings(open, paths), nil
}

// ListFixes returns PMT's fix for each of the findings given, as ListFindings told them, for the
// texts as they are now, in their order. A finding PMT has no fix for, or that is gone by now, has
// nil.
func (s *Service) ListFixes(findings []document.Finding) ([]*loadorder.Fix, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return nil, err
	}

	fixes := make([]*loadorder.Fix, len(findings))
	for position, finding := range findings {
		if fix, ok := open.LoadOrder.FindFix(finding); ok {
			fixes[position] = &fix
		}
	}

	return fixes, nil
}

// listFindings returns the findings of the files at the given paths, as ListFindings does.
func (s *Service) listFindings(open *workspace.OpenWorkspace, paths []string) FindingList {
	loadOrder := open.LoadOrder
	hidden := app.ReadWorkspaceSetting[[]string](s.config.Config(), open.ID, app.FindingsSetting)
	list := FindingList{Severities: loadOrder.Schema.Severities, Tally: map[string]int{}}
	for _, path := range paths {
		judged := slices.DeleteFunc(loadOrder.JudgeFile(path), func(finding document.Finding) bool {
			return slices.Contains(hidden, finding.Check)
		})

		// The lines of a file's findings are read together, so that each file is read once.
		var sites []document.Site
		for _, finding := range judged {
			sites = append(sites, finding.Sites...)
		}
		lines := loadOrder.ReadSnippets(sites)

		for _, finding := range judged {
			check := loadOrder.Schema.Checks[finding.Check]
			snippets := lines[:len(finding.Sites)]
			for position, snippet := range snippets {
				snippets[position] = strings.TrimSpace(snippet)
			}

			list.Tally[check.Severity]++
			list.Findings = append(list.Findings, FileFinding{
				Finding: finding, Title: check.Title, Advice: check.Advice, Severity: check.Severity, Lines: snippets,
			})
			lines = lines[len(finding.Sites):]
		}
	}

	return list
}
