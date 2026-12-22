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
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"iter"
	"maps"
	"math"
	"path"
	"slices"
	"strings"

	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/jomini"
)

// A Schema is the language of one game version.
type Schema struct {
	Game    install.ID `json:"game" yaml:"-"`
	Version string     `json:"version" yaml:"-"`

	// Hash is the hash of all the schema was built from. Two schemas of one hash are the same.
	Hash string `json:"hash" yaml:"-"`

	// Databases holds each database by its key, which is its name: the game's own word for it, as
	// traits, or the name of the list the dumps declare it in, as effects.
	Databases map[string]*Database `json:"databases"`

	// TitleFields, DescriptionFields and IconFields are the keys a definition writes its title's
	// localization key, its description's and its texture under, the first that is written.
	TitleFields       []string `json:"titleFields" yaml:"title_fields"`
	DescriptionFields []string `json:"descriptionFields" yaml:"description_fields"`
	IconFields        []string `json:"iconFields" yaml:"icon_fields"`

	// WinnerRule is the winner rule of a database whose row writes none, and
	// LocalizationWinnerRule that of a localization key, where it is not WinnerRule.
	WinnerRule             string `json:"winnerRule" yaml:"winner_rule"`
	LocalizationWinnerRule string `json:"localizationWinnerRule,omitempty" yaml:"localization_winner_rule"`

	// EntryModes are the game's entry modes, in the order it applies them. It is empty for a game
	// that reads none.
	EntryModes []EntryMode `json:"entryModes,omitempty" yaml:"-"`

	// EntryModesFolder is the folder whose databases take every entry mode, and
	// EntryModesWinnerRule the winner rule of a database that takes them, where the game has one.
	EntryModesFolder     string `json:"entryModesFolder,omitempty" yaml:"entry_modes_folder"`
	EntryModesWinnerRule string `json:"entryModesWinnerRule,omitempty" yaml:"entry_modes_winner_rule"`

	// EmptyValues are the values that say a key names no definition, as none in holding = none.
	EmptyValues []string `json:"emptyValues" yaml:"empty_values"`

	// DefinesFolder is the folder of the game's defines, below a stage.
	DefinesFolder string `json:"definesFolder" yaml:"defines_folder"`

	// NamespaceKey is the key a file declares a namespace under, above the events it defines.
	NamespaceKey string `json:"namespaceKey" yaml:"namespace_key"`

	// Leads holds what a statement defines where a lead stands before it, by the lead, as template
	// in template x { }.
	Leads map[string]Lead `json:"leads"`

	// Placeholders holds the key of the database each placeholder of the dumps' modifiers stands
	// for, by the placeholder, as TERRAIN_TYPE in $TERRAIN_TYPE$_advantage.
	Placeholders map[string]string `json:"placeholders,omitempty"`

	// Severities are the severities of a finding, the worst first, and Checks holds each check PMT
	// makes, by its id.
	Severities []Label           `json:"severities"`
	Checks     map[string]*Check `json:"checks"`

	// CopyStates and KeyStates hold the words for each state of a copy and of a key in a load
	// order, and WinnerReasons those for why the winner wins, by its id.
	CopyStates    map[string]Label `json:"copyStates" yaml:"copy_states"`
	KeyStates     map[string]Label `json:"keyStates" yaml:"key_states"`
	WinnerReasons map[string]Label `json:"winnerReasons" yaml:"winner_reasons"`

	// UnknownCauses holds, by its id, the words for each cause a scope or a key is not known by.
	UnknownCauses map[string]string `json:"unknownCauses" yaml:"unknown_causes"`

	// HoverCardWords holds what a hover card calls each word that is no definition of a database,
	// by the word's id, as keyword. HoverCardFacts are the facts a card lists, in their order, each
	// with the sentence PMT says it in where the game gives the fact no words.
	HoverCardWords map[string]string `json:"hoverCardWords" yaml:"hover_card_words"`
	HoverCardFacts []Label           `json:"hoverCardFacts" yaml:"hover_card_facts"`

	// ValueLabels holds what a hover card says a key takes, and BlockLabels what it says the key's
	// block holds, each by the Value of the key's field.
	ValueLabels map[string]string `json:"valueLabels" yaml:"value_labels"`
	BlockLabels map[string]string `json:"blockLabels" yaml:"block_labels"`

	// Differences holds the sentence for each thing a game version does to a key or a file, as
	// added, with braces as a check's has.
	Differences map[string]string `json:"differences"`

	// WikiTopics are the topics of the game's wiki whose pages belong to a file, beside the pages
	// of the file's database.
	WikiTopics []WikiTopic `json:"wikiTopics" yaml:"wiki_topics"`

	// DumpsStates holds the words for each state of the dumps a schema is built from.
	DumpsStates map[DumpsState]Label `json:"dumpsStates" yaml:"dumps_states"`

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

// ScriptedLists holds the lists a mod may make. Its star keys, as any_%s, fit every word that runs
// through a list, whatever makes it.
const ScriptedLists = "scripted_lists"

// The databases a GUI file defines in. The fields of GUITypes are what a widget writes: those
// PMT's facts say the value of, and each key vanilla writes before a block that is no type's. Any
// other key before a block is a type.
const (
	GUITypes     = "gui_types"
	GUITemplates = "gui_templates"

	// TextFormatting holds the formats a text is written in, as #weak, and TextIcons the icons
	// written in one, as @gold_icon!.
	TextFormatting = "textformatting"
	TextIcons      = "texticon"
)

// Words the dumps write that stand for more than one key.
const (
	// CaseKey is the key the dumps write for a case of a switch. A key written in a switch's
	// block that is none of the block's own is a case, and takes what CaseKey takes.
	CaseKey = "case_n"

	// NumberScopeType is the scope type the dumps give an event target that leads to a number.
	NumberScopeType = "value"

	// GlobalDataType is the data type a data function belongs to where it is called on nothing.
	GlobalDataType = "Global"
)

// KeyPlace is where a definition's key stands in a star key, in a localization key and in a
// texture's path that name it, as in trait_%s.
const KeyPlace = "%s"

// An EntryMode is one word the game reads before a definition's key and a colon, as REPLACE in
// REPLACE:brave, with what it does.
type EntryMode struct {
	Key string `json:"key" yaml:"-"`

	// Found is what it does to a definition that exists: added, its contents put at the end of the
	// definition, or replaced. Missing is what comes of it where none exists: created, ignored or
	// error.
	Found   string `json:"found"`
	Missing string `json:"missing"`
}

// A Lead is what a statement defines where one word stands before it.
type Lead struct {
	Database string `json:"database"`

	// Local is whether the definition is known in its own file alone.
	Local bool `json:"local,omitempty"`
}

// A Database is one list of named things the game keeps by key, and what a definition of it holds.
type Database struct {
	// Field is its key, which is its name, and in Fields the keys a definition's block holds.
	Field `yaml:",inline"`

	// Label is what PMT calls it, as a sentence writes it: its key in plain words, as scripted
	// effects, which a row of PMT's facts gives where the key alone misleads, as game rule
	// settings. SingularLabel is what one of its definitions is called, as scripted effect, which a
	// row gives where English's endings do not, as coat of arms.
	Label         string `json:"label" yaml:"label"`
	SingularLabel string `json:"singularLabel" yaml:"singular_label"`

	// Folder is where its files are below a stage, with the folders below it where Subfolders is
	// set. File is the one file that is the database, in place of Folder: a script file, or a
	// table file whose every row defines its first column. A list of the dumps has neither.
	Folder     string `json:"folder,omitempty"`
	Subfolders bool   `json:"subfolders,omitempty"`
	File       string `json:"file,omitempty"`

	// NestedIn are the blocks its definitions are written in, each a path of the blocks' keys from
	// the file's top, as colors and */dialects are. A * is any one key, "" the file's top, and **
	// the file's top and the block of every definition written there, at any depth. Where it is
	// empty, a database with files of its own is written at the file's top.
	NestedIn []string `json:"nestedIn,omitempty" yaml:"nested_in"`

	// KeyedBy is what gives a definition its key where its statement's key does not: the key of
	// the field that holds it, or one of the constants below.
	KeyedBy string `json:"keyedBy,omitempty" yaml:"keyed_by"`

	// SetsUp is the key of the database whose definitions these hold the history or the setup of,
	// each that of its own key, as titles does for landed_titles.
	SetsUp string `json:"setsUp,omitempty" yaml:"sets_up"`

	// ReadBy is the key of the database whose definitions each name the folder of these files the
	// game reads for them, as a bookmark of Europa Universalis V names its setup's.
	ReadBy string `json:"readBy,omitempty" yaml:"read_by"`

	// TakenAs is the key of the database in whose place a definition of this one may be named, as
	// a trait group is where a trait is.
	TakenAs string `json:"takenAs,omitempty" yaml:"taken_as"`

	// TextOnly is whether the game's texts alone name its definitions, as they do a game concept:
	// a value of script that is the key of one is a word of its own.
	TextOnly bool `json:"textOnly,omitempty" yaml:"text_only"`

	// AnyCase is whether a definition's key may be written in any letter case, as Victoria 3's
	// province x90A080 is in p:x90a080.
	AnyCase bool `json:"anyCase,omitempty" yaml:"any_case"`

	// NeedsNamespace is whether a file of it declares a namespace above its definitions, whose keys
	// each begin with it, as an event's does.
	NeedsNamespace bool `json:"needsNamespace,omitempty" yaml:"needs_namespace"`

	// PriorityField is the key a definition writes its override priority under.
	PriorityField string `json:"priorityField,omitempty" yaml:"priority_field"`

	// PriorityJoinsDated is whether the copy with the highest priority replaces the definition's
	// own fields alone, and the game joins what every copy's dated blocks write.
	PriorityJoinsDated bool `json:"priorityJoinsDated,omitempty" yaml:"priority_joins_dated"`

	// SubgroupField is the key a definition writes the subgroup it is listed under, as a
	// building's building_group is. A database whose files declare a namespace has a subgroup for
	// each namespace.
	SubgroupField string `json:"subgroupField,omitempty" yaml:"subgroup_field"`

	// ScopeField is the key a definition writes the scope its script starts in under, and
	// ScopeValues the scope type each value of that key gives, where the value is not the scope
	// type itself. A definition that writes none starts in the database's OutputScopes.
	ScopeField  string            `json:"scopeField,omitempty" yaml:"scope_field"`
	ScopeValues map[string]string `json:"scopeValues,omitempty" yaml:"scope_values"`

	// TitleKey and DescriptionKey are the localization keys of a definition's title and
	// description, with KeyPlace where the definition's key stands, as trait_%s. Each is set only
	// where the definition's own fields and its own key do not name them.
	TitleKey       string `json:"titleKey,omitempty" yaml:"title_key"`
	DescriptionKey string `json:"descriptionKey,omitempty" yaml:"description_key"`

	// TextKeys are the localization keys the game works out for a definition's other texts, each
	// by the key of the field that may name another, with KeyPlace where the definition's key
	// stands: a decision's selection_tooltip is %s_tooltip.
	TextKeys map[string]string `json:"textKeys,omitempty" yaml:"text_keys"`

	// Icon is the path of a definition's texture, with KeyPlace where the definition's key stands.
	Icon string `json:"icon,omitempty"`

	// WinnerRule says which copy of a key the game uses. It is "" for a list of the dumps, and
	// for a database that sets up another's definitions, whose own have no winner.
	WinnerRule string `json:"winnerRule,omitempty" yaml:"winner_rule"`

	// TakesEntryModes says which entry modes it takes: EntryModesAll, EntryModesReplace where
	// every entry mode replaces a definition whole, EntryModesNone, and "" where no source says.
	TakesEntryModes string `json:"takesEntryModes,omitempty" yaml:"takes_entry_modes"`

	// Triggers, Effects, Numbers and Modifiers are the star keys of the words each definition
	// makes for script, by what the word is, with KeyPlace where the definition's key stands:
	// has_relation_%s is a trigger of each scripted relation.
	Triggers  []string `json:"triggers,omitempty"`
	Effects   []string `json:"effects,omitempty"`
	Numbers   []string `json:"numbers,omitempty"`
	Modifiers []string `json:"modifiers,omitempty"`

	// Texts are the star keys of the words each definition makes for texts, where the game's texts
	// name one: %s_with_icon is a game concept with its icon before it.
	Texts []string `json:"texts,omitempty"`

	// KeyPrefix is what every definition's key has before it and the words it makes leave out:
	// geographic_region_europe makes any_state_in_europe.
	KeyPrefix string `json:"keyPrefix,omitempty" yaml:"key_prefix"`

	// Definitions are the definitions the dumps declare, by key: an effect with the scope types it
	// is written in, an on action with the scope type it starts in.
	Definitions map[string]*Field `json:"definitions,omitempty"`
}

// What a database's KeyedBy says keys a definition, where it is not the key of a field.
const (
	// KeyedByFile is a file that is one definition, keyed by its name without the extension.
	KeyedByFile = "file"

	// KeyedByNone is a database whose own files' top statements define nothing: each is a field
	// of the database.
	KeyedByNone = "none"

	// KeyedByBlock is the key of the block the definition is written in, then its own, as
	// NGame|START_DATE is for a define.
	KeyedByBlock = "block"
)

// What a database's TakesEntryModes says.
const (
	EntryModesAll     = "all"
	EntryModesReplace = "replace"
	EntryModesNone    = "none"
)

// anyDepth is the path of a database's NestedIn that is the file's top and the block of every
// definition written there, at any depth.
const anyDepth = "**"

// A Field is what one key takes where it is written.
type Field struct {
	Key         string `json:"key" yaml:"-"`
	Description string `json:"description,omitempty"`

	// Scopes are the scope types the key is written in, which the dumps head "Supported Scopes".
	// OutputScopes are the scope types it leads to: "Supported Targets" and "Output Scopes".
	Scopes       []string `json:"scopes,omitempty"`
	OutputScopes []string `json:"outputScopes,omitempty" yaml:"output_scopes"`

	// Arguments are the arguments a data function takes, as the dumps name them.
	Arguments []string `json:"arguments,omitempty" yaml:"-"`

	// Value is what the key is given: one of the values below, or the key of the database whose
	// definitions it names. It is "" where no source says.
	Value string `json:"value,omitempty"`

	// PlainValue is what the key is given where it is written with no block, and Value says what
	// its block holds: custom_tooltip takes a localization key, or a block of effects.
	PlainValue string `json:"plainValue,omitempty" yaml:"-"`

	// Choices are the words the key takes one of. Where Value says what the key is given they stand
	// beside that, as low does in tax_level = low, and elsewhere it takes no other value.
	Choices []string `json:"choices,omitempty"`

	// Required is whether a block that may hold the key must write it.
	Required bool `json:"required,omitempty"`

	// Fields are the keys its block holds, by key. Keys is the key of the database whose
	// definitions every key of its block is, as traits is for random_traits_list, and every value
	// alone in it, as named_locations is for a province's locations.
	Fields map[string]*Field `json:"fields,omitempty"`
	Keys   string            `json:"keys,omitempty"`

	// Once is whether the key may be written in one copy alone of a definition whose copies the
	// game joins.
	Once bool `json:"once,omitempty"`

	// ReadFirst is whether the definition the key names must be read before the one that writes
	// it.
	ReadFirst bool `json:"readFirst,omitempty" yaml:"read_first"`

	// Source is the source that says what the key takes, and the one that first named the key
	// where none does.
	Source string `json:"source,omitempty" yaml:"-"`

	// Made is whether a definition makes the key and no source lists it: a key of a list of the
	// dumps, as a scripted list makes every_princely_state, and a key of a block whose keys are a
	// database's definitions, as brave is in random_traits_list.
	Made bool `json:"made,omitempty" yaml:"-"`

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

	// ValueSavedScope is the key a scope is saved under, and ValueTemporaryScope the key of one
	// saved for the evaluation it is written in alone.
	ValueSavedScope     = "saved scope"
	ValueTemporaryScope = "temporary saved scope"
)

// The sources of a field, in the order one is taken over the next.
const (
	SourcePMT     = "PMT"
	SourceDumps   = "dumps"
	SourceDocFile = "doc file"
	SourceVanilla = "vanilla"
)

// What a field's Relation says the holder of the key does with the definition the key names.
// RelationParent is a definition that gives the holder every value it does not write.
const (
	RelationFires    = "fires"
	RelationProduces = "produces"
	RelationNeeds    = "needs"
	RelationUnlocks  = "unlocks"
	RelationParent   = "parent"
)

// A Check is one row of the table of checks: one thing PMT looks for in a mod's files.
type Check struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Severity    string `json:"severity"`
	Topic       string `json:"topic"`

	// Question is what the check answers: QuestionConflicts, QuestionPatch, or "" for a check
	// of a mod's own files.
	Question string `json:"question,omitempty"`

	// DependencySeverity is the severity where the winning mod depends on the other, and "" where
	// that changes nothing.
	DependencySeverity string `json:"dependencySeverity,omitempty" yaml:"dependency_severity"`

	// Sentence says what one finding found. A fact of the finding stands in braces, as the style
	// the frontend draws it in: {code}, {path}, {language}, {mod}, {count}, or {} for plain words.
	// ElsewhereSentence says it where a mod that this one does not depend on has what is missing,
	// and MergedSentence where the game joins the copies and two write a key that one alone may.
	Sentence          string `json:"sentence"`
	ElsewhereSentence string `json:"elsewhereSentence,omitempty" yaml:"elsewhere_sentence"`
	MergedSentence    string `json:"mergedSentence,omitempty" yaml:"merged_sentence"`
	Advice            string `json:"advice"`

	// ParseErrors holds the id of each parse error the check is found by, with the words that
	// fill its sentence's fact.
	ParseErrors map[string]string `json:"parseErrors,omitempty" yaml:"parse_errors"`

	// Fix is what its row says of the fix of a finding, and nil where PMT offers none.
	Fix *CheckFix `json:"fix,omitempty"`
}

// A CheckFix is the fix a check offers for what it finds.
type CheckFix struct {
	// Label is what the fix is called, with {} for each fact of the finding in it.
	Label string `json:"label"`

	// IsGuess is whether the fix may not be what was meant, as the nearest key may not.
	IsGuess bool `json:"isGuess,omitempty" yaml:"is_guess"`
}

// What a check's Question says it answers: what the mods do to each other, and what the game's
// patches did under them.
const (
	QuestionConflicts = "conflicts"
	QuestionPatch     = "patch"
)

// A Label is the words for one value of PMT's own: the short ones, and the sentence that says what
// the value means. Key is the value, and "" where a map holds the label by it.
type Label struct {
	Key      string `json:"key,omitempty"`
	Label    string `json:"label"`
	Sentence string `json:"sentence"`
}

// A WikiTopic is a topic the game's wiki writes of, and the files its pages belong to: those of a
// format, or those in a folder below a stage.
type WikiTopic struct {
	// Title is the topic as a page's title has it, in lower case.
	Title string `json:"title"`

	Format files.Format `json:"format,omitempty"`
	Folder string       `json:"folder,omitempty"`
}

// Build returns the schema of one game version. The dumps are the dump files as the game wrote
// them, by name, and vanilla the files of the game's own roots; a version that is not installed is
// built with no files, from a snapshot's dumps and PMT's facts alone. The schema is kept in a cache
// in the given folder, and is read from there where one was built from the same before. It returns
// an error only where a file of facts cannot be read or decoded.
func Build(
	game *install.Game, version string, dumps map[string][]byte, vanilla []files.File, cacheFolder string,
) (*Schema, error) {
	hash, err := hashSources(game.ID, version, dumps, vanilla)
	if err != nil {
		return nil, err
	}

	cachePath := files.Join(cacheFolder, "schema-"+hash+".gob")
	cached := &Schema{}
	if err := files.ReadGob(cachePath, cached); err == nil {
		return cached, nil
	}

	facts, err := decodeFacts(game.ID)
	if err != nil {
		return nil, err
	}

	gameSchema := &Schema{Game: game.ID, Version: version, Hash: hash, Databases: ParseDumps(dumps)}
	fillListScopes(gameSchema.Databases)
	gameSchema.merge(facts)
	read := readVanilla(gameSchema, vanilla)
	gameSchema.fillDefaults()
	readDocFiles(gameSchema, vanilla)
	countVanilla(gameSchema, facts, read)

	// The keys of the built schema keep the text of the game's files in memory, and those of the
	// cache's do not. Where the cache cannot be written the built one is as good.
	cached = &Schema{}
	if files.WriteGob(cachePath, gameSchema) != nil || files.ReadGob(cachePath, cached) != nil {
		return gameSchema, nil
	}

	return cached, nil
}

// hashSources returns the hash of what a schema is built from: the game and its version, the dump
// files, PMT's facts, and which files vanilla has. What those files hold is the version's to tell.
// It returns an error where a file of facts cannot be read.
func hashSources(id install.ID, version string, dumps map[string][]byte, vanilla []files.File) (string, error) {
	hash := sha256.New()

	// A zero byte ends each content, so that a b and ab differ. A hash's Write returns no error.
	write := func(content []byte) {
		_, _ = hash.Write(content)
		_, _ = hash.Write([]byte{0})
	}

	write([]byte(id))
	write([]byte(version))
	for _, name := range slices.Sorted(maps.Keys(dumps)) {
		write([]byte(name))
		write(dumps[name])
	}

	for _, name := range listFactsFiles(id) {
		content, err := facts.Files.ReadFile(name)
		if err != nil {
			return "", err
		}

		write(content)
	}

	for _, file := range vanilla {
		write([]byte(file.RelativePath))
	}

	return hex.EncodeToString(hash.Sum(nil)), nil
}

// ListDefinitions yields each statement of a script file that defines a key, in the order
// written, with the database it defines in. It does the same of a GUI file but for its types and
// templates, which their leads alone tell. relativePath is the file's path below its stage. A
// file that is one definition yields statement 0, the file. So does a file whose top statements
// define nothing: it is its database's block, with no key, and may hold another's definitions.
//
// A database's definitions are written where its NestedIn says. At the file's top and in a block
// that is no definition's, every statement with a key defines, but an @constant and a namespace's
// declaration. In a definition's block only a block does, whose key is none of the definition's
// own fields. A block that a path of NestedIn names by its own key, as colors, is where
// definitions are written: it defines nothing, and a value alone in it is a definition too. A
// lead before a top statement names its database over the file's, as scripted_trigger does in
// scripted_trigger x = { }.
//
// A database keyed by a field defines the statement whose block writes the field, as a macro of
// data_binding. Where another database defines that statement, each writing of the field in its
// block is the definition, as a trait's group is.
func (s *Schema) ListDefinitions(tree *jomini.Tree, relativePath string) iter.Seq2[int32, *Database] {
	databases := s.listFileDatabases(relativePath)
	depth := countDepth(databases, tree)

	return func(yield func(int32, *Database) bool) {
		if position := slices.IndexFunc(databases, (*Database).definesFile); position >= 0 {
			if file := databases[position]; !yield(0, file) || file.KeyedBy == KeyedByFile {
				return
			}
		}

		// list yields the definitions of one block, and of each block in it in turn. keys are the
		// keys of the blocks it is written in, and holder the database it is a definition of.
		// written are the databases a writing of whose keying field in this block defines.
		var list func(block int32, keys []string, holder *Database, written []*Database) bool
		list = func(block int32, keys []string, holder *Database, written []*Database) bool {
			keyed, byField := listBlockDatabases(databases, keys, holder != nil)
			for child := range tree.Children(block) {
				statement := tree.Statements[child]
				key := tree.TextAt(statement.Key)
				isNamespace := block == 0 && !statement.IsBlock() && key == s.NamespaceKey
				if statement.KeyClass == jomini.TokenConstant || isNamespace {
					continue
				}

				if statement.Key.IsEmpty() {
					isDefined := statement.IsValueAlone() && keyed != nil && keyed.hasBlock(keys)
					if isDefined && !yield(child, keyed) {
						return false
					}

					continue
				}

				isKeying := func(database *Database) bool { return database.KeyedBy == key }
				if position := slices.IndexFunc(written, isKeying); position >= 0 && !statement.IsBlock() {
					if !yield(child, written[position]) {
						return false
					}

					continue
				}

				defined := s.resolveDefined(tree, child, keyed, byField)
				childKeys := append(slices.Clip(keys), key)
				isField := holder != nil && (!statement.IsBlock() || holder.Fields[key] != nil)
				hasBlock := func(database *Database) bool { return database.hasBlock(childKeys) }
				switch {
				case defined == nil:
				case isField || statement.IsBlock() && slices.ContainsFunc(databases, hasBlock):
					defined = nil
				case !yield(child, defined):
					return false
				}

				var inside []*Database
				if defined != nil && defined == keyed {
					inside = byField
				}

				hasNested := len(childKeys) <= depth || len(inside) > 0
				if statement.IsBlock() && hasNested && !list(child, childKeys, defined, inside) {
					return false
				}
			}

			return true
		}

		list(0, nil, nil, nil)
	}
}

// countDepth returns how many blocks down the deepest definition of a file's databases is written:
// every block of the file where one is written at any depth.
func countDepth(databases []*Database, tree *jomini.Tree) int {
	depth := 0
	for _, database := range databases {
		for _, nesting := range database.NestedIn {
			depth = max(depth, strings.Count(nesting, "/")+1)
			if nesting == anyDepth {
				depth = len(tree.Statements)
			}
		}
	}

	return depth
}

// listBlockDatabases returns, of a file's databases, those the statements of one block define in:
// keyed, the one they define in by their own keys, and byField, those they define in by a field
// their block writes. keys and inDefinition are as isWrittenIn takes them.
func listBlockDatabases(databases []*Database, keys []string, inDefinition bool) (keyed *Database, byField []*Database) {
	for _, database := range databases {
		switch {
		case !database.isWrittenIn(keys, inDefinition) || database.definesFile():
		case database.KeyedBy == "" || database.KeyedBy == KeyedByBlock:
			keyed = cmp.Or(keyed, database)
		default:
			byField = append(byField, database)
		}
	}

	return keyed, byField
}

// resolveDefined returns the database a statement with a key defines in, and nil where it defines
// in none: the one its lead names, at the file's top, else keyed, else the first of byField whose
// keying field its block writes.
func (s *Schema) resolveDefined(tree *jomini.Tree, statement int32, keyed *Database, byField []*Database) *Database {
	defined := keyed
	if found, ok := s.FindLead(tree, statement); ok && tree.Statements[statement].Parent == 0 {
		defined = cmp.Or(s.Databases[found.Database], defined)
	}

	// A widget's icon = { } is a widget in it, and no key.
	writesKey := func(database *Database) bool {
		child, ok := tree.FindChild(statement, database.KeyedBy)

		return ok && !tree.Statements[child].IsBlock()
	}
	if position := slices.IndexFunc(byField, writesKey); position >= 0 && defined == nil {
		defined = byField[position]
	}

	return defined
}

// ReadKey returns the key a statement defines in a database, where the key is written, and the
// entry mode written before it, as REPLACE in REPLACE:brave. A file that is one definition has an
// empty span, and a file whose top statements define nothing an empty key too. A value alone is
// its own key.
func (s *Schema) ReadKey(
	tree *jomini.Tree, statement int32, database *Database, relativePath string,
) (key string, span jomini.Span, entryMode string) {
	// blockSeparator stands between the block's key and the definition's own, as the dumps write
	// a define after define:.
	const blockSeparator = "|"

	current := tree.Statements[statement]
	switch database.KeyedBy {
	case KeyedByNone:
		return "", jomini.Span{}, ""
	case KeyedByFile:
		return toFileKey(relativePath), jomini.Span{}, ""
	case KeyedByBlock:
		blockKey := tree.TextAt(tree.Statements[current.Parent].Key)

		return blockKey + blockSeparator + tree.TextAt(current.Key), current.Key, ""
	case "":
		if current.Key.IsEmpty() {
			span = tree.UnquotedSpan(current.Value)

			return tree.TextAt(span), span, ""
		}

		span = current.Key
		mode, _, hasSeparator := strings.Cut(tree.TextAt(span), ":")
		isEntryMode := func(entryMode EntryMode) bool { return entryMode.Key == mode }
		if hasSeparator && slices.ContainsFunc(s.EntryModes, isEntryMode) {
			span.Start += len(mode) + 1
			entryMode = mode
		}

		return tree.TextAt(span), span, entryMode
	}

	// A writing of the keying field in another database's definition is the definition itself.
	field := statement
	if current.IsBlock() || tree.TextAt(current.Key) != database.KeyedBy {
		field, _ = tree.FindChild(statement, database.KeyedBy)
	}

	span = tree.UnquotedSpan(tree.Statements[field].Value)

	return tree.TextAt(span), span, ""
}

// FindLead returns what a statement defines by the lead written before it, as scripted_trigger is
// in scripted_trigger x = { }, and false where no lead PMT knows stands there.
func (s *Schema) FindLead(tree *jomini.Tree, statement int32) (Lead, bool) {
	position, ok := tree.FindLead(statement)
	if !ok {
		return Lead{}, false
	}

	lead, ok := s.Leads[tree.TextAt(tree.Statements[position].Value)]

	return lead, ok
}

// FindFileDatabase returns a database whose one file is the given one, and false for a file that
// is no database. A table file is one database, each row a definition keyed by its first column.
func (s *Schema) FindFileDatabase(relativePath string) (*Database, bool) {
	for _, database := range s.Databases {
		if database.File == relativePath {
			return database, true
		}
	}

	return nil, false
}

// FindOwnDatabase returns the database a file is one of the own files of: the one it is the whole
// of, else the one whose folder it is in. It returns false for a file of none, where only
// definitions of another database's blocks may be written.
func (s *Schema) FindOwnDatabase(relativePath string) (*Database, bool) {
	databases := s.listFileDatabases(relativePath)
	position := slices.IndexFunc(databases, (*Database).hasOwnFiles)
	if position < 0 {
		return nil, false
	}

	return databases[position], true
}

// FindSetupDatabase returns the database a file is the game's setup of, where the definitions of
// another database each name the folder of the files the game reads for them. It returns false for
// a file the game reads wherever it stands.
func (s *Schema) FindSetupDatabase(relativePath string) (*Database, bool) {
	databases := s.listFileDatabases(relativePath)
	position := slices.IndexFunc(databases, func(database *Database) bool { return database.ReadBy != "" })
	if position < 0 {
		return nil, false
	}

	return databases[position], true
}

// FindScriptValues returns the database whose definitions' keys are written where a number stands,
// and an empty one where PMT's facts name none.
func (s *Schema) FindScriptValues() *Database {
	for _, database := range s.Databases {
		if slices.Contains(database.Numbers, KeyPlace) {
			return database
		}
	}

	return &Database{}
}

// FindList returns the list of the dumps that a field is a definition of, as effects is for that of
// add_gold, and false for a field that none lists, as a key of a block is.
func (s *Schema) FindList(field *Field) (*Database, bool) {
	for _, key := range []string{Effects, Triggers, EventTargets, Modifiers} {
		if list := s.Databases[key]; list != nil && list.Definitions[field.Key] == field {
			return list, true
		}
	}

	return nil, false
}

// LookupEventTarget returns the event target of a key in lower case, and nil where the dumps
// declare none.
func (s *Schema) LookupEventTarget(key string) *Field {
	return s.Databases[EventTargets].Definitions[key]
}

// LookupDataFunction returns the data function a key names with its data type before it, as
// Character.GetName, and false where the dumps list none.
func (s *Schema) LookupDataFunction(key string) (*Field, bool) {
	typeKey, functionKey, _ := strings.Cut(key, ".")
	dataType := s.Databases[DataTypes].Definitions[typeKey]
	if dataType == nil {
		return nil, false
	}

	function, ok := dataType.Fields[functionKey]

	return function, ok
}

// IsScope reports whether a plain value given to a field is a scope and names no definition: an
// event target that leads to a scope type the field's key leads to, or to one that depends on where
// it is written, as prev does in has_trait = prev.
func (s *Schema) IsScope(field *Field, value string) bool {
	target := s.LookupEventTarget(strings.ToLower(value))
	isTaken := func(scopeType string) bool { return slices.Contains(field.OutputScopes, scopeType) }

	return target != nil && (len(target.OutputScopes) == 0 || slices.ContainsFunc(target.OutputScopes, isTaken))
}

// toFileKey returns the key of a file that is one definition: its name without its extension.
func toFileKey(relativePath string) string {
	return strings.TrimSuffix(path.Base(relativePath), path.Ext(relativePath))
}

// ListPrefixedNames yields each name a chain writes after a prefix the dumps list, as k_france in
// title:k_france, with the prefix's event target. base is where the chain starts in its file,
// and the spans are the file's. A name that is no plain word or number names no definition, as a
// parameter does not, and neither does an event target, as root is in ai_state_value:root: both
// are passed over.
func (s *Schema) ListPrefixedNames(chain string, base int) iter.Seq2[*Field, jomini.Span] {
	eventTargets := s.Databases[EventTargets].Definitions

	return func(yield func(*Field, jomini.Span) bool) {
		for _, step := range jomini.SplitChain(chain, base) {
			if step.Prefix.IsEmpty() {
				continue
			}

			prefix, name := chain[step.Prefix.Start-base:step.Prefix.End-base], chain[step.Key.Start-base:step.Key.End-base]
			target := eventTargets[strings.ToLower(prefix)+":"]
			nameClass := jomini.Classify(name)
			isName := nameClass == jomini.TokenIdentifier && eventTargets[strings.ToLower(name)] == nil ||
				nameClass == jomini.TokenNumber
			if target != nil && isName && !yield(target, step.Key) {
				return
			}
		}
	}
}

// ListUnknownDataFunctions yields each data function of a data call that the data type before it
// does not have, with that data type: the first of the call, and of each data call among its
// arguments. A data call is followed only from a data function called on nothing, since what any
// other first step is depends on where the text is shown.
func (s *Schema) ListUnknownDataFunctions(dataCall jomini.DataCall) iter.Seq2[*Field, jomini.DataCallStep] {
	return func(yield func(*Field, jomini.DataCallStep) bool) {
		for dataType, step := range s.ListDataCallSteps(dataCall) {
			isKnown := dataType.Key == GlobalDataType || dataType.Fields[step.Text] != nil
			if !isKnown && !yield(dataType, step) {
				return
			}
		}
	}
}

// ListDataCallKeys yields each key a data call names a definition by, as culture in
// Concept('culture', 'people'), with the data function it is given to. It is the first argument
// of one whose Value is a database.
func (s *Schema) ListDataCallKeys(dataCall jomini.DataCall) iter.Seq2[*Field, jomini.Span] {
	return func(yield func(*Field, jomini.Span) bool) {
		for dataType, step := range s.ListDataCallSteps(dataCall) {
			function := dataType.Fields[step.Text]
			if function == nil || s.Databases[function.Value] == nil || len(step.Arguments) == 0 {
				continue
			}

			argument := step.Arguments[0]
			isKey := argument.Quoted && jomini.Classify(argument.Text).IsIdentifier()
			if isKey && !yield(function, argument.Span) {
				return
			}
		}
	}
}

// ListDataCallSteps yields each step of a data call with the data type it is called on, as far as
// the data types are known, and those of each data call among its arguments.
func (s *Schema) ListDataCallSteps(dataCall jomini.DataCall) iter.Seq2[*Field, jomini.DataCallStep] {
	dataTypes := s.Databases[DataTypes].Definitions

	return func(yield func(*Field, jomini.DataCallStep) bool) {
		dataType := dataTypes[GlobalDataType]
		for _, step := range dataCall.Steps {
			for _, argument := range step.Arguments {
				if argument.DataCall == nil {
					continue
				}

				for argumentType, argumentStep := range s.ListDataCallSteps(*argument.DataCall) {
					if !yield(argumentType, argumentStep) {
						return
					}
				}
			}

			if dataType == nil {
				continue
			}

			if !yield(dataType, step) {
				return
			}

			function := dataType.Fields[step.Text]
			dataType = nil
			if function != nil && len(function.OutputScopes) > 0 {
				dataType = dataTypes[function.OutputScopes[0]]
			}
		}
	}
}

// A StarKeyMatch is a definition that makes a key of one of the dumps' lists, by the star key of
// its database that the key fits.
type StarKeyMatch struct {
	StarKey  string
	Database string
	Key      string
}

// ListStarKeyMatches returns the definitions that would make a key of a list of the dumps, one for
// each star key that fits it, the longest star key first. Whether a file defines one is for the
// caller to look up.
func (s *Schema) ListStarKeyMatches(list, key string) []StarKeyMatch {
	var matches []StarKeyMatch
	for _, database := range s.Databases {
		matches = append(matches, database.ListStarKeyMatches(list, key)...)
	}

	slices.SortFunc(matches, func(match, other StarKeyMatch) int {
		return cmp.Or(
			cmp.Compare(len(other.StarKey), len(match.StarKey)),
			cmp.Compare(match.StarKey, other.StarKey), cmp.Compare(match.Database, other.Database),
		)
	})

	return matches
}

// listFileDatabases returns the databases a file's statements may define in, in the order of
// their keys: those with files of their own that are nearest up the file's path, which may be the
// file itself, and every other database of a folder on that path, whose definitions are written
// in another's files.
func (s *Schema) listFileDatabases(relativePath string) []*Database {
	var databases []*Database
	ownDepth := -1
	for _, database := range s.Databases {
		depth, ok := database.findDepth(relativePath)
		if !ok {
			continue
		}

		databases = append(databases, database)
		if database.hasOwnFiles() {
			ownDepth = max(ownDepth, depth)
		}
	}

	databases = slices.DeleteFunc(databases, func(database *Database) bool {
		depth, _ := database.findDepth(relativePath)

		return database.hasOwnFiles() && depth < ownDepth
	})
	slices.SortFunc(databases, func(a, b *Database) int { return cmp.Compare(a.Key, b.Key) })

	return databases
}

// findFolderDatabase returns the database a folder is the own folder of, and nil where it is
// none's.
func (s *Schema) findFolderDatabase(folder string) *Database {
	for _, database := range s.Databases {
		if database.Folder == folder && database.hasOwnFiles() {
			return database
		}
	}

	return nil
}

// fillDefaults gives each database with files what the game's own rows say of one whose row says
// nothing else: every entry mode where its files are in the game's folder of them, and its winner
// rule. The game takes an entry mode at a file's top alone, so a database whose definitions are
// written inside a block takes none. Where they are written in another database's files, as a
// policy in its law, the copy of that one wins and they with it. A database that sets up another's
// definitions has no winner. Every database is given its labels too.
func (s *Schema) fillDefaults() {
	for _, database := range s.Databases {
		database.FillLabels()
		isInFolder := strings.HasPrefix(cmp.Or(database.Folder, database.File), s.EntryModesFolder+"/")
		switch {
		case database.TakesEntryModes != "" || s.EntryModesFolder == "" || !isInFolder:
		case database.isWrittenIn(nil, false):
			database.TakesEntryModes = EntryModesAll
		default:
			database.TakesEntryModes = EntryModesNone
		}
	}

	for _, database := range s.Databases {
		holder := database
		if !database.hasOwnFiles() {
			holder = cmp.Or(s.findFolderDatabase(database.Folder), database)
		}

		switch {
		case database.SetsUp != "":
			database.WinnerRule = ""
		case database.WinnerRule != "" || !database.HasFiles():
		case holder.TakesEntryModes != "" && holder.TakesEntryModes != EntryModesNone:
			database.WinnerRule = cmp.Or(s.EntryModesWinnerRule, s.WinnerRule)
		default:
			database.WinnerRule = s.WinnerRule
		}
	}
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

// HasFiles reports whether files define the database's definitions, in its folder or its one
// file. A list of the dumps has neither.
func (d *Database) HasFiles() bool {
	return d.Folder != "" || d.File != ""
}

// ListStarKeys returns the star keys of the words the database's definitions make in a list of the
// dumps: Triggers, Effects or Modifiers. The words they make for texts are in their own database,
// or in the one this is taken for.
func (d *Database) ListStarKeys(list string) []string {
	switch list {
	case Triggers:
		return d.Triggers
	case Effects:
		return d.Effects
	case Modifiers:
		return d.Modifiers
	case cmp.Or(d.TakenAs, d.Key):
		return d.Texts
	}

	return nil
}

// ListStarKeyMatches returns the definitions of the database that would make a key of a list of the
// dumps, one for each of its star keys that fits it.
func (d *Database) ListStarKeyMatches(list, key string) []StarKeyMatch {
	var matches []StarKeyMatch
	for _, starKey := range d.ListStarKeys(list) {
		prefix, suffix, _ := strings.Cut(starKey, KeyPlace)
		rest, hasPrefix := strings.CutPrefix(key, prefix)
		rest, hasSuffix := strings.CutSuffix(rest, suffix)
		if hasPrefix && hasSuffix && rest != "" {
			matches = append(matches, StarKeyMatch{StarKey: starKey, Database: d.Key, Key: d.KeyPrefix + rest})
		}
	}

	return matches
}

// FillStarKey returns the word that a definition of the database makes by one of its star keys.
func (d *Database) FillStarKey(starKey, key string) string {
	return strings.Replace(starKey, KeyPlace, strings.TrimPrefix(key, d.KeyPrefix), 1)
}

// FoldKey returns a key in the one form that all the ways to write it in the database share: in
// lower case where AnyCase is set, and as it is where it is not.
func (d *Database) FoldKey(key string) string {
	if d.AnyCase {
		return strings.ToLower(key)
	}

	return key
}

// FillLabels gives the database the labels its row of PMT's facts does not: its key in plain words,
// and that with its last word in the singular.
func (d *Database) FillLabels() {
	d.Label = cmp.Or(d.Label, strings.ReplaceAll(d.Key, "_", " "))
	d.SingularLabel = cmp.Or(d.SingularLabel, toSingular(d.Label))
}

// hasOwnFiles reports whether the database has files of its own: its one file, or a folder it is
// named for, alone or with the folder above in front. Any other database is written in the files
// of another, as a law's policies are.
func (d *Database) hasOwnFiles() bool {
	name, above := path.Base(d.Folder), path.Base(path.Dir(d.Folder))

	return d.File != "" || d.Folder != "" && (d.Key == name || d.Key == above+"_"+name)
}

// definesFile reports whether a file of the database is one block: one definition, or the
// database's own block, whose top statements define nothing by their keys.
func (d *Database) definesFile() bool {
	return d.KeyedBy == KeyedByFile || d.KeyedBy == KeyedByNone
}

// findDepth returns how far down a file's path the database's file or folder is, and false for a
// file that is none of the database's. Its one file is the furthest down.
func (d *Database) findDepth(relativePath string) (int, bool) {
	folder := path.Dir(relativePath)
	switch {
	case d.File != "":
		return math.MaxInt, d.File == relativePath
	case d.Folder == "":
		return 0, false
	}

	return len(d.Folder), d.Folder == folder || d.Subfolders && strings.HasPrefix(folder, d.Folder+"/")
}

// isWrittenIn reports whether the database's definitions are written in the blocks of the given
// keys. The path ** goes through the blocks of definitions alone, and inDefinition says the
// innermost block is one's. A database with no NestedIn is written at the file's top, where it
// has files of its own or is keyed by a field: any other is defined by its lead alone.
func (d *Database) isWrittenIn(keys []string, inDefinition bool) bool {
	if len(d.NestedIn) == 0 {
		return len(keys) == 0 && (d.hasOwnFiles() || d.KeyedBy != "")
	}

	return slices.ContainsFunc(d.NestedIn, func(nesting string) bool {
		return (nesting != anyDepth || len(keys) == 0 || inDefinition) && jomini.MatchKeyPath(nesting, keys)
	})
}

// hasBlock reports whether the blocks of the given keys end at one that a path of NestedIn names
// by its own key, as colors and */parameters do. Such a block holds the database's definitions
// and nothing else.
func (d *Database) hasBlock(keys []string) bool {
	return slices.ContainsFunc(d.NestedIn, func(nesting string) bool {
		isKey := nesting != "" && !strings.Contains(path.Base(nesting), "*")

		return isKey && jomini.MatchKeyPath(nesting, keys)
	})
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

// TakenValue returns what the field's key is given where it is written with no block.
func (f *Field) TakenValue() string { return cmp.Or(f.PlainValue, f.Value) }

// IsSupportedIn reports whether the field's key may be written in a scope of a scope type: one the
// dumps say it is supported in, any where they name none, and any where the scope type is not
// known, "".
func (f *Field) IsSupportedIn(scopeType string) bool {
	return scopeType == "" || len(f.Scopes) == 0 || slices.Contains(f.Scopes, scopeType)
}

// ListRequired returns the keys the field's block must write, in the order of the keys.
func (f *Field) ListRequired() []string {
	var required []string
	for key, own := range f.Fields {
		if own.Required {
			required = append(required, key)
		}
	}

	slices.Sort(required)

	return required
}

// resolveValue says what a field's key is given, as the given source has it, where no source has
// said so yet.
func (f *Field) resolveValue(value, source string) {
	if f.Value == "" && value != "" {
		f.Value, f.Source = value, source
	}
}

// IsBoolean reports whether a value is one of the two a key of ValueBoolean is given, yes or no.
// The games' own files write them in capitals too, as YES.
func IsBoolean(value string) bool {
	return strings.EqualFold(value, "yes") || strings.EqualFold(value, "no")
}

// A keyWord is one word of a key, between its underscores.
type keyWord string

// labelWords are the words of the games' keys that a heading writes otherwise: an acronym in
// capitals, and the games' abbreviation in full.
var labelWords = map[keyWord]string{"ai": "AI", "desc": "description"}

// ToLabel returns a key in plain words as a heading writes them, its first letter a capital, as
// Building group for building_group and AI will do for ai_will_do.
func ToLabel(key string) string {
	words := strings.Split(key, "_")
	for position, word := range words {
		words[position] = cmp.Or(labelWords[keyWord(word)], word)
	}

	label := strings.Join(words, " ")
	if label == "" {
		return ""
	}

	return strings.ToUpper(label[:1]) + label[1:]
}

// CompareNames compares two names as the explorer's lists, the Sheet and the Lexicon order them,
// in any letter case.
func CompareNames(name, other string) int {
	return cmp.Compare(strings.ToLower(name), strings.ToLower(other))
}

// A nounEnding is how an English noun ends in the plural, with how it ends in the singular.
type nounEnding struct {
	plural, singular string
}

// nounEndings are the endings a database's label is put in the singular by, which are English's
// own. The first that fits a label is taken, so an ending stands before any shorter one it ends
// with. A label they do not fit is given by its row of PMT's facts.
var nounEndings = []nounEnding{
	// A y after a vowel only takes an s.
	{plural: "ays", singular: "ay"},
	{plural: "eys", singular: "ey"},
	{plural: "oys", singular: "oy"},
	{plural: "uys", singular: "uy"},
	{plural: "ouses", singular: "ouse"},
	{plural: "eases", singular: "ease"},
	{plural: "phases", singular: "phase"},
	{plural: "oes", singular: "o"},
	{plural: "ies", singular: "y"},
	{plural: "ses", singular: "s"},
	{plural: "xes", singular: "x"},
	{plural: "ches", singular: "ch"},
	{plural: "shes", singular: "sh"},
	{plural: "s", singular: ""},
}

// toSingular returns a label with its last word in the singular, as scripted effect for scripted
// effects, and the label as it is where that word is in no plural the table knows.
func toSingular(label string) string {
	for _, ending := range nounEndings {
		if stem, ok := strings.CutSuffix(label, ending.plural); ok {
			return stem + ending.singular
		}
	}

	return label
}
