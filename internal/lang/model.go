// Package lang models the script language of one game version and walks parsed files against it.
//
// Game facts, overlay defaults, entry modes, constructs, list words, steps, data function rules,
// localization patterns, pictures, icon defines, firing fields and relations come from
// internal/facts. Schema holds what those rows, the game's dumps, the doc files and vanilla counts
// establish for one game version, and Walk produces one Record per statement plus file-level
// diagnostics.
//
// # Robustness
//
// Walk never fails: an unexplained key gets a Record with a nil Field, and malformed or missing
// declaring files are skipped by SetDeclared and ListSetups. ParseSpec returns an error on empty
// or malformed value notation.
package lang

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/jomini"
)

// Fixed database names shared across the engine.
const (
	EffectsDatabase            = "effects"
	TriggersDatabase           = "triggers"
	EventTargetsDatabase       = "event_targets"
	ScopeTypesDatabase         = "scope_types"
	ModifiersDatabase          = "modifiers"
	OnActionsDatabase          = "on_actions"
	DataFunctionsDatabase      = "data_functions"
	LocalizationDatabase       = "localization"
	FilesDatabase              = "files"
	ConstantsDatabase          = "constants"
	EventNamespacesDatabase    = "event_namespaces"
	GUITypesDatabase           = "gui_types"
	GUITemplatesDatabase       = "gui_templates"
	GUIBlocksDatabase          = "gui_blocks"
	GUIWindowsDatabase         = "gui_windows"
	TextFormattingDatabase     = "textformatting"
	TextIconDatabase           = "texticon"
	DefinesDatabase            = "defines"
	SavedScopesDatabase        = "saved_scopes"
	VariablesDatabase          = "variables"
	LocalVariablesDatabase     = "local_variables"
	GlobalVariablesDatabase    = "global_variables"
	ListsDatabase              = "lists"
	FlagsDatabase              = "flags"
	CustomLocalizationDatabase = "customizable_localization"
	CoatDatabase               = "coat_of_arms"
	NamedColorsDatabase        = "named_colors"
	ColorListsDatabase         = "color_lists"
	TemplateListsDatabase      = "template_lists"
)

// Fixed script and GUI words shared across packages.
const (
	Yes               = "yes"
	No                = "no"
	AnyKey            = "<any>"
	TitleKey          = "title"
	DescriptionKey    = "desc"
	LabelKey          = "name"
	TriggerKey        = "trigger"
	EventNamespaceKey = "namespace"
	GUIContextKey     = "datacontext"
	GUIWidgetKey      = "name"
	IconPathSuffix    = "_ICON_PATH"
	DefinesSeparator  = "|"
)

// Built-in scope event targets.
const (
	EventTargetRoot     = "root"
	EventTargetThis     = "this"
	EventTargetPrevious = "prev"
)

// Caller kinds that restrict which callable databases a statement may invoke.
const (
	CallEffect       = "effect"
	CallTrigger      = "trigger"
	CallValue        = "value"
	GUITagCalls      = "type"
	GUITemplateCalls = "using"
	GUIBlockCalls    = "blockoverride"
	AnyCall          = "any"
)

// Database kinds assigned on facts database rows.
const (
	KindEvent                 = "event"
	KindOnAction              = "on_action"
	KindDecision              = "decision"
	KindMessage               = "message"
	KindConcept               = "concept"
	KindList                  = "list"
	KindModifier              = "modifier"
	KindGood                  = "good"
	KindGoodCategory          = "good_category"
	KindBuilding              = "building"
	KindBuildingGroup         = "building_group"
	KindProductionMethod      = "production_method"
	KindProductionMethodGroup = "production_method_group"
	KindDemand                = "demand"
	KindTechnology            = "technology"
	KindEra                   = "era"
)

// Bools lists the two script boolean literals.
var Bools = []string{Yes, No}

// DumpDatabases lists the databases populated directly from console dumps.
var DumpDatabases = []string{
	EffectsDatabase, TriggersDatabase, EventTargetsDatabase, ScopeTypesDatabase, ModifiersDatabase,
}

// DynamicDatabases lists the runtime-named databases created by effects such as save_scope_as.
var DynamicDatabases = []string{
	SavedScopesDatabase, VariablesDatabase, LocalVariablesDatabase, GlobalVariablesDatabase,
	ListsDatabase, FlagsDatabase,
	"variable_lists", "local_variable_lists", "global_variable_lists",
	"variable_maps", "local_variable_maps", "global_variable_maps",
}

// ValueKind names the sort of scalar or block value a Field expects.
type ValueKind string

// ValueKind constants.
const (
	ValueUnknown   ValueKind = "unknown"
	ValueBool      ValueKind = "bool"
	ValueNumber    ValueKind = "number"
	ValueDate      ValueKind = "date"
	ValueString    ValueKind = "string"
	ValueReference ValueKind = "reference"
	ValueScope     ValueKind = "scope"
	ValueEnum      ValueKind = "enum"
	ValueColor     ValueKind = "color"
	ValueBlock     ValueKind = "block"
	ValueDataCall  ValueKind = "data_call"
	ValueAny       ValueKind = "any"
)

// Requirement states whether a definition must write a field.
type Requirement string

// Requirement constants.
const (
	RequirementOptional    Requirement = "optional"
	RequirementAlways      Requirement = "always"
	RequirementConditional Requirement = "conditional"
)

// Shape names what statements a block holds. The zero Shape is one nothing has said anything of.
type Shape string

// Shape constants.
const (
	ShapeUnknown          Shape = "unknown" // the sources disagree
	ShapeFields           Shape = "fields"
	ShapeTriggers         Shape = "triggers"
	ShapeEffects          Shape = "effects"
	ShapeModifiers        Shape = "modifiers"
	ShapeSteps            Shape = "steps"
	ShapeWeight           Shape = "weight"
	ShapeChoice           Shape = "choice"
	ShapeWidgets          Shape = "widgets"
	ShapeAround           Shape = "around"
	ShapeParameters       Shape = "parameters"
	ShapeSetup            Shape = "setup"
	ShapeArguments        Shape = "arguments"
	ShapeEffectArguments  Shape = "effect_arguments"
	ShapeTriggerArguments Shape = "trigger_arguments"
)

// Caller returns the caller kind for statements written directly inside a block of shape s.
func (s Shape) Caller() string {
	switch s {
	case ShapeTriggers, ShapeTriggerArguments:
		return CallTrigger

	case ShapeEffects, ShapeSetup, ShapeEffectArguments:
		return CallEffect

	case ShapeSteps, ShapeWeight:
		return CallValue

	case ShapeWidgets:
		return GUITagCalls

	case ShapeUnknown, ShapeArguments:
		return AnyCall
	}

	return ""
}

// Encloses returns the shape an inner scope-change or control block inherits from s.
func (s Shape) Encloses(fallback Shape) Shape {
	switch s {
	case ShapeEffectArguments:
		return ShapeEffects

	case ShapeTriggerArguments:
		return ShapeTriggers

	case ShapeUnknown, ShapeAround:
		return fallback
	}

	return s
}

// ValuesDatabase returns the database named by bare scalar values inside a block of shape s.
func (s Shape) ValuesDatabase() string {
	if s == ShapeChoice {
		return LocalizationDatabase
	}

	return ""
}

// IsScript reports whether blocks of shape s hold executable script rather than data fields.
func (s Shape) IsScript() bool {
	switch s {
	case ShapeTriggers, ShapeEffects, ShapeSteps, ShapeWeight, ShapeChoice, ShapeSetup,
		ShapeArguments, ShapeEffectArguments, ShapeTriggerArguments:
		return true
	}

	return false
}

// HoldsSteps reports whether blocks of shape s work out a number.
func (s Shape) HoldsSteps() bool {
	return s == ShapeSteps || s == ShapeWeight
}

// TakesDatabase reports whether a block of shape s accepts symbols from database.
func (s Shape) TakesDatabase(database string, conditional bool) bool {
	if database == EffectsDatabase && conditional {
		return false
	}

	switch s {
	case ShapeFields, ShapeParameters, ShapeWidgets, ShapeModifiers, ShapeChoice:
		return false

	case ShapeTriggers, ShapeTriggerArguments:
		return database == TriggersDatabase || database == EventTargetsDatabase

	case ShapeEffects, ShapeSetup, ShapeEffectArguments:
		return database == EffectsDatabase || database == EventTargetsDatabase

	case ShapeSteps, ShapeWeight, ShapeArguments, ShapeUnknown:
		return database == EffectsDatabase || database == TriggersDatabase ||
			database == EventTargetsDatabase
	}

	return false
}

// PictureKind identifies which kind of picture a reference resolves for its enclosing definition.
type PictureKind uint8

// PictureKind values.
const (
	PictureNone PictureKind = iota
	PictureIcon
	PicturePainting
)

// Field describes what one key takes where it is written, its child keys when written as a block,
// and the single highest-ranked Source backing its rule.
type Field struct {
	Source            facts.Source
	ValueKind         ValueKind
	Database          string
	AlsoDatabases     []string
	Scopes            []string
	Enum              []string
	OpenRef           bool // it takes values beyond those listed, so none is accused
	Defines           bool
	MustBeReadFirst   bool
	TakesScriptValues bool
	Nested            bool
	Stem              string
	Shape             Shape
	Scope             string
	Fields            map[string]*Field
	KeysDatabase      string
	KeysInferred      bool
	ElementDatabase   string
	Required          Requirement
	Default           string
	Description       string
	After             []string
	Weighted          bool
	Plain             bool
	IsKey             bool
	IsSubgroup        bool
	IsPriority        bool
	IsStartScope      bool
	SeenCount         int
	BlockCount        int
}

// HasValue reports whether f carries a value expectation.
func (f *Field) HasValue() bool {
	return f != nil && f.ValueKind != "" && f.ValueKind != ValueUnknown
}

// NamesDatabase reports whether f's value refers to a definition in a database.
func (f *Field) NamesDatabase() bool {
	return f != nil && f.Database != "" && !f.Defines &&
		(f.ValueKind == ValueReference || f.ValueKind == ValueScope)
}

// BuildChild returns the child Field for key inside f, creating it with src when absent.
func (f *Field) BuildChild(key string, src facts.Source) *Field {
	if f.Fields == nil {
		f.Fields = make(map[string]*Field)
	}

	child := f.Fields[key]
	if child == nil {
		child = &Field{Source: src}
		f.Fields[key] = child

		return child
	}

	child.Source.SetSource(src)

	return child
}

// Child returns f's named child for key, or nil when f is nil or lacks key.
func (f *Field) Child(key string) *Field {
	if f == nil {
		return nil
	}

	return f.Fields[key]
}

// NumberChild returns f's named child for key, falling back to <number> for a number or a date.
func (f *Field) NumberChild(key string, class jomini.Class) *Field {
	if child := f.Child(key); child != nil || !class.IsNumberKey() {
		return child
	}

	return f.Child(jomini.NumberKey)
}

// MatchChild returns NumberChild for key, falling back to <any>.
func (f *Field) MatchChild(key string, class jomini.Class) *Field {
	return cmp.Or(f.NumberChild(key, class), f.Child(AnyKey))
}

// WalkField visits every descendant field below root in sorted key order, parent before children.
func WalkField(root *Field, visit func(key string, child *Field)) {
	if root == nil {
		return
	}

	for _, key := range slices.Sorted(maps.Keys(root.Fields)) {
		child := root.Fields[key]
		visit(key, child)
		WalkField(child, visit)
	}
}

// SymbolKind classifies a script symbol declared by facts, dumps or scripted definitions.
type SymbolKind string

// SymbolKind constants.
const (
	SymbolConstruct   SymbolKind = "construct"
	SymbolStep        SymbolKind = "step"
	SymbolListWord    SymbolKind = "list_word"
	SymbolEffect      SymbolKind = "effect"
	SymbolTrigger     SymbolKind = "trigger"
	SymbolEventTarget SymbolKind = "event_target"
	SymbolScopeType   SymbolKind = "scope_type"
	SymbolModifier    SymbolKind = "modifier"
	SymbolOnAction    SymbolKind = "on_action"
	SymbolScripted    SymbolKind = "scripted"
)

// ConstructClass returns the editor grouping ("logical", "conditional", "math" or "control") for a
// keyword construct or step symbol.
func (s *Symbol) ConstructClass() string {
	if s == nil {
		return ""
	}

	switch {
	case s.Kind == SymbolStep:
		return "math"

	case s.Negates || s.Phrase == "all of" || s.Phrase == "any of" ||
		strings.HasPrefix(s.Phrase, "at least"):
		return "logical"

	case len(s.After) > 0 || s.Key == "if" || s.Key == "trigger_if" || s.Key == "while" ||
		s.Key == "switch" || s.Key == "limit" || s.Key == "trigger":
		return "conditional"
	}

	return "control"
}

// Symbol is one script key known to the schema: a construct, step or list word from facts, an
// effect, trigger, event target, scope type, modifier or on_action from dumps, or a scripted
// definition from files.
type Symbol struct {
	Database         string
	Key              string
	Kind             SymbolKind
	Shapes           []Shape
	After            []string
	Phrase           string
	Negates          bool
	Preview          bool
	Temporary        bool
	Global           bool
	Plain            bool // also a plain field's key, so it says nothing of its block
	Description      string
	Example          string
	Field            *Field
	Union            *Field
	Scopes           []string
	Target           string
	Hardcoded        bool
	Saves            map[string]string
	DataContext      *jomini.DataCall
	Path             string
	Line             int
	StarDatabases    []string
	StarKeys         []*Symbol
	MadeFromDatabase string
	Prototype        string
	ArgumentKey      string
	Prefixed         bool
	Wild             bool
	Iterates         bool
	Runs             bool
	Source           facts.Source
}

// Database holds one database's rule, merged definition Field, schema-known symbols and doc file.
type Database struct {
	Name       string
	Rule       DatabaseRule
	WinnerRule WinnerRule
	Symbols    map[string]*Symbol
	Keys       []string
	StarKeys   []*Symbol
	Nested     []string
	AliasedBy  []string // the databases whose keys are second names of its definitions
	Callers    []string
	Parameters bool
	Separator  string
	Field      *Field
	Readme     string
}

// IsCaseless reports whether d matches definition keys without regard to letter case.
func (d *Database) IsCaseless() bool {
	return d != nil && d.WinnerRule.AnyCase
}

// DeclaresField reports whether facts, dumps or doc files explicitly declare key at holders in d.
func (d *Database) DeclaresField(holders []string, key string) bool {
	if d == nil {
		return false
	}

	block := d.Field
	for _, holder := range holders {
		block = block.Child(holder)
	}

	child := block.Child(key)

	return child != nil && child.Source.Kind != 0 && child.Source.Kind <= facts.SourceDocs
}

// ScopeType records whether triggers and effects execute in a dump-declared scope type.
type ScopeType struct {
	Triggers bool
	Effects  bool
}

// DataFunction is one function or promote on a localization/GUI DataType.
type DataFunction struct {
	Name        string
	Returns     string
	Arguments   []string
	Description string
	Expansion   string
	Promote     bool
}

// DataType is one type in the game's data_types dumps.
type DataType struct {
	Name      string
	Functions map[string]DataFunction
}

// OnAction records the expected scope and code-fired flag of a dump-declared on_action.
type OnAction struct {
	Scope     string
	Hardcoded bool
}

type relay struct {
	Callee    string
	Argument  string
	Parameter string
}

type typing struct {
	Parameter string
	Prefix    string
	Field     *Field
}

// ScriptedCopy is one file's copy of a callable scripted definition.
type ScriptedCopy struct {
	Copy         Copy
	FoldedPath   string
	RelativePath string
	Sequence     int
	Symbol       *Symbol

	relays  []relay
	typings []typing
}

type modDeclared struct {
	byFile   map[string]*declarer
	sequence int
	unread   map[string]bool
	callees  map[string]*Symbol
	winners  map[string]*Symbol
	setups   []string
}

// SourceState describes where the schema's console dumps came from and whether they match the
// installed version.
type SourceState struct {
	Origin    string    `json:"origin"`
	WrittenAt time.Time `json:"writtenAt"`
	Stale     bool      `json:"stale"`
	Version   string    `json:"version"`
	Current   bool      `json:"current"`
	Folders   []string  `json:"folders"`
}

// Schema is the complete language model of one game version.
type Schema struct {
	Game              string
	Version           string
	Dumps             SourceState
	Databases         map[string]*Database
	Constructs        []*Symbol
	ListWords         []*Symbol
	StepSymbols       []*Symbol
	EmptyValues       []string
	EntryModes        []EntryMode
	Localization      LocalizationRule
	FunctionRules     map[string][]Field
	KeyPatterns       map[string]KeyPattern
	Pictures          []PictureRow
	IconDatabases     []IconDatabaseRow
	FiringFields      map[string][]string
	Relations         []RelationRow
	Setups            []string
	Callees           map[string][]string
	CallableDatabases []string
	Customs           map[string]bool
	DataTypes         map[string]DataType
	TypeDatabases     map[string]string
	InlineDatabases   map[string]string
	ScriptedCopies    map[string][]ScriptedCopy
	UnlistedCalls     map[string]bool
	Lists             string
	Events            string
	OnActions         string
	Messages          string
	Concepts          string
	ModifierTypes     string
	Effects           string
	Triggers          string
	Values            string
	FireDatabases     []string

	mods atomic.Pointer[modDeclared]
}

// GameRow returns the game metadata row for s.Game from internal/game.
func (s *Schema) GameRow() *game.Game {
	if row := game.LookupGame(s.Game); row != nil {
		return row
	}

	return &game.Game{ID: s.Game}
}

// LookupKind returns the database kind (such as "event" or "building") of database, or "".
func (s *Schema) LookupKind(database string) string {
	if d := s.Databases[database]; d != nil {
		return d.Rule.Kind
	}

	return ""
}

// FindDatabase returns the primary database owning file by its stage-relative path.
func (s *Schema) FindDatabase(file files.File) (*Database, bool) {
	rel := file.StageRelativePath()
	if matches, topCount := RankDatabases(s.Databases, rel, false); len(matches) > 0 && topCount > 0 {
		if d := s.Databases[matches[0]]; d != nil {
			if s.isUnpickedSetup(d, rel) {
				return nil, false
			}

			return d, true
		}
	}

	return nil, false
}

// FindDatabases returns every database whose sources match file's stage-relative path.
func (s *Schema) FindDatabases(file files.File) []*Database {
	rel := file.StageRelativePath()
	matches, _ := RankDatabases(s.Databases, rel, false)
	var out []*Database
	for _, name := range matches {
		if d := s.Databases[name]; d != nil && !s.isUnpickedSetup(d, rel) {
			out = append(out, d)
		}
	}

	return out
}

func (s *Schema) isUnpickedSetup(d *Database, rel string) bool {
	if !d.IsPickedSetup() {
		return false
	}

	mods := s.mods.Load()
	for _, folder := range s.Setups {
		if isUnderFolder(rel, folder) {
			return false
		}
	}

	if mods != nil {
		for _, folder := range mods.setups {
			if isUnderFolder(rel, folder) {
				return false
			}
		}
	}

	return true
}

// IsSetupDatabase reports whether database holds definitions scoped to EU5 bookmark setup folders.
func (s *Schema) IsSetupDatabase(database string) bool {
	d := s.Databases[database]

	return d != nil && d.IsPickedSetup()
}

// IsPickedSetup reports whether d's sources are filtered by a bookmark setup selector.
func (d *Database) IsPickedSetup() bool {
	return d != nil && len(d.Rule.Sources) > 0 &&
		slices.ContainsFunc(d.Rule.Sources, func(src DatabaseSource) bool { return src.Picked != "" })
}

// JoinNested joins a parent holder key and child key for nested databases that use a separator.
func (s *Schema) JoinNested(database, holder, key string) string {
	if d := s.Databases[database]; d != nil && d.Separator != "" && holder != "" {
		return holder + d.Separator + key
	}

	if database == DefinesDatabase && holder != "" && !strings.Contains(key, DefinesSeparator) {
		return holder + DefinesSeparator + key
	}

	return key
}

// SplitNested strips any parent prefix and separator from a nested definition key.
func (s *Schema) SplitNested(database, key string) string {
	sep := ""
	if d := s.Databases[database]; d != nil {
		sep = d.Separator
	}

	if sep == "" && database == DefinesDatabase {
		sep = DefinesSeparator
	}

	if sep != "" {
		if _, rest, ok := strings.Cut(key, sep); ok {
			return rest
		}
	}

	return key
}

// ListTextKeys returns the localization keys built from reference's key for TitleKey or
// DescriptionKey, in lookup order. A database with no pattern for the role takes the one of "*".
func (s *Schema) ListTextKeys(reference Reference, textRole string) []string {
	list := func(database string) []string {
		if textRole == DescriptionKey {
			return s.KeyPatterns[database].Description
		}

		return s.KeyPatterns[database].Title
	}

	templates := list(reference.Database)
	if len(templates) == 0 {
		templates = list("*")
	}

	var keys []string
	for _, tmpl := range templates {
		if strings.Contains(tmpl, "%s") {
			keys = append(keys, strings.ReplaceAll(tmpl, "%s", reference.Name))
			if upper := strings.ToUpper(reference.Name); upper != reference.Name {
				keys = append(keys, strings.ReplaceAll(tmpl, "%s", upper))
			}
		} else if tmpl != "" {
			keys = append(keys, tmpl)
		}
	}

	return keys
}

var classDatabaseOverrides = map[string]string{
	"CCultureInnovationTypeDatabase":     "innovations",
	"CCultureTraditionDatabase":          "traditions",
	"CCourtPositionTypesDatabase":        "court_position_types",
	"CTravelPointOfInterestTypeDatabase": "point_of_interest_types",
}

// FindDatabaseByClass resolves a C++ dump database class name (such as CTraitDatabase) to a
// schema Database.
func (s *Schema) FindDatabaseByClass(class string) (*Database, bool) {
	if override, listed := classDatabaseOverrides[class]; listed {
		if d := s.Databases[override]; d != nil {
			return d, true
		}
	}

	words := strings.TrimPrefix(class, "C")
	if strings.HasSuffix(strings.ToLower(words), "database") {
		words = words[:len(words)-len("database")]
	}

	name, ok := s.ResolveTypeDatabase(words)
	if !ok {
		return nil, false
	}

	return s.Databases[name], s.Databases[name] != nil
}

// ResolveTypeDatabase resolves a data type or doc-file type phrase (such as "GovernmentType") to a
// database name when one matches unambiguously.
func (s *Schema) ResolveTypeDatabase(dataType string) (string, bool) {
	phrase := ToPhrase(dataType)
	name, ok := s.TypeDatabases[phrase]
	if stem, isTyped := strings.CutSuffix(phrase, " type"); !ok && isTyped {
		name = s.TypeDatabases[stem]
	}

	if !ok && name == "" {
		slug := strings.ReplaceAll(phrase, " ", "_")
		for _, option := range []string{slug, slug + "s", slug + "_types"} {
			if s.Databases[option] != nil && !slices.Contains(DumpDatabases, option) {
				return option, true
			}
		}
	}

	return name, name != ""
}

// MatchValue reports whether raw scalar text satisfies field's value expectation.
func (s *Schema) MatchValue(field *Field, raw string) bool {
	if field == nil {
		return true
	}

	unquoted := strings.Trim(raw, `"`)
	if (unquoted == "" || slices.Contains(s.EmptyValues, unquoted)) &&
		(field.ValueKind == ValueReference || field.ValueKind == ValueScope) {
		return true
	}

	if len(field.Enum) > 0 && slices.ContainsFunc(field.Enum, func(word string) bool {
		return strings.EqualFold(word, unquoted)
	}) {
		return true
	}

	class := jomini.Classify(unquoted)
	switch field.ValueKind {
	case ValueUnknown, ValueAny, "":
		return true

	case ValueBool:
		return slices.Contains(Bools, unquoted)

	case ValueNumber:
		return class == jomini.ClassNumber

	case ValueDate:
		date, ok := jomini.ParseDate(unquoted)

		return ok && date.IsValid()

	case ValueString:
		return true

	case ValueDataCall:
		_, ok := jomini.ParseBracketed(unquoted, 0)

		return ok

	case ValueScope:
		return s.IsEventTarget(unquoted) || field.Database != "" && class.IsIdentifier()

	case ValueReference:
		return class.IsIdentifier() || class == jomini.ClassNumber || strings.Contains(unquoted, "/")

	case ValueEnum:
		return field.OpenRef

	case ValueColor, ValueBlock:
		return false
	}

	return false
}

// ToPhrase converts CamelCase or snake_case identifiers into lower-case space-separated words.
func ToPhrase(text string) string {
	var words strings.Builder
	var previous rune
	for _, r := range text {
		if unicode.IsUpper(r) && (unicode.IsLower(previous) || unicode.IsDigit(previous)) {
			words.WriteByte(' ')
		}

		if r == '_' || r == '/' || r == '.' {
			r = ' '
		}

		words.WriteRune(unicode.ToLower(r))
		previous = r
	}

	return strings.Join(strings.Fields(words.String()), " ")
}

// definitionNouns holds the databases whose definitions are not called after the database.
var definitionNouns = map[string]string{
	"":                   "definitions",
	AnyCall:              "definitions",
	LocalizationDatabase: "localization keys",
	"messages":           "player messages",
}

// nounEndings holds the endings of nouns in the plural and the singular, the longer ones first.
var nounEndings = []struct{ Plural, Singular string }{
	{"arms", "arms"},
	{"goods", "goods"},
	{"belli", "belli"},
	{"criteria", "criteria"},
	{"data", "data"},
	{"phases", "phase"},
	{"ouses", "ouse"},
	{"eases", "ease"},
	{"ays", "ay"},
	{"eys", "ey"},
	{"oys", "oy"},
	{"uys", "uy"},
	{"ies", "y"},
	{"ses", "s"},
	{"xes", "x"},
	{"ches", "ch"},
	{"shes", "sh"},
	{"us", "us"},
	{"ss", "ss"},
	{"s", ""},
}

// DescribeDefinition returns what a definition of database is called, as "scripted effect", or
// several of them where plural is set.
func DescribeDefinition(database string, plural bool) string {
	noun := cmp.Or(definitionNouns[database], ToPhrase(database))
	for _, ending := range nounEndings {
		if stem, ok := strings.CutSuffix(noun, ending.Plural); ok {
			if plural {
				return noun
			}

			return stem + ending.Singular
		}
	}

	if !plural {
		return noun
	}

	for _, ending := range nounEndings {
		if stem, ok := strings.CutSuffix(noun, ending.Singular); ok {
			return stem + ending.Plural
		}
	}

	return noun
}

// WithArticle returns phrase after "a" or "an".
func WithArticle(phrase string) string {
	if strings.ContainsAny(phrase[:min(len(phrase), 1)], "aeio") {
		return "an " + phrase
	}

	return "a " + phrase
}

// JoinList joins items with commas and a final conjunction such as "and" or "or".
func JoinList(items []string, conjunction string) string {
	switch len(items) {
	case 0:
		return ""

	case 1:
		return items[0]

	case 2:
		return items[0] + " " + conjunction + " " + items[1]
	}

	return strings.Join(items[:len(items)-1], ", ") + " " + conjunction + " " + items[len(items)-1]
}

// ToRoman formats small positive integers (such as building or principle levels) in Roman numerals.
func ToRoman(number int) string {
	numerals := []struct {
		value  int
		symbol string
	}{
		{1000, "M"}, {900, "CM"}, {500, "D"}, {400, "CD"},
		{100, "C"}, {90, "XC"}, {50, "L"}, {40, "XL"},
		{10, "X"}, {9, "IX"}, {5, "V"}, {4, "IV"}, {1, "I"},
	}
	var out strings.Builder
	for _, numeral := range numerals {
		for number >= numeral.value {
			out.WriteString(numeral.symbol)
			number -= numeral.value
		}
	}

	return out.String()
}
