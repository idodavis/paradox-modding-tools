package walk

import (
	"path"
	"slices"
	"strconv"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/schema"
)

// definition.go finds what a statement defines during the walk.

// findDefinition returns the copy a statement defines, if it defines one.
func (w *walker) findDefinition(context *Context, statement int32) (schema.Copy, bool) {
	if strings.HasPrefix(w.key, "@") {
		return schema.Copy{Database: schema.Constant, Key: w.key, Span: w.span, Statement: statement, Local: true}, true
	}

	if copied, ok := w.findNested(context.Parent, statement); ok {
		return copied, true
	}

	switch w.file.Format {
	case files.FormatGUI:
		return w.findGUIDefinition(statement)
	case files.FormatAsset, files.FormatFont:
		return w.findAssetDefinition(statement)
	}

	return w.findScriptDefinition(context.Parent, statement)
}

// findNested returns the copy a statement defines inside another definition, as a policy inside an
// EU5 law. Where the database writes a separator, the key starts with its holder's, as NAI|X. A key
// a source lists as a field nests nothing: special_parameters = { number_of_spouses = 1 } in a CK3
// doctrine.
func (w *walker) findNested(parent *Context, statement int32) (schema.Copy, bool) {
	current := w.tree.Statements[statement]
	key, span := w.key, w.span
	if key == "" && current.IsValueAlone() {
		span = w.tree.UnquotedSpan(current.Value)
		key = w.tree.TextAt(span)
	}

	keys := parent.Keys
	if key == "" || w.database == nil || w.database.Declares(keys, key) {
		return schema.Copy{}, false
	}

	holder := parent.Copy
	for _, nesting := range w.database.Declaration.Nestings {
		isOwn := nesting.Database == ""
		hasHolder := holder != nil || w.database.Declaration.DefinedBy == schema.DefinedByNothing
		switch {
		case !jomini.MatchKeyPath(nesting.KeyPath, keys):
			continue
		case !hasHolder && (isOwn || path.Ext(nesting.Parent) == ""):
			continue
		case nesting.KeyPath == "" && !isNested(key, nesting, isOwn):
			continue
		}

		copied := schema.Copy{Database: nesting.JoinDatabase(), Key: key, Span: span, Statement: statement, Sets: nesting.Sets}
		if nesting.KeyField != "" {
			keySpan, ok := w.findKeySpan(statement, nesting.KeyField)
			if !ok {
				continue
			}

			copied.Key, copied.Span = w.tree.TextAt(keySpan), keySpan
		}

		if holder != nil {
			copied.Key = w.schema.JoinNested(copied.Database, holder.Key, copied.Key)
		}

		return copied, true
	}

	return schema.Copy{}, false
}

// isNested reports whether a key written directly in a definition opens a nested definition.
func isNested(key string, nesting schema.Nesting, isOwn bool) bool {
	fits, _ := path.Match(nesting.Keys, key)

	return fits || !isOwn && nesting.Keys == ""
}

// findKeySpan returns where a block writes its definition's key as the value of the given key,
// without quotes.
func (w *walker) findKeySpan(statement int32, keyField string) (jomini.Span, bool) {
	child, ok := w.tree.FindChild(statement, keyField)

	return w.tree.UnquotedSpan(w.tree.Statements[child].Value), ok
}

// A guiKey is a key of a GUI file.
type guiKey string

// guiKeyFields holds the keys whose block is a definition wherever it is written, each with the key
// inside the block whose value is the definition's key (CK3 gui/preload/textformatting.gui:6-7,
// gui/debug/placeholder_types_templates.gui:346-347).
var guiKeyFields = map[guiKey]string{"texticon": "icon", "format": "name"}

// findGUIDefinition returns the copy a statement of a GUI file defines: a declared type, template
// or block, as type my_button = button { }, a text format or icon named inside its block, or a top
// window.
func (w *walker) findGUIDefinition(statement int32) (schema.Copy, bool) {
	current := w.tree.Statements[statement]
	key, span := w.key, w.span
	lead := w.findLead(statement)

	switch keyField := guiKeyFields[guiKey(key)]; {
	case schema.IsGUIDeclaringKey(lead) && key != "":
		return w.makeGUICopy(schema.GUIDatabasePrefix+lead, key, span, statement)

	case schema.IsGUIDeclaringKey(key) && !current.Tag.IsEmpty():
		return w.makeGUICopy(schema.GUIDatabasePrefix+key, w.tree.TextAt(current.Tag), current.Tag, statement)

	case keyField != "":
		keySpan, _ := w.findKeySpan(statement, keyField)

		return w.makeGUICopy(schema.GUIDatabasePrefix+key, w.tree.TextAt(keySpan), keySpan, statement)

	case current.Parent == 0 && !current.Key.IsEmpty() && current.IsBlock():
		return w.makeGUICopy(schema.GUIWidgetDatabase, w.findWindowKey(statement), span, statement)
	}

	return schema.Copy{}, false
}

// makeGUICopy returns a copy of a GUI database. A local one, as a local_type, is also kept so that
// the rest of the file can call it.
func (w *walker) makeGUICopy(database, key string, span jomini.Span, statement int32) (schema.Copy, bool) {
	owner := w.schema.Databases[database]
	isLocal := owner != nil && owner.Declaration.Local
	if isLocal && key != "" {
		w.inline[key], _ = makeScripted(owner, key, w.tree, statement)
	}

	return schema.Copy{Database: database, Key: key, Span: span, Statement: statement, Local: isLocal}, key != ""
}

// findWindowKey returns the key of a top window of a GUI file: the name its block writes, else the
// file's own name where the file holds no other top block.
func (w *walker) findWindowKey(statement int32) string {
	if value, _ := w.tree.FindChildValue(statement, schema.GUIWidgetKey); value != "" {
		return value
	}

	for child := range w.tree.Children(0) {
		current := w.tree.Statements[child]
		if child != statement && !current.Key.IsEmpty() && current.IsBlock() {
			return ""
		}
	}

	return w.stem
}

// findAssetDefinition returns the copy a top block of an asset or a font file defines. Its database
// is the extension and the block's key, as asset.entity, and its key the value of the key the file
// type names.
func (w *walker) findAssetDefinition(statement int32) (schema.Copy, bool) {
	current := w.tree.Statements[statement]
	key, span := w.key, w.span
	if current.Parent != 0 || key == "" || !current.IsBlock() {
		return schema.Copy{}, false
	}

	defined := key
	if w.fileType.KeyField != "" {
		defined, _ = w.tree.FindChildValue(statement, w.fileType.KeyField)
	}

	database := strings.TrimPrefix(strings.ToLower(path.Ext(w.file.PathBelowStage())), ".") + "." + key

	return schema.Copy{Database: database, Key: defined, Span: span, Statement: statement}, defined != ""
}

// findScriptDefinition returns the copy a statement of a script file defines: one declared inline
// in an events file, as scripted_effect x = { }, or a top block of the file's database. An entry
// mode before the key, as in REPLACE:x, is split off.
func (w *walker) findScriptDefinition(parent *Context, statement int32) (schema.Copy, bool) {
	key, span := w.key, w.span
	if owner := w.schema.Databases[w.inlineDatabases[w.findLead(statement)]]; owner != nil && key != "" {
		return schema.Copy{Database: owner.Name, Key: key, Span: span, Statement: statement, Local: true}, true
	}

	database := w.database
	if database == nil || !holdsDefinitions(database, parent) {
		return schema.Copy{}, false
	}

	switch declaration := database.Declaration; {
	case declaration.DefinedBy != "":
		return schema.Copy{}, false

	case declaration.KeyField != "":
		keySpan, ok := w.findKeySpan(statement, declaration.KeyField)
		if !ok {
			return schema.Copy{}, false
		}

		// a macro's key comes before its parameters
		key, _, _ = strings.Cut(w.tree.TextAt(keySpan), "(")
		span = jomini.Span{Start: keySpan.Start, End: keySpan.Start + len(key)}
	}

	if key == "" || slices.Contains(database.Declaration.HolderKeys, key) {
		return schema.Copy{}, false
	}

	entryMode, key := w.dialect.SplitEntryMode(key)
	if database.Declaration.DatabaseType == schema.TypeEvent && !w.isEvent(key, statement) {
		return schema.Copy{}, false
	}

	// the key follows the entry mode and its colon
	span.Start = span.End - len(key)

	value, _ := w.tree.FindChildValue(statement, database.WinnerRule.PriorityKey)
	priority, _ := strconv.Atoi(value)

	return schema.Copy{
		Database: database.Name, Key: key, Span: span, Statement: statement, EntryMode: entryMode,
		Priority: priority, Local: database.Declaration.Local,
	}, true
}

// holdsDefinitions reports whether the statements inside a block are definitions of the file's
// database, as at the top of a file and inside a block that only holds them.
func holdsDefinitions(database *schema.Database, block *Context) bool {
	for ; block.Parent != nil; block = block.Parent {
		if block.Defines || !slices.Contains(database.Declaration.HolderKeys, block.Key) {
			return false
		}
	}

	return true
}

// isEvent reports whether a top key is an event's: a namespace the file declares above it, a dot
// and an id, as my_events.1. A namespace another file declares is not read.
func (w *walker) isEvent(key string, statement int32) bool {
	return slices.ContainsFunc(w.contexts[0].Namespaces, func(declaring int32) bool {
		namespace := w.tree.Unquoted(w.tree.Statements[declaring].Value)

		return declaring < statement && strings.HasPrefix(key, namespace+".") && len(key) > len(namespace)+1
	})
}

// judgeEntryMode records a finding for an entry mode written where the database does not read
// one: at the top of a file where entry modes go inside a block that holds definitions, or the
// other way round.
func (w *walker) judgeEntryMode(statement int32, copied schema.Copy) {
	database := w.schema.Databases[copied.Database]
	if database == nil || copied.EntryMode == "" || !copied.IsOwn() {
		return
	}

	isTop, entryModes := w.tree.Statements[statement].Parent == 0, database.WinnerRule.EntryModes
	if entryModes == 0 || entryModes == schema.EntryModeTop && isTop || entryModes == schema.EntryModeInside && !isTop {
		return
	}

	facts := DescribeReference(Reference{Database: copied.Database, Key: copied.Key})
	facts["entryMode"] = copied.EntryMode
	written := jomini.Span{Start: copied.Span.Start - len(copied.EntryMode) - 1, End: copied.Span.Start}
	w.addFinding(CheckEntryMode, written, facts)
}

// FindTextKey returns the statement that writes the localization key of one of a definition's
// texts, as title = my_event.t does. In a block that picks the text, as a triggered description,
// it is the first key in the block. A quoted sentence is no key.
func FindTextKey(tree *jomini.Tree, statement int32, key string) (int32, bool) {
	child, ok := tree.FindChild(statement, key)
	if !ok {
		return 0, false
	}

	for position := child; position < tree.Statements[child].Last; position++ {
		current := tree.Statements[position]
		written := tree.TextAt(current.Key)
		isText := written == schema.DescriptionKey || written == schema.TextKey && current.Parent == child
		if (position == child || isText) && current.ValueClass.IsIdentifier() {
			return position, true
		}
	}

	return 0, false
}
