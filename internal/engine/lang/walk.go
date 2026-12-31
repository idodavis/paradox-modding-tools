package lang

import (
	"cmp"
	"path"
	"slices"
	"strings"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/loc"
	"paradox-modding-tools/internal/facts"
)

// Check codes emitted directly during a file walk.
const (
	CheckUnknownKey         = "unknown-key"
	CheckWrongScope         = "wrong-scope"
	CheckWrongValue         = "wrong-value"
	CheckElseWithoutIf      = "else-without-if"
	CheckWrongNamespace     = "wrong-namespace"
	CheckMisplacedEntryMode = "misplaced-entry-mode"
	CheckParameterMismatch  = "parameter-not-used-or-not-set"
)

// Category classifies a statement's key or value for semantic syntax coloring.
type Category string

// Category token constants matching the editor's semantic token legend and term.* labels.
const (
	CategoryNone        Category = ""
	CategoryConditional Category = "conditional"
	CategoryLogic       Category = "logic"
	CategoryControlFlow Category = "control_flow"
	CategoryFormulaStep Category = "formula_step"
	CategoryIterator    Category = "iterator"
	CategoryEffect      Category = "effect"
	CategoryTrigger     Category = "trigger"
	CategoryEventTarget Category = "event_target"
	CategoryField       Category = "field"
	CategoryArgument    Category = "argument"
	CategoryModifier    Category = "modifier"
	CategoryValue       Category = "value"
	CategoryDefinition  Category = "definition"
	CategoryReference   Category = "reference"
	CategoryParameter   Category = "parameter"
	CategoryConstant    Category = "constant"
	CategoryExpression  Category = "expression"
	CategoryScripted    Category = "scripted"
	CategoryDataCall    Category = "data_call"
	CategoryLead        Category = "lead"
)

// IsConstruct reports whether c is one of the four script construct categories.
func (c Category) IsConstruct() bool {
	return c == CategoryConditional || c == CategoryLogic ||
		c == CategoryControlFlow || c == CategoryFormulaStep
}

// IsSymbol reports whether c is an effect, trigger or iterator category.
func (c Category) IsSymbol() bool {
	return c == CategoryEffect || c == CategoryTrigger || c == CategoryIterator
}

// Copy is one writing of a definition key in a file.
type Copy struct {
	Database  string      `json:"database"`
	Name      string      `json:"name"`
	Span      jomini.Span `json:"span"`
	Statement int32       `json:"statement"`
	Mode      string      `json:"mode"`
	Priority  int         `json:"priority"`
	Local     bool        `json:"local"`
	Alias     bool        `json:"alias"`
	Sets      bool        `json:"sets"`
}

// IsOwn reports whether c defines an entry in its own right rather than an alias, setup block or
// dynamic runtime variable.
func (c *Copy) IsOwn() bool {
	return !c.Alias && !c.Sets && !slices.Contains(DynamicDatabases, c.Database)
}

// ToReference returns a reference to the definition c writes, at c's key.
func (c *Copy) ToReference() Reference {
	return Reference{Database: c.Database, Name: c.Name, Span: c.Span}
}

// Reference is one occurrence in a statement's key or value that refers to a definition key.
type Reference struct {
	Database        string      `json:"database"`
	Name            string      `json:"name"`
	Span            jomini.Span `json:"span"`
	Caller          string      `json:"caller,omitempty"`
	Inferred        bool        `json:"inferred,omitempty"`
	Literal         bool        `json:"literal,omitempty"`
	MustBeReadFirst bool        `json:"mustBeReadFirst,omitempty"`
	Picture         PictureKind `json:"picture,omitempty"`
}

// ToID formats r as "database:key".
func (r Reference) ToID() string {
	return r.Database + ":" + r.Name
}

// ParseID returns the reference that ToID formatted.
func ParseID(id string) Reference {
	database, name, _ := strings.Cut(id, ":")

	return Reference{Database: database, Name: name}
}

// DescribeReference returns a diagnostic facts map naming reference's key and database key.
func DescribeReference(reference Reference) map[string]string {
	return map[string]string{
		"name":     reference.Name,
		"database": reference.Database,
	}
}

// SavedScope records one scope saved earlier in a definition via save_scope_as or a sister effect.
type SavedScope struct {
	Key   string `json:"key"`
	Scope string `json:"scope"`
}

// Document holds a parsed and walked script, GUI or localization file.
type Document struct {
	File         game.File
	Tree         *jomini.Tree
	Entries      *loc.File
	Records      []Record
	EntryRecords []Record
	Diagnostics  []jomini.Diagnostic
}

// FindDefinition returns the last copy that d writes, in its first count statements, of the
// definition reference names, or nil.
func (d Document) FindDefinition(reference Reference, count int) *Copy {
	for position := count - 1; position >= 0; position-- {
		record := &d.Records[position]
		if record.Defines && record.Definition.Database == reference.Database &&
			record.Definition.Name == reference.Name {
			return record.Definition
		}
	}

	return nil
}

// Record holds everything Walk resolved for one statement in a parsed Tree.
type Record struct {
	Field       *Spec
	Database    string
	Definition  *Copy
	Defines     bool
	References  []Reference
	Scope       string
	Root        string
	Previous    []string
	SavedScopes []SavedScope
	Path        []string
	Label       string
	Shape       Shape
	Conditional bool
	Preview     bool
	Category    Category
	Symbol      *Symbol
	Callee      *Symbol
	Construct   *Symbol
	ValueGroup  Category
	DataCall    *jomini.DataCall
	Iterates    bool
	DataContext string
	Namespaces  []int32
	Parent      *Record
}

// FindCaller returns the caller kind governing scripted calls inside r's block.
func (r *Record) FindCaller() string {
	return findRecordShape(r).Caller()
}

// FindArguments returns the argument Field map for sym inside r's block, uniting effect and
// trigger keys when r accepts both.
func (r *Record) FindArguments(sym *Symbol) *Spec {
	if sym == nil {
		return nil
	}

	if sym.Union != nil && r.TakesDatabase(EffectsDatabase) && r.TakesDatabase(TriggersDatabase) {
		return sym.Union
	}

	return sym.Field
}

// TakesEventTargets reports whether keys inside r's block may be event target chains.
func (r *Record) TakesEventTargets() bool {
	return r.TakesDatabase(EventTargetsDatabase)
}

// TakesDatabase reports whether keys inside r's block may resolve against database.
func (r *Record) TakesDatabase(database string) bool {
	return findRecordShape(r).TakesDatabase(database, r.holdsConditions())
}

func (r *Record) holdsConditions() bool {
	return r.Shape == ShapeTriggers || r.Shape == ShapeTriggerArguments ||
		(r.Conditional && !r.Shape.IsFormula())
}

// HoldsArguments reports whether r's block holds a symbol's arguments rather than child script.
func (r *Record) HoldsArguments() bool {
	return r.Category.IsSymbol() &&
		(r.Symbol == nil || (r.Symbol.Target == "" && !r.Symbol.Iterates))
}

// TakesWeightModifiers reports whether r's block accepts scripted modifiers (any block declaring a
// weight_modifier field, such as random and random_list cases).
func (r *Record) TakesWeightModifiers() bool {
	if r == nil || r.Field == nil {
		return false
	}

	mod := r.Field.Child("modifier")

	return mod != nil && mod.Shape == ShapeTriggers && mod.Child("factor") != nil
}

func findRecordShape(rec *Record) Shape {
	if rec == nil {
		return ShapeUnknown
	}

	return cmp.Or(rec.Shape, ShapeUnknown)
}

func findEnclosingShape(rec *Record) Shape {
	cur := findRecordShape(rec)

	return cur.Encloses(cur)
}

type walker struct {
	schema        *Schema
	tree          *jomini.Tree
	file          game.File
	records       []Record
	rel           string
	stem          string
	database      *Database
	fileDatabases []*Database
	declaring     map[string]string
	inline        map[string]*Symbol
	winners       map[string]*Symbol
	frames        []walkFrame
	savedScopes   []SavedScope
	diagnostics   []jomini.Diagnostic
}

type walkFrame struct {
	record   *Record
	label    string
	span     jomini.Span
	class    jomini.Class
	path     []string // the keys from the definition down, which end filePath
	filePath []string
}

type keyFit struct {
	category   Category
	field      *Spec
	symbol     *Symbol
	callee     *Symbol
	iterator   *Symbol
	shape      Shape
	observed   bool
	target     string
	chain      []ChainStep
	references []Reference
	symbolRefs []Reference
}

func (f keyFit) isEventTarget() bool {
	return f.symbol != nil && f.symbol.Database == EventTargetsDatabase
}

func (f keyFit) movesScope() bool {
	return f.iterator != nil ||
		(f.symbol != nil && (f.isEventTarget() || f.target != "" || f.symbol.Iterates))
}

const (
	tryCalls         = "calls"
	tryDeclared      = "declared"
	tryDocumented    = "documented" // a field of the definition itself
	tryObserved      = "observed"
	tryOwn           = "own"
	tryBareTargets   = "bare_targets"
	tryModifiers     = "modifiers"
	tryModifierTypes = "modifier_types"
	tryUnknown       = "unknown"
)

var (
	effectOrder = []string{
		tryCalls, tryDeclared, EffectsDatabase, tryObserved, tryBareTargets, tryUnknown,
	}
	formulaOrder = []string{
		tryCalls, tryDeclared, EffectsDatabase, TriggersDatabase, tryObserved, EventTargetsDatabase,
		tryUnknown,
	}
)

// searchOrders holds what a key is tried as in a block of each shape, the first that fits winning.
var searchOrders = map[Shape][]string{
	ShapeFields:     {tryOwn},
	ShapeParameters: {tryOwn},
	ShapeWidgets:    {tryCalls, tryOwn, tryUnknown},
	ShapeModifiers:  {tryModifiers, tryDeclared, tryObserved, tryModifierTypes},
	ShapeChoice:     nil,
	ShapeTriggers: {
		tryCalls, tryDeclared, TriggersDatabase, tryObserved, EventTargetsDatabase, tryUnknown,
	},
	ShapeTriggerArguments: {
		tryCalls, tryDeclared, TriggersDatabase, tryObserved, tryBareTargets, tryUnknown,
	},
	ShapeEffects:         effectOrder,
	ShapeEffectArguments: effectOrder,
	ShapeFormula:         formulaOrder,
	ShapeWeight:          formulaOrder,
	ShapeArguments:       formulaOrder,
	ShapeSetup: {
		tryDeclared, tryDocumented, tryCalls, EffectsDatabase, tryObserved, EventTargetsDatabase,
		tryUnknown,
	},
	ShapeUnknown: {
		tryCalls, tryDeclared, EffectsDatabase, TriggersDatabase, EventTargetsDatabase, tryOwn,
		tryUnknown,
	},
}

var eventRunOrder = []string{
	"trigger", "on_trigger_fail", "weight_multiplier", "immediate", "option", "after",
}

// Walk resolves every statement in tree for file, returning one Record per statement (index 0 for
// the file itself) and all file-level diagnostics.
func (s *Schema) Walk(
	tree *jomini.Tree, file game.File, records []Record,
) ([]Record, []jomini.Diagnostic) {
	w := s.newWalker(tree, file, records)
	w.walkChildren(0, 1)
	w.judgeScriptedCalls()

	return w.records, w.diagnostics
}

// WalkDeclarations walks only top-level declarations and parameterized scripted bodies needed to
// index callable definitions before a full walk. It writes no record of what it skips, so records
// are nil or come from ClearRecords.
func (s *Schema) WalkDeclarations(
	tree *jomini.Tree, file game.File, records []Record,
) []Record {
	w := s.newWalker(tree, file, records)
	if w.startsParameterizedBody(&w.records[0]) {
		w.walkChildren(0, 1)
	} else {
		w.walkDeclared(0, 1)
	}

	return w.records
}

// ClearRecords empties records for the next walk, so that they hold no text of the file walked. It
// returns nil for more records than are worth keeping.
func ClearRecords(records []Record) []Record {
	const maxKept = 1 << 14
	if cap(records) > maxKept {
		return nil
	}

	for pos := range records {
		references := records[pos].References
		clear(references[:cap(references)])
		records[pos] = Record{References: references[:0]}
	}

	return records
}

func (s *Schema) newWalker(tree *jomini.Tree, file game.File, records []Record) *walker {
	mods := s.loadDeclared()
	if mods == nil {
		mods = &modDeclared{}
	}

	if cap(records) < len(tree.Statements) {
		records = make([]Record, len(tree.Statements))
	}

	records = records[:len(tree.Statements)]
	rel := file.StageRelativePath()
	w := &walker{
		schema:  s,
		tree:    tree,
		file:    file,
		records: records,
		rel:     rel,
		stem:    strings.TrimSuffix(path.Base(rel), path.Ext(rel)),
		inline:  make(map[string]*Symbol),
		winners: mods.winners,
	}

	if file.Format.IsScript() || file.Format == game.FormatTable {
		w.fileDatabases = s.FindDatabases(file)
		if len(w.fileDatabases) > 0 {
			w.database = w.fileDatabases[0]
		}
	}

	root := &records[0]
	*root = Record{Shape: ShapeUnknown, References: root.References[:0]}
	if file.Format == game.FormatGUI {
		root.Shape = ShapeWidgets
		if typesDB := s.Databases[GUITypesDatabase]; typesDB != nil {
			root.Field = typesDB.Field
		}
	}

	w.frames = []walkFrame{{record: root}}

	db := w.database
	if db == nil {
		return w
	}

	if db.IsKeyless() {
		root.Database, root.Field, root.Shape = db.Name, db.Field, w.findDefinitionShape(db)
	}

	if db.Facts.Kind == KindEvent {
		w.declaring = s.InlineDatabases
		w.declareInline()
	}

	isWhole := db.Facts.Key.Kind == facts.KeyFileName || db.Facts.Key.Kind == facts.KeyFileNameFrom
	if isWhole && len(tree.Statements) > 1 {
		w.resolveDefinition(root, Copy{
			Database: db.Name,
			Name:     w.stem,
			Sets:     db.HasSets(),
		})
	}

	return w
}

func (w *walker) declareInline() {
	var bodies []int32
	for stmt := range w.tree.Children(0) {
		if w.tree.Text(w.tree.Statements[stmt].Key) == EventNamespaceKey {
			w.records[0].Namespaces = append(w.records[0].Namespaces, stmt)
		}

		label, _, _ := w.findLabel(w.tree.Statements[stmt])
		if owner := w.schema.Databases[w.declaring[w.findLead(stmt)]]; owner != nil && label != "" {
			w.inline[label], _ = w.schema.makeScripted(owner, label, w.tree, stmt)
			bodies = append(bodies, stmt)
		}
	}

	for _, stmt := range bodies {
		w.walkStatement(stmt, 1)
		scripted := w.inline[w.records[stmt].Label]
		for pos := stmt + 1; pos < w.tree.Statements[stmt].Last; pos++ {
			w.schema.typeSymbolParameters(scripted, listTypings(w.tree, pos, &w.records[pos]))
		}
	}

	w.savedScopes, w.diagnostics = nil, nil
}

func (w *walker) walkChildren(parent int32, depth int) {
	var order []string
	holder := w.frames[depth-1].record
	if db := w.schema.Databases[holder.Database]; db != nil &&
		holder.Defines && holder.Category == CategoryDefinition && db.Facts.Kind == KindEvent {
		order = eventRunOrder
	}

	if len(order) == 0 {
		for child := range w.tree.Children(parent) {
			w.walkStatement(child, depth)
		}

		return
	}

	rank := func(child int32) int {
		label, _, _ := w.findLabel(w.tree.Statements[child])
		if pos := slices.Index(order, label); pos >= 0 {
			return pos
		}

		return len(order)
	}

	children := slices.Collect(w.tree.Children(parent))
	slices.SortStableFunc(children, func(a, b int32) int { return cmp.Compare(rank(a), rank(b)) })
	for _, child := range children {
		w.walkStatement(child, depth)
	}
}

func (w *walker) walkStatement(stmt int32, depth int) {
	w.resolve(stmt, depth)
	if w.tree.Statements[stmt].IsBlock() {
		w.walkChildren(stmt, depth+1)
	}
}

func (w *walker) walkDeclared(parent int32, depth int) {
	for child := range w.tree.Children(parent) {
		rec := w.resolve(child, depth)
		switch {
		case !w.tree.Statements[child].IsBlock():

		case w.startsParameterizedBody(rec):
			w.walkChildren(child, depth+1)

		case !rec.Defines && depth <= 2:
			w.walkDeclared(child, depth+1)
		}
	}
}

func (w *walker) startsParameterizedBody(rec *Record) bool {
	if !rec.Defines || rec.Category != CategoryDefinition || rec.Definition.Local {
		return false
	}

	db := w.schema.Databases[rec.Definition.Database]

	return db != nil && db.Parameters
}

func (w *walker) resolve(stmt int32, depth int) *Record {
	if len(w.frames) <= depth {
		w.frames = append(w.frames, walkFrame{})
	}

	rec := &w.records[stmt]
	w.frames[depth].record = rec
	parent := w.frames[depth-1].record
	*rec = Record{
		Parent:      parent,
		Database:    parent.Database,
		Definition:  parent.Definition,
		Scope:       parent.Scope,
		Root:        parent.Root,
		Previous:    parent.Previous,
		SavedScopes: w.savedScopes,
		Conditional: parent.holdsConditions(),
		Preview:     parent.Preview,
		DataContext: parent.DataContext,
		References:  rec.References[:0],
	}

	label, span, class := w.findLabel(w.tree.Statements[stmt])
	w.frames[depth].label, w.frames[depth].span, w.frames[depth].class = label, span, class
	w.frames[depth].filePath = w.frames[depth-1].filePath
	if label != "" {
		w.frames[depth].filePath = slices.Concat(w.frames[depth-1].filePath, []string{label})
	}

	definition, defines := w.findDefinition(stmt, depth)
	if defines {
		w.resolveDefinition(rec, definition)
		w.judgeEntryMode(definition)
	} else {
		w.judgeWrapperEntryMode(depth)
		w.resolveStatement(rec, stmt, depth)
	}

	rec.Path, rec.Label = w.frames[depth-1].path, label
	w.frames[depth].path = rec.Path
	if label != "" {
		filePath := w.frames[depth].filePath
		w.frames[depth].path = filePath[len(filePath)-len(rec.Path)-1:]
	}

	if defines && w.database != nil && definition.Database == w.database.Name {
		w.frames[depth].path = nil
	}

	w.updateGUIDataContext(rec, parent, stmt)
	w.lookupValue(rec, stmt, depth)
	markInferredReferences(rec.References)
	w.judgeValue(rec, stmt)
	w.judgeDate(rec, stmt)

	return rec
}

func (w *walker) updateGUIDataContext(rec, parent *Record, stmt int32) {
	if w.file.Format != game.FormatGUI || !w.tree.Statements[stmt].IsBlock() {
		return
	}

	child, writes := w.tree.FindChild(stmt, GUIContextKey)
	if writes {
		rec.DataContext = ""
		if dataCall, ok := w.tree.ParseBracketed(w.tree.Statements[child].Value); ok {
			rec.DataContext = w.schema.ResolveDataContext(dataCall, parent.DataContext)
		}

		return
	}

	if rec.Callee != nil && rec.Callee.DataContext != nil {
		rec.DataContext = w.schema.ResolveDataContext(*rec.Callee.DataContext, parent.DataContext)
	}
}

func (w *walker) findLabel(current jomini.Statement) (string, jomini.Span, jomini.Class) {
	var span jomini.Span
	var class jomini.Class
	switch {
	case !current.Key.IsEmpty():
		span, class = current.Key, current.KeyClass

	case !current.Tag.IsEmpty() && current.IsBlock():
		span, class = current.Tag, current.TagClass

	default:
		return "", jomini.Span{}, jomini.ClassNone
	}

	span = w.tree.UnquotedSpan(span)

	return w.tree.Text(span), span, class
}

func (w *walker) resolveDefinition(rec *Record, definition Copy) {
	db := w.schema.Databases[definition.Database]
	*rec = Record{
		Parent:     rec.Parent,
		Database:   definition.Database,
		Definition: &definition,
		Defines:    true,
		Category:   CategoryDefinition,
		Shape:      w.findDefinitionShape(db),
		References: rec.References[:0],
	}
	if db != nil {
		rec.Field = db.Field
	}

	rec.Root = w.findRootScope(db, definition)
	rec.Scope = rec.Root
	if definition.IsOwn() {
		w.savedScopes = nil
	}
}

func (w *walker) findDefinitionShape(db *Database) Shape {
	if w.file.Format == game.FormatGUI {
		return ShapeWidgets
	}

	if db == nil || db.Field == nil || db.Field.Shape == ShapeUnknown {
		return ShapeFields
	}

	return cmp.Or(db.Field.Shape, ShapeFields)
}

func (w *walker) findRootScope(db *Database, definition Copy) string {
	if db == nil {
		return ""
	}

	if scope, hasRole := w.findRoleRootScope(db, definition.Statement); hasRole {
		return scope
	}

	if db.Facts.Kind == KindOnAction {
		if sym := db.Symbols[definition.Name]; sym != nil {
			return sym.Target
		}
	}

	if db.Field != nil && db.Field.Scope != "" && w.schema.IsScope(db.Field.Scope) {
		return db.Field.Scope
	}

	return ""
}

func (w *walker) findRoleRootScope(db *Database, stmt int32) (string, bool) {
	if db.Facts.StartScope == "" {
		return "", false
	}

	val, hasVal := w.tree.FindChildValue(stmt, db.Facts.StartScope)
	if !hasVal {
		fallback, _ := db.LookupStartScope("")

		return fallback, fallback != ""
	}

	if mapped, ok := db.LookupStartScope(val); ok {
		return mapped, true
	}

	if w.schema.IsScope(val) {
		return val, true
	}

	return "", true
}

func (w *walker) resolveStatement(rec *Record, stmt int32, depth int) {
	parent := w.frames[depth-1].record
	current := w.tree.Statements[stmt]
	label, span := w.frames[depth].label, w.frames[depth].span
	lead := w.findLead(stmt)

	switch {
	case w.file.Format == game.FormatGUI && label == GUIBlockCalls && !current.Tag.IsEmpty():
		tagSpan := w.tree.UnquotedSpan(current.Tag)
		w.resolveLead(rec, label, w.tree.Text(tagSpan), tagSpan)
		rec.Shape, rec.Field, rec.Scope = parent.Shape, parent.Field, parent.Scope

	case w.file.Format == game.FormatGUI && lead == GUIBlockCalls:
		w.resolveLead(rec, lead, label, span)
		rec.Shape, rec.Field, rec.Scope = parent.Shape, parent.Field, parent.Scope

	case label != "":
		w.resolveKey(rec, stmt, depth)
		w.resolveLead(rec, lead, label, span)

	case current.IsBlock():
		rec.Shape, rec.Field, rec.Scope = parent.Shape, parent.Field, parent.Scope

	case current.IsListed():
		rec.Field = parent.Field
		if parent.Field != nil && parent.Field.ElementDatabase != "" &&
			w.schema.Databases[parent.Field.ElementDatabase] != nil {
			rec.Field = &Spec{
				Source:    parent.Field.Source,
				ValueKind: ValueReference,
				Database:  parent.Field.ElementDatabase,
			}
		}
	}

	w.judgeUnexplained(rec, stmt)
}

func (w *walker) findLead(stmt int32) string {
	leadStmt, ok := w.tree.FindLead(stmt)
	if !ok {
		return ""
	}

	text := w.tree.Text(w.tree.Statements[leadStmt].Value)
	if !w.isLead(text) {
		return ""
	}

	return text
}

func (w *walker) isLead(text string) bool {
	if w.file.Format != game.FormatGUI {
		return w.declaring[text] != ""
	}

	_, declares := guiDeclaringLeads[text]

	return declares || text == "types" || len(w.schema.Callees[text]) > 0
}

func (w *walker) resolveLead(rec *Record, lead, label string, span jomini.Span) {
	for _, database := range w.schema.Callees[lead] {
		rec.References = append(rec.References, Reference{
			Database: database,
			Name:     label,
			Span:     span,
			Caller:   lead,
		})
	}

	if lead != "" && len(w.schema.Callees[lead]) > 0 {
		rec.Category = CategoryScripted
	}
}

func (w *walker) resolveKey(rec *Record, stmt int32, depth int) {
	parent := w.frames[depth-1].record
	key, span, class := w.frames[depth].label, w.frames[depth].span, w.frames[depth].class

	if class == jomini.ClassParameter {
		rec.Category, rec.Shape, rec.Scope = CategoryParameter, ShapeUnknown, ""

		return
	}

	step, calledSym, isCall := w.schema.findStatementCall(w.tree, stmt)
	if isCall {
		key, span, class = step.Text, step.Span, jomini.Classify(step.Text)
	}

	current := w.tree.Statements[stmt]
	block := current.IsBlock()
	construct := w.schema.LookupConstruct(parent, key, block)

	op := w.tree.Text(current.Op)
	hasComparison := block && op != "" && op != "=" && op != "?="
	fit, fits := w.findKeyFit(parent, construct, key, span, class, block, isCall)
	w.applyKeyFit(rec, parent, fit, fits, construct, key, hasComparison)
	if construct == nil {
		rec.References = append(rec.References, fit.references...)
		w.judgeScope(parent, fit, depth, isCall)
	} else {
		w.judgeAfter(parent, construct, stmt)
	}

	if fit.isEventTarget() && (!block || hasComparison) {
		steps := jomini.Steps(key, span.Start)
		if svRef, ok := w.findScriptValueReference(rec, steps, class, current.Key != span); ok {
			rec.References = append(rec.References, svRef)
		}
	}

	rec.References = append(rec.References, fit.symbolRefs...)
	if isCall {
		calledSym = cmp.Or(rec.Symbol, calledSym)
		rec.References = append(rec.References,
			w.listArgumentReferences(calledSym, parent.FindArguments(calledSym), step.Arguments[0])...)
	}

	w.applyConstructField(rec, parent, construct, key, class)
	w.resolveDefinedValueName(rec, stmt, depth)
}

func (w *walker) applyConstructField(
	rec, parent *Record, construct *Symbol, key string, class jomini.Class,
) {
	if construct == nil {
		return
	}

	if construct.Kind == SymbolFormulaStep {
		if rec.Field == nil && construct.Field != nil {
			rec.Field = construct.Field
		}

		return
	}

	if rec.Field != nil {
		return
	}

	if construct.Field != nil {
		rec.Field = construct.Field

		return
	}

	rec.Field = parent.Field.MatchChild(key, class)
	if rec.Field == nil && parent.Symbol != nil {
		rec.Field = parent.Symbol.Field.Child(key)
	}
}

func (w *walker) findKeyFit(
	parent *Record, construct *Symbol, key string, span jomini.Span,
	class jomini.Class, block, isCall bool,
) (keyFit, bool) {
	if construct != nil && !strings.EqualFold(construct.Key, key) {
		return keyFit{}, false
	}

	parentShape := findRecordShape(parent)
	if parentShape == ShapeFields && parent.Symbol != nil && parent.Symbol.Kind == SymbolEffect {
		// An effect block typed as { <fields> } (such as create_character) still executes scope-
		// saving effects like save_scope_as inside it.
		if eff := w.schema.LookupSymbol(EffectsDatabase, key); eff != nil {
			if _, defines := eff.Field.DefinedDatabase(); defines {
				return w.trySymbolDatabase(EffectsDatabase, parent, key, span, true)
			}
		}
	}

	for _, stepKind := range searchOrders[parentShape] {
		if construct != nil && stepKind != EffectsDatabase && stepKind != TriggersDatabase {
			continue
		}

		fit, ok := w.trySymbolFit(stepKind, parent, key, span, class, block, isCall)
		if !ok {
			continue
		}

		if construct == nil && w.schema.IsIterator(fit.symbol) {
			fit.iterator, _, _ = w.schema.MatchIterator(key)
		}

		return fit, true
	}

	return keyFit{}, false
}

func (w *walker) trySymbolFit(
	stepKind string, parent *Record, key string, span jomini.Span,
	class jomini.Class, block, isCall bool,
) (keyFit, bool) {
	switch stepKind {
	case tryCalls:
		return w.tryScriptedCall(parent, key, span)

	case tryDeclared, tryObserved:
		child := parent.Field.NumberChild(key, class)
		isObserved := child != nil && child.Source.Kind == facts.SourceCounted
		if child == nil || child.Source.Kind == 0 || isObserved != (stepKind == tryObserved) {
			return keyFit{}, false
		}

		fit := makeFieldFit(parent, child, key, span)
		fit.observed = isObserved

		return fit, true

	case tryDocumented:
		db := w.schema.Databases[parent.Database]
		if !db.DeclaresField(nil, key) {
			return keyFit{}, false
		}

		return makeFieldFit(parent, cmp.Or(parent.Field.Child(key), db.Field.Child(key)), key, span), true

	case tryOwn:
		child := parent.Field.MatchChild(key, class)
		if child == nil {
			return keyFit{}, false
		}

		return makeFieldFit(parent, child, key, span), true

	case tryModifiers, tryModifierTypes:
		return w.tryModifier(stepKind, parent, key, span, class)

	case tryUnknown:
		return w.tryUnknownKey(parent, key, span, class, block, isCall)

	case EventTargetsDatabase, tryBareTargets:
		isPlain := stepKind == tryBareTargets && !block && !strings.ContainsAny(key, ":.")
		targetSym := w.schema.FindEventTarget(key)
		if isPlain || targetSym == nil {
			return keyFit{}, false
		}

		return w.makeEventTargetFit(targetSym, parent, key, span), true
	}

	return w.trySymbolDatabase(stepKind, parent, key, span, false)
}

func (w *walker) tryScriptedCall(parent *Record, key string, span jomini.Span) (keyFit, bool) {
	callee, caller, ok := w.findCalledSymbol(parent.FindCaller(), key)
	if !ok && parent.TakesWeightModifiers() {
		callee, caller, ok = w.findCalledSymbol(CallModifier, key)
	}

	if !ok {
		return keyFit{}, false
	}

	fit := keyFit{category: CategoryScripted, field: callee.Field, callee: callee}
	db := w.schema.Databases[callee.Database]
	if caller == GUITagCalls {
		fit.shape = ShapeWidgets
		db = cmp.Or(db, w.schema.Databases[GUITypesDatabase])
	}

	if fit.field == nil && db != nil {
		fit.field = db.Field
	}

	if callee.Field != nil && caller != GUITagCalls {
		fit.shape = ShapeParameters
	}

	if callee.Database != "" {
		fit.references = []Reference{{
			Database: callee.Database,
			Name:     key,
			Span:     span,
			Caller:   caller,
		}}
	}

	return fit, true
}

func (w *walker) findCalledSymbol(caller, key string) (*Symbol, string, bool) {
	if scripted, ok := w.inline[key]; ok {
		db := w.schema.Databases[scripted.Database]
		if db != nil && len(db.Callers) > 0 && (caller == AnyCall || slices.Contains(db.Callers, caller)) {
			return scripted, db.Callers[0], true
		}
	}

	if caller == AnyCall {
		return w.schema.findScripted(w.winners, key, w.file.Format)
	}

	callee := w.schema.lookupCall(w.winners, caller, key)
	if callee == nil && caller == GUITagCalls {
		if typesDB := w.schema.Databases[GUITypesDatabase]; typesDB != nil {
			callee = typesDB.Symbols[key]
		}
	}

	return callee, caller, callee != nil && caller != ""
}

func makeFieldFit(parent *Record, field *Spec, key string, span jomini.Span) keyFit {
	category := CategoryField
	if parent != nil && parent.HoldsArguments() {
		category = CategoryArgument
	}

	fit := keyFit{category: category, field: field}
	if parent.Field == nil || (field != nil && (field.Source.Kind == facts.SourceDumps || field.Plain)) {
		return fit
	}

	if keysDB := parent.Field.KeysDatabase; keysDB != "" {
		fit.references = []Reference{{
			Database: keysDB,
			Name:     key,
			Span:     span,
			Inferred: parent.Field.KeysInferred || !parent.Field.Source.CanAccuse(),
		}}
	}

	return fit
}

func (w *walker) tryModifier(
	stepKind string, parent *Record, key string, span jomini.Span, class jomini.Class,
) (keyFit, bool) {
	isListed := stepKind == tryModifiers
	typesDB := w.schema.ModifierTypes
	if (isListed && !w.schema.DeclaresModifier(key)) ||
		(!isListed && (typesDB == "" || !class.IsIdentifier())) {
		return keyFit{}, false
	}

	field := parent.Field.Child(key)
	if declared := w.schema.LookupScripted(w.winners, typesDB, key); declared != nil {
		field = declared.Field
	}

	if typesDB == "" {
		fit := makeFieldFit(parent, field, key, span)
		fit.category = CategoryModifier

		return fit, true
	}

	fit := keyFit{category: CategoryModifier, field: field}
	if !isListed {
		fit.category = CategoryReference
	}

	fit.references = []Reference{{Database: typesDB, Name: key, Span: span, Inferred: isListed}}

	return fit, true
}

func (w *walker) tryUnknownKey(
	parent *Record, key string, span jomini.Span, class jomini.Class, block, isCall bool,
) (keyFit, bool) {
	if !class.IsIdentifier() || class == jomini.ClassEventID ||
		(parent.Shape.IsFormula() && w.schema.LookupStep(key) != nil) {
		return keyFit{}, false
	}

	if isCall {
		if targetSym := w.schema.LookupEventTarget(key, true); targetSym != nil {
			return w.makeEventTargetFit(targetSym, parent, key, span), true
		}
	}

	caller := parent.FindCaller()
	if caller == GUITagCalls {
		if !block {
			return keyFit{category: CategoryField}, true
		}

		var guiField *Spec
		if typesDB := w.schema.Databases[GUITypesDatabase]; typesDB != nil {
			guiField = typesDB.Field
		}

		return keyFit{
			category: CategoryScripted,
			shape:    ShapeWidgets,
			field:    guiField,
			references: []Reference{{
				Database: GUITypesDatabase,
				Name:     key,
				Span:     span,
				Caller:   GUITagCalls,
				Inferred: true,
			}},
		}, true
	}

	fit := keyFit{category: CategoryScripted}
	if iterator, list, ok := w.schema.MatchIterator(key); ok && w.schema.Lists != "" {
		fit.iterator = iterator
		fit.references = []Reference{{Database: w.schema.Lists, Name: list, Span: span}}

		return fit, true
	}

	if caller == AnyCall {
		fit.references = []Reference{{Database: AnyCall, Name: key, Span: span, Caller: AnyCall}}

		return fit, true
	}

	for _, database := range w.schema.Callees[caller] {
		fit.references = append(fit.references, Reference{
			Database: database,
			Name:     key,
			Span:     span,
			Caller:   caller,
		})
	}

	return fit, true
}

func (w *walker) makeEventTargetFit(
	targetSym *Symbol, parent *Record, key string, span jomini.Span,
) keyFit {
	chain := w.schema.ResolveChain(key, parent, w.savedScopes)

	return keyFit{
		category:   CategoryEventTarget,
		symbol:     targetSym,
		field:      parent.Field,
		shape:      findEnclosingShape(parent),
		target:     chain[len(chain)-1].Scope,
		chain:      chain,
		references: w.listPrefixedReferences(jomini.Steps(key, span.Start)),
		symbolRefs: w.schema.listEventTargetReferences(key, span.Start),
	}
}

func (s *Schema) listEventTargetReferences(chain string, start int) []Reference {
	var refs []Reference
	for _, step := range jomini.Steps(chain, start) {
		span := step.Span
		if !step.Prefix.IsEmpty() {
			span = step.Prefix
		}

		sym := s.LookupEventTarget(chain[span.Start-start:span.End-start], !step.Prefix.IsEmpty())
		if sym != nil {
			refs = append(refs, Reference{
				Database: EventTargetsDatabase,
				Name:     sym.Key,
				Span:     span,
				Inferred: true,
			})
		}
	}

	return refs
}

func (w *walker) trySymbolDatabase(
	database string, parent *Record, key string, span jomini.Span, force bool,
) (keyFit, bool) {
	if !force && !parent.TakesDatabase(database) {
		return keyFit{}, false
	}

	sym := w.schema.LookupSymbol(database, key)
	starKeys := w.schema.FindStarKeys(database, key)
	if sym == nil && len(starKeys) > 0 {
		sym = starKeys[0]
		if iterator, _, ok := w.schema.MatchIterator(key); ok {
			plain := strings.TrimSuffix(iterator.Key, "*") + sym.Target
			sym = cmp.Or(w.schema.LookupSymbol(database, plain), sym)
		}
	}

	if sym == nil {
		return keyFit{}, false
	}

	category := CategoryEffect
	switch {
	case w.schema.IsIterator(sym):
		category = CategoryIterator
	case sym.Kind == SymbolTrigger:
		category = CategoryTrigger
	}

	fit := keyFit{
		category: category,
		symbol:   sym,
		field:    parent.FindArguments(sym),
		target:   sym.Target,
		symbolRefs: []Reference{{
			Database: sym.Database,
			Name:     sym.Key,
			Span:     span,
			Inferred: true,
		}},
	}

	switch {
	case findFieldBlockShape(fit.field) != "":

	case fit.field != nil && fit.field == sym.Union:
		fit.shape = ShapeUnknown

	case sym.Database == TriggersDatabase:
		fit.shape = ShapeTriggerArguments

	default:
		fit.shape = ShapeEffectArguments
	}

	lower := strings.ToLower(key)
	for _, starKey := range starKeys {
		start, end, _ := starKey.findStar(lower)
		for _, dbName := range starKey.StarDatabases {
			fit.references = append(fit.references, Reference{
				Database: dbName,
				Name:     key[start:end],
				Span:     jomini.Span{Start: span.Start + start, End: span.Start + end},
			})
		}
	}

	return fit, true
}

func findFieldBlockShape(field *Spec) Shape {
	switch {
	case field == nil:
		return ""

	case field.Shape != "":
		return field.Shape

	case field.TakesScriptValues:
		return ShapeFormula
	}

	return ""
}

func (w *walker) applyKeyFit(
	rec, parent *Record, fit keyFit, fits bool, construct *Symbol, key string, hasComparison bool,
) {
	rec.Field, rec.Category = fit.field, fit.category
	rec.Symbol, rec.Callee = fit.symbol, fit.callee
	rec.Iterates = fit.iterator != nil
	if construct != nil {
		rec.Field = cmp.Or(construct.Field, parent.Field)
		rec.Construct, rec.Category = construct, Category(construct.Kind)
		rec.Preview = rec.Preview || construct.Preview
	}

	rec.Shape = resolveBlockShape(parent, fit, fits, construct, hasComparison)
	rec.Scope = w.resolveBlockScope(rec, parent, fit, fits, construct, key)
	if fit.movesScope() {
		rec.Previous = slices.Concat([]string{parent.Scope}, parent.Previous)
	}
}

func resolveBlockShape(
	parent *Record, fit keyFit, fits bool, construct *Symbol, hasComparison bool,
) Shape {
	parentShape := findRecordShape(parent)
	switch {
	case hasComparison:
		return ShapeFormula

	case fit.iterator != nil && parentShape.IsFormula():
		return parentShape

	case fit.iterator != nil:
		if strings.HasPrefix(fit.iterator.Key, "any_") {
			return ShapeTriggers
		}

		return ShapeEffects

	case construct != nil && construct.Field != nil && construct.Field.Shape == ShapeAround:
		return findEnclosingShape(parent)

	case construct != nil && construct.Field != nil && construct.Field.Shape != "":
		return construct.Field.Shape

	case fits:
		blockShape := cmp.Or(fit.shape, findFieldBlockShape(fit.field), ShapeUnknown)
		if blockShape == ShapeAround {
			return findEnclosingShape(parent)
		}

		return blockShape

	case parentShape == ShapeWidgets:
		return ShapeWidgets
	}

	return ShapeUnknown
}

func (w *walker) resolveBlockScope(
	rec, parent *Record, fit keyFit, fits bool, construct *Symbol, key string,
) string {
	hasShape := rec.Shape != "" && rec.Shape != ShapeUnknown
	isExplained := fits && !fit.observed
	isConstructBlock := construct != nil && construct.Field != nil && construct.Field.Shape != ""
	isArgument := parent.HoldsArguments() && parent.Field.Child(key) != nil
	isConditionalConstruct := construct != nil && construct.Kind == SymbolConditional

	switch {
	case rec.Shape == ShapeParameters:
		return ""

	case isArgument && !isConditionalConstruct:
		return ""

	case fit.movesScope() && w.schema.IsScope(fit.target):
		return fit.target

	case fit.movesScope():
		return ""

	case rec.Field != nil && rec.Field.Scope != "" && w.schema.IsScope(rec.Field.Scope):
		return rec.Field.Scope

	case hasShape && (isExplained || isConstructBlock):
		return parent.Scope
	}

	return ""
}

func (w *walker) judgeScope(parent *Record, fit keyFit, depth int, isCall bool) {
	eligible := parent.Shape == ShapeEffects || parent.Shape == ShapeTriggers
	if fit.symbol == nil || !eligible || parent.HoldsArguments() {
		return
	}

	key, span := w.frames[depth].label, w.frames[depth].span
	scope, isMoved := parent.Scope, len(parent.Previous) > 0
	if !fit.isEventTarget() {
		w.judgeSymbolScope(span, fit.symbol, scope, isMoved)

		return
	}

	if !isCall {
		steps := jomini.Steps(key, span.Start)
		for pos, step := range fit.chain {
			w.judgeSymbolScope(steps[pos].Span, step.Symbol, scope, isMoved)
			scope, isMoved = step.Scope, true
		}
	}
}

func (w *walker) judgeSymbolScope(span jomini.Span, sym *Symbol, scope string, isMoved bool) {
	if sym == nil || len(sym.Scopes) == 0 || scope == "" || !isMoved ||
		slices.Contains(sym.Scopes, scope) {
		return
	}

	name := w.tree.Text(span)
	allowed := strings.Join(sym.Scopes, ", ")
	diag := jomini.MakeDiagnostic(CheckWrongScope, span, sym.Source, name, allowed, scope)
	diag.Facts = DescribeReference(Reference{Name: name})
	diag.Facts["scope"] = scope
	diag.Facts["allowed"] = allowed
	w.diagnostics = append(w.diagnostics, diag)
}

func (w *walker) judgeAfter(parent *Record, construct *Symbol, stmt int32) {
	if len(construct.After) == 0 {
		return
	}

	current := w.tree.Statements[stmt]
	prev := stmt - 1
	for prev > current.Parent && w.tree.Statements[prev].Parent != current.Parent {
		prev = w.tree.Statements[prev].Parent
	}

	if prev > current.Parent &&
		slices.Contains(construct.After, strings.ToLower(w.tree.Unquoted(w.tree.Statements[prev].Key))) {
		return
	}

	keyText := w.tree.Unquoted(current.Key)
	for holder := parent; holder != nil; holder = holder.Parent {
		// Vic3's progress_condition takes an else of its own, which may hold another.
		if declared := holder.Field.Child(keyText); declared != nil && declared.Source.Kind == facts.SourceFacts {
			return
		}

		if holder.Label != keyText {
			break
		}
	}

	firstAfter, secondAfter := construct.After[0], ""
	if len(construct.After) > 1 {
		secondAfter = construct.After[1]
	}

	diag := jomini.MakeDiagnostic(
		CheckElseWithoutIf,
		current.Key,
		construct.Source,
		keyText,
		firstAfter,
		secondAfter,
	)
	diag.Facts = DescribeReference(Reference{Name: keyText})
	diag.Facts["follows"] = JoinList(construct.After, "or")
	w.diagnostics = append(w.diagnostics, diag)
}

func (w *walker) resolveDefinedValueName(rec *Record, stmt int32, depth int) {
	current := w.tree.Statements[stmt]
	span := w.tree.UnquotedSpan(current.Value)
	label := w.tree.Text(span)
	if current.IsBlock() || label == "" || current.ValueClass == jomini.ClassParameter ||
		strings.HasPrefix(label, "[") {
		return
	}

	key, holder, parent := w.frames[depth].label, w.frames[depth-1].label, w.frames[depth-1].record
	targetDB, isNestedKey := w.schema.findSavedDatabase(holder, key)
	if definedDB, ok := rec.Field.DefinedDatabase(); ok {
		targetDB = definedDB
		isNestedKey = parent != nil && parent.HoldsArguments()
	} else if targetDB == "" && parent != nil && parent.Callee != nil {
		targetDB = parent.Callee.Saves[key]
		isNestedKey = true
	}

	if targetDB == "" || (targetDB == "dynasty_manager" && label == "random") {
		return
	}

	scope := ""
	if parent != nil && !isNestedKey && !parent.HoldsArguments() {
		scope = parent.Scope
	}

	def := Copy{Database: targetDB, Name: label, Span: span, Statement: stmt}
	if targetDB == SavedScopesDatabase {
		w.savedScopes = append(w.savedScopes, SavedScope{Key: label, Scope: scope})
	}

	rec.Definition, rec.Defines = &def, true
}

func (w *walker) judgeUnexplained(rec *Record, stmt int32) {
	current := w.tree.Statements[stmt]
	if rec.Defines || current.Key.IsEmpty() || rec.Category != CategoryNone || rec.Field != nil {
		return
	}

	label := w.tree.Unquoted(current.Key)
	if current.Parent == 0 && current.KeyClass == jomini.ClassEventID {
		if w.database == nil || w.database.Facts.Kind != KindEvent {
			return
		}

		var namespaces []string
		for _, decl := range rec.Parent.Namespaces {
			namespaces = append(namespaces, w.tree.Unquoted(w.tree.Statements[decl].Value))
		}

		nsText := cmp.Or(strings.Join(namespaces, ", "), "none")
		diag := jomini.MakeDiagnostic(CheckWrongNamespace, current.Key, facts.Certain, label, nsText)
		diag.Facts = DescribeReference(Reference{Database: w.database.Name, Name: label})
		diag.Facts["namespace"] = nsText
		w.diagnostics = append(w.diagnostics, diag)

		return
	}

	var src facts.Source
	holder := rec.Parent
	switch {
	case holder != nil && holder.Shape.IsFormula() && w.schema.LookupStep(label) != nil:
		// A weight's step stands in a formula, or a formula's in a weight.
		src = w.schema.LookupStep(label).Source

	// judgeScriptedCalls reports what a call gives and its scripted definition does not use.
	case rec.Definition == nil || w.schema.Databases[rec.Database] == nil ||
		!current.KeyClass.IsIdentifier() || holder == nil || holder.Defines ||
		holder.Field == nil || holder.Construct != nil || holder.Shape == ShapeUnknown ||
		holder.Shape == ShapeParameters ||
		!holder.Field.Source.CanAccuse() || holder.Field.SeenCount > 0:
		return

	default:
		src = holder.Field.Source
	}

	holderName := cmp.Or(holder.Label, w.schema.DescribeDefinition(rec.Database, false))
	diag := jomini.MakeDiagnostic(CheckUnknownKey, current.Key, src, label, holderName)
	diag.Facts = DescribeReference(Reference{Database: rec.Database, Name: label})
	w.diagnostics = append(w.diagnostics, diag)
}
