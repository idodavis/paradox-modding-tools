// Package files reads and writes text files in their own encoding, hashes bytes, stores gob
// caches, unpacks zips, compares and joins paths, counts changed lines, and applies gitignore
// rules.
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
var Workers = max(runtime.NumCPU()-2, 1)

// IsBinary reports whether the bytes hold a NUL byte in the first kilobyte.
func IsBinary(bytes []byte) bool {
	return slices.Contains(bytes[:min(len(bytes), 1024)], 0)
}

// Ignore is a list of ignore rules with gitignore's meaning. A nil Ignore
// matches nothing.
type Ignore []ignoreRule

type ignoreRule struct {
	glob string

	// negates is set by a leading !, dirOnly by a trailing slash, and
	// anchored by a slash anywhere else, which matches the rule against the
	// whole path and not only the last name.
	negates  bool
	dirOnly  bool
	anchored bool
}

// ParseIgnore parses ignore rules, one per line, skipping blank lines and `#`
// comments.
func ParseIgnore(text string) Ignore {
	var ignore Ignore

	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		rule := ignoreRule{}
		rule.glob, rule.negates = strings.CutPrefix(line, "!")
		rule.glob, rule.dirOnly = strings.CutSuffix(rule.glob, "/")
		rule.glob, rule.anchored = strings.CutPrefix(rule.glob, "/")

		// gitignore anchors a rule with a slash anywhere in it.
		rule.anchored = rule.anchored || strings.Contains(rule.glob, "/")

		ignore = append(ignore, rule)
	}

	return ignore
}

// Match reports whether the rules cover a path below the root, given whether
// it is a folder. A path inside a covered folder is covered.
func (i Ignore) Match(rel string, dir bool) bool {
	for folder := path.Dir(rel); folder != "."; folder = path.Dir(folder) {
		if i.matchRel(folder, true) {
			return true
		}
	}

	return i.matchRel(rel, dir)
}

func (i Ignore) matchRel(rel string, dir bool) bool {
	result := false

	for _, rule := range i {
		if rule.dirOnly && !dir {
			continue
		}

		subject := rel
		if !rule.anchored {
			subject = path.Base(rel)
		}

		// The last matching rule decides, as in gitignore.
		if ok, _ := doublestar.Match(rule.glob, subject); ok {
			result = !rule.negates
		}
	}

	return result
}
