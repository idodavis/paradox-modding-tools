package files

import (
	"errors"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

// An IgnoreRule is one line of a file of ignore rules, with where it was written.
type IgnoreRule struct {
	// File is the file the rule was read from, and "" for a rule given as text alone.
	File string `json:"file"`

	// Line is the rule's line in its file, from 1.
	Line int `json:"line"`

	// Text is the rule as its line writes it.
	Text string `json:"text"`

	// glob is Text without its marks, as doublestar reads it: a leading !, which sets negated; a
	// slash at its end, which sets folderOnly; and a slash anywhere before its end, which sets
	// wholePath.
	glob       string
	negated    bool
	folderOnly bool
	wholePath  bool
}

// matches reports whether the rule matches a relative path, which ends with a slash where it is a
// folder's.
func (r IgnoreRule) matches(relativePath string) bool {
	matched, folder := strings.CutSuffix(relativePath, "/")
	if r.folderOnly && !folder {
		return false
	}

	if !r.wholePath {
		matched = path.Base(matched)
	}

	// A rule doublestar cannot read is an error of its own pattern, and matches nothing.
	ok, _ := doublestar.Match(r.glob, matched)

	return ok
}

// IgnoreRules are the rules of one file, in the order written. A nil IgnoreRules leaves nothing
// out.
type IgnoreRules []IgnoreRule

// ReadIgnoreRules reads a file of ignore rules. A file that is not there holds none, as for git.
func ReadIgnoreRules(path string) (IgnoreRules, error) {
	text, err := ReadText(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	return ParseIgnoreRules(path, text.Text), nil
}

// ParseIgnoreRules parses ignore rules, one a line, read from the given file. It passes over blank
// lines and comments opened by #, and trims the blanks at a line's end only, as git does. A brace
// is an ordinary character, since git's rules have none.
func ParseIgnoreRules(file, text string) IgnoreRules {
	escapeBraces := strings.NewReplacer("{", `\{`, "}", `\}`)

	var ignoreRules IgnoreRules
	line := 0

	for textLine := range strings.Lines(text) {
		line++

		textLine = strings.TrimRight(textLine, " \r\n")
		if textLine == "" || strings.HasPrefix(textLine, "#") {
			continue
		}

		ignoreRule := IgnoreRule{File: file, Line: line, Text: textLine}
		ignoreRule.glob, ignoreRule.negated = strings.CutPrefix(textLine, "!")
		ignoreRule.glob, ignoreRule.folderOnly = strings.CutSuffix(ignoreRule.glob, "/")
		ignoreRule.wholePath = strings.Contains(ignoreRule.glob, "/")
		ignoreRule.glob = escapeBraces.Replace(strings.TrimPrefix(ignoreRule.glob, "/"))

		ignoreRules = append(ignoreRules, ignoreRule)
	}

	return ignoreRules
}

// Match returns the rule that decides whether a relative path is left out, given whether the path
// is a folder, and whether that rule leaves it out. It returns the zero IgnoreRule and false where
// no rule matches the path.
func (r IgnoreRules) Match(relativePath string, folder bool) (IgnoreRule, bool) {
	// git never looks inside a folder it leaves out, so no rule brings back what is in one.
	for position, character := range relativePath {
		if character != '/' {
			continue
		}

		if ignoreRule, ok := r.findLast(relativePath[:position+1]); ok && !ignoreRule.negated {
			return ignoreRule, true
		}
	}

	if folder {
		relativePath += "/"
	}

	ignoreRule, ok := r.findLast(relativePath)

	return ignoreRule, ok && !ignoreRule.negated
}

// findLast returns the last rule that matches a relative path, which ends with a slash where it is
// a folder's, and false where none does.
func (r IgnoreRules) findLast(relativePath string) (IgnoreRule, bool) {
	for _, ignoreRule := range slices.Backward(r) {
		if ignoreRule.matches(relativePath) {
			return ignoreRule, true
		}
	}

	return IgnoreRule{}, false
}
