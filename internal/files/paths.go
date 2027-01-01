// paths.go compares and joins paths.

package files

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// FoldPath returns a folded path to compare by: lower case, with forward
// slashes.
func FoldPath(path string) string {
	return strings.ToLower(toSlash(path))
}

// ToRelativePath returns a path below a root, with slashes, or false if it is
// not under the root. The root matches in any letter case.
func ToRelativePath(root, path string) (string, bool) {
	foldedRoot := FoldPath(root)
	if !strings.HasPrefix(FoldPath(path), foldedRoot+"/") {
		return "", false
	}

	// Cut by segment count, because lower-casing can change a text's length.
	segments := strings.Count(foldedRoot, "/") + 1

	return strings.SplitN(toSlash(path), "/", segments+1)[segments], true
}

// CleanRelative returns a relative path with forward slashes and none at its ends, or "" for the
// root itself.
func CleanRelative(rel string) string {
	clean := path.Clean(strings.Trim(strings.ReplaceAll(rel, `\`, "/"), " /"))
	if clean == "." {
		return ""
	}

	return clean
}

// Join joins a root and a relative path for this platform.
func Join(root, rel string) string {
	return filepath.Join(root, filepath.FromSlash(rel))
}

// IsUnder reports whether a path is under a root.
func IsUnder(root, path string) bool {
	_, ok := ToRelativePath(root, path)

	return ok
}

// IsWithin reports whether a path is a root or under it. An empty root holds
// nothing.
func IsWithin(root, path string) bool {
	return root != "" && (FoldPath(root) == FoldPath(path) || IsUnder(root, path))
}

// ResolveLinks returns where a path is on the disk once every link in it is followed, or the path
// itself, cleaned, where there is nothing.
func ResolveLinks(path string) string {
	resolved, err := resolveLinks(path)
	if err != nil {
		return filepath.Clean(path)
	}

	return resolved
}

// IsLink reports whether what is at path, of which entry tells, is a symbolic link or a junction of
// Windows. What OneDrive keeps is irregular as a junction is, and no link.
func IsLink(path string, entry fs.DirEntry) bool {
	if entry.Type()&(fs.ModeSymlink|fs.ModeIrregular) == 0 {
		return false
	}

	_, err := os.Readlink(path)

	return err == nil
}

// ToSlug turns a text into lower-case ASCII words joined by `_`. It returns
// "" if the text has no letter or digit.
func ToSlug(text string) string {
	text, _, _ = transform.String(transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn))), text)

	var slug strings.Builder
	separate := false

	for _, r := range text {
		switch {
		case r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			if separate && slug.Len() > 0 {
				slug.WriteByte('_')
			}

			separate = false
			slug.WriteRune(unicode.ToLower(r))

		case unicode.IsLetter(r):
			// A letter with no plain form is dropped, not a break.

		default:
			separate = true
		}
	}

	return slug.String()
}

var (
	refusedCharacters = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]`)
	refusedNames      = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com\d|lpt\d)(\.|$)`)
)

// CheckName returns an error that says why no file or folder can have a name on Windows, or nil.
func CheckName(name string) error {
	refused := refusedCharacters.FindAllString(name, -1)
	slices.Sort(refused)
	switch {
	case strings.TrimSpace(name) == "":
		return errors.New("a name cannot be empty")

	case len(refused) > 0:
		return fmt.Errorf("a name cannot have %s", strings.Join(slices.Compact(refused), " or "))

	case strings.HasSuffix(name, "."):
		return errors.New("a name cannot end in a dot")

	case strings.HasSuffix(name, " "):
		return errors.New("a name cannot end in a space")

	case refusedNames.MatchString(name):
		return fmt.Errorf("%s is a name that Windows keeps for itself", name)
	}

	return nil
}

// FindFreeName returns base, or base with a number before its ending where folder has it already.
func FindFreeName(folder, base, ending string) string {
	stem := strings.TrimSuffix(base, ending)
	free := base
	for count := 2; IsFile(Join(folder, free)) || IsFolder(Join(folder, free)); count++ {
		free = stem + "_" + strconv.Itoa(count) + ending
	}

	return free
}

// toSlash cleans a path and writes it with forward slashes. A backslash is
// replaced on Linux too, where filepath.ToSlash keeps it.
func toSlash(path string) string {
	return filepath.ToSlash(filepath.Clean(strings.ReplaceAll(path, `\`, "/")))
}

// IsFolder reports whether a path is a folder.
func IsFolder(path string) bool {
	stat, err := os.Stat(path)

	return err == nil && stat.IsDir()
}

// FindNearestFolder returns the path itself if it is a folder on disk, else
// the closest folder above it that is. It returns "" if there is none.
func FindNearestFolder(path string) string {
	for path != "" && !IsFolder(path) {
		parent := filepath.Dir(path)
		if parent == path {
			return ""
		}

		path = parent
	}

	return path
}

// IsFile reports whether a path is a file.
func IsFile(path string) bool {
	stat, err := os.Stat(path)

	return err == nil && !stat.IsDir()
}
