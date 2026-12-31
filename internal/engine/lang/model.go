// Package lang models the script language of one game version and walks parsed files against it.
//
// Schema holds what internal/facts, the game's dumps, the doc files and vanilla counts establish
// for one game version, and Walk produces one Record per statement plus file-level diagnostics.
//
// # Robustness
//
// Walk never fails: an unexplained key gets a Record with a nil Field, and malformed or missing
// declaring files are skipped by SetDeclared and ListSetups.
package lang

import (
	"cmp"
	"maps"
	"path"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/files"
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
	CallModifier     = "modifier"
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
	ShapeFormula          Shape = "formula"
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

	case ShapeFormula, ShapeWeight:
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

	case ShapeWeight: // only a formula has an if
		return ShapeFormula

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
	case ShapeTriggers, ShapeEffects, ShapeFormula, ShapeWeight, ShapeChoice, ShapeSetup,
		ShapeArguments, ShapeEffectArguments, ShapeTriggerArguments:
		return true
	}

	return false
}

// IsFormula reports whether blocks of shape s work out a number.
func (s Shape) IsFormula() bool {
	return s == ShapeFormula || s == ShapeWeight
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

	case ShapeFormula, ShapeWeight, ShapeArguments, ShapeUnknown:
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

// ValueSpec holds one scalar or reference value alternative accepted by a Spec.
type ValueSpec struct {
	Kind            ValueKind
	Database        string
	Scopes          []string
	Enum            []string
	OpenRef         bool
	Defines         bool
	MustBeReadFirst bool
	Stem            string
}

// Spec describes what one key takes where it is written, its child keys when written as a block,
// and the single highest-ranked Source backing its rule. The first value and block shape
// alternatives live inline; additional alternatives from "or" types live in MoreValues and
// MoreShapes so single-alternative specs allocate no extra slices.
type Spec struct {
	Source            facts.Source
	ValueKind         ValueKind
	Database          string
	Scopes            []string
	Enum              []string
	OpenRef           bool // it takes values beyond those listed, so none is accused
	Defines           bool
	MustBeReadFirst   bool
	TakesScriptValues bool
	Nested            bool
	Stem              string
	Shape             Shape
	MoreValues        []ValueSpec
	MoreShapes        []Shape
	Scope             string
	Fields            map[string]*Spec
	KeysDatabase      string
	KeysInferred      bool
	ElementDatabase   string
	Required          Requirement
	Default           string
	Description       string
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
func (f *Spec) HasValue() bool {
	return f != nil && ((f.ValueKind != "" && f.ValueKind != ValueUnknown) || len(f.MoreValues) > 0)
}

// NamesDatabase reports whether f's value refers to a definition in a database.
func (f *Spec) NamesDatabase() bool {
	if f == nil {
		return false
	}

	if f.Database != "" && !f.Defines &&
		(f.ValueKind == ValueReference || f.ValueKind == ValueScope) {
		return true
	}

	return slices.ContainsFunc(f.MoreValues, func(v ValueSpec) bool {
		return v.Database != "" && !v.Defines &&
			(v.Kind == ValueReference || v.Kind == ValueScope)
	})
}

// AcceptsValue reports whether f accepts a scalar or reference value of kind.
func (f *Spec) AcceptsValue(kind ValueKind) bool {
	if f == nil {
		return false
	}

	if f.ValueKind == kind {
		return true
	}

	return slices.ContainsFunc(f.MoreValues, func(v ValueSpec) bool { return v.Kind == kind })
}

// DefinedDatabase returns the database name that f defines a new key in across any alternative.
func (f *Spec) DefinedDatabase() (string, bool) {
	if f == nil {
		return "", false
	}

	if f.Defines && f.Database != "" {
		return f.Database, true
	}

	for _, alt := range f.MoreValues {
		if alt.Defines && alt.Database != "" {
			return alt.Database, true
		}
	}

	return "", false
}

// DatabaseSpec returns the value alternative targeting database on f, or false if none does.
func (f *Spec) DatabaseSpec(database string) (ValueSpec, bool) {
	if f == nil || database == "" {
		return ValueSpec{}, false
	}

	if f.Database == database && (f.ValueKind == ValueReference || f.ValueKind == ValueScope) {
		return ValueSpec{
			Kind:            f.ValueKind,
			Database:        f.Database,
			Scopes:          f.Scopes,
			Enum:            f.Enum,
			OpenRef:         f.OpenRef,
			Defines:         f.Defines,
			MustBeReadFirst: f.MustBeReadFirst,
			Stem:            f.Stem,
		}, true
	}

	for _, alt := range f.MoreValues {
		if alt.Database == database && (alt.Kind == ValueReference || alt.Kind == ValueScope) {
			return alt, true
		}
	}

	return ValueSpec{}, false
}

// AllEnumWords returns every enum word accepted across f's value alternatives.
func (f *Spec) AllEnumWords() []string {
	if f == nil {
		return nil
	}

	words := slices.Clone(f.Enum)
	for _, alt := range f.MoreValues {
		for _, word := range alt.Enum {
			if !slices.Contains(words, word) {
				words = append(words, word)
			}
		}
	}

	return words
}

// AllScopes returns every scope restriction across f's scope value alternatives.
func (f *Spec) AllScopes() []string {
	if f == nil {
		return nil
	}

	var scopes []string
	if f.ValueKind == ValueScope {
		scopes = append(scopes, f.Scopes...)
	}

	for _, alt := range f.MoreValues {
		if alt.Kind == ValueScope {
			for _, sc := range alt.Scopes {
				if !slices.Contains(scopes, sc) {
					scopes = append(scopes, sc)
				}
			}
		}
	}

	return scopes
}

// AllDatabases returns all databases referenced by f's value alternatives in order, deduplicated.
func (f *Spec) AllDatabases() []string {
	if f == nil {
		return nil
	}

	var databases []string
	if f.Database != "" && !f.Defines &&
		(f.ValueKind == ValueReference || f.ValueKind == ValueScope) {
		databases = append(databases, f.Database)
	}

	for _, alt := range f.MoreValues {
		if alt.Database != "" && !alt.Defines &&
			(alt.Kind == ValueReference || alt.Kind == ValueScope) &&
			!slices.Contains(databases, alt.Database) {
			databases = append(databases, alt.Database)
		}
	}

	return databases
}

// AddValue adds a scalar or reference value alternative to f.
func (f *Spec) AddValue(v ValueSpec) {
	if v.Kind == "" || v.Kind == ValueUnknown {
		return
	}

	switch {
	case f.ValueKind == "" || f.ValueKind == ValueUnknown || f.ValueKind == ValueBlock:
		f.ValueKind = v.Kind
		f.Database = v.Database
		f.Scopes = slices.Clone(v.Scopes)
		for _, word := range v.Enum {
			if !slices.Contains(f.Enum, word) {
				f.Enum = append(f.Enum, word)
			}
		}

		f.OpenRef = f.OpenRef || v.OpenRef
		f.Defines = f.Defines || v.Defines
		f.MustBeReadFirst = f.MustBeReadFirst || v.MustBeReadFirst
		f.Stem = cmp.Or(f.Stem, v.Stem)

	case v.Kind == ValueString && (f.ValueKind == ValueReference || f.ValueKind == ValueEnum):
		f.OpenRef = true

	case v.Kind == ValueEnum:
		for _, word := range v.Enum {
			if !slices.Contains(f.Enum, word) {
				f.Enum = append(f.Enum, word)
			}
		}

		f.OpenRef = f.OpenRef || v.OpenRef

	case v.Kind == f.ValueKind && v.Database == f.Database:
		f.OpenRef = f.OpenRef || v.OpenRef
		f.Defines = f.Defines || v.Defines
		f.MustBeReadFirst = f.MustBeReadFirst || v.MustBeReadFirst
		f.Stem = cmp.Or(f.Stem, v.Stem)

	default:
		if slices.ContainsFunc(f.MoreValues, func(cur ValueSpec) bool {
			return cur.Kind == v.Kind && cur.Database == v.Database
		}) {
			return
		}

		v.Scopes = slices.Clone(v.Scopes)
		v.Enum = slices.Clone(v.Enum)
		f.MoreValues = append(f.MoreValues, v)
	}
}

// AddShape adds a block shape alternative to f. Combining ShapeFields and ShapeEffects produces
// ShapeSetup (as in character history dates holding both fields and effects).
func (f *Spec) AddShape(shape Shape) {
	if shape == "" {
		return
	}

	if f.Shape == "" {
		f.Shape = shape

		return
	}

	if f.Shape == shape || slices.Contains(f.MoreShapes, shape) {
		return
	}

	if (f.Shape == ShapeFields && shape == ShapeEffects) ||
		(f.Shape == ShapeEffects && shape == ShapeFields) {
		f.Shape = ShapeSetup

		return
	}

	f.MoreShapes = append(f.MoreShapes, shape)
}

// BuildChild returns the child Field for key inside f, creating it with src when absent.
func (f *Spec) BuildChild(key string, src facts.Source) *Spec {
	if f.Fields == nil {
		f.Fields = make(map[string]*Spec)
	}

	child := f.Fields[key]
	if child == nil {
		child = &Spec{Source: src}
		f.Fields[strings.Clone(key)] = child // key may be cut from a file's text, and hold it all

		return child
	}

	child.Source.SetSource(src)

	return child
}

// Child returns f's named child for key, or nil when f is nil or lacks key.
func (f *Spec) Child(key string) *Spec {
	if f == nil {
		return nil
	}

	return f.Fields[key]
}

// NumberChild returns f's named child for key, falling back to <number> for a number or a date.
func (f *Spec) NumberChild(key string, class jomini.Class) *Spec {
	if child := f.Child(key); child != nil || !class.IsNumberKey() {
		return child
	}

	return f.Child(jomini.NumberKey)
}

// MatchChild returns NumberChild for key, falling back to <any>.
func (f *Spec) MatchChild(key string, class jomini.Class) *Spec {
	return cmp.Or(f.NumberChild(key, class), f.Child(AnyKey))
}

// WalkSpec visits every descendant field below root in sorted key order, parent before children.
func WalkSpec(root *Spec, visit func(key string, child *Spec)) {
	if root == nil {
		return
	}

	for _, key := range slices.Sorted(maps.Keys(root.Fields)) {
		child := root.Fields[key]
		visit(key, child)
		WalkSpec(child, visit)
	}
}

// SymbolKind classifies a script symbol declared by facts, dumps or scripted definitions.
type SymbolKind string

// SymbolKind constants matching term.* labels in pmt.yaml.
const (
	SymbolConditional  SymbolKind = "conditional"
	SymbolLogic        SymbolKind = "logic"
	SymbolControlFlow  SymbolKind = "control_flow"
	SymbolFormulaStep  SymbolKind = "formula_step"
	SymbolIterator     SymbolKind = "iterator"
	SymbolEffect       SymbolKind = "effect"
	SymbolTrigger      SymbolKind = "trigger"
	SymbolEventTarget  SymbolKind = "event_target"
	SymbolScopeType    SymbolKind = "scope_type"
	SymbolModifier     SymbolKind = "modifier"
	SymbolOnAction     SymbolKind = "on_action"
	SymbolScripted     SymbolKind = "scripted"
	SymbolDataFunction SymbolKind = "data_function"
)

// IsConstruct reports whether k is one of the four script construct kinds.
func (k SymbolKind) IsConstruct() bool {
	return k == SymbolConditional || k == SymbolLogic ||
		k == SymbolControlFlow || k == SymbolFormulaStep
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
	Plain            bool // also a plain field's key, so it says nothing of its block
	Description      string
	Example          string
	Field            *Spec
	Union            *Spec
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

// Database holds one database's facts entry, resolved winner rule, merged Spec, symbols and doc.
type Database struct {
	Name       string
	Facts      facts.Database
	Files      []string
	Picked     string
	WinnerRule WinnerRule
	Symbols    map[string]*Symbol
	Keys       []string
	StarKeys   []*Symbol
	Nested     []string
	AliasedBy  []string // the databases whose keys are second names of its definitions
	Callers    []string
	Parameters bool
	Separator  string
	Field      *Spec
	Readme     string
}

// IsCaseless reports whether d matches definition keys without regard to letter case.
func (d *Database) IsCaseless() bool {
	return d != nil && d.Facts.AnyCase
}

// IsDynamic reports whether d is a runtime-named database created by script rather than files.
func (d *Database) IsDynamic() bool {
	return d != nil && slices.Contains(DynamicDatabases, d.Name)
}

// IsWrapped reports whether d's definitions sit inside a wrapper block rather than at file top.
func (d *Database) IsWrapped() bool {
	return d != nil && len(d.Facts.Inside) > 0 &&
		!slices.Contains(d.Facts.Inside, "") && !slices.Contains(d.Facts.Inside, "**")
}

// IsKeyless reports whether d's files hold statements with no named definitions.
func (d *Database) IsKeyless() bool {
	return d != nil && d.Facts.Key.Kind == facts.KeyNone
}

// HasSets reports whether d's keys add to definitions owned by another database (such as history).
func (d *Database) HasSets() bool {
	return d != nil && (d.Facts.Key.Kind == facts.KeyFrom || d.Facts.Key.Kind == facts.KeyFileNameFrom)
}

// LookupStartScope returns the root scope mapped to value in d.Facts.StartScopes.
func (d *Database) LookupStartScope(value string) (string, bool) {
	if d == nil {
		return "", false
	}

	return d.Facts.StartScopes.Lookup(value)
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
	Field     *Spec
}

// ScriptedCopy is one file's copy of a callable scripted definition or modifier type.
type ScriptedCopy struct {
	Copy       Copy
	FoldedPath string
	Order      CopyOrder
	FromMod    bool
	Symbol     *Symbol

	relays  []relay
	typings []typing
}

type modDeclared struct {
	byFile  map[string]*declarer
	unread  map[string]bool
	callees map[string]*Symbol
	winners map[string]*Symbol
	setups  []string
}

// SourceState describes where the schema's console dumps came from and whether they match the
// installed version.
type SourceState struct {
	Origin    string    `json:"origin"`
	Label     string    `json:"label,omitempty"`
	WrittenAt time.Time `json:"writtenAt"`
	Stale     bool      `json:"stale"`
	Version   string    `json:"version"`
	Current   bool      `json:"current"`
	Folders   []string  `json:"folders"`
}

// Schema is the complete language model of one game version.
type Schema struct {
	Game                string
	Version             string
	Dumps               SourceState
	Databases           map[string]*Database
	Constructs          []*Symbol
	Iterators           []*Symbol // every_*, any_*, random_* and ordered_*
	FormulaSteps        []*Symbol
	EmptyValues         []string
	EntryModes          []facts.EntryMode
	Localization        facts.Localization
	FunctionRules       map[string][]Spec
	DefaultTitles       []string
	DefaultDescriptions []string
	DefaultPictures     []facts.Picture
	CoatColors          []string
	Setups              []string
	Callees             map[string][]string
	CallableDatabases   []string
	Customs             map[string]bool
	DataTypes           map[string]DataType
	TypeDatabases       map[string]string
	InlineDatabases     map[string]string
	ScriptedCopies      map[string][]ScriptedCopy
	UnlistedCalls       map[string]bool
	Lists               string
	Events              string
	OnActions           string
	Messages            string
	Concepts            string
	ModifierTypes       string
	Effects             string
	Values              string
	FireDatabases       []string
	RelationDatabases   []string

	mods *atomic.Pointer[modDeclared] // nil until the first SetDeclared
}

// GameRow returns the game metadata row for s.Game from internal/engine/game.
func (s *Schema) GameRow() *game.Game {
	if row := game.LookupGame(s.Game); row != nil {
		return row
	}

	return &game.Game{ID: s.Game}
}

// LookupKind returns the database kind (such as "event" or "building") of database, or "".
func (s *Schema) LookupKind(database string) string {
	if d := s.Databases[database]; d != nil {
		return string(d.Facts.Kind)
	}

	return ""
}

// FindDatabase returns the primary database owning file by its stage-relative path.
func (s *Schema) FindDatabase(file game.File) (*Database, bool) {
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
func (s *Schema) FindDatabases(file game.File) []*Database {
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

	mods := s.loadDeclared()
	for _, folder := range s.Setups {
		if IsUnderFolder(rel, folder) {
			return false
		}
	}

	if mods != nil {
		for _, folder := range mods.setups {
			if IsUnderFolder(rel, folder) {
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

// IsPickedSetup reports whether d is filtered by a bookmark setup selector.
func (d *Database) IsPickedSetup() bool {
	return d != nil && d.Picked != ""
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
// DescriptionKey, in lookup order. A database with no pattern for the role takes the default of
// "*".
func (s *Schema) ListTextKeys(reference Reference, textRole string) []string {
	var keys []string
	for _, tmpl := range s.listTextPatterns(reference.Database, textRole) {
		if strings.Contains(tmpl, "*") {
			keys = append(keys, strings.ReplaceAll(tmpl, "*", reference.Name))
			if upper := strings.ToUpper(reference.Name); upper != reference.Name {
				keys = append(keys, strings.ReplaceAll(tmpl, "*", upper))
			}
		} else if tmpl != "" {
			keys = append(keys, tmpl)
		}
	}

	return keys
}

// RenameTextKeys returns the localization keys built from reference's key, each with the key built
// from newName in its place.
func (s *Schema) RenameTextKeys(reference Reference, newName string) map[string]string {
	name, renamed := reference.Name, map[string]string{}
	upper, newUpper := strings.ToUpper(name), strings.ToUpper(newName)
	for _, role := range []string{TitleKey, DescriptionKey} {
		for _, pattern := range s.listTextPatterns(reference.Database, role) {
			if strings.Contains(pattern, "*") {
				renamed[strings.ReplaceAll(pattern, "*", upper)] = strings.ReplaceAll(pattern, "*", newUpper)
				renamed[strings.ReplaceAll(pattern, "*", name)] = strings.ReplaceAll(pattern, "*", newName)
			}
		}
	}

	return renamed
}

// listTextPatterns returns the patterns of database's localization keys for TitleKey or
// DescriptionKey, with a "*" for the definition's key, or the defaults where it has none.
func (s *Schema) listTextPatterns(database, textRole string) []string {
	var row facts.Database
	if d := s.Databases[database]; d != nil {
		row = d.Facts
	}

	patterns, defaults := row.TitleKey, s.DefaultTitles
	if textRole == DescriptionKey {
		patterns, defaults = row.DescriptionKey, s.DefaultDescriptions
	}

	if len(patterns) == 0 {
		return defaults
	}

	return patterns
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
func (s *Schema) MatchValue(field *Spec, raw string) bool {
	if field == nil {
		return true
	}

	unquoted := strings.Trim(raw, `"`)
	if (unquoted == "" || slices.Contains(s.EmptyValues, unquoted)) &&
		(field.AcceptsValue(ValueReference) || field.AcceptsValue(ValueScope)) {
		return true
	}

	if len(field.Enum) > 0 && slices.ContainsFunc(field.Enum, func(word string) bool {
		return strings.EqualFold(word, unquoted)
	}) {
		return true
	}

	class := jomini.Classify(unquoted)
	if s.matchValueSpec(field.ValueKind, field.Database, field.OpenRef, unquoted, class) {
		return true
	}

	for _, alt := range field.MoreValues {
		if len(alt.Enum) > 0 && slices.ContainsFunc(alt.Enum, func(word string) bool {
			return strings.EqualFold(word, unquoted)
		}) {
			return true
		}

		if s.matchValueSpec(alt.Kind, alt.Database, alt.OpenRef, unquoted, class) {
			return true
		}
	}

	return false
}

func (s *Schema) matchValueSpec(
	kind ValueKind, database string, openRef bool, unquoted string, class jomini.Class,
) bool {
	switch kind {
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
		return s.IsEventTarget(unquoted) || database != "" && class.IsIdentifier()

	case ValueReference:
		return class.IsIdentifier() || class == jomini.ClassNumber || strings.Contains(unquoted, "/")

	case ValueEnum:
		return openRef

	case ValueColor, ValueBlock:
		return false
	}

	return false
}

// StampSource sets src onto f and every descendant Field whose Source is unset or lower-ranked.
func (f *Spec) StampSource(src facts.Source) {
	if f == nil || src.Kind == 0 {
		return
	}

	f.Source.SetSource(src)
	for _, child := range f.Fields {
		child.StampSource(src)
	}
}

// Clone returns a deep copy of f.
func (f *Spec) Clone() *Spec {
	if f == nil {
		return nil
	}

	copied := *f
	copied.Scopes = slices.Clone(f.Scopes)
	copied.Enum = slices.Clone(f.Enum)
	copied.MoreShapes = slices.Clone(f.MoreShapes)
	if len(f.MoreValues) > 0 {
		copied.MoreValues = make([]ValueSpec, len(f.MoreValues))
		for i, alt := range f.MoreValues {
			alt.Scopes = slices.Clone(alt.Scopes)
			alt.Enum = slices.Clone(alt.Enum)
			copied.MoreValues[i] = alt
		}
	}

	if f.Fields != nil {
		copied.Fields = make(map[string]*Spec, len(f.Fields))
		for key, child := range f.Fields {
			copied.Fields[key] = child.Clone()
		}
	}

	return &copied
}

// Merge merges other into f so higher-ranked Source facts win while lower-ranked sources fill
// unset attributes and child fields. Description and counts never weaken f.Source.
func (f *Spec) Merge(other *Spec) {
	if f == nil || other == nil {
		return
	}

	trusted := other.Source.Outranks(f.Source)
	if trusted && other.Source.Kind != 0 {
		f.Source = other.Source
	} else if f.Source.Kind == 0 {
		f.Source = other.Source
	}

	f.mergeValue(other, trusted)
	f.mergeMetadata(other, trusted)
	for key, child := range other.Fields {
		if f.Fields == nil {
			f.Fields = make(map[string]*Spec, len(other.Fields))
		}

		if existing := f.Fields[key]; existing != nil {
			existing.Merge(child)
		} else {
			f.Fields[key] = child.Clone()
		}
	}
}

func (f *Spec) mergeValue(other *Spec, trusted bool) {
	if other.HasValue() && (!f.HasValue() || trusted) {
		f.adoptValueSpec(other, trusted)
	}

	if other.Shape != "" && (f.Shape == "" || trusted) {
		f.Shape = other.Shape
		f.MoreShapes = slices.Clone(other.MoreShapes)
	} else if len(other.MoreShapes) > 0 && len(f.MoreShapes) == 0 {
		f.MoreShapes = slices.Clone(other.MoreShapes)
	}

	if other.Scope != "" && (f.Scope == "" || trusted) {
		f.Scope = other.Scope
	}

	if other.KeysDatabase != "" && (f.KeysDatabase == "" || trusted) {
		f.KeysDatabase = other.KeysDatabase
		f.KeysInferred = other.KeysInferred
	}

	if other.ElementDatabase != "" && (f.ElementDatabase == "" || trusted) {
		f.ElementDatabase = other.ElementDatabase
	}
}

func (f *Spec) adoptValueSpec(other *Spec, trusted bool) {
	if other.ValueKind != ValueBlock || !f.HasValue() {
		f.ValueKind = other.ValueKind
	}

	if other.Database != "" && (f.Database == "" || trusted) {
		f.Database = other.Database
	}

	if len(other.MoreValues) > 0 && (len(f.MoreValues) == 0 || trusted) {
		f.MoreValues = make([]ValueSpec, len(other.MoreValues))
		for i, alt := range other.MoreValues {
			alt.Scopes = slices.Clone(alt.Scopes)
			alt.Enum = slices.Clone(alt.Enum)
			f.MoreValues[i] = alt
		}
	}

	if len(other.Scopes) > 0 && (len(f.Scopes) == 0 || trusted) {
		f.Scopes = slices.Clone(other.Scopes)
	}

	if len(other.Enum) > 0 && (len(f.Enum) == 0 || trusted) {
		f.Enum = slices.Clone(other.Enum)
	}

	f.OpenRef = selectBool(f.OpenRef, other.OpenRef, trusted)
	f.Defines = selectBool(f.Defines, other.Defines, trusted)
	f.MustBeReadFirst = selectBool(f.MustBeReadFirst, other.MustBeReadFirst, trusted)
	f.TakesScriptValues = f.TakesScriptValues || other.TakesScriptValues
	f.Nested = f.Nested || other.Nested
	if other.Stem != "" && (f.Stem == "" || trusted) {
		f.Stem = other.Stem
	}
}

func (f *Spec) mergeMetadata(other *Spec, trusted bool) {
	if other.Required != "" && (f.Required == "" || trusted) {
		f.Required = other.Required
	}

	if other.Description != "" && (f.Description == "" || trusted) {
		f.Description = other.Description
	}

	f.Weighted = f.Weighted || other.Weighted
	f.Plain = f.Plain || other.Plain
	f.IsKey = f.IsKey || other.IsKey
	f.IsSubgroup = f.IsSubgroup || other.IsSubgroup
	f.IsPriority = f.IsPriority || other.IsPriority
	f.IsStartScope = f.IsStartScope || other.IsStartScope
	f.SeenCount += other.SeenCount
	f.BlockCount += other.BlockCount
}

func selectBool(cur, incoming, trusted bool) bool {
	if trusted {
		return incoming || cur
	}

	return cur || incoming
}

// RankDatabases returns every database whose Files match target, ordered with top-level matches
// first (returned count), then highest path specificity, non-field keys and name.
func RankDatabases(all map[string]*Database, target string, isFolder bool) ([]string, int) {
	clean := files.CleanRelative(target)
	if clean == "" || len(all) == 0 {
		return nil, 0
	}

	type pathMatch struct {
		dbKey string
		top   bool
		score int
	}

	var matches []pathMatch
	topCount := 0
	for dbKey, d := range all {
		rank := MatchSourcePaths(d.Files, clean, isFolder)
		if rank < 0 {
			continue
		}

		top := !d.IsWrapped()
		score := rank * 2
		if d.Facts.Key.Kind != facts.KeyField {
			score++
		}

		if top {
			topCount++
		}

		matches = append(matches, pathMatch{dbKey: dbKey, top: top, score: score})
	}

	slices.SortFunc(matches, func(a, b pathMatch) int {
		if a.top != b.top {
			if a.top {
				return -1
			}

			return 1
		}

		return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(a.dbKey, b.dbKey))
	})

	out := make([]string, len(matches))
	for i, m := range matches {
		out[i] = m.dbKey
	}

	return out, topCount
}

// MatchSourcePaths ranks source path patterns against target from -1 (no match) upward.
func MatchSourcePaths(paths []string, target string, isFolder bool) int {
	const (
		rankDirect = 1000
		rankExact  = 2000
	)

	folder, best := path.Dir(target), -1
	for _, raw := range paths {
		clean, rank := files.CleanRelative(raw), -1
		switch {
		case clean == "":
		case clean == target:
			rank = rankExact
		case isFolder && path.Dir(clean) == target && strings.Contains(path.Base(clean), "."):
			rank = rankDirect
		case strings.Contains(clean, "**"):
			rank = matchDoubleStar(clean, target, isFolder)
		case !isFolder && strings.Contains(clean, "*"):
			if ok, _ := path.Match(clean, target); ok {
				rank = rankDirect
			}
		case !isFolder && folder == clean:
			rank = rankDirect
		}

		best = max(best, rank)
	}

	return best
}

func matchDoubleStar(clean, target string, isFolder bool) int {
	prefix, rest, _ := strings.Cut(clean, "**")
	prefix, suffix := strings.TrimSuffix(prefix, "/"), strings.TrimPrefix(rest, "/")
	if prefix != "" && !IsUnderFolder(target, prefix) {
		return -1
	}

	ok := suffix == ""
	if !ok && !isFolder && strings.HasPrefix(suffix, "*.") {
		ok = strings.EqualFold(path.Ext(target), suffix[1:])
	} else if !ok && !isFolder {
		ok, _ = path.Match(strings.ToLower(suffix), strings.ToLower(path.Base(target)))
	}

	if !ok {
		return -1
	}

	rank := 1
	if prefix != "" {
		rank += (strings.Count(prefix, "/") + 1) * 2
	}

	if suffix != "" {
		rank++
	}

	return rank
}

// IsUnderFolder reports whether target is folder or in it, both clean relative paths.
func IsUnderFolder(target, folder string) bool {
	return target == folder || strings.HasPrefix(target, folder+"/")
}

// CloneStrings clones all kept strings inside s so no substring pins raw vanilla file buffers in
// memory after schema construction.
func (s *Schema) CloneStrings() {
	for name, d := range s.Databases {
		delete(s.Databases, name)
		clonedName := strings.Clone(name)
		d.Name = clonedName
		d.Readme = strings.Clone(d.Readme)
		cloneFieldStrings(d.Field)
		for key, sym := range d.Symbols {
			delete(d.Symbols, key)
			cloneSymbolStrings(sym)
			d.Symbols[strings.Clone(key)] = sym
		}

		for i, k := range d.Keys {
			d.Keys[i] = strings.Clone(k)
		}

		for _, sym := range d.StarKeys {
			cloneSymbolStrings(sym)
		}

		s.Databases[clonedName] = d
	}

	for key, copies := range s.ScriptedCopies {
		delete(s.ScriptedCopies, key)
		for i := range copies {
			copies[i].Copy.Database = strings.Clone(copies[i].Copy.Database)
			copies[i].Copy.Name = strings.Clone(copies[i].Copy.Name)
			copies[i].Copy.Mode = strings.Clone(copies[i].Copy.Mode)
			copies[i].FoldedPath = strings.Clone(copies[i].FoldedPath)
			copies[i].Order.RelativePath = strings.Clone(copies[i].Order.RelativePath)
			cloneSymbolStrings(copies[i].Symbol)
		}

		s.ScriptedCopies[strings.Clone(key)] = copies
	}

	clonedUnlisted := make(map[string]bool, len(s.UnlistedCalls))
	for callKey := range s.UnlistedCalls {
		clonedUnlisted[strings.Clone(callKey)] = true
	}

	s.UnlistedCalls = clonedUnlisted
}

func cloneSymbolStrings(sym *Symbol) {
	if sym == nil {
		return
	}

	sym.Database = strings.Clone(sym.Database)
	sym.Key = strings.Clone(sym.Key)
	sym.Description = strings.Clone(sym.Description)
	sym.Example = strings.Clone(sym.Example)
	sym.Target = strings.Clone(sym.Target)
	sym.Path = strings.Clone(sym.Path)
	sym.ArgumentKey = strings.Clone(sym.ArgumentKey)
	for i, sc := range sym.Scopes {
		sym.Scopes[i] = strings.Clone(sc)
	}

	if len(sym.Saves) > 0 {
		cloned := make(map[string]string, len(sym.Saves))
		for k, v := range sym.Saves {
			cloned[strings.Clone(k)] = strings.Clone(v)
		}

		sym.Saves = cloned
	}

	cloneFieldStrings(sym.Field)
	cloneFieldStrings(sym.Union)
}

func cloneFieldStrings(f *Spec) {
	if f == nil {
		return
	}

	f.Database = strings.Clone(f.Database)
	f.KeysDatabase = strings.Clone(f.KeysDatabase)
	f.ElementDatabase = strings.Clone(f.ElementDatabase)
	f.Default = strings.Clone(f.Default)
	f.Description = strings.Clone(f.Description)
	f.Scope = strings.Clone(f.Scope)
	f.Stem = strings.Clone(f.Stem)
	for i := range f.MoreValues {
		f.MoreValues[i].Database = strings.Clone(f.MoreValues[i].Database)
		f.MoreValues[i].Stem = strings.Clone(f.MoreValues[i].Stem)
		for j, sc := range f.MoreValues[i].Scopes {
			f.MoreValues[i].Scopes[j] = strings.Clone(sc)
		}

		for j, word := range f.MoreValues[i].Enum {
			f.MoreValues[i].Enum[j] = strings.Clone(word)
		}
	}

	for i, sc := range f.Scopes {
		f.Scopes[i] = strings.Clone(sc)
	}

	for i, word := range f.Enum {
		f.Enum[i] = strings.Clone(word)
	}

	if len(f.Fields) > 0 {
		cloned := make(map[string]*Spec, len(f.Fields))
		for k, child := range f.Fields {
			cloneFieldStrings(child)
			cloned[strings.Clone(k)] = child
		}

		f.Fields = cloned
	}
}

// DatabaseFolder returns the primary script folder of database, or "" for single-file or dynamic
// databases.
func DatabaseFolder(database *Database) string {
	if database == nil {
		return ""
	}

	for _, pattern := range database.Files {
		if folder := trimGlobFolder(pattern); folder != "" {
			return folder
		}
	}

	return ""
}

func trimGlobFolder(pattern string) string {
	clean := files.CleanRelative(pattern)
	prefix, _, hasStar := strings.Cut(clean, "*")
	if hasStar {
		return strings.TrimSuffix(prefix, "/")
	}

	if path.Ext(clean) != "" {
		return ""
	}

	return clean
}
