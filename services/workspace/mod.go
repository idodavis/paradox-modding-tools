package workspace

import (
	"cmp"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/engine/loc"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/services/app"
)

// Mod is one mod of a workspace, paired with its descriptor and status.
type Mod struct {
	app.Mod
	Descriptor game.Descriptor `json:"descriptor"`
	Broken     bool            `json:"broken"`
	Thumbnail  string          `json:"thumbnail"`
	Workshop   bool            `json:"workshop"`
	Start      string          `json:"start"`
	Judged     bool            `json:"judged"`

	// ItemID is what ResolveWorkshopID returned when the mod was read.
	ItemID string `json:"itemId"`

	// UpdatedAt is when its author published this Workshop copy, and zero for any other mod.
	UpdatedAt time.Time `json:"updatedAt"`

	// Updated is true for a Workshop copy that Steam replaced after the user last left the
	// workspace. ListWorkspaces alone sets it.
	Updated bool `json:"updated"`

	// Needs are the ids of the mods of the same list that its descriptor names as dependencies.
	Needs []string `json:"needs"`

	// Lacks are the dependencies its descriptor names that are no mod of the list. One that is
	// disabled is in Needs.
	Lacks []game.Dependency `json:"lacks"`

	// OtherVersion is true for a mod that is made for another version of the game.
	OtherVersion bool `json:"otherVersion"`
}

// NewMod is a mod to make.
type NewMod struct {
	Name string `json:"name"`

	// Dir is the folder that the mod's own folder is made in, or "" for the game's mod folder.
	Dir      string `json:"dir"`
	Language string `json:"language"`

	// Folders are those of the game's ModFolders to make. The first localization file is made with
	// the localization folder.
	Folders      []string          `json:"folders"`
	Dependencies []game.Dependency `json:"dependencies"`

	// Description starts the mod's Workshop listing.
	Description string `json:"description"`
	Thumbnail   string `json:"thumbnail"` // a picture anywhere, which is copied into the mod
}

// The files of a mod's Workshop listing.
const (
	WorkshopFolder  = ".workshop"
	DescriptionFile = "description.bbcode"
)

// AddedMod is a mod to add to a workspace: the one in Folder, or New, which is made first.
type AddedMod struct {
	app.Mod
	New *NewMod `json:"new"`

	// Before is the id of the mod of the workspace that this one loads right before, or "" for a
	// place at the end.
	Before string `json:"before"`
}

// ModFolder is what making a new mod writes, or the error preventing it.
type ModFolder struct {
	Dir  string `json:"dir"` // the folder that Path is made in, also beside an Error
	Path string `json:"path"`

	// Launcher is the launcher's own file of the mod, or "" for a game without one.
	Launcher         string `json:"launcher"`
	SupportedVersion string `json:"supportedVersion"`

	// These files are below Path, and "" where the mod gets none.
	Localization string `json:"localization"`
	Description  string `json:"description"`
	Thumbnail    string `json:"thumbnail"`

	Error string `json:"error"`
}

// KnownMods are the mods on this computer, and the launcher's playsets of them.
type KnownMods struct {
	// Mods has each folder once, by the mods' names. One that a playset names is Broken where its
	// folder is missing.
	Mods []Mod `json:"mods"`

	// Dependencies are the folders of those Mods that others of them need, by the dependency's id.
	// Of a Workshop copy and a local mod of the same name it is the Workshop's.
	Dependencies map[string]string `json:"dependencies"`

	// Playsets name each folder as Mods has it. The ones that Launch writes are left out.
	Playsets      []game.Playset `json:"playsets"`
	PlaysetsError string         `json:"playsetsError"` // why they could not be read, or ""
}

// madeFiles are the folders and the launcher's files that one act has written to the disk.
type madeFiles struct {
	folders   []string
	launchers map[string][]byte // what each file held before, nil for one that is new
}

// addMods returns the records of mods that join existing, and makes those that are new. All that
// can be refused is refused before anything is made. After an error, takeBack undoes what is made.
func (m *madeFiles) addMods(
	documents string, row *game.Game, install app.Install, existing []app.Mod, mods []AddedMod,
) ([]app.Mod, error) {
	workshopRoots := row.ListWorkshopRoots()
	added := make([]app.Mod, len(mods))
	folders := make([]ModFolder, len(mods)) // of the mods that are new
	for position, mod := range mods {
		var err error
		if mod.New != nil {
			folders[position], err = verifyNewMod(documents, row, install, *mod.New)
			mod.Folder = folders[position].Path
		} else {
			err = verifyModFolder(documents, row, install, mod.Folder)
		}

		if err != nil {
			return nil, err
		}

		// Also where Dir differs: the launcher's file of a mod has that name.
		name := filepath.Base(mod.Folder)
		isNamesake := func(other ModFolder) bool {
			return other.Path != "" && filepath.Base(other.Path) == name
		}
		if mod.New != nil && slices.ContainsFunc(folders[:position], isNamesake) {
			return nil, fmt.Errorf("two new mods have the folder name %s", name)
		}

		isTaken := func(other app.Mod) bool {
			return files.FoldPath(other.Folder) == files.FoldPath(mod.Folder)
		}
		if slices.ContainsFunc(existing, isTaken) || slices.ContainsFunc(added[:position], isTaken) {
			return nil, fmt.Errorf("%s is already in the workspace", mod.Folder)
		}

		mod.ID = rand.Text()
		mod.External = mod.External || game.IsWorkshopFolder(workshopRoots, mod.Folder)
		added[position] = mod.Mod
	}

	for position, mod := range mods {
		if mod.New != nil {
			if err := m.createModFolder(row, folders[position], *mod.New); err != nil {
				return nil, err
			}
		}
	}

	pickColors(existing, added)

	return added, nil
}

// createModFolder makes a new mod in the folder that resolveModFolder gives it.
func (m *madeFiles) createModFolder(row *game.Game, folder ModFolder, mod NewMod) error {
	if err := m.makeFolder(folder.Path); err != nil {
		return err
	}

	for _, rel := range row.ModFolderPaths() {
		if slices.Contains(mod.Folders, rel) {
			if err := os.MkdirAll(files.Join(folder.Path, rel), 0o755); err != nil {
				return err
			}
		}
	}

	descriptor := game.Descriptor{
		Name:             mod.Name,
		Version:          "1.0",
		SupportedVersion: folder.SupportedVersion,
		Dependencies:     mod.Dependencies,
	}
	if folder.Thumbnail != "" {
		content, err := os.ReadFile(mod.Thumbnail)
		if err != nil {
			return err
		}

		descriptor.Thumbnail = files.Join(folder.Path, folder.Thumbnail)
		if err := files.WriteAtomic(descriptor.Thumbnail, content); err != nil {
			return err
		}
	}

	if err := game.WriteDescriptor(row, folder.Path, descriptor); err != nil {
		return err
	}

	if folder.Localization != "" {
		if err := createLocalization(files.Join(folder.Path, folder.Localization)); err != nil {
			return err
		}
	}

	if folder.Description != "" {
		text := files.Text{Text: mod.Description, Encoding: files.EncodingUTF8}
		if err := files.WriteText(files.Join(folder.Path, folder.Description), text); err != nil {
			return err
		}
	}

	if folder.Launcher == "" {
		return nil
	}

	return m.writeLauncher(row, folder)
}

func (m *madeFiles) writeLauncher(row *game.Game, folder ModFolder) error {
	before, err := os.ReadFile(folder.Launcher)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	if dir := filepath.Dir(folder.Launcher); !files.IsFolder(dir) {
		if err := m.makeFolder(dir); err != nil {
			return err
		}
	}

	if err := row.WriteLauncherDescriptor(folder.Launcher, folder.Path); err != nil {
		return err
	}

	m.launchers[folder.Launcher] = before

	return nil
}

// makeFolder makes dir with the folders above it that are missing. One that exists is an error.
func (m *madeFiles) makeFolder(dir string) error {
	if parent := filepath.Dir(dir); parent != dir && !files.IsFolder(parent) {
		if err := m.makeFolder(parent); err != nil {
			return err
		}
	}

	if err := os.Mkdir(dir, 0o755); err != nil {
		return err
	}

	m.folders = append(m.folders, dir)

	return nil
}

// takeBack leaves the disk as it was before m, and returns err, joined by what it could not undo.
func (m *madeFiles) takeBack(err error) error {
	for file, before := range m.launchers {
		if before == nil {
			err = errors.Join(err, os.Remove(file))
		} else {
			err = errors.Join(err, files.WriteAtomic(file, before))
		}
	}

	for _, folder := range slices.Backward(m.folders) {
		err = errors.Join(err, os.RemoveAll(folder))
	}

	return err
}

func findThumbnail(row *game.Game, dir, picture string) string {
	const thumbnailName = "thumbnail"

	folders := []string{row.ThumbnailFolder, ""}
	if row.ThumbnailFolder == "" {
		folders = []string{"", game.MetadataFolder}
	}

	var options []string
	for _, folder := range folders {
		for _, extension := range game.PictureExtensions {
			options = append(options, files.Join(dir, path.Join(folder, thumbnailName+extension)))
		}
	}

	for _, file := range append([]string{picture}, options...) {
		if _, err := os.Stat(file); file != "" && err == nil {
			return file
		}
	}

	return ""
}

// WriteDescriptor writes modID's descriptor and publishes an updated Workspace snapshot.
func (w *Workspace) WriteDescriptor(modID string, descriptor game.Descriptor) error {
	mod, err := LookupMod(w.Order, modID)
	if err != nil {
		return err
	}

	if err := game.WriteDescriptor(w.Game, mod.Folder, descriptor); err != nil {
		return err
	}

	w.state.mu.Lock()
	defer w.state.mu.Unlock()

	w.refreshModsLocked()

	return nil
}

// FindMod returns the mod matching dependency by descriptor id or name.
func FindMod(mods []Mod, dependency game.Dependency) (Mod, bool) {
	for _, mod := range mods {
		if mod.Descriptor.ID == dependency.ID || mod.Descriptor.Name == dependency.ID {
			return mod, true
		}
	}

	return Mod{}, false
}

// LookupMod returns the mod of the given id.
func LookupMod(mods []Mod, modID string) (Mod, error) {
	for _, mod := range mods {
		if mod.ID == modID {
			return mod, nil
		}
	}

	return Mod{}, fmt.Errorf("the mod %s is not in the open workspace", modID)
}

// ListDependencies returns the transitive workspace mod ids that modID depends on.
func (w *Workspace) ListDependencies(modID string) []string {
	var dependencies []string
	for pending := []string{modID}; len(pending) > 0; {
		mod, _ := LookupMod(w.Order, pending[0])
		pending = pending[1:]
		for _, id := range mod.Needs {
			if id != modID && !slices.Contains(dependencies, id) {
				dependencies = append(dependencies, id)
				pending = append(pending, id)
			}
		}
	}

	return dependencies
}

// ModIndex returns the index modID sees, which holds the game, the mod and its loaded dependencies,
// or the whole index for a file of no mod.
func (w *Workspace) ModIndex(modID string) *index.Index {
	if modID == "" || modID == game.OriginVanilla {
		return w.Index
	}

	seen := []string{modID}
	loaded := ListIDs(w.ListLoaded())
	for _, id := range w.ListDependencies(modID) {
		if slices.Contains(loaded, id) {
			seen = append(seen, id)
		}
	}

	return w.Index.Narrow(seen)
}

// DescribeMod returns a mod's display name (or the game's name for OriginVanilla).
func (w *Workspace) DescribeMod(modID string) string {
	mod, err := LookupMod(w.Order, modID)
	switch {
	case err == nil:
		return mod.Name()

	case modID == game.OriginVanilla:
		return w.Game.Name
	}

	return modID
}

// ResolveWorkshopID returns the Workshop item id from m's record or descriptor, or from the folder
// of Steam's copy.
func (m Mod) ResolveWorkshopID() string {
	folderID := ""
	if m.Workshop {
		folderID = filepath.Base(m.Folder)
	}

	return cmp.Or(m.WorkshopID, m.Descriptor.WorkshopID, folderID)
}

// Name returns the name in m's descriptor, or that of its folder.
func (m Mod) Name() string {
	return cmp.Or(m.Descriptor.Name, filepath.Base(m.Folder))
}

func (m Mod) withRecord(record app.Mod) Mod {
	m.Mod = record
	m.External = record.External || m.Workshop

	return m
}

// AddMods adds mods to a workspace's load order, each at its place, makes those that are new, and
// returns their records in the order given, each with a new id. After an error nothing is recorded,
// and the disk is as it was.
func (s *Service) AddMods(workspaceID string, mods []AddedMod) ([]app.Mod, error) {
	records, documents := s.Config.Config(), s.Config.Folders.Documents
	_, install, row, err := findRecords(records, workspaceID)
	if err != nil {
		return nil, err
	}

	var added []app.Mod
	made := madeFiles{launchers: map[string][]byte{}}
	err = s.UpdateRecord(workspaceID, func(workspace *app.Workspace) error {
		var err error
		added, err = made.addMods(documents, row, install, workspace.Mods, mods)
		if err != nil {
			return err
		}

		for position, record := range added {
			place := len(workspace.Mods)
			if before := mods[position].Before; before != "" {
				place = slices.IndexFunc(workspace.Mods, func(mod app.Mod) bool { return mod.ID == before })
			}

			if place < 0 {
				return fmt.Errorf("the workspace has no mod %s", mods[position].Before)
			}

			workspace.Mods = slices.Insert(workspace.Mods, place, record)
		}

		dropModFolders(workspace)
		for _, folder := range listPlainFolders(documents, *workspace, records.Workspaces) {
			if err := verifyModPaths(folder.Folder, added); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return nil, made.takeBack(err)
	}

	return added, nil
}

// ListMods returns the open workspace's mods in load order merged with their latest config records.
//
//wails:ignore
func (s *Service) ListMods() []Mod {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return nil
	}

	return s.ListModsOf(ws)
}

// ListModsOf is ListMods for a workspace that may no longer be the open one.
//
//wails:ignore
func (s *Service) ListModsOf(ws *Workspace) []Mod {
	record, _, _, _ := findRecords(s.Config.Config(), ws.ID)
	mods := make([]Mod, len(ws.Order))
	for position, mod := range ws.Order {
		recorded := slices.IndexFunc(record.Mods, func(other app.Mod) bool {
			return other.ID == mod.ID
		})
		if recorded >= 0 {
			mod = mod.withRecord(record.Mods[recorded])
		}

		mods[position] = mod
	}

	return mods
}

// colorSlots are the theme's colors for mods, in the order mods take them.
var colorSlots = []string{
	"o1", "o2", "o3", "o4", "o5", "o6", "o7", "o8",
	"o9", "o10", "o11", "o12", "o13", "o14", "o15", "o16",
}

// pickColors gives each added mod without a color a slot that no other mod has, while there is one.
func pickColors(existing, added []app.Mod) {
	colors := listColors(slices.Concat(existing, added))
	for position := range added {
		if added[position].Color == "" {
			added[position].Color = resolveSlot(colors)
			colors = append(colors, added[position].Color)
		}
	}
}

func listColors(mods []app.Mod) []string {
	var colors []string
	for _, mod := range mods {
		if mod.Color != "" {
			colors = append(colors, mod.Color)
		}
	}

	return colors
}

// resolveSlot returns a slot that is not among colors, while there is one.
func resolveSlot(colors []string) string {
	for _, slot := range colorSlots {
		if !slices.Contains(colors, slot) {
			return slot
		}
	}

	return colorSlots[len(colors)%len(colorSlots)]
}

// ResolveModFolder returns what CreateWorkspace and AddMods write for a new mod, or Dir alone where
// it has no name yet.
func (s *Service) ResolveModFolder(installID string, mod NewMod) (ModFolder, error) {
	install, row, err := findInstall(s.Config.Config(), installID)
	if err != nil {
		return ModFolder{}, err
	}

	folder, err := verifyNewMod(s.Config.Folders.Documents, row, install, mod)
	switch {
	case mod.Name == "":
		return ModFolder{Dir: folder.Dir}, nil

	case err != nil:
		return ModFolder{Dir: folder.Dir, Error: err.Error()}, nil
	}

	return folder, nil
}

func resolveLauncherDir(documents string, row *game.Game, install app.Install) string {
	return filepath.Join(row.FindUserDataFolder(documents, install.Path), game.LauncherModFolder)
}

// RemoveMod removes modID from workspaceID without deleting its folder on disk.
func (s *Service) RemoveMod(workspaceID, modID string) error {
	return s.UpdateRecord(workspaceID, func(workspace *app.Workspace) error {
		workspace.Mods = slices.DeleteFunc(workspace.Mods, func(mod app.Mod) bool {
			return mod.ID == modID
		})

		return nil
	})
}

// ReorderMods updates workspaceID's load order when modIDs names every mod exactly once.
func (s *Service) ReorderMods(workspaceID string, modIDs []string) error {
	return s.UpdateRecord(workspaceID, func(workspace *app.Workspace) error {
		ordered, err := reorderMods(workspace.Mods, modIDs, func(mod app.Mod) string { return mod.ID })
		if err == nil {
			workspace.Mods = ordered
		}

		return err
	})
}

func reorderMods[T any](mods []T, modIDs []string, id func(mod T) string) ([]T, error) {
	remaining := slices.Clone(mods)
	var ordered []T
	for _, modID := range modIDs {
		position := slices.IndexFunc(remaining, func(mod T) bool { return id(mod) == modID })
		if position < 0 {
			return nil, fmt.Errorf("the mod %s is not in the workspace or is named twice", modID)
		}

		ordered = append(ordered, remaining[position])
		remaining = slices.Delete(remaining, position, position+1)
	}

	if len(remaining) > 0 {
		return nil, fmt.Errorf("the order leaves out %d of the workspace's mods", len(remaining))
	}

	return ordered, nil
}

// SuggestOrder returns the ids of the open workspace's mods with each mod after those it depends
// on. Two mods that depend on each other stay as they are, and so does a disabled one.
func (s *Service) SuggestOrder() []string {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return nil
	}

	var order []string
	var place func(mod Mod)
	place = func(mod Mod) {
		if slices.Contains(order, mod.ID) {
			return
		}

		dependencies := ws.ListDependencies(mod.ID)
		for _, other := range ws.Order {
			if !mod.Disabled && !other.Disabled && slices.Contains(dependencies, other.ID) &&
				!slices.Contains(ws.ListDependencies(other.ID), mod.ID) {
				place(other)
			}
		}

		order = append(order, mod.ID)
	}
	for _, mod := range ws.Order {
		place(mod)
	}

	return order
}

// ResetColors resets each mod's origin color slot to its load-order position and clears GameColor.
func (s *Service) ResetColors(workspaceID string) error {
	return s.UpdateRecord(workspaceID, func(workspace *app.Workspace) error {
		workspace.GameColor = ""
		for position := range workspace.Mods {
			workspace.Mods[position].Color = colorSlots[position%len(colorSlots)]
		}

		return nil
	})
}

// ListKnownMods returns Steam's copies, the mods that the launcher knows for installID's game, and
// those in dirs, the folders that the user picked. A folder of dirs that is no mod's is an error.
func (s *Service) ListKnownMods(installID string, dirs []string) (KnownMods, error) {
	install, row, err := findInstall(s.Config.Config(), installID)
	if err != nil {
		return KnownMods{}, err
	}

	documents := s.Config.Folders.Documents
	for _, dir := range dirs {
		if err := verifyModFolder(documents, row, install, dir); err != nil {
			return KnownMods{}, err
		}
	}

	var records []app.Mod
	spellings := map[string]string{}
	add := func(folders []string) {
		for position, folder := range folders {
			key := files.FoldPath(folder)
			if _, ok := spellings[key]; !ok {
				spellings[key] = folder
				records = append(records, app.Mod{Folder: folder})
			}

			folders[position] = spellings[key]
		}
	}

	userFolder := row.FindUserDataFolder(documents, install.Path)
	add(row.ListWorkshopFolders())
	add(row.ListModFolders(userFolder))

	var known KnownMods
	if known.Playsets, err = row.ReadPlaysets(userFolder); err != nil {
		known.PlaysetsError = err.Error()
	}

	known.Playsets = slices.DeleteFunc(known.Playsets, func(playset game.Playset) bool {
		return strings.HasPrefix(playset.Name, ownPlayset)
	})

	for _, playset := range known.Playsets {
		add(playset.Folders)
		add(playset.OffFolders)
	}

	add(dirs)

	known.Mods = readMods(row, readInstall(documents, row, install).Version, records)
	known.Dependencies = map[string]string{}
	for _, mod := range known.Mods {
		for _, dependency := range mod.Descriptor.Dependencies {
			if needed, ok := FindMod(known.Mods, dependency); ok {
				known.Dependencies[dependency.ID] = needed.Folder
			}
		}
	}

	slices.SortFunc(known.Mods, func(mod, other Mod) int {
		return cmp.Compare(strings.ToLower(mod.Name()), strings.ToLower(other.Name()))
	})

	return known, nil
}

// SetExternal toggles whether modID is treated as an external read-only mod.
func (s *Service) SetExternal(workspaceID, modID string, external bool) error {
	_, _, row, err := findRecords(s.Config.Config(), workspaceID)
	if err != nil {
		return err
	}

	return s.UpdateRecord(workspaceID, func(workspace *app.Workspace) error {
		position := slices.IndexFunc(workspace.Mods, func(mod app.Mod) bool { return mod.ID == modID })
		switch {
		case position < 0:
			return fmt.Errorf("the workspace has no mod %s", modID)

		case game.IsWorkshopFolder(row.ListWorkshopRoots(), workspace.Mods[position].Folder):
			return errors.New("a Workshop copy is always an external mod")
		}

		workspace.Mods[position].External = external

		return nil
	})
}

// UpdateMod replaces mod's record in workspaceID.
func (s *Service) UpdateMod(workspaceID string, mod app.Mod) error {
	return s.UpdateRecord(workspaceID, func(workspace *app.Workspace) error {
		position := slices.IndexFunc(workspace.Mods, func(other app.Mod) bool {
			return other.ID == mod.ID
		})
		if position >= 0 {
			workspace.Mods[position] = mod
		}

		return nil
	})
}

// FindLocalizationFile returns the default localization file path for a mod in language.
func FindLocalizationFile(row *game.Game, folder, name, language string) (string, bool) {
	language = cmp.Or(language, loc.BaseLanguage)
	rel, ok := findLocalizationFolder(row)
	if !ok {
		return "", false
	}

	fileName := loc.ToLanguageFile(files.ToSlug(name), language)

	return files.Join(folder, path.Join(rel, language, fileName)), true
}

func createLocalization(file string) error {
	language := loc.FindSuffixLanguage(file)
	if language == "" {
		return fmt.Errorf("%s does not end in a language, such as _l_%s.yml",
			filepath.Base(file), loc.BaseLanguage)
	}

	return files.WriteText(file, files.Text{
		Text:     loc.Encode(language, nil),
		Encoding: files.EncodingUTF8BOM,
	})
}

func findLocalizationFolder(row *game.Game) (string, bool) {
	for _, rel := range row.ModFolderPaths() {
		if path.Base(rel) == lang.LocalizationDatabase {
			return rel, true
		}
	}

	return "", false
}

// ToSupportedVersion converts a game version such as 1.20.1.2 into a wildcard mask 1.20.*.
func ToSupportedVersion(version string) string {
	release := game.ResolveRelease(version)
	if release == "" {
		return ""
	}

	return release + ".*"
}

// resolveModFolder decides what a new mod's making writes, for a game of the given version whose
// launcher keeps its mods in launcherDir. It returns Dir with an error too.
func resolveModFolder(
	row *game.Game, launcherDir, version string, mod NewMod,
) (ModFolder, error) {
	folder := ModFolder{Dir: cmp.Or(mod.Dir, launcherDir)}
	if row.FixedModFolder {
		folder.Dir = launcherDir
	}

	slug := files.ToSlug(mod.Name)
	if slug == "" {
		return folder, errors.New("use a letter A to Z or a digit in the name; the mod's folder is named from it")
	}

	folder.Path = filepath.Join(folder.Dir, slug)
	if _, err := os.Stat(folder.Path); err == nil {
		return folder, fmt.Errorf("%s exists already; pick another name", folder.Path)
	}

	if row.LauncherDescriptor {
		folder.Launcher = row.ResolveLauncherDescriptor(launcherDir, folder.Path)
	}

	if rel, ok := findLocalizationFolder(row); ok && slices.Contains(mod.Folders, rel) {
		localization, _ := FindLocalizationFile(row, "", mod.Name, mod.Language)
		folder.Localization = filepath.ToSlash(localization)
	}

	if mod.Description != "" {
		folder.Description = path.Join(WorkshopFolder, DescriptionFile)
	}

	if mod.Thumbnail != "" {
		folder.Thumbnail = path.Join(row.ThumbnailFolder, filepath.Base(mod.Thumbnail))
	}

	folder.SupportedVersion = ToSupportedVersion(version)

	return folder, nil
}

// verifyNewMod returns what making a mod for install writes, or why it cannot be made.
func verifyNewMod(
	documents string, row *game.Game, install app.Install, mod NewMod,
) (ModFolder, error) {
	launcherDir := resolveLauncherDir(documents, row, install)
	version := readInstall(documents, row, install).Version
	folder, err := resolveModFolder(row, launcherDir, version, mod)
	if err != nil {
		return folder, err
	}

	return folder, verifyOutsideGame(documents, row, install, folder.Dir)
}

func verifyModFolder(documents string, row *game.Game, install app.Install, dir string) error {
	if !files.IsFolder(dir) {
		return fmt.Errorf("%s is not a folder", dir)
	}

	if err := verifyOutsideGame(documents, row, install, dir); err != nil {
		return err
	}

	if !files.IsFile(files.Join(dir, row.Descriptor)) {
		return fmt.Errorf("%s has no %s, so it is not a mod's folder", dir, row.Descriptor)
	}

	return nil
}

func verifyOutsideGame(documents string, row *game.Game, install app.Install, dir string) error {
	if files.IsWithin(install.Path, dir) {
		return fmt.Errorf("%s is the game's own folder; a mod is a folder of its own, such as one in %s",
			dir, resolveLauncherDir(documents, row, install))
	}

	return nil
}
