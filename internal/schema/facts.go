package schema

import (
	"bytes"
	"cmp"
	"fmt"
	"maps"
	"slices"

	"go.yaml.in/yaml/v4"

	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/install"
)

// PMT's own facts are a piece of the schema written by hand, in the schema's own structure: the key
// schema of a game's file in facts, and of shared.yaml for the three games. A fact stands over what
// the game says of the same member, so a row is written only where the game says nothing or says it
// wrong.

// decodeFacts returns PMT's facts of one game: its own file's over those the three games share. It
// returns an error for a file that is not YAML and for a key that the schema's structures do not
// name.
func decodeFacts(id install.ID) (*Schema, error) {
	decoded := &Schema{Databases: map[string]*Database{}}
	for _, name := range []string{"shared.yaml", string(id) + ".yaml"} {
		content, err := facts.Files.ReadFile(name)
		if err != nil {
			return nil, err
		}

		// Game is the part of the file that install decodes.
		var file struct {
			Game   yaml.Node
			Schema *Schema
		}

		decoder := yaml.NewDecoder(bytes.NewReader(content))
		decoder.KnownFields(true)
		if err := decoder.Decode(&file); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}

		if file.Schema != nil {
			decoded.merge(file.Schema)
		}
	}

	return decoded, nil
}

// merge gives a schema each member another states, over its own, and each of the other's databases
// in turn.
func (s *Schema) merge(stated *Schema) {
	s.WinnerRule = cmp.Or(stated.WinnerRule, s.WinnerRule)
	s.DefinesFolder = cmp.Or(stated.DefinesFolder, s.DefinesFolder)
	if stated.TitleFields != nil {
		s.TitleFields = stated.TitleFields
	}

	if stated.DescriptionFields != nil {
		s.DescriptionFields = stated.DescriptionFields
	}

	if stated.IconFields != nil {
		s.IconFields = stated.IconFields
	}

	for key, database := range stated.Databases {
		// A row with nothing after its key is decoded as no database: it says only that the
		// folder is one.
		if database == nil {
			database = &Database{}
		}

		s.buildDatabase(key).merge(database)
	}
}

// merge gives a database each member another states, over its own, and each of the other's fields
// and definitions in turn.
func (d *Database) merge(stated *Database) {
	d.Field.merge(&stated.Field)
	d.TitleKey = cmp.Or(stated.TitleKey, d.TitleKey)
	d.DescriptionKey = cmp.Or(stated.DescriptionKey, d.DescriptionKey)
	d.Icon = cmp.Or(stated.Icon, d.Icon)
	d.WinnerRule = cmp.Or(stated.WinnerRule, d.WinnerRule)
	for key, definition := range stated.Definitions {
		buildField(&d.Definitions, key, cmp.Or(definition.Source, SourcePMT)).merge(definition)
	}
}

// merge gives a field each member another states, over its own, and each of the other's fields in
// turn. A member with no source is PMT's.
func (f *Field) merge(stated *Field) {
	if stated.Value != "" {
		f.Value, f.Source = stated.Value, cmp.Or(stated.Source, SourcePMT)
	}

	f.Description = cmp.Or(stated.Description, f.Description)
	f.Relation = cmp.Or(stated.Relation, f.Relation)
	f.Phrase = cmp.Or(stated.Phrase, f.Phrase)
	f.Required = f.Required || stated.Required
	if stated.Scopes != nil {
		f.Scopes = stated.Scopes
	}

	if stated.OutputScopes != nil {
		f.OutputScopes = stated.OutputScopes
	}

	if stated.Choices != nil {
		f.Choices = stated.Choices
	}

	for key, field := range stated.Fields {
		buildField(&f.Fields, key, cmp.Or(field.Source, SourcePMT)).merge(field)
	}
}

// listStaleFacts returns, in words, each row of PMT's facts that no longer holds for the files
// counted: a folder with no file, and a definition or a field the game no longer names, which no
// dump or doc file describes and no file writes. The rows stand in the order of their databases
// and keys.
func listStaleFacts(gameSchema, stated *Schema, isWritten func(field *Field) bool) []string {
	var stale []string
	for _, key := range slices.Sorted(maps.Keys(stated.Databases)) {
		database, fact := gameSchema.Databases[key], stated.Databases[key]
		if database.Folder == "" && len(database.Definitions) == 0 {
			stale = append(stale, key+": no file of the game is in this folder")

			continue
		}

		if fact == nil {
			continue
		}

		stale = append(stale, listStaleFields(key+" definition", database.Definitions, fact.Definitions, isWritten)...)
		stale = append(stale, listStaleFields(key+" field", database.Fields, fact.Fields, isWritten)...)
	}

	return stale
}

// listStaleFields returns the stale rows among the fields PMT's facts state, and among the fields
// of each in turn. The words name each by what it is and its key.
func listStaleFields(words string, fields, stated map[string]*Field, isWritten func(field *Field) bool) []string {
	var stale []string
	for _, key := range slices.Sorted(maps.Keys(stated)) {
		field := fields[key]
		if field.Source == SourcePMT && field.Description == "" && !isWritten(field) {
			stale = append(stale, fmt.Sprintf("%s %s: the game no longer names it", words, key))
		}

		stale = append(stale, listStaleFields(words+" "+key+" field", field.Fields, stated[key].Fields, isWritten)...)
	}

	return stale
}
