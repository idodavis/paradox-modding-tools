package document

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"

	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/schema"
)

// walkDefinitions walks a script file into the document's records, with the statements that
// define their keys listed first: a top statement, or one written inside a block where its
// database's definitions are. A file that is one definition is walked as that definition's block,
// and so is a file whose top statements define nothing, as its database's. A namespace's
// declaration is a record with nothing to look up, and any other top statement that defines
// nothing is walked with nothing known of it.
func (w *walk) walkDefinitions() {
	w.defined = maps.Collect(w.schema.ListDefinitions(w.tree, w.file.PathBelowStage()))
	if database, ok := w.defined[0]; ok {
		w.document.Records = w.walkDefinition(0, database).Records

		return
	}

	for top := range w.tree.Children(0) {
		current := w.tree.Statements[top]
		if !current.IsBlock() && w.tree.TextAt(current.Key) == w.schema.NamespaceKey {
			namespace := w.tree.Unquoted(current.Value)
			w.namespaces = append(w.namespaces, namespace)
			w.document.Records = append(w.document.Records, Record{Value: namespace, Site: w.makeSite(current.Span)})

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
func (w *walk) walkDefinition(statement int32, database *schema.Database) Record {
	key, span, entryMode := w.schema.ReadKey(w.tree, statement, database, w.file.PathBelowStage())
	defining := Occurrence{
		Database: database.Key, Key: key, Role: RoleDefines, Site: w.makeSite(span), Holder: w.holder,
		EntryMode: entryMode, Hash: w.tree.HashStatement(statement), Date: w.date,
	}
	if priority, ok := w.tree.FindChildValue(statement, database.PriorityField); ok {
		// A priority that is no whole number is none.
		written, _ := strconv.ParseInt(priority, 10, 32)
		defining.Priority = int32(written)
	}

	// A lead names what a top statement defines, and nothing of the file itself.
	if found, ok := w.schema.FindLead(w.tree, statement); ok && statement != 0 {
		defining.Local = found.Local && w.tree.Statements[statement].Parent == 0
	}

	if w.tree.Statements[statement].KeyClass == jomini.TokenEventID && len(w.namespaces) > 0 {
		w.findWrongNamespace(span)
	}

	// A file whose top statements define nothing has no key, and is walked as its database's block.
	holder, declared, ownScope := w.holder, w.declared, w.ownScope
	savedScopes, saving, temporaryScopes, countedScopes := w.savedScopes, w.saving, w.temporaryScopes, w.countedScopes
	w.declared, w.ownScope = database.Definitions[key], w.readOwnScope(statement, database)
	if key != "" {
		w.holder = int32(len(w.document.Occurrences))
		w.document.Occurrences = append(w.document.Occurrences, defining)
	}

	inside := block{
		field: &database.Field, holds: cmp.Or(database.Value, schema.ValueFields),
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

	record.Reference = &defining
	w.holder, w.declared, w.ownScope = holder, declared, ownScope
	w.savedScopes, w.saving, w.temporaryScopes, w.countedScopes = savedScopes, saving, temporaryScopes, countedScopes

	return record
}

// readOwnScope returns the scope a definition's own line gives its script: what it writes under
// its database's scope field, which is the scope type itself or the one the database's row names
// for it, and where it writes none, the scope the row gives every definition. It returns the zero
// scope for a database with no scope field, whose scope is counted, and a scope not known where
// neither the line nor the row names a scope type.
func (w *walk) readOwnScope(statement int32, database *schema.Database) scope {
	if database.ScopeField == "" {
		return scope{}
	}

	written, isWritten := w.tree.FindChildValue(statement, database.ScopeField)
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
	if slices.Contains(w.namespaces, namespace) {
		return
	}

	w.find("wrong-namespace", key, w.tree.TextAt(key), strings.Join(w.namespaces, ", "))
}

// startScript returns a block that script starts in, with the scope it starts in: what the dumps
// declare for the definition; else what the definition's own line or its database's row gives;
// else the one scope type every trigger and effect of the field's blocks is supported in, counted
// over the database; else the same counted in this block alone. Where none tells, or a key above
// the block led to a scope already, the scope it started in is not known. A root the block has
// already stands.
func (w *walk) startScript(statement int32, inside block) block {
	unknown := scope{cause: causeUnknownStart}
	inside.inScript, inside.previous = true, unknown
	if inside.scope != (scope{}) {
		inside.root = unknown

		return inside
	}

	inside.scope = unknown
	switch counted := w.schema.FilterScopes(nil, w.tree, statement); {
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
	database, key, ok := w.schema.FindFileDefinition(w.file.PathBelowStage())
	if !ok {
		return
	}

	w.holder = int32(len(w.document.Occurrences))
	w.document.Occurrences = append(w.document.Occurrences, Occurrence{
		Database: database.Key, Key: key, Role: RoleDefines, Site: w.makeSite(jomini.Span{}), Holder: noHolder,
		Hash: w.tree.HashStatement(0),
	})
}

// walkWidget returns the record of one statement of a GUI file, with the records of the statements
// its block holds. A statement with a lead the schema knows defines its key: a type, or a
// template. No key of a GUI file is looked up, so its records hold no field and no cause.
func (w *walk) walkWidget(statement int32) Record {
	current := w.tree.Statements[statement]
	record := Record{Value: w.tree.Unquoted(current.Value), Site: w.makeSite(current.Span)}
	if dataCall, ok := w.tree.ParseBracketed(current.Value); ok {
		w.findDataFunctions(dataCall)
	}

	// A type's key is its statement's, as in type x = button { }, and a template's the tag of its
	// block, as in template x { }.
	key := current.Key
	if key.IsEmpty() {
		key = current.Tag
	}

	holder := w.holder
	if found, ok := w.schema.FindLead(w.tree, statement); ok && !key.IsEmpty() {
		record.Reference = &Occurrence{
			Database: found.Database, Key: w.tree.Unquoted(key), Role: RoleDefines, Site: w.makeSite(key),
			Holder: noHolder, Hash: w.tree.HashStatement(statement), Local: found.Local,
		}
		w.holder = int32(len(w.document.Occurrences))
		w.document.Occurrences = append(w.document.Occurrences, *record.Reference)
	}

	for child := range w.tree.Children(statement) {
		record.Records = append(record.Records, w.walkWidget(child))
	}

	w.holder = holder

	return record
}
