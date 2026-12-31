package workspace

import (
	"cmp"
	"crypto/rand"
	"errors"
	"fmt"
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

	// UpdatedAt is when its author published this Workshop copy, and zero for any other mod.
	UpdatedAt time.Time `json:"updatedAt"`

	// Needs are the ids of the mods of the same list that its descriptor names as dependencies.
	Needs []string `json:"needs"`

	// Lacks are the dependencies its descriptor names that are no mod of the list.
	Lacks []game.Dependency `json:"lacks"`

	// OtherVersion is true for a mod that is made for another version of the game.
	OtherVersion bool `json:"otherVersion"`
}

// ModFolder is the folder a new mod would be created in, or the error preventing it.
type ModFolder struct {
	Path  string `json:"path"`
	Error string `json:"error"`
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
	mod, err := findMod(w.Order, modID)
	if err != nil {
		return err
	}

	if err := game.WriteDescriptor(w.Game, mod.Folder, descriptor); err != nil {
		return err
	}

	w.state.mu.Lock()
	defer w.state.mu.Unlock()

	w.refreshModsLocked(nil)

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

func findMod(mods []Mod, modID string) (Mod, error) {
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
		mod, _ := findMod(w.Order, pending[0])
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

// ModIndex returns the index modID sees, which holds the game, the mod and its dependencies, or the
// whole index for a file of no mod.
func (w *Workspace) ModIndex(modID string) *index.Index {
	if modID == "" || modID == game.OriginVanilla {
		return w.Index
	}

	return w.Index.Narrow(append([]string{modID}, w.ListDependencies(modID)...))
}

// DescribeMod returns a mod's display name (or the game's name for OriginVanilla).
func (w *Workspace) DescribeMod(modID string) string {
	mod, err := findMod(w.Order, modID)
	switch {
	case err == nil:
		return cmp.Or(mod.Descriptor.Name, filepath.Base(mod.Folder))

	case modID == game.OriginVanilla:
		return w.Game.Name
	}

	return modID
}

// ResolveWorkshopID returns the Workshop item id from m's record or descriptor.
func (m Mod) ResolveWorkshopID() string {
	return cmp.Or(m.WorkshopID, m.Descriptor.WorkshopID)
}

func (m Mod) withRecord(record app.Mod) Mod {
	m.Mod = record
	m.External = record.External || m.Workshop

	return m
}

// AddMod adds a mod folder to a workspace and assigns it an origin color slot.
func (s *Service) AddMod(workspaceID, dir string, external bool) (Mod, error) {
	_, install, row, err := findRecords(s.Config.Config(), workspaceID)
	if err != nil {
		return Mod{}, err
	}

	if err = verifyModFolder(row, install, dir); err != nil {
		return Mod{}, err
	}

	record := app.Mod{ID: rand.Text(), Folder: dir, External: external}
	err = s.UpdateRecord(workspaceID, func(workspace *app.Workspace) error {
		alreadyIn := slices.ContainsFunc(workspace.Mods, func(mod app.Mod) bool {
			return files.FoldPath(mod.Folder) == files.FoldPath(dir)
		})
		if alreadyIn {
			return fmt.Errorf("%s is a mod of the workspace already", dir)
		}

		record.Color = resolveSlot(workspace.Mods)
		workspace.Mods = append(workspace.Mods, record)

		return nil
	})
	if err != nil {
		return Mod{}, err
	}

	return readMods(row, resolveVersion(row, install), []app.Mod{record})[0], nil
}

// ListMods returns the open workspace's mods in load order merged with their latest config records.
//
//wails:ignore
func (s *Service) ListMods() []Mod {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return nil
	}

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

func resolveSlot(mods []app.Mod) string {
	for _, slot := range colorSlots {
		if !slices.ContainsFunc(mods, func(mod app.Mod) bool { return mod.Color == slot }) {
			return slot
		}
	}

	return colorSlots[len(mods)%len(colorSlots)]
}

// CreateMod creates a new mod skeleton with an initial localization file and adds it to
// workspaceID.
func (s *Service) CreateMod(workspaceID, dir, name, language string) (Mod, error) {
	_, install, row, err := findRecords(s.Config.Config(), workspaceID)
	if err != nil {
		return Mod{}, err
	}

	holder := resolveModHolder(row, install, dir)
	launcherDir := resolveModHolder(row, install, "")
	folder, err := createModFolder(row, holder, launcherDir, name, resolveVersion(row, install))
	if err != nil {
		return Mod{}, err
	}

	if file, ok := FindLocalizationFile(row, folder, name, language); ok {
		if err := createLocalization(file); err != nil {
			return Mod{}, err
		}
	}

	return s.AddMod(workspaceID, folder, false)
}

// ResolveModFolder returns the folder CreateMod would create for name, or the error preventing it.
func (s *Service) ResolveModFolder(installID, dir, name string) (ModFolder, error) {
	install, row, err := findInstall(s.Config.Config(), installID)
	if err != nil {
		return ModFolder{}, err
	}

	parent := resolveModHolder(row, install, dir)
	if name == "" {
		return ModFolder{Path: parent}, nil
	}

	folder, err := resolveModFolder(parent, name)
	if err != nil {
		return ModFolder{Error: err.Error()}, nil
	}

	return ModFolder{Path: folder}, nil
}

func resolveModHolder(row *game.Game, install app.Install, dir string) string {
	if row.FixedModFolder {
		dir = ""
	}

	return cmp.Or(dir, filepath.Join(row.FindUserDataFolder(install.Path), game.LauncherModFolder))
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
// on. Two mods that depend on each other stay as they are.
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
			if slices.Contains(dependencies, other.ID) &&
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

// ListWorkshopMods lists the Steam Workshop mods downloaded locally for installID's game.
func (s *Service) ListWorkshopMods(installID string) ([]Mod, error) {
	install, row, err := findInstall(s.Config.Config(), installID)
	if err != nil {
		return nil, err
	}

	var records []app.Mod
	for _, dir := range row.ListWorkshopFolders() {
		records = append(records, app.Mod{Folder: dir})
	}

	mods := readMods(row, resolveVersion(row, install), records)
	slices.SortFunc(mods, func(mod, other Mod) int {
		return cmp.Compare(
			strings.ToLower(mod.Descriptor.Name),
			strings.ToLower(other.Descriptor.Name),
		)
	})

	return mods, nil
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
			return errors.New("steam's copy of a Workshop mod is always an external mod")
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

func createModFolder(row *game.Game, dir, launcherDir, name, version string) (string, error) {
	folder, err := resolveModFolder(dir, name)
	if err != nil {
		return "", err
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}

	if err := os.Mkdir(folder, 0o755); err != nil {
		return "", err
	}

	for _, rel := range row.ModFolderPaths() {
		if err := os.MkdirAll(files.Join(folder, rel), 0o755); err != nil {
			return "", err
		}
	}

	descriptor := game.Descriptor{
		Name:             name,
		Version:          "1.0",
		SupportedVersion: ToSupportedVersion(version),
	}
	if err := game.WriteDescriptor(row, folder, descriptor); err != nil {
		return "", err
	}

	if row.LauncherDescriptor {
		_, err = row.WriteLauncherDescriptor(launcherDir, folder)
	}

	return folder, err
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

func resolveModFolder(dir, name string) (string, error) {
	slug := files.ToSlug(name)
	if slug == "" {
		return "", errors.New("use a letter A to Z or a digit in the name; the mod's folder is named from it")
	}

	folder := filepath.Join(dir, slug)
	if _, err := os.Stat(folder); err == nil {
		return "", fmt.Errorf("%s exists already; pick another name", folder)
	}

	return folder, nil
}

func verifyModFolder(row *game.Game, install app.Install, dir string) error {
	switch {
	case !files.IsFolder(dir):
		return fmt.Errorf("%s is not a folder", dir)

	case files.IsWithin(install.Path, dir):
		return fmt.Errorf("%s is the game's own folder; a mod is a folder of its own, such as one in %s",
			dir, resolveModHolder(row, install, ""))

	case !files.IsFile(files.Join(dir, row.Descriptor)):
		return fmt.Errorf("%s has no %s, so it is not a mod's folder", dir, row.Descriptor)
	}

	return nil
}
