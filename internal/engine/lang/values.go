package lang

import (
	"cmp"
	"slices"
	"strings"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/facts"
)

// CoatTextureFolders maps each coat-of-arms layer role to the folder that holds its textures.
var CoatTextureFolders = map[string]string{
	"pattern":         "gfx/coat_of_arms/patterns",
	"colored_emblem":  "gfx/coat_of_arms/colored_emblems",
	"textured_emblem": "gfx/coat_of_arms/textured_emblems",
}

type placeTarget struct {
	Target    string
	Folder    string
	Extension string
	Literal   bool
	Picture   PictureKind
}

func (p placeTarget) formatFile(val string) string {
	if p.Folder != "" && !strings.HasPrefix(val, "gfx/") {
		val = p.Folder + "/" + val
	}

	return val + p.Extension
}

func (w *walker) lookupValue(rec *Record, stmt int32, depth int) {
	current := w.tree.Statements[stmt]
	if current.IsBlock() || current.Value.IsEmpty() {
		return
	}

	span := w.tree.UnquotedSpan(current.Value)
	text := w.tree.Text(span)
	before := len(rec.References)

	switch current.ValueClass {
	case jomini.ClassParameter:
		rec.ValueGroup = CategoryParameter

		return

	case jomini.ClassConstant, jomini.ClassExpression:
		isInferred := w.isInTemplate(stmt)
		if current.ValueClass == jomini.ClassExpression {
			rec.ValueGroup = CategoryExpression
		} else {
			rec.ValueGroup = CategoryConstant
			rec.References = append(rec.References, Reference{
				Database: ConstantsDatabase,
				Name:     text,
				Span:     span,
				Inferred: isInferred,
			})
			rec.References = append(rec.References, w.listConstantPicture(rec, depth, text, span)...)
		}

		for _, constSpan := range jomini.ListConstants(text, span.Start) {
			rec.References = append(rec.References, Reference{
				Database: ConstantsDatabase,
				Name:     "@" + w.tree.Text(constSpan),
				Span:     constSpan,
				Inferred: isInferred,
			})
		}

		return
	}

	if dataCall, ok := w.tree.ParseBracketed(current.Value); ok {
		rec.ValueGroup, rec.DataCall = CategoryDataCall, &dataCall
		rec.References = append(rec.References, w.schema.ListCallReferences(dataCall, rec.DataContext)...)

		return
	}

	isSaved := isSavedDynamicName(rec, span)
	if text != "" && !strings.ContainsAny(text, "[$") && !isSaved {
		rec.References = append(rec.References, w.listValueReferences(rec, stmt, depth, span)...)
	}

	field := rec.Field
	switch {
	case isSaved && rec.Defines && rec.Definition.Span == span:
		rec.ValueGroup = CategoryDefinition

	case isSaved || len(rec.References) > before:
		rec.ValueGroup = CategoryReference

	case field != nil && len(field.Enum) > 0 && w.schema.MatchValue(field, text):
		rec.ValueGroup = CategoryValue

	case !slices.Contains(Bools, text) && w.schema.isChain(text):
		rec.ValueGroup = CategoryEventTarget
		rec.References = append(rec.References, w.schema.listEventTargetReferences(text, span.Start)...)

	case current.IsListed() && w.isLead(text):
		rec.ValueGroup = CategoryLead
	}
}

// isInTemplate reports whether stmt stands in a script file's template x { }, as EU5's cities have.
// There @size is what a file that uses the template gives, and no constant.
func (w *walker) isInTemplate(stmt int32) bool {
	for w.tree.Statements[stmt].Parent != 0 {
		stmt = w.tree.Statements[stmt].Parent
	}

	lead, ok := w.tree.FindLead(stmt)

	return ok && w.file.Format == game.FormatScript &&
		guiDeclaringLeads[w.tree.Text(w.tree.Statements[lead].Value)] == GUITemplatesDatabase
}

func (w *walker) listConstantPicture(
	rec *Record, depth int, text string, span jomini.Span,
) []Reference {
	place, ok := w.schema.FindPicturePlace(rec.Database, w.listDefinitionKeys(depth), text)
	val, isWritten := w.tree.FindChildValue(0, text)
	if !ok || place.Target != FilesDatabase || !isWritten {
		return nil
	}

	return []Reference{{
		Database: FilesDatabase,
		Name:     place.formatFile(val),
		Span:     span,
		Picture:  place.Picture,
	}}
}

func isSavedDynamicName(rec *Record, span jomini.Span) bool {
	if rec.Defines && rec.Definition.Span == span {
		db := rec.Definition.Database
		if slices.Contains(DynamicDatabases, db) || db == "character_db" || db == "dynasty_manager" {
			return true
		}
	}

	return slices.ContainsFunc(rec.References, func(ref Reference) bool {
		return ref.Span == span && slices.Contains(DynamicDatabases, ref.Database)
	})
}

func (w *walker) listValueReferences(
	rec *Record, stmt int32, depth int, span jomini.Span,
) []Reference {
	current := w.tree.Statements[stmt]
	text, class := w.tree.Text(span), current.ValueClass

	if slices.Contains(w.schema.EmptyValues, text) {
		return nil
	}

	step, sym, isCall := w.schema.FindKeyCall(text, span.Start)
	if isCall && rec.isFormulaStep() {
		return w.listArgumentReferences(sym, sym.Field, step.Arguments[0])
	}

	primaryDB, databases := w.listFieldDatabases(rec, text, sym)
	place, hasPlace := w.findPlace(rec, stmt, depth, text)
	if hasPlace && rec.Field != nil && rec.Field.Source.Kind == facts.SourceCounted {
		primaryDB, databases = "", nil
	}

	if rec.Label == TriggerKey && rec.Parent != nil && strings.EqualFold(rec.Parent.Label, "switch") &&
		w.schema.LookupSymbol(TriggersDatabase, text) != nil {
		databases = append(databases, TriggersDatabase)
	}

	if hasPlace {
		databases = append(databases, place.Target)
	}

	shape := findRecordShape(rec)
	if shape == ShapeUnknown {
		shape = findRecordShape(rec.Parent)
	}

	if valDB := shape.ValuesDatabase(); valDB != "" &&
		!hasPlace && !strings.Contains(text, " ") && !slices.Contains(Bools, text) {
		databases = append(databases, valDB)
	}

	isImage := len(databases) == 0 && game.Classify(text) == game.FormatImage
	if isImage {
		databases = append(databases, FilesDatabase)
	}

	ns, _, _ := strings.Cut(text, ".")
	if w.schema.Events != "" && w.file.Format == game.FormatScript && class == jomini.ClassEventID &&
		(primaryDB == w.schema.Events ||
			(primaryDB == "" && !hasPlace &&
				w.schema.LookupScripted(w.winners, EventNamespacesDatabase, ns) != nil)) {
		databases = append(databases, w.schema.Events)
	}

	// If text matches an explicit enum word on the field (such as color1 or random), it is no
	// unresolved database reference.
	if rec.Field != nil && len(rec.Field.Enum) > 0 && slices.ContainsFunc(rec.Field.Enum, func(word string) bool {
		return strings.EqualFold(word, text)
	}) {
		databases = nil
	}

	references := w.buildTargetReferences(rec, span, databases, primaryDB, place, isImage)
	if current.Value != span && class == jomini.ClassText && !strings.Contains(text, ":") {
		return references // it has no steps that name anything, and may be megabytes long
	}

	steps := jomini.Steps(text, span.Start)
	if svRef, ok := w.findScriptValueReference(rec, steps, class, current.Value != span); ok {
		references = append(references, svRef)
	}

	return append(references, w.listPrefixedReferences(steps)...)
}

func (w *walker) buildTargetReferences(
	rec *Record, span jomini.Span, databases []string,
	primaryDB string, place placeTarget, isImage bool,
) []Reference {
	isInferred := primaryDB != "" && rec.Field != nil &&
		(!rec.Field.Source.CanAccuse() || rec.Field.OpenRef) &&
		!slices.Contains(databases[min(1, len(databases)):], primaryDB)

	var references []Reference
	for pos, database := range databases {
		if database == "" || slices.Contains(databases[:pos], database) {
			continue
		}

		ref := w.makeValueReference(rec, span, database, place)
		ref.Inferred = ref.Inferred || (pos == 0 && (isInferred || isImage))
		references = append(references, ref)
	}

	return references
}

func (w *walker) makeValueReference(
	rec *Record, span jomini.Span, database string, place placeTarget,
) Reference {
	text := w.tree.Text(span)
	alt, hasAlt := rec.Field.DatabaseSpec(database)
	ref := Reference{
		Database:        database,
		Name:            text,
		Span:            span,
		MustBeReadFirst: hasAlt && alt.MustBeReadFirst,
	}
	switch {
	case database == place.Target:
		ref.Name = place.formatFile(text)
		ref.Literal = place.Literal
		ref.Picture = place.Picture

	case hasAlt && alt.Stem != "":
		ref.Name = strings.ReplaceAll(alt.Stem, "*", text)
	}

	if database != LocalizationDatabase && database != FilesDatabase {
		owner := w.schema.Databases[database]
		ref.Inferred = ref.Inferred || owner == nil || owner.IsDynamic()
	}

	return ref
}

func (r *Record) isFormulaStep() bool {
	return r.Construct != nil && r.Construct.Kind == SymbolFormulaStep
}

func (w *walker) listArgumentReferences(
	sym *Symbol, argsField *Spec, argument jomini.Argument,
) []Reference {
	if sym == nil {
		return nil
	}

	field := argsField.Child(sym.ArgumentKey)
	if databases := field.AllDatabases(); len(databases) > 0 && !w.schema.IsEventTarget(argument.Text) {
		refs := make([]Reference, 0, len(databases))
		for _, db := range databases {
			alt, _ := field.DatabaseSpec(db)
			refs = append(refs, Reference{
				Database: db,
				Name:     argument.Text,
				Span:     argument.Span,
				Inferred: !field.Source.CanAccuse() || field.OpenRef || alt.OpenRef,
			})
		}

		return refs
	}

	return w.listPrefixedReferences(jomini.Steps(argument.Text, argument.Span.Start))
}

func (w *walker) listPrefixedReferences(steps []jomini.Step) []Reference {
	var references []Reference
	for _, step := range steps {
		if step.Prefix.IsEmpty() {
			continue
		}

		nameText := w.tree.Text(step.Name)
		database, _ := w.schema.LookupPrefix(w.tree.Text(step.Prefix))
		switch {
		case !slices.Contains(DynamicDatabases, database) && w.schema.IsEventTarget(nameText):
			references = append(references, w.listPrefixedReferences(jomini.Steps(nameText, step.Name.Start))...)

		case database != "":
			references = append(references, w.listColonNameReferences(database, nameText, step.Name.Start)...)
		}
	}

	return references
}

func (w *walker) listColonNameReferences(database, label string, start int) []Reference {
	if database != DefinesDatabase {
		return []Reference{{
			Database: database,
			Name:     label,
			Span:     jomini.Span{Start: start, End: start + len(label)},
		}}
	}

	holder, rest, hasSep := strings.Cut(label, DefinesSeparator)
	refs := []Reference{{
		Database: DefinesDatabase,
		Name:     holder,
		Span:     jomini.Span{Start: start, End: start + len(holder)},
	}}
	if !hasSep {
		return refs
	}

	key, _, _ := strings.Cut(rest, DefinesSeparator)
	if key == "" {
		return refs
	}

	keyStart := start + len(holder) + len(DefinesSeparator)
	refs = append(refs, Reference{
		Database: DefinesDatabase,
		Name:     w.schema.JoinNested(DefinesDatabase, holder, key),
		Span:     jomini.Span{Start: keyStart, End: keyStart + len(key)},
	})

	return refs
}

func (w *walker) listFieldDatabases(rec *Record, text string, sym *Symbol) (string, []string) {
	field := rec.Field
	if !field.NamesDatabase() || rec.Category == CategoryEventTarget {
		return "", nil
	}

	databases := field.AllDatabases()
	if len(databases) == 0 {
		return "", nil
	}

	primary := databases[0]
	isEventTarget := w.schema.IsEventTarget(text) || (sym != nil && sym.Database == EventTargetsDatabase)
	if isEventTarget && (primary != LocalizationDatabase || w.schema.isChain(text)) {
		return "", nil
	}

	if db := w.schema.Databases[primary]; db != nil && field.Nested {
		databases = append(databases, db.Nested...)
	}

	return primary, databases
}

func (w *walker) findPlace(
	rec *Record, stmt int32, depth int, text string,
) (placeTarget, bool) {
	keys := w.listDefinitionKeys(depth)
	if w.file.Format == game.FormatGUI {
		key := w.frames[depth].label
		if guiTypes := w.schema.Databases[GUITypesDatabase]; guiTypes != nil && guiTypes.Field != nil {
			if prop := guiTypes.Field.Child(key); prop != nil && prop.NamesDatabase() {
				return placeTarget{
					Target:  prop.Database,
					Literal: prop.Database == LocalizationDatabase && key == "text",
				}, true
			}
		}
	}

	isOwnName := rec.Definition != nil &&
		rec.Definition.Span == w.tree.UnquotedSpan(w.tree.Statements[stmt].Value)
	if place, ok := w.schema.FindPicturePlace(rec.Database, keys, text); ok && !isOwnName {
		return place, true
	}

	coatDB, folder, ok := w.findCoatDatabase(stmt, depth, text)

	return placeTarget{Target: coatDB, Folder: folder}, ok
}

func (w *walker) listDefinitionKeys(depth int) []string {
	keys, def := w.frames[depth].path, w.frames[depth].record.Definition
	for outer := depth; outer > 0; outer-- {
		if frame := w.frames[outer]; frame.record.Defines && frame.record.Definition == def {
			return keys[len(frame.path):]
		}
	}

	return keys
}

// FindPicturePlace checks whether writing value at keys inside a definition of database names an
// icon or painting path.
func (s *Schema) FindPicturePlace(
	database string, keys []string, value string,
) (placeTarget, bool) {
	if db := s.Databases[database]; db != nil {
		for _, group := range []struct {
			rows     []facts.Picture
			painting bool
		}{
			{db.Facts.Picture, false},
			{db.Facts.Silhouette, false},
			{db.Facts.Painting, true},
		} {
			if place, ok := matchPicturePlace(group.rows, group.painting, keys); ok {
				return place, true
			}
		}
	}

	if place, ok := matchPicturePlace(s.DefaultPictures, false, keys); ok {
		return place, true
	}

	painting := s.GameRow().EventPainting
	start := s.Events
	if database == start && painting.FileKey != "" && jomini.MatchKeyPath(painting.FileKey, keys) {
		return placeTarget{Target: FilesDatabase, Picture: PictureIcon}, true
	}

	for _, chain := range painting.Chains {
		curDB := s.Events
		for _, step := range chain.Steps {
			if curDB == database && !strings.Contains(step.Key, "[") && jomini.MatchKeyPath(step.Key, keys) {
				target := cmp.Or(step.Names, step.Database)
				if strings.Contains(value, "/") {
					target = FilesDatabase
				}

				return placeTarget{Target: target, Picture: PictureIcon}, true
			}

			curDB = step.Database
		}

		switch {
		case curDB != database:

		case jomini.MatchKeyPath(chain.FileKey, keys):
			return placeTarget{Target: FilesDatabase, Picture: PictureIcon}, true

		case chain.Fallback != "" && jomini.MatchKeyPath(chain.Fallback, keys):
			return placeTarget{Target: curDB, Picture: PictureIcon}, true
		}
	}

	return placeTarget{}, false
}

func matchPicturePlace(rows []facts.Picture, painting bool, keys []string) (placeTarget, bool) {
	kind := PictureIcon
	if painting {
		kind = PicturePainting
	}

	for _, pic := range rows {
		if pic.Key != "" && jomini.MatchKeyPath(pic.Key, keys) {
			return placeTarget{
				Target:  FilesDatabase,
				Folder:  pic.Folder,
				Picture: kind,
			}, true
		}
	}

	return placeTarget{}, false
}

func (w *walker) findCoatDatabase(stmt int32, depth int, text string) (string, string, bool) {
	if w.database == nil || w.database.Name != CoatDatabase {
		return "", "", false
	}

	isSlot := func(k string) bool {
		return slices.ContainsFunc(w.schema.CoatColors, func(slot string) bool {
			return strings.EqualFold(slot, k)
		})
	}

	key, holder := w.frames[depth].label, w.frames[depth-1].label
	if !w.tree.Statements[stmt].Tag.IsEmpty() {
		if isSlot(key) {
			return ColorListsDatabase, "", true
		}

		return TemplateListsDatabase, "", true
	}

	if isSlot(key) && !isSlot(text) {
		return NamedColorsDatabase, "", true
	}

	if key == "pattern" {
		if folder := CoatTextureFolders["pattern"]; folder != "" {
			return FilesDatabase, folder, true
		}
	}

	if key == "texture" {
		if folder := CoatTextureFolders[holder]; folder != "" {
			return FilesDatabase, folder, true
		}
	}

	return "", "", false
}

func (w *walker) findScriptValueReference(
	rec *Record, steps []jomini.Step, class jomini.Class, isQuoted bool,
) (Reference, bool) {
	if len(steps) == 0 || w.schema.Values == "" {
		return Reference{}, false
	}

	tail := steps[len(steps)-1].Span
	last := w.tree.Text(tail)
	isChain := len(steps) > 1 && class != jomini.ClassEventID &&
		!slices.ContainsFunc(steps[:len(steps)-1], func(st jomini.Step) bool {
			return !w.schema.IsEventTarget(w.tree.Text(st.Span))
		})
	isMath := rec.isFormulaStep()
	takesValue := rec.Category != CategoryEventTarget && rec.Field != nil && rec.Field.TakesScriptValues
	isSym := w.schema.FindSymbol(last) != nil

	switch {
	case !isChain && !isMath && !takesValue:
		return Reference{}, false

	case !jomini.Classify(last).IsIdentifier() || isSym ||
		w.schema.IsEventTarget(last) || slices.Contains(Bools, last):
		return Reference{}, false

	case (isQuoted && !isChain) || (isMath && !w.takesNumber(findFormulaOpener(rec))):
		return Reference{}, false
	}

	isInferred := !isChain && !isMath && (rec.Field == nil || !rec.Field.Source.CanAccuse())

	return Reference{
		Database: w.schema.Values,
		Name:     last,
		Span:     tail,
		Inferred: isInferred,
	}, true
}

func findFormulaOpener(rec *Record) *Record {
	opener := rec.Parent
	for opener != nil && opener.Parent != nil {
		isInner := opener.Category == CategoryEventTarget || opener.Iterates ||
			(opener.Construct != nil && (opener.isFormulaStep() || opener.Shape.IsFormula()))
		if !isInner {
			break
		}

		opener = opener.Parent
	}

	return opener
}

func (w *walker) takesNumber(opener *Record) bool {
	if opener == nil || opener.Field == nil || !opener.Field.Source.CanAccuse() {
		return true
	}

	f := opener.Field
	if f.AcceptsValue(ValueNumber) || f.AcceptsValue(ValueBlock) ||
		f.AcceptsValue(ValueUnknown) || f.ValueKind == "" {
		return true
	}

	_, takesValues := f.DatabaseSpec(w.schema.Values)

	return takesValues
}

func (w *walker) judgeValue(rec *Record, stmt int32) {
	field, current := rec.Field, w.tree.Statements[stmt]
	eligible := rec.Category == CategoryField || rec.Category == CategoryArgument ||
		rec.Category == CategoryModifier || rec.Category == CategoryReference ||
		rec.Category.IsSymbol()
	if !eligible || !field.HasValue() || field.OpenRef || !field.Source.CanAccuse() ||
		current.IsBlock() || current.Value.IsEmpty() || rec.ValueGroup == CategoryReference {
		return
	}

	if _, isFile := field.DatabaseSpec(FilesDatabase); isFile || field.ValueKind == ValueBlock {
		return
	}

	text := w.tree.Text(current.Value)
	_, _, isCall := w.schema.FindKeyCall(w.tree.Unquoted(current.Value), 0)
	if (field.AcceptsValue(ValueNumber) && (isCall || current.ValueClass.IsIdentifier())) ||
		strings.ContainsAny(text, "[$@") || w.schema.MatchValue(field, text) {
		return
	}

	keyText := w.tree.Unquoted(current.Key)
	expectedText := w.schema.DescribeExpected(field)
	diag := jomini.MakeDiagnostic(
		CheckWrongValue,
		current.Value,
		field.Source,
		keyText,
		expectedText,
		w.tree.Unquoted(current.Value),
	)
	diag.Facts = DescribeReference(Reference{Name: keyText})
	diag.Facts["expected"] = expectedText
	w.diagnostics = append(w.diagnostics, diag)
}

func (w *walker) judgeDate(rec *Record, stmt int32) {
	current := w.tree.Statements[stmt]
	var spans []jomini.Span
	if current.KeyClass == jomini.ClassDate {
		spans = append(spans, current.Key)
	}

	field := rec.Field
	if field != nil && !current.IsBlock() && field.AcceptsValue(ValueDate) && !field.OpenRef &&
		field.Source.CanAccuse() {
		spans = append(spans, current.Value)
	}

	for _, span := range spans {
		raw := w.tree.Unquoted(span)
		if date, ok := jomini.ParseDate(raw); ok && !date.IsValid() {
			// Avoid duplicating a wrong-value diagnostic already emitted on current.Value.
			if slices.ContainsFunc(w.diagnostics, func(d jomini.Diagnostic) bool {
				return d.Code == CheckWrongValue && d.Span == span
			}) {
				continue
			}

			keyName := cmp.Or(w.tree.Unquoted(current.Key), raw)
			diag := jomini.MakeDiagnostic(CheckWrongValue, span, facts.Certain, keyName, "a date", raw)
			diag.Facts = DescribeReference(Reference{Name: raw})
			diag.Facts["expected"] = "a date"
			w.diagnostics = append(w.diagnostics, diag)
		}
	}
}

func markInferredReferences(references []Reference) {
	for i := range references {
		ref := &references[i]
		ref.Inferred = ref.Inferred || ref.Database == "" ||
			slices.Contains(DynamicDatabases, ref.Database) ||
			ref.Caller == AnyCall || ref.Caller == GUITagCalls ||
			hasColonPrefix(ref.Name) || strings.Contains(ref.Name, "$")
	}
}

func hasColonPrefix(chain string) bool {
	return slices.ContainsFunc(jomini.Steps(chain, 0), func(st jomini.Step) bool {
		return !st.Prefix.IsEmpty() ||
			(!st.Argument.IsEmpty() && hasColonPrefix(chain[st.Argument.Start:st.Argument.End]))
	})
}

// DescribeExpected formats a human-readable phrase for what field's value expects, reading
// database labels from s when present.
func (s *Schema) DescribeExpected(field *Spec) string {
	if field == nil {
		return ""
	}

	parts := []string{s.describeValueSpec(field.ValueKind, field.Database, field.Scopes, field.Enum)}
	for _, alt := range field.MoreValues {
		if text := s.describeValueSpec(alt.Kind, alt.Database, alt.Scopes, alt.Enum); text != "" &&
			!slices.Contains(parts, text) {
			parts = append(parts, text)
		}
	}

	parts = slices.DeleteFunc(parts, func(part string) bool { return part == "" })

	return JoinList(parts, "or")
}

func (s *Schema) describeValueSpec(kind ValueKind, database string, scopes, enum []string) string {
	switch kind {
	case ValueBool, ValueNumber, ValueDate, ValueColor, ValueDataCall, ValueString, ValueBlock:
		if row, ok := facts.LookupLabel("value." + string(kind)); ok && row.Label != "" {
			return row.Label
		}

	case ValueEnum:
		return "one of " + strings.Join(enum, ", ")

	case ValueReference:
		return WithArticle(s.DescribeDefinition(database, false))

	case ValueScope:
		desc := WithArticle(TermLabel(string(SymbolEventTarget)))
		if len(scopes) > 0 {
			phrases := make([]string, len(scopes))
			for i, sc := range scopes {
				phrases[i] = ToPhrase(sc)
			}

			desc += " for " + JoinList(phrases, "or")
		}

		if database != "" {
			desc += ", or " + WithArticle(s.DescribeDefinition(database, false))
		}

		return desc
	}

	return ""
}
