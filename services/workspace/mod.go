package workspace

import (
	"cmp"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/loadorder"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/services/app"
)

// A Mod is one mod of a workspace: what the user says of it, with what is true of its folder.
type Mod struct {
	app.Mod

	// Name is the one its descriptor gives, else its folder's.
	Name string `json:"name"`

	Descriptor     install.Descriptor `json:"descriptor"`
	DescriptorPath string             `json:"descriptorPath"`

	// LauncherDescriptorPath is the path of the descriptor the launcher finds a mod of the user's
	// own by, and "" for an external mod and where there is none.
	LauncherDescriptorPath string `json:"launcherDescriptorPath"`

	// Thumbnail is the path of its thumbnail, and "" where it has none.
	Thumbnail string `json:"thumbnail"`

	// IsInWorkshop is whether it is Steam's own copy, which is always external, and IsMissing
	// whether its folder is gone. A missing mod keeps its place in the load order.
	IsInWorkshop bool `json:"isInWorkshop"`
	IsMissing    bool `json:"isMissing"`

	// Dependencies are the ids of the mods it depends on, and MissingDependencies the names of
	// those the workspace does not have.
	Dependencies        []string `json:"dependencies"`
	MissingDependencies []string `json:"missingDependencies"`

	// IsForOtherVersion is whether it is made for another version of the game than the install's,
	// and false where that cannot be told.
	IsForOtherVersion bool `json:"isForOtherVersion"`

	// NextVersions are the game's versions after the one the mod is made for, up to the install's,
	// the oldest first. They are told only for the open workspace, and IsVersionKnown is whether
	// they can be.
	NextVersions   []install.Version `json:"nextVersions"`
	IsVersionKnown bool              `json:"isVersionKnown"`
}

func (m Mod) toLoadOrder() loadorder.Mod {
	return loadorder.Mod{
		Origin: m.ID, Name: m.Name, GameVersion: m.Descriptor.GameVersion, DescriptorPath: m.DescriptorPath,
		Dependencies: m.Dependencies, MissingDependencies: m.MissingDependencies,
		IsExternal: m.IsExternal, IsIgnored: m.IsIgnored,
	}
}

// An AddedMod is a mod to add to a workspace: one on disk, or a new one to make.
type AddedMod struct {
	// Folder is the mod's folder, and IsExternal whether it is someone else's. Steam's own copy
	// always is.
	Folder     string `json:"folder"`
	IsExternal bool   `json:"isExternal"`

	// New is what to make the mod from, and nil for one on disk. Thumbnail is the path of an image
	// to copy as its thumbnail, or "".
	New       *install.NewModOptions `json:"new"`
	Thumbnail string                 `json:"thumbnail"`
}

// ListKnownMods returns the mods of an install's game that this computer has, for a workspace to
// be given: those of the launcher's mod folder, then the Workshop items Steam has downloaded, then
// those elsewhere that a descriptor of the launcher's or a playset names. None has an ID, and
// Steam's own copies are external. A folder that holds no mod is left out.
func (s *Service) ListKnownMods(installID string) ([]Mod, error) {
	kept, game, err := s.lookupInstall(installID)
	if err != nil {
		return nil, err
	}

	folders, _ := listKnownFolders(game, kept.Folder)

	var mods []app.Mod
	for _, folder := range folders {
		if install.VerifyModFolder(game, kept.Folder, folder) == nil {
			mods = append(mods, app.Mod{Folder: folder})
		}
	}

	described := describeMods(game, kept.Folder, mods, loadorder.BuildOptions{InstallVersion: kept.Version})
	for position := range described {
		described[position].IsExternal = described[position].IsInWorkshop
	}

	return described, nil
}

// ListPlaysets returns the playsets the launcher keeps for an install's game, the active one
// first. A mod's folder is spelled as ListKnownMods spells it, which has no mod for a folder that
// holds none.
func (s *Service) ListPlaysets(installID string) ([]install.Playset, error) {
	kept, game, err := s.lookupInstall(installID)
	if err != nil {
		return nil, err
	}

	_, playsets := listKnownFolders(game, kept.Folder)

	return playsets, nil
}

// AddMods adds mods to the end of a workspace's load order, and makes those that are new. Where one
// cannot be added none is, and nothing it made stays on disk.
func (s *Service) AddMods(workspaceID string, added []AddedMod) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var created []install.NewMod
	err := s.editWorkspace(workspaceID, func(_ *app.Config, workspace *app.Workspace) (err error) {
		created, err = s.addMods(workspace, added)

		return err
	})
	if err != nil {
		return errors.Join(err, deleteMods(created))
	}

	return s.refreshOpen(workspaceID)
}

// SaveMods puts the mods of a workspace in the order given, with what the user says of each, and
// takes those out that the list leaves out. Their folders stay. A mod the workspace does not have
// is one taken out before and put back: its folder is verified as a changed one is, unless it is
// gone, which makes the mod missing. A mod that is listed twice and Steam's own copy as one's own
// are errors. A mod with no color gets one.
func (s *Service) SaveMods(workspaceID string, mods []app.Mod) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	err := s.editWorkspace(workspaceID, func(config *app.Config, workspace *app.Workspace) error {
		// The installs are not edited here, so the one the config has now is the workspace's.
		kept, game, err := s.lookupInstall(workspace.InstallID)
		if err != nil {
			return err
		}

		workshopFolders := install.ListWorkshopFolders(game)
		ids := map[string]bool{}
		for _, mod := range mods {
			if ids[mod.ID] {
				return fmt.Errorf("the load order names the mod at %s twice", mod.Folder)
			}
			ids[mod.ID] = true

			// The error is of a mod put back, which has no folder before. One whose folder is gone
			// is missing until the delete of its folder is undone.
			before, err := workspace.LookupMod(mod.ID)
			isMissing := err != nil && !files.IsFolder(mod.Folder)
			if !isMissing && (err != nil || mod.Folder != before.Folder) {
				if err := install.VerifyModFolder(game, kept.Folder, mod.Folder); err != nil {
					return err
				}
			}

			if !mod.IsExternal && install.IsInWorkshop(workshopFolders, mod.Folder) {
				return fmt.Errorf("%s is Steam's copy of a mod, which is always external", mod.Folder)
			}
		}

		workspace.Mods = mods
		pickColors(workspace.Mods)
		workspace.IgnoredPairs = slices.DeleteFunc(workspace.IgnoredPairs, func(pair [2]string) bool {
			return !ids[pair[0]] || !ids[pair[1]]
		})

		return nil
	})
	if err != nil {
		return err
	}

	return s.refreshOpen(workspaceID)
}

// SaveDescriptor writes what a mod of the open workspace says of itself, and leaves every other
// line of its descriptor as it is. It returns the edit that undoes it. Where the descriptor is an
// open text, the text is changed and not saved.
func (s *Service) SaveDescriptor(modID string, descriptor install.Descriptor) (loadorder.FileEdit, error) {
	open, err := s.VerifyOpen()
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	mod, ok := open.LoadOrder.FindMod(modID)
	if !ok {
		return loadorder.FileEdit{}, fmt.Errorf("the workspace has no mod %q", modID)
	}

	text, err := open.LoadOrder.ReadText(mod.DescriptorPath)
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	edits, err := install.EditDescriptor(mod.DescriptorPath, text.Text, descriptor)
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	return s.ApplyEdit(loadorder.FileEdit{
		Label: "Change " + filepath.Base(mod.DescriptorPath),
		Parts: []loadorder.EditPart{{Work: loadorder.WorkEdit, Path: mod.DescriptorPath, Edits: edits}},
	})
}

// listKnownFolders returns the folder of each mod of an install's game that this computer has, and
// the launcher's playsets with each of their folders spelled as that list spells it. A folder
// that only a playset names comes last, as the playset spells it.
func listKnownFolders(game *install.Game, installFolder string) ([]string, []install.Playset) {
	folders := install.ListModFolders(game, installFolder)
	spelled := map[string]string{}
	for _, folder := range folders {
		spelled[files.FoldPath(folder)] = folder
	}

	playsets := install.ListPlaysets(game, installFolder)
	for _, playset := range playsets {
		for _, named := range [][]string{playset.Folders, playset.OffFolders} {
			for position, folder := range named {
				foldedPath := files.FoldPath(folder)
				if _, ok := spelled[foldedPath]; !ok {
					spelled[foldedPath] = folder
					folders = append(folders, folder)
				}

				named[position] = spelled[foldedPath]
			}
		}
	}

	return folders, playsets
}

// describeMods returns the mods with what is true of their folders. Vanilla holds the installed
// version and the patches, and the zero BuildOptions tells nothing of a mod's version.
func describeMods(
	game *install.Game, installFolder string, mods []app.Mod, vanilla loadorder.BuildOptions,
) []Mod {
	workshopFolders := install.ListWorkshopFolders(game)
	launcherDescriptors := install.ListLauncherDescriptors(game, installFolder)

	described := make([]Mod, len(mods))
	for position, mod := range mods {
		made := describeMod(game, mod, install.IsInWorkshop(workshopFolders, mod.Folder))
		if !made.IsExternal && !made.IsInWorkshop {
			made.LauncherDescriptorPath = launcherDescriptors[files.FoldPath(mod.Folder)]
		}
		described[position] = made
	}

	for position := range described {
		mod := &described[position]
		for _, dependency := range mod.Descriptor.Dependencies {
			found := slices.IndexFunc(described, func(other Mod) bool { return dependency.IsOn(other.Descriptor) })
			if found < 0 {
				mod.MissingDependencies = append(mod.MissingDependencies, dependency.Name)
			} else {
				mod.Dependencies = append(mod.Dependencies, described[found].ID)
			}
		}

		matches, judged := mod.Descriptor.GameVersion.Match(vanilla.InstallVersion)
		mod.IsForOtherVersion = judged && !matches

		for _, version := range []install.Version{mod.Descriptor.GameVersion, mod.GameVersion} {
			patches, ok := vanilla.Patches.ListVersionRange(version, vanilla.InstallVersion)
			if !ok {
				continue
			}

			mod.IsVersionKnown = true
			for _, next := range patches {
				mod.NextVersions = append(mod.NextVersions, next.Version)
			}

			break
		}
	}

	return described
}

// describeMod returns a mod with what is true of its own folder. A descriptor that cannot be read
// says nothing.
func describeMod(game *install.Game, mod app.Mod, isInWorkshop bool) Mod {
	made := Mod{
		Mod: mod, Name: filepath.Base(mod.Folder), DescriptorPath: files.Join(mod.Folder, game.Descriptor),
		IsInWorkshop: isInWorkshop, IsMissing: !files.IsFolder(mod.Folder),
	}

	if text, err := files.ReadText(made.DescriptorPath); err == nil {
		if descriptor, err := install.ParseDescriptor(made.DescriptorPath, text.Text); err == nil {
			made.Descriptor = descriptor
		}
	}

	if made.Descriptor.Name != "" {
		made.Name = made.Descriptor.Name
	}
	if made.WorkshopID == "" {
		made.WorkshopID = made.Descriptor.WorkshopID
	}
	if isInWorkshop {
		made.WorkshopID = filepath.Base(mod.Folder)
	}
	made.Thumbnail, _ = install.FindThumbnail(game, mod.Folder, made.Descriptor)

	return made
}

// addMods adds mods to a workspace that is being edited. It returns the new ones it made on disk,
// whole or in part, which the caller deletes where the edit fails.
func (s *Service) addMods(workspace *app.Workspace, added []AddedMod) (created []install.NewMod, err error) {
	kept, game, err := s.lookupInstall(workspace.InstallID)
	if err != nil {
		return nil, err
	}

	workshopFolders := install.ListWorkshopFolders(game)
	for _, mod := range added {
		if mod.New != nil {
			above := describeMods(game, kept.Folder, workspace.Mods, loadorder.BuildOptions{})
			options := completeNewMod(*mod.New, readLanguage(*workspace), above)

			newMod, err := install.BuildNewMod(game, kept.Folder, options)
			if err != nil {
				return created, err
			}

			created = append(created, newMod)
			if err := createMod(game, newMod, mod.Thumbnail); err != nil {
				return created, err
			}

			mod.Folder = newMod.Folder
		}

		if err := install.VerifyModFolder(game, kept.Folder, mod.Folder); err != nil {
			return created, err
		}

		isSame := func(other app.Mod) bool { return files.IsSamePath(other.Folder, mod.Folder) }
		if slices.ContainsFunc(workspace.Mods, isSame) {
			return created, fmt.Errorf("%s is a mod of the workspace already", mod.Folder)
		}

		workspace.Mods = append(workspace.Mods, app.Mod{
			ID: rand.Text(), Folder: mod.Folder,
			IsExternal: mod.IsExternal || install.IsInWorkshop(workshopFolders, mod.Folder),
		})
	}

	pickColors(workspace.Mods)

	return created, nil
}

// completeNewMod returns what a new mod of a workspace is made from: in the workspace's language
// where it names none, and depending on none but the mods above it.
func completeNewMod(options install.NewModOptions, language loc.Language, above []Mod) install.NewModOptions {
	options.Language = cmp.Or(options.Language, language)
	options.Dependencies = slices.DeleteFunc(slices.Clone(options.Dependencies), func(needed install.Dependency) bool {
		return !slices.ContainsFunc(above, func(mod Mod) bool { return needed.IsOn(mod.Descriptor) })
	})

	return options
}

// createMod makes a new mod on disk, with a copy of an image as its thumbnail where one is given.
func createMod(game *install.Game, newMod install.NewMod, thumbnail string) error {
	for _, folder := range newMod.Folders {
		if err := os.MkdirAll(folder, 0o755); err != nil {
			return err
		}
	}

	for path, text := range newMod.Texts {
		if err := files.WriteText(path, text); err != nil {
			return err
		}
	}

	if thumbnail == "" {
		return nil
	}

	name := "thumbnail" + strings.ToLower(filepath.Ext(thumbnail))

	return files.Copy(thumbnail, files.Join(newMod.Folder, filepath.Join(game.ThumbnailFolder, name)))
}

// deleteMods deletes what createMod made of new mods, all of it or the part it came to.
func deleteMods(created []install.NewMod) error {
	var err error
	for _, newMod := range created {
		err = errors.Join(err, os.RemoveAll(newMod.Folder))
		for path := range newMod.Texts {
			err = errors.Join(err, os.RemoveAll(path))
		}
	}

	return err
}

// pickColors gives each mod that has no color the first of the app's 16 origin colors that no
// other mod has, and once all are taken goes through them again.
func pickColors(mods []app.Mod) {
	const count = 16

	for position := range mods {
		for number := 1; mods[position].Color == "" && number <= count; number++ {
			color := fmt.Sprintf("o%d", number)
			if !slices.ContainsFunc(mods, func(other app.Mod) bool { return other.Color == color }) {
				mods[position].Color = color
			}
		}

		if mods[position].Color == "" {
			mods[position].Color = fmt.Sprintf("o%d", position%count+1)
		}
	}
}
