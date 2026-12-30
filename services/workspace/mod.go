package workspace

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/lang"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/services/app"
)

// Descriptor is a mod's own description, read from its game's descriptor file.
type Descriptor struct {
	Path             string       `json:"path"`
	ID               string       `json:"id"`
	Name             string       `json:"name"`
	Version          string       `json:"version"`
	SupportedVersion string       `json:"supportedVersion"`
	Tags             []string     `json:"tags"`
	ReplacePaths     []string     `json:"replacePaths"`
	Thumbnail        string       `json:"thumbnail"`
	WorkshopID       string       `json:"workshopId"`
	Dependencies     []Dependency `json:"dependencies"`
}

// Dependency is one mod a descriptor says its mod needs.
type Dependency struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Mod is one mod of a workspace, paired with its descriptor and status.
type Mod struct {
	app.Mod
	Descriptor Descriptor `json:"descriptor"`
	Broken     bool       `json:"broken"`
	Thumbnail  string     `json:"thumbnail"`
	Workshop   bool       `json:"workshop"`
	Start      string     `json:"start"`
	Judged     bool       `json:"judged"`
}

// ModFolder is the folder a new mod would be created in, or the error preventing it.
type ModFolder struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

var scriptKeys = []string{
	"name", "version", "supported_version", "picture", "remote_file_id", "replace_path", "tags",
}

// ReadDescriptor reads the descriptor of the mod in dir.
func ReadDescriptor(row *game.Game, dir string) (Descriptor, error) {
	file := resolveDescriptor(row, dir)
	text, err := files.ReadText(file)
	if err != nil {
		return Descriptor{}, err
	}

	descriptor, err := ParseDescriptor(file, text.Text)
	if err != nil {
		return Descriptor{}, err
	}

	descriptor.Path = file
	if descriptor.Thumbnail != "" {
		descriptor.Thumbnail = files.Join(dir, path.Join(row.ThumbnailFolder, descriptor.Thumbnail))
	}

	return descriptor, nil
}

// ParseDescriptor parses a descriptor's text, as JSON for a .json file name and script otherwise.
func ParseDescriptor(file, text string) (Descriptor, error) {
	if isMetadata(file) {
		return decodeDescriptorMetadata(text)
	}

	return parseDescriptorScript(text), nil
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

// WriteDescriptor writes a mod's descriptor in its game's format, preserving unmodeled fields.
func WriteDescriptor(row *game.Game, dir string, descriptor Descriptor) error {
	file := resolveDescriptor(row, dir)
	existing, err := files.ReadOptionalText(file)
	if err != nil {
		return err
	}

	existing.Encoding = cmp.Or(existing.Encoding, files.EncodingUTF8)
	if descriptor.Thumbnail != "" {
		rel, ok := files.ToRelativePath(dir, descriptor.Thumbnail)
		if !ok {
			return fmt.Errorf("the thumbnail %s is outside the mod's folder", descriptor.Thumbnail)
		}

		descriptor.Thumbnail = strings.TrimPrefix(rel, path.Join(row.ThumbnailFolder, "")+"/")
	}

	if existing.Text, err = EncodeDescriptor(file, existing.Text, descriptor); err != nil {
		return err
	}

	return files.WriteText(file, existing)
}

// EncodeDescriptor encodes descriptor into its game's format, keeping unmodeled fields from
// existing.
func EncodeDescriptor(file, existing string, descriptor Descriptor) (string, error) {
	if isMetadata(file) {
		return encodeDescriptorMetadata(existing, descriptor)
	}

	return encodeDescriptorScript(existing, descriptor), nil
}

// WriteDescriptor writes modID's descriptor and publishes an updated Workspace snapshot.
func (w *Workspace) WriteDescriptor(modID string, descriptor Descriptor) error {
	mod, ok := findMod(w.Order, modID)
	if !ok {
		return fmt.Errorf("the mod %s is not in the open workspace", modID)
	}

	if err := WriteDescriptor(w.Game, mod.Folder, descriptor); err != nil {
		return err
	}

	w.state.mu.Lock()
	defer w.state.mu.Unlock()

	w.refreshModLocked(mod.Mod)

	return nil
}

// FindMod returns the mod matching dependency by descriptor id or name.
func FindMod(mods []Mod, dependency Dependency) (Mod, bool) {
	for _, mod := range mods {
		if mod.Descriptor.ID == dependency.ID || mod.Descriptor.Name == dependency.ID {
			return mod, true
		}
	}

	return Mod{}, false
}

func findMod(mods []Mod, modID string) (Mod, bool) {
	for _, mod := range mods {
		if mod.ID == modID {
			return mod, true
		}
	}

	return Mod{}, false
}

// ListDependencies returns the transitive workspace mod ids that modID depends on.
func (w *Workspace) ListDependencies(modID string) []string {
	var dependencies []string
	for pending := []string{modID}; len(pending) > 0; {
		mod, _ := findMod(w.Order, pending[0])
		pending = pending[1:]
		for _, dependency := range mod.Descriptor.Dependencies {
			other, ok := FindMod(w.Order, dependency)
			if ok && other.ID != modID && !slices.Contains(dependencies, other.ID) {
				dependencies = append(dependencies, other.ID)
				pending = append(pending, other.ID)
			}
		}
	}

	return dependencies
}

// DescribeMod returns a mod's display name (or the game's name for OriginVanilla).
func (w *Workspace) DescribeMod(modID string) string {
	mod, ok := findMod(w.Order, modID)
	switch {
	case ok:
		return cmp.Or(mod.Descriptor.Name, filepath.Base(mod.Folder))

	case modID == files.OriginVanilla:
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

	return readMod(row, row.ListWorkshopRoots(), record), nil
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

const slotCount = 16

func resolveSlot(mods []app.Mod) string {
	for position := range slotCount {
		slot := makeSlot(position)
		if !slices.ContainsFunc(mods, func(mod app.Mod) bool { return mod.Color == slot }) {
			return slot
		}
	}

	return makeSlot(len(mods))
}

func makeSlot(position int) string {
	return fmt.Sprintf("o%d", position%slotCount+1)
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

// ResetColors resets each mod's origin color slot to its load-order position and clears GameColor.
func (s *Service) ResetColors(workspaceID string) error {
	return s.UpdateRecord(workspaceID, func(workspace *app.Workspace) error {
		workspace.GameColor = ""
		for position := range workspace.Mods {
			workspace.Mods[position].Color = makeSlot(position)
		}

		return nil
	})
}

// ListWorkshopMods lists the Steam Workshop mods downloaded locally for installID's game.
func (s *Service) ListWorkshopMods(installID string) ([]Mod, error) {
	_, row, err := findInstall(s.Config.Config(), installID)
	if err != nil {
		return nil, err
	}

	dirs, roots := row.ListWorkshopFolders(), row.ListWorkshopRoots()
	mods := make([]Mod, len(dirs))
	for position, dir := range dirs {
		mods[position] = readMod(row, roots, app.Mod{Folder: dir})
	}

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

	descriptor := Descriptor{
		Name:             name,
		Version:          "1.0",
		SupportedVersion: ToSupportedVersion(version),
	}
	if err := WriteDescriptor(row, folder, descriptor); err != nil {
		return "", err
	}

	if !row.LauncherDescriptor {
		return folder, nil
	}

	launcher := encodeDescriptorScript("", descriptor) + `path="` + filepath.ToSlash(folder) + "\"\n"
	launcherPath := filepath.Join(launcherDir, files.ToSlug(name)+".mod")

	return folder, files.WriteText(launcherPath, files.Text{
		Text:     launcher,
		Encoding: files.EncodingUTF8,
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

// CreateLocalization writes an empty localization file with only its language header.
func (s *Service) CreateLocalization(path string) error {
	if _, err := s.FindWritable(path); err != nil {
		return err
	}

	return createLocalization(path)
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

func resolveDescriptor(row *game.Game, dir string) string {
	return files.Join(dir, row.Descriptor)
}

func isMetadata(file string) bool {
	return path.Ext(file) == ".json"
}

// FindDescriptorKey locates a descriptor key around offset and returns its description from
// facts.
func FindDescriptorKey(row *game.Game, text string, offset int) (jomini.Span, string, bool) {
	if row == nil || len(row.DescriptorKeys) == 0 {
		return jomini.Span{}, "", false
	}

	isKeyByte := func(char byte) bool { return char == '_' || (char >= 'a' && char <= 'z') }
	clamped := min(max(offset, 0), len(text))
	span := jomini.Span{Start: clamped, End: clamped}
	for span.Start > 0 && isKeyByte(text[span.Start-1]) {
		span.Start--
	}

	for span.End < len(text) && isKeyByte(text[span.End]) {
		span.End++
	}

	description, ok := row.DescriptorKeys[text[span.Start:span.End]]

	return span, description, ok
}

func parseDescriptorScript(text string) Descriptor {
	tree := jomini.Parse(text)
	var descriptor Descriptor
	for statement := range tree.Children(0) {
		current := tree.Statements[statement]
		value := tree.Unquoted(current.Value)
		switch tree.Text(current.Key) {
		case "name":
			descriptor.Name = value

		case "version":
			descriptor.Version = value

		case "supported_version":
			descriptor.SupportedVersion = value

		case "picture":
			descriptor.Thumbnail = value

		case "remote_file_id":
			descriptor.WorkshopID = value

		case "replace_path":
			descriptor.ReplacePaths = append(descriptor.ReplacePaths, value)

		case "tags":
			descriptor.Tags = append(descriptor.Tags, listBlockValues(tree, statement)...)

		case "dependencies":
			for _, dependency := range listBlockValues(tree, statement) {
				descriptor.Dependencies = append(descriptor.Dependencies, Dependency{ID: dependency})
			}
		}
	}

	return descriptor
}

func listBlockValues(tree *jomini.Tree, statement int32) []string {
	var values []string
	for child := range tree.Children(statement) {
		values = append(values, tree.Unquoted(tree.Statements[child].Value))
	}

	return values
}

func decodeDescriptorMetadata(text string) (Descriptor, error) {
	var metadata struct {
		ID               string   `json:"id"`
		Name             string   `json:"name"`
		Version          string   `json:"version"`
		SupportedVersion string   `json:"supported_game_version"`
		Tags             []string `json:"tags"`
		Picture          string   `json:"picture"`
		Relationships    []struct {
			Kind     string `json:"rel_type"`
			ID       string `json:"id"`
			Resource string `json:"resource_type"`
			Title    string `json:"display_name"`
		} `json:"relationships"`
		GameCustomData struct {
			ReplacePaths []string `json:"replace_paths"`
		} `json:"game_custom_data"`
	}
	if err := json.Unmarshal([]byte(text), &metadata); err != nil {
		return Descriptor{}, err
	}

	descriptor := Descriptor{
		ID:               metadata.ID,
		Name:             metadata.Name,
		Version:          metadata.Version,
		SupportedVersion: metadata.SupportedVersion,
		Tags:             metadata.Tags,
		ReplacePaths:     metadata.GameCustomData.ReplacePaths,
		Thumbnail:        metadata.Picture,
	}
	for _, relationship := range metadata.Relationships {
		if relationship.Kind == "dependency" && relationship.Resource == "mod" {
			descriptor.Dependencies = append(descriptor.Dependencies, Dependency{
				ID:    relationship.ID,
				Title: relationship.Title,
			})
		}
	}

	return descriptor, nil
}

func encodeDescriptorScript(existing string, descriptor Descriptor) string {
	var text strings.Builder
	write := func(key, value string) {
		if value != "" {
			fmt.Fprintf(&text, "%s=\"%s\"\n", key, value)
		}
	}

	write("name", descriptor.Name)
	write("version", descriptor.Version)
	write("supported_version", descriptor.SupportedVersion)
	write("picture", descriptor.Thumbnail)
	write("remote_file_id", descriptor.WorkshopID)
	for _, replaced := range descriptor.ReplacePaths {
		write("replace_path", replaced)
	}

	if len(descriptor.Tags) > 0 {
		text.WriteString("tags={\n")
		for _, tag := range descriptor.Tags {
			fmt.Fprintf(&text, "\t\"%s\"\n", tag)
		}

		text.WriteString("}\n")
	}

	tree := jomini.Parse(existing)
	for statement := range tree.Children(0) {
		current := tree.Statements[statement]
		if !slices.Contains(scriptKeys, tree.Text(current.Key)) {
			fmt.Fprintln(&text, tree.Text(current.Span))
		}
	}

	return text.String()
}

func encodeDescriptorMetadata(existing string, descriptor Descriptor) (string, error) {
	fields := map[string]any{}
	if strings.TrimSpace(existing) != "" {
		decoder := json.NewDecoder(strings.NewReader(existing))
		decoder.UseNumber()
		if err := decoder.Decode(&fields); err != nil {
			return "", err
		}
	}

	custom, _ := fields["game_custom_data"].(map[string]any)
	if custom == nil {
		custom = map[string]any{}
	}

	custom["replace_paths"] = append([]string{}, descriptor.ReplacePaths...)
	fields["game_custom_data"] = custom
	fields["name"] = descriptor.Name
	fields["version"] = descriptor.Version
	fields["supported_game_version"] = descriptor.SupportedVersion
	fields["tags"] = append([]string{}, descriptor.Tags...)

	if descriptor.Thumbnail != "" {
		fields["picture"] = descriptor.Thumbnail
	} else {
		delete(fields, "picture")
	}

	var text strings.Builder
	encoder := json.NewEncoder(&text)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "\t")
	err := encoder.Encode(fields)

	return text.String(), err
}
