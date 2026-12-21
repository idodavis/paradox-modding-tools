package schema

import (
	"cmp"
	"fmt"
	"maps"
	"slices"

	"go.yaml.in/yaml/v4"

	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/install"
)

// PMT's own facts are a piece of the schema written by hand, in the schema's own structure: the key
// schema of a game's file in facts, of shared.yaml for the three games, and of pmt.yaml for what
// PMT says of its own checks. A fact stands over what the game says of the same member, so a row is
// written only where the game says nothing or says it wrong.

// decodeFacts returns PMT's facts of one game: its own file's over those the three games share. It
// returns an error for a file that is not YAML, for a key that the schema's structures do not
// name, and for a row that says nothing.
func decodeFacts(id install.ID) (*Schema, error) {
	decoded := &Schema{Databases: map[string]*Database{}}
	for _, name := range listFactsFiles(id) {
		content, err := facts.Files.ReadFile(name)
		if err != nil {
			return nil, err
		}

		stated, err := decodeFactsFile(content)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}

		decoded.merge(stated)
	}

	return decoded, nil
}

// listFactsFiles returns the names of the files that hold a game's facts, each over the ones before
// it.
func listFactsFiles(id install.ID) []string {
	return []string{"pmt.yaml", "shared.yaml", string(id) + ".yaml"}
}

// ListChecks returns each check PMT makes, by its id, for what lists them with no game open. They
// are PMT's own, so every game's schema has the same.
func ListChecks() (map[string]*Check, error) {
	content, err := facts.Files.ReadFile("pmt.yaml")
	if err != nil {
		return nil, err
	}

	stated, err := decodeFactsFile(content)
	if err != nil {
		return nil, err
	}

	return stated.Checks, nil
}

// decodeFactsFile returns the schema one file of facts writes. Two of its sections are written
// another way than the schema keeps them. The entry modes are rows keyed by the entry mode, in
// the order the game applies them, which only a node keeps. The scripted databases stand apart
// from the databases, and each is one: a definition of one whose own key is a word of script
// holds what that word is, as a scripted trigger's block is triggers.
func decodeFactsFile(content []byte) (*Schema, error) {
	// The other sections are those of other packages.
	var file struct {
		Schema struct {
			Schema            `yaml:",inline"`
			EntryModes        yaml.Node            `yaml:"entry_modes"`
			ScriptedDatabases map[string]*Database `yaml:"scripted_databases"`
		}
		Game, Coats yaml.Node
		DDSFormats  yaml.Node `yaml:"dds_formats"`
	}

	if err := yaml.Load(content, &file, yaml.WithKnownFields()); err != nil {
		return nil, err
	}

	stated := &file.Schema.Schema
	rows := file.Schema.EntryModes.Content
	for position := 0; position+1 < len(rows); position += 2 {
		entryMode := EntryMode{Key: rows[position].Value}
		if err := rows[position+1].Load(&entryMode, yaml.WithKnownFields()); err != nil {
			return nil, err
		}

		stated.EntryModes = append(stated.EntryModes, entryMode)
	}

	if stated.Databases == nil {
		stated.Databases = map[string]*Database{}
	}

	maps.Copy(stated.Databases, file.Schema.ScriptedDatabases)
	for key, database := range stated.Databases {
		if database == nil {
			return nil, fmt.Errorf("the row of %s says nothing", key)
		}
	}

	for _, scripted := range file.Schema.ScriptedDatabases {
		switch {
		case slices.Contains(scripted.Triggers, KeyPlace):
			scripted.Value = ValueTriggers
		case slices.Contains(scripted.Effects, KeyPlace):
			scripted.Value = ValueEffects
		case slices.Contains(scripted.Numbers, KeyPlace):
			scripted.Value = ValueNumber
		}
	}

	return stated, nil
}

// merge writes the facts of another schema over this one's, as ck3.yaml's over shared.yaml's. What
// the other says replaces what stands here, and what it leaves out stays.
func (s *Schema) merge(stated *Schema) {
	s.WinnerRule = cmp.Or(stated.WinnerRule, s.WinnerRule)
	s.LocalizationWinnerRule = cmp.Or(stated.LocalizationWinnerRule, s.LocalizationWinnerRule)
	s.EntryModesFolder = cmp.Or(stated.EntryModesFolder, s.EntryModesFolder)
	s.EntryModesWinnerRule = cmp.Or(stated.EntryModesWinnerRule, s.EntryModesWinnerRule)
	s.DefinesFolder = cmp.Or(stated.DefinesFolder, s.DefinesFolder)
	s.NamespaceKey = cmp.Or(stated.NamespaceKey, s.NamespaceKey)
	s.EntryModes = pickList(stated.EntryModes, s.EntryModes)
	s.TitleFields = pickList(stated.TitleFields, s.TitleFields)
	s.DescriptionFields = pickList(stated.DescriptionFields, s.DescriptionFields)
	s.IconFields = pickList(stated.IconFields, s.IconFields)
	s.IconNames = pickList(stated.IconNames, s.IconNames)
	s.EmptyValues = pickList(stated.EmptyValues, s.EmptyValues)
	mergeFacts(&s.Leads, stated.Leads)
	mergeFacts(&s.Placeholders, stated.Placeholders)
	s.Severities = pickList(stated.Severities, s.Severities)
	mergeFacts(&s.Checks, stated.Checks)
	mergeFacts(&s.CopyStates, stated.CopyStates)
	mergeFacts(&s.KeyStates, stated.KeyStates)
	mergeFacts(&s.WinnerReasons, stated.WinnerReasons)
	mergeFacts(&s.UnknownCauses, stated.UnknownCauses)
	mergeFacts(&s.HoverCardWords, stated.HoverCardWords)
	s.HoverCardFacts = pickList(stated.HoverCardFacts, s.HoverCardFacts)
	mergeFacts(&s.ValueLabels, stated.ValueLabels)
	mergeFacts(&s.BlockLabels, stated.BlockLabels)
	mergeFacts(&s.Differences, stated.Differences)
	mergeFacts(&s.DumpsStates, stated.DumpsStates)
	for key, database := range stated.Databases {
		s.buildDatabase(key).merge(database)
	}
}

// merge writes another row of the same database over this one, as a schema's merge does.
func (d *Database) merge(stated *Database) {
	d.Field.merge(&stated.Field)
	d.Label = cmp.Or(stated.Label, d.Label)
	d.SingularLabel = cmp.Or(stated.SingularLabel, d.SingularLabel)
	d.IconName = cmp.Or(stated.IconName, d.IconName)
	d.Folder = cmp.Or(stated.Folder, d.Folder)
	d.Subfolders = d.Subfolders || stated.Subfolders
	d.File = cmp.Or(stated.File, d.File)
	d.NestedIn = pickList(stated.NestedIn, d.NestedIn)
	d.KeyedBy = cmp.Or(stated.KeyedBy, d.KeyedBy)
	d.SetsUp = cmp.Or(stated.SetsUp, d.SetsUp)
	d.ReadBy = cmp.Or(stated.ReadBy, d.ReadBy)
	d.TakenAs = cmp.Or(stated.TakenAs, d.TakenAs)
	d.TextOnly = d.TextOnly || stated.TextOnly
	d.AnyCase = d.AnyCase || stated.AnyCase
	d.NeedsNamespace = d.NeedsNamespace || stated.NeedsNamespace
	d.PriorityField = cmp.Or(stated.PriorityField, d.PriorityField)
	d.PriorityJoinsDated = d.PriorityJoinsDated || stated.PriorityJoinsDated
	d.GroupField = cmp.Or(stated.GroupField, d.GroupField)
	d.ScopeField = cmp.Or(stated.ScopeField, d.ScopeField)
	mergeFacts(&d.ScopeValues, stated.ScopeValues)
	d.TitleKey = cmp.Or(stated.TitleKey, d.TitleKey)
	d.DescriptionKey = cmp.Or(stated.DescriptionKey, d.DescriptionKey)
	d.Icon = cmp.Or(stated.Icon, d.Icon)
	d.WinnerRule = cmp.Or(stated.WinnerRule, d.WinnerRule)
	d.TakesEntryModes = cmp.Or(stated.TakesEntryModes, d.TakesEntryModes)
	d.Triggers = pickList(stated.Triggers, d.Triggers)
	d.Effects = pickList(stated.Effects, d.Effects)
	d.Numbers = pickList(stated.Numbers, d.Numbers)
	d.Modifiers = pickList(stated.Modifiers, d.Modifiers)
	d.Texts = pickList(stated.Texts, d.Texts)
	d.KeyPrefix = cmp.Or(stated.KeyPrefix, d.KeyPrefix)
	for key, definition := range stated.Definitions {
		buildField(&d.Definitions, key, cmp.Or(definition.Source, SourcePMT)).merge(definition)
	}
}

// merge writes another row of the same field over this one, as a schema's merge does. A value
// whose row names no source is PMT's own fact.
func (f *Field) merge(stated *Field) {
	if stated.Value != "" {
		f.Value, f.Source = stated.Value, cmp.Or(stated.Source, SourcePMT)
	}

	f.Description = cmp.Or(stated.Description, f.Description)
	f.Relation = cmp.Or(stated.Relation, f.Relation)
	f.Phrase = cmp.Or(stated.Phrase, f.Phrase)
	f.Keys = cmp.Or(stated.Keys, f.Keys)
	f.Required = f.Required || stated.Required
	f.Once = f.Once || stated.Once
	f.ReadFirst = f.ReadFirst || stated.ReadFirst
	f.Scopes = pickList(stated.Scopes, f.Scopes)
	f.OutputScopes = pickList(stated.OutputScopes, f.OutputScopes)
	f.Choices = pickList(stated.Choices, f.Choices)
	for key, field := range stated.Fields {
		buildField(&f.Fields, key, cmp.Or(field.Source, SourcePMT)).merge(field)
	}
}

// pickList returns the stated list whole, and the own one where none is stated. The two are never
// joined.
func pickList[T any](stated, own []T) []T {
	if stated != nil {
		return stated
	}

	return own
}

// mergeFacts adds the stated rows to the facts. A stated row replaces the one with its key.
func mergeFacts[K comparable, V any](facts *map[K]V, stated map[K]V) {
	if *facts == nil && len(stated) > 0 {
		*facts = map[K]V{}
	}

	maps.Copy(*facts, stated)
}

// listStaleFacts returns, in words, each row of PMT's facts that no longer holds for the files
// read: a folder or a file the game lacks; a database no file defines in where the row says its
// definitions are written, or that sets up none of another's; a row or a lead that names a
// database the schema lacks; a priority, scope or group field no source names; and a definition
// or a field the game no longer names, which no dump or doc file describes and no file writes.
// The rows stand in the order of their databases and keys, and the leads after them.
func listStaleFacts(gameSchema, stated *Schema, read *vanilla, isWritten func(field *Field) bool) []string {
	var stale []string
	for _, key := range slices.Sorted(maps.Keys(stated.Databases)) {
		database, fact := gameSchema.Databases[key], stated.Databases[key]
		if fact.Folder != "" && !read.paths[fact.Folder] {
			stale = append(stale, key+": no file of the game is in its folder, "+fact.Folder)

			continue
		}

		if fact.File != "" && !read.paths[fact.File] {
			stale = append(stale, key+": the game has no file "+fact.File)

			continue
		}

		isPlaced := len(fact.NestedIn) > 0 || fact.KeyedBy != "" && fact.KeyedBy != KeyedByNone
		if isPlaced && len(read.definitions[key]) == 0 {
			stale = append(stale, key+": no file defines where its row says its definitions are written")
		}

		for _, named := range []string{fact.SetsUp, fact.TakenAs, fact.ReadBy} {
			if named != "" && gameSchema.Databases[named] == nil {
				stale = append(stale, key+": its row names no database, "+named)
			}
		}

		isSetUp := func(definition string) bool { return read.definitions[fact.SetsUp][definition] }
		hasSetUp := slices.ContainsFunc(slices.Collect(maps.Keys(read.definitions[key])), isSetUp)
		if gameSchema.Databases[fact.SetsUp] != nil && !hasSetUp {
			stale = append(stale, key+": it sets up no definition of "+fact.SetsUp)
		}

		if fact.PriorityField != "" && database.Fields[fact.PriorityField] == nil {
			stale = append(stale, key+": no source names its priority field, "+fact.PriorityField)
		}

		if fact.ScopeField != "" && database.Fields[fact.ScopeField] == nil {
			stale = append(stale, key+": no definition writes its scope field, "+fact.ScopeField)
		}

		if fact.GroupField != "" && database.Fields[fact.GroupField] == nil {
			stale = append(stale, key+": no definition writes its group field, "+fact.GroupField)
		}

		stale = append(stale, listStaleFields(key+" definition", database.Definitions, fact.Definitions, isWritten)...)
		stale = append(stale, listStaleFields(key+" field", database.Fields, fact.Fields, isWritten)...)
	}

	for _, key := range slices.Sorted(maps.Keys(stated.Leads)) {
		if named := stated.Leads[key].Database; gameSchema.Databases[named] == nil {
			stale = append(stale, "lead "+key+": it names no database, "+named)
		}
	}

	return stale
}

// listStaleFields returns the stale rows among the fields PMT's facts state, and among the fields
// of each in turn. The prefix says what each is, before its key.
func listStaleFields(prefix string, fields, stated map[string]*Field, isWritten func(field *Field) bool) []string {
	var stale []string
	for _, key := range slices.Sorted(maps.Keys(stated)) {
		field := fields[key]

		// The dumps alone give a description or arguments. A case is for any key, so vanilla may
		// write none.
		isListed := field.Description != "" || len(field.Arguments) > 0 || key == CaseKey
		if field.Source == SourcePMT && !isListed && !isWritten(field) {
			stale = append(stale, fmt.Sprintf("%s %s: the game no longer names it", prefix, key))
		}

		stale = append(stale, listStaleFields(prefix+" "+key+" field", field.Fields, stated[key].Fields, isWritten)...)
	}

	return stale
}
