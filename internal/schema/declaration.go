package schema

import (
	"cmp"
	"path"
	"slices"
	"strings"
	"sync"

	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/jomini"
)

// declaration.go holds what is said of each database before any file is read: where its
// definitions are written, how they are named, where they are called from, their texts and
// pictures, and what PMT calls the database and draws it as.

// A Declaration is what the games' documents and files say about one database. A definition is
// known by the key of its block at the top of a file, as brave in brave = { … }, unless the
// declaration says otherwise.
type Declaration struct {
	// Folder is the folder or file the definitions are written in. Name is the database's name
	// where it has no folder, as gui.type.
	Folder string
	Name   string

	// Games are the games the row holds for, every game if none.
	Games []game.ID

	DatabaseType DatabaseType

	// KeyField is the key inside a definition whose value is the definition's key, as id = x. It
	// is "" where the key of the block is.
	KeyField string

	DefinedBy DefinedBy

	// RootKey is the key inside a definition whose value is the scope type its script starts in,
	// and "" for a database with no such key.
	RootKey string

	// HolderKeys are the keys at the top of a file whose blocks only hold definitions, and are no
	// definition themselves.
	HolderKeys []string

	// DeclaringKeys are the keys that declare a definition of this database inside a file of
	// another, as scripted_effect x = { } does.
	DeclaringKeys []string

	// Aliases are the keys inside a definition whose value is a second key for it, as group = x,
	// each with the database the second key is in, "" for this one.
	Aliases map[string]string

	Nestings []Nesting

	// RunOrder lists the blocks of a definition in the order the game runs them. Blocks that are
	// not listed run after them.
	RunOrder []string

	// Shape is what the block of a definition holds, and "" for a block of its own fields.
	Shape Shape

	// Target is the database whose definitions these set up or are named after, as a title's
	// history is named after its title, and "" for none.
	Target string

	// Mirrors is whether the definitions are named after those of several other databases.
	// FoldsCase is whether keys match in any letter case.
	Mirrors   bool
	FoldsCase bool

	// Prefixes are the event targets that take a key of this database after a colon, as dynasty
	// does in dynasty:<key>.
	Prefixes []string

	// Separator is what joins a definition's key to the key of a nested definition, as | does in
	// NAI|X, and "" for a database with none.
	Separator string

	// AllowsUndefined is whether a key written for this database need not be defined in it. The
	// game then reads localization keys built on the key, as <effect>_first.
	AllowsUndefined bool

	// Callers are where a definition is called from by its key: a block of triggers, effects or a
	// value, or a GUI key. They are none for a database whose definitions are not called.
	Callers []string

	// Parameters is whether a call may pass parameters. Local is whether a definition can be called
	// only in the file that declares it.
	Parameters bool
	Local      bool

	// Values are the values a call may write where it passes no parameters, as yes in
	// my_trigger = yes. They are none where a call writes none.
	Values []string

	// WinnerRules say which copy of a key the game keeps. The first that holds for the game is
	// taken. With none, the game's rule for the folder holds.
	WinnerRules []WinnerRule

	// References are the keys inside a definition whose values are keys of definitions or files.
	// Fields are the keys of a definition that no dump describes.
	References []KeyReference
	Fields     []DatabaseField
}

// Database returns the name of the declaration's database: the name the row gives, else the one
// its folder gives.
func (d Declaration) Database() string {
	if d.Name != "" {
		return d.Name
	}

	return ToDatabase(d.Folder)
}

// DumpDatabase returns the database of the dumps that a call of the definitions stands beside:
// effects where their block holds effects, triggers where it holds triggers, else "".
func (d Declaration) DumpDatabase() string {
	switch {
	case len(d.Callers) == 0:
		return ""
	case d.Shape == ShapeEffects:
		return DumpEffects
	case d.Shape == ShapeTriggers:
		return DumpTriggers
	}

	return ""
}

// Proves returns what a block may hold if a key in it calls one of the definitions, as triggers
// where a block of triggers calls them. A call from a GUI key proves nothing.
func (d Declaration) Proves() []Shape {
	var shapes []Shape
	for _, caller := range d.Callers {
		if shape, ok := callerShapes[blockCaller(caller)]; ok {
			shapes = append(shapes, shape)
		}
	}

	return shapes
}

// A DefinedBy is what makes a definition of a database, where the key of a block at the top of a
// file does not. The zero DefinedBy is that key.
type DefinedBy string

// What makes a definition.
const (
	// DefinedByFile says each file is one definition.
	DefinedByFile DefinedBy = "file"

	// DefinedByColumn says each row of a table file is one, known by its first column.
	DefinedByColumn DefinedBy = "column"

	// DefinedByNothing says the database's files define nothing.
	DefinedByNothing DefinedBy = "nothing"
)

// A DatabaseType is what the definitions of a database are, where PMT treats them in a way of its
// own. The zero DatabaseType is any other database.
type DatabaseType string

// The types PMT reads in a way of its own.
const (
	TypeEvent    DatabaseType = "event"
	TypeOnAction DatabaseType = "on_action"
	TypeDecision DatabaseType = "decision"
	TypeMessage  DatabaseType = "message"
	TypeList     DatabaseType = "list"
	TypeConcept  DatabaseType = "concept"
	TypeModifier DatabaseType = "modifier"
)

// The types Almanac draws.
const (
	// TypeGood is a good, as wood is. TypeGoodCategory is a group of goods, as CK3's
	// trade_category_mandala_arms is.
	TypeGood         DatabaseType = "good"
	TypeGoodCategory DatabaseType = "good_category"

	// TypeBuilding is a building, a level of one in CK3. TypeBuildingGroup is what holds buildings:
	// a district, a holding, a category.
	TypeBuilding      DatabaseType = "building"
	TypeBuildingGroup DatabaseType = "building_group"

	// TypeProductionMethodGroup is a slot of production methods, and TypeProductionMethod a way a
	// building produces.
	TypeProductionMethodGroup DatabaseType = "production_method_group"
	TypeProductionMethod      DatabaseType = "production_method"

	// TypeTechnology is a technology, an innovation or an advance, and TypeEra the era or age it
	// belongs to.
	TypeTechnology DatabaseType = "technology"
	TypeEra        DatabaseType = "era"

	// TypeDemand is a demand for goods that is no building, as a pop need or an army's upkeep.
	TypeDemand DatabaseType = "demand"
)

// A Nesting is a database whose definitions are written as keys inside the definitions of another
// database, its parent.
type Nesting struct {
	// Games are the games the row holds for, every game if none.
	Games []game.ID

	// Parent is the folder or file of the parent database. A nesting a declaration lists leaves it
	// empty, and ListNestings fills it in.
	Parent string

	// DatabaseType is what the nested definitions are, as a declaration's is.
	DatabaseType DatabaseType

	// Sets is whether the keys define nothing: they only switch a key on, or give a definition a
	// second key.
	Sets bool

	// KeyPath is the way from a definition of the parent to the block the keys are written in, as
	// keys joined by slashes, and "" for the definition's own block. * stands for any key and **
	// for any number of keys.
	KeyPath string

	// Database is the nesting's own name, which follows the parent's name and a dot. It is "" where
	// the definitions belong to the parent's database.
	Database string

	// Keys is the glob a key must fit to be a definition; any other key is a field. It is "" where
	// every key is a definition.
	Keys string

	// KeyField is the key inside a definition whose value is the definition's key, and "" where
	// the key of its block is.
	KeyField string

	// Target is another database, of which each definition here sets one up, and "" for none.
	Target string

	// Prefixes are as a declaration's Prefixes are.
	Prefixes []string

	// WinnerRule says which copy of a key the game keeps. The zero WinnerRule leaves it to the
	// game's rule for the folder.
	WinnerRule WinnerRule

	// Fields are the keys of a nested definition that no dump describes.
	Fields []DatabaseField
}

// JoinDatabase returns the name of the database the nesting's definitions belong to: the parent's
// name, a dot and the nesting's own, or the parent's alone for a nesting with no name of its own.
func (n Nesting) JoinDatabase() string {
	if n.Database == "" {
		return ToDatabase(n.Parent)
	}

	return ToDatabase(n.Parent) + "." + n.Database
}

// A KeyReference is one key inside the definitions of a database whose values are keys of
// definitions or files.
type KeyReference struct {
	// Games are the games the row holds for, every game if none.
	Games []game.ID

	// KeyPath is the way from the definition to the key, as keys joined by slashes, with
	// jomini.NumberKey for a key that is a number. For the widgets of a GUI file it is one key,
	// wherever in a widget it is written.
	KeyPath string

	// Target is the database the values are keys of, and "" for the database the row is in.
	Target string

	// Also is a second database the values may name, as an EU5 building's possible methods may
	// name another building's unique method, and "" for none.
	Also string

	// Folder is the folder of a file that a value names below it, for a value that does not start
	// at the games' gfx folder. It is "" where the values are no such files.
	Folder string

	// Extension is what the game adds to a value to find its file, as .txt for an include, and ""
	// where the value names the whole file.
	Extension string

	// Literal is whether the game shows a value as written where nothing defines its key, as a GUI
	// text = "Hello" shows Hello.
	Literal bool

	// Picture is which of its definition's pictures a value leads to.
	Picture Picture
}

// ToRelativePath returns the file a value names at the reference's key: the value with the
// reference's extension, in its folder where the value does not start at the games' gfx folder, as
// CK3's type_icon = "duchy_buildings/dragon_kiln.dds".
func (r KeyReference) ToRelativePath(value string) string {
	if r.Folder != "" && !strings.HasPrefix(value, "gfx/") {
		value = r.Folder + "/" + value
	}

	return value + r.Extension
}

// A Picture is which of a definition's pictures a value leads to: its icon, drawn beside its key,
// or its painting, drawn behind it. The zero Picture is none.
type Picture uint8

// The pictures of a definition.
const (
	PictureIcon Picture = iota + 1
	PicturePainting
)

// A DatabaseField is one key inside the definitions of a database, with what no dump says of it.
type DatabaseField struct {
	// Games are the games the row holds for, every game if none.
	Games []game.ID

	// KeyPath is the way from the definition to the key, as keys joined by slashes, with
	// jomini.NumberKey for a key that is a number, and "" for the definition's own block.
	KeyPath string

	// Keys is the database whose definitions the keys of the field's block name, as the goods an
	// EU5 production method takes, and "" where its keys name nothing.
	Keys string

	// Shape is what the key's block holds, and "" where the row does not say.
	Shape Shape

	// Weighted is whether the key is a number that is a chance: its share of the numbers written
	// beside it.
	Weighted bool

	// Description is the key's hover text.
	Description string
}

// ModifierPrefix is the key of a CK3 modifier's format that names the text shown before its value,
// and ModifierPrefixEnding how that text's key ends. Without the ending the key is the modifier's:
// fort_level writes prefix = MOD_HOLDING_FORT_LEVEL_PREFIX
// (common/modifier_definition_formats/00_definitions.txt:2642-2645), and MOD_HOLDING_FORT_LEVEL
// names it (localization/english/modifiers/modifiers_l_english.yml:974).
const (
	ModifierPrefix       = "prefix"
	ModifierPrefixEnding = "_PREFIX"
)

// modifierFormats is CK3's database of how each modifier's value is written. Vic3 and EU5 write
// the same keys in the database Schema.ModifierTypes names.
const modifierFormats = "modifier_definition_formats"

// Localization is the database of localization keys, and File the database of file paths. Neither
// has definitions written in script.
const (
	Localization = "localization"
	File         = "file"
)

// illustrationTags is the database of the tags EU5's event illustrations are picked by, and
// imageTags of those its images are.
const (
	illustrationTags = "illustration_tags"
	imageTags        = "image_tags"
)

// CustomLocalization is the database of the customizable localizations.
const CustomLocalization = "customizable_localization"

// Constant is the database of the constants a file writes for itself as @key = value. A constant
// holds only in its own file.
const Constant = "constant"

// EventNamespaceKey is the key an events file declares a namespace with. A file may declare
// several, and its events are known as <namespace>.N.
const EventNamespaceKey = "namespace"

// TitleKey is the key whose value is the localization key of a definition's title, as in an
// event's title = <key>.
const TitleKey = "title"

// DescriptionKey is the key that gives an event's description: a localization key, or a block
// that chooses one.
const DescriptionKey = "desc"

// TextKey is the key whose value is a text's localization key inside a block that chooses the
// text, as in an option's name = { trigger = { … } text = <key> }.
const TextKey = "text"

// SetupFolder is the folder the start setup rows are written for. Every folder a bookmark names is
// read as if its files were here; no real folder of this name is a start.
const SetupFolder = "setup/start"

// The callers a scripted definition is called from: a block of triggers, of effects and of a
// value.
const (
	CallTrigger = "trigger"
	CallEffect  = "effect"
	CallValue   = "value"
)

// A blockCaller is a caller whose call proves what its block holds.
type blockCaller string

// callerShapes holds what a block holds for each caller that proves it.
var callerShapes = map[blockCaller]Shape{CallEffect: ShapeEffects, CallTrigger: ShapeTriggers, CallValue: ShapeValue}

// GameRuleSettings is the database of the settings of the game rules. GameRuleTrigger is the
// trigger that asks whether a rule is set to the setting it names. The three games write them
// alike: CK3 _game_rules.info:1-20, Vic3 game_rules.md:1-12 and EU5
// main_menu/common/game_rules/_game_rules.info:1-19.
const (
	GameRuleSettings = "game_rules.setting"
	GameRuleTrigger  = "has_game_rule"
)

// The blocks of an on_action and of an event in the order they run, as the games' own documents
// write them.
var (
	onActionOrder = []string{"trigger", "effect", "events"}
	ck3EventOrder = []string{"trigger", "immediate", "title", "desc", "option", "after"}
	eventOrder    = []string{"trigger", "immediate", "option", "after"}
)

// The hover texts of the events and on_actions an on_action picks one of by chance.
const (
	randomEventDescription = "One event the on_action can pick; its number is how likely it is. " +
		"An event of 0 is a chance that none fires."
	randomOnActionDescription = "One on_action the on_action can pick; its number is how likely it is."
)

// portraitAnimations is the database of the animations a portrait plays.
const portraitAnimations = "gfx/portraits/portrait_animations"

// traitIcons is the folder of CK3's trait icons.
const traitIcons = "gfx/interface/icons/traits"

// SetupCountries is the database of the countries EU5's start setup sets up, whose keys are the
// countries' tags.
const SetupCountries = "setup/countries"

// namedLocations is the database of the locations EU5's start setup names.
const namedLocations = "map_data/named_locations"

// onActionWinnerRule says what the game keeps of several copies of one on_action: it joins their
// lists, and their trigger or effect blocks conflict.
var onActionWinnerRule = WinnerRule{Pick: PickMerge, ConflictBlocks: []string{"trigger", "effect"}}

// guiTypeWinnerRules say which copy of a GUI type or template each game keeps: the first loaded in
// CK3 (the CK3 wiki's Modding page: types in UI files use FIOS) and Vic3 (its wiki's GUI types),
// and the last by its mod's place in the load order in EU5 (its wiki, l.155).
var guiTypeWinnerRules = []WinnerRule{
	{Games: ck3AndVic3, Pick: PickFirst},
	{Games: eu5, Pick: PickLast, ByLoadOrder: true},
}

// scriptedWinnerRules say which copy of a scripted effect or trigger Vic3 and EU5 keep. There
// INJECT: acts as REPLACE: does (the Vic3 wiki's Behavior, and the EU5 wiki, l.92).
var scriptedWinnerRules = []WinnerRule{
	{Games: vic3AndEU5, Pick: PickFirst, EntryModes: EntryModeTop, Injection: InjectionReplaces},
}

// unknownInjectionRules say which copy of a scripted rule or a script value Vic3 keeps. The Vic3
// wiki's list of folders gives them REPLACE: only, and does not say whether INJECT: is refused or
// acts as REPLACE: does.
var unknownInjectionRules = []WinnerRule{
	{Games: vic3, Pick: PickFirst, EntryModes: EntryModeTop, Injection: InjectionUnknown},
}

// customTextReferences says that each text of a customizable localization names its localization
// key: CK3 common/customizable_localization/_custom_loc.info:18-38, EU5
// in_game/common/customizable_localization/customizable_localization.info:1-10, and Vic3's own
// files there.
var customTextReferences = []KeyReference{{KeyPath: "text/localization_key", Target: Localization}}

// The keys of an on_action whose values name on_actions and events, and the two lists whose keys
// are chances, one event or one on_action being picked to fire. The games name the list of
// on_actions differently: random_on_action in CK3 (_on_actions.info:47-80) and EU5,
// random_on_actions in Vic3 (_on_actions.md:58-90).
var (
	onActionReferences = []KeyReference{
		{KeyPath: "on_actions"},
		{KeyPath: "random_on_action/<number>"},
		{KeyPath: "first_valid_on_action"},
		{KeyPath: "fallback"},
		{KeyPath: "events", Target: "events"},
		{KeyPath: "random_events/<number>", Target: "events"},
		{KeyPath: "first_valid", Target: "events"},
	}
	vic3OnActionReferences = []KeyReference{
		{KeyPath: "on_actions"},
		{KeyPath: "random_on_actions/<number>"},
		{KeyPath: "first_valid_on_action"},
		{KeyPath: "fallback"},
		{KeyPath: "events", Target: "events"},
		{KeyPath: "random_events/<number>", Target: "events"},
		{KeyPath: "first_valid", Target: "events"},
	}
	onActionFields = []DatabaseField{
		{KeyPath: "random_events/<number>", Weighted: true, Description: randomEventDescription},
		{KeyPath: "random_on_action/<number>", Weighted: true, Description: randomOnActionDescription},
	}
	vic3OnActionFields = []DatabaseField{
		{KeyPath: "random_events/<number>", Weighted: true, Description: randomEventDescription},
		{KeyPath: "random_on_actions/<number>", Weighted: true, Description: randomOnActionDescription},
	}
)

// goodsKeys says that the keys of a definition's own block name goods.
var goodsKeys = []DatabaseField{{Keys: "goods"}}

// declarations holds the declaration of each database that needs one. The rows of one game stand
// before the rows of every game, and a row for a folder a game does not have does nothing. A
// game's rows cite its .info files unless they say otherwise.
var declarations = []Declaration{
	// CK3 and EU5 _on_action.info
	{
		Folder: "common/on_action", Games: ck3AndEU5, DatabaseType: TypeOnAction, RunOrder: onActionOrder,
		WinnerRules: []WinnerRule{onActionWinnerRule}, References: onActionReferences, Fields: onActionFields,
	},
	// scope = <type> sets an event's root scope (CK3 _events.info:12); its copies:
	// _events.info:77-83; a portrait's animation names a portrait animation (_events.info:101,107)
	{
		Folder:       "events",
		Games:        ck3,
		DatabaseType: TypeEvent,
		RootKey:      "scope",
		RunOrder:     ck3EventOrder,
		WinnerRules:  []WinnerRule{{Pick: PickHighest, PriorityKey: "id_override_priority"}},
		References: []KeyReference{
			{KeyPath: "*_portrait/animation", Target: portraitAnimations},
			{KeyPath: "*_portrait/triggered_animation/animation", Target: portraitAnimations},
			{KeyPath: "sender/animation", Target: portraitAnimations},
			{KeyPath: "sender/triggered_animation/animation", Target: portraitAnimations},
		},
	},
	// CK3 _messages.info:1; Vic3's post_notification sends one (effects.log:27072)
	{Folder: "common/messages", Games: ck3AndVic3, DatabaseType: TypeMessage},
	// _decisions.info:194,200,208
	{
		Folder: "common/decisions", Games: ck3, DatabaseType: TypeDecision,
		RunOrder: []string{"is_shown", "is_valid", "cost", "cooldown", "effect"},
	},
	// a group is also a key, which has_trait holds for any trait in it (_traits.info:3,181,183)
	{Folder: "common/traits", Games: ck3, Aliases: map[string]string{"group": "", "group_equivalence": ""}},
	// the DLC subfolder writes the same blocks
	{Folder: "common/opinion_modifiers", Games: ck3},
	// its subfolders are one database (_districts.info:44,54); a building's trade good need names a
	// category of goods (buildings/00_duchy_capital_buildings.txt:1804), and a block or a need
	// names the terrain and the potential trade good it holds for (_buildings.info:213, 242, 525,
	// 528)
	{
		Folder: "common/buildings", Games: ck3, DatabaseType: TypeBuilding,
		References: []KeyReference{
			{KeyPath: "trade_good_need/trade_good_category", Target: "trade/trade_good_categories"},
			{KeyPath: "trade_good_need/terrain", Target: "terrain_types"},
			{KeyPath: "trade_good_need/potential_trade_good", Target: "trade/trade_good_types"},
			{KeyPath: "*_terrain_modifier/terrain", Target: "terrain_types"},
			{KeyPath: "*_potential_trade_good_modifier/trade_good", Target: "trade/trade_good_types"},
		},
	},
	// the types of CK3's goods, buildings and technologies that Almanac draws
	{Folder: "common/domiciles/buildings", Games: ck3, DatabaseType: TypeBuilding},
	{Folder: "common/domiciles/types", Games: ck3, DatabaseType: TypeBuildingGroup},
	{Folder: "common/districts", Games: ck3, DatabaseType: TypeBuildingGroup},
	{Folder: "common/holdings", Games: ck3, DatabaseType: TypeBuildingGroup},
	{Folder: "common/trade/trade_good_types", Games: ck3, DatabaseType: TypeGood},
	{Folder: "common/trade/trade_good_categories", Games: ck3, DatabaseType: TypeGoodCategory},
	{Folder: "common/culture/innovations", Games: ck3, DatabaseType: TypeTechnology},
	{Folder: "common/culture/eras", Games: ck3, DatabaseType: TypeEra},
	// an outbreak's notification fires events (CK3 _epidemics.info:124-128)
	{
		Folder: "common/epidemics", Games: ck3,
		References: []KeyReference{
			{KeyPath: "outbreak_intensities/*/notification/holder_event", Target: "events"},
			{KeyPath: "outbreak_intensities/*/notification/liege_event", Target: "events"},
			{KeyPath: "outbreak_intensities/*/notification/realm_event", Target: "events"},
		},
	},
	// a title inside a title is a title; its key opens with its tier
	{Folder: "common/landed_titles", Games: ck3, Nestings: []Nesting{{Keys: "[ekdcb]_*"}}},
	// an activity's categories are unique only within it (_activity_type.info:138-141)
	{
		Folder: "common/activities/activity_types", Games: ck3,
		Nestings: []Nesting{
			{KeyPath: "options", Database: "option_category", WinnerRule: WinnerRule{Pick: PickMerge}},
			{KeyPath: "phases", Database: "phase"},
		},
	},
	{Folder: "gfx/map/map_object_data", Games: ck3AndVic3, DefinedBy: DefinedByNothing},
	// a date's liege names the title above it (CK3 history/titles/00_other_titles.txt:2525)
	{
		Folder: "history/titles", Games: ck3, Target: "landed_titles",
		References: []KeyReference{{KeyPath: "<number>/liege", Target: "landed_titles"}},
	},
	{Folder: "history/provinces", Games: ck3, Target: "map_data/definition"},
	{Folder: "history/province_mapping", Games: ck3, Target: "map_data/definition"},
	{Folder: "history/cultures", Games: ck3, DefinedBy: DefinedByFile, Target: "culture/cultures"},
	{Folder: "history/faiths", Games: ck3, Target: "religion/faith_types"},
	{Folder: "history/artifacts", Games: ck3},
	{Folder: "history/situations", Games: ck3},
	{Folder: "history/struggles", Games: ck3},
	{Folder: "history/wars", Games: ck3, DefinedBy: DefinedByNothing},
	// a date changes the character's own keys and reads any other key as an effect
	// (_characters.info:65-66,78); its copies: _characters.info:25-31
	{
		Folder: "history/characters", Games: ck3, Shape: ShapeSetup,
		WinnerRules: []WinnerRule{{
			Pick: PickHighest, PriorityKey: "history_override_priority",
			ReplacedKeys: []string{
				"name", "dna", "female", "martial", "prowess", "diplomacy", "intrigue", "stewardship", "learning", "trait",
				"father", "mother", "disallow_random_traits", "obscured", "birth",
			},
		}},
		Fields: []DatabaseField{
			{KeyPath: "<number>", Shape: ShapeSetup, Description: "What changes for the character on this date."},
		},
	},
	// _reader_export.info: what the reader reads before all other files
	{Folder: "reader_export", Games: ck3},
	{Folder: "map_data/definition.csv", Games: ck3, DefinedBy: DefinedByColumn},
	// no keyed database (_province_terrain.info:3)
	{Folder: "common/province_terrain", Games: ck3, DefinedBy: DefinedByNothing},
	// each is named after a landed title (_dynamic_definitions.info:1)
	{Folder: "common/coat_of_arms/dynamic_definitions", Games: ck3, Target: "landed_titles"},
	// scene_settings_byzantine_1_g1.txt:1-6 writes one setting's fields
	{Folder: "gfx/court_scene/scene_settings", Games: ck3, DefinedBy: DefinedByFile},
	// court_scene_environment.txt:1-10 writes one environment's fields
	{Folder: "gfx/court_scene/scene_environment", Games: ck3, DefinedBy: DefinedByFile},
	// gfx/map/environment/environment.info:1
	{Folder: "gfx/map/environment", Games: ck3, DefinedBy: DefinedByFile},
	// _dynasties.info:3
	{Folder: "common/dynasties", Games: ck3, Prefixes: []string{"dynasty"}},
	// _situations.info:206
	{Folder: "common/situation/situations", Games: ck3, Prefixes: []string{"situation"}},
	// Vic3 _on_actions.md
	{
		Folder: "common/on_actions", Games: vic3, DatabaseType: TypeOnAction, RunOrder: onActionOrder,
		WinnerRules: []WinnerRule{onActionWinnerRule}, References: vic3OnActionReferences, Fields: vic3OnActionFields,
	},
	// the Vic3 wiki and EU5 _events.info. Vic3 Events and EU5 l.169: the first copy loaded wins.
	{
		Folder: "events", Games: vic3AndEU5, DatabaseType: TypeEvent, RunOrder: eventOrder,
		WinnerRules: []WinnerRule{{Pick: PickFirst}},
		References: []KeyReference{
			{KeyPath: "title", Target: Localization},
			{KeyPath: "desc", Target: Localization},
			{Games: vic3, KeyPath: "flavor", Target: Localization},
			{Games: eu5, KeyPath: "historical_info", Target: Localization},
			{KeyPath: "option/name", Target: Localization},
		},
	},
	// an EU5 event's illustration_tags pick the illustration whose tags hold them all
	// (in_game/gfx/illustrations/database/00_illustrations.txt); a tag is defined by nothing but
	// its use
	{Name: illustrationTags, Games: eu5, AllowsUndefined: true},
	{
		Folder: "gfx/illustrations/database", Games: eu5,
		References: []KeyReference{{KeyPath: "tags/<number>", Target: illustrationTags}},
	},
	// a scene's layer picks the image whose tag it lists (in_game/gfx/scenes/00_scenes_events.txt)
	{Name: imageTags, Games: eu5, AllowsUndefined: true},
	{Folder: "gfx/images", Games: eu5, References: []KeyReference{{KeyPath: "tag", Target: imageTags}}},
	{Folder: "common/decisions", Games: vic3, DatabaseType: TypeDecision},
	// the types of Vic3's goods, buildings and technologies that Almanac draws
	{Folder: "common/goods", Games: vic3, DatabaseType: TypeGood},
	{Folder: "common/buildings", Games: vic3, DatabaseType: TypeBuilding},
	{Folder: "common/building_groups", Games: vic3, DatabaseType: TypeBuildingGroup},
	{Folder: "common/production_method_groups", Games: vic3, DatabaseType: TypeProductionMethodGroup},
	// a method lists the goods its building must reach (production_methods.md:29)
	{
		Folder: "common/production_methods", Games: vic3, DatabaseType: TypeProductionMethod,
		References: []KeyReference{{KeyPath: "required_input_goods", Target: "goods"}},
	},
	{Folder: "common/technology/technologies", Games: vic3, DatabaseType: TypeTechnology},
	{Folder: "common/technology/eras", Games: vic3, DatabaseType: TypeEra},
	{Folder: "gfx/map/post_effects", Games: vic3, KeyField: "name", HolderKeys: []string{"posteffect_volumes"}},
	// COUNTRIES = { … }: effects
	{Folder: "common/history", Games: vic3, DefinedBy: DefinedByNothing, Shape: ShapeEffects},
	// every file is a test suite (scripted_tests.md:2)
	{Folder: "tools/scripted_tests", Games: vic3, DefinedBy: DefinedByFile},
	// Vic3 modifier_types.md:1-3,16-17 and EU5 00_modifier_types.txt:1,3
	{Folder: "common/modifier_type_definitions", Games: vic3AndEU5, DatabaseType: TypeModifier},
	// map_data/province_terrains.txt:21698 defines x7F25CD, and
	// common/history/states/00_states.txt:137 writes x7f25cd
	{Folder: "map_data/province_terrains.txt", Games: vic3, FoldsCase: true},
	// modifier_types.md:2
	{Folder: "common/static_modifiers", Games: vic3, Shape: ShapeModifiers},
	// common/geographic_regions/geographic_regions.md:4 names its lists by the short_key:
	// every_country_in_<short_key>
	{Folder: "common/geographic_regions", Games: vic3, Aliases: map[string]string{"short_key": ""}},
	// a rule is a block of triggers, as CK3 00_rules.txt:4-6 and Vic3 00_scripted_rules.txt:3-5
	// write it
	{Folder: "common/scripted_rules", Games: ck3, Shape: ShapeTriggers},
	{Folder: "common/scripted_rules", Games: vic3, Shape: ShapeTriggers, WinnerRules: unknownInjectionRules},
	// Vic3 DNA data: defined character DNAs do not overwrite each other; the wiki's list of folders
	// gives it entry modes
	{
		Folder: "common/dna_data", Games: vic3,
		WinnerRules: []WinnerRule{{Pick: PickMerge, EntryModes: EntryModeTop}},
	},
	// Vic3 common/flag_definitions/00_flag_definitions.txt:5,7,10 and EU5
	// main_menu/common/flag_definitions/00_flag_definitions.txt:5,7,10
	{
		Folder: "common/flag_definitions", Games: vic3AndEU5,
		References: []KeyReference{
			{KeyPath: "flag_definition/coa", Target: CoatDatabase},
			{KeyPath: "flag_definition/coa_with_overlord_canton", Target: CoatDatabase},
			{KeyPath: "flag_definition/subject_canton", Target: CoatDatabase},
		},
	},
	// a formable's tag names the country it forms (00_formable_countries.txt:18)
	{Folder: "common/formable_countries", Games: eu5, Aliases: map[string]string{"tag": SetupCountries}},
	{Folder: "gfx/map/map_objects", Games: eu5, DefinedBy: DefinedByNothing},
	{Folder: "gfx/map/city_data", Games: eu5, KeyField: "name"},
	// EU5 in_game/gfx/map/map_modes/readme.txt:6: a map mode's tooltip_key is a script string,
	// whose values are keys
	{
		Folder: "gfx/map/map_modes", Games: eu5,
		References: []KeyReference{{KeyPath: "tooltip_key/**/value", Target: Localization}},
	},
	// a reference to a concept matches in either case; common/game_concepts/00_game_concepts.txt:2
	// gives vassal the second keys of an alias
	{
		Folder: "common/game_concepts", Games: eu5, DatabaseType: TypeConcept,
		Nestings: []Nesting{{Sets: true, KeyPath: "alias"}}, FoldsCase: true,
	},
	// its top keys are the managers that hold the nestings, and each sets up the database its
	// Target names. An include names a file the start reads at that point: its path below the
	// stage, in any folder, without .txt (setup/1658/05_characters.txt:4).
	{
		Folder: SetupFolder, Games: eu5, DefinedBy: DefinedByNothing,
		Nestings: []Nesting{
			{KeyPath: "character_db", Database: "character", Prefixes: []string{"character"}},
			{KeyPath: "dynasty_manager", Database: "dynasty", Prefixes: []string{"dynasty"}},
			{KeyPath: "countries/countries", Database: "country", Target: SetupCountries},
			{KeyPath: "locations", Database: "location", Target: namedLocations},
			{KeyPath: "road_network", Database: "road", Target: namedLocations},
			{KeyPath: "townrights_manager", Database: "town_rights", Target: namedLocations},
			{KeyPath: "building_manager", Database: "building", Target: "building_types"},
			{KeyPath: "work_of_art_manager", Database: "work_of_art", Target: "artist_work"},
			{KeyPath: "colony_manager", Database: "colony", Target: "map_data/definitions.province"},
			{KeyPath: "institution_manager/institutions", Database: "institution", Target: "institution"},
			{KeyPath: "situation_manager", Database: "situation", Target: "situations"},
		},
		References: []KeyReference{{KeyPath: "include", Target: File, Extension: ".txt"}},
	},
	// its subfolders write the same attachment lists
	{Folder: "gfx/unit_graphics/attachments", Games: eu5},
	{Folder: "setup/templates", Games: eu5, DefinedBy: DefinedByFile},
	{Folder: "map_data/location_templates.txt", Games: eu5, Target: namedLocations},
	{Folder: "map_data/generated_locators_port.txt", Games: eu5, DefinedBy: DefinedByNothing},
	// map_data/definitions.txt:1-5, europe > western_europe > scandinavian_region > svealand_area >
	// uppland_province
	{
		Folder: "map_data/definitions.txt", Games: eu5,
		Nestings: []Nesting{
			{Database: "continent"},
			{KeyPath: "*", Database: "sub_continent"},
			{KeyPath: "*/*", Database: "region"},
			{KeyPath: "*/*/*", Database: "area"},
			{KeyPath: "*/*/*/*", Database: "province"},
		},
	},
	{Folder: "gfx/defines", Games: eu5, Nestings: []Nesting{{Database: "define"}}},
	{Folder: "common/laws", Games: eu5, Nestings: []Nesting{{Database: "policy"}}},
	{Folder: "common/languages", Games: eu5, Nestings: []Nesting{{KeyPath: "dialects", Database: "dialect"}}},
	{Folder: "common/gods", Games: eu5, Nestings: []Nesting{{KeyPath: "omens", Database: "omen"}}},
	// a production method writes <goods_input> = <amount>
	// (in_game/common/production_methods/__readme.txt:2)
	{Folder: "common/production_methods", Games: eu5, DatabaseType: TypeProductionMethod, Fields: goodsKeys},
	// a building's unique methods are written as production methods are; its possible methods name
	// production methods, or another building's unique method
	// (building_types/00_unique_buildings_to_make_obsolete.txt:66)
	{
		Folder: "common/building_types", Games: eu5, DatabaseType: TypeBuilding,
		Nestings: []Nesting{{
			DatabaseType: TypeProductionMethod, KeyPath: "unique_production_methods", Database: "unique_production_method",
			Fields: goodsKeys,
		}},
		References: []KeyReference{{
			KeyPath: "possible_production_methods", Target: "production_methods",
			Also: "building_types.unique_production_method",
		}},
	},
	// a demand writes a good and its amount, as wine = 1
	// (in_game/common/goods_demand/pop_demands.txt:15)
	{Folder: "common/goods_demand", Games: eu5, DatabaseType: TypeDemand, Fields: goodsKeys},
	// the types of EU5's goods, buildings and technologies that Almanac draws
	{Folder: "common/goods", Games: eu5, DatabaseType: TypeGood},
	{Folder: "common/building_categories", Games: eu5, DatabaseType: TypeBuildingGroup},
	{Folder: "common/advances", Games: eu5, DatabaseType: TypeTechnology},
	{Folder: "common/age", Games: eu5, DatabaseType: TypeEra},
	// a need's entries name goods, and so does its default (common/pop_needs/00_pop_needs.txt:1,7)
	{
		Folder: "common/pop_needs", Games: vic3, DatabaseType: TypeDemand,
		References: []KeyReference{{KeyPath: "entry/goods", Target: "goods"}, {KeyPath: "default", Target: "goods"}},
	},
	// EU5 in_game/common/subject_types/readme.txt:80 writes it as goal keys, each holding a type
	// and a bias
	{
		Folder: "common/subject_types", Games: eu5,
		Fields: []DatabaseField{{
			KeyPath: "ai_biases", Shape: ShapeFields,
			Description: "The weight the AI adds to certain goals, one block for each goal with its type and its bias.",
		}},
	},
	// main_menu/common/modifier_icons: named after modifier types
	{Folder: "common/modifier_icons", Games: eu5, Mirrors: true},
	// The type of a customizable localization is the scope its definition is written in: CK3
	// _custom_loc.info:1-2 and EU5 customizable_localization.info:3.
	{Folder: "common/customizable_localization", Games: ck3AndEU5, RootKey: "type", References: customTextReferences},
	// The scope of a scripted GUI is the scope type it is available to: Vic3 scripted_guis.md:3 and
	// EU5 scripted_guis.info:2.
	{Folder: "common/scripted_guis", Games: vic3AndEU5, RootKey: "scope"},
	// The type of a parliament agenda or type is the scope its root is: EU5
	// parliament_agendas/readme.txt:2-5 and parliament_types/readme.txt:2-3.
	{Folder: "common/parliament_agendas", Games: eu5, RootKey: "type"},
	{Folder: "common/parliament_types", Games: eu5, RootKey: "type"},
	// The scope of a filter is the type of object it works on: EU5 gui/filters/readme.txt:12.
	{Folder: "gui/filters", Games: eu5, RootKey: "scope"},
	{Folder: "common/customizable_localization", References: customTextReferences},
	// a call writes yes and never no, as CK3 events/activities/activity_system_events.txt:151 does
	{
		Folder: "common/scripted_effects", DeclaringKeys: []string{"scripted_effect"}, Shape: ShapeEffects,
		Callers: []string{CallEffect}, Parameters: true, Values: []string{Yes}, WinnerRules: scriptedWinnerRules,
	},
	// a value block calls them too, and a call writes yes, or no for the opposite (CK3
	// chariot_ongoing_events_jp.txt:189)
	{
		Folder: "common/scripted_triggers", DeclaringKeys: []string{"scripted_trigger"}, Shape: ShapeTriggers,
		Callers: []string{CallTrigger, CallValue}, Parameters: true, Values: booleans, WinnerRules: scriptedWinnerRules,
	},
	// CK3 common/activities/activity_types/camp_party.txt:638
	{
		Folder: "common/scripted_modifiers", Shape: ShapeValue, Callers: []string{CallValue}, Parameters: true,
		Values: []string{Yes},
	},
	{
		Folder: "common/script_values", Shape: ShapeValue, Callers: []string{CallTrigger, CallValue},
		WinnerRules: unknownInjectionRules,
	},
	{Folder: "common/scripted_lists", DatabaseType: TypeList},
	// CK3 _effect_localization.info:9-17 and _trigger_localization.info:15; EU5
	// international_organization_effects.txt:169 refers to one no file defines
	{Folder: "common/effect_localization", AllowsUndefined: true},
	{Folder: "common/trigger_localization", AllowsUndefined: true},
	// a game rule holds a block for each of its settings (GameRuleSettings cites the three games'
	// doc files); the keys a doc file writes for a rule stay its fields
	{Folder: "common/game_rules", Nestings: []Nesting{{Database: "setting"}}},
	// define:Group|Key reads one define (CK3 event_targets.log:109). A group is opened in several
	// files, so groups merge, and one define keeps the last copy by file name (the games' wikis,
	// Defines).
	{
		Folder:      "common/defines",
		Nestings:    []Nesting{{Database: "define", WinnerRule: WinnerRule{Pick: PickLast}}},
		Prefixes:    []string{"define", "array_define"},
		Separator:   "|",
		WinnerRules: []WinnerRule{{Pick: PickMerge}},
	},
	// entry modes at the second level: the Vic3 wiki's Genes; EU5 D008_genes_accessories.txt:1-3
	// writes INJECT_OR_CREATE inside accessory_genes
	{
		Folder:      "common/genes",
		HolderKeys:  []string{"color_genes", "special_genes", "morph_genes", "accessory_genes", "decal_atlases", "age_presets"},
		WinnerRules: []WinnerRule{{Games: vic3AndEU5, Pick: PickFirst, EntryModes: EntryModeInside}},
	},
	{Folder: "common/named_colors", HolderKeys: []string{"colors"}},
	{Folder: "data_binding", KeyField: "definition"},
	// common/game_concepts/00_game_concepts.txt:2 gives vassal the second keys of an alias
	{
		Folder: "common/game_concepts", DatabaseType: TypeConcept,
		Nestings: []Nesting{{Games: ck3, Sets: true, KeyPath: "alias"}},
	},
	{Folder: "common/achievement_groups.txt", KeyField: "name"},
	{Folder: "common/coat_of_arms/options", DefinedBy: DefinedByNothing},
	// the EU5 wiki's Flag modding
	{
		Folder: "common/coat_of_arms/coat_of_arms", HolderKeys: []string{"template"}, Mirrors: true,
		WinnerRules: []WinnerRule{{Games: eu5, Pick: PickLast}},
	},
	{
		Folder: "common/coat_of_arms/template_lists",
		HolderKeys: []string{
			"coat_of_arms_template_lists", "pattern_texture_lists", "colored_emblem_texture_lists",
			"textured_emblem_texture_lists", "color_lists",
		},
	},
	{Folder: "gui/scripted_widgets", DefinedBy: DefinedByNothing},
	{Folder: "music/music_player_categories", KeyField: "id"},
	// pattern_textures, pattern_layout and variation are each a database known by its key field
	// (CK3 afr.txt:11-12). The game writes one key in several files (catholic.txt:107,
	// crusaders.txt:107), so every copy stays.
	{
		Folder: "gfx/portraits/accessory_variations", DefinedBy: DefinedByNothing,
		Nestings: []Nesting{
			{Database: "pattern_textures", Keys: "pattern_textures", KeyField: "name", WinnerRule: WinnerRule{Pick: PickMerge}},
			{Database: "pattern_layout", Keys: "pattern_layout", KeyField: "name", WinnerRule: WinnerRule{Pick: PickMerge}},
			{Database: "variation", Keys: "variation", KeyField: "name", WinnerRule: WinnerRule{Pick: PickMerge}},
		},
	},
	// a widget key naming a type
	{Name: "gui.type", FoldsCase: true, Callers: []string{GUIWidgetTypeCalls}, WinnerRules: guiTypeWinnerRules},
	{Name: "gui.local_type", Callers: []string{GUIWidgetTypeCalls}, Local: true},
	{Name: "gui.template", Callers: []string{GUITemplateCalls}, WinnerRules: guiTypeWinnerRules},
	{Name: "gui.local_template", Callers: []string{GUITemplateCalls}, Local: true},
	// a GUI block belongs to its type, so many share a key
	{
		Name: "gui.block", FoldsCase: true, Callers: []string{GUIBlockCalls},
		WinnerRules: []WinnerRule{{Pick: PickMerge}},
	},
	// the keys of any widget whose values name definitions or files
	{
		Name: GUIWidgetDatabase,
		References: []KeyReference{
			{KeyPath: GUITemplateCalls, Target: "gui.template"},
			{KeyPath: "layer", Target: "gui.layer"},
			{KeyPath: "texture", Target: File},
			{KeyPath: "mask", Target: File},
			{KeyPath: GUIFontKey, Target: GUIFontDatabase},
			{KeyPath: "text", Target: Localization, Literal: true},
			{KeyPath: "title", Target: Localization, Literal: true},
		},
	},
	// a text names a format or an icon in any case
	{Name: GUITextFormats, FoldsCase: true},
	{Name: GUITextIcons, FoldsCase: true},
}

// FindDeclaration returns the declaration of a folder or file: of the rows that fit, the first.
// It returns false where no row fits.
func (d *Dialect) FindDeclaration(folder string) (Declaration, bool) {
	for _, declaration := range declarations {
		if declaration.Folder == folder && folder != "" && d.Matches(declaration.Games) {
			return declaration, true
		}
	}

	return Declaration{}, false
}

// LookupDeclaration returns the declaration of a database by its name: of the rows that fit, the
// first. It returns false where no row fits.
func (d *Dialect) LookupDeclaration(database string) (Declaration, bool) {
	for _, declaration := range declarations {
		if d.Matches(declaration.Games) && declaration.Database() == database {
			return declaration, true
		}
	}

	return Declaration{}, false
}

// ListDeclarations returns the declarations that hold for the game, in the order a lookup tries
// them.
func (d *Dialect) ListDeclarations() []Declaration {
	return slices.DeleteFunc(slices.Clone(declarations), func(declaration Declaration) bool {
		return !d.Matches(declaration.Games)
	})
}

// ListCalledDatabases returns the databases whose definitions are called by their keys, in any
// game, sorted by name and each once.
func ListCalledDatabases() []string {
	var called []string
	for _, declaration := range declarations {
		if len(declaration.Callers) > 0 {
			called = append(called, declaration.Database())
		}
	}

	slices.Sort(called)

	return slices.Compact(called)
}

// ToDatabase returns the name of the database of a folder or file: its path without common/ at its
// start and without its extension.
func ToDatabase(folder string) string {
	database := strings.TrimPrefix(folder, "common/")

	return strings.TrimSuffix(database, path.Ext(database))
}

// nestings holds the nestings that are written in the definitions of every database below a
// folder, and so belong to no one declaration.
var nestings = []Nesting{
	// parameters are switched on with key = yes (10_house_bloc_types.txt:21-24), and one key is set
	// in many doctrines (20_doctrines.txt:2066), so every copy stays
	{
		Games: ck3, Parent: "common", Sets: true, KeyPath: "**/parameters", Database: "parameter",
		WinnerRule: WinnerRule{Pick: PickMerge},
	},
	// common/accolade_types/04_ep2_common_attributes.txt:416-418 lists the keys it switches on
	{
		Games: ck3, Parent: "common", Sets: true, KeyPath: "**/*_parameters", Database: "parameter",
		WinnerRule: WinnerRule{Pick: PickMerge},
	},
}

// ListNestings returns the nestings written in the definitions of a declaration's folder, its own
// and then those of every database below a folder above it, each with its parent filled in.
func (d *Dialect) ListNestings(declaration Declaration) []Nesting {
	if declaration.Folder == "" {
		return nil
	}

	var listed []Nesting
	for _, nesting := range declaration.Nestings {
		if d.Matches(nesting.Games) {
			nesting.Parent = declaration.Folder
			listed = append(listed, nesting)
		}
	}

	for _, nesting := range nestings {
		isBelow := declaration.Folder == nesting.Parent || strings.HasPrefix(declaration.Folder, nesting.Parent+"/")
		if isBelow && d.Matches(nesting.Games) {
			listed = append(listed, nesting)
		}
	}

	return listed
}

// A FileType is what the extension of a file says about the file, beside what the database of its
// folder says.
type FileType struct {
	// KeyField is the key inside a block at the top of the file whose value is the definition's
	// key, and "" where the key of the block is.
	KeyField string

	// ColorSuffix is how a key ends when a block of plain numbers written for it is a color, and ""
	// where no key is read so.
	ColorSuffix string

	// Shape is what a block at the top of the file holds, and "" where the database says.
	Shape Shape
}

// A fileExtension is a file name's extension in lower case, with its dot.
type fileExtension string

// fileTypes holds what each extension says about a file. In a .txt or .gui file, a key that ends in
// color takes a color even where its block is plain numbers; a portrait gene's such key does not.
var fileTypes = map[fileExtension]FileType{
	".asset": {KeyField: "name"},
	".font":  {KeyField: "name"},
	".gui":   {ColorSuffix: "color", Shape: ShapeWidget},
	".txt":   {ColorSuffix: "color"},
}

// LookupFileType returns what a file's extension, in any letter case, says about it, and false
// for an extension that says nothing.
func LookupFileType(relativePath string) (FileType, bool) {
	fileType, ok := fileTypes[fileExtension(strings.ToLower(path.Ext(relativePath)))]

	return fileType, ok
}

// A TextKeys says, for some databases, which localization keys hold the title and the description
// of a definition that names none itself, with %s for the definition's key.
type TextKeys struct {
	// Games are the games the row holds for, every game if none.
	Games []game.ID

	// Title is the localization key of a definition's title, and "" where it is the definition's
	// key. Description is the key of its description, and "" where it has none.
	Title       string
	Description string

	// Capitals is whether the localization keys write the definition's key in capitals, as CK3's
	// MOD_STEWARDSHIP does for the modifier stewardship.
	Capitals bool

	Databases []string

	// Keys are the definitions the row is for, every definition of its databases if none.
	Keys []string
}

// definitionTexts holds the databases in which the title of a definition is not the localization
// key of its plain key, or in which a definition has a description, with the localization keys of
// both. Of several rows for one definition, the game tries them in order.
var definitionTexts = []TextKeys{
	// An event names its title itself, and one that names none has none: a CK3 letter event's desc
	// key is its own key (events/religious_interaction_events.txt:1164).
	{Databases: []string{"events"}},
	{Games: ck3AndEU5, Title: "game_concept_%s", Databases: []string{"game_concepts"}},
	// localization/english/content_304_l_english.yml:228 titles arranged_accident_failed this way
	{Games: vic3, Title: "notification_%s_name", Databases: []string{"messages"}},
	// The category of every trade good has no title of its own. Each modifier built on it names it
	// by the concept, as localization/english/modifiers/gdp_modifiers_l_english.yml:67 does.
	{
		Games: ck3, Title: "game_concept_trade_goods", Databases: []string{"trade/trade_good_categories"},
		Keys: []string{"trade_category_all"},
	},
	{Games: ck3, Description: "%s_desc", Databases: []string{
		"activities/activity_locales", "activities/activity_types", "activities/activity_types.phase",
		"activities/intents", "ai_war_stances", "bookmarks/bookmarks", "bookmarks/challenge_characters", "buildings",
		"character_memory_types", "council_positions", "court_positions/tasks", "court_positions/types",
		"court_types", "culture/eras", "culture/innovations", "decisions", "districts", "dlc_metadata", "factions",
		"governments", "history/faiths", "important_actions", "inspirations", "lease_contracts", "modifiers",
		"nicknames", "puppets/types", "raids/intents", "religion/faith_types", "religion/religion_types",
		"religion/rite_types", "schemes/agent_types", "secret_types", "situation/catalysts", "struggle/catalysts",
		"struggle/struggles", "subject_contracts/groups", "suggestions", "task_contracts",
		"trade/trade_good_categories", "trade/trade_good_types", "trade_tasks", "travel/travel_options",
		"vassal_stances",
	}},
	{Games: ck3, Title: "%s_name", Databases: []string{
		"culture/aesthetics_bundles", "culture/creation_names", "culture/pillars", "dynasty_perks", "lifestyle_perks",
		"religion/doctrine_group_types",
	}},
	{Games: ck3, Title: "%s_name", Description: "%s_desc", Databases: []string{
		"culture/traditions", "dynasty_legacies", "lifestyles", "religion/doctrine_types", "religion/tenet_types",
	}},
	{Games: ck3, Title: "%s_title", Databases: []string{"activities/pulse_actions"}},
	{Games: ck3, Title: "activity_group_type_%s", Databases: []string{"activities/activity_group_types"}},
	{Games: ck3, Title: "confederation_type_%s_name", Databases: []string{"confederation_types"}},
	{Games: ck3, Title: "decision_group_type_%s", Databases: []string{"decision_group_types"}},
	{Games: ck3, Title: "epidemic_%s", Databases: []string{"epidemics"}},
	{Games: ck3, Title: "feature_%s", Databases: []string{"artifacts/features"}},
	{Games: ck3, Title: "message_group_type_%s", Databases: []string{"message_group_types"}},
	{Games: ck3, Title: "situation_%s", Description: "situation_%s_desc", Databases: []string{"situation/situations"}},
	{Games: ck3, Title: "situation_group_type_%s", Databases: []string{"situation/situation_group_types"}},
	// duchy_office_buildings_l_english.yml:20
	{Games: ck3, Description: "building_type_%s_desc", Databases: []string{"buildings"}},
	// common/domiciles/buildings/_domicile_buildings.info:2-3
	{
		Games: ck3, Title: "%s_domicile_building", Description: "%s_domicile_building_desc",
		Databases: []string{"domiciles/buildings"},
	},
	// dlc/ep3/dlc_ep3_game_concepts_l_english.yml:59, game_concept_camp
	{Games: ck3, Title: "game_concept_%s", Databases: []string{"domiciles/types"}},
	{Games: eu5, Description: "%s_desc", Databases: []string{
		"advances", "age", "ai_personalities", "artist_work", "avatars", "building_categories", "building_types",
		"bureaucracies", "cabinet_actions", "casus_belli", "character_interactions", "child_educations",
		"chivalric_orders", "climates", "colonial_charter_goals", "country_interactions", "country_ranks",
		"culture_groups", "disasters", "diseases", "employment_systems", "estate_privileges", "estates",
		"expedition_types", "formable_countries", "generic_actions", "gfx/map/flatmap",
		"gfx/map/spline_network/spline_styles", "gods", "gods.omen", "goods", "government_reforms",
		"government_types", "hegemons", "heir_selections", "historical_scores", "holy_site_types", "industry_types",
		"institution", "international_organization_payments", "international_organization_special_statuses",
		"international_organizations", "laws", "laws.policy", "location_ranks", "movements", "parliament_agendas",
		"parliament_issues", "parliament_types", "peace_treaties", "pop_types", "recruitment_method", "regencies",
		"religion_groups", "religions", "religious_aspects", "religious_factions", "religious_figures",
		"religious_focuses", "religious_order_callings", "religious_order_types", "religious_schools", "resolutions",
		"road_types", "scenarios", SetupFolder + ".building", SetupFolder + ".institution", SetupFolder + ".situation",
		SetupFolder + ".work_of_art", "situations", "societal_values", "subject_military_stances", "subject_types",
		"topography", "town_rights", "unit_abilities", "unit_categories", "unit_formation_preference", "unit_types",
		"vegetation",
	}},
	{Games: eu5, Title: "%s_name", Description: "%s_desc", Databases: []string{"bookmarks"}},
	{Games: vic3, Description: "%s_desc", Databases: []string{
		"acceptance_statuses", "ai_regional_objectives", "ai_strategic_region_stance_types", "ai_strategies",
		"amendments", "battle_conditions", "character_interactions", "character_traits", "combat_unit_groups",
		"combat_unit_types", "commander_orders", "company_charter_types", "country_ranks", "decisions", "decrees",
		"diplomatic_actions", "diplomatic_catalysts", "dlc_metadata", "gfx/map/fleet_entities", "glossary",
		"government_types", "harvest_condition_types", "ideologies", "institutions", "interest_group_traits",
		"interest_groups", "interest_tier_types", "labels", "law_groups", "laws", "mobilization_option_groups",
		"mobilization_options", "modifier_type_definitions", "naval_battle_conditions", "naval_mission_types",
		"objectives", "political_lobby_appeasement", "pop_types", "power_bloc_identities",
		"power_bloc_principle_groups", "power_bloc_principles", "ship_groups", "ship_types", "social_classes",
		"social_hierarchies", "technology/technologies", "themes", "treaty_articles",
	}},
	{Games: vic3, Title: "%s_name", Description: "%s_desc", Databases: []string{"proposal_types"}},
	// A modifier's title is the first of these keys the game has a text for. CK3: stewardship
	// (localization/english/core_l_english.yml:577), MOD_STEWARDSHIP and MOD_MONTHLY_INCOME
	// (modifiers/modifiers_l_english.yml:4 and 686), MOD_TRADE_ROUTE_LENGTH_ADD
	// (modifiers/gdp_modifiers_l_english.yml:13). EU5: MODIFIER_TYPE_NAME_<key>
	// (main_menu/localization/english/modifier_types_l_english.yml:2).
	{Games: ck3, Title: "%s", Databases: []string{modifierFormats}},
	{Games: ck3, Title: "MOD_%s", Capitals: true, Databases: []string{modifierFormats}},
	{Games: ck3, Title: "MOD_%s_ADD", Capitals: true, Databases: []string{modifierFormats}},
	{Games: ck3, Title: "MOD_MONTHLY_%s", Capitals: true, Databases: []string{modifierFormats}},
	{Games: eu5, Title: "MODIFIER_TYPE_NAME_%s", Databases: []string{"modifier_type_definitions"}},
}

// ListTextKeys returns the localization keys that may hold the title or the description of a
// definition that names none itself, in the order the game tries them; textKey is TitleKey or
// DescriptionKey. Without a row, the title's localization key is the definition's key and there is
// no description. A row that gives neither says the game builds no localization key from the key.
func (d *Dialect) ListTextKeys(database, key, textKey string) []string {
	var keys []string
	isBuilt := textKey == TitleKey
	for _, textKeys := range definitionTexts {
		isFor := len(textKeys.Keys) == 0 || slices.Contains(textKeys.Keys, key)
		if !d.Matches(textKeys.Games) || !slices.Contains(textKeys.Databases, database) || !isFor {
			continue
		}

		stem, definitionKey := textKeys.Description, key
		if textKey == TitleKey {
			stem = textKeys.Title
		}

		if textKeys.Capitals {
			definitionKey = strings.ToUpper(definitionKey)
		}

		isBuilt = isBuilt && stem == "" && (textKeys.Title != "" || textKeys.Description != "")
		if stem != "" {
			keys = append(keys, strings.Replace(stem, "%s", definitionKey, 1))
		}
	}

	if isBuilt {
		return []string{key}
	}

	return keys
}

// A PictureRow is how the definitions of one database show a picture: the file a definition
// names, or the file named after it. Of a database's rows, the first that leads to a file shows.
type PictureRow struct {
	// Games are the games the row holds for, every game if none. Database is the database it holds
	// for, every one if "".
	Games    []game.ID
	Database string

	// Painting is set for the painting behind a definition, where any other row is its icon.
	Painting bool

	// Key is the way from the definition to the key that writes the file, as keys joined by
	// slashes, and "" for a file named after the definition. A constant, as @icon, stands for its
	// text, and a value that does not start with gfx/ is a path below Folder. Of several blocks of
	// one key, the first with no trigger is read.
	Key    string
	Folder string

	// Path is the path of a file named after the definition, with %s for its key, or for the value
	// of the key PathKey where that is set.
	Path    string
	PathKey string

	// Silhouette is set where the game tints the picture in the color of the text beside it.
	Silhouette bool
}

// Picture returns which of its definition's pictures the row gives.
func (r PictureRow) Picture() Picture {
	if r.Painting {
		return PicturePainting
	}

	return PictureIcon
}

// Holds reports whether the row holds for the definitions of a database in a game.
func (r PictureRow) Holds(dialect *Dialect, database string) bool {
	return (r.Database == "" || r.Database == database) && dialect.Matches(r.Games)
}

// definitionPictures holds the icons and paintings of each game's definitions, in the order they
// are tried. Each row cites the game's file, or a file of its folder.
var definitionPictures = []PictureRow{
	// _traits.info:4,23-35, an icon or one picked by triggers, else the file named after the trait
	{Games: ck3, Database: "traits", Key: "icon", Folder: traitIcons},
	{Games: ck3, Database: "traits", Key: "icon/**/desc", Folder: traitIcons},
	{Games: ck3, Database: "traits", Path: traitIcons + "/%s"},
	// gfx/interface/icons/trade/trade_goods/trade_good_alum.dds and
	// trade_good_categories/trade_category_agricultural_goods.dds
	{Games: ck3, Database: "trade/trade_good_types", Path: "gfx/interface/icons/trade/trade_goods/%s"},
	{Games: ck3, Database: "trade/trade_good_categories", Path: "gfx/interface/icons/trade/trade_good_categories/%s"},
	// regular_district_buildings/00_guild_district_buildings.txt:852 writes type_icon, a shape the
	// game tints
	{
		Games: ck3, Database: "buildings", Key: "type_icon", Folder: "gfx/interface/icons/building_types",
		Silhouette: true,
	},
	// common/culture/innovations/00_cultural_maa_innovations.txt:2 writes the constant that line 40
	// gives as the icon
	{Games: ck3, Database: "culture/innovations", Key: "icon"},
	// common/districts/duchy_capital_districts.txt:8 and 16 write a background for some cases and
	// one for the rest. An era's is
	// gfx/interface/window_culture/culture_era_illustrations/culture_era_tribal.dds
	{Games: ck3, Database: "districts", Painting: true, Key: "background/reference"},
	// common/domiciles/types/00_domicile_types.txt:6-7, a domicile type's illustration and icon;
	// buildings/00_camp_buildings.txt:44, a domicile building's icon in the first of its asset
	// blocks, each of which is for some cultures' look. Both icons are black shapes the game tints.
	{Games: ck3, Database: "domiciles/types", Key: "icon", Silhouette: true},
	{Games: ck3, Database: "domiciles/types", Painting: true, Key: "illustration"},
	{Games: ck3, Database: "domiciles/buildings", Key: "asset/icon", Silhouette: true},
	{
		Games: ck3, Database: "culture/eras", Painting: true,
		Path: "gfx/interface/window_culture/culture_era_illustrations/%s",
	},
	// religion/doctrine_types/40_doctrines_special.txt:3 writes a doctrine's icon; 49 of the 50
	// files in its folder are black shapes the game tints
	{
		Games: ck3, Database: "religion/doctrine_types", Key: "icon", Folder: "gfx/interface/icons/faith_doctrines",
		Silhouette: true,
	},
	// culture/traditions/00_societal_traditions.txt:846 writes a tradition's icon in layers over a
	// background; the picture is the painted item, layer 4
	{
		Games: ck3, Database: "culture/traditions", Key: "layers/4",
		Folder: "gfx/interface/icons/culture_tradition/4-items",
	},
	// common/goods/00_goods.txt:10; buildings/01_industry.txt:175 and 211, an icon and the
	// background behind it; technology/technologies/10_production.txt:6-7, whose category names
	// gfx/interface/illustrations/tech_tree/illustration_tech_production.dds
	{Games: vic3, Database: "goods", Key: "texture"},
	{Games: vic3, Database: "buildings", Key: "icon"},
	{Games: vic3, Database: "buildings", Painting: true, Key: "background"},
	{Games: vic3, Database: "technology/technologies", Key: "texture"},
	{
		Games: vic3, Database: "technology/technologies", Painting: true,
		Path: "gfx/interface/illustrations/tech_tree/illustration_tech_%s", PathKey: "category",
	},
	// common/pop_types/laborers.txt:2 writes a pop type's icon, as
	// gfx/interface/icons/pops_icons/laborers.dds
	{Games: vic3, Database: "pop_types", Key: "texture"},
	// common/production_methods/01_industry.txt:928 writes a production method's icon, and
	// common/production_method_groups/01_industry.txt:95 its group's
	{Games: vic3, Database: "production_methods", Key: "texture"},
	{Games: vic3, Database: "production_method_groups", Key: "texture"},
	// common/company_types/00_companies_historical_africa.txt writes a company's icon and the
	// background behind it, and common/laws/00_army_model.txt a law's icon
	{Games: vic3, Database: "company_types", Key: "icon"},
	{Games: vic3, Database: "company_types", Painting: true, Key: "background"},
	{Games: vic3, Database: "laws", Key: "icon"},
	// main_menu/gfx/interface/icons/trade_goods/icon_goods_alum.dds, icons/buildings/
	// ablaq_palace.dds, icons/building_categories/consumer_goods_category.dds,
	// icons/pops/clergy.dds
	{Games: eu5, Database: "goods", Path: "gfx/interface/icons/trade_goods/icon_goods_%s"},
	{Games: eu5, Database: "pop_types", Path: "gfx/interface/icons/pops/%s"},
	{Games: eu5, Database: "building_types", Path: "gfx/interface/icons/buildings/%s"},
	{Games: eu5, Database: "building_categories", Path: "gfx/interface/icons/building_categories/%s"},
	// in_game/common/advances/0_age_of_renaissance.txt:6 writes an advance's icon. One that writes
	// none shows the file named after it, as advance/baptism_books.dds, else advance/_default.dds.
	// An age's painting is illustrations/advances/age_1_traditions.dds
	{Games: eu5, Database: "advances", Key: "icon", Folder: "gfx/interface/advance"},
	{Games: eu5, Database: "advances", Path: "gfx/interface/advance/%s"},
	{Games: eu5, Database: "advances", Path: "gfx/interface/advance/_default"},
	{Games: eu5, Database: "age", Painting: true, Path: "gfx/interface/illustrations/advances/%s"},
	// A government reform shows the file named after it, as
	// government_reforms/illustrations/abbey_reform.dds, or after the icon it writes, else
	// _default.dds. A law's is icons/laws/army_doctrine_law.dds
	{Games: eu5, Database: "government_reforms", Key: "icon", Folder: "gfx/interface/icons/government_reforms/illustrations"},
	{Games: eu5, Database: "government_reforms", Path: "gfx/interface/icons/government_reforms/illustrations/%s"},
	{Games: eu5, Database: "government_reforms", Path: "gfx/interface/icons/government_reforms/illustrations/_default"},
	{Games: eu5, Database: "laws", Path: "gfx/interface/icons/laws/%s"},
	// any other definition's icon or texture: a file's path, as Vic3's static modifiers write, or
	// an icon's key in the game's icon folders, as CK3's modifiers write icon = feast_positive
	{Key: "icon"},
	{Key: "texture"},
}

// picturesByGame holds the rows of definitionPictures that hold for each game and database. A
// database no row names has the rows for every database, under "". The walk asks for them at every
// value it reads.
var picturesByGame = sync.OnceValue(func() map[game.ID]map[string][]PictureRow {
	byGame := map[game.ID]map[string][]PictureRow{}
	for id, dialect := range dialects {
		byDatabase := map[string][]PictureRow{}
		for position := range definitionPictures {
			database := definitionPictures[position].Database
			byDatabase[database] = slices.DeleteFunc(slices.Clone(definitionPictures), func(pictureRow PictureRow) bool {
				return !pictureRow.Holds(dialect, database)
			})
		}

		byGame[id] = byDatabase
	}

	return byGame
})

// ListDefinitionPictures returns the rows that hold for the definitions of a database in the game,
// in the order they are tried, the rows for every database last. The rows are shared: the caller
// must not change them.
func (d *Dialect) ListDefinitionPictures(database string) []PictureRow {
	byDatabase := picturesByGame()[d.ID]
	if pictureRows, ok := byDatabase[database]; ok {
		return pictureRows
	}

	return byDatabase[""]
}

// FindPictureReference returns what a value under a key path of a definition names on the way to
// the definition's picture, and which picture: the file of a picture row's key, an event's own
// picture file, or a step of an event's picture chain, the file its last step's definition names
// or the one that definition falls back on. A step's value with a slash is a file's path, which
// Vic3's video step also takes (events/brazil/amazonas.txt:15), and a step's value that picks a
// definition is a key in that step's own database. A step that picks a block by a field is no
// place: whoever follows the chain reads that block itself. It returns false for a key that leads
// to no picture.
func (s *Schema) FindPictureReference(database string, keys []string, value string) (KeyReference, bool) {
	dialect, _ := LookupDialect(s.Game)
	for _, pictureRow := range dialect.ListDefinitionPictures(database) {
		if pictureRow.Key != "" && jomini.MatchKeyPath(pictureRow.Key, keys) {
			return KeyReference{Target: File, Folder: pictureRow.Folder, Picture: pictureRow.Picture()}, true
		}
	}

	picture := dialect.Events.Picture
	if database == s.Events && picture.FileKey != "" && jomini.MatchKeyPath(picture.FileKey, keys) {
		return KeyReference{Target: File, Picture: PictureIcon}, true
	}

	for _, chain := range picture.Chains {
		if reference, ok := s.findChainReference(chain, database, keys, value); ok {
			return reference, true
		}
	}

	return KeyReference{}, false
}

// findChainReference returns what a value under a key path names on one chain from an event to
// its picture, and false where the key is on no step of the chain.
func (s *Schema) findChainReference(chain PictureChain, database string, keys []string, value string) (KeyReference, bool) {
	start := s.Events
	for _, step := range chain.Steps {
		if start == database && !strings.Contains(step.Key, "[") && jomini.MatchKeyPath(step.Key, keys) {
			target := cmp.Or(step.ValueDatabase, step.Database)
			if strings.Contains(value, "/") {
				target = File
			}

			return KeyReference{Target: target, Picture: PictureIcon}, true
		}

		start = step.Database
	}

	switch {
	case start != database:
	case jomini.MatchKeyPath(chain.FileKey, keys):
		return KeyReference{Target: File, Picture: PictureIcon}, true
	case chain.Fallback != "" && jomini.MatchKeyPath(chain.Fallback, keys):
		return KeyReference{Target: start, Picture: PictureIcon}, true
	}

	return KeyReference{}, false
}

// IconPathSuffix ends the key of a define that names a folder of icons, as TRAIT_ICON_PATH =
// "gfx/interface/icons/traits" does in CK3's NGameIcons.
const IconPathSuffix = "_ICON_PATH"

// An IconDatabase names the database whose icons a define's folder holds, where the define's key
// does not lead to the database.
type IconDatabase struct {
	// Games are the games the row holds for, every game if none.
	Games    []game.ID
	Define   string
	Database string
}

// iconDatabases are the databases of the icon defines whose keys do not lead to their databases.
// Each folder holds the icon keys that the database's definitions write, as CK3's modifiers write
// feast_positive and its gfx/interface/icons/modifiers holds feast_positive.dds. Each was read in
// the game's NGameIcons.
var iconDatabases = []IconDatabase{
	{Games: ck3, Define: "ACTIVITY_INTENTS_ICON_PATH", Database: "activities/intents"},
	{Games: ck3, Define: "ACTIVITY_PULSE_ACTION_ICON_PATH", Database: "activities/pulse_actions"},
	{Games: ck3, Define: "DYNAMIC_RITE_ICON_PATH", Database: "religion/rite_types"},
	{Games: ck3, Define: "IMPORTANT_ACTIONS_TYPE_ICON_PATH", Database: "important_actions"},
	{Games: ck3, Define: "INVENTORY_SLOT_ICON_PATH", Database: "artifacts/slots"},
	{Games: ck3, Define: "MESSAGE_ICON_PATH", Database: "messages"},
	{Games: ck3, Define: "PERK_ICON_PATH", Database: "lifestyle_perks"},
	{Games: ck3, Define: "REGIMENTYPE_ICON_PATH", Database: "men_at_arms_types"},
	{Games: ck3, Define: "STATICMODIFIER_ICON_PATH", Database: "modifiers"},
	{Games: eu5, Define: "BUILDINGS_ICON_PATH", Database: "building_types.unique_production_method"},
	{Games: eu5, Define: "SORT_BUTTON_ICON_PATH", Database: "gui/sort_keys"},
}

// ListIconDatabases returns the icon defines of the game whose keys do not lead to their databases.
func (d *Dialect) ListIconDatabases() []IconDatabase {
	return slices.DeleteFunc(slices.Clone(iconDatabases), func(iconDatabase IconDatabase) bool {
		return !d.Matches(iconDatabase.Games)
	})
}

// DefineDatabase is the database of the defines, each known by its group and key as
// NGameIcons|TRAIT_ICON_PATH. GetDefine reads its values.
const DefineDatabase = "defines.define"

// A DatabaseLabel is what PMT shows for a database: its words, the group it sorts into and its
// icon.
type DatabaseLabel struct {
	// Label is what the database's definitions are called, as "scripted effects".
	Label string `json:"label"`

	DatabaseGroup DatabaseGroup `json:"databaseGroup"`

	// IconName is Nuxt UI's name of the icon drawn for a definition of the database that has no
	// picture of its own.
	IconName string `json:"iconName"`
}

// A DatabaseGroup is one of the groups the explorer and Almanac sort databases into and color them
// by. The zero DatabaseGroup is none.
type DatabaseGroup string

// The groups of databases.
const (
	GroupEvent      DatabaseGroup = "event"
	GroupOnAction   DatabaseGroup = "on_action"
	GroupEffect     DatabaseGroup = "effect"
	GroupTrigger    DatabaseGroup = "trigger"
	GroupDecision   DatabaseGroup = "decision"
	GroupText       DatabaseGroup = "text"
	GroupPlace      DatabaseGroup = "place"
	GroupEconomy    DatabaseGroup = "economy"
	GroupTechnology DatabaseGroup = "technology"
	GroupPolitics   DatabaseGroup = "politics"
	GroupStory      DatabaseGroup = "story"
)

// A databaseGroupRow is one group of databases, with the nouns that place a database in it.
type databaseGroupRow struct {
	DatabaseGroup DatabaseGroup

	// Nouns are matched whole in what a definition of the database is called.
	Nouns []string

	// IconName is the icon of a database of the group whose type has none of its own.
	IconName string
}

// databaseGroups holds the groups of databases. The first that matches wins, so a state trait is a
// place before a trait is politics. Their nouns and icons are PMT's own.
var databaseGroups = []databaseGroupRow{
	{DatabaseGroup: GroupEvent, Nouns: []string{"event"}, IconName: "i-lucide-app-window"},
	{DatabaseGroup: GroupOnAction, Nouns: []string{"on action", "message"}, IconName: "i-lucide-timer"},
	{DatabaseGroup: GroupEffect, Nouns: []string{"scripted effect"}, IconName: "i-lucide-zap"},
	{DatabaseGroup: GroupTrigger, Nouns: []string{"scripted trigger", "script value"}, IconName: "i-lucide-list-checks"},
	{
		DatabaseGroup: GroupDecision,
		Nouns: []string{
			"decision", "interaction", "diplomatic", "decree", "button", "generic action", "peace treaty", "mission",
			"expedition",
		},
		IconName: "i-lucide-mouse-pointer-click",
	},
	{
		DatabaseGroup: GroupText,
		Nouns: []string{
			"localization", "animation", "graphic", "illustration", "flag definition", "map color", "country name",
			"portrait", "character template",
		},
		IconName: "i-lucide-text",
	},
	{
		DatabaseGroup: GroupPlace,
		Nouns:         []string{"region", "location", "district", "county", "state trait"},
		IconName:      "i-lucide-map-pin",
	},
	{
		DatabaseGroup: GroupEconomy,
		Nouns: []string{
			"building", "goods", "good", "production method", "company", "pop need", "industry", "employment", "harvest",
		},
		IconName: "i-lucide-factory",
	},
	{
		DatabaseGroup: GroupTechnology,
		Nouns:         []string{"technology", "advance", "innovation", "era", "age", "men at arms", "unit", "accolade"},
		IconName:      "i-lucide-lightbulb",
	},
	{
		DatabaseGroup: GroupPolitics,
		Nouns: []string{
			"law", "amendment", "government", "policy", "parliament", "political", "interest group", "power bloc",
			"privilege", "institution", "culture", "struggle", "contract", "religious", "god", "pop", "trait", "subject",
			"country", "language", "estate",
		},
		IconName: "i-lucide-flag",
	},
	{
		DatabaseGroup: GroupStory,
		Nouns: []string{
			"journal", "objective", "story", "achievement", "disaster", "situation", "tutorial", "ai strategy",
			"modifier", "disease", "death",
		},
		IconName: "i-lucide-target",
	},
}

// typeIconNames holds the icon of each type of database that has one of its own, which wins over
// its group's.
var typeIconNames = map[DatabaseType]string{
	TypeEvent:                 "i-lucide-app-window",
	TypeGood:                  "i-lucide-package",
	TypeGoodCategory:          "i-lucide-boxes",
	TypeBuilding:              "i-lucide-factory",
	TypeProductionMethod:      "i-lucide-cog",
	TypeProductionMethodGroup: "i-lucide-layers",
	TypeTechnology:            "i-lucide-lightbulb",
}

// DescribeDatabase returns what PMT shows for a database. A database no group takes has none, and
// no icon unless its type has one.
func (s *Schema) DescribeDatabase(database string) DatabaseLabel {
	label := DatabaseLabel{Label: describeDefinitions(database)}
	called := " " + DescribeDefinition(database) + " "
	for _, databaseGroup := range databaseGroups {
		isNamed := slices.ContainsFunc(databaseGroup.Nouns, func(noun string) bool {
			return strings.Contains(called, " "+noun+" ")
		})
		if isNamed {
			label.DatabaseGroup, label.IconName = databaseGroup.DatabaseGroup, databaseGroup.IconName

			break
		}
	}

	if databaseType, ok := s.LookupType(database); ok {
		label.IconName = cmp.Or(typeIconNames[databaseType], label.IconName)
	}

	return label
}

// A databaseName is a database's name.
type databaseName string

// definitionNouns holds what a definition is called for the databases whose name does not say.
var definitionNouns = map[databaseName]string{
	GlobalVariables: "global variable",
	LocalVariables:  "local variable",
	SavedScopes:     "saved scope",
	Variables:       "variable",
	"flag":          "flag",
	"list":          "list",
	"messages":      "player message",
}

// plurals holds how an English noun ends in the plural, each with how it ends in the singular. The
// first ending that fits a noun is taken.
var plurals = []struct{ Plural, Singular string }{
	// the same in the singular and the plural
	{"arms", "arms"},
	{"goods", "goods"},
	{"belli", "belli"},
	{"criteria", "criteria"},
	{"data", "data"},
	// a y after a vowel only takes an s
	{"ays", "ay"},
	{"eys", "ey"},
	{"oys", "oy"},
	{"uys", "uy"},
	{"ouses", "ouse"},
	{"eases", "ease"},
	{"ies", "y"},
	{"ses", "s"},
	{"xes", "x"},
	{"ches", "ch"},
	{"shes", "sh"},
	{"s", ""},
}

// DescribeDefinition returns what one definition of a database is called, as "scripted effect"
// for scripted_effects. It returns "" for a database with no name.
func DescribeDefinition(database string) string {
	if noun, ok := definitionNouns[databaseName(database)]; ok {
		return noun
	}

	last := database[strings.LastIndexAny(database, "/.")+1:]
	for _, ending := range plurals {
		if stem, isPlural := strings.CutSuffix(last, ending.Plural); isPlural {
			return strings.ReplaceAll(stem+ending.Singular, "_", " ")
		}
	}

	return strings.ReplaceAll(last, "_", " ")
}

// describeDefinitions returns what several definitions of a database are called, as "scripted
// effects". A database named in the singular takes the plural of its ending.
func describeDefinitions(database string) string {
	if noun, ok := definitionNouns[databaseName(database)]; ok {
		return ToPlural(noun)
	}

	last := database[strings.LastIndexAny(database, "/.")+1:]
	if last != "" && strings.ReplaceAll(DescribeDefinition(database), " ", "_") == last {
		last = ToPlural(last)
	}

	return strings.ReplaceAll(last, "_", " ")
}

// ToPlural returns a noun in the plural, by the first ending of plurals that it ends with.
func ToPlural(noun string) string {
	for _, ending := range plurals {
		if stem, isSingular := strings.CutSuffix(noun, ending.Singular); isSingular {
			return stem + ending.Plural
		}
	}

	return noun
}
