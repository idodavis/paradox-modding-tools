package git

import (
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/sergi/go-diff/diffmatchpatch"
)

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
