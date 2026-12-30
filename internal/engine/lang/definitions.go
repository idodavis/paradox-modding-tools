package lang

import (
	"path"
	"slices"
	"strconv"
	"strings"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/facts"
)

var guiDeclaringLeads = map[string]string{
	"type":           GUITypesDatabase,
	"local_type":     GUITypesDatabase,
	"template":       GUITemplatesDatabase,
	"local_template": GUITemplatesDatabase,
	"block":          GUIBlocksDatabase,
}

var namedBlockKeys = map[string][2]string{
	TextIconDatabase: {"texticon", "icon"},
	"entities":       {"entity", LabelKey},
	"meshes":         {"pdxmesh", LabelKey},
}

func (w *walker) findDefinition(stmt int32, depth int) (Copy, bool) {
	label, span := w.frames[depth].label, w.frames[depth].span
	if strings.HasPrefix(label, "@") {
		return Copy{
			Database:  ConstantsDatabase,
			Name:      label,
			Span:      span,
			Statement: stmt,
			Local:     true,
		}, true
	}

	switch w.file.Format {
	case game.FormatGUI:
		return w.findGUIDefinition(stmt, depth)

	case game.FormatAsset, game.FormatFont:
		return w.findAssetDefinition(stmt, depth)
	}

	return w.findScriptDefinition(stmt, depth)
}

func (w *walker) findGUIDefinition(stmt int32, depth int) (Copy, bool) {
	current := w.tree.Statements[stmt]
	label, span := w.frames[depth].label, w.frames[depth].span
	lead := w.findLead(stmt)

	if dbName, ok := guiDeclaringLeads[lead]; ok && label != "" {
		return w.makeGUIDefinition(dbName, label, span, stmt, strings.HasPrefix(lead, "local_"))
	}

	if dbName, ok := guiDeclaringLeads[label]; ok && !current.Tag.IsEmpty() {
		tagSpan := w.tree.UnquotedSpan(current.Tag)
		tagText := w.tree.Text(tagSpan)

		return w.makeGUIDefinition(dbName, tagText, tagSpan, stmt, strings.HasPrefix(label, "local_"))
	}

	if def, ok := w.matchFileDatabases(stmt, depth); ok {
		return def, true
	}

	if depth == 1 && !current.Key.IsEmpty() && current.IsBlock() && label != "types" && label != "template" {
		winName := w.findWindowLabel(stmt)

		return w.makeGUIDefinition(GUIWindowsDatabase, winName, span, stmt, false)
	}

	return Copy{}, false
}

func (w *walker) makeGUIDefinition(
	database, key string, span jomini.Span, stmt int32, local bool,
) (Copy, bool) {
	if key == "" {
		return Copy{}, false
	}

	owner := w.schema.Databases[database]
	if local && owner != nil {
		w.inline[key], _ = w.schema.makeScripted(owner, key, w.tree, stmt)
	}

	return Copy{
		Database:  database,
		Name:      key,
		Span:      span,
		Statement: stmt,
		Local:     local,
	}, true
}

func (w *walker) findWindowLabel(stmt int32) string {
	if value, _ := w.tree.FindChildValue(stmt, GUIWidgetKey); value != "" {
		return value
	}

	for child := range w.tree.Children(0) {
		current := w.tree.Statements[child]
		if child != stmt && !current.Key.IsEmpty() && current.IsBlock() {
			return ""
		}
	}

	return w.stem
}

func (w *walker) findAssetDefinition(stmt int32, depth int) (Copy, bool) {
	if def, ok := w.matchFileDatabases(stmt, depth); ok {
		return def, true
	}

	current := w.tree.Statements[stmt]
	key, span := w.frames[depth].label, w.frames[depth].span
	if depth != 1 || key == "" || !current.IsBlock() {
		return Copy{}, false
	}

	nameKey := ""
	if strings.EqualFold(path.Ext(w.rel), ".asset") || strings.EqualFold(path.Ext(w.rel), ".font") {
		nameKey = "name"
	}

	defName := key
	if nameKey != "" {
		if val, ok := w.tree.FindChildValue(stmt, nameKey); ok && val != "" {
			defName = val
		}
	}

	ext := strings.TrimPrefix(strings.ToLower(path.Ext(w.rel)), ".")

	return Copy{
		Database:  ext + "_" + key,
		Name:      defName,
		Span:      span,
		Statement: stmt,
	}, defName != ""
}

func (w *walker) findScriptDefinition(stmt int32, depth int) (Copy, bool) {
	label, span := w.frames[depth].label, w.frames[depth].span
	if lead := w.findLead(stmt); lead != "" {
		if owner := w.schema.Databases[w.declaring[lead]]; owner != nil && label != "" {
			return Copy{
				Database:  owner.Name,
				Name:      label,
				Span:      span,
				Statement: stmt,
				Local:     true,
			}, true
		}
	}

	return w.matchFileDatabases(stmt, depth)
}

func (w *walker) matchFileDatabases(stmt int32, depth int) (Copy, bool) {
	current := w.tree.Statements[stmt]
	label, span := w.frames[depth].label, w.frames[depth].span
	insidePath := w.frames[depth-1].filePath

	isField := label != "" && len(insidePath) > 0 && w.database.DeclaresField(w.frames[depth-1].path, label)
	for _, db := range w.fileDatabases {
		if isField && db != w.database && db.Facts.Key.Kind != facts.KeyField {
			continue
		}

		if def, ok := w.extractDatabaseCopy(db, current, stmt, depth, label, span, insidePath); ok {
			return def, true
		}
	}

	return Copy{}, false
}

func (w *walker) extractDatabaseCopy(
	db *Database, current jomini.Statement,
	stmt int32, depth int, label string, span jomini.Span, insidePath []string,
) (Copy, bool) {
	if db.Name == DefinesDatabase {
		return w.extractDefineCopy(db, current, stmt, depth, label, span, insidePath)
	}

	if pair, ok := namedBlockKeys[db.Name]; ok {
		return w.extractNamedBlockCopy(db, pair[0], pair[1], current, stmt, label)
	}

	insides := db.Facts.Inside
	if len(insides) == 0 {
		insides = []string{""}
	}

	for _, inside := range insides {
		if def, ok := w.extractInsideCopy(db, inside, current, stmt, depth, label, span, insidePath); ok {
			return def, true
		}
	}

	return Copy{}, false
}

func (w *walker) extractDefineCopy(
	db *Database, current jomini.Statement,
	stmt int32, depth int, label string, span jomini.Span, insidePath []string,
) (Copy, bool) {
	if label == "" || slices.Contains(db.Facts.Skip, label) {
		return Copy{}, false
	}

	if depth == 1 && current.IsBlock() {
		return Copy{Database: db.Name, Name: label, Span: span, Statement: stmt, Sets: true}, true
	}

	if len(insidePath) != 1 {
		return Copy{}, false
	}

	return Copy{
		Database:  db.Name,
		Name:      w.schema.JoinNested(db.Name, insidePath[0], label),
		Span:      span,
		Statement: stmt,
	}, true
}

func (w *walker) extractNamedBlockCopy(
	db *Database, blockKey, fieldKey string, current jomini.Statement, stmt int32, label string,
) (Copy, bool) {
	if !current.IsBlock() || label != blockKey {
		return Copy{}, false
	}

	nameSpan, ok := w.findNameSpan(stmt, fieldKey)
	if !ok {
		return Copy{}, false
	}

	nameText := w.tree.Text(nameSpan)

	return Copy{
		Database:  db.Name,
		Name:      nameText,
		Span:      nameSpan,
		Statement: stmt,
	}, nameText != ""
}

func (w *walker) extractInsideCopy(
	db *Database, inside string, current jomini.Statement,
	stmt int32, depth int, label string, span jomini.Span, insidePath []string,
) (Copy, bool) {
	switch db.Facts.Key.Kind {
	case facts.KeyNone, facts.KeyFileName, facts.KeyFileNameFrom, facts.KeyFirstColumn:
		return Copy{}, false

	case facts.KeyValue:
		return w.extractValueCopy(db, inside, current, stmt, insidePath)

	case facts.KeyOrValue:
		if def, ok := w.extractStmtCopy(db, inside, stmt, label, span, insidePath); ok {
			return def, true
		}

		return w.extractValueCopy(db, inside, current, stmt, insidePath)

	case facts.KeyField:
		return w.extractFieldCopy(db, inside, db.Facts.Key.Name, current, stmt, depth, label, insidePath)

	default:
		return w.extractStmtCopy(db, inside, stmt, label, span, insidePath)
	}
}

func (w *walker) extractValueCopy(
	db *Database, inside string, current jomini.Statement, stmt int32, insidePath []string,
) (Copy, bool) {
	if !current.IsListed() || !jomini.MatchKeyPath(inside, insidePath) {
		return Copy{}, false
	}

	valSpan := w.tree.UnquotedSpan(current.Value)
	valText := w.tree.Text(valSpan)
	if valText == "" || slices.Contains(db.Facts.Skip, valText) {
		return Copy{}, false
	}

	return Copy{
		Database:  db.Name,
		Name:      valText,
		Span:      valSpan,
		Statement: stmt,
		Sets:      db.HasSets() && db.Facts.Kind == "",
	}, true
}

func (w *walker) extractStmtCopy(
	db *Database, inside string, stmt int32, label string, span jomini.Span, insidePath []string,
) (Copy, bool) {
	if label == "" || !jomini.MatchKeyPath(inside, insidePath) {
		return Copy{}, false
	}

	mode, cleanName := SplitEntryMode(label, w.schema.EntryModes)
	if slices.Contains(db.Facts.Skip, cleanName) || slices.Contains(db.Facts.Skip, label) {
		return Copy{}, false
	}

	if db.Facts.Key.Kind == facts.KeyPattern {
		if fits, _ := path.Match(db.Facts.Key.Name, cleanName); !fits {
			return Copy{}, false
		}
	}

	if db.Facts.Kind == KindEvent && !w.isDeclaredEvent(cleanName, stmt) {
		return Copy{}, false
	}

	if mode != "" {
		span.Start = span.End - len(cleanName)
	}

	priorityVal, _ := w.tree.FindChildValue(stmt, db.Facts.Keep.Priority)
	priority, _ := strconv.Atoi(priorityVal)

	return Copy{
		Database:  db.Name,
		Name:      cleanName,
		Span:      span,
		Statement: stmt,
		Mode:      mode,
		Priority:  priority,
		Sets:      db.HasSets() && db.Name != "characters",
	}, true
}

func (w *walker) extractFieldCopy(
	db *Database, inside, fieldKey string, current jomini.Statement,
	stmt int32, depth int, label string, insidePath []string,
) (Copy, bool) {
	if current.IsBlock() && jomini.MatchKeyPath(inside, insidePath) {
		nameSpan, ok := w.findNameSpan(stmt, fieldKey)
		if !ok {
			return Copy{}, false
		}

		rawName := w.tree.Text(nameSpan)
		cleanName, _, _ := strings.Cut(rawName, "(")
		if cleanName == "" {
			return Copy{}, false
		}

		trimmedSpan := jomini.Span{Start: nameSpan.Start, End: nameSpan.Start + len(cleanName)}

		return Copy{
			Database:  db.Name,
			Name:      cleanName,
			Span:      trimmedSpan,
			Statement: stmt,
		}, true
	}

	if !current.IsBlock() && inside == "" && depth == 2 && label == fieldKey {
		valSpan := w.tree.UnquotedSpan(current.Value)
		valText := w.tree.Text(valSpan)
		if valText == "" {
			return Copy{}, false
		}

		return Copy{
			Database:  db.Name,
			Name:      valText,
			Span:      valSpan,
			Statement: stmt,
			Alias:     true,
		}, true
	}

	return Copy{}, false
}

func (w *walker) findNameSpan(stmt int32, nameKey string) (jomini.Span, bool) {
	child, ok := w.tree.FindChild(stmt, nameKey)
	if !ok {
		return jomini.Span{}, false
	}

	return w.tree.UnquotedSpan(w.tree.Statements[child].Value), true
}

func (w *walker) isDeclaredEvent(key string, stmt int32) bool {
	return slices.ContainsFunc(w.frames[0].record.Namespaces, func(decl int32) bool {
		ns := w.tree.Unquoted(w.tree.Statements[decl].Value)

		return decl < stmt && strings.HasPrefix(key, ns+".") && len(key) > len(ns)+1
	})
}

func (w *walker) judgeEntryMode(definition Copy) {
	if definition.Mode == "" || !definition.IsOwn() {
		return
	}

	db := w.schema.Databases[definition.Database]
	if db == nil || len(db.WinnerRule.Modes) > 0 || !db.WinnerRule.ModesKnown {
		return
	}

	modeSpan := jomini.Span{
		Start: definition.Span.Start - len(definition.Mode) - 1,
		End:   definition.Span.Start,
	}
	w.addMisplacedMode(modeSpan, Reference{Database: db.Name, Name: definition.Name}, definition.Mode)
}

func (w *walker) addMisplacedMode(span jomini.Span, reference Reference, mode string) {
	// Whether a database takes modes is sure, whatever its entry's other facts rest on.
	diag := jomini.MakeDiagnostic(CheckMisplacedEntryMode, span, facts.Certain, reference.Name, mode)
	diag.Facts = DescribeReference(reference)
	diag.Facts["mode"] = mode
	w.diagnostics = append(w.diagnostics, diag)
}

func (w *walker) judgeWrapperEntryMode(depth int) {
	if len(w.schema.EntryModes) == 0 || len(w.fileDatabases) == 0 {
		return
	}

	label, span := w.frames[depth].label, w.frames[depth].span
	mode, cleanName := SplitEntryMode(label, w.schema.EntryModes)
	if mode == "" {
		return
	}

	wrapped := slices.IndexFunc(w.fileDatabases, func(db *Database) bool {
		return len(db.WinnerRule.Modes) > 0 && db.IsWrapped()
	})
	if wrapped < 0 {
		return
	}

	modeSpan := jomini.Span{Start: span.Start, End: span.Start + len(mode) + 1}
	w.addMisplacedMode(modeSpan, Reference{Database: w.fileDatabases[wrapped].Name, Name: cleanName}, mode)
}

// FindTextKey returns the child statement writing a definition's title or desc localization key.
func FindTextKey(tree *jomini.Tree, stmt int32, key string) (int32, bool) {
	child, ok := tree.FindChild(stmt, key)
	if !ok {
		return 0, false
	}

	for pos := child; pos < tree.Statements[child].Last; pos++ {
		current := tree.Statements[pos]
		field := tree.Text(current.Key)
		isText := field == DescriptionKey || (field == LabelKey && current.Parent == child)
		if (pos == child || isText) && current.ValueClass.IsIdentifier() {
			return pos, true
		}
	}

	return 0, false
}
