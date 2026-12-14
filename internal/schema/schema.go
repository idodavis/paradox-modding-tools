// Package schema builds the language of one game version: the game's databases, and for each key
// what it takes where it is written. Build reads four sources: the dump files the game writes of
// its own documentation, the doc files it ships beside its script, what every writing in vanilla
// agrees on, and PMT's own facts, which say what the game does not and stand where the game says
// it wrong. A schema is fields, and no package above this one reads a source again.
//
// Nothing here fails over what a dump or a game file holds: a line no reader knows is passed over,
// and a file that cannot be read counts nothing. Build returns an error only for a file of facts
// that is not written in the schema's own structure.
package schema

import (
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
)

// A Schema is the language of one game version.
type Schema struct {
	Game    install.ID `json:"game" yaml:"-"`
	Version string     `json:"version" yaml:"-"`

	// Databases holds each database by its key: its folder below a stage, as common/traits, or
	// the name of the list the dumps declare it in, as effects.
	Databases map[string]*Database `json:"databases"`

	// TitleFields, DescriptionFields and IconFields are the keys a definition writes its title's
	// localization key, its description's and its texture under, the first that is written.
	TitleFields       []string `json:"titleFields" yaml:"title_fields"`
	DescriptionFields []string `json:"descriptionFields" yaml:"description_fields"`
	IconFields        []string `json:"iconFields" yaml:"icon_fields"`

	// WinnerRule is the winner rule of a database that has none of its own.
	WinnerRule string `json:"winnerRule" yaml:"winner_rule"`

	// DefinesFolder is the folder of the game's defines, below a stage.
	DefinesFolder string `json:"definesFolder" yaml:"defines_folder"`

	// StaleFacts are the rows of PMT's facts that no longer hold for this version, each in words.
	StaleFacts []string `json:"staleFacts,omitempty" yaml:"-"`
}

// The databases the dumps declare, by the key each is kept under.
const (
	Effects            = "effects"
	Triggers           = "triggers"
	EventTargets       = "event_targets"
	Modifiers          = "modifiers"
	OnActions          = "on_actions"
	ScopeTypes         = "scope_types"
	DataTypes          = "data_types"
	CustomLocalization = "custom_localization"
)

// A Database is one list of named things the game keeps by key, and what a definition of it holds.
type Database struct {
	// Field is its key, and in Fields the keys a definition's block holds.
	Field `yaml:",inline"`

	// Folder is where its files are below a stage, and "" for a list of the dumps.
	Folder string `json:"folder,omitempty" yaml:"-"`

	// TitleKey and DescriptionKey are the localization keys of a definition's title and
	// description, with %s where the definition's key stands, as trait_%s. Each is set only where
	// the definition's own fields and its own key do not name them.
	TitleKey       string `json:"titleKey,omitempty" yaml:"title_key"`
	DescriptionKey string `json:"descriptionKey,omitempty" yaml:"description_key"`

	// Icon is the path of a definition's texture, with %s where the definition's key stands.
	Icon string `json:"icon,omitempty"`

	// WinnerRule says which copy of a key the game keeps.
	WinnerRule string `json:"winnerRule,omitempty" yaml:"winner_rule"`

	// Definitions are the definitions the dumps declare, by key: an effect with the scope types it
	// is written in, an on action with the scope type it starts in.
	Definitions map[string]*Field `json:"definitions,omitempty"`
}

// A Field is what one key takes where it is written.
type Field struct {
	Key         string `json:"key" yaml:"-"`
	Description string `json:"description,omitempty"`

	// Scopes are the scope types the key is written in, which the dumps head "Supported Scopes".
	// OutputScopes are the scope types it leads to: "Supported Targets" and "Output Scopes".
	Scopes       []string `json:"scopes,omitempty"`
	OutputScopes []string `json:"outputScopes,omitempty" yaml:"output_scopes"`

	// Value is what the key is given: one of the values below, or the key of the database whose
	// definitions it names. It is "" where no source says.
	Value string `json:"value,omitempty"`

	// Choices are the words the key takes one of, where it takes no other value.
	Choices []string `json:"choices,omitempty"`

	// Required is whether a block that may hold the key must write it.
	Required bool `json:"required,omitempty"`

	// Fields are the keys its block holds, by key.
	Fields map[string]*Field `json:"fields,omitempty"`

	// Source is the source that says what the key takes, and the one that first named the key
	// where none does.
	Source string `json:"source,omitempty" yaml:"-"`

	// Relation is what the holder of the key does with the definition it names: RelationFires
	// and the constants beside it.
	Relation string `json:"relation,omitempty"`

	// Phrase is how a keyword is said in a condition, as "all of" for AND.
	Phrase string `json:"phrase,omitempty"`
}

// What a field's Value says its key is given, where it is not a database's key.
const (
	ValueBoolean   = "yes/no"
	ValueNumber    = "number"
	ValueDate      = "date"
	ValueText      = "text"
	ValueColor     = "color"
	ValueTriggers  = "triggers"
	ValueEffects   = "effects"
	ValueModifiers = "modifiers"

	// ValueFields is a block of the key's own fields, and ValueKey a definition's key where no
	// source says of which database.
	ValueFields = "fields"
	ValueKey    = "key"

	// ValueLocalization is a localization key, and ValueFile a file's path from its root.
	ValueLocalization = "localization"
	ValueFile         = "file"
)

// The sources of a field, in the order one is taken over the next.
const (
	SourcePMT     = "PMT"
	SourceDumps   = "dumps"
	SourceDocFile = "doc file"
	SourceVanilla = "vanilla"
)

// What a field's Relation says the holder of the key does with the definition the key names.
const (
	RelationFires    = "fires"
	RelationProduces = "produces"
	RelationNeeds    = "needs"
	RelationUnlocks  = "unlocks"
)

// Build returns the schema of one game version. The dumps are the dump files as the game wrote
// them, by name, and vanilla the files of the game's own roots; a version that is not installed is
// built with no files, from a snapshot's dumps and PMT's facts alone. It returns an error only
// where a file of facts cannot be decoded.
func Build(game *install.Game, version string, dumps map[string][]byte, vanilla []files.File) (*Schema, error) {
	facts, err := decodeFacts(game.ID)
	if err != nil {
		return nil, err
	}

	gameSchema := &Schema{Game: game.ID, Version: version, Databases: map[string]*Database{}}
	parseDumps(gameSchema, dumps)
	read := readVanilla(gameSchema, facts, vanilla)
	gameSchema.merge(facts)
	readDocFiles(gameSchema, vanilla)
	countVanilla(gameSchema, facts, read)

	return gameSchema, nil
}

// buildDatabase returns the schema's database of a key, made where the schema has none.
func (s *Schema) buildDatabase(key string) *Database {
	database, ok := s.Databases[key]
	if !ok {
		database = &Database{Key: key}
		s.Databases[key] = database
	}

	return database
}

// buildField returns the field of a key in a map of fields, which is made where it is nil. A field
// the map lacks is made as the given source's.
func buildField(fields *map[string]*Field, key, source string) *Field {
	if *fields == nil {
		*fields = map[string]*Field{}
	}

	field, ok := (*fields)[key]
	if !ok {
		field = &Field{Key: key, Source: source}
		(*fields)[key] = field
	}

	return field
}

// resolveValue says what a field's key is given, as the given source has it, where no source has
// said so yet.
func (f *Field) resolveValue(value, source string) {
	if f.Value == "" && value != "" {
		f.Value, f.Source = value, source
	}
}

// isBoolean reports whether a value is one of the two a key of ValueBoolean is given.
func isBoolean(value string) bool {
	return value == "yes" || value == "no"
}
