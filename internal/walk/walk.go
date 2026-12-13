// Package walk reads script with a schema: the one walk over a parsed file, which says what each
// statement is, what it refers to and what it defines; what files define for other files to call,
// and which copy of each the game keeps; and what script and data calls say, in words. It stands on
// schema, and on jomini, loc and files. Every feature that reads script reads the walk's answer.
//
// # Robustness
//
// Nothing here fails. A key the walk cannot read is held back, and its context says which
// schema.UnknownCause holds it.
package walk

import (
	"cmp"
	"maps"
	"path"
	"slices"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/schema"
)

// walk.go holds the one walk over a parsed file: what each statement's key is, the scope it runs
// in, and what the walk judges. value.go reads a statement's value, and definition.go what it
// defines.

// A Category is what a key or a value is. The editor colors by it.
type Category string

// The categories of a key or a value.
const (
	CategoryNone Category = ""

	// CategoryKeyword is a fixed word of the language, as if or limit.
	CategoryKeyword Category = "keyword"

	CategoryEffectOrTrigger Category = "effect-or-trigger"

	// CategoryEventTarget is an event target, or a chain of them, as root.father or scope:x.
	CategoryEventTarget Category = "event-target"

	// CategoryField is a key of the definition it is written in.
	CategoryField Category = "field"

	// CategoryDefinition is a key being defined, and CategoryReference a key that refers to a
	// definition.
	CategoryDefinition Category = "definition"
	CategoryReference  Category = "reference"

	// CategoryParameter is a parameter, as $KEY$, and CategoryConstant a constant, as @key.
	CategoryParameter Category = "parameter"
	CategoryConstant  Category = "constant"

	// CategoryCall is a key that calls a scripted definition, or a value that is a data call.
	CategoryCall Category = "call"

	// CategoryChoice is one of a fixed list of values, as an event's type.
	CategoryChoice Category = "choice"
)

// A Reference is a key that a key or a value refers to in a database.
type Reference struct {
	Database string `json:"database"`
	Key      string `json:"key"`

	// Span is the key alone, without quotes or an event target's prefix.
	Span jomini.Span `json:"span"`

	// Caller is where a call is made from: a block of triggers, effects or a value, or a GUI key.
	// It is "" for a key that is no call.
	Caller string `json:"caller,omitempty"`

	// Cause is why PMT does not report the key where nothing defines it, and "" where it does, or
	// where the game itself needs no definition.
	Cause schema.UnknownCause `json:"cause,omitempty"`

	// Inferred is whether the key is no mistake where nothing defines it: its database needs no
	// definition, script saves it, or Cause holds it back.
	Inferred bool `json:"inferred,omitempty"`

	// Literal is whether the game shows the key as written where nothing defines it.
	Literal bool `json:"literal,omitempty"`

	Picture schema.Picture `json:"picture,omitempty"`
}

// ToID returns the reference's database, a colon and its key.
func (r Reference) ToID() string {
	return r.Database + ":" + r.Key
}

// DescribeReference returns the facts of a finding about a key: the key, and in words what it is a
// key of.
func DescribeReference(reference Reference) map[string]string {
	return map[string]string{"key": reference.Key, "database": schema.DescribeDefinition(reference.Database)}
}

// A Finding is one thing the walk judged wrong in a file. Its severity and its sentence are its
// check's.
type Finding struct {
	Check CheckID
	Span  jomini.Span

	// Facts are what the finding is about, by key, as the key and, in words, its database.
	Facts map[string]string

	// Expected is what a value of the wrong type should have been. Only CheckValue's finding has
	// it.
	Expected schema.Expected
}

// A CheckID names one check the walk runs.
type CheckID string

// The checks the walk runs.
const (
	CheckUnknownKey CheckID = "unknown-key"
	CheckScope      CheckID = "wrong-scope"
	CheckValue      CheckID = "wrong-value"
	CheckDate       CheckID = "invalid-date"
	CheckFollows    CheckID = "else-without-if"
	CheckNamespace  CheckID = "wrong-namespace"
	CheckEntryMode  CheckID = "misplaced-mode"
	CheckArgument   CheckID = "unused-argument"
)

// A Document is one file parsed and walked. A script or GUI file has a context for each statement
// of its tree. A localization file has its localizations and a context for each, and a tree of its
// text alone whose Errors are the file's parse errors.
type Document struct {
	File files.File

	// ContentHash is the hash of the content the text was decoded from, as files.Text has it, or
	// jomini.HashText's of the text where no content holds it, as for unsaved text.
	ContentHash string

	Tree     *jomini.Tree
	Contexts []Context
	Findings []Finding

	Language             loc.Language
	Localizations        []loc.Localization
	LocalizationContexts []Context
}

// BuildDocument parses a file's text and walks it with the workspace's winners, as Walk takes
// them. A file that is neither script nor localization is parsed and not walked.
func BuildDocument(
	gameSchema *schema.Schema, file files.File, text files.Text, winners map[string]*schema.Definition,
) Document {
	document := Document{File: file, ContentHash: cmp.Or(text.ContentHash, jomini.HashText(text.Text))}
	if file.Format == files.FormatLocalization {
		var parseErrors []jomini.ParseError
		document.Language, document.Localizations, parseErrors = loc.Parse(text.Text, file.Path)
		document.Tree = &jomini.Tree{Text: text.Text, Errors: parseErrors, Lines: jomini.NewLines(text.Text)}
		document.LocalizationContexts = Localizations(gameSchema, document.Localizations)

		return document
	}

	document.Tree = jomini.Parse(text.Text)
	if file.Format.IsScript() {
		document.Contexts, document.Findings = Walk(gameSchema, document.Tree, file, winners, nil)
	}

	return document
}

// A Context is what the walk decided at one statement.
type Context struct {
	// Scopes are what script reaches inside the statement's block. A statement that moves no
	// scope has the scopes of the block around it.
	schema.Scopes

	// Parent is the context of the statement whose block holds this one. At the top of a file it
	// is the file's own context, whose Parent is nil.
	Parent *Context

	// Field is the field the key is, and nil for a key no source knows as one.
	Field *schema.Field

	// Database and Copy are the definition the statement makes or is written inside. They are ""
	// and nil outside any definition. Defines is whether the statement makes it.
	Database string
	Copy     *schema.Copy
	Defines  bool

	// References are the keys the key and the value refer to.
	References []Reference

	// Keys are the keys from the definition, or from the top of the file, down to the statement's
	// block. Key is the statement's key, or the tag of a block written with no key.
	Keys []string
	Key  string

	// Shape is what the statement's own block holds, and "" where it is not known.
	Shape schema.Shape

	// Conditional is whether the statement sits inside a block of triggers, so that a definition
	// of the dumps here must be a trigger. Preview is whether it sits in a block the game only
	// shows in the tooltip and never runs, as show_as_tooltip's.
	Conditional, Preview bool

	Category      Category
	ValueCategory Category

	// Definition is the effect, trigger or event target the key names, and Callee the scripted
	// definition it calls. Each is nil for none.
	Definition *schema.Definition
	Callee     *schema.Definition

	// DataCall is the data call the value writes, and Keyword the keyword the key is. Each is nil
	// for none.
	DataCall *jomini.DataCall
	Keyword  *schema.Keyword

	// Iterates is whether the key runs its block once for each item of a list, as every_vassal
	// does.
	Iterates bool

	// BaseType is the data type the data calls in a GUI block start from, and "" for none.
	BaseType string

	// Namespaces are the statements that declare an event namespace. Only the file's own context
	// has them.
	Namespaces []int32

	// Cause is why the walk holds back at the statement: why the scope or the shape of its block
	// is not known, else why its key or its value is not judged. A context whose scope is not
	// known only because the one around it is not takes that one's cause.
	Cause schema.UnknownCause
}

// FindCaller returns where a call in the statement's block is made from, which decides what it may
// call: the keyword's, as a random_list's branch sets, else the block shape's.
func (c *Context) FindCaller() string {
	if c.Keyword != nil && c.Keyword.Caller != "" {
		return c.Keyword.Caller
	}

	shapeRow, _ := schema.LookupShapeRow(c.findShape())

	return shapeRow.Caller
}

// FindArguments returns the keys an effect or a trigger takes in the statement's block. Where the
// block may hold an effect or a trigger and both have the key, they are the keys of both
// together.
func (c *Context) FindArguments(definition *schema.Definition) *schema.Field {
	switch {
	case definition == nil:
		return nil
	case definition.Both != nil && c.Takes(schema.DumpEffects) && c.Takes(schema.DumpTriggers):
		return definition.Both
	}

	return definition.Field
}

// TakesEventTargets reports whether a key in the statement's block may be an event target.
func (c *Context) TakesEventTargets() bool {
	return c.Takes(schema.DumpEventTargets) || c.Takes(schema.TakeBareEventTargets)
}

// Takes reports whether a key in the statement's block may be read as an effect, a trigger, an
// event target, or another of what the block's shape takes. An effect never fits inside a block
// of triggers.
func (c *Context) Takes(take string) bool {
	shapeRow, _ := schema.LookupShapeRow(c.findShape())

	return slices.Contains(shapeRow.Takes, take) && (take != schema.DumpEffects || !c.holdsConditions())
}

// holdsConditions reports whether the block is checked rather than run: it holds triggers, or
// sits inside a block of triggers and works out no number.
func (c *Context) holdsConditions() bool {
	return c.Shape == schema.ShapeTriggers || c.Shape == schema.ShapeTriggerArguments || c.Conditional && c.Shape != schema.ShapeValue
}

// holdsArguments reports whether the block holds an effect's or a trigger's arguments, as
// add_gold = { value = 10 } does. One that leads to a scope, or runs its block on a list, holds
// script instead.
func (c *Context) holdsArguments() bool {
	return c.Category == CategoryEffectOrTrigger &&
		(c.Definition == nil || c.Definition.Target == "" && !c.Definition.Iterates)
}

func (c *Context) isMath() bool {
	return c.Keyword != nil && c.Keyword.KeywordClass == schema.KeywordClassMath
}

// findShape returns what the block holds, ShapeUnknown where the walk did not decide it.
func (c *Context) findShape() schema.Shape {
	return cmp.Or(c.Shape, schema.ShapeUnknown)
}

// findEnclosing returns what a block inside this one holds where its key is an event target or a
// keyword such as if.
func (c *Context) findEnclosing() schema.Shape {
	shapeRow, _ := schema.LookupShapeRow(c.findShape())

	return cmp.Or(shapeRow.Encloses, c.findShape())
}

// Walk walks one parsed file. The winners are the scripted definitions the workspace's mods
// change, as LookupScripted takes them. It returns a context for each statement, the file's own
// first, and the findings of its checks. The contexts reuse the given slice where it is long
// enough, so a caller that walks many files keeps one.
func Walk(
	gameSchema *schema.Schema, tree *jomini.Tree, file files.File, winners map[string]*schema.Definition,
	contexts []Context,
) ([]Context, []Finding) {
	walker := newWalker(gameSchema, tree, file, winners, contexts)
	walker.walkChildren(0, 1)
	walker.judgeCalls()

	return walker.contexts, walker.findings
}

// walkDeclarations walks only what a file declares: its top statements, into a block that only
// holds definitions, and the whole body of a scripted definition that takes parameters and that
// other files can call. A statement it passes over has an empty context. The contexts reuse the
// given slice as Walk's do.
func walkDeclarations(
	gameSchema *schema.Schema, tree *jomini.Tree, file files.File, winners map[string]*schema.Definition,
	contexts []Context,
) []Context {
	walker := newWalker(gameSchema, tree, file, winners, contexts)
	for position := 1; position < len(walker.contexts); position++ {
		walker.contexts[position] = Context{References: walker.contexts[position].References[:0]}
	}

	if walker.startsBody(&walker.contexts[0]) {
		walker.walkChildren(0, 1)
	} else {
		walker.walkDeclared(0, 1)
	}

	return walker.contexts
}

// A walker is one walk over one file.
type walker struct {
	schema   *schema.Schema
	dialect  *schema.Dialect
	tree     *jomini.Tree
	file     files.File
	contexts []Context

	// stem is the file's name without its extension.
	stem string

	// database is the file's database, nil for none.
	database *schema.Database

	fileType schema.FileType

	// inlineDatabases are the schema's, in an events file, and nil in any other.
	inlineDatabases map[string]string

	// inline holds the definitions only this file can call: an events file's inline ones, and the
	// local ones of a GUI file walked so far.
	inline map[string]*schema.Definition

	winners map[string]*schema.Definition

	// frames holds what is kept of the statement last walked at each depth, frames[0] for the
	// file.
	frames []frame

	// saved are the scopes the current definition has saved so far.
	saved []schema.SavedScope

	findings []Finding
}

// A frame is what the walk keeps of the statement it last walked at one depth.
type frame struct {
	context    *Context
	key        string
	span       jomini.Span
	tokenClass jomini.TokenClass

	// keys are the keys from the definition, or from the top of the file, down to the statement's
	// own key: the Keys of the statements inside it.
	keys []string

	// holdsDefinitions is whether the statements inside it are definitions, as at the top of a
	// file and inside a block that only holds them.
	holdsDefinitions bool
}

// newWalker returns the walker of one file. Where the file's database names its one definition
// after the file, the file's own context holds it.
func newWalker(
	gameSchema *schema.Schema, tree *jomini.Tree, file files.File, winners map[string]*schema.Definition,
	contexts []Context,
) *walker {
	dialect, isSupported := schema.LookupDialect(gameSchema.Game)
	if !isSupported {
		dialect = &schema.Dialect{}
	}

	if cap(contexts) < len(tree.Statements) {
		contexts = make([]Context, len(tree.Statements))
	}

	contexts = contexts[:len(tree.Statements)]
	relativePath := file.PathBelowStage()
	fileType, _ := schema.LookupFileType(relativePath)
	walker := &walker{
		schema: gameSchema, dialect: dialect, tree: tree, file: file, contexts: contexts, fileType: fileType,
		stem:   strings.TrimSuffix(path.Base(relativePath), path.Ext(relativePath)),
		inline: map[string]*schema.Definition{}, winners: winners,
	}
	if file.Format == files.FormatScript || file.Format == files.FormatTable {
		walker.database, _ = gameSchema.FindDatabase(file)
	}

	root := &contexts[0]
	*root = Context{Shape: schema.ShapeUnknown, References: root.References[:0]}
	walker.frames = []frame{{context: root, holdsDefinitions: true}}

	if database := walker.database; database != nil {
		if database.Declaration.DatabaseType == schema.TypeEvent {
			walker.inlineDatabases = gameSchema.InlineDatabases
			walker.declareInline()
		}

		if database.Declaration.DefinedBy == schema.DefinedByFile && len(tree.Statements) > 1 {
			copied := schema.Copy{Database: database.Name, Key: walker.stem, Local: database.Declaration.Local}
			walker.resolveDefinition(root, copied)
		}
	}

	if !isSupported {
		root.Cause = schema.CauseUnsupportedGame
	}

	return walker
}

// declareInline reads the namespaces and the inline definitions an events file declares at its
// top. The games call an inline definition above where it is declared, so these are read before
// the walk. Each body is walked here to learn what its parameters take, and walked again with the
// file, where its calls of the definitions declared after it see what those take.
func (w *walker) declareInline() {
	var bodies []int32
	for statement := range w.tree.Children(0) {
		current := w.tree.Statements[statement]
		if w.tree.TextAt(current.Key) == schema.EventNamespaceKey {
			w.contexts[0].Namespaces = append(w.contexts[0].Namespaces, statement)
		}

		key, _, _ := w.findKey(current)
		if owner := w.schema.Databases[w.inlineDatabases[w.findLead(statement)]]; owner != nil && key != "" {
			w.inline[key], _ = makeScripted(owner, key, w.tree, statement)
			bodies = append(bodies, statement)
		}
	}

	for _, statement := range bodies {
		w.walkStatement(statement, 1)
		resolveParameters(w.schema, w.inline[w.contexts[statement].Key], w.tree, statement, w.contexts)
	}

	w.saved, w.findings = nil, nil
}

// walkChildren walks the statements inside one. A definition's are walked in the order the game
// runs its blocks, where its database gives one, so each block sees the scopes the earlier ones
// saved.
func (w *walker) walkChildren(parent int32, depth int) {
	var order []string
	holder := w.frames[depth-1].context
	if database := w.schema.Databases[holder.Database]; database != nil && holder.Defines &&
		holder.Category == CategoryDefinition {
		order = database.Declaration.RunOrder
	}

	if len(order) == 0 {
		for child := range w.tree.Children(parent) {
			w.walkStatement(child, depth)
		}

		return
	}

	rank := func(child int32) int {
		key, _, _ := w.findKey(w.tree.Statements[child])
		if position := slices.Index(order, key); position >= 0 {
			return position
		}

		return len(order)
	}

	children := slices.Collect(w.tree.Children(parent))
	slices.SortStableFunc(children, func(first, second int32) int { return cmp.Compare(rank(first), rank(second)) })

	for _, child := range children {
		w.walkStatement(child, depth)
	}
}

func (w *walker) walkStatement(statement int32, depth int) {
	w.resolve(statement, depth)
	if w.tree.Statements[statement].IsBlock() {
		w.walkChildren(statement, depth+1)
	}
}

// walkDeclared walks the statements inside one as walkDeclarations does.
func (w *walker) walkDeclared(parent int32, depth int) {
	for child := range w.tree.Children(parent) {
		context := w.resolve(child, depth)
		switch {
		case !w.tree.Statements[child].IsBlock():
		case w.startsBody(context):
			w.walkChildren(child, depth+1)
		case !context.Defines && depth == 1:
			w.walkDeclared(child, depth+1)
		}
	}
}

// startsBody reports whether a statement makes a scripted definition that takes parameters and
// that other files can call.
func (w *walker) startsBody(context *Context) bool {
	if !context.Defines || context.Category != CategoryDefinition || context.Copy.Local {
		return false
	}

	database := w.schema.Databases[context.Copy.Database]

	return database != nil && database.Declaration.Parameters
}

// resolve fills in and returns the context of one statement, starting from what the block around
// it passes down, then reads and judges its value.
func (w *walker) resolve(statement int32, depth int) *Context {
	if len(w.frames) <= depth {
		w.frames = append(w.frames, frame{})
	}

	current := w.tree.Statements[statement]
	context := &w.contexts[statement]
	parent := w.frames[depth-1].context
	*context = Context{
		Scopes: w.scopesIn(parent), Parent: parent, Database: parent.Database, Copy: parent.Copy,
		Conditional: parent.holdsConditions(), Preview: parent.Preview, BaseType: parent.BaseType,
		References: context.References[:0],
	}
	if parent.Scope == "" {
		context.Cause = parent.Cause
	}

	key, span, tokenClass := w.findKey(current)
	w.frames[depth] = frame{context: context, key: key, span: span, tokenClass: tokenClass}
	copied, defines := w.findDefinition(statement, depth)
	if defines {
		w.resolveDefinition(context, copied)
		w.judgeEntryMode(statement, copied)
	} else {
		w.resolveStatement(context, statement, depth)
	}

	context.Keys, context.Key = w.frames[depth-1].keys, key
	switch {
	case defines && w.database != nil && copied.Database == w.database.Name:
	case key != "":
		w.frames[depth].keys = slices.Concat(context.Keys, []string{key})
	default:
		w.frames[depth].keys = context.Keys
	}

	if w.file.Format == files.FormatGUI && current.IsBlock() {
		w.resolveBaseType(context, statement, parent)
	}

	w.lookupValue(context, statement, depth)
	judgeReferences(context.References)
	w.judgeValue(context, statement)
	w.judgeDate(context, statement)

	return context
}

// scopesIn returns the scopes a key written in a block sees: the block's, with every scope its
// definition has saved so far.
func (w *walker) scopesIn(block *Context) schema.Scopes {
	return schema.Scopes{Scope: block.Scope, Root: block.Root, Previous: block.Previous, Saved: w.saved}
}

// findKey returns the key a statement is known by, unquoted: its key, or the tag of a block written
// with no key. It returns "" for a value written alone.
func (w *walker) findKey(current jomini.Statement) (string, jomini.Span, jomini.TokenClass) {
	var span jomini.Span
	var tokenClass jomini.TokenClass
	switch {
	case !current.Key.IsEmpty():
		span, tokenClass = current.Key, current.KeyClass
	case !current.Tag.IsEmpty() && current.IsBlock():
		span, tokenClass = current.Tag, current.TagClass
	default:
		return "", jomini.Span{}, jomini.TokenNone
	}

	span = w.tree.UnquotedSpan(span)

	return w.tree.TextAt(span), span, tokenClass
}

// resolveDefinition fills in the context of a statement that makes a definition. A definition
// starts with no saved scopes.
func (w *walker) resolveDefinition(context *Context, copied schema.Copy) {
	database := w.schema.Databases[copied.Database]
	*context = Context{
		Parent: context.Parent, Database: copied.Database, Copy: &copied, Defines: true,
		Category: CategoryDefinition, Shape: w.findDefinitionShape(database), References: context.References[:0],
	}
	w.saved = nil
	if database == nil {
		return
	}

	context.Field = database.Field
	context.Root = w.findRootScope(database, copied)
	context.Scope = context.Root

	declaration := database.Declaration
	holdsScript := schema.IsScriptShape(context.Shape) || declaration.RootKey != "" ||
		declaration.DatabaseType == schema.TypeOnAction
	if context.Root == "" && holdsScript {
		context.Cause = schema.CauseRootScope
	}
}

// findDefinitionShape returns what a definition's block holds: what its database says, else what
// the file's extension says, else fields.
func (w *walker) findDefinitionShape(database *schema.Database) schema.Shape {
	if database == nil {
		return cmp.Or(w.fileType.Shape, schema.ShapeFields)
	}

	return cmp.Or(database.Declaration.Shape, w.fileType.Shape, schema.ShapeFields)
}

// findRootScope returns the scope type a definition's script starts in, and "" where nothing says.
// An event with no root key takes it from its type, as character_event gives character.
func (w *walker) findRootScope(database *schema.Database, copied schema.Copy) string {
	if value, ok := w.tree.FindChildValue(copied.Statement, database.Declaration.RootKey); ok {
		if w.schema.IsScope(value) {
			return value
		}

		return ""
	}

	switch database.Declaration.DatabaseType {
	case schema.TypeEvent:
		events := w.dialect.Events
		eventType, _ := w.tree.FindChildValue(copied.Statement, events.TypeKey)

		return cmp.Or(strings.TrimSuffix(eventType, events.TypeSuffix), events.DefaultScope)

	case schema.TypeOnAction:
		if declared := database.Definitions[copied.Key]; declared != nil {
			return declared.Target
		}
	}

	return ""
}

// resolveStatement fills in the context of a statement that defines nothing. In a database whose
// definitions have no keys, a statement at the top of a file is read as inside its one definition.
func (w *walker) resolveStatement(context *Context, statement int32, depth int) {
	parent := w.frames[depth-1].context
	current := w.tree.Statements[statement]
	key, span := w.frames[depth].key, w.frames[depth].span
	lead := w.findLead(statement)
	switch {
	// blockoverride "x" { … } names the block by its tag, and its braces hold what the widget
	// around it holds (CK3 gui/interaction_marriage.gui:190)
	case w.file.Format == files.FormatGUI && key == schema.GUIBlockCalls && !current.Tag.IsEmpty():
		tag := w.tree.UnquotedSpan(current.Tag)
		w.resolveLead(context, key, w.tree.TextAt(tag), tag)
		context.Shape, context.Field = parent.Shape, parent.Field

	// with its braces on the next line, the block's key is the statement's own
	case w.file.Format == files.FormatGUI && lead == schema.GUIBlockCalls:
		w.resolveLead(context, lead, key, span)
		context.Shape, context.Field = parent.Shape, parent.Field

	case key != "":
		w.frames[depth].holdsDefinitions = w.frames[depth-1].holdsDefinitions && w.database != nil &&
			slices.Contains(w.database.Declaration.HolderKeys, key)
		w.resolveKey(context, statement, depth)
		w.resolveLead(context, lead, key, span)

	case current.IsBlock():
		context.Shape, context.Field = parent.Shape, parent.Field

	case current.IsValueAlone():
		context.Field = parent.Field
	}

	if database := w.database; depth == 1 && database != nil && database.Declaration.DefinedBy == schema.DefinedByNothing {
		context.Database, context.Field, context.Shape = database.Name, database.Field, w.findDefinitionShape(database)
	}

	w.judgeUnexplained(context, statement)
}

// findLead returns the value written alone just before a statement where it makes the statement a
// definition or a call: scripted_effect in an events file, or type, template or blockoverride in a
// GUI file. It returns "" otherwise.
func (w *walker) findLead(statement int32) string {
	lead, ok := w.tree.FindLead(statement)
	if !ok {
		return ""
	}

	text := w.tree.TextAt(w.tree.Statements[lead].Value)
	isGUILead := w.file.Format == files.FormatGUI &&
		(schema.IsGUIDeclaringKey(text) || len(w.schema.Callees[text]) > 0)
	if w.inlineDatabases[text] == "" && !isGUILead {
		return ""
	}

	return text
}

// resolveLead reads a call written as two words, as blockoverride "header", adding a reference to
// the key in each database the first word calls.
func (w *walker) resolveLead(context *Context, lead, key string, span jomini.Span) {
	for _, database := range w.schema.Callees[lead] {
		context.References = append(context.References, Reference{Database: database, Key: key, Span: span, Caller: lead})
	}

	if lead != "" && len(w.schema.Callees[lead]) > 0 {
		context.Category = CategoryCall
	}
}

// resolveBaseType sets the data type the data calls of a GUI block start from: what its
// datacontext returns, else what its widget type's does, else the block's around it.
func (w *walker) resolveBaseType(context *Context, statement int32, parent *Context) {
	var dataCall jomini.DataCall
	child, writes := w.tree.FindChild(statement, schema.GUIContextKey)
	switch {
	case writes:
		dataCall, _ = w.tree.ParseBracketed(w.tree.Statements[child].Value)
	case context.Callee != nil && context.Callee.BaseDataCall != nil:
		dataCall = *context.Callee.BaseDataCall
	default:
		return
	}

	context.BaseType = ""
	if len(dataCall.Steps) > 0 {
		context.BaseType = w.schema.ResolveBaseType(dataCall, parent.BaseType)
	}

	if context.BaseType == "" {
		context.Cause = cmp.Or(context.Cause, schema.CauseDataContext)
	}
}

// A keyFit is what a key that is no keyword turned out to be in its block.
type keyFit struct {
	category Category

	// field holds the keys the key's own block may write.
	field *schema.Field

	// definition is the effect, trigger or event target that has the key, or the star key it
	// fits, and callee the scripted definition it calls. Each is nil for none.
	definition *schema.Definition
	callee     *schema.Definition

	// shape is what the key's block holds where what the key is decides it, and "" where the
	// field says.
	shape schema.Shape

	// vanilla is whether only the game's own files explain the key.
	vanilla bool

	// iterator is the list keyword the key starts with, as every_* for every_vassal, and nil for
	// any other key.
	iterator *schema.Keyword

	// target is the scope type the key leads to, and chain an event target's chain followed step
	// by step.
	target string
	chain  []schema.ChainStep

	// references are the keys the key refers to, and declared the effects, triggers and event
	// targets of the dumps it names.
	references []Reference
	declared   []Reference

	// cause is why the key was not read as something its block takes, where that is a hold-back.
	cause schema.UnknownCause
}

func (f keyFit) isEventTarget() bool {
	return f.definition != nil && f.definition.Database == schema.DumpEventTargets
}

// moves reports whether the key changes the scope its block runs in: a list, an event target, or
// an effect or a trigger that leads to a scope.
func (f keyFit) moves() bool {
	return f.iterator != nil || f.definition != nil && (f.isEventTarget() || f.target != "" || f.definition.Iterates)
}

// findMoveCause returns why a key that moves the scope leads to no scope type PMT knows.
func (f keyFit) findMoveCause() schema.UnknownCause {
	switch {
	case len(f.chain) > 0:
		return cmp.Or(f.chain[len(f.chain)-1].Cause, schema.CauseNoScopeType)
	case f.target == "":
		return schema.CauseListScope
	}

	return schema.CauseNoScopeType
}

// resolveKey fills in the context of a statement with a key: what the key is, what its block holds
// and the scope the block runs in. A key with an argument in parentheses, as
// aptitude(court_jester_court_position), is read as the definition before the parentheses.
func (w *walker) resolveKey(context *Context, statement int32, depth int) {
	parent := w.frames[depth-1].context
	key, span, tokenClass := w.frames[depth].key, w.frames[depth].span, w.frames[depth].tokenClass
	if tokenClass == jomini.TokenParameter {
		context.Category, context.Shape, context.Scope, context.Cause = CategoryParameter, schema.ShapeUnknown, "", schema.CauseParameterKey

		return
	}

	current := w.tree.Statements[statement]
	written := w.tree.UnquotedSpan(current.Key)
	step, definition, isCall := w.schema.FindKeyCall(w.tree.TextAt(written), written.Start)
	if isCall {
		key, span, tokenClass = step.Text, step.Span, jomini.Classify(step.Text)
	}

	// a keyword whose block may hold the same keyword again, as Vic3's else in a progress bar, is
	// found by its own key inside itself
	block := current.IsBlock()
	keyword := parent.Keyword
	if keyword == nil || !keyword.Recursive || !strings.EqualFold(keyword.Key, key) {
		keyword = nil
		if keywordRow, ok := w.dialect.LookupKeyword(parent.findShape(), w.frames[depth-1].key, key, block); ok {
			keyword = &keywordRow
		}
	}

	// a block a key is compared with is a formula, as in list_size(x) < { value = … }. A block
	// with no operator, as a GUI file's Name { }, compares nothing.
	operator := w.tree.TextAt(current.Operator)
	hasComparison := block && operator != "" && operator != "=" && operator != "?="
	fit, fits := w.findFit(parent, keyword, key, span, tokenClass, block, isCall)
	scopeCause := w.resolveFit(context, parent, fit, fits, keyword, key, hasComparison)
	if block && context.Scope == "" {
		context.Cause = cmp.Or(scopeCause, context.Cause)
	}

	if keyword == nil {
		context.References = append(context.References, fit.references...)
		w.judgeScope(context, parent, fit, depth, isCall)
	} else {
		w.judgeFollows(keyword, statement)
	}

	context.References = append(context.References, fit.declared...)
	if isCall {
		definition = cmp.Or(context.Definition, definition)
		context.References = append(context.References,
			w.listArgumentReferences(definition, parent.FindArguments(definition), step.Arguments[0])...)
	}

	// a keyword nothing else explains takes what the block around it says of the key, else what
	// the effect or trigger opening that block says, as the dumps give an if its limit. A math
	// keyword's value is a number, so it takes no field.
	if keyword != nil && keyword.KeywordClass != schema.KeywordClassMath && context.Field == nil {
		context.Field = parent.Field.FindAnyChild(key, tokenClass)
		if context.Field == nil && parent.Definition != nil {
			context.Field = parent.Definition.Field.FindChild(key)
		}
	}

	w.resolveSavedKey(context, statement, depth)
}

// findFit returns what a key is in its block: the first that has the key of what the block's
// shape takes. A keyword is tried only as the effect or the trigger of its key, since the dumps
// list keywords such as if among the effects.
func (w *walker) findFit(
	parent *Context, keyword *schema.Keyword, key string, span jomini.Span, tokenClass jomini.TokenClass, block, isCall bool,
) (keyFit, bool) {
	if keyword != nil && !strings.EqualFold(keyword.Key, key) {
		return keyFit{}, false
	}

	var passed schema.UnknownCause
	shapeRow, _ := schema.LookupShapeRow(parent.findShape())
	for _, take := range shapeRow.Takes {
		if keyword != nil && take != schema.DumpEffects && take != schema.DumpTriggers {
			continue
		}

		fit, fits := w.take(take, parent, key, span, tokenClass, block, isCall)
		if !fits {
			passed = cmp.Or(passed, fit.cause)
			continue
		}

		// an effect such as every_vassal runs its block in the scope of each item of the list
		if iterator, iterates := schema.MatchListIterator(key); iterates && keyword == nil && fit.definition != nil &&
			!fit.isEventTarget() {
			fit.iterator = new(iterator)
		}

		fit.cause = cmp.Or(fit.cause, passed)

		return fit, true
	}

	return keyFit{cause: passed}, false
}

// take tries a key as one of what a block's shape takes. It returns false where the key is not
// that.
func (w *walker) take(
	take string, parent *Context, key string, span jomini.Span, tokenClass jomini.TokenClass, block, isCall bool,
) (keyFit, bool) {
	switch take {
	case schema.TakeCalls:
		return w.takeCall(parent, key, span)

	case schema.TakeDeclared, schema.TakeVanilla:
		child := parent.Field.FindNumberChild(key, tokenClass)
		isVanilla := child != nil && child.Source == schema.SourceVanilla
		if child == nil || child.Source == schema.SourceNone || isVanilla != (take == schema.TakeVanilla) {
			return keyFit{}, false
		}

		fit := takeField(parent, child, key, span)
		fit.vanilla = isVanilla

		return fit, true

	case schema.TakeDocFile:
		if database := w.schema.Databases[parent.Database]; database == nil || !database.Declares(nil, key) {
			return keyFit{}, false
		}

		return takeField(parent, parent.Field.FindChild(key), key, span), true

	case schema.TakeOwn:
		child := parent.Field.FindAnyChild(key, tokenClass)
		if child == nil {
			return keyFit{}, false
		}

		return takeField(parent, child, key, span), true

	case schema.TakeModifiers, schema.TakeModifierTypes:
		return w.takeModifier(take, parent, key, span, tokenClass)

	case schema.TakeUnknown:
		return w.takeUnknown(parent, key, span, tokenClass, isCall)

	case schema.DumpEventTargets, schema.TakeBareEventTargets:
		eventTarget, ok := w.schema.FindEventTarget(key)
		switch {
		case !ok:
			return keyFit{}, false
		case take == schema.TakeBareEventTargets && !block && !strings.ContainsAny(key, ":."):
			return keyFit{cause: schema.CauseFieldFirst}, false
		}

		return w.makeEventTarget(eventTarget, parent, key, span), true
	}

	return w.takeDefinition(take, parent, key, span)
}

// takeCall reads a key as a call of a scripted definition. The key's block holds the definition's
// parameters, or the fields of its database for a definition that takes none.
func (w *walker) takeCall(parent *Context, key string, span jomini.Span) (keyFit, bool) {
	callee, caller, ok := w.findCalledDefinition(parent.FindCaller(), key)
	if !ok {
		return keyFit{}, false
	}

	fit := keyFit{category: CategoryCall, field: callee.Field, callee: callee}
	database := w.schema.Databases[callee.Database]
	if caller == schema.GUIWidgetTypeCalls {
		// A widget type's block holds a widget. One the game builds in, as margin_widget, has no
		// keys of its own and takes any widget's.
		fit.shape = schema.ShapeWidget
		database = cmp.Or(database, w.schema.Databases[schema.GUIWidgetDatabase])
	}

	if fit.field == nil && database != nil {
		fit.field = database.Field
	}

	if callee.Field != nil {
		fit.shape = schema.ShapeParameters
	}

	if callee.Database != "" {
		fit.references = []Reference{{Database: callee.Database, Key: key, Span: span, Caller: caller}}
	}

	return fit, true
}

// findCalledDefinition returns the scripted definition a key calls from the given caller, and the
// caller that finds it. The file's own definitions come first. In a GUI file a key may also name a
// widget type.
func (w *walker) findCalledDefinition(caller, key string) (*schema.Definition, string, bool) {
	if scripted, ok := w.inline[key]; ok {
		callers := w.schema.Databases[scripted.Database].Declaration.Callers
		if len(callers) > 0 && (caller == schema.AnyCall || slices.Contains(callers, caller)) {
			return scripted, callers[0], true
		}
	}

	if caller == schema.AnyCall {
		return w.schema.FindScripted(w.winners, key, w.file.Format)
	}

	callee := w.schema.LookupCall(w.winners, caller, key)
	if types := w.schema.Databases[schema.GUIWidgetTypes]; callee == nil && caller == schema.GUIWidgetTypeCalls && types != nil {
		callee = types.Definitions[key]
	}

	return callee, caller, callee != nil && caller != ""
}

// takeField reads a key as a field of its block. Where that block's keys name definitions, as a
// culture's opinions block names cultures, the key is also a reference, unless the dumps declare
// it or it is plain, as base in stress_impact and icon in a production method.
func takeField(parent *Context, field *schema.Field, key string, span jomini.Span) keyFit {
	fit := keyFit{category: CategoryField, field: field}
	if parent.Field == nil || field != nil && (field.Source == schema.SourceDumps || field.Plain) {
		return fit
	}

	if keys := parent.Field.Keys; keys.Value != "" {
		reference := Reference{Database: keys.Value, Key: key, Span: span}
		if !keys.Source.CanAccuse() {
			reference.Inferred, reference.Cause = true, heldBackBy(keys.Source, schema.CauseInferredKeys)
		}

		fit.references = []Reference{reference}
	}

	return fit
}

// takeModifier reads a key in a block of modifiers as a modifier the dumps list, or else as any
// plain key. Where the game has modifier types, the key refers to the type of its key, which a
// modifier the dumps list may lack without a mistake.
func (w *walker) takeModifier(
	take string, parent *Context, key string, span jomini.Span, tokenClass jomini.TokenClass,
) (keyFit, bool) {
	isListed := take == schema.TakeModifiers
	modifierTypes := w.schema.ModifierTypes
	if isListed && !w.schema.DeclaresModifier(key) || !isListed && (modifierTypes == "" || !tokenClass.IsIdentifier()) {
		return keyFit{}, false
	}

	field := parent.Field.FindChild(key)
	if declared, ok := w.schema.LookupScripted(w.winners, modifierTypes, key); ok {
		field = declared.Field
	}

	if modifierTypes == "" {
		return takeField(parent, field, key, span), true
	}

	fit := keyFit{category: CategoryField, field: field}
	if !isListed {
		fit.category = CategoryReference
	}

	fit.references = []Reference{{Database: modifierTypes, Key: key, Span: span, Inferred: isListed}}

	return fit, true
}

// takeUnknown reads a plain key that nothing else explains as a call of a key nothing defines, so
// that it can be reported. With an argument in parentheses it may be an event target that takes a
// key, and every_my_list refers to a scripted list. Where any scripted definition may be called,
// or a widget type the game builds in, the key is not reported.
func (w *walker) takeUnknown(
	parent *Context, key string, span jomini.Span, tokenClass jomini.TokenClass, isCall bool,
) (keyFit, bool) {
	if !tokenClass.IsIdentifier() || tokenClass == jomini.TokenEventID {
		return keyFit{}, false
	}

	if isCall {
		if eventTarget, ok := w.schema.LookupPrefixed(key); ok {
			return w.makeEventTarget(eventTarget, parent, key, span), true
		}
	}

	fit := keyFit{category: CategoryCall}
	caller := parent.FindCaller()
	iterator, iterates := schema.MatchListIterator(key)
	switch {
	case iterates && w.schema.Lists != "":
		fit.iterator = new(iterator)
		list := strings.TrimPrefix(key, strings.TrimSuffix(iterator.Key, "*"))
		fit.references = []Reference{{Database: w.schema.Lists, Key: list, Span: span}}

	case caller == schema.AnyCall:
		cause := schema.CauseAnyCaller
		if slices.Contains(argumentShapes, parent.findShape()) {
			cause = schema.CauseArgumentKey
		}

		fit.references = []Reference{{Database: schema.AnyCall, Key: key, Span: span, Caller: schema.AnyCall, Cause: cause}}

	default:
		for _, database := range w.schema.Callees[caller] {
			reference := Reference{Database: database, Key: key, Span: span, Caller: caller}
			if caller == schema.GUIWidgetTypeCalls {
				reference.Cause = schema.CauseWidgetType
			}

			fit.references = append(fit.references, reference)
		}
	}

	return fit, true
}

// argumentShapes are the shapes of the blocks of an effect's or a trigger's arguments.
var argumentShapes = []schema.Shape{schema.ShapeArguments, schema.ShapeEffectArguments, schema.ShapeTriggerArguments}

// makeEventTarget returns what a key that starts with an event target is: its chain followed to
// the scope it leads to. The key's block takes the same keys as the block around it.
func (w *walker) makeEventTarget(eventTarget *schema.Definition, parent *Context, key string, span jomini.Span) keyFit {
	chain := w.schema.ResolveChain(key, span.Start, w.scopesIn(parent))

	return keyFit{
		category: CategoryEventTarget, definition: eventTarget, field: parent.Field, shape: parent.findEnclosing(),
		target: chain[len(chain)-1].Scope, chain: chain,
		references: w.listPrefixReferences(jomini.SplitChain(key, span.Start)),
		declared:   listEventTargetReferences(chain),
	}
}

// listEventTargetReferences returns a reference to each step of a chain that names an event target
// the dumps declare. Each shows where the event target is written, and is never a mistake.
func listEventTargetReferences(chain []schema.ChainStep) []Reference {
	var references []Reference
	for _, step := range chain {
		if step.Definition == nil {
			continue
		}

		span := step.Span
		if !step.Prefix.IsEmpty() {
			span = step.Prefix
		}

		references = append(references, Reference{
			Database: schema.DumpEventTargets, Key: step.Definition.Key, Span: span, Inferred: true,
		})
	}

	return references
}

// takeDefinition reads a key as an effect or a trigger of the given database: one the dumps list,
// or one that fits a star key, as has_relation_rival fits has_relation_*, which also refers to the
// key that fills the star.
func (w *walker) takeDefinition(database string, parent *Context, key string, span jomini.Span) (keyFit, bool) {
	if !parent.Takes(database) {
		return keyFit{}, false
	}

	definition, _ := w.schema.LookupDefinition(database, key)
	starKeys := w.schema.ListStarKeys(database, key)
	if definition == nil && len(starKeys) > 0 {
		definition = starKeys[0]

		// a list a star key makes takes the keys of the plain list of its scope, as any_character
		if iterator, iterates := schema.MatchListIterator(key); iterates {
			plain, _ := w.schema.LookupDefinition(database, strings.TrimSuffix(iterator.Key, "*")+definition.Target)
			definition = cmp.Or(plain, definition)
		}
	}

	if definition == nil {
		return keyFit{}, false
	}

	fit := keyFit{
		category: CategoryEffectOrTrigger, definition: definition, field: parent.FindArguments(definition),
		target:   definition.Target,
		declared: []Reference{{Database: definition.Database, Key: definition.Key, Span: span, Inferred: true}},
	}
	switch {
	case findBlockShape(fit.field) != "":
	case fit.field != nil && fit.field == definition.Both:
		fit.shape = schema.ShapeUnknown
	case definition.Database == schema.DumpTriggers:
		fit.shape = schema.ShapeTriggerArguments
	default:
		fit.shape = schema.ShapeEffectArguments
	}

	lower := strings.ToLower(key)
	for _, starKey := range starKeys {
		start, end, _ := starKey.MatchStar(lower)
		for _, starDatabase := range starKey.StarDatabases {
			fit.references = append(fit.references, Reference{
				Database: starDatabase, Key: key[start:end], Span: jomini.Span{Start: span.Start + start, End: span.Start + end},
			})
		}
	}

	return fit, true
}

// findBlockShape returns what a field's block holds: what a source says, else a formula where the
// field takes a script value, since a formula may be written wherever a script value works (CK3
// _script_values.info). It returns "" for neither.
func findBlockShape(field *schema.Field) schema.Shape {
	switch {
	case field == nil:
		return ""
	case field.Shape.IsStated():
		return field.Shape.Value
	case field.Value.Value.Values:
		return schema.ShapeValue
	}

	return ""
}

// resolveFit writes what a key turned out to be into its context, with what its block holds and
// the scope the block runs in. It returns why that scope is not known, where it is not. The block
// of a keyword such as if takes the same keys as the block around it.
func (w *walker) resolveFit(
	context, parent *Context, fit keyFit, fits bool, keyword *schema.Keyword, key string, hasComparison bool,
) schema.UnknownCause {
	context.Field, context.Category = fit.field, fit.category
	context.Definition, context.Callee = fit.definition, fit.callee
	context.Iterates = fit.iterator != nil
	if keyword != nil {
		if keyword.Shape == schema.ShapeEnclosing {
			context.Field = parent.Field
		}

		context.Keyword, context.Category = keyword, CategoryKeyword
		context.Preview = context.Preview || keyword.Preview
	}

	context.Shape = findKeyShape(parent, fit, fits, keyword, hasComparison)
	scope, cause := w.findKeyScope(context, parent, fit, fits, keyword, key)
	context.Scope = scope
	context.Cause = cmp.Or(fit.cause, context.Cause)
	if fit.moves() {
		context.Previous = slices.Concat([]string{parent.Scope}, parent.Previous)
	}

	return cause
}

// findKeyShape returns what the block of a statement with a key holds. The first case that fits
// decides.
func findKeyShape(parent *Context, fit keyFit, fits bool, keyword *schema.Keyword, hasComparison bool) schema.Shape {
	switch {
	case hasComparison:
		return schema.ShapeValue

	// a list inside a formula holds the formula's math, as add_gold = { every_child = { add = 1 } }
	// (CK3 _script_values.info)
	case fit.iterator != nil && parent.findShape() == schema.ShapeValue:
		return schema.ShapeValue

	case fit.iterator != nil:
		return fit.iterator.Shape

	case keyword != nil && keyword.Shape == schema.ShapeEnclosing:
		return parent.findEnclosing()

	case keyword != nil && keyword.Shape != "":
		return keyword.Shape

	case fits:
		return cmp.Or(fit.shape, findBlockShape(fit.field), schema.ShapeUnknown)
	}

	shapeRow, _ := schema.LookupShapeRow(parent.findShape())

	return shapeRow.Blocks
}

// findKeyScope returns the scope type the block of a statement with a key runs in, and "" with the
// cause where it is not known. The scope of the block around it, with no cause, where the block
// keeps it. The first case that fits decides.
func (w *walker) findKeyScope(
	context, parent *Context, fit keyFit, fits bool, keyword *schema.Keyword, key string,
) (string, schema.UnknownCause) {
	hasShape := context.Shape != "" && context.Shape != schema.ShapeUnknown
	isExplained := fits && !fit.vanilla
	isKeywordBlock := keyword != nil && !fits && keyword.Shape != ""
	isArgument := parent.holdsArguments() && parent.Field.FindChild(key) != nil
	switch {
	case context.Shape == schema.ShapeParameters:
		return "", schema.CauseParameterScope

	// a keyword such as limit is read in the scope the effect or trigger is written in
	case isArgument && (keyword == nil || keyword.KeywordClass != schema.KeywordClassConditional):
		return "", schema.CauseArgumentScope

	case fit.moves() && w.schema.IsScope(fit.target):
		return fit.target, ""

	case fit.moves():
		return "", fit.findMoveCause()

	case hasShape && (isExplained || isKeywordBlock):
		return parent.Scope, ""

	case fits && fit.vanilla:
		return "", schema.CauseVanillaKey
	}

	return "", schema.CauseBlockShape
}

// judgeScope records a finding for an effect, a trigger or an event target written in a scope the
// dumps do not allow it in, or the cause that holds the check back. It checks only keys written
// directly in a block of effects or of triggers.
func (w *walker) judgeScope(context, parent *Context, fit keyFit, depth int, isCall bool) {
	switch {
	case fit.definition == nil:
		return
	case parent.holdsArguments():
		context.Cause = cmp.Or(context.Cause, schema.CauseArgumentScope)

		return
	case parent.Shape != schema.ShapeEffects && parent.Shape != schema.ShapeTriggers:
		context.Cause = cmp.Or(context.Cause, schema.CauseScopeBlock)

		return
	}

	scope, isMoved := parent.Scope, len(parent.Previous) > 0
	switch {
	case !fit.isEventTarget():
		context.Cause = cmp.Or(context.Cause, w.judgeDefinitionScope(w.frames[depth].span, fit.definition, scope, isMoved))

	case !isCall:
		for _, step := range fit.chain {
			context.Cause = cmp.Or(context.Cause, w.judgeDefinitionScope(step.Span, step.Definition, scope, isMoved))
			scope, isMoved = step.Scope, true
		}
	}
}

// judgeDefinitionScope records a finding for one effect, trigger or event target written in a scope
// type the dumps do not list for it. Nothing is checked until an event target, an effect or a
// trigger has moved the scope; it returns the cause of a check held back so. A scope that is not
// known holds the check back for the cause of the block around it.
func (w *walker) judgeDefinitionScope(span jomini.Span, definition *schema.Definition, scope string, isMoved bool) schema.UnknownCause {
	switch {
	case definition == nil:
		return ""
	case len(definition.Scopes) == 0, !isMoved:
		return schema.CauseStartScope
	case scope == "", slices.Contains(definition.Scopes, scope):
		return ""
	}

	facts := DescribeReference(Reference{Key: w.tree.TextAt(span)})
	facts["scope"], facts["allowed"] = scope, strings.Join(definition.Scopes, ", ")
	w.addFinding(CheckScope, span, facts)

	return ""
}

func (w *walker) addFinding(check CheckID, span jomini.Span, facts map[string]string) {
	w.findings = append(w.findings, Finding{Check: check, Span: span, Facts: facts})
}

// judgeFollows records a finding for a keyword that must come right after another, as else after
// if, and does not.
func (w *walker) judgeFollows(keyword *schema.Keyword, statement int32) {
	if len(keyword.Follows) == 0 {
		return
	}

	current := w.tree.Statements[statement]
	previous := statement - 1
	for previous > current.Parent && w.tree.Statements[previous].Parent != current.Parent {
		previous = w.tree.Statements[previous].Parent
	}

	if previous > current.Parent &&
		slices.Contains(keyword.Follows, strings.ToLower(w.tree.Unquoted(w.tree.Statements[previous].Key))) {
		return
	}

	facts := DescribeReference(Reference{Key: w.tree.Unquoted(current.Key)})
	facts["follows"] = schema.JoinList(keyword.Follows, "or")
	w.addFinding(CheckFollows, current.Key, facts)
}

// The databases of the keys a list and a flag are saved under, which no file defines.
const (
	savedLists = "list"
	savedFlags = "flag"
)

// SetupCharacters and SetupDynasties are the databases of the characters and the dynasties EU5's
// start setup sets up, which its effects may also make.
const (
	SetupCharacters = schema.SetupFolder + ".character"
	SetupDynasties  = schema.SetupFolder + ".dynasty"
)

// A keyPath is an effect's or a trigger's key, or that key, a slash and a key inside its block.
type keyPath string

// savingKeys holds the effects that save a key, each with the database of the key: save_scope_as
// saves the key scope:x reads. A character or a dynasty made joins those the start setup sets up.
var savingKeys = map[keyPath]string{
	"save_scope_as": schema.SavedScopes, "save_temporary_scope_as": schema.SavedScopes,
	"save_scope_value_as/name": schema.SavedScopes, "save_temporary_scope_value_as/name": schema.SavedScopes,
	"save_opinion_value_as/name": schema.SavedScopes, "save_temporary_opinion_value_as/name": schema.SavedScopes,

	// CK3's common/script_values, EU5's generic_actions/western_schism.txt:361
	"save_temporary_value_as": schema.SavedScopes, "save_temporary_value_as/name": schema.SavedScopes,

	// the option picked sets scope:<key> (CK3 _character_interactions.info:349,
	// _decisions.info:315, 395)
	"send_option/flag": schema.SavedScopes, "item/value": schema.SavedScopes,

	// EU5's cabinet_actions/assimilate_area.txt:16
	"select_trigger/target_flag": schema.SavedScopes,

	"set_variable": schema.Variables, "set_variable/name": schema.Variables,
	"set_dead_character_variable/name": schema.Variables, "add_to_variable_list/name": schema.Variables,
	"add_to_variable_map/name": schema.Variables,

	"set_local_variable": schema.LocalVariables, "set_local_variable/name": schema.LocalVariables,
	"add_to_local_variable_list/name": schema.LocalVariables, "add_to_local_variable_map/name": schema.LocalVariables,

	"set_global_variable": schema.GlobalVariables, "set_global_variable/name": schema.GlobalVariables,
	"add_to_global_variable_list/name": schema.GlobalVariables, "add_to_global_variable_map/name": schema.GlobalVariables,

	// CK3 effects.log:68
	"add_to_list": savedLists, "add_to_temporary_list": savedLists,
	"add_to_list/name": savedLists, "add_to_temporary_list/name": savedLists,

	// CK3 effects.log:2984, 3014
	"add_character_flag": savedFlags, "add_character_flag/flag": savedFlags, "add_dead_character_flag/flag": savedFlags,

	// EU5's effects.log:1301, 1346, 1390, 3703
	"create_character/script": SetupCharacters, "create_dynasty_from_location": SetupDynasties,
	"create_named_dynasty": SetupDynasties, "found_dynasty": SetupDynasties,
}

// savedKeyReferences holds the triggers and effects that refer back to a key an effect saved, each
// with the database of the key: has_variable refers to what var:x reads. Its rows are written as
// savingKeys' are, from the games' triggers.log and effects.log.
var savedKeyReferences = map[keyPath]string{
	"has_variable": schema.Variables, "has_variable/name": schema.Variables, "has_all_variables/name": schema.Variables,
	"has_none_of_variables/name": schema.Variables, "has_dead_character_variable": schema.Variables,
	"has_variable_list": schema.Variables, "variable_list_size/name": schema.Variables,
	"is_target_in_variable_list/name": schema.Variables, "has_variable_map": schema.Variables,
	"variable_map_size/name": schema.Variables, "is_key_in_variable_map/name": schema.Variables,
	"is_value_in_variable_map/name": schema.Variables, "any_key_in_variable_map/variable": schema.Variables,
	"every_key_in_variable_map/variable": schema.Variables, "ordered_key_in_variable_map/variable": schema.Variables,
	"random_key_in_variable_map/variable": schema.Variables, "any_in_list/variable": schema.Variables,
	"every_in_list/variable": schema.Variables, "ordered_in_list/variable": schema.Variables,
	"random_in_list/variable": schema.Variables,

	"has_local_variable": schema.LocalVariables, "has_local_variable_list": schema.LocalVariables,
	"local_variable_list_size/name": schema.LocalVariables, "is_target_in_local_variable_list/name": schema.LocalVariables,
	"has_local_variable_map": schema.LocalVariables, "local_variable_map_size/name": schema.LocalVariables,
	"is_key_in_local_variable_map/name": schema.LocalVariables, "is_value_in_local_variable_map/name": schema.LocalVariables,
	"any_key_in_local_variable_map/variable":     schema.LocalVariables,
	"every_key_in_local_variable_map/variable":   schema.LocalVariables,
	"ordered_key_in_local_variable_map/variable": schema.LocalVariables,
	"random_key_in_local_variable_map/variable":  schema.LocalVariables, "any_in_local_list/variable": schema.LocalVariables,
	"every_in_local_list/variable": schema.LocalVariables, "ordered_in_local_list/variable": schema.LocalVariables,
	"random_in_local_list/variable": schema.LocalVariables,

	"has_global_variable": schema.GlobalVariables, "has_global_variable_list": schema.GlobalVariables,
	"global_variable_list_size/name":         schema.GlobalVariables,
	"is_target_in_global_variable_list/name": schema.GlobalVariables,
	"has_global_variable_map":                schema.GlobalVariables, "global_variable_map_size/name": schema.GlobalVariables,
	"is_key_in_global_variable_map/name":          schema.GlobalVariables,
	"is_value_in_global_variable_map/name":        schema.GlobalVariables,
	"any_key_in_global_variable_map/variable":     schema.GlobalVariables,
	"every_key_in_global_variable_map/variable":   schema.GlobalVariables,
	"ordered_key_in_global_variable_map/variable": schema.GlobalVariables,
	"random_key_in_global_variable_map/variable":  schema.GlobalVariables,
	"any_in_global_list/variable":                 schema.GlobalVariables,
	"every_in_global_list/variable":               schema.GlobalVariables,
	"ordered_in_global_list/variable":             schema.GlobalVariables,
	"random_in_global_list/variable":              schema.GlobalVariables,

	// the effects that change or remove a saved variable
	"remove_variable": schema.Variables, "clear_variable_list": schema.Variables, "clear_variable_map": schema.Variables,
	"change_variable/name": schema.Variables, "clamp_variable/name": schema.Variables, "round_variable/name": schema.Variables,
	"remove_list_variable/name": schema.Variables, "remove_from_variable_map/name": schema.Variables,
	"remove_local_variable": schema.LocalVariables, "clear_local_variable_list": schema.LocalVariables,
	"change_local_variable/name": schema.LocalVariables, "clamp_local_variable/name": schema.LocalVariables,
	"round_local_variable/name": schema.LocalVariables, "remove_list_local_variable/name": schema.LocalVariables,
	"remove_global_variable": schema.GlobalVariables, "clear_global_variable_list": schema.GlobalVariables,
	"change_global_variable/name": schema.GlobalVariables, "clamp_global_variable/name": schema.GlobalVariables,
	"round_global_variable/name": schema.GlobalVariables, "remove_list_global_variable/name": schema.GlobalVariables,

	"is_in_list": savedLists, "any_in_list/list": savedLists, "every_in_list/list": savedLists,
	"ordered_in_list/list": savedLists, "random_in_list/list": savedLists,

	"has_character_flag": savedFlags, "has_dead_character_flag": savedFlags, "remove_character_flag": savedFlags,
}

// findSaved looks a key up in savingKeys or savedKeyReferences, as an effect's or a trigger's key
// and then as a key inside the block of the one around it. isInner reports that the row is for
// such a key.
func findSaved(databases map[keyPath]string, holder, key string) (database string, isInner, ok bool) {
	if database, ok = databases[keyPath(key)]; ok {
		return database, false, true
	}

	database, ok = databases[keyPath(strings.ToLower(holder)+"/"+key)]

	return database, true, ok
}

// resolveSavedKey reads a value that is a key of its own. A key an effect saves, as target in
// save_scope_as = target, or a second key for the definition around it, as a CK3 trait's group,
// becomes a definition. A saved key referred back to, as in has_variable = x, becomes a reference.
// A saved scope keeps the type of the scope it was saved in, which is not known where a key inside
// an effect's or a trigger's block saves it.
func (w *walker) resolveSavedKey(context *Context, statement int32, depth int) {
	// what EU5's dynasty effects take in place of a dynasty's key, for one the game makes up
	const randomDynasty = "random"

	current := w.tree.Statements[statement]
	span := w.tree.UnquotedSpan(current.Value)
	value := w.tree.TextAt(span)
	if current.IsBlock() || value == "" || current.ValueClass == jomini.TokenParameter || strings.HasPrefix(value, "[") {
		return
	}

	key, holder, parent := w.frames[depth].key, w.frames[depth-1].key, w.frames[depth-1].context
	if database, _, ok := findSaved(savedKeyReferences, holder, key); ok {
		context.References = append(context.References, Reference{Database: database, Key: value, Span: span})

		return
	}

	owner := w.schema.Databases[parent.Database]
	alias, isAlias := "", false
	if owner != nil && parent.Defines && parent.Category == CategoryDefinition {
		alias, isAlias = owner.Declaration.Aliases[key]
	}

	database, isInner, isSaved := findSaved(savingKeys, holder, key)
	scope, cause := parent.Scope, schema.UnknownCause("")
	if isInner || parent.holdsArguments() {
		scope, cause = "", schema.CauseSavedScopeType
	}

	if !isSaved && parent.Callee != nil {
		database, isSaved = parent.Callee.Saves[key]
		scope, cause = "", schema.CauseSavedScopeType
	}

	copied := schema.Copy{Key: value, Span: span, Statement: statement}
	switch {
	case isAlias:
		copied.Database, copied.Alias = cmp.Or(alias, owner.Name), true

	case isSaved && (database != SetupDynasties || value != randomDynasty):
		copied.Database = database
		if database == schema.SavedScopes {
			w.saved = append(w.saved, schema.SavedScope{Key: value, ScopeType: scope})
		}

		if database == schema.SavedScopes && scope == "" {
			context.Cause = cmp.Or(cause, context.Cause)
		}

	default:
		return
	}

	context.Copy, context.Defines = &copied, true
}

// judgeUnexplained records a finding for an event whose key opens with no namespace its file
// declares, or a key nothing explains. A key is reported only where it is a plain key inside a
// definition, in a block whose keys a firm source lists, where the game's own files write nothing
// else; elsewhere the context says why it is not.
func (w *walker) judgeUnexplained(context *Context, statement int32) {
	current := w.tree.Statements[statement]
	if context.Defines || current.Key.IsEmpty() || context.Category != CategoryNone || context.Field != nil {
		return
	}

	key := w.tree.Unquoted(current.Key)
	if current.Parent == 0 && current.KeyClass == jomini.TokenEventID {
		if w.database == nil || w.database.Declaration.DatabaseType != schema.TypeEvent {
			context.Cause = schema.CauseUnlistedKey

			return
		}

		var namespaces []string
		for _, declaring := range context.Parent.Namespaces {
			namespaces = append(namespaces, w.tree.Unquoted(w.tree.Statements[declaring].Value))
		}

		facts := DescribeReference(Reference{Database: w.database.Name, Key: key})
		facts["namespace"] = cmp.Or(strings.Join(namespaces, ", "), "none")
		w.addFinding(CheckNamespace, current.Key, facts)
		context.Cause = schema.CauseEventNamespaces

		return
	}

	holder := context.Parent
	if context.Copy == nil || w.schema.Databases[context.Database] == nil || !current.KeyClass.IsIdentifier() ||
		holder.Field == nil || holder.Shape == schema.ShapeUnknown || !holder.Field.Source.CanAccuse() ||
		holder.Field.Vanilla.Count > 0 {
		context.Cause = schema.CauseUnlistedKey

		return
	}

	w.addFinding(CheckUnknownKey, current.Key, DescribeReference(Reference{Database: context.Database, Key: key}))
}

// judgeCalls records, for each call of a scripted definition in the file, every argument the
// definition does not take and every parameter without a default that the call does not give. It
// reads each definition's summary, never its body. A call inside another scripted definition may
// leave out a parameter that one has too, since its own caller gives it.
func (w *walker) judgeCalls() {
	for position := range w.contexts {
		statement, context := int32(position), &w.contexts[position]
		if context.Callee == nil || context.Callee.Field == nil || statement == 0 && context.Copy == nil {
			continue
		}

		current := w.tree.Statements[statement]
		callee := w.tree.Unquoted(current.Key)
		parameters := context.Callee.Field
		enclosing, isKnown := w.lookupEnclosingParameters(context.Copy)
		given := map[string]bool{}
		for child := range w.tree.Children(statement) {
			key := w.tree.Statements[child].Key
			given[w.tree.Unquoted(key)] = true
			if _, isParameter := parameters.Children[w.tree.Unquoted(key)]; !isParameter && !key.IsEmpty() {
				w.addArgumentFinding(key, w.tree.Unquoted(key), callee, "Unknown")
			}
		}

		for _, parameter := range slices.Sorted(maps.Keys(parameters.Children)) {
			switch {
			case given[parameter], parameters.Children[parameter].Default.IsStated():
			case !isKnown:
				context.Cause = cmp.Or(context.Cause, schema.CauseHolderParameters)
			case enclosing.FindChild(parameter) != nil:
				context.Cause = cmp.Or(context.Cause, schema.CauseParameterGiven)
			default:
				w.addArgumentFinding(current.Key, parameter, callee, "Missing")
			}
		}
	}
}

// lookupEnclosingParameters returns the parameters of the scripted definition a call is written in,
// from its summary: the file's own inline one, else the workspace's or the game's winner. It
// returns nil for a call in a definition that takes none, and false where the definition takes
// parameters and no summary of it is known.
func (w *walker) lookupEnclosingParameters(copied *schema.Copy) (*schema.Field, bool) {
	if copied == nil {
		return nil, true
	}

	database := w.schema.Databases[copied.Database]
	if database == nil || !database.Declaration.Parameters {
		return nil, true
	}

	if scripted, ok := w.inline[copied.Key]; ok && scripted.Database == copied.Database {
		return scripted.Field, true
	}

	scripted, ok := w.schema.LookupScripted(w.winners, copied.Database, copied.Key)
	if !ok {
		return nil, false
	}

	return scripted.Field, true
}

// addArgumentFinding records a parameter that is missing or unknown where a scripted definition is
// called.
func (w *walker) addArgumentFinding(span jomini.Span, parameter, callee, why string) {
	facts := DescribeReference(Reference{Key: parameter})
	facts["why"], facts["callee"] = why, callee
	w.addFinding(CheckArgument, span, facts)
}

// textDatabases holds the database each key a localization's text writes refers to: a $key$, an
// @icon! and a #format.
var textDatabases = map[loc.SegmentClass]string{
	loc.SegmentKey:    schema.Localization,
	loc.SegmentIcon:   schema.GUITextIcons,
	loc.SegmentFormat: schema.GUITextFormats,
}

// Localizations walks the localizations of a file as Walk walks script. Each has a context
// that defines its key and refers to the keys its text writes, those of its data calls first.
func Localizations(gameSchema *schema.Schema, localizations []loc.Localization) []Context {
	contexts := make([]Context, len(localizations))
	for position, localization := range localizations {
		context := &contexts[position]
		context.Category, context.Defines = CategoryDefinition, true
		context.Copy = &schema.Copy{Database: schema.Localization, Key: localization.Key, Span: localization.KeySpan}
		for _, segment := range localization.Segments {
			if segment.SegmentClass == loc.SegmentDataCall && segment.DataCall != nil {
				context.References = append(context.References, listTextDataCall(gameSchema, *segment.DataCall)...)
			}

			for _, key := range loc.ListKeys(segment) {
				reference := Reference{Database: textDatabases[key.SegmentClass], Key: key.Text, Span: key.TextSpan}
				context.References = append(context.References, reference)
			}
		}

		judgeReferences(context.References)
	}

	return contexts
}

// listTextDataCall returns the references of a data call in a localization's text: those of its
// arguments, then the game concept it names where it is one step with no arguments and the format
// E, as in [faith|E], read in either case.
func listTextDataCall(gameSchema *schema.Schema, dataCall jomini.DataCall) []Reference {
	references := ListDataCallReferences(gameSchema, dataCall, "")
	if len(dataCall.Steps) != 1 || len(dataCall.Steps[0].Arguments) > 0 || !strings.EqualFold(dataCall.Suffix, "E") {
		return references
	}

	step := dataCall.Steps[0]

	return append(references, Reference{Database: gameSchema.Concepts, Key: step.Text, Span: step.Span})
}

// ListDataCallReferences returns a reference for each quoted argument of a data call, those of the
// data calls inside it included. The table of argument databases gives an argument's database by
// its place. Without a row it is the database of the data type a Show<type>Name function names,
// the saved scopes for a function of SCOPE that leads to a scope, else the database the function's
// return type stands for.
func ListDataCallReferences(gameSchema *schema.Schema, dataCall jomini.DataCall, baseType string) []Reference {
	dataCall, _ = gameSchema.ResolveMacro(dataCall, baseType)
	steps := gameSchema.ResolveDataCall(dataCall, baseType)
	if len(steps) == 0 {
		return nil
	}

	owner := baseType
	if _, isOwn := gameSchema.DataTypes[baseType].Functions[steps[0].Text]; !isOwn {
		owner = schema.GlobalDataType
	}

	var references []Reference
	for _, step := range steps {
		databases, hasRow := schema.LookupArgumentDatabases(step.Text)
		returned, cause := gameSchema.FindReturnDatabase(owner, step)
		for position, argument := range step.Arguments {
			if argument.DataCall != nil {
				references = append(references, ListDataCallReferences(gameSchema, *argument.DataCall, "")...)
			}

			reference := Reference{Database: returned, Key: argument.Text, Span: argument.Span, Cause: cause}
			if hasRow {
				reference.Database, reference.Cause = "", ""
				if position < len(databases) {
					reference.Database = databases[position]
				}
			}

			// the definition that holds a nested one is the argument before it, as in
			// GetDefine('NAI', 'X')
			if hasRow && position > 0 {
				reference.Key = gameSchema.JoinNested(reference.Database, step.Arguments[position-1].Text, argument.Text)
			}

			// an argument whose place the row leaves empty names nothing
			if argument.Quoted && !argument.Span.IsEmpty() && (!hasRow || reference.Database != "") {
				references = append(references, reference)
			}
		}

		owner = step.DataType
	}

	return references
}

// FindCallee returns the key a statement's key calls: the definition's key where the key is
// written with an argument in parentheses, as aptitude in aptitude(x), else the key itself.
func FindCallee(gameSchema *schema.Schema, tree *jomini.Tree, statement int32) string {
	span := tree.UnquotedSpan(tree.Statements[statement].Key)
	if step, _, ok := gameSchema.FindKeyCall(tree.TextAt(span), span.Start); ok {
		return step.Text
	}

	return tree.TextAt(span)
}

// heldBackBy returns the given cause where a fact of the source is only suggested, and "" where
// the source is PMT's own rows, which never accuse.
func heldBackBy(source schema.Source, cause schema.UnknownCause) schema.UnknownCause {
	if source.IsInferred() {
		return cause
	}

	return ""
}
