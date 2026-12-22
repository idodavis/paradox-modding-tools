package loadorder

import (
	"cmp"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/loc"
)

// BuildNewPath returns the path to offer for a new file in a folder of a mod. No file is there, and
// none of the game or of another mod is at the same relative path. In a database's folder and
// below a localization folder the file is named for the mod's folder.
func (l *LoadOrder) BuildNewPath(folder string) string {
	return l.buildNewPath(folder, l.hasFileAt)
}

// buildNewPath returns the first path BuildNewPath names that is not taken.
func (l *LoadOrder) buildNewPath(folder string, isTaken func(root files.Root, filePath string) bool) string {
	root, _ := l.Mounts.FindRoot(folder)
	file, _ := files.ToFile(root, filepath.Join(folder, "new.yml"))

	name, ending := "new_file", l.resolveNewEnding(file.PathBelowStage())
	database, ok := l.Schema.FindOwnDatabase(file.PathBelowStage())
	switch {
	case file.Format == files.FormatLocalization:
		name, ending = nameFromFolder(root), loc.ToLanguageFile("", l.resolveNewLanguage(file))
	case ok:
		name = nameFromFolder(root) + "_" + path.Base(database.Folder)
	}

	newPath := filepath.Join(folder, name+ending)
	for count := 2; isTaken(root, newPath); count++ {
		newPath = filepath.Join(folder, name+"_"+strconv.Itoa(count)+ending)
	}

	return newPath
}

// BuildNewText returns the text a new file at a path of a mod opens with: a localization file's
// header, a namespace where its database needs one, and nothing for any other.
func (l *LoadOrder) BuildNewText(filePath string) files.Text {
	root, _ := l.Mounts.FindRoot(filePath)
	file, _ := files.ToFile(root, filePath)

	text := ""
	database, ok := l.Schema.FindOwnDatabase(file.PathBelowStage())
	switch {
	case file.Format == files.FormatLocalization:
		text = loc.ToText(l.resolveNewLanguage(file), nil)
	case ok && database.NeedsNamespace && file.Format == files.FormatScript:
		text = l.Schema.NamespaceKey + " = " + nameFromFolder(root) + "\n\n"
	}

	return files.NewText(file.RelativePath, text)
}

// resolveNewEnding returns the ending most of the game's script files have in a file's folder, or
// in the nearest folder above that the game has any in, and .txt where there are none.
func (l *LoadOrder) resolveNewEnding(relativePath string) string {
	for folder := path.Dir(files.FoldPath(relativePath)); folder != "."; folder = path.Dir(folder) {
		counts, most := map[string]int{}, ""
		for _, file := range l.Mounts.Files {
			isVanilla := file.Origin == files.OriginVanilla && file.Format.IsScript()
			if !isVanilla || !strings.HasPrefix(files.FoldPath(file.PathBelowStage()), folder+"/") {
				continue
			}

			ending := strings.ToLower(path.Ext(file.RelativePath))
			counts[ending]++
			if counts[ending] > counts[most] {
				most = ending
			}
		}

		if most != "" {
			return most
		}
	}

	return ".txt"
}

// resolveNewLanguage returns the language of a new localization file: the one its path says, else
// the first a title is read in.
func (l *LoadOrder) resolveNewLanguage(file files.File) loc.Language {
	language, _ := loc.ResolveLanguage("", file.RelativePath)
	if _, ok := loc.LookupLanguageLabel(language); ok {
		return language
	}

	return l.Languages[0]
}

// hasFileAt reports whether a file is at a path below a root, or the game reads one at the same
// relative path.
func (l *LoadOrder) hasFileAt(root files.Root, filePath string) bool {
	if _, err := os.Lstat(filePath); err == nil {
		return true
	}

	file, _ := files.ToFile(root, filePath)
	_, _, ok := l.Mounts.FindLoaded(file.RelativePath)

	return ok
}

// hasOtherFileAt reports whether the game reads a file of another root at the relative path a
// path below a root has, so that a file there would stand in its place.
func (l *LoadOrder) hasOtherFileAt(root files.Root, filePath string) bool {
	file, _ := files.ToFile(root, filePath)
	loaded, _, ok := l.Mounts.FindLoaded(file.RelativePath)

	return ok && loaded.Origin != root.Origin
}

// nameFromFolder returns a mod's folder as the beginning of a file's name or of an event's key.
func nameFromFolder(root files.Root) string {
	return cmp.Or(files.ToSlug(filepath.Base(root.Folder)), "my_mod")
}
