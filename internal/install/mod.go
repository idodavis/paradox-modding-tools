package install

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/loc"
)

// NewModOptions are what the user says of a mod to be made.
type NewModOptions struct {
	Name        string `json:"name"`
	Description string `json:"description"`

	// ParentFolder is the folder to make the mod's in, and "" for the launcher's mod folder. A game
	// with a FixedModFolder always takes the launcher's.
	ParentFolder string `json:"parentFolder"`

	// Folders are those of the game's ModFolders to make in it, each as its row names it, and nil
	// for every one.
	Folders []string `json:"folders"`

	// Language is the language of its first localization file, and "" for the base one.
	Language loc.Language `json:"language"`

	// Dependencies are the mods its descriptor says it needs.
	Dependencies []Dependency `json:"dependencies"`
}

// newModVersion is the version a new mod's descriptor gives the mod.
const newModVersion = "1.0"

// A NewMod is what a new mod is made of, none of it on disk yet.
type NewMod struct {
	// Folder is the mod's own folder, and Folders those to make in it.
	Folder  string   `json:"folder"`
	Folders []string `json:"folders"`

	// LauncherDescriptorPath is the path of the second descriptor, which the launcher finds the mod
	// by, and "" for a game whose launcher needs none.
	LauncherDescriptorPath string `json:"launcherDescriptorPath"`

	// LocalizationPath is the path of its first localization file, and LocalizationFolder the one
	// of the game's ModFolders it is made in, as its row names it. Both are "" where that folder is
	// not made.
	LocalizationPath   string `json:"localizationPath"`
	LocalizationFolder string `json:"localizationFolder"`

	// Version is the mod's own version, GameVersion the game's, and Dependencies the mods it
	// needs, as its descriptor says them.
	Version      string       `json:"version"`
	GameVersion  Version      `json:"gameVersion"`
	Dependencies []Dependency `json:"dependencies"`

	// Texts holds the text of each file to write, by its path.
	Texts map[string]files.Text `json:"-"`

	// Refusal is why the mod cannot be made, for the user to read, and "" where it can. It is told
	// where a mod is described before it is made, in place of BuildNewMod's error.
	Refusal string `json:"refusal"`
}

// BuildNewMod returns what a new mod is made of: the folders asked of the game's for one, its
// descriptor, made for the game's version, and with its localization folder a localization file
// with its header alone. Its folder is named from its name. It returns an error, for the user to
// read, where a name gives no folder or one that exists.
func BuildNewMod(game *Game, installFolder string, options NewModOptions) (NewMod, error) {
	name := files.ToSlug(options.Name)
	if name == "" {
		return NewMod{}, errors.New("the mod needs a name with a letter A to Z or a digit; its folder is named from it")
	}

	userDataFolder := ResolveUserDataFolder(game, installFolder)
	if userDataFolder == "" {
		return NewMod{}, fmt.Errorf("no folder of this computer is known to hold the mods of %s", game.Name)
	}

	launcherFolder := filepath.Join(userDataFolder, LauncherModFolder)
	parentFolder := cmp.Or(options.ParentFolder, launcherFolder)
	if game.FixedModFolder {
		parentFolder = launcherFolder
	}

	folder, launcherPath := filepath.Join(parentFolder, name), filepath.Join(launcherFolder, name+".mod")
	for _, newPath := range []string{folder, launcherPath} {
		if _, err := os.Lstat(newPath); err == nil {
			return NewMod{}, fmt.Errorf("%s exists already; pick another name", newPath)
		}
	}

	gameVersion := ReadVersion(game, installFolder).ToDescriptorVersion()
	descriptor, err := makeNewDescriptor(game, gameVersion, name, options)
	if err != nil {
		return NewMod{}, err
	}

	newMod := NewMod{
		Folder: folder, Version: newModVersion, GameVersion: gameVersion, Dependencies: options.Dependencies,
		Texts: map[string]files.Text{files.Join(folder, game.Descriptor): files.NewText(game.Descriptor, descriptor)},
	}
	if game.LauncherDescriptor {
		descriptor += `path="` + filepath.ToSlash(folder) + "\"\n"
		newMod.LauncherDescriptorPath = launcherPath
		newMod.Texts[launcherPath] = files.NewText(game.Descriptor, descriptor)
	}

	language := cmp.Or(options.Language, loc.BaseLanguage)
	for _, modFolder := range game.ModFolders {
		if options.Folders != nil && !slices.Contains(options.Folders, modFolder.Folder) {
			continue
		}

		newMod.Folders = append(newMod.Folders, files.Join(folder, modFolder.Folder))
		if path.Base(modFolder.Folder) == loc.LocalizationFolder {
			relativePath := ToLocalizationPath(game, name, language)
			newMod.LocalizationPath, newMod.LocalizationFolder = files.Join(folder, relativePath), modFolder.Folder
			newMod.Texts[newMod.LocalizationPath] = files.NewText(relativePath, loc.ToText(language, nil))
		}
	}

	return newMod, nil
}

// ToLocalizationPath returns the relative path of the localization file a mod of the game is made
// with in a language, given the name of the mod's folder.
func ToLocalizationPath(game *Game, name string, language loc.Language) string {
	folder := loc.LocalizationFolder
	for _, modFolder := range game.ModFolders {
		if path.Base(modFolder.Folder) == loc.LocalizationFolder {
			folder = modFolder.Folder
		}
	}

	return path.Join(folder, string(language), loc.ToLanguageFile(name, language))
}

// makeNewDescriptor returns the text of a new mod's descriptor, made for a version of the game as a
// descriptor writes it.
func makeNewDescriptor(game *Game, gameVersion Version, id string, options NewModOptions) (string, error) {
	descriptor := Descriptor{
		ID: id, Name: options.Name, Version: newModVersion, Description: options.Description,
		GameVersion: gameVersion, Dependencies: options.Dependencies,
	}

	edits, err := EditDescriptor(game.Descriptor, game.NewDescriptor, descriptor)
	if err != nil {
		return "", err
	}

	return edits.Apply(game.NewDescriptor)
}

// VerifyModFolder returns an error, for the user to read, unless a folder holds a mod of the game:
// a folder of its own, with the game's descriptor in it.
func VerifyModFolder(game *Game, installFolder, folder string) error {
	switch {
	case !files.IsFolder(folder):
		return fmt.Errorf("%s is not a folder", folder)
	case files.IsWithin(installFolder, folder):
		return fmt.Errorf("%s is the game's own folder; a mod is a folder of its own", folder)
	case !files.IsFile(files.Join(folder, game.Descriptor)):
		return fmt.Errorf("%s has no %s, so it is not a mod's folder", folder, game.Descriptor)
	}

	return nil
}

// FindThumbnail returns the path of a mod's picture: the one its descriptor names, else an image
// named thumbnail. Each is looked for where the game has a new mod's, then in the mod's own folder,
// then beside its descriptor. It returns false where none is on disk.
func FindThumbnail(game *Game, folder string, descriptor Descriptor) (string, bool) {
	names := []string{"thumbnail.png", "thumbnail.gif", "thumbnail.jpg", "thumbnail.jpeg", "thumbnail.webp"}
	if descriptor.Thumbnail != "" {
		names = append([]string{descriptor.Thumbnail}, names...)
	}

	for _, name := range names {
		for _, relativePath := range []string{game.ThumbnailFolder, "", path.Dir(game.Descriptor)} {
			if thumbnail := files.Join(folder, path.Join(relativePath, name)); files.IsFile(thumbnail) {
				return thumbnail, true
			}
		}
	}

	return "", false
}
