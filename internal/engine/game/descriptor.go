package game

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/files"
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

// DLCDescriptor holds the fields read from a DLC folder's .dlc or .dlc.json file.
type DLCDescriptor struct {
	SteamID         string
	Name            string
	LocalizableName string
}

const (
	dlcScript = ".dlc"
	dlcJSON   = ".dlc.json"
)

// The names that a mod's dependencies have in a descriptor.
const (
	dependenciesKey  = "dependencies"
	relationshipsKey = "relationships"
	dependencyKind   = "dependency"
	modResource      = "mod"
)

var scriptKeys = []string{
	"name", "version", "supported_version", "picture", "remote_file_id", "replace_path", "tags",
}

// ReadDescriptor reads the descriptor of the mod in dir.
func ReadDescriptor(row *Game, dir string) (Descriptor, error) {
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

// WriteDescriptor writes a mod's descriptor in its game's format, preserving unmodeled fields. The
// dependencies are written only where the file on the disk names none.
func WriteDescriptor(row *Game, dir string, descriptor Descriptor) error {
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

	template := existing.Text
	if strings.TrimSpace(template) == "" {
		template = row.NewDescriptor
	}

	if existing.Text, err = EncodeDescriptor(file, template, descriptor); err != nil {
		return err
	}

	return files.WriteText(file, existing)
}

// EncodeDescriptor encodes descriptor into its game's format, keeping unmodeled fields from
// existing, and its dependencies where it names any.
func EncodeDescriptor(file, existing string, descriptor Descriptor) (string, error) {
	if isMetadata(file) {
		return encodeDescriptorMetadata(existing, descriptor)
	}

	return encodeDescriptorScript(existing, descriptor), nil
}

// FindDescriptorKey locates a descriptor key around offset and returns its description from
// facts.
func FindDescriptorKey(row *Game, text string, offset int) (jomini.Span, string, bool) {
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

// ReadDLCDescriptor reads the .dlc or .dlc.json descriptor inside dir. It returns false when dir
// holds no descriptor with a positive numeric Steam app id.
func ReadDLCDescriptor(dir string) (DLCDescriptor, bool, error) {
	children, err := os.ReadDir(dir)
	if err != nil {
		return DLCDescriptor{}, false, err
	}

	// A DLC folder with both descriptors is read from its script file first.
	for _, ending := range []string{dlcScript, dlcJSON} {
		pos := slices.IndexFunc(children, func(child os.DirEntry) bool {
			return strings.HasSuffix(child.Name(), ending)
		})
		if pos < 0 {
			continue
		}

		text, err := files.ReadText(filepath.Join(dir, children[pos].Name()))
		if err != nil {
			return DLCDescriptor{}, false, err
		}

		var desc DLCDescriptor
		if ending == dlcScript {
			tree := jomini.Parse(text.Text)
			desc.SteamID, _ = tree.FindChildValue(0, "steam_id")
			desc.Name, _ = tree.FindChildValue(0, "name")
		} else if desc, err = decodeDLCJSON(text.Text); err != nil {
			return DLCDescriptor{}, false, err
		}

		id, err := strconv.ParseUint(desc.SteamID, 10, 64)
		if err != nil || id == 0 {
			return DLCDescriptor{}, false, nil
		}

		desc.SteamID = strconv.FormatUint(id, 10)

		return desc, true, nil
	}

	return DLCDescriptor{}, false, nil
}

func decodeDLCJSON(text string) (DLCDescriptor, error) {
	var descriptor struct {
		Name            string      `json:"name"`
		LocalizableName string      `json:"localizable_name"`
		SteamID         json.Number `json:"steam_id"`
	}
	if err := json.Unmarshal([]byte(text), &descriptor); err != nil {
		return DLCDescriptor{}, err
	}

	return DLCDescriptor{
		SteamID:         descriptor.SteamID.String(),
		Name:            descriptor.Name,
		LocalizableName: descriptor.LocalizableName,
	}, nil
}

func resolveDescriptor(row *Game, dir string) string {
	return files.Join(dir, row.Descriptor)
}

func isMetadata(file string) bool {
	return path.Ext(file) == ".json"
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

		case dependenciesKey:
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
		if relationship.Kind == dependencyKind && relationship.Resource == modResource {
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

	writeBlock := func(key string, values []string) {
		if len(values) > 0 {
			fmt.Fprintf(&text, "%s={\n\t\"%s\"\n}\n", key, strings.Join(values, "\"\n\t\""))
		}
	}
	writeBlock("tags", descriptor.Tags)

	tree := jomini.Parse(existing)
	if _, ok := tree.FindChild(0, dependenciesKey); !ok {
		names := make([]string, len(descriptor.Dependencies))
		for pos, dependency := range descriptor.Dependencies {
			names[pos] = dependency.ID
		}

		writeBlock(dependenciesKey, names)
	}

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
		var err error
		if fields, err = decodeFields(existing); err != nil {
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

	present, _ := fields[relationshipsKey].([]any)
	if len(present) == 0 && len(descriptor.Dependencies) > 0 {
		relationships := make([]map[string]string, len(descriptor.Dependencies))
		for pos, dependency := range descriptor.Dependencies {
			relationships[pos] = map[string]string{
				"rel_type":      dependencyKind,
				"id":            dependency.ID,
				"display_name":  dependency.Title,
				"resource_type": modResource,
				"version":       "*",
			}
		}

		fields[relationshipsKey] = relationships
	}

	return encodeFields(fields)
}

// decodeFields reads a text that is one JSON object, and keeps each number as it is written.
func decodeFields(text string) (map[string]any, error) {
	text = strings.TrimSpace(text)
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()

	var fields map[string]any
	if err := decoder.Decode(&fields); err != nil {
		return nil, err
	}

	if fields == nil || decoder.InputOffset() < int64(len(text)) {
		return nil, errors.New("it is not one JSON object")
	}

	return fields, nil
}

func encodeFields(fields map[string]any) (string, error) {
	var text strings.Builder
	encoder := json.NewEncoder(&text)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "\t")
	err := encoder.Encode(fields)

	return text.String(), err
}
