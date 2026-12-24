package document

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/schema"
)

// walkDefinitions walks a script file into the document's records. A statement that defines its
// key is a top statement, or one written inside a block where its database's definitions are. A
// file that is one definition is walked as that definition's block,
// and so is a file whose top statements define nothing, as its database's. A namespace's
// declaration is a record with nothing to look up, and any other top statement that defines
// nothing is walked with nothing known of it.
func (w *walk) walkDefinitions() {
	if database, ok := w.defined[w.tree.File()]; ok {
		w.document.Records = w.walkDefinition(w.tree.File(), database).Records

		return
	}

	for top := range w.tree.File().Children() {
		if !top.IsBlock() && top.Key() == w.schema.NamespaceKey {
			w.document.Namespaces = append(w.document.Namespaces, top.Value())
			w.document.Records = append(w.document.Records, Record{
				Statement: top, Key: w.schema.NamespaceKey, Value: top.Value(), Site: w.makeSite(top.Span),
			})

			continue
		}

		w.document.Records = append(w.document.Records, w.walkStatement(top, block{}))
	}
}

// walkDefinition returns the record of a statement that defines its key in a database, and adds
// the occurrence that defines it. Every occurrence written in the definition has it as its
// holder, a definition written inside it too.
//
// A definition that saves a scope is walked twice: the first walk lists what it saves, and the
// second knows each saved scope wherever the definition writes it.
func (w *walk) walkDefinition(statement *jomini.Statement, database *schema.Database) Record {
	key, span, entryMode := w.schema.ReadKey(statement, database, w.file.PathBelowStage())
	defining := &Occurrence{
		Database: database.Key, Key: key, Role: RoleDefines, Site: w.makeSite(span), Holder: w.holder,
		EntryMode: entryMode, Hash: statement.Hash(), Date: w.date, Parameters: w.listParameters(statement),
	}
	if priority, ok := statement.FindChildValue(database.PriorityField); ok {
		// A priority that is no whole number is none.
		written, _ := strconv.ParseInt(priority, 10, 32)
		defining.Priority = int32(written)
	}

	defining.Subgroup, _ = statement.FindChildValue(database.SubgroupField)
	if database.NeedsNamespace {
		defining.Subgroup, _, _ = strings.Cut(key, ".")
	}

	// A lead names what a top statement defines, and nothing of the file itself.
	if found, ok := w.schema.FindLead(statement); ok {
		defining.Local = found.Local && statement.Parent().IsFile()
	}

	if entryMode != "" && database.TakesEntryModes == schema.EntryModesNone {
		modeSpan := jomini.Span{Start: span.Start - len(entryMode) - 1, End: span.Start}
		w.find("misplaced-entry-mode", modeSpan, key, entryMode).Edit = &jomini.Edit{Span: modeSpan}
	}

	if statement.KeyClass == jomini.TokenEventID && len(w.document.Namespaces) > 0 {
		w.findWrongNamespace(span)
	}

	// A file whose top statements define nothing has no key, and is walked as its database's block.
	holder, definition, declared, ownScope := w.holder, w.definition, w.declared, w.ownScope
	savedScopes, saving, temporaryScopes, countedScopes := w.savedScopes, w.saving, w.temporaryScopes, w.countedScopes
	w.declared, w.ownScope = database.Definitions[key], w.readOwnScope(statement, database)
	if key != "" {
		defining = w.addOccurrence(*defining)
		w.holder, w.definition = defining.Position, statement
	}

	inside := block{
		field: &database.Field, shape: cmp.Or(database.Value, schema.ValueFields),
		source: cmp.Or(database.Source, schema.SourceVanilla),
	}

	// A definition that is script runs from other script, in a root only that knows.
	if inside.holdsScript() {
		inside.root = scope{cause: causeUnknownStart}
	}

	occurrences, findings := len(w.document.Occurrences), len(w.document.Findings)
	w.savedScopes, w.saving, w.temporaryScopes = nil, map[string]scope{}, map[string]scope{}
	w.countedScopes = w.countSavedScopes(statement)
	record := w.makeRecord(statement, &database.Field, block{}, inside)
	if len(w.saving) > 0 {
		w.document.Occurrences, w.document.Findings = w.document.Occurrences[:occurrences], w.document.Findings[:findings]
		w.savedScopes, w.saving = w.saving, map[string]scope{}
		record = w.makeRecord(statement, &database.Field, block{}, inside)
	}

	record.Reference = defining
	w.holder, w.definition, w.declared, w.ownScope = holder, definition, declared, ownScope
	w.savedScopes, w.saving, w.temporaryScopes, w.countedScopes = savedScopes, saving, temporaryScopes, countedScopes

	return record
}

// listParameters returns the parameters a definition's block uses, in the order first used, each as
// an occurrence's Parameters has it.
func (w *walk) listParameters(statement *jomini.Statement) []string {
	if !strings.Contains(statement.Text(), "$") {
		return nil
	}

	var parameters []string
	for inside := range statement.Descendants() {
		for _, span := range []jomini.Span{inside.KeySpan, inside.TagSpan, inside.ValueSpan} {
			for _, used := range jomini.ListParameters(w.tree.TextAt(span), span.Start) {
				key, written := w.tree.TextAt(used.Key), w.text[used.Key.Start:used.Span.End-1]
				isSame := func(parameter string) bool {
					return parameter == key || strings.HasPrefix(parameter, key+DefaultSeparator)
				}
				position := slices.IndexFunc(parameters, isSame)
				if position < 0 {
					parameters = append(parameters, written)
				} else if written == key {
					parameters[position] = key
				}
			}
		}
	}

	return parameters
}

// readOwnScope returns the scope a definition's own line gives its script: what it writes under
// its database's scope field, which is the scope type itself or the one the database's row names
// for it, and where it writes none, the scope the row gives every definition. It returns the zero
// scope for a database with no scope field, whose scope is counted, and a scope not known where
// neither the line nor the row names a scope type.
func (w *walk) readOwnScope(statement *jomini.Statement, database *schema.Database) scope {
	if database.ScopeField == "" {
		return scope{}
	}

	written, isWritten := statement.FindChildValue(database.ScopeField)
	switch {
	case isWritten && len(database.ScopeValues) > 0:
		written = database.ScopeValues[written]
	case !isWritten && len(database.OutputScopes) == 1:
		written = database.OutputScopes[0]
	}

	if written == "" {
		return scope{cause: causeUnknownStart}
	}

	return scope{scopeType: written, isDeclared: true}
}

// findWrongNamespace adds a finding for an event whose key opens with none of the namespaces the
// file declares above it. A file that declares none is not judged: a key written as an event's
// may be another database's, as a scheme's pulse action is.
func (w *walk) findWrongNamespace(key jomini.Span) {
	namespace, _, _ := strings.Cut(w.tree.TextAt(key), ".")
	if slices.Contains(w.document.Namespaces, namespace) {
		return
	}

	w.find("wrong-namespace", key, w.tree.TextAt(key), strings.Join(w.document.Namespaces, ", "))
}

// startScript returns a block that script starts in, with the scope it starts in: what the dumps
// declare for the definition; else what the definition's own line or its database's row gives;
// else the one scope type every trigger and effect of the field's blocks is supported in, counted
// over the database; else the same counted in this block alone. Where none tells, or a key above
// the block led to a scope already, the scope it started in is not known. A root the block has
// already stands.
func (w *walk) startScript(statement *jomini.Statement, inside block) block {
	unknown := scope{cause: causeUnknownStart}
	inside.inScript, inside.previous = true, unknown
	if inside.scope != (scope{}) {
		inside.root = unknown

		return inside
	}

	inside.scope = unknown
	switch counted := w.schema.FilterScopes(nil, statement); {
	case w.declared != nil && len(w.declared.OutputScopes) == 1:
		inside.scope = scope{scopeType: w.declared.OutputScopes[0], isDeclared: true}
	case w.ownScope != (scope{}):
		inside.scope = w.ownScope
	case inside.field != nil && len(inside.field.OutputScopes) == 1:
		inside.scope = scope{scopeType: inside.field.OutputScopes[0]}
	case len(counted) == 1:
		inside.scope = scope{scopeType: counted[0]}
	}

	inside.root = cmp.Or(inside.root, inside.scope)

	return inside
}

// defineFile adds the occurrence of a GUI file that is one definition, keyed by the file's name,
// as a widget of an event's window is, and makes it the holder of what the file writes. A file
// that is none adds nothing.
func (w *walk) defineFile() {
	file := w.tree.File()
	database, ok := w.defined[file]
	if !ok {
		return
	}

	key, _, _ := w.schema.ReadKey(file, database, w.file.PathBelowStage())
	w.holder, w.definition = w.addOccurrence(Occurrence{
		Database: database.Key, Key: key, Role: RoleDefines, Site: w.makeSite(jomini.Span{}), Holder: noHolder,
		Hash: file.Hash(),
	}).Position, file
}

// walkWidgets returns the records of the statements in one block of a GUI file. A word before a
// statement, as template in template x { }, is that statement's keyword and has no record.
func (w *walk) walkWidgets(block *jomini.Statement) []Record {
	var records []Record
	for child := range block.Children() {
		after, ok := child.FindSiblingAfter()
		if isKeyword := ok && child.IsValueAlone() && findKeyword(after) != ""; !isKeyword {
			records = append(records, w.walkWidget(child))
		}
	}

	return records
}

// findKeyword returns the word written before a statement of a GUI file, and "" where there is
// none: a value after another, as in size = { 10 10 }, is the next of a list.
func findKeyword(statement *jomini.Statement) string {
	before, ok := statement.FindLead()
	if !ok || statement.IsValueAlone() {
		return ""
	}

	return before.Value()
}

// walkWidget returns the record of one statement of a GUI file, with the records of the statements
// its block holds. One that defines nothing has the field the schema's GUI types have for its key.
// No record of a GUI file has a cause.
func (w *walk) walkWidget(statement *jomini.Statement) Record {
	w.isOwn = w.holder != noHolder && statement.Parent() == w.definition
	record := Record{
		Statement: statement, Key: statement.Key(), Keyword: findKeyword(statement), Tag: statement.Tag(),
		Value: statement.Value(), Site: w.makeSite(statement.Span),
	}
	if dataCall, ok := w.tree.ParseBracketed(statement.ValueSpan); ok {
		w.walkDataCall(dataCall, record.Key)
	}

	// A key of a widget is what the widget is made of, whether it sets a property or opens a child.
	if statement.KeyClass == jomini.TokenIdentifier {
		w.document.categories[statement.Position].key = CategoryField
	}

	holder, definition := w.holder, w.definition
	record.Reference = w.defineWidget(statement, record.Keyword)
	if record.Reference == nil {
		record.Field = w.widgetFields[record.Key]
		record.Reference = w.addWidgetReference(record)
	}

	record.Records = w.walkWidgets(statement)
	w.holder, w.definition = holder, definition

	return record
}

// defineWidget adds the occurrence of what a statement of a GUI file defines, makes it the holder
// of what its block writes, and adds the reference a type makes to its base. It returns nil for a
// statement that defines nothing. A type or a template is told by its lead. A type's key is its
// statement's, as in type x = button { }, and a template's the tag of its block, as in
// template x { }. Any other, as a text's format, has the key its database's row says.
func (w *walk) defineWidget(statement *jomini.Statement, keyword string) *Occurrence {
	key := cmp.Or(statement.KeySpan, statement.TagSpan)
	found, ok := w.schema.FindLead(statement)
	if database := w.defined[statement]; !ok && database != nil {
		_, key, _ = w.schema.ReadKey(statement, database, w.file.PathBelowStage())
		found.Database, ok = database.Key, true
	}

	if !ok || key.IsEmpty() {
		return nil
	}

	defining := w.addOccurrence(Occurrence{
		Database: found.Database, Key: w.tree.Unquoted(key), Role: RoleDefines, Site: w.makeSite(key),
		Holder: noHolder, Hash: statement.Hash(), Local: found.Local,
	})
	w.holder, w.definition, w.isOwn = defining.Position, statement, true
	if base := w.widgetFields[keyword]; base != nil && key == statement.KeySpan && !statement.TagSpan.IsEmpty() {
		w.addReference(base.Value, w.tree.UnquotedSpan(statement.TagSpan), keyword)
	}

	return defining
}

// addWidgetReference adds the reference a statement of a GUI file makes, and returns it: a key
// before a block that is no field of a widget names a type, and a plain value what its field takes.
// It returns nil for a statement that makes none, as for a value that is a data call. A text is
// taken for a localization key only where it is one word with an underscore, since any other is
// shown as it is written.
func (w *walk) addWidgetReference(record Record) *Occurrence {
	statement := record.Statement
	isKey := statement.ValueClass.IsIdentifier() && strings.Contains(record.Value, "_")
	switch {
	case statement.KeyClass != jomini.TokenIdentifier:
		return nil
	case statement.IsBlock() && record.Field == nil:
		return w.addReference(schema.GUITypes, statement.KeySpan, "")
	case statement.IsBlock() || record.Field == nil || record.Field.Value == "":
		return nil
	case record.Value == "" || statement.ValueClass == jomini.TokenDataCall:
		return nil
	case record.Field.Value == schema.ValueLocalization && !isKey:
		return nil
	}

	return w.addReference(record.Field.Value, statement.UnquotedValueSpan(), record.Key)
}
