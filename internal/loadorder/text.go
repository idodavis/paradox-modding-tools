package loadorder

import (
	"path"
	"slices"
	"strings"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/schema"
	"paradox-modding-tools/internal/texture"
)

// descriptionEnding is what follows a title's localization key in the key of its description.
const descriptionEnding = "_desc"

// fillTexts gives a definition its title, its description and its icon. The title is the first of
// these that has a text: the one its own field names, its own key's, and the one its database's
// title key names. The description goes by the same order, with the title's key and _desc after it
// in the middle.
func (l *LoadOrder) fillTexts(definition *Definition, texts *textReader) {
	database, ok := l.lookupDatabase(definition.Database)
	if !ok {
		return
	}

	references := definition.listOwnReferences()
	titleKeys := append(l.listTextKeys(references, l.Schema.TitleFields), definition.Key)
	titleKey, title := texts.findFirst(append(titleKeys, placeKey(database.TitleKey, definition.Key)))
	descriptionKeys := l.listTextKeys(references, l.Schema.DescriptionFields)
	if titleKey != "" {
		descriptionKeys = append(descriptionKeys, titleKey+descriptionEnding)
	}

	descriptionKeys = append(descriptionKeys, placeKey(database.DescriptionKey, definition.Key))
	_, definition.Description = texts.findFirst(descriptionKeys)
	definition.Title, definition.Icon = title, l.resolveIcon(database, definition.Key, references)
}

// listTextKeys returns the localization keys that references give to the given fields, in the order
// of the fields.
func (l *LoadOrder) listTextKeys(references []document.Occurrence, fieldKeys []string) []string {
	var keys []string
	for _, fieldKey := range fieldKeys {
		for _, reference := range references {
			if reference.Field == fieldKey && reference.Database == schema.ValueLocalization {
				keys = append(keys, reference.Key)
			}
		}
	}

	return keys
}

// resolveIcon returns the path on disk of a definition's texture, and "" where it has none: the one
// its own icon field gives, by a path, by a file's name alone in its database's folder of icons, or
// by the key of a definition that has one, else the one its database's icon gives for its key.
func (l *LoadOrder) resolveIcon(database *schema.Database, key string, references []document.Occurrence) string {
	iconPath := placeKey(database.Icon, key)
	isIcon := func(reference document.Occurrence) bool { return slices.Contains(l.Schema.IconFields, reference.Field) }
	if position := slices.IndexFunc(references, isIcon); position >= 0 {
		reference := references[position]
		named, isNamed := l.Schema.Databases[reference.Database]
		switch {
		case isNamed:
			iconPath = placeKey(named.Icon, reference.Key)
		case strings.Contains(reference.Key, "/"):
			iconPath = reference.Key
		default:
			iconPath = placeKey(database.Icon, strings.TrimSuffix(reference.Key, path.Ext(reference.Key)))
		}
	}

	if iconPath == "" {
		return ""
	}

	found, _ := l.FindTexture(iconPath)

	return found
}

// FindTexture returns the path on disk of the image the game reads where script names a texture,
// and false where it reads none.
func (l *LoadOrder) FindTexture(scriptPath string) (string, bool) {
	return texture.Resolve(scriptPath, func(relativePath string) (string, bool) {
		loaded, _, ok := l.Mounts.FindLoaded(relativePath)

		return loaded.Path, ok
	})
}

// placeKey returns a text of the schema with a definition's key where it has its place, and "" for
// an empty one.
func placeKey(text, key string) string {
	return strings.ReplaceAll(text, schema.KeyPlace, key)
}

// textLines is the text of a file with where its lines are.
type textLines struct {
	text  string
	lines jomini.Lines
}

// A lineReader reads the lines of files for one answer, each file once.
type lineReader struct {
	loadOrder *LoadOrder
	byPath    map[string]textLines
}

// readLine returns a line of a file as it is written, counted from one, and false where the file
// has no such line. A file that cannot be read has none.
func (r *lineReader) readLine(filePath string, line int) (string, bool) {
	read, ok := r.byPath[filePath]
	if !ok {
		text, _ := r.loadOrder.ReadText(filePath)
		read = textLines{text: text.Text, lines: jomini.NewLines(text.Text)}
		r.byPath[filePath] = read
	}

	if line < 1 || line > read.lines.Count() {
		return "", false
	}

	span := read.lines.Span(line - 1)

	return read.text[span.Start:span.End], true
}

// A textReader reads the texts of localization keys for one answer, each file once.
type textReader struct {
	lineReader
}

func newTextReader(l *LoadOrder) *textReader {
	return &textReader{lineReader{loadOrder: l, byPath: map[string]textLines{}}}
}

// findFirst returns the first of the given localization keys that has a text, with the text a
// player reads of it, and "" for both where none has. An empty key has none.
func (t *textReader) findFirst(keys []string) (key, text string) {
	for _, key := range keys {
		if text, ok := t.find(key, map[string]bool{}); ok {
			return key, text
		}
	}

	return "", ""
}

// find returns the text a player reads of a localization key, in the first of the load order's
// languages that has it, and false where none does. The text of a key named in it stands in its
// place, and what the game alone can fill in stays as it is written. found holds the keys whose
// texts this one is read for.
func (t *textReader) find(key string, found map[string]bool) (string, bool) {
	copies := t.loadOrder.listKnownCopies(schema.ValueLocalization, key, "")
	if len(copies) == 0 || found[key] {
		return "", false
	}

	winner := t.loadOrder.resolveCopies(t.loadOrder.localizations, copies)[0]
	localization, ok := t.readLocalization(winner)
	if !ok || !winner.isTaken || !slices.Contains(t.loadOrder.Languages, winner.Language) {
		return "", false
	}

	found[key] = true
	var text strings.Builder
	for _, segment := range localization.Segments {
		written := localization.Text[segment.Span.Start-localization.TextSpan.Start : segment.Span.End-localization.TextSpan.Start]
		switch segment.SegmentClass {
		case loc.SegmentKey:
			if named, ok := t.find(segment.Text, found); ok {
				written = named
			}
		case loc.SegmentDataCall:
		default:
			written = loc.ToPlain([]loc.Segment{segment})
		}

		text.WriteString(written)
	}

	delete(found, key)

	return strings.TrimSpace(text.String()), true
}

// readLocalization returns the localization a copy is, and false where its file has no such line
// any more.
func (t *textReader) readLocalization(current Copy) (loc.Localization, bool) {
	line, ok := t.readLine(current.Site.Path, current.Site.Range.StartLine)
	if !ok {
		return loc.Localization{}, false
	}

	localization, ok := loc.ParseLocalization(line, 0)

	return localization, ok && localization.Key == current.Key
}
