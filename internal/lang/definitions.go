package lang

import (
	"path"
	"slices"
	"strconv"
	"strings"

	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
)

var guiDeclaringLeads = map[string]string{
	"type":           GUITypesDatabase,
	"local_type":     GUITypesDatabase,
	"template":       GUITemplatesDatabase,
	"local_template": GUITemplatesDatabase,
	"block":          GUIBlocksDatabase,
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
	case files.FormatGUI:
		return w.findGUIDefinition(stmt, depth)

	case files.FormatAsset, files.FormatFont:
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

	if def, ok := w.matchFileSources(stmt, depth); ok {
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
	if def, ok := w.matchFileSources(stmt, depth); ok {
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

	return w.matchFileSources(stmt, depth)
}

func (w *walker) matchFileSources(stmt int32, depth int) (Copy, bool) {
	current := w.tree.Statements[stmt]
	label, span := w.frames[depth].label, w.frames[depth].span
	insidePath := w.frames[depth-1].filePath

	isField := label != "" && len(insidePath) > 0 && w.database.DeclaresField(w.frames[depth-1].path, label)
	for _, source := range w.fileSources {
		if isField && source.db != w.database && !IsFieldSourceKey(source.src.Key) {
			continue
		}

		definition, ok := w.extractSourceCopy(
			source.db, source.src, current, stmt, depth, label, span, insidePath,
		)
		if ok {
			return definition, true
		}
	}

	return Copy{}, false
}

func (w *walker) extractSourceCopy(
	db *Database, src DatabaseSource, current jomini.Statement,
	stmt int32, depth int, label string, span jomini.Span, insidePath []string,
) (Copy, bool) {
	switch src.Key {
	case SourceKeyNone, SourceKeyFile, SourceKeyRow:
		return Copy{}, false

	case SourceKeyValue:
		if !current.IsListed() || !jomini.MatchKeyPath(src.Inside, insidePath) {
			return Copy{}, false
		}

		valSpan := w.tree.UnquotedSpan(current.Value)
		valText := w.tree.Text(valSpan)
		if valText == "" || slices.Contains(src.Not, valText) {
			return Copy{}, false
		}

		return Copy{
			Database:  db.Name,
			Name:      valText,
			Span:      valSpan,
			Statement: stmt,
			Local:     src.Local,
			Sets:      len(src.Sets) > 0 && db.Rule.Kind == "",
		}, true

	case SourceKeyBlockStmt:
		if label == "" || slices.Contains(src.Not, label) {
			return Copy{}, false
		}

		if depth == 1 && src.Inside == "*" && current.IsBlock() {
			return Copy{Database: db.Name, Name: label, Span: span, Statement: stmt, Sets: true}, true
		}

		if !jomini.MatchKeyPath(src.Inside, insidePath) || len(insidePath) == 0 {
			return Copy{}, false
		}

		holder := insidePath[len(insidePath)-1]
		joined := w.schema.JoinNested(db.Name, holder, label)

		return Copy{
			Database:  db.Name,
			Name:      joined,
			Span:      span,
			Statement: stmt,
			Local:     src.Local,
		}, true

	case "", SourceKeyStmt:
		return w.extractStmtCopy(db, src, stmt, label, span, insidePath)

	default:
		return w.extractFieldCopy(db, src, current, stmt, depth, label, insidePath)
	}
}

func (w *walker) extractStmtCopy(
	db *Database, src DatabaseSource, stmt int32, label string, span jomini.Span, insidePath []string,
) (Copy, bool) {
	if label == "" || !jomini.MatchKeyPath(src.Inside, insidePath) {
		return Copy{}, false
	}

	mode, cleanName := SplitEntryMode(label, w.schema.EntryModes)
	if slices.Contains(src.Not, cleanName) || slices.Contains(src.Not, label) {
		return Copy{}, false
	}

	if fits, _ := path.Match(src.Only, cleanName); src.Only != "" && !fits {
		return Copy{}, false
	}

	if db.Rule.Kind == KindEvent && !w.isDeclaredEvent(cleanName, stmt) {
		return Copy{}, false
	}

	if mode != "" {
		span.Start = span.End - len(cleanName)
	}

	priorityVal, _ := w.tree.FindChildValue(stmt, db.WinnerRule.PriorityKey)
	priority, _ := strconv.Atoi(priorityVal)

	return Copy{
		Database:  db.Name,
		Name:      cleanName,
		Span:      span,
		Statement: stmt,
		Mode:      mode,
		Priority:  priority,
		Local:     src.Local,
		Sets:      len(src.Sets) > 0 && db.Name != "characters",
	}, true
}

func (w *walker) extractFieldCopy(
	db *Database, src DatabaseSource, current jomini.Statement,
	stmt int32, depth int, label string, insidePath []string,
) (Copy, bool) {
	if blockKey, fieldKey, hasDot := strings.Cut(src.Key, "."); hasDot {
		if !current.IsBlock() || label != blockKey {
			return Copy{}, false
		}

		if src.Inside != "" && !jomini.MatchKeyPath(src.Inside, insidePath) {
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
			Local:     src.Local,
		}, nameText != ""
	}

	if current.IsBlock() && jomini.MatchKeyPath(src.Inside, insidePath) {
		nameSpan, ok := w.findNameSpan(stmt, src.Key)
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
			Local:     src.Local,
		}, true
	}

	if !current.IsBlock() && src.Inside == "" && depth == 2 && label == src.Key {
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
	if db == nil {
		return
	}

	if len(db.WinnerRule.Modes) > 0 {
		return
	}

	if !db.WinnerRule.ModesKnown {
		return
	}

	modeSpan := jomini.Span{
		Start: definition.Span.Start - len(definition.Mode) - 1,
		End:   definition.Span.Start,
	}
	w.addMisplacedMode(modeSpan, Reference{Database: db.Name, Name: definition.Name}, definition.Mode)
}

func (w *walker) addMisplacedMode(span jomini.Span, reference Reference, mode string) {
	// Whether a database takes modes is sure, whatever its row's other facts rest on.
	src := facts.Source{Kind: facts.SourceFacts, Certainty: facts.CertaintyCertain}
	diag := jomini.MakeDiagnostic(CheckMisplacedEntryMode, span, src, reference.Name, mode)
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

	// If every database owning this file expects definitions deeper than depth (e.g. inside: "*"),
	// an entry mode written on the outer wrapper block is misplaced.
	wrapped := slices.IndexFunc(w.fileDatabases, func(db *Database) bool {
		return len(db.WinnerRule.Modes) > 0 && slices.ContainsFunc(db.Rule.Sources, func(s DatabaseSource) bool {
			return s.Inside != "" && s.Inside != "**"
		})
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
