package install

import (
	"cmp"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"paradox-modding-tools/internal/jomini"
)

// A Descriptor is what a mod's descriptor says of it. Crusader Kings III writes it as script, and
// Victoria 3 and Europa Universalis V as JSON, each with a few keys the other lacks.
type Descriptor struct {
	// ID is the id other mods name it by. Script has none.
	ID   string `json:"id"`
	Name string `json:"name"`

	// Version is the mod's own version, and GameVersion the game's that it is made for.
	Version     string  `json:"version"`
	GameVersion Version `json:"gameVersion"`

	// Description is a line about the mod. Script has none.
	Description string   `json:"description"`
	Tags        []string `json:"tags"`

	// Thumbnail is the mod's picture as the descriptor names it. FindThumbnail gives its path.
	Thumbnail string `json:"thumbnail"`

	// WorkshopID is the id of its Workshop item. JSON has none.
	WorkshopID string `json:"workshopId"`

	// ReplacePaths are the folders whose files of the game's own the game does not read.
	ReplacePaths []string     `json:"replacePaths"`
	Dependencies []Dependency `json:"dependencies"`
}

// A Dependency is a mod that a descriptor says its mod needs.
type Dependency struct {
	// ID is the other mod's id, and "" in script, which names it alone.
	ID   string `json:"id"`
	Name string `json:"name"`
}

// IsOn reports whether the dependency is on the mod of a descriptor: the one with its id, or with
// its name.
func (d Dependency) IsOn(descriptor Descriptor) bool {
	return d.ID != "" && d.ID == descriptor.ID || d.Name != "" && d.Name == descriptor.Name
}

// ParseDescriptor returns what a descriptor's text says, given its path. It returns an error for
// JSON that cannot be read.
func ParseDescriptor(path, text string) (Descriptor, error) {
	if isJSON(path) {
		return decodeDescriptor(text)
	}

	tree := jomini.Parse(text)
	find := func(key string) string {
		value, _ := tree.FindChildValue(0, key)

		return value
	}

	descriptor := Descriptor{
		Name: find("name"), Version: find("version"), GameVersion: ParseVersion(find("supported_version")),
		Tags: listBlockValues(tree, "tags"), Thumbnail: find("picture"), WorkshopID: find("remote_file_id"),
	}
	for _, name := range listBlockValues(tree, "dependencies") {
		descriptor.Dependencies = append(descriptor.Dependencies, Dependency{Name: name})
	}

	// Each folder has a statement of its own.
	for statement := range tree.Children(0) {
		if current := tree.Statements[statement]; tree.TextAt(current.Key) == "replace_path" {
			descriptor.ReplacePaths = append(descriptor.ReplacePaths, tree.Unquoted(current.Value))
		}
	}

	return descriptor, nil
}

// EditDescriptor returns the edits that make a descriptor's text say what the given one does, but
// for its replace paths and its dependencies. A value that is the same already is left as it is
// written, and so is every key PMT does not know. It returns an error for JSON that cannot be read
// and for a value that script cannot hold.
func EditDescriptor(path, text string, descriptor Descriptor) (jomini.Edits, error) {
	current, err := ParseDescriptor(path, text)
	if err != nil {
		return jomini.Edits{}, err
	}

	written := current.listValues(path)
	var changed []descriptorValue
	for position, value := range descriptor.listValues(path) {
		if value.text != written[position].text || !slices.Equal(value.list, written[position].list) {
			changed = append(changed, value)
		}
	}

	if isJSON(path) {
		return editJSON(text, changed)
	}

	return editScript(text, changed)
}

// isJSON reports whether a descriptor is written as JSON, and not as script.
func isJSON(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".json")
}

// decodeDescriptor returns what a metadata.json says. A dependency on a DLC is left out.
func decodeDescriptor(text string) (Descriptor, error) {
	var metadata struct {
		ID            string   `json:"id"`
		Name          string   `json:"name"`
		Version       string   `json:"version"`
		GameVersion   Version  `json:"supported_game_version"`
		Description   string   `json:"short_description"`
		Tags          []string `json:"tags"`
		Thumbnail     string   `json:"picture"`
		Relationships []struct {
			Relation string `json:"rel_type"`
			ID       string `json:"id"`
			Name     string `json:"display_name"`
			Resource string `json:"resource_type"`
		} `json:"relationships"`
		GameCustomData struct {
			ReplacePaths []string `json:"replace_paths"`
		} `json:"game_custom_data"`
	}

	if err := json.Unmarshal([]byte(text), &metadata); err != nil {
		return Descriptor{}, err
	}

	descriptor := Descriptor{
		ID: metadata.ID, Name: metadata.Name, Version: metadata.Version, GameVersion: metadata.GameVersion,
		Description: metadata.Description, Tags: metadata.Tags, Thumbnail: metadata.Thumbnail,
		ReplacePaths: metadata.GameCustomData.ReplacePaths,
	}
	for _, other := range metadata.Relationships {
		if other.Relation == "dependency" && other.Resource == "mod" {
			descriptor.Dependencies = append(descriptor.Dependencies, Dependency{ID: other.ID, Name: other.Name})
		}
	}

	return descriptor, nil
}

// listBlockValues returns the values alone in the block of a key at the top of a file.
func listBlockValues(tree *jomini.Tree, key string) []string {
	block, ok := tree.FindChild(0, key)
	if !ok {
		return nil
	}

	var values []string
	for statement := range tree.Children(block) {
		values = append(values, tree.Unquoted(tree.Statements[statement].Value))
	}

	return values
}

// A descriptorValue is what a descriptor gives one key: a text, or for its tags a list of them.
type descriptorValue struct {
	key    string
	text   string
	list   []string
	isList bool
}

// listValues returns what the descriptor gives each key EditDescriptor writes, in the order a new
// one has them.
func (d Descriptor) listValues(path string) []descriptorValue {
	values := []descriptorValue{
		{key: "name", text: d.Name},
		{key: "version", text: d.Version},
		{key: "picture", text: d.Thumbnail},
		{key: "tags", list: d.Tags, isList: true},
	}
	if isJSON(path) {
		return append(values,
			descriptorValue{key: "id", text: d.ID},
			descriptorValue{key: "supported_game_version", text: d.GameVersion.String()},
			descriptorValue{key: "short_description", text: d.Description},
		)
	}

	return append(values,
		descriptorValue{key: "supported_version", text: d.GameVersion.String()},
		descriptorValue{key: "remote_file_id", text: d.WorkshopID},
	)
}

// editScript returns the edits that give a descriptor written as script its changed values. A key
// with no value left is removed.
func editScript(text string, changed []descriptorValue) (jomini.Edits, error) {
	tree := jomini.Parse(text)
	var requests []jomini.EditRequest
	var added []string
	for _, value := range changed {
		for _, quoted := range append(slices.Clone(value.list), value.text) {
			if strings.ContainsAny(quoted, "\"\\\r\n") {
				return jomini.Edits{}, fmt.Errorf("%s cannot hold a quote, a backslash or a line break: %s", value.key, quoted)
			}
		}

		written := `"` + value.text + `"`
		if value.isList {
			ending := tree.Lines.Ending()
			written = "{" + ending + "\t\"" + strings.Join(value.list, "\""+ending+"\t\"") + "\"" + ending + "}"
		}

		statement, ok := tree.FindChild(0, value.key)
		switch {
		case !ok:
			added = append(added, value.key+"="+written)
		case value.text == "" && len(value.list) == 0:
			requests = append(requests, jomini.EditRequest{Act: jomini.Remove, Statement: statement})
		default:
			requests = append(requests, jomini.EditRequest{Act: jomini.ReplaceValue, Statement: statement, Value: written})
		}
	}

	if len(added) > 0 {
		requests = append(requests, jomini.EditRequest{Act: jomini.AddLast, Lines: added})
	}

	return tree.Edit(requests...)
}

// editJSON returns the edits that give a descriptor written as JSON its changed values. A key it
// lacks is added after the last.
func editJSON(text string, changed []descriptorValue) (jomini.Edits, error) {
	reader := json.NewDecoder(strings.NewReader(text))
	if _, err := reader.Token(); err != nil {
		return jomini.Edits{}, err
	}

	// What stands between the opening brace and the first key stands before an added one too.
	end := int(reader.InputOffset())
	indentation := text[end : end+max(strings.IndexByte(text[end:], '"'), 0)]

	spans := map[string]jomini.Span{}
	for reader.More() {
		key, err := reader.Token()
		if err != nil {
			return jomini.Edits{}, err
		}

		var value json.RawMessage
		if err := reader.Decode(&value); err != nil {
			return jomini.Edits{}, err
		}

		end = int(reader.InputOffset())
		spans[fmt.Sprint(key)] = jomini.Span{Start: end - len(value), End: end}
	}

	edits := jomini.Edits{Hash: jomini.HashText(text)}
	var added []string
	for _, value := range changed {
		span, ok := spans[value.key]
		if !ok {
			added = append(added, indentation+`"`+value.key+`": `+encodeJSON(value, ""))

			continue
		}

		encoded := encodeJSON(value, text[span.Start:span.End])
		edits.Edits = append(edits.Edits, jomini.Edit{Span: span, Text: encoded})
	}

	if len(added) > 0 {
		joined := strings.Join(added, ",")
		if len(spans) > 0 {
			joined = "," + joined
		}

		edits.Edits = append(edits.Edits, jomini.Edit{Span: jomini.Span{Start: end, End: end}, Text: joined})
	}

	slices.SortFunc(edits.Edits, func(edit, other jomini.Edit) int { return cmp.Compare(edit.Span.Start, other.Span.Start) })

	return edits, nil
}

// encodeJSON returns a value as JSON, to stand in place of what is written. A list keeps the spaces
// and lines of the written one, so that a tag added is a line added.
func encodeJSON(value descriptorValue, written string) string {
	if !value.isList {
		return encodeText(value.text)
	}

	var encoded []string
	for _, text := range value.list {
		encoded = append(encoded, encodeText(text))
	}

	before, closing := "", ""
	if opening := strings.IndexByte(written, '"'); opening > 0 && len(encoded) > 0 {
		before, closing = written[1:opening], written[strings.LastIndexByte(written, '"')+1:len(written)-1]
	}

	return "[" + before + strings.Join(encoded, ","+cmp.Or(before, " ")) + closing + "]"
}

// encodeText returns a text as JSON, with no letter of it escaped that need not be.
func encodeText(text string) string {
	var encoded strings.Builder
	stream := json.NewEncoder(&encoded)
	stream.SetEscapeHTML(false)
	_ = stream.Encode(text) // no text fails to encode, and a Builder takes every write

	return strings.TrimSuffix(encoded.String(), "\n")
}
