package loadorder

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/match"
	"paradox-modding-tools/internal/schema"
)

// A placedKey is a localization key that a database's definitions have a text under, with
// schema.KeyPlace where the definition's key stands.
type placedKey struct {
	database, key string
}

// Find returns the definitions and the localization keys that fit a search, the best first and up
// to a limit of each. A definition fits by its key or by its title. A localization key fits by its
// key or by its text, and has as TextOf the definition whose title or description the text is. A
// hit's ranges are its title's, then its key's, and what fits both is found in the title. A
// definition has its CanOverride. One the dumps alone list is left out.
//
// A title is a localization's text, which no index keeps, so the localization files are read at
// each call, and a definition is found by its title from the texts that fit.
func (l *LoadOrder) Find(search match.Search, limit int) (definitions, texts []match.Hit[Definition]) {
	reader, placed := newTextReader(l), l.listPlacedKeys()
	isListed := map[[2]string]bool{}
	var defined, said []Definition
	for _, key := range l.findTextKeys(search, reader) {
		text, ok := l.findDefinition(l.localizations.Key, key, "")
		if !ok {
			continue
		}

		l.fillTexts(&text, reader)
		if owner, ok := l.findTextOwner(text, placed, reader); ok {
			text.TextOf = &owner
			if id := [2]string{owner.Database, owner.Key}; !isListed[id] {
				isListed[id], defined = true, append(defined, owner)
			}
		}

		said = append(said, text)
	}

	for _, defining := range l.findDefiningKeys(search, limit) {
		definition, ok := l.findDefinition(defining.Database, defining.Key, "")
		if id := [2]string{definition.Database, definition.Key}; ok && !isListed[id] {
			l.fillTexts(&definition, reader)
			isListed[id], defined = true, append(defined, definition)
		}
	}

	for position, definition := range defined {
		if len(definition.Copies) > 0 {
			database, ok := l.findOverridableDatabase(definition.Copies[0].Site.Path)
			defined[position].CanOverride = ok && database.Key == definition.Database
		}
	}

	listTexts := func(definition Definition) []string { return []string{definition.Title, definition.Key} }
	compare := func(definition, other Definition) int {
		return cmp.Or(compareLength(definition.Title, other.Title), cmp.Compare(definition.Database, other.Database))
	}

	return match.List(search, slices.Values(defined), listTexts, compare, limit),
		match.List(search, slices.Values(said), listTexts, compare, limit)
}

// findTextKeys returns the localization keys whose key or text fits a search, in the languages
// the load order reads, the best first and a text before a longer one. The text is what its line
// alone says. Each file it reads is kept in the reader, which reads the texts Find keeps.
func (l *LoadOrder) findTextKeys(search match.Search, reader *textReader) []string {
	// How many keys Find looks up. A title is short, and so stands before the long texts that
	// hold the same words.
	const limit = 500

	type textLine struct{ key, text string }

	var paths []string
	for _, rootIndex := range l.Indexes {
		for _, file := range rootIndex.Files {
			if slices.Contains(l.Languages, file.Language) {
				paths = append(paths, file.Path)
			}
		}
	}

	read, readLines := make([]textLines, len(paths)), make([][]textLine, len(paths))
	files.Each(len(paths), func(_, position int) {
		// A file that cannot be read has no line.
		text, _ := l.ReadText(paths[position])
		read[position] = textLines{text: text.Text, lines: jomini.NewLines(text.Text)}
		_, localizations, _ := loc.Parse(text.Text, paths[position])
		for _, localization := range localizations {
			line := textLine{localization.Key, loc.ToPlain(localization.Segments)}
			readLines[position] = append(readLines[position], line)
		}
	})

	for position, filePath := range paths {
		reader.byPath[filePath] = read[position]
	}

	texts := make([]string, 2)
	listTexts := func(line textLine) []string {
		texts[0], texts[1] = line.key, line.text

		return texts
	}
	compare := func(line, other textLine) int { return compareLength(line.text, other.text) }

	var keys []string
	for _, hit := range match.List(search, slices.Values(slices.Concat(readLines...)), listTexts, compare, limit) {
		if !slices.Contains(keys, hit.Choice.key) {
			keys = append(keys, hit.Choice.key)
		}
	}

	return keys
}

// findDefiningKeys returns up to a limit of the occurrences that define a key that fits a search,
// in any database of the schema, the best first.
func (l *LoadOrder) findDefiningKeys(search match.Search, limit int) []document.Occurrence {
	defining := func(yield func(document.Occurrence) bool) {
		for _, rootIndex := range l.Indexes {
			for _, database := range rootIndex.ListDatabases() {
				if _, ok := l.Schema.Databases[database]; !ok {
					continue
				}

				for _, occurrence := range rootIndex.ListDefinitions(database) {
					if !occurrence.Local && !yield(occurrence) {
						return
					}
				}
			}
		}
	}

	texts := make([]string, 1)
	listTexts := func(occurrence document.Occurrence) []string {
		texts[0] = occurrence.Key

		return texts
	}
	compare := func(occurrence, other document.Occurrence) int {
		return cmp.Or(compareLength(occurrence.Key, other.Key), cmp.Compare(occurrence.Database, other.Database))
	}

	var found []document.Occurrence
	for _, hit := range match.List(search, defining, listTexts, compare, limit) {
		found = append(found, hit.Choice)
	}

	return found
}

// listPlacedKeys returns the localization keys a definition's title and description are read
// from by its key alone, as fillTexts reads them, in the order of the databases.
func (l *LoadOrder) listPlacedKeys() []placedKey {
	var placed []placedKey
	for _, key := range slices.Sorted(maps.Keys(l.Schema.Databases)) {
		database := l.Schema.Databases[key]
		written := []string{
			schema.KeyPlace, database.TitleKey, database.DescriptionKey, schema.KeyPlace + descriptionEnding,
		}
		if database.TitleKey != "" {
			written = append(written, database.TitleKey+descriptionEnding)
		}

		for _, textKey := range written {
			if textKey != "" {
				placed = append(placed, placedKey{database: key, key: textKey})
			}
		}
	}

	return placed
}

// findTextOwner returns the definition whose title or description is the text of a localization
// key, and false where it is none's: one that names the key in a field of its own, else one whose
// key makes it by a placed key. What fillTexts gives the definition decides, so a text that
// another key stands before is no title.
func (l *LoadOrder) findTextOwner(text Definition, placed []placedKey, reader *textReader) (Definition, bool) {
	if text.Title == "" {
		return Definition{}, false
	}

	findOwner := func(database, key string) (Definition, bool) {
		if len(l.listCopies(database, key)) == 0 {
			return Definition{}, false
		}

		owner, ok := l.findDefinition(database, key, "")
		l.fillTexts(&owner, reader)

		return owner, ok && (owner.Title == text.Title || owner.Description == text.Title)
	}

	for _, rootIndex := range l.Indexes {
		for _, reference := range rootIndex.ListOccurrences(l.localizations.Key, text.Key, document.RoleRefers) {
			holder, ok := rootIndex.FindHolder(reference)
			if !ok || !reference.Own {
				continue
			}

			if owner, ok := findOwner(holder.Database, holder.Key); ok {
				return owner, true
			}
		}
	}

	for _, textKey := range placed {
		before, after, _ := strings.Cut(textKey.key, schema.KeyPlace)
		key, hasBefore := strings.CutPrefix(text.Key, before)
		key, hasAfter := strings.CutSuffix(key, after)
		if !hasBefore || !hasAfter || key == "" {
			continue
		}

		if owner, ok := findOwner(textKey.database, key); ok {
			return owner, true
		}
	}

	return Definition{}, false
}

// compareLength orders a text before a longer one, and two of one length by their letters.
func compareLength(text, other string) int {
	return cmp.Or(cmp.Compare(len(text), len(other)), strings.Compare(text, other))
}
