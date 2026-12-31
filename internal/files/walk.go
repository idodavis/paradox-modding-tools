package files

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Walk calls visit for folder and all under it, each folder before what it holds. It leaves out the
// folders that isSkipped names. Where root, which is folder or above it, is not "", it also leaves
// out what git ignores by the .gitignore files from root down, and by those above root in one git
// repository with it. What cannot be read is passed over, but for folder itself.
func Walk(
	folder, root string,
	isSkipped func(folder string) bool,
	visit func(path string, entry fs.DirEntry) error,
) error {
	folder = filepath.Clean(folder)
	ignores := make(map[string]*gitignore)
	if root != "" {
		root = filepath.Clean(root)
		top := findIgnoreTop(root)
		if folder != root && readGitignores(filepath.Dir(folder), top).covers(folder, true) {
			return nil
		}

		ignores[folder] = readGitignores(folder, top)
	}

	return filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil && path == folder:
			return err

		case err != nil:
			return nil

		case path == folder:
			return visit(path, entry)
		}

		above, isFolder := ignores[filepath.Dir(path)], entry.IsDir()
		switch {
		case isFolder && (isSkipped(path) || above.covers(path, true)):
			return fs.SkipDir

		// A linked worktree has a file of that name.
		case !isFolder && (entry.Name() == ".git" || above.covers(path, false)):
			return nil

		case isFolder && root != "":
			ignores[path] = readGitignore(path, above)
		}

		return visit(path, entry)
	})
}

// gitignore is what one file has git ignore in a folder, with the next one above it that holds too.
type gitignore struct {
	folder string
	rules  Ignore
	above  *gitignore

	// folds is true where git tells no upper from lower case. The rules are in lower case then.
	folds bool
}

// covers reports whether git ignores a path under the file's folder. The nearest file with a rule
// for the path decides.
func (g *gitignore) covers(path string, dir bool) bool {
	for ; g != nil; g = g.above {
		rel := strings.TrimPrefix(filepath.ToSlash(path[len(g.folder):]), "/")
		if g.folds {
			rel = strings.ToLower(rel)
		}

		if rule, ok := g.rules.findRel(rel, dir); rule.Line > 0 {
			return ok
		}
	}

	return false
}

// findIgnoreTop returns the topmost folder whose .gitignore holds in root: that of root's git
// repository, or root itself where it is in none.
func findIgnoreTop(root string) string {
	for folder := root; ; folder = filepath.Dir(folder) {
		if _, err := os.Stat(filepath.Join(folder, ".git")); err == nil {
			return folder
		}

		if folder == filepath.Dir(folder) {
			return root
		}
	}
}

func readGitignores(folder, top string) *gitignore {
	if parent := filepath.Dir(folder); folder != top && folder != parent {
		return readGitignore(folder, readGitignores(parent, top))
	}

	return readGitignore(folder, nil)
}

// readGitignore returns the .gitignore of folder on top of those above it. None above a git
// repository holds in it, and its own list of what it alone ignores stands in their place.
func readGitignore(folder string, above *gitignore) *gitignore {
	folds := foldsCase
	if above != nil {
		folds = above.folds
	}

	if git := findGitFolder(folder); git != "" {
		folds = readIgnoreCase(git)
		exclude := filepath.Join(git, "info", "exclude")
		above = &gitignore{folder: folder, rules: readIgnore(exclude, folds), folds: folds}
	}

	rules := readIgnore(filepath.Join(folder, ".gitignore"), folds)
	if rules == nil {
		return above
	}

	return &gitignore{folder: folder, rules: rules, above: above, folds: folds}
}

func readIgnore(file string, folds bool) Ignore {
	content, err := os.ReadFile(file)
	if err != nil {
		return nil
	}

	if folds {
		return ParseIgnore(strings.ToLower(string(content)))
	}

	return ParseIgnore(string(content))
}

// findGitFolder returns where git keeps the config of the repository whose top folder is, which a
// linked worktree has in the main one, or "" where folder is the top of none.
func findGitFolder(folder string) string {
	git := filepath.Join(folder, ".git")
	stat, err := os.Stat(git)
	if err != nil {
		return ""
	}

	follow := func(file, prefix, base string) {
		if text, err := os.ReadFile(file); err == nil {
			git = strings.TrimPrefix(strings.TrimSpace(string(text)), prefix)
			if !filepath.IsAbs(git) {
				git = filepath.Join(base, git)
			}
		}
	}
	if !stat.IsDir() {
		follow(git, "gitdir: ", folder)
	}

	follow(filepath.Join(git, "commondir"), "", git)

	return git
}

var ignoreCaseRegexp = regexp.MustCompile(`(?im)^[ \t]*ignorecase[ \t]*=[ \t]*(true|yes|on|1)\b`)

// readIgnoreCase returns core.ignorecase of a repository, which git init sets.
func readIgnoreCase(git string) bool {
	config, _ := os.ReadFile(filepath.Join(git, "config"))

	return ignoreCaseRegexp.Match(config)
}
