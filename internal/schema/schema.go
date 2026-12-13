// Package schema is what PMT knows of one game version's script language: the model of what is
// learned of the version, PMT's own rows of the language's fixed rules, and the lookups on both. It
// stands on jomini, loc, files and game. Package build learns a schema from an install, and
// package walk reads script with one.
//
// The fixed rules are tables of rows. A fact that is one value for each game is a field of the
// game's Dialect, and a fact the games share is a row of a table that names the games it holds for.
// A row with no games holds for every game, and a game's own rows stand before the rows of every
// game, so a lookup takes the first row that fits. A row says what a thing is and never accuses.
//
// Every fact comes with its Source, and a Field keeps the fact of the best source that states it.
// Only the dumps, the doc files, the wiki and what a definition says of its own key or parameters
// can mark a mod's script as wrong. A fact learned from the game's own files is inferred: it fills
// a hover card and never fails a check. Where PMT does not know something, the answer says which
// UnknownCause holds it back.
//
// A database is made for each folder a script file belongs to, for each folder or file a row names,
// for each nesting and for each GUI declaration. A folder names its database: common/ and the
// extension are left out, so common/traits is traits, and a nested database is named by its
// parent's name, a dot and its own. The start setups, the folders EU5's bookmarks name, share one
// database. A nesting that writes a separator names its definitions by their holder's key, the
// separator and their own key: the define X of the NAI group is NAI|X.
//
// Which copy of a key the game keeps is said by the first WinnerRule that holds for the database,
// by its own row, then by its folder, else the last copy by file name wins. In a game whose
// definitions take entry modes, a key may start with one, as REPLACE:x does; a word before a colon
// that is no entry mode is part of the key.
//
// # Robustness
//
// Nothing here fails. A key no row explains has no field, a database no row names has the zero
// Declaration, and a folder no rule names keeps the last copy by file name.
package schema

import (
	"cmp"
	"maps"
	"path"
	"slices"
	"strings"
	"time"
	"unicode"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/jomini"
)

// The games a row of the tables holds for, where it holds for some of them.
var (
	ck3        = []game.ID{game.CK3}
	vic3       = []game.ID{game.Vic3}
	eu5        = []game.ID{game.EU5}
	ck3AndEU5  = []game.ID{game.CK3, game.EU5}
	ck3AndVic3 = []game.ID{game.CK3, game.Vic3}
	vic3AndEU5 = []game.ID{game.Vic3, game.EU5}
)

// A Source is where a fact about the language came from. The table of sources ranks them and says
// which may accuse; nothing else reads their order.
type Source uint8

// The sources. SourceNone is no source: the fact is not stated.
const (
	SourceNone Source = iota

	// SourceRows is a row of this package's tables.
	SourceRows

	SourceDumps

	// SourceDocFiles is the .info, .md and readme files an install ships beside its script.
	SourceDocFiles

	// SourceWiki is the community wiki, taken where the game says nothing against it.
	SourceWiki

	// SourceVanilla is what the game's own files write: what the game accepts, never grounds to
	// report a mod.
	SourceVanilla

	// SourceGuess is a guess no source states.
	SourceGuess

	// SourceDefinitions is what a definition says of its own key or of its parameters. Nothing
	// else states such a fact, so its rank never matters.
	SourceDefinitions
)

// A sourceRow is what PMT makes of the facts of one source.
type sourceRow struct {
	// Rank orders the sources: a lower rank outranks a higher one.
	Rank int

	// Accuses is whether a fact of the source is firm enough to report a mod's script as wrong.
	Accuses bool

	// Declares is whether the source lists a key as a field before any file is read.
	Declares bool

	// Inferred is whether a fact of the source is only suggested: shown, and never failing a check.
	Inferred bool
}

// sources holds what PMT makes of each source. The ranks and what may accuse are PMT's own: a
// row is checked against the games, the dumps and doc files are the game's word, the wiki is the
// community's, and the game's own files show only what it accepts.
var sources = map[Source]sourceRow{
	SourceRows:        {Rank: 1, Declares: true},
	SourceDumps:       {Rank: 2, Accuses: true, Declares: true},
	SourceDocFiles:    {Rank: 3, Accuses: true, Declares: true},
	SourceWiki:        {Rank: 4, Accuses: true},
	SourceVanilla:     {Rank: 5, Inferred: true},
	SourceGuess:       {Rank: 6, Inferred: true},
	SourceDefinitions: {Rank: 7, Accuses: true},
}

// Outranks reports whether a fact of the source wins over one of the other source. Any source
// outranks SourceNone.
func (s Source) Outranks(other Source) bool {
	return s != SourceNone && (other == SourceNone || sources[s].Rank < sources[other].Rank)
}

// CanAccuse reports whether a fact of the source is firm enough to report a mod's script as wrong.
func (s Source) CanAccuse() bool {
	return sources[s].Accuses
}

// Declares reports whether the source lists a key as a field before any file is read: a row, the
// dumps or a doc file. Such a key never opens a nested definition.
func (s Source) Declares() bool {
	return sources[s].Declares
}

// IsInferred reports whether a fact of the source is only suggested, by the game's own files or
// by a guess.
func (s Source) IsInferred() bool {
	return sources[s].Inferred
}

// An UnknownCause is why PMT does not know something, or does not check it. Health counts each
// cause on the installs and lists where PMT is blind.
type UnknownCause string

// The causes, by where PMT holds back: the model, the walk, scripted definitions, chains and data
// calls, and a winner.
const (
	CauseScopeUnnamed     UnknownCause = "scope-unnamed"
	CauseListScope        UnknownCause = "list-scope"
	CauseDocFileScope     UnknownCause = "doc-file-scope"
	CauseUnknownLine      UnknownCause = "unknown-line"
	CauseSeveralDatabases UnknownCause = "several-databases"
	CauseDumpsVersion     UnknownCause = "dumps-version"
	CauseTypeDatabases    UnknownCause = "type-databases"
	CauseSeveralShapes    UnknownCause = "several-shapes"

	CauseArgumentScope   UnknownCause = "argument-scope"
	CauseVanillaKey      UnknownCause = "vanilla-key"
	CauseNoScopeType     UnknownCause = "no-scope-type"
	CauseParameterScope  UnknownCause = "parameter-scope"
	CauseStartScope      UnknownCause = "start-scope"
	CauseUnlistedKey     UnknownCause = "unlisted-key"
	CauseArgumentKey     UnknownCause = "argument-key"
	CauseFieldFirst      UnknownCause = "field-first"
	CauseInferredKeys    UnknownCause = "inferred-keys"
	CauseSavedScopeType  UnknownCause = "saved-scope-type"
	CauseParameterKey    UnknownCause = "parameter-key"
	CauseBlockShape      UnknownCause = "block-shape"
	CauseRootScope       UnknownCause = "root-scope"
	CauseScopeBlock      UnknownCause = "scope-block"
	CauseAnyCaller       UnknownCause = "any-caller"
	CauseWidgetType      UnknownCause = "widget-type"
	CauseParameterValue  UnknownCause = "parameter-value"
	CauseValueDataCall   UnknownCause = "value-data-call"
	CauseEventTargetKey  UnknownCause = "event-target-key"
	CauseImageFolder     UnknownCause = "image-folder"
	CauseVanillaDatabase UnknownCause = "vanilla-database"
	CauseVanillaValues   UnknownCause = "vanilla-values"
	CauseNumberValue     UnknownCause = "number-value"
	CauseDataContext     UnknownCause = "data-context"
	CauseUnsupportedGame UnknownCause = "unsupported-game"

	CauseParameterType      UnknownCause = "parameter-type"
	CauseParameterGiven     UnknownCause = "parameter-given"
	CauseHolderParameters   UnknownCause = "holder-parameters"
	CauseChainScope         UnknownCause = "chain-scope"
	CauseChainStep          UnknownCause = "chain-step"
	CauseSavedScopeMissing  UnknownCause = "saved-scope-missing"
	CausePrefixDatabase     UnknownCause = "prefix-database"
	CausePrefixScope        UnknownCause = "prefix-scope"
	CauseDataCallStep       UnknownCause = "data-call-step"
	CauseUnregistered       UnknownCause = "unregistered"
	CauseUnregisteredBefore UnknownCause = "unregistered-before"
	CauseMacroRepeated      UnknownCause = "macro-repeated"
	CauseGUIEditor          UnknownCause = "gui-editor"
	CauseEventNamespaces    UnknownCause = "event-namespaces"

	CausePriorityTie     UnknownCause = "priority-tie"
	CauseEntryModePrefix UnknownCause = "entry-mode-prefix"
	CauseInject          UnknownCause = "inject"
	CauseReplacePath     UnknownCause = "replace-path"
)

// causes holds the sentence of each cause, as Health shows it to a modder. Each says what the
// engine does at that place, and why.
var causes = map[UnknownCause]string{
	CauseScopeUnnamed: "PMT does not check the scope after this, because the dumps name no one " +
		"scope type it leads to.",
	CauseListScope: "PMT does not check the scope inside this list, because the dumps do not name " +
		"the scope type of its items.",
	CauseDocFileScope: "PMT does not take the scope a doc file writes as root = character, because " +
		"it reads that line as a fact of the definition.",
	CauseUnknownLine: "PMT does not read this line of the dumps or of a doc file, because it is " +
		"written in a way PMT does not know: a Traits line, a placeholder, a type of value, or a " +
		"plain value in an example.",
	CauseSeveralDatabases: "PMT does not say which database these keys name, because the game's " +
		"own files write keys that several databases define, or keys of one block that name " +
		"different ones.",
	CauseDumpsVersion: "PMT does not know which version of the game the dumps describe, because " +
		"the dump files do not say which version wrote them.",
	CauseTypeDatabases: "PMT does not say which database the keys of this data type name, because " +
		"the words of its name fit several databases.",
	CauseSeveralShapes: "PMT does not say what this block holds, because the game's own files write " +
		"keys in it that belong in different blocks: effects, triggers, fields or modifiers.",

	CauseArgumentScope: "PMT does not check the scope inside the block of this effect or trigger, " +
		"because the dumps do not say what scope its keys are read in.",
	CauseVanillaKey: "PMT does not check the scope inside this block, because only the game's own " +
		"files write its key, and no source says what it does.",
	CauseNoScopeType: "PMT does not check the scope after this, because it leads to no scope type " +
		"the dumps name.",
	CauseParameterScope: "PMT does not check the scope inside the parameters of a call, because a " +
		"parameter is read only where the scripted definition writes it.",
	CauseStartScope: "PMT does not check the scope of this effect or trigger, because nothing " +
		"before it has moved the scope from the one its definition starts in, or the dumps list " +
		"no scope for it.",
	CauseUnlistedKey: "PMT does not report this key as unknown, because it reports a key only " +
		"inside a definition whose block's keys a firm source lists, and not where the game's own " +
		"files write the same block.",
	CauseArgumentKey: "PMT does not report this key, because a key in the block of an effect or a " +
		"trigger may be an argument the dumps do not list.",
	CauseFieldFirst: "PMT does not read this key as an event target, because a plain key given a " +
		"plain value is read as a field first.",
	CauseInferredKeys: "PMT does not report these keys as unknown definitions, because only the " +
		"game's own files suggest that the keys of this block name definitions.",
	CauseSavedScopeType: "PMT does not know the scope type of this saved scope, because it is " +
		"saved inside the block of an effect or a trigger.",
	CauseParameterKey: "PMT does not check this key or anything in its block, because a parameter " +
		"in it is filled in only when the scripted definition is called.",
	CauseBlockShape: "PMT does not check the scope inside this block, because nothing says what its " +
		"key is or what the block holds.",
	CauseRootScope: "PMT does not check the scope inside this definition, because no source says " +
		"what scope its script starts in.",
	CauseScopeBlock: "PMT does not check the scope of this effect or trigger, because it checks " +
		"scopes only in a block of effects or of triggers.",
	CauseAnyCaller: "PMT does not report this key as unknown, because the block it is written in " +
		"may call a scripted definition of any database.",
	CauseWidgetType: "PMT does not report this key as an unknown widget type, because the game " +
		"draws widget types that no file declares.",
	CauseParameterValue: "PMT does not check what this value names, because a parameter in it is " +
		"filled in only when the scripted definition is called.",
	CauseValueDataCall: "PMT does not check what this value names, because a data call is written " +
		"inside it, which the game fills in only when it runs.",
	CauseEventTargetKey: "PMT does not report this key as undefined, because it is written with an " +
		"event target, which leads to a definition only when the game runs.",
	CauseImageFolder: "PMT does not report this image as missing, because it may sit below a folder " +
		"the definition writes.",
	CauseVanillaDatabase: "PMT does not report this key as undefined, because only the game's own " +
		"files suggest which database this field's values name.",
	CauseVanillaValues: "PMT does not check this value, because only the game's own files say what " +
		"this field takes, or they write values here that do not fit it either.",
	CauseNumberValue: "PMT does not check this value as a number, because where a number goes the " +
		"game also reads a script value, or a trigger that returns one.",
	CauseDataContext: "PMT does not know the data type the data calls in this block start from, " +
		"because the dumps do not say what its datacontext returns.",
	CauseUnsupportedGame: "PMT does not read this file by any game's rules, because the schema is " +
		"of a game PMT does not support.",

	CauseParameterType: "PMT does not check what this parameter is given, because the key it is " +
		"written at takes a number or a choice, which need not fit every call.",
	CauseParameterGiven: "PMT does not report a missing parameter here, because the scripted " +
		"definition around this call has a parameter of the same name, which its own caller may " +
		"give.",
	CauseHolderParameters: "PMT does not report a missing parameter here, because it does not know " +
		"the parameters of the scripted definition around this call, which its own caller may give.",
	CauseChainScope: "PMT does not check this event target, because the scope it is written in is " +
		"not known.",
	CauseChainStep: "PMT does not check the rest of this chain, because a step before it could " +
		"not be followed.",
	CauseSavedScopeMissing: "PMT does not know the scope type of this saved scope, because " +
		"nothing before it in its definition saves it: whatever fires or calls the definition may.",
	CausePrefixDatabase: "PMT does not check the key after this event target's colon, because the " +
		"dumps do not say which database it names.",
	CausePrefixScope: "PMT does not check where this event target is written, because it follows " +
		"one written with a colon, as culture:norse, whatever scope the chain has reached.",
	CauseDataCallStep: "PMT does not check the rest of this data call, because a step before it " +
		"is no data function the dumps declare for the data type the call had reached.",
	CauseUnregistered: "PMT does not know what this data function returns, because the dumps " +
		"mark it [unregistered].",
	CauseUnregisteredBefore: "PMT does not check the rest of this data call, because the dumps " +
		"mark a data function before it [unregistered], so the data type it returns is not known.",
	CauseMacroRepeated: "PMT does not follow this data call, because the data binding it calls leads " +
		"back to itself.",
	CauseGUIEditor: "PMT does not check the files of the game's own GUI editor, because they call " +
		"data functions no dump lists.",
	CauseEventNamespaces: "PMT does not check this event's namespace against other files, because " +
		"it reads only the namespaces declared above the event in its own file.",

	CausePriorityTie: "PMT does not know which copy the game keeps, because two copies are tied " +
		"for the highest override priority and the game does not say which it keeps.",
	CauseEntryModePrefix: "PMT does not know which copy the game keeps, because a copy starts with " +
		"a word the game may read as an entry mode, in a folder whose definitions take none.",
	CauseInject: "PMT does not know which copy the game keeps, because no source says what " +
		"INJECT: does in this folder.",
	CauseReplacePath: "PMT does not know which copy the game keeps, because a mod later in the " +
		"load order has a replace_path for this folder, and no source says whether it skips " +
		"another mod's files.",
}

// Describe returns the cause's sentence, and "" for a cause PMT does not know.
func (c UnknownCause) Describe() string {
	return causes[c]
}

// ListCauses returns every cause, sorted.
func ListCauses() []UnknownCause {
	return slices.Sorted(maps.Keys(causes))
}

// A Fact is one thing a source says of a field, kept with the best source that says it.
type Fact[T any] struct {
	Value T

	// Source is SourceNone where no source states the fact.
	Source Source
}

// IsStated reports whether any source states the fact.
func (f Fact[T]) IsStated() bool {
	return f.Source != SourceNone
}

// Resolve sets the fact, unless it already holds a value from the same source or a better one.
func (f *Fact[T]) Resolve(value T, source Source) {
	if source.Outranks(f.Source) {
		*f = Fact[T]{Value: value, Source: source}
	}
}

// Take resolves the fact with what another fact states, if anything.
func (f *Fact[T]) Take(other Fact[T]) {
	if other.IsStated() {
		f.Resolve(other.Value, other.Source)
	}
}

// A ValueType is the type of value a field takes.
type ValueType string

// The types of value.
const (
	ValueTypeUnknown ValueType = "unknown"
	ValueTypeBoolean ValueType = "boolean"
	ValueTypeNumber  ValueType = "number"
	ValueTypeDate    ValueType = "date"
	ValueTypeText    ValueType = "text"

	// ValueTypeReference is the key of a definition in the field's database, as brave in
	// has_trait = brave.
	ValueTypeReference ValueType = "reference"

	// ValueTypeEventTarget is an event target that leads to a scope of the expected type, as
	// root.father. Where the field also names a database, a definition's key fits too.
	ValueTypeEventTarget ValueType = "event-target"

	// ValueTypeChoice is one of a fixed list of values.
	ValueTypeChoice ValueType = "choice"

	ValueTypeColor    ValueType = "color"
	ValueTypeBlock    ValueType = "block"
	ValueTypeDataCall ValueType = "data-call"
)

// An Expected is what a field's value must be.
type Expected struct {
	ValueType ValueType `json:"valueType"`

	// Database is the database a reference names, or an event target may name, and "" for none.
	Database string `json:"database,omitempty"`

	// Scope is the scope type an event target must lead to, and "" for any.
	Scope string `json:"scope,omitempty"`

	Choices []string `json:"choices,omitempty"`

	// Values is whether a script value may stand where a number is expected.
	Values bool `json:"values,omitempty"`

	// Nested is whether a definition nested in one of the database's own fits too, as a policy
	// inside an EU5 law.
	Nested bool `json:"nested,omitempty"`

	// Stem is the key the value stands for, with %s for the value, as CK3's activity log reads
	// <value>_title. It is "" where the value is the key itself.
	Stem string `json:"stem,omitempty"`
}

// MatchValue reports whether a value, as written, fits what a field expects. A color or a block
// never fits a value written alone, and a type of value with no check of its own fits anything.
func (s *Schema) MatchValue(expected Expected, text string) bool {
	unquoted := strings.Trim(text, `"`)
	switch expected.ValueType {
	case ValueTypeBoolean:
		return IsBoolean(text)

	case ValueTypeNumber:
		return jomini.Classify(text) == jomini.TokenNumber

	case ValueTypeDate:
		_, ok := jomini.ParseGameDate(text)

		return ok

	case ValueTypeChoice:
		declared := s.Databases[expected.Database]
		folds := declared != nil && declared.IsCaseless()

		return slices.ContainsFunc(expected.Choices, func(choice string) bool {
			return choice == unquoted || folds && strings.EqualFold(choice, unquoted)
		})

	case ValueTypeReference:
		return jomini.Classify(unquoted).IsIdentifier()

	case ValueTypeEventTarget:
		return s.IsEventTarget(unquoted) || expected.Database != "" && jomini.Classify(unquoted).IsIdentifier()

	case ValueTypeColor, ValueTypeBlock:
		return false

	case ValueTypeText:
		return text != unquoted || jomini.Classify(text).IsIdentifier()

	case ValueTypeDataCall:
		_, ok := jomini.ParseBracketed(unquoted, 0)

		return ok
	}

	return true
}

// A Vanilla is what the game's own files write at a field, counted.
type Vanilla struct {
	// Count is how often the field is written, and Blocks how often as a block.
	Count  int
	Blocks int

	// Values counts each value written.
	Values map[string]int
}

// A Requirement is whether a definition must write a field.
type Requirement string

// The requirements.
const (
	RequirementOptional Requirement = "optional"
	RequirementAlways   Requirement = "always"

	// RequirementConditional is a field required only under a condition a doc file states.
	RequirementConditional Requirement = "conditional"
)

// Facts are every fact the sources state of one field.
type Facts struct {
	Value       Fact[Expected]
	Shape       Fact[Shape]
	Required    Fact[Requirement]
	Default     Fact[string]
	Description Fact[string]

	// Keys is the database the keys of the field's block name, as the keys of a culture's
	// opinions block name cultures.
	Keys Fact[string]

	// Cause is why the schema's build holds back a fact a source gave of the field, or one the
	// game's own files show: a line of the dumps or a doc file it could not read, or keys that
	// name several databases. It is "" where the build held back none.
	Cause UnknownCause
}

// A Field is one key a definition may write, with what it takes and the fields inside it. A
// database's root field is a whole definition's block.
type Field struct {
	// Children are the fields inside it by key. jomini.NumberKey stands for any number and AnyKey
	// for any key.
	Children map[string]*Field

	Facts

	// Source is the best source that declares the field.
	Source Source

	// Weighted is whether the key is a number that gives its chance among its siblings, as in an
	// on_action's random_events.
	Weighted bool

	// Plain is whether the key is a field of its own in a block whose keys a source says name
	// definitions: the database defines no such key in the game's files, as icon in an EU5
	// production method.
	Plain bool

	Vanilla Vanilla
}

// Take resolves each of the field's facts with the given ones, and takes their cause where the
// field has none. It leaves out Keys, which only the count of the game's own files states.
func (f *Field) Take(other Facts) {
	f.Value.Take(other.Value)
	f.Shape.Take(other.Shape)
	f.Required.Take(other.Required)
	f.Default.Take(other.Default)
	f.Description.Take(other.Description)
	f.Cause = cmp.Or(f.Cause, other.Cause)
}

// BuildChild returns the field inside this one for a key, adding it where it is missing. A field
// with no source yet takes the given one.
func (f *Field) BuildChild(key string, source Source) *Field {
	if f.Children == nil {
		f.Children = map[string]*Field{}
	}

	if f.Children[key] == nil {
		f.Children[key] = &Field{}
	}

	child := f.Children[key]
	child.Source = cmp.Or(child.Source, source)

	return child
}

// FindChild returns the field inside this one for a key. It is safe on a nil field.
func (f *Field) FindChild(key string) *Field {
	if f == nil {
		return nil
	}

	return f.Children[key]
}

// FindNumberChild returns the field inside this one for a key, else the field for any number where
// the key is a number or a date.
func (f *Field) FindNumberChild(key string, tokenClass jomini.TokenClass) *Field {
	if child := f.FindChild(key); child != nil || !tokenClass.IsNumberKey() {
		return child
	}

	return f.FindChild(jomini.NumberKey)
}

// FindAnyChild returns what FindNumberChild does, else the field for any key.
func (f *Field) FindAnyChild(key string, tokenClass jomini.TokenClass) *Field {
	return cmp.Or(f.FindNumberChild(key, tokenClass), f.FindChild(AnyKey))
}

// NamesDatabase reports whether the field's value is the key of a definition.
func (f *Field) NamesDatabase() bool {
	return f != nil && f.Value.Value.NamesDatabase()
}

// A Definition is a definition the schema itself knows: an effect, a trigger, an event target, a
// scope type, a modifier or an on_action from the dumps, or a scripted definition, a modifier type
// or an event namespace from the game's files. Every other definition is known only to the index.
type Definition struct {
	// Database is "" for a widget type the game draws itself.
	Database string

	Key string

	// Description is its hover text from the dumps or a doc file.
	Description string

	// Example is the block the dumps write for it, and "" for none.
	Example string

	// Field is what it takes: an effect's or a trigger's keys and value, or the key after an event
	// target's colon. It is nil where no source says.
	Field *Field

	// Both is the keys of an effect and a trigger of one key together, for a block that may hold
	// either. It is nil for a key that is not both or whose two share one Field, and empty where
	// neither has keys.
	Both *Field

	// Scopes are the scope types it may be written in, none for any. Target is the scope type it
	// leads to, or an on_action's scope, and "" for none.
	Scopes []string
	Target string

	// Hardcoded is whether the game fires an on_action from its own code.
	Hardcoded bool

	// Saves holds, for each parameter its body saves a scope under, the event target that reads
	// the scope back: scope for save_scope_as = $TARGET$.
	Saves map[string]string

	// BaseDataCall is the data call a widget type writes as its datacontext. A widget of the type
	// starts its own data calls there unless it writes one.
	BaseDataCall *jomini.DataCall

	// Path and Line are where the dumps declare it, lines from 1. They are empty for a definition
	// from the shipped backup or a row.
	Path string
	Line int

	// StarDatabases lists, for a star key, the databases whose keys fill the star, as in
	// has_relation_*. StarKeys lists, for a plain key, the star keys it fits.
	StarDatabases []string
	StarKeys      []*Definition

	// ArgumentKey is the key an argument in parentheses stands for, as in
	// aptitude(court_jester_court_position), and "" for none.
	ArgumentKey string

	// Prefixed is whether an event target takes a key after a colon, as scope:x. Wild is whether
	// the dumps call the event target a wild card.
	Prefixed, Wild bool

	// Iterates is whether an effect or a trigger runs its block on each item of a list whose scope
	// type the dumps do not name.
	Iterates bool

	// Runs is whether triggers or effects run in a scope type.
	Runs bool
}

// A Database is one database: the fields its definitions may write and the rules that hold for it.
type Database struct {
	Name string

	// Definitions are the definitions the schema itself knows, by key, in lower case where the
	// database ignores case.
	Definitions map[string]*Definition

	// Keys are the keys of Definitions, sorted. StarKeys are the definitions with a * in their
	// key, sorted.
	Keys     []string
	StarKeys []*Definition

	// Nested are the databases written inside this one's definitions, as a law's policies.
	Nested []string

	// Field is one definition's block.
	Field *Field

	// Declaration is the zero Declaration where no row names the database.
	Declaration Declaration

	WinnerRule WinnerRule

	// DocFile is the doc file its description came from, else the first about the whole database,
	// and "" for none.
	DocFile string
}

// IsCaseless reports whether the database's keys match in any letter case.
func (d *Database) IsCaseless() bool {
	return d.Declaration.FoldsCase
}

// Declares reports whether a row, the dumps or a doc file list a key as a field, given the keys of
// the blocks around it in a definition. Such a key never opens a nested definition.
func (d *Database) Declares(holders []string, key string) bool {
	block := d.Field
	for _, holder := range holders {
		block = block.FindChild(holder)
	}

	child := block.FindChild(key)

	return child != nil && child.Source.Declares()
}

// A DumpsHolder is what holds the dumps a schema was built from.
type DumpsHolder string

// The holders of the dumps. The zero DumpsHolder is none: no dumps were read.
const (
	DumpsInstall DumpsHolder = "install"

	// DumpsDigest is a game's Modding Co-op digest, read where the install's dumps are missing or
	// stale and the digest has the version's.
	DumpsDigest DumpsHolder = "digest"

	// DumpsShipped is PMT's own backup.
	DumpsShipped DumpsHolder = "shipped"
)

// A DumpsState is where the dumps a schema was built from came from, and how fresh they are.
type DumpsState struct {
	Holder DumpsHolder `json:"holder"`

	WrittenAt time.Time `json:"writtenAt"`

	// Stale is whether a dump file is older than the install's last update.
	Stale bool `json:"stale"`

	// Version is the game version the dumps were written for, and the empty version where it is
	// not known. Current is whether they describe the installed version: the install's own dumps
	// that are not stale, or the digest's or the shipped backup's of that version.
	Version game.Version `json:"version"`
	Current bool         `json:"current"`

	// Folders are the folders read, none for the shipped backup.
	Folders []string `json:"folders"`
}

// A Schema is the language of one game version, built from the dumps, the doc files and the game's
// own files.
type Schema struct {
	Game game.ID

	// Version is the install's version, and the empty version where it is not known.
	Version game.Version

	Dumps DumpsState

	Databases map[string]*Database

	// Setups are the start setup folders the game's bookmarks name, without the stage folder. They
	// are none for a game with a single start.
	Setups []string

	// VanillaDefinitions are what each of the game's own files defines for other files to call,
	// kept so that a workspace's winners weigh the game's copies of a key against its mods'.
	VanillaDefinitions []FileDefinitions

	// Callees holds, for each caller (a block of triggers, effects or a value, or a GUI key), the
	// databases it may call.
	Callees map[string][]string

	// CustomLocalizations are the customizable localizations the dumps list, defined or not.
	CustomLocalizations map[string]bool

	// DataTypes are the data types the dumps declare, by key.
	DataTypes map[string]DataType

	// TypeDatabases holds, by the words of a data type's name, the database of the keys it stands
	// for: "government type" gives governments. It holds "" where several databases share the
	// words and none is at the top.
	TypeDatabases map[string]string

	// InlineDatabases holds, by each key that declares a definition inside an events file, as
	// scripted_effect, that definition's database.
	InlineDatabases map[string]string

	// UnlistedDataCalls are the data call steps, as Type.step, that the game's own text writes
	// though no dump declares them.
	UnlistedDataCalls map[string]bool

	// Lists, Events, OnActions, Messages, Concepts, ModifierTypes, Effects and Values name the
	// databases of those types of definition. Each is "" for a game without one.
	Lists         string
	Events        string
	OnActions     string
	Messages      string
	Concepts      string
	ModifierTypes string
	Effects       string
	Values        string

	// FireDatabases are the databases whose definitions fire one another.
	FireDatabases []string
}

// FindDatabase returns the database of a file: the one whose folder is the file's own, or the
// nearest folder above it. A file in a start's folder is the setup database's, which no folder has
// by its own name.
func (s *Schema) FindDatabase(file files.File) (*Database, bool) {
	setup := s.Databases[ToDatabase(SetupFolder)]
	for folder := file.PathBelowStage(); folder != "."; folder = path.Dir(folder) {
		if setup != nil && slices.Contains(s.Setups, folder) {
			return setup, true
		}

		database, ok := s.Databases[ToDatabase(folder)]
		if ok && database != setup && database.Declaration.Folder == folder {
			return database, true
		}
	}

	return nil, false
}

// LookupType returns the type of a database's definitions. It returns false for a database of no
// type of its own, and for one the schema does not have.
func (s *Schema) LookupType(database string) (DatabaseType, bool) {
	declared := s.Databases[database]
	if declared == nil {
		return "", false
	}

	return declared.Declaration.DatabaseType, declared.Declaration.DatabaseType != ""
}

// A dumpClass is the name the dumps give a database's class, as CTraitDatabase.
type dumpClass string

// classDatabases holds the folder of the database of each dump class whose words alone do not lead
// to it, as CK3's dumps write them.
var classDatabases = map[dumpClass]string{
	"CCourtPositionTypesDatabase":        "court_positions/types",
	"CCultureInnovationTypeDatabase":     "culture/innovations",
	"CCultureTraditionDatabase":          "culture/traditions",
	"CTravelPointOfInterestTypeDatabase": "travel/point_of_interest_types",
}

// FindDatabaseByClass returns the database a dump class stands for, as CTraitDatabase stands for
// traits.
func (s *Schema) FindDatabaseByClass(dumpClassName string) (*Database, bool) {
	stem := strings.TrimPrefix(dumpClassName, "C")
	if strings.HasSuffix(strings.ToLower(stem), "database") {
		stem = stem[:len(stem)-len("database")]
	}

	databaseName, _ := s.ResolveTypeDatabase(stem)
	if folder, listed := classDatabases[dumpClass(dumpClassName)]; listed {
		databaseName = ToDatabase(folder)
	}

	database := s.Databases[databaseName]

	return database, database != nil
}

// ResolveTypeDatabase returns the database of the keys a data type stands for, as governments for
// GovernmentType. It returns "" where no database fits the type's words, and "" with the cause
// where several do.
func (s *Schema) ResolveTypeDatabase(dataType string) (string, UnknownCause) {
	phrase := ToPhrase(dataType)
	database, ok := s.TypeDatabases[phrase]
	if stem, isType := strings.CutSuffix(phrase, " type"); !ok && isType {
		database, ok = s.TypeDatabases[stem]
	}

	if ok && database == "" {
		return "", CauseTypeDatabases
	}

	return database, ""
}

// definitionDatabases are the databases a key is looked up in as a definition of the dumps, in the
// order tried.
var definitionDatabases = []string{DumpEffects, DumpTriggers, DumpEventTargets}

// ListDefinitionDatabases returns the databases of effects, triggers and event targets, in the
// order a key is looked up in them.
func ListDefinitionDatabases() []string {
	return slices.Clone(definitionDatabases)
}

// LookupDefinition returns a database's definition of a key, as written or else in lower case.
func (s *Schema) LookupDefinition(database, key string) (*Definition, bool) {
	declared := s.Databases[database]
	if declared == nil {
		return nil, false
	}

	definition, ok := declared.Definitions[key]
	if !ok {
		definition, ok = declared.Definitions[strings.ToLower(key)]
	}

	return definition, ok
}

// ListKeys returns the keys of a database's definitions, sorted.
func (s *Schema) ListKeys(database string) []string {
	if declared := s.Databases[database]; declared != nil {
		return declared.Keys
	}

	return nil
}

// FindDefinition returns the effect, the trigger or the event target a key names, from the first
// of their databases that has it.
func (s *Schema) FindDefinition(key string) (*Definition, bool) {
	for _, database := range definitionDatabases {
		if definition, ok := s.LookupDefinition(database, key); ok {
			return definition, true
		}
	}

	return nil, false
}

// DeclaresModifier reports whether the dumps list a modifier of the key.
func (s *Schema) DeclaresModifier(key string) bool {
	modifiers := s.Databases[DumpModifiers]

	return modifiers != nil && modifiers.Definitions[key] != nil
}

// ModifierDatabase returns the database that says how the game's modifiers are written: the
// modifier types in Vic3 and EU5, the modifier formats in CK3.
func (s *Schema) ModifierDatabase() string {
	if s.ModifierTypes != "" {
		return s.ModifierTypes
	}

	return modifierFormats
}

// FindKeyCall reads a key written with one argument in parentheses, as squared_distance(root),
// and returns the step and the effect, trigger or event target it calls. An event target that
// takes a key after its colon takes it in parentheses too. The base is where the key starts in its
// file, and the step's spans are the file's.
func (s *Schema) FindKeyCall(key string, base int) (jomini.DataCallStep, *Definition, bool) {
	step, ok := jomini.ParseParenthesized(key, base)
	if !ok {
		return jomini.DataCallStep{}, nil, false
	}

	definition, ok := s.FindDefinition(step.Text)
	if !ok {
		definition, ok = s.LookupPrefixed(step.Text)
	}

	return step, definition, ok
}

// ListStarKeys returns the star keys of a database that a key fits, as has_relation_* for
// has_relation_rival. A key the dumps declare has them listed. For any other key they are the ones
// whose star the fewest letters fill, of one key. A key with no underscore fits none: every star
// key the dumps write joins its star to its words with one, as CK3's
// *_court_position_holder.
func (s *Schema) ListStarKeys(database, key string) []*Definition {
	declared := s.Databases[database]
	key = strings.ToLower(key)
	if declared == nil || !strings.Contains(key, "_") {
		return nil
	}

	if definition := declared.Definitions[key]; definition != nil {
		return definition.StarKeys
	}

	var fitting []*Definition
	minLength := len(key)
	for _, starKey := range declared.StarKeys {
		start, end, fits := starKey.MatchStar(key)
		switch {
		case !fits:
		case end-start < minLength:
			fitting, minLength = []*Definition{starKey}, end-start
		case end-start == minLength && len(fitting) > 0 && starKey.Key == fitting[0].Key:
			fitting = append(fitting, starKey)
		}
	}

	return fitting
}

// MatchStar returns where the part of a lower-case key that fills the star of a star key starts
// and ends. It reports false where the key does not fit around the star, or the part is empty or
// holds a dot.
func (d *Definition) MatchStar(key string) (start, end int, fits bool) {
	prefix, suffix, _ := strings.Cut(d.Key, "*")
	start, end = len(prefix), len(key)-len(suffix)
	fits = end > start && !strings.Contains(key[start:end], ".") && strings.HasPrefix(key, prefix) &&
		strings.HasSuffix(key, suffix)

	return start, end, fits
}

// JoinNested returns the key of a nested definition, as NAI|X for the define X of the group NAI.
// It returns the key alone where the database has no separator or nothing holds the definition.
func (s *Schema) JoinNested(database, holder, key string) string {
	separator := s.findSeparator(database)
	if separator == "" || holder == "" {
		return key
	}

	return holder + separator + key
}

// SplitNested returns a nested definition's own key, as X from NAI|X.
func (s *Schema) SplitNested(database, nested string) string {
	separator := s.findSeparator(database)
	if _, key, ok := strings.Cut(nested, separator); ok && separator != "" {
		return key
	}

	return nested
}

// findSeparator returns what joins a nested key to its holder's, as | in NAI|X. It is "" for a
// database that is not nested, or whose parent writes none.
func (s *Schema) findSeparator(database string) string {
	parent, _, nested := strings.Cut(database, ".")
	if holder := s.Databases[parent]; nested && holder != nil {
		return holder.Declaration.Separator
	}

	return ""
}

// DeclareWidgets adds widget types to the ones the schema knows, each a definition with no
// database and no fields.
func (s *Schema) DeclareWidgets(widgets []string) {
	types := s.Databases[GUIWidgetTypes]
	if types == nil {
		return
	}

	if types.Definitions == nil {
		types.Definitions = map[string]*Definition{}
	}

	for _, widget := range widgets {
		types.Definitions[widget] = &Definition{Key: widget}
	}
}

// scriptCallers and guiCallers are the callers a key in a script file and in a GUI file calls
// from, in the order they are tried.
var (
	scriptCallers = []string{CallEffect, CallTrigger, CallValue}
	guiCallers    = []string{GUIBlockCalls, GUITemplateCalls, GUIWidgetTypeCalls}
)

// FindScripted returns the definition a key calls in a file of the given format, and the caller
// that finds it. Script never finds a GUI type, nor a GUI file a scripted effect.
func (s *Schema) FindScripted(winners map[string]*Definition, key string, format files.Format) (*Definition, string, bool) {
	callers := scriptCallers
	if format == files.FormatGUI {
		callers = guiCallers
	}

	for _, caller := range callers {
		if callee := s.LookupCall(winners, caller, key); callee != nil {
			return callee, caller, true
		}
	}

	return nil, "", false
}

// LookupCall returns the definition a key calls from one caller, as a key in a block of effects
// does: the first database the caller calls that defines the key. It returns nil for none.
func (s *Schema) LookupCall(winners map[string]*Definition, caller, key string) *Definition {
	for _, database := range s.Callees[caller] {
		if callee, ok := s.LookupScripted(winners, database, key); ok {
			return callee
		}
	}

	return nil
}

// LookupScripted returns a database's scripted definition of a key: the workspace's winner where
// the given winners, by database and key as database:key, have the key, else the game's own. A
// winner of nil is a key the workspace leaves with no copy.
func (s *Schema) LookupScripted(winners map[string]*Definition, database, key string) (*Definition, bool) {
	declared := s.Databases[database]
	if declared == nil {
		return nil, false
	}

	if declared.IsCaseless() {
		key = strings.ToLower(key)
	}

	if winner, isModded := winners[database+":"+key]; isModded {
		return winner, winner != nil
	}

	definition, ok := declared.Definitions[key]

	return definition, ok
}

// ToWinnerKey returns the key the winners keep a definition under, as LookupScripted reads them:
// its database, a colon and its key, in lower case where the database ignores case.
func (s *Schema) ToWinnerKey(database, key string) string {
	if declared := s.Databases[database]; declared != nil && declared.IsCaseless() {
		key = strings.ToLower(key)
	}

	return database + ":" + key
}

// FileDefinitions are what one file defines for other files to call.
type FileDefinitions struct {
	File files.File

	// Copies are its definitions that a call finds by key: scripted definitions, and a GUI file's
	// types, templates and blocks.
	Copies []ScriptedCopy

	// Definitions are its modifier types and event namespaces, which no winner rule picks among.
	Definitions []*Definition

	// Widgets are the widget types it defines and the ones those are built on.
	Widgets []string
}

// A ScriptedCopy is one copy of a definition that a call finds by key, as one file defines it.
type ScriptedCopy struct {
	Copy Copy

	// Definition is its summary, which a call reads in place of its body. Its Field, the
	// parameters, is nil where the database's definitions take none.
	Definition *Definition

	Arguments []ParameterArgument
}

// A ParameterArgument is a parameter that a scripted definition's body gives as an argument of
// another call: other_effect = { TARGET = $WHO$ } gives WHO as TARGET.
type ParameterArgument struct {
	Callee    string
	Argument  string
	Parameter string
}

// WalkField calls a function for every field below the given one: a field before the fields inside
// it, and siblings in the order of their keys.
func WalkField(field *Field, visit func(key string, child *Field)) {
	for _, key := range slices.Sorted(maps.Keys(field.Children)) {
		child := field.Children[key]
		visit(key, child)
		WalkField(child, visit)
	}
}

// IsStartDatabase reports whether a database is the setup database or one nested in it, whose
// keys each start keeps copies of its own.
func IsStartDatabase(database string) bool {
	setup := ToDatabase(SetupFolder)

	return database == setup || strings.HasPrefix(database, setup+".")
}

// ToPhrase returns a name such as GovernmentType or government_type as lower-case words:
// government type.
func ToPhrase(text string) string {
	var phrase strings.Builder
	var previous rune
	for _, r := range text {
		if unicode.IsUpper(r) && (unicode.IsLower(previous) || unicode.IsDigit(previous)) {
			phrase.WriteByte(' ')
		}

		if r == '_' {
			r = ' '
		}

		phrase.WriteRune(unicode.ToLower(r))
		previous = r
	}

	return phrase.String()
}

// JoinList returns texts joined as in a sentence, the last two by the given conjunction: "A",
// "A and B" or "A, B and C". It returns "" for none.
func JoinList(texts []string, conjunction string) string {
	if len(texts) < 2 {
		return strings.Join(texts, "")
	}

	return strings.Join(texts[:len(texts)-1], ", ") + " " + conjunction + " " + texts[len(texts)-1]
}
