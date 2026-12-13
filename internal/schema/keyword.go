package schema

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loc"
)

// keyword.go holds the fixed words of the script language, the shapes of its blocks and the facts
// of the language that differ by game.

// A Dialect is the facts of the script language that differ from game to game.
type Dialect struct {
	ID game.ID

	Events GameEvents

	// TakesEntryModes is whether a mod may write an entry mode before a definition's key, as
	// REPLACE:x does.
	TakesEntryModes bool

	// LocReplaceFolders are the folders whose localization files replace keys written elsewhere,
	// with %s for the language. Where two of them write the same key, the one listed first wins.
	LocReplaceFolders []string

	// LogsRepeatedKey is whether the game logs a localization key that a mod and the game both
	// write outside a replace folder.
	LogsRepeatedKey bool

	// DecisionEffects are the effects that run the decision they name, none for a game with no
	// such effect.
	DecisionEffects []string

	// BookmarkFolder is the folder of the game's bookmark files, and SetupKey the key of a
	// bookmark whose value is the folder of its start setup. Both are "" for a game with a single
	// start.
	BookmarkFolder string
	SetupKey       string

	// UndeclaredWidgets are the widget types the game draws without declaring them in any file.
	UndeclaredWidgets []string

	// FoldsHidden are the widget types beyond the built-in ones that fold away a hidden widget
	// inside them in this game.
	FoldsHidden []string

	// CoatColor is how the game's coats of arms write a color, as rgb { 255 255 255 }.
	CoatColor jomini.ColorBlock

	// IconDefines is the group of defines whose keys end in IconPathSuffix, each naming a folder of
	// the game's icons. It is "" for a game whose defines name none.
	IconDefines string
}

// GameEvents is what differs between the games about events: where an event says the scope type
// it starts in, and how its picture is found.
type GameEvents struct {
	// TypeKey is the key of an event whose value says the scope type the event starts in. The value
	// ends in TypeSuffix, which is not part of the type: Vic3's type = country_event starts in a
	// country. TypeKey is "" for a game whose events have no such key.
	TypeKey    string
	TypeSuffix string

	// DefaultScope is the scope type an event starts in where it does not say.
	DefaultScope string

	Picture EventPicture
}

// An EventPicture is how the picture of an event is found.
type EventPicture struct {
	// FileKey is the key of an event whose value is the picture's file itself. It is "" for a game
	// whose events have no such key.
	FileKey string

	Chains []PictureChain
}

// A PictureChain is one way from an event to a picture's file, step by step.
type PictureChain struct {
	Steps []PictureStep

	// FileKey is the key, in the definition the last step finds, whose value is the picture's file.
	FileKey string

	// Fallback is the key that names another definition to take the file from where the file is
	// missing, and "" for a chain with none.
	Fallback string
}

// A PictureStep is one step of the way from an event to its picture: a key whose value names a
// definition, in which the next step is looked for.
type PictureStep struct {
	// Key is the way to the key, as keys joined by slashes, from the event or from the definition
	// the step before found. key[field=value] takes the block of that key in which the given field
	// has the given value.
	Key string

	// Database is the database of the definition the key's value names.
	Database string

	// ValueDatabase is the database the step's values are keys of where they pick the definition
	// that writes them all, as an EU5 event's illustration tags pick an illustration. It is ""
	// where the value is the definition's key.
	ValueDatabase string
}

// dialects holds the dialect of each game PMT supports. Each row cites where its facts were read.
var dialects = map[game.ID]*Dialect{
	game.CK3: {
		ID: game.CK3,
		// _events.info, _event_themes.info
		Events: GameEvents{DefaultScope: "character", Picture: EventPicture{Chains: []PictureChain{
			{
				Steps:   []PictureStep{{Key: "override_background/reference", Database: "event_backgrounds"}},
				FileKey: "background/reference",
			},
			{
				Steps: []PictureStep{
					{Key: "theme", Database: "event_themes"},
					{Key: "background/reference", Database: "event_backgrounds"},
				},
				FileKey: "background/reference",
			},
		}}},
		// the wiki's Localization page: replace/<language> wins over <language>/replace
		LocReplaceFolders: []string{"localization/replace/%s", "localization/%s/replace"},
		// the wiki's Modding page
		LogsRepeatedKey: true,
		// effects.log: execute_decision
		DecisionEffects:   []string{"execute_decision"},
		UndeclaredWidgets: []string{"zoomarea", "text_occluder"},
		CoatColor:         jomini.ColorBlock{Tag: jomini.ColorTagRGB, Parts: []string{"255", "255", "255"}},
		// common/defines/graphic/00_graphics.txt
		IconDefines: "NGameIcons",
	},
	game.Vic3: {
		ID: game.Vic3,
		Events: GameEvents{
			TypeKey: "type", TypeSuffix: "_event", DefaultScope: "country",
			Picture: EventPicture{Chains: []PictureChain{{
				Steps:    []PictureStep{{Key: "event_image/video", Database: "gfx/media_aliases"}},
				FileKey:  "video",
				Fallback: "fallback",
			}}},
		},
		TakesEntryModes: true,
		// no source says which of the two folders wins, so their order is taken
		LocReplaceFolders: []string{"localization/%s/replace", "localization/replace/%s"},
		UndeclaredWidgets: []string{"overlappingitembox", "treemapchart", "portrait_button", "axis"},
		// measured against the game: a hidden widget in a flow container takes no room
		FoldsHidden: []string{"flowcontainer"},
		CoatColor:   jomini.ColorBlock{Tag: jomini.ColorTagHSV360, Parts: []string{"360", "100", "100"}},
	},
	game.EU5: {
		ID: game.EU5,
		Events: GameEvents{
			TypeKey: "type", TypeSuffix: "_event", DefaultScope: "country",
			Picture: EventPicture{FileKey: "image", Chains: []PictureChain{{
				Steps: []PictureStep{
					// illustration_tags = { 10 = angry }
					// (in_game/events/character/artist_events.txt:133)
					{
						Key: "illustration_tags/<number>", Database: "gfx/illustrations/database",
						ValueDatabase: illustrationTags,
					},
					{Key: "scene", Database: "gfx/scenes"},
					// a scene's backdrop is the layer drawn on background2_mesh
					// (in_game/gfx/scenes/00_scenes_events.txt)
					{
						Key: "ecs_illustration_image[pdxmesh=background2_mesh]/list", Database: "gfx/images",
						ValueDatabase: imageTags,
					},
				},
				FileKey: "illustration_image/texture_file",
			}}},
		},
		TakesEntryModes: true,
		// the wiki's Mod compatibility and Localization pages name only this folder
		LocReplaceFolders: []string{"localization/%s/replace"},
		// main_menu/common/bookmarks/00_bookmarks.txt:4
		BookmarkFolder:    "common/bookmarks",
		SetupKey:          "setup_folder",
		UndeclaredWidgets: []string{"axis", "plotline", "screen_grab", "newsfeed_carousel"},
		CoatColor:         jomini.ColorBlock{Tag: jomini.ColorTagHSV360, Parts: []string{"360", "100", "100"}},
		IconDefines:       "NGameIcons",
	},
}

// LookupDialect returns the dialect of a game, and false for a game PMT does not support.
func LookupDialect(id game.ID) (*Dialect, bool) {
	dialect, ok := dialects[id]

	return dialect, ok
}

// Matches reports whether the dialect's game is among the given games. No games stand for every
// game, even for a nil dialect.
func (d *Dialect) Matches(games []game.ID) bool {
	return len(games) == 0 || d != nil && slices.Contains(games, d.ID)
}

// FindLocReplacement reports whether a localization file of a language, by its relative path below
// its stage, is in one of the game's replace folders. It also returns the folder's rank, 0 for the
// one that wins.
func (d *Dialect) FindLocReplacement(relativePath string, language loc.Language) (int, bool) {
	rank := slices.IndexFunc(d.LocReplaceFolders, func(folder string) bool {
		return strings.HasPrefix(relativePath, fmt.Sprintf(folder, language)+"/")
	})

	return rank, rank >= 0
}

// A Keyword is a fixed word of the script language, such as if, limit or add. The walk tries a key
// as a keyword of its block before it looks it up as a definition.
type Keyword struct {
	// Games are the games that have the keyword, every game if none.
	Games []game.ID

	// Key is the keyword in lower case. One that ends in * stands for every key that starts with
	// it, as every_* does. AnyKey stands for any key and jomini.NumberKey for a number.
	Key string

	// Parent is the key of the block the keyword is written in. One that ends in * stands for every
	// key that starts with it. It is "" for a keyword written in any block that Holders allows.
	Parent string

	// Holders are the shapes of the blocks the keyword may be written in. With none, it may be
	// written in any block that holds script, and a keyword with a Parent in any block of that key.
	Holders []Shape

	KeywordClass KeywordClass

	// Shape is what the keyword's own block holds. ShapeEnclosing is what the block around it
	// holds. It is "" for a keyword that takes a value, and for one whose block holds nothing
	// known.
	Shape Shape

	// Follows are the keys the keyword must come right after, as else comes after if. With none, it
	// may come after any key.
	Follows []string

	// Recursive is whether the keyword's block may hold the same keyword again, as Vic3's else in a
	// progress bar does.
	Recursive bool

	// Caller is the caller a call written in the keyword's block is made from, which decides the
	// scripted definitions it may call. It is "" where what the block holds decides.
	Caller string

	// ValueDatabase is the database the keyword's value is a key of, as the value of a switch's
	// trigger is a trigger's key. It is "" where the value is no key.
	ValueDatabase string

	// Weighted is whether the keyword's key is a number that is a chance: its share of the numbers
	// written beside it. Preview is whether the keyword's block is only shown in the tooltip.
	Weighted, Preview bool

	// Negates is whether a block of the keyword holds when what is inside it does not, as NOT's
	// does.
	Negates bool

	// Phrase is the keyword in the words of a condition, as "any of" for OR, with %s for what a key
	// that ends in * names, as vassal in any_vassal. It is "" for a keyword said by its key.
	Phrase string

	// Description is the keyword's hover text, shown where no dump gives one.
	Description string
}

// holdsScript reports whether the keyword's block holds script.
func (k Keyword) holdsScript() bool {
	return k.Shape == ShapeTriggers || k.Shape == ShapeEffects || k.Shape == ShapeEnclosing
}

// A KeywordClass is what a keyword does. The zero KeywordClass is none.
type KeywordClass string

// The classes of keywords.
const (
	KeywordClassLogical     KeywordClass = "logical"
	KeywordClassConditional KeywordClass = "conditional"
	KeywordClassFlow        KeywordClass = "flow"
	KeywordClassTooltip     KeywordClass = "tooltip"
	KeywordClassSaving      KeywordClass = "saving"
	KeywordClassMath        KeywordClass = "math"
	KeywordClassList        KeywordClass = "list"
)

// A Shape is what a block holds, which decides how its keys are read.
type Shape string

// The shapes of blocks.
const (
	// ShapeUnknown is a block that may hold fields, effects, triggers, event targets or calls.
	ShapeUnknown Shape = "unknown"

	// ShapeFields is a block of a definition's own fields, and ShapeArguments a block of the keys
	// an effect or a trigger takes.
	ShapeFields    Shape = "fields"
	ShapeArguments Shape = "arguments"

	// ShapeParameters is the block of a call of a scripted definition, which holds only the call's
	// arguments.
	ShapeParameters Shape = "parameters"

	// ShapeEffectArguments is the block of an effect, which holds the keys the effect takes and
	// the effects it runs. ShapeTriggerArguments is the same for a trigger.
	ShapeEffectArguments  Shape = "effect arguments"
	ShapeTriggerArguments Shape = "trigger arguments"

	ShapeTriggers Shape = "triggers"
	ShapeEffects  Shape = "effects"

	// ShapeValue is a block that works out a number.
	ShapeValue Shape = "value"

	// ShapeWidget is the block of a GUI widget: its properties and the widgets inside it.
	ShapeWidget Shape = "widget"

	// ShapeModifiers is a block of modifiers, each a key and a number.
	ShapeModifiers Shape = "modifiers"

	// ShapeDescription is a block that gives a text and the trigger it is shown under.
	ShapeDescription Shape = "description"

	// ShapeSetup is a block of history: the fields its doc files write, and effects.
	ShapeSetup Shape = "setup"

	// ShapeEnclosing stands for whatever the block around a keyword holds, as the block of an if
	// holds effects inside effects and triggers inside triggers.
	ShapeEnclosing Shape = "enclosing"
)

// AnyCall is the caller of a block in which a key may call a scripted definition of any database.
const AnyCall = "*"

// AnyKey stands for any key written in a block, as a switch's cases.
const AnyKey = "<any>"

// LimitKey is the key of the conditions of an if, a list or a while.
const LimitKey = "limit"

// TriggerKey is the key of a block's own conditions, as in an event.
const TriggerKey = "trigger"

// Yes and No are the language's words for true and false.
const (
	Yes = "yes"
	No  = "no"
)

// booleans are the two values of a yes or no.
var booleans = []string{Yes, No}

// IsBoolean reports whether a value is yes or no.
func IsBoolean(value string) bool {
	return slices.Contains(booleans, value)
}

// The databases the dumps fill, from effects.log, triggers.log, event_targets.log, event_scopes.log
// and modifiers.log. DumpModifiers is not modifiers, since CK3 has a database of that name.
const (
	DumpEffects      = "effects"
	DumpTriggers     = "triggers"
	DumpEventTargets = "links"
	DumpScopeTypes   = "types"
	DumpModifiers    = "dumped_modifiers"
)

// dumpDatabases are the databases the dumps fill.
var dumpDatabases = []string{DumpEffects, DumpTriggers, DumpEventTargets, DumpScopeTypes, DumpModifiers}

// ListDumpDatabases returns the databases the dumps fill.
func ListDumpDatabases() []string {
	return slices.Clone(dumpDatabases)
}

// DataFunctions is the database of the data types' functions where a key needs a database, as in
// a patch. The schema has no database of that name: a function's key is its type and its own key,
// as Character.GetName.
const DataFunctions = "data_functions"

// EventNamespaces is the database of the namespaces that events files declare.
const EventNamespaces = "namespace"

// The databases of the keys script saves, as scope:x and var:x. No file defines those keys.
const (
	SavedScopes     = "scope"
	Variables       = "var"
	LocalVariables  = "local_var"
	GlobalVariables = "global_var"
)

// savedDatabases are the databases of the keys script saves.
var savedDatabases = []string{SavedScopes, Variables, LocalVariables, GlobalVariables, "list", "flag"}

// IsSavedDatabase reports whether a database holds keys script saves, which no file defines.
func IsSavedDatabase(database string) bool {
	return slices.Contains(savedDatabases, database)
}

// The event targets to the scopes the walk always has: the scope a definition starts in, the scope
// before the last step, and the current scope. The dumps list them as leading to no scope.
const (
	EventTargetRoot     = "root"
	EventTargetPrevious = "prev"
	EventTargetThis     = "this"
)

// The descriptions of the keys that give a text.
const (
	textDescription   = "The text shown: a localization key, or a block that chooses one."
	customDescription = "The text shown for the list in the tooltip: a localization key."
)

// keywords holds the fixed words of the script language. Where several rows fit a key, a row with
// a Parent comes before one without, and then the first row wins. The games' effects.log,
// triggers.log and _script_values.info write them, and a row cites any other source.
var keywords = []Keyword{
	{
		Key: "and", KeywordClass: KeywordClassLogical, Shape: ShapeTriggers, Phrase: "all of",
		Description: "True only when everything inside it is true.",
	},
	{
		Key: "or", KeywordClass: KeywordClassLogical, Shape: ShapeTriggers, Phrase: "any of",
		Description: "True when at least one thing inside it is true.",
	},
	{
		Key: "not", KeywordClass: KeywordClassLogical, Shape: ShapeTriggers, Negates: true, Phrase: "not all of",
		Description: "True when what is inside it is false.",
	},
	{
		Key: "nor", KeywordClass: KeywordClassLogical, Shape: ShapeTriggers, Negates: true, Phrase: "none of",
		Description: "True only when nothing inside it is true.",
	},
	{
		Key: "nand", KeywordClass: KeywordClassLogical, Shape: ShapeTriggers, Negates: true, Phrase: "not all of",
		Description: "True unless everything inside it is true.",
	},
	{
		Key: "all_false", KeywordClass: KeywordClassLogical, Shape: ShapeTriggers, Negates: true, Phrase: "none of",
		Description: "True only when nothing inside it is true (the same as NOR).",
	},
	{
		Key: "any_false", KeywordClass: KeywordClassLogical, Shape: ShapeTriggers, Negates: true, Phrase: "not all of",
		Description: "True when at least one thing inside it is false (the same as NAND).",
	},
	{Key: "always", KeywordClass: KeywordClassLogical, Description: "True or false as written: always = yes is always true."},

	{
		Key: "if", KeywordClass: KeywordClassConditional, Shape: ShapeEnclosing,
		Description: "Runs what is inside it when its limit holds.",
	},
	{
		Key: "else_if", KeywordClass: KeywordClassConditional, Shape: ShapeEnclosing, Follows: []string{"if", "else_if"},
		Description: "Runs when the if or else_if before it did not, and its own limit holds.",
	},
	{
		Key: "else", KeywordClass: KeywordClassConditional, Shape: ShapeEnclosing, Follows: []string{"if", "else_if"},
		Description: "Runs when no if or else_if before it ran.",
	},
	{
		Key: "trigger_if", KeywordClass: KeywordClassConditional, Shape: ShapeEnclosing, Phrase: "if",
		Description: "Checks what is inside it only when its limit holds.",
	},
	{
		Key:          "trigger_else_if",
		KeywordClass: KeywordClassConditional,
		Shape:        ShapeEnclosing,
		Follows:      []string{"trigger_if", "trigger_else_if"},
		Phrase:       "else if",
		Description:  "Checks what is inside it when the trigger_if before it was skipped and its own limit holds.",
	},
	{
		Key:          "trigger_else",
		KeywordClass: KeywordClassConditional,
		Shape:        ShapeEnclosing,
		Follows:      []string{"trigger_if", "trigger_else_if"},
		Phrase:       "else",
		Description:  "Checks what is inside it when every trigger_if before it was skipped.",
	},
	// an else inside a progress_condition takes over when its limit fails, and may hold an else of
	// its own (Vic3 scripted_progress_bars.md)
	{
		Games:        vic3,
		Key:          "else",
		Parent:       "progress_condition",
		KeywordClass: KeywordClassConditional,
		Shape:        ShapeEnclosing,
		Recursive:    true,
		Description:  "Takes over when the limit of the progress condition or the else around it fails.",
	},
	{
		Key: "limit", KeywordClass: KeywordClassConditional, Shape: ShapeTriggers, Phrase: "when",
		Description: "The conditions an if, exists, a list, a while or a trigger_if checks first.",
	},
	{
		Key: "alternative_limit", KeywordClass: KeywordClassConditional, Shape: ShapeTriggers,
		Description: "A second limit a list falls back to when its limit matches nothing.",
	},
	{
		Key: "calc_true_if", KeywordClass: KeywordClassConditional, Shape: ShapeTriggers, Phrase: "at least the amount of",
		Description: "True when at least amount of the triggers inside it are true.",
	},

	// a switch is trigger = <a trigger>, a block for each value and fallback = { }
	{
		Key: "switch", KeywordClass: KeywordClassConditional, Shape: ShapeEnclosing,
		Description: "Reads one trigger and runs the case whose value matches, else the fallback.",
	},
	{
		Key: "trigger", Parent: "switch", KeywordClass: KeywordClassConditional, ValueDatabase: DumpTriggers,
		Description: "The trigger whose value picks the case.",
	},
	{
		Key: "fallback", Parent: "switch", KeywordClass: KeywordClassConditional, Shape: ShapeEnclosing,
		Description: "Runs when no case matches.",
	},
	{
		Key: AnyKey, Parent: "switch", Shape: ShapeEnclosing,
		Description: "One case of a switch: runs when the trigger's value is this.",
	},

	{
		Key: "while", KeywordClass: KeywordClassFlow, Shape: ShapeEffects,
		Description: "Repeats what is inside it while its limit holds, or count times.",
	},
	{
		Key: "random", KeywordClass: KeywordClassFlow, Shape: ShapeEffects,
		Description: "Runs what is inside it with the chance given, else nothing.",
	},
	{
		Key: "random_list", KeywordClass: KeywordClassFlow,
		Description: "Picks one branch at random; each branch's number is its weight.",
	},
	{
		Key: jomini.NumberKey, Parent: "random_list", Shape: ShapeEffects, Caller: AnyCall, Weighted: true,
		Description: "One branch of a random list; its number is how likely it is.",
	},
	{
		Key: "hidden_effect", KeywordClass: KeywordClassTooltip, Shape: ShapeEffects,
		Description: "Runs its effects without showing them in the tooltip.",
	},
	{
		Key: "show_as_tooltip", KeywordClass: KeywordClassTooltip, Shape: ShapeEffects, Preview: true,
		Description: "Shows its effects in the tooltip without running them.",
	},

	{
		Key: "value", Holders: []Shape{ShapeValue}, KeywordClass: KeywordClassMath, Shape: ShapeValue,
		Description: "The number a script value starts from, or is set to.",
	},
	{
		Key: "value", Holders: []Shape{ShapeArguments}, KeywordClass: KeywordClassMath, Shape: ShapeValue,
		Description: "The number the effect or trigger takes, or a script value that works it out.",
	},
	{
		Key: "add", Holders: []Shape{ShapeValue}, KeywordClass: KeywordClassMath, Shape: ShapeValue,
		Description: "Adds the number or script value given.",
	},
	{
		Key: "subtract", Holders: []Shape{ShapeValue}, KeywordClass: KeywordClassMath, Shape: ShapeValue,
		Description: "Subtracts the number or script value given.",
	},
	{
		Key: "multiply", Holders: []Shape{ShapeValue}, KeywordClass: KeywordClassMath, Shape: ShapeValue,
		Description: "Multiplies by the number or script value given.",
	},
	{
		Key: "divide", Holders: []Shape{ShapeValue}, KeywordClass: KeywordClassMath, Shape: ShapeValue,
		Description: "Divides by the number or script value given.",
	},
	{
		Key: "modulo", Holders: []Shape{ShapeValue}, KeywordClass: KeywordClassMath, Shape: ShapeValue,
		Description: "Keeps the remainder of dividing by the number given.",
	},
	{
		Key: "min", Holders: []Shape{ShapeValue}, KeywordClass: KeywordClassMath, Shape: ShapeValue,
		Description: "Keeps the result at least the number given.",
	},
	{
		Key: "max", Holders: []Shape{ShapeValue}, KeywordClass: KeywordClassMath, Shape: ShapeValue,
		Description: "Keeps the result at most the number given.",
	},
	{
		Key: "round", Holders: []Shape{ShapeValue}, KeywordClass: KeywordClassMath, Shape: ShapeValue,
		Description: "Rounds the result to the nearest whole number.",
	},
	{
		Key: "round_to", Holders: []Shape{ShapeValue}, KeywordClass: KeywordClassMath, Shape: ShapeValue,
		Description: "Rounds the result to the nearest multiple of the number given.",
	},
	// _script_values.info:38
	{
		Key: "pow", Holders: []Shape{ShapeValue}, KeywordClass: KeywordClassMath, Shape: ShapeValue,
		Description: "Raises the result to the power of the number given.",
	},
	{
		Key: "ceiling", Holders: []Shape{ShapeValue}, KeywordClass: KeywordClassMath, Shape: ShapeValue,
		Description: "Rounds the result up to a whole number.",
	},
	{
		Key: "floor", Holders: []Shape{ShapeValue}, KeywordClass: KeywordClassMath, Shape: ShapeValue,
		Description: "Rounds the result down to a whole number.",
	},
	{
		Key: "fixed_range", Holders: []Shape{ShapeValue}, KeywordClass: KeywordClassMath, Shape: ShapeValue,
		Description: "Keeps the result between the min and max inside it.",
	},
	{
		Key: "integer_range", Holders: []Shape{ShapeValue}, KeywordClass: KeywordClassMath, Shape: ShapeValue,
		Description: "Keeps the result a whole number between the min and max inside it.",
	},
	{
		Key: "abs", Holders: []Shape{ShapeValue}, KeywordClass: KeywordClassMath, Shape: ShapeValue,
		Description: "Drops the result's sign.",
	},
	// _script_values.info:48-49
	{Key: "desc", Holders: []Shape{ShapeValue}, Shape: ShapeDescription, Description: textDescription},
	{
		Key: "format", Holders: []Shape{ShapeValue}, Shape: ShapeDescription,
		Description: "The text that lays out this block's line when the value is broken down.",
	},
	// EU5 in_game/common/international_organizations/hre.txt:897
	{
		Key: "desc_sort_order", Holders: []Shape{ShapeValue}, KeywordClass: KeywordClassTooltip,
		Description: "Where this block's line sorts when the value is broken down: the lowest comes last.",
	},
	{
		Key: "save_temporary_value_as", Holders: []Shape{ShapeValue}, KeywordClass: KeywordClassSaving, Shape: ShapeArguments,
		Description: "Remembers a value under a key until this script value ends.",
	},
	// a weight block: CK3 _scripted_modifiers.info:13-22, EU5 scripted_modifiers.info:8-22, Vic3
	// _on_actions.md:50-55
	{
		Key: "base", Holders: []Shape{ShapeValue}, KeywordClass: KeywordClassMath, Shape: ShapeValue,
		Description: "The number a weight starts from.",
	},
	// the CK3 wiki's Weight modifier page
	{
		Key: "factor", Holders: []Shape{ShapeValue}, KeywordClass: KeywordClassMath, Shape: ShapeValue,
		Description: "Multiplies the weight by the number given.",
	},
	{
		Key: "modifier", Holders: []Shape{ShapeValue}, Shape: ShapeValue,
		Description: "Changes the weight by its add or factor when the triggers inside it hold.",
	},
	// common/character_interactions/00_alliance.txt:648 writes a weight modifier's conditions in it
	{
		Key: "trigger", Holders: []Shape{ShapeValue}, Shape: ShapeTriggers,
		Description: "The conditions that must hold for the modifier around it to apply.",
	},
	{
		Key: "opinion_modifier", Holders: []Shape{ShapeValue}, Shape: ShapeArguments,
		Description: "Changes the weight by how much one character likes another.",
	},
	{
		Key: "compare_modifier", Holders: []Shape{ShapeValue}, Shape: ShapeArguments,
		Description: "Changes the weight by how a value of one character compares with another's.",
	},
	// CK3 character_interactions/00_scheme_interactions.txt:2099 and
	// schemes/scheme_types/befriend_scheme.txt:315
	{
		Games: ck3, Key: "compatibility_modifier", Holders: []Shape{ShapeValue}, Shape: ShapeArguments,
		Description: "Changes the weight by how well two characters' traits get along.",
	},

	{
		Key: "first_valid", Holders: []Shape{ShapeDescription}, KeywordClass: KeywordClassTooltip, Shape: ShapeDescription,
		Description: "Shows the first text inside it whose trigger holds.",
	},
	{
		Key: "random_valid", Holders: []Shape{ShapeDescription}, KeywordClass: KeywordClassTooltip, Shape: ShapeDescription,
		Description: "Shows one of the texts inside it whose trigger holds, at random.",
	},
	{
		Key: "triggered_desc", Holders: []Shape{ShapeDescription}, KeywordClass: KeywordClassTooltip, Shape: ShapeDescription,
		Description: "A text shown only when its trigger holds.",
	},
	{
		Key: "trigger", Holders: []Shape{ShapeDescription}, Shape: ShapeTriggers,
		Description: "The conditions that must hold for the block around it to count.",
	},
	// a desc given a value is the text itself
	{Key: "desc", Holders: []Shape{ShapeDescription}, Shape: ShapeDescription, Description: textDescription},

	{
		Key: "every_*", KeywordClass: KeywordClassList, Shape: ShapeEffects,
		Description: "Runs the effects inside it on every item of the list named after every_.",
	},
	{
		Key: "random_*", KeywordClass: KeywordClassList, Shape: ShapeEffects,
		Description: "Runs the effects inside it on one random item of the list.",
	},
	{
		Key: "ordered_*", KeywordClass: KeywordClassList, Shape: ShapeEffects,
		Description: "Runs the effects inside it on the items of the list in the order given.",
	},
	{
		Key: "any_*", KeywordClass: KeywordClassList, Shape: ShapeTriggers, Phrase: "any %s where",
		Description: "True when at least one item of the list passes the triggers inside it.",
	},
	// no dump declares a list's custom text; the games write it inside every_ and ordered_ lists
	// only
	{
		Key: "custom", Parent: "every_*", KeywordClass: KeywordClassTooltip, Shape: ShapeDescription,
		Description: customDescription,
	},
	{
		Key: "custom", Parent: "ordered_*", KeywordClass: KeywordClassTooltip, Shape: ShapeDescription,
		Description: customDescription,
	},
}

// ListKeywords returns the keywords of the game, in the order a lookup tries them.
func (d *Dialect) ListKeywords() []Keyword {
	return slices.DeleteFunc(slices.Clone(keywords), func(keyword Keyword) bool { return !d.Matches(keyword.Games) })
}

// keywordsByKey holds the rows of keywords by their key, in their order. The walk looks a keyword
// up at every key it reads.
var keywordsByKey = sync.OnceValue(func() map[string][]Keyword {
	byKey := map[string][]Keyword{}
	for _, keyword := range keywords {
		byKey[keyword.Key] = append(byKey[keyword.Key], keyword)
	}

	return byKey
})

// LookupKeyword returns the keyword a key is, in any letter case, written in a block of the given
// shape and parent key. A keyword whose block holds script fits only a key written with a block,
// so EU5's limit = janissary_unit_limit is a field. Rows such as every_* are left to
// MatchListIterator.
func (d *Dialect) LookupKeyword(shape Shape, parent, key string, block bool) (Keyword, bool) {
	parent, key = strings.ToLower(parent), strings.ToLower(key)
	keys := []string{key, AnyKey}
	if jomini.Classify(key).IsNumberKey() {
		keys = []string{key, jomini.NumberKey, AnyKey}
	}

	byKey := keywordsByKey()
	for _, hasParent := range []bool{true, false} {
		for _, wanted := range keys {
			for _, keyword := range byKey[wanted] {
				fits := (keyword.Parent != "") == hasParent && d.isWrittenIn(keyword, shape, parent)
				if fits && (block || !keyword.holdsScript()) {
					return keyword, true
				}
			}
		}
	}

	return Keyword{}, false
}

// ListBlockKeywords returns the keywords that may be written in a block of the given shape and
// parent key, in the order a lookup tries them. Rows that stand for many keys, as every_* does, are
// left out.
func (d *Dialect) ListBlockKeywords(shape Shape, parent string) []Keyword {
	parent = strings.ToLower(parent)

	var written []Keyword
	for _, keyword := range keywords {
		isLiteral := !strings.HasSuffix(keyword.Key, "*") && keyword.Key != AnyKey && keyword.Key != jomini.NumberKey
		if isLiteral && d.isWrittenIn(keyword, shape, parent) {
			written = append(written, keyword)
		}
	}

	return written
}

// scriptShapes are the shapes of the blocks that hold script. A keyword that lists no holders may
// be written in any of them.
var scriptShapes = []Shape{
	ShapeTriggers, ShapeEffects, ShapeValue, ShapeSetup, ShapeUnknown,
	ShapeArguments, ShapeEffectArguments, ShapeTriggerArguments,
}

// IsScriptShape reports whether a block of the shape holds script.
func IsScriptShape(shape Shape) bool {
	return slices.Contains(scriptShapes, shape)
}

// isWrittenIn reports whether a keyword holds for the game and may be written in a block of the
// given shape and lower-case parent key.
func (d *Dialect) isWrittenIn(keyword Keyword, shape Shape, parent string) bool {
	prefix, isPrefix := strings.CutSuffix(keyword.Parent, "*")
	isUnder := keyword.Parent == "" || keyword.Parent == parent || isPrefix && strings.HasPrefix(parent, prefix)
	if !d.Matches(keyword.Games) || !isUnder {
		return false
	}

	holders := keyword.Holders
	if keyword.Parent == "" && len(holders) == 0 {
		holders = scriptShapes
	}

	return len(holders) == 0 || slices.Contains(holders, shape)
}

// listIterators are the rows of keywords, such as every_*, that stand for every key that starts
// with them.
var listIterators = sync.OnceValue(func() []Keyword {
	return slices.DeleteFunc(slices.Clone(keywords), func(keyword Keyword) bool {
		return !strings.HasSuffix(keyword.Key, "*")
	})
})

// MatchListIterator returns the keyword, such as every_*, that a key starts with. The block of such
// a key runs once for each item of a list, in that item's scope. It returns false where the key
// starts with none.
func MatchListIterator(key string) (Keyword, bool) {
	for _, keyword := range listIterators() {
		if strings.HasPrefix(key, strings.TrimSuffix(keyword.Key, "*")) {
			return keyword, true
		}
	}

	return Keyword{}, false
}

// FindJoinKeyword returns the keyword of the key a data function that joins conditions has, as AND
// for And, and false for any other step. A count of arguments its key ends in, as in And3, is no
// part of the key.
func FindJoinKeyword(step jomini.DataCallStep) (Keyword, bool) {
	key := strings.ToLower(strings.TrimRight(step.Text, "0123456789"))
	for _, keyword := range keywords {
		if keyword.Key == key && keyword.KeywordClass == KeywordClassLogical && keyword.Shape == ShapeTriggers {
			return keyword, true
		}
	}

	return Keyword{}, false
}

// A ShapeRow is how a block of one shape reads the keys and values in it.
type ShapeRow struct {
	// Takes lists what a key that is no keyword is tried as, in order. The first that has the key
	// wins.
	Takes []string

	// Caller is the caller a call in the block is made from. AnyCall lets it call anything that can
	// be called.
	Caller string

	// Values is the database every value in the block names, and "" for none.
	Values string

	// Blocks is what a block in it holds where nothing explains the block's key, and "" for none.
	Blocks Shape

	// Encloses is what a block in it holds when the block's key is an event target or a keyword
	// such as if, and "" for the shape itself.
	Encloses Shape
}

// What a key may be tried as, beside an effect, a trigger and an event target.
const (
	// TakeCalls is a scripted definition the key calls, the file's own first.
	TakeCalls = "calls"

	// TakeDeclared is a field that a row, the dumps or a doc file declare. TakeVanilla is a field
	// only the game's own files write.
	TakeDeclared = "declared"
	TakeVanilla  = "vanilla"

	// TakeDocFile is a field a doc file writes for the block's database.
	TakeDocFile = "doc file"

	// TakeOwn is any field the block has.
	TakeOwn = "own"

	// TakeBareEventTargets is an event target, but a plain key given a plain value, which is more
	// likely a field.
	TakeBareEventTargets = "bare event targets"

	// TakeModifiers is a modifier the dumps list. TakeModifierTypes is any plain key, read as the
	// key of a modifier type.
	TakeModifiers     = "modifiers"
	TakeModifierTypes = "modifier types"

	// TakeUnknown is any plain key that is no event's key, read as a call of something nothing
	// defines.
	TakeUnknown = "unknown"
)

// effectTakes and scriptTakes are what a key is tried as in a block of effects, and in a block that
// may hold any script.
var (
	effectTakes = []string{TakeCalls, TakeDeclared, DumpEffects, TakeVanilla, TakeBareEventTargets, TakeUnknown}
	scriptTakes = []string{
		TakeCalls, TakeDeclared, DumpEffects, DumpTriggers, TakeVanilla, DumpEventTargets, TakeUnknown,
	}
)

// shapeRows holds how a block of each shape is read. In a block of an effect's or a trigger's
// arguments, a key nothing explains is a call of anything and is never reported: it may be an
// argument the dumps do not list.
var shapeRows = map[Shape]ShapeRow{
	ShapeArguments:       {Takes: scriptTakes, Caller: AnyCall},
	ShapeEffectArguments: {Takes: effectTakes, Caller: AnyCall, Encloses: ShapeEffects},
	ShapeEffects:         {Takes: effectTakes, Caller: CallEffect},
	// _events.info:313-318 writes a description's texts as localization keys
	ShapeDescription: {Values: Localization},
	ShapeFields:      {Takes: []string{TakeOwn}},
	ShapeModifiers:   {Takes: []string{TakeModifiers, TakeDeclared, TakeVanilla, TakeModifierTypes}},
	ShapeParameters:  {Takes: []string{TakeOwn}},
	ShapeSetup: {
		Takes:  []string{TakeDeclared, TakeDocFile, TakeCalls, DumpEffects, TakeVanilla, DumpEventTargets, TakeUnknown},
		Caller: CallEffect,
	},
	ShapeTriggerArguments: {
		Takes:    []string{TakeCalls, TakeDeclared, DumpTriggers, TakeVanilla, TakeBareEventTargets, TakeUnknown},
		Caller:   AnyCall,
		Encloses: ShapeTriggers,
	},
	ShapeTriggers: {
		Takes:  []string{TakeCalls, TakeDeclared, DumpTriggers, TakeVanilla, DumpEventTargets, TakeUnknown},
		Caller: CallTrigger,
	},
	ShapeUnknown: {
		Takes:  []string{TakeCalls, TakeDeclared, DumpEffects, DumpTriggers, DumpEventTargets, TakeOwn, TakeUnknown},
		Caller: AnyCall,
	},
	ShapeValue:  {Takes: scriptTakes, Caller: CallValue},
	ShapeWidget: {Takes: []string{TakeCalls, TakeOwn, TakeUnknown}, Caller: GUIWidgetTypeCalls, Blocks: ShapeWidget},
}

// LookupShapeRow returns how a block of a shape is read, and false for a shape no row reads.
func LookupShapeRow(shape Shape) (ShapeRow, bool) {
	shapeRow, ok := shapeRows[shape]

	return shapeRow, ok
}
