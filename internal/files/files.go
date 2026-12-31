// Package files reads and writes text files in their own encoding, hashes bytes, stores gob
// caches, unpacks zips, compares and joins paths, counts changed lines, applies gitignore rules,
// and walks a folder without what git ignores in it.
//
// # Robustness
//
// ReadText refuses a file over TextLimit and one with a NUL byte in its first kilobyte, both with
// an error that wraps ErrBinary. Unzip refuses a zip that names a path outside its folder, and
// skips links. Every write replaces a file whole or not at all, through WriteAtomic. A gob cache
// that is missing or does not decode loads as false, so the caller builds it again.
package files

import (
	"path"
	"runtime"
	"slices"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

// Workers is how many goroutines a parallel pass runs.
var Workers = runtime.NumCPU()

// IsBinary reports whether the bytes hold a NUL byte in the first kilobyte.
func IsBinary(bytes []byte) bool {
	return slices.Contains(bytes[:min(len(bytes), 1024)], 0)
}

// Ignore is a list of ignore rules with gitignore's meaning. A nil Ignore
// matches nothing.
type Ignore []IgnoreRule

// IgnoreRule is one line of ignore rules.
type IgnoreRule struct {
	// File is where the line stands, as the caller names it.
	File string `json:"file"`
	Line int    `json:"line"`
	Text string `json:"text"`

	glob string

	// negates is set by a leading !, dirOnly by a trailing slash, and
	// anchored by a slash anywhere else, which matches the rule against the
	// whole path and not only the last name.
	negates  bool
	dirOnly  bool
	anchored bool
}

var gitBraces = strings.NewReplacer(`\{`, `\{`, `\}`, `\}`, "{", `\{`, "}", `\}`)

// ParseIgnore parses ignore rules, one per line, skipping blank lines and `#`
// comments. A brace stands for itself in them, as in git.
func ParseIgnore(text string) Ignore {
	ignore := ParseGlobs(text)
	for position := range ignore {
		ignore[position].glob = gitBraces.Replace(ignore[position].glob)
	}

	return ignore
}

// ParseGlobs parses rules as ParseIgnore does, but {a,b} stands for a or b.
func ParseGlobs(text string) Ignore {
	var ignore Ignore

	number := 0
	for line := range strings.Lines(text) {
		number++
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		rule := IgnoreRule{Line: number, Text: line}
		rule.glob, rule.negates = strings.CutPrefix(line, "!")
		rule.glob, rule.dirOnly = strings.CutSuffix(rule.glob, "/")
		rule.glob, rule.anchored = strings.CutPrefix(rule.glob, "/")

		// gitignore anchors a rule with a slash anywhere in it.
		rule.anchored = rule.anchored || strings.Contains(rule.glob, "/")

		// It covers all that is in a folder there, and not the folder.
		if strings.HasSuffix(rule.glob, "/**") {
			rule.glob += "/*"
		}

		ignore = append(ignore, rule)
	}

	return ignore
}

// Match reports whether the rules cover a path below the root, given whether
// it is a folder. A path inside a covered folder is covered.
func (i Ignore) Match(rel string, dir bool) bool {
	_, ok := i.Find(rel, dir)

	return ok
}

// Find returns the rule that covers a path as Match has it, and false where none does.
func (i Ignore) Find(rel string, dir bool) (IgnoreRule, bool) {
	for folder := path.Dir(rel); folder != "."; folder = path.Dir(folder) {
		if rule, ok := i.findRel(folder, true); ok {
			return rule, true
		}
	}

	return i.findRel(rel, dir)
}

func (i Ignore) findRel(rel string, dir bool) (IgnoreRule, bool) {
	// The last matching rule decides, as in gitignore.
	for _, rule := range slices.Backward(i) {
		if rule.dirOnly && !dir {
			continue
		}

		subject := rel
		if !rule.anchored {
			subject = path.Base(rel)
		}

		if ok, _ := doublestar.Match(rule.glob, subject); ok {
			return rule, !rule.negates
		}
	}

	return IgnoreRule{}, false
}
