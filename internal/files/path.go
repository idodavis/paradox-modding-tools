package files

import (
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// IsWithin reports whether a path is a folder or below it. An empty folder holds nothing.
func IsWithin(folder, path string) bool {
	return folder != "" && (IsSamePath(folder, path) || IsUnder(folder, path))
}

// IsSamePath reports whether two paths are one, in any letter case and with either slash.
func IsSamePath(path, other string) bool {
	return FoldPath(path) == FoldPath(other)
}

// IsUnder reports whether a path is below a folder.
func IsUnder(folder, path string) bool {
	_, ok := ToRelativePath(folder, path)

	return ok
}

// ToRelativePath returns a path's relative path from a folder, and false where the path is not
// below the folder. The folder matches in any letter case.
func ToRelativePath(folder, path string) (string, bool) {
	foldedFolder := FoldPath(folder)
	if !strings.HasPrefix(FoldPath(path), foldedFolder+"/") {
		return "", false
	}

	// Lower case can change a text's length, so the path is cut by its count of folders and not
	// by the folded folder's length.
	depth := strings.Count(foldedFolder, "/") + 1

	return strings.SplitN(toSlash(path), "/", depth+1)[depth], true
}

// ToMovedPath returns where a file is once a file or a folder at a path has moved to a new one:
// the new path for that file itself, its place below the new path for one below the folder, and
// the path it has for any other.
func ToMovedPath(filePath, path, newPath string) string {
	if relativePath, ok := ToRelativePath(path, filePath); ok {
		return Join(newPath, relativePath)
	}
	if IsSamePath(path, filePath) {
		return newPath
	}

	return filePath
}

// FoldPath returns a path's folded path: cleaned, in lower case and with forward slashes.
func FoldPath(path string) string {
	return strings.ToLower(toSlash(path))
}

// Join joins a folder and a relative path in this system's spelling.
func Join(folder, relativePath string) string {
	return filepath.Join(folder, filepath.FromSlash(relativePath))
}

// FindNearestFolder returns the path itself where it is a folder, else the nearest folder above it.
// It returns false where no folder above it is on disk.
func FindNearestFolder(path string) (string, bool) {
	for !IsFolder(path) {
		parent := filepath.Dir(path)
		if parent == path {
			return "", false
		}

		path = parent
	}

	return path, true
}

// IsFolder reports whether a path is a folder.
func IsFolder(path string) bool {
	stat, err := os.Stat(path)

	return err == nil && stat.IsDir()
}

// IsFile reports whether a path is a file.
func IsFile(path string) bool {
	stat, err := os.Stat(path)

	return err == nil && !stat.IsDir()
}

// ToSlug turns a text into lower-case ASCII words joined by _, for a file's name made from a
// title. It returns "" where the text has no letter or digit.
func ToSlug(text string) string {
	// Splitting letters from their marks and removing the marks fails on no text.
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
			// A letter with no plain form is left out, and does not part two words.

		default:
			separate = true
		}
	}

	return slug.String()
}

// toSlash cleans a path and writes it with forward slashes. A backslash is replaced on Linux too,
// where filepath.ToSlash keeps it.
func toSlash(path string) string {
	return filepath.ToSlash(filepath.Clean(strings.ReplaceAll(path, `\`, "/")))
}
