package walk

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/schema"
)

// value.go reads a statement's value during the walk: what it refers to, and whether it fits what
// its key takes.

// lookupValue sets what a statement's value is and what it refers to. A value that names nothing
// but is a chain of event targets is an event target; yes and no never are.
func (w *walker) lookupValue(context *Context, statement int32, depth int) {
	current := w.tree.Statements[statement]
	if current.IsBlock() || current.Value.IsEmpty() {
		return
	}

	span := w.tree.UnquotedSpan(current.Value)
	value := w.tree.TextAt(span)
	before := len(context.References)
	switch current.ValueClass {
	case jomini.TokenParameter:
		context.ValueCategory = CategoryParameter
		context.Cause = cmp.Or(context.Cause, schema.CauseParameterValue)

		return

	case jomini.TokenConstant, jomini.TokenExpression:
		context.ValueCategory = CategoryConstant
		context.References = append(context.References,
			w.listConstantReferences(context, depth, current.ValueClass, value, span)...)

		return
	}

	if dataCall, ok := w.tree.ParseBracketed(current.Value); ok {
		context.ValueCategory, context.DataCall = CategoryCall, &dataCall
		context.References = append(context.References, ListDataCallReferences(w.schema, dataCall, context.BaseType)...)

		return
	}

	isSaved := isSavedKey(context, span)
	switch {
	case isSaved, value == "":
	case strings.Contains(value, "["):
		context.Cause = cmp.Or(context.Cause, schema.CauseValueDataCall)
	case strings.Contains(value, "$"):
		context.Cause = cmp.Or(context.Cause, schema.CauseParameterValue)
	default:
		context.References = append(context.References, w.listValueReferences(context, statement, depth, span)...)
	}

	field := context.Field
	switch {
	// a key the statement saves, as in save_scope_as = x, is defined by the value
	case isSaved && context.Defines && context.Copy.Span == span:
		context.ValueCategory = CategoryDefinition

	case isSaved || len(context.References) > before:
		context.ValueCategory = CategoryReference

	case field != nil && field.Value.Value.ValueType == schema.ValueTypeChoice && w.schema.MatchValue(field.Value.Value, value):
		context.ValueCategory = CategoryChoice

	case !schema.IsBoolean(value) && w.schema.IsChain(value):
		context.ValueCategory = CategoryEventTarget
		chain := w.schema.ResolveChain(value, span.Start, context.Scopes)
		context.References = append(context.References, listEventTargetReferences(chain)...)
	}
}

// listConstantReferences returns the references of a value that is a constant or an expression of
// them: each constant, as an expression such as @[base * 2] reads, and the file a constant holds
// where it is written at a key that leads to its definition's picture, as CK3's innovations write
// icon = @maa_icon. A file writes its constants among its first statements.
func (w *walker) listConstantReferences(
	context *Context, depth int, tokenClass jomini.TokenClass, value string, span jomini.Span,
) []Reference {
	var references []Reference
	if tokenClass == jomini.TokenConstant {
		references = append(references, Reference{Database: schema.Constant, Key: value, Span: span})
		keyReference, isPicture := w.schema.FindPictureReference(context.Database, w.listDefinitionKeys(depth), value)
		file, isWritten := w.tree.FindChildValue(0, value)
		if isPicture && keyReference.Target == schema.File && isWritten {
			references = append(references, Reference{
				Database: schema.File, Key: keyReference.ToRelativePath(file), Span: span, Picture: keyReference.Picture,
			})
		}
	}

	for _, constant := range jomini.ListConstants(value, span.Start) {
		references = append(references, Reference{Database: schema.Constant, Key: "@" + w.tree.TextAt(constant), Span: constant})
	}

	return references
}

// isSavedKey reports whether the value is a key its own statement saves or refers back to, as in
// has_character_flag = x. Such a value names nothing else, even where it looks like an event's
// key.
func isSavedKey(context *Context, span jomini.Span) bool {
	if context.Defines && context.Copy.Span == span {
		database := context.Copy.Database
		if schema.IsSavedDatabase(database) || database == SetupCharacters || database == SetupDynasties {
			return true
		}
	}

	return slices.ContainsFunc(context.References, func(reference Reference) bool {
		return reference.Span == span && schema.IsSavedDatabase(reference.Database)
	})
}

// listValueReferences returns the references a plain value makes: one in each database that its
// field, its keyword, where it is written or its block's shape says it may name, then a script
// value and the keys after an event target's colon.
func (w *walker) listValueReferences(context *Context, statement int32, depth int, span jomini.Span) []Reference {
	current := w.tree.Statements[statement]
	value, tokenClass := w.tree.TextAt(span), current.ValueClass

	// a math keyword's value such as opinion(scope:ruler) stands for the trigger's number, so only
	// its argument refers to anything
	step, definition, isCall := w.schema.FindKeyCall(value, span.Start)
	if isCall && context.isMath() {
		return w.listArgumentReferences(definition, definition.Field, step.Arguments[0])
	}

	fieldDatabase, databases := w.listFieldDatabases(context, value, definition)
	keyReference, hasKeyReference := w.findKeyReference(context, statement, depth, value)

	// a row of this package outranks what only the game's own files suggest
	if hasKeyReference && context.Field != nil && context.Field.Value.Source == schema.SourceVanilla {
		fieldDatabase, databases = "", nil
	}

	// a switch's trigger may be a trigger such as has_culture, or an event target
	if keyword := context.Keyword; keyword != nil && keyword.ValueDatabase != "" {
		if _, ok := w.schema.LookupDefinition(keyword.ValueDatabase, value); ok {
			databases = append(databases, keyword.ValueDatabase)
		}
	}

	if hasKeyReference {
		databases = append(databases, keyReference.Target)
		if keyReference.Also != "" {
			databases = append(databases, keyReference.Also)
		}
	}

	// a value with a space is plain text, since a localization key has none
	if shapeRow, _ := schema.LookupShapeRow(context.findShape()); shapeRow.Values != "" && !hasKeyReference &&
		!strings.Contains(value, " ") {
		databases = append(databases, shapeRow.Values)
	}

	// an image names its file wherever nothing else is named
	isImage := len(databases) == 0 && files.Classify(value) == files.FormatImage
	if isImage {
		databases = append(databases, schema.File)
	}

	if w.namesEvent(value, tokenClass, fieldDatabase, hasKeyReference) {
		databases = append(databases, w.schema.Events)
	}

	// what only the game's own files say a field takes accuses no mod
	isInferred := fieldDatabase != "" && !context.Field.Value.Source.CanAccuse() &&
		!slices.Contains(databases[1:], fieldDatabase)

	var references []Reference
	for position, database := range databases {
		if slices.Contains(databases[:position], database) {
			continue
		}

		reference := w.makeReference(context, span, database, fieldDatabase, keyReference)
		switch {
		case position > 0, reference.Inferred:
		case isInferred:
			reference.Inferred, reference.Cause = true, heldBackBy(context.Field.Value.Source, schema.CauseVanillaDatabase)
		case isImage:
			// one no file has may sit below a folder the definition writes
			reference.Inferred, reference.Cause = true, schema.CauseImageFolder
		}

		references = append(references, reference)
	}

	steps := jomini.SplitChain(value, span.Start)
	if scriptValue, ok := w.findScriptValue(context, steps, tokenClass, current.Value != span); ok {
		references = append(references, scriptValue)
	}

	return append(references, w.listPrefixReferences(steps)...)
}

// namesEvent reports whether a value written as an event's key names an event: where its field
// takes events, or where it takes nothing, no row says what the value names and an events file
// declares its namespace.
func (w *walker) namesEvent(value string, tokenClass jomini.TokenClass, fieldDatabase string, hasKeyReference bool) bool {
	if w.schema.Events == "" || w.file.Format != files.FormatScript || tokenClass != jomini.TokenEventID {
		return false
	}

	namespace, _, _ := strings.Cut(value, ".")
	_, isDeclared := w.schema.LookupScripted(w.winners, schema.EventNamespaces, namespace)

	return fieldDatabase == w.schema.Events || fieldDatabase == "" && !hasKeyReference && isDeclared
}

// makeReference returns the reference a value makes in one database: the file its key reference
// names, with the picture it leads to, or the key its field's stem builds. A key of a database
// that needs no definition of it accuses nothing, as a key of an effect's localization does not.
func (w *walker) makeReference(
	context *Context, span jomini.Span, database, fieldDatabase string, keyReference schema.KeyReference,
) Reference {
	value := w.tree.TextAt(span)
	reference := Reference{Database: database, Key: value, Span: span}
	switch {
	case database == keyReference.Target:
		reference.Key, reference.Literal = keyReference.ToRelativePath(value), keyReference.Literal
		reference.Picture = keyReference.Picture
	case database == fieldDatabase && context.Field.Value.Value.Stem != "":
		reference.Key = fmt.Sprintf(context.Field.Value.Value.Stem, value)
	}

	owner := w.schema.Databases[database]
	reference.Inferred = owner != nil && owner.Declaration.AllowsUndefined

	return reference
}

// listArgumentReferences returns the references of an argument in parentheses after the key of an
// effect, a trigger or an event target, as in aptitude(court_jester_court_position). The argument
// stands for one key the definition takes, so it names a definition of that key's database, unless
// it is an event target.
func (w *walker) listArgumentReferences(
	definition *schema.Definition, arguments *schema.Field, argument jomini.DataCallArgument,
) []Reference {
	field := arguments.FindChild(definition.ArgumentKey)
	if field == nil || field.Value.Value.ValueType != schema.ValueTypeReference || field.Value.Value.Database == "" ||
		w.schema.IsEventTarget(argument.Text) {
		return w.listPrefixReferences(jomini.SplitChain(argument.Text, argument.Span.Start))
	}

	reference := Reference{Database: field.Value.Value.Database, Key: argument.Text, Span: argument.Span}
	if source := field.Value.Source; !source.CanAccuse() {
		reference.Inferred, reference.Cause = true, heldBackBy(source, schema.CauseVanillaDatabase)
	}

	return []Reference{reference}
}

// listPrefixReferences returns the references of the keys a chain writes after a colon, as norse
// in culture:norse. A key that is itself a chain, as scope:overlord in relations:scope:overlord,
// gives that chain's references.
func (w *walker) listPrefixReferences(steps []jomini.ChainStep) []Reference {
	var references []Reference
	for _, step := range steps {
		if step.Prefix.IsEmpty() {
			continue
		}

		key := w.tree.TextAt(step.Key)
		database, _ := w.schema.LookupPrefixDatabase(w.tree.TextAt(step.Prefix))
		switch {
		case !schema.IsSavedDatabase(database) && w.schema.IsEventTarget(key):
			references = append(references, w.listPrefixReferences(jomini.SplitChain(key, step.Key.Start))...)
		case database != "":
			references = append(references, w.listPrefixKeyReferences(database, key, step.Key.Start)...)
		}
	}

	return references
}

// listPrefixKeyReferences returns the references of one key after an event target's colon. Where
// the database joins keys with a separator there are two: define:NAI|X names the group NAI and the
// define NAI|X.
func (w *walker) listPrefixKeyReferences(database, key string, start int) []Reference {
	owner := w.schema.Databases[database]
	if owner == nil || owner.Declaration.Separator == "" {
		return []Reference{{Database: database, Key: key, Span: jomini.Span{Start: start, End: start + len(key)}}}
	}

	separator := owner.Declaration.Separator
	holder, rest, _ := strings.Cut(key, separator)
	references := []Reference{{Database: database, Key: holder, Span: jomini.Span{Start: start, End: start + len(holder)}}}
	nested, _, _ := strings.Cut(rest, separator)
	if nested == "" {
		return references
	}

	nestedStart := start + len(holder) + len(separator)
	for _, nestedDatabase := range owner.Nested {
		references = append(references, Reference{
			Database: nestedDatabase, Key: w.schema.JoinNested(nestedDatabase, holder, nested),
			Span: jomini.Span{Start: nestedStart, End: nestedStart + len(nested)},
		})
	}

	return references
}

// listFieldDatabases returns the database the key's field says the value names, and with it the
// databases nested in it where the field allows them. The definition is what the value calls,
// where it is written as a call. It returns none where the key or the value is an event target. A
// localization key may start like an event target, as great_holy_war.0051.generic.start.tt does,
// so there only a whole chain of event targets counts as one.
func (w *walker) listFieldDatabases(context *Context, value string, definition *schema.Definition) (string, []string) {
	field := context.Field
	if !field.NamesDatabase() || context.Category == CategoryEventTarget {
		return "", nil
	}

	fieldDatabase := field.Value.Value.Database
	isEventTarget := w.schema.IsEventTarget(value) || definition != nil && definition.Database == schema.DumpEventTargets
	if isEventTarget && (fieldDatabase != schema.Localization || w.schema.IsChain(value)) {
		return "", nil
	}

	databases := []string{fieldDatabase}
	if database := w.schema.Databases[fieldDatabase]; database != nil && field.Value.Value.Nested {
		databases = append(databases, database.Nested...)
	}

	return fieldDatabase, databases
}

// findKeyReference returns the row of the database a value names because of where it is written:
// its target, the folder of a file it names without one, and whether the game shows it as
// written. It returns false where the place names no database.
func (w *walker) findKeyReference(context *Context, statement int32, depth int, value string) (schema.KeyReference, bool) {
	key, keys := w.frames[depth].key, w.listDefinitionKeys(depth)

	// a GUI file's widgets name definitions by one key at any depth
	if widgets := w.schema.Databases[schema.GUIWidgetDatabase]; w.file.Format == files.FormatGUI && widgets != nil {
		for _, keyReference := range widgets.Declaration.References {
			if key == keyReference.KeyPath {
				return keyReference, true
			}
		}
	}

	database := w.schema.Databases[context.Database]
	if database != nil {
		for _, keyReference := range database.Declaration.References {
			if jomini.MatchKeyPath(keyReference.KeyPath, keys) {
				keyReference.Target = cmp.Or(keyReference.Target, database.Name)

				return keyReference, true
			}
		}
	}

	// a definition's own key is no picture of it, as a GUI text icon's icon = x names the icon
	isOwnKey := context.Copy != nil && context.Copy.Span == w.tree.UnquotedSpan(w.tree.Statements[statement].Value)
	if keyReference, ok := w.schema.FindPictureReference(context.Database, keys, value); ok && !isOwnKey {
		return keyReference, true
	}

	if database != nil && (!context.Defines || !context.Copy.Alias) {
		if target, isAlias := database.Declaration.Aliases[key]; isAlias {
			return schema.KeyReference{Target: cmp.Or(target, database.Name)}, true
		}
	}

	coat, folder, ok := w.findCoatDatabase(statement, depth, value)

	return schema.KeyReference{Target: coat, Folder: folder}, ok
}

// listDefinitionKeys returns the keys from the definition a statement is written inside down to
// the statement's own key, the keys its database's rows are written with, or from the top of the
// file outside any. A nested definition, as one of EU5's unique production methods, starts keys of
// its own.
func (w *walker) listDefinitionKeys(depth int) []string {
	keys, copied := w.frames[depth].keys, w.frames[depth].context.Copy
	for outer := depth; outer > 0; outer-- {
		if frame := w.frames[outer]; frame.context.Defines && frame.context.Copy == copied {
			return keys[len(frame.keys):]
		}
	}

	return keys
}

// findCoatDatabase returns the database a value names inside a coat of arms, and the folder of a
// texture it names.
func (w *walker) findCoatDatabase(statement int32, depth int, value string) (string, string, bool) {
	if w.database == nil || w.database.Name != schema.CoatDatabase {
		return "", "", false
	}

	key, holder := w.frames[depth].key, w.frames[depth-1].key
	folder, holdsTexture := schema.LookupCoatTextureFolder(holder)

	switch {
	case !w.tree.Statements[statement].Tag.IsEmpty():
		return schema.CoatListsDatabase, "", true

	case schema.IsCoatSlot(key) && !schema.IsCoatSlot(value):
		return schema.CoatColorsDatabase, "", true

	case key == schema.CoatBackgroundKey:
		backgrounds, _ := schema.LookupCoatTextureFolder(key)

		return schema.File, backgrounds, true

	case key == schema.CoatTextureKey && holdsTexture:
		return schema.File, folder, true
	}

	return "", "", false
}

// findScriptValue returns the reference a value makes to a script value: as the last step of a
// chain (root.my_value), as a math keyword's value (add = my_value), or as the value of a field
// that takes one. Where only the game's own files say the field takes one, it accuses no mod.
func (w *walker) findScriptValue(
	context *Context, steps []jomini.ChainStep, tokenClass jomini.TokenClass, isQuoted bool,
) (Reference, bool) {
	tail := steps[len(steps)-1].Span
	last := w.tree.TextAt(tail)
	isChain := len(steps) > 1 && tokenClass != jomini.TokenEventID &&
		!slices.ContainsFunc(steps[:len(steps)-1], func(step jomini.ChainStep) bool {
			return !w.schema.IsEventTarget(w.tree.TextAt(step.Span))
		})
	isMath := context.isMath()
	takesValue := context.Category != CategoryEventTarget && context.Field != nil && context.Field.Value.Value.Values
	if w.schema.Values == "" || !isChain && !isMath && !takesValue {
		return Reference{}, false
	}

	_, isDefinition := w.schema.FindDefinition(last)
	switch {
	case !jomini.Classify(last).IsIdentifier() || isDefinition || w.schema.IsEventTarget(last) || schema.IsBoolean(last):
		return Reference{}, false
	case isQuoted && !isChain, isMath && !w.takesNumber(context.findFormula()):
		return Reference{}, false
	}

	reference := Reference{Database: w.schema.Values, Key: last, Span: tail}
	if !isChain && !isMath && !context.Field.Value.Source.CanAccuse() {
		reference.Inferred, reference.Cause = true, heldBackBy(context.Field.Value.Source, schema.CauseVanillaDatabase)
	}

	return reference, true
}

// findFormula returns the context that opens the formula a statement is part of: the nearest block
// around it that is not a math keyword's, an if's, an event target's or a list's.
func (c *Context) findFormula() *Context {
	opener := c.Parent
	for opener.Parent != nil {
		keyword := opener.Keyword
		isInner := opener.Category == CategoryEventTarget || opener.Iterates ||
			keyword != nil && (keyword.KeywordClass == schema.KeywordClassMath || keyword.Shape == schema.ShapeEnclosing)
		if !isInner {
			break
		}

		opener = opener.Parent
	}

	return opener
}

// takesNumber reports whether the key that opens a formula takes a number. It does unless a firm
// source says otherwise, as EU5's doc files give a situation's secondary_map_color a color.
func (w *walker) takesNumber(opener *Context) bool {
	if opener.Field == nil || !opener.Field.Value.Source.CanAccuse() {
		return true
	}

	switch expected := opener.Field.Value.Value; expected.ValueType {
	case schema.ValueTypeNumber, schema.ValueTypeBlock, schema.ValueTypeUnknown:
		return true
	case schema.ValueTypeReference:
		return expected.Database == w.schema.Values
	}

	return false
}

// judgeValue records a finding for a value of a type its key does not take, as a word where a
// number goes. It does so only where a firm source states the type and every value the game's own
// files write there fits it; elsewhere the context says why it does not.
func (w *walker) judgeValue(context *Context, statement int32) {
	field, current := context.Field, w.tree.Statements[statement]
	isJudged := context.Category == CategoryField || context.Category == CategoryReference ||
		context.Category == CategoryEffectOrTrigger
	if !isJudged || field == nil || !field.Value.IsStated() || current.IsBlock() || current.Value.IsEmpty() ||
		context.ValueCategory == CategoryReference {
		return
	}

	if source := field.Value.Source; !source.CanAccuse() {
		context.Cause = cmp.Or(context.Cause, heldBackBy(source, schema.CauseVanillaValues))

		return
	}

	expected, value := field.Value.Value, w.tree.TextAt(current.Value)
	switch {
	case expected.Database == schema.File, expected.ValueType == schema.ValueTypeText, expected.ValueType == schema.ValueTypeBlock:
		return

	// where a number is expected the game also reads a script value, or a trigger that returns a
	// number
	case expected.ValueType == schema.ValueTypeNumber && current.ValueClass.IsIdentifier():
		context.Cause = cmp.Or(context.Cause, schema.CauseNumberValue)

		return

	case strings.ContainsAny(value, "[$@"), w.schema.MatchValue(expected, value):
		return
	}

	for vanilla := range field.Vanilla.Values {
		if !w.schema.MatchValue(expected, vanilla) {
			context.Cause = cmp.Or(context.Cause, schema.CauseVanillaValues)

			return
		}
	}

	w.findings = append(w.findings, Finding{
		Check: CheckValue, Span: current.Value, Expected: expected,
		Facts: DescribeReference(Reference{Key: w.tree.Unquoted(current.Key)}),
	})
}

// judgeDate records a finding for a date the game cannot have, as 1066.13.1, written as a key or
// as the value of a field a firm source says takes a date.
func (w *walker) judgeDate(context *Context, statement int32) {
	current := w.tree.Statements[statement]
	if current.KeyClass == jomini.TokenDate {
		w.judgeDateAt(current.Key)
	}

	field := context.Field
	if field == nil || current.IsBlock() || field.Value.Value.ValueType != schema.ValueTypeDate {
		return
	}

	if source := field.Value.Source; !source.CanAccuse() {
		context.Cause = cmp.Or(context.Cause, heldBackBy(source, schema.CauseVanillaValues))

		return
	}

	w.judgeDateAt(current.Value)
}

func (w *walker) judgeDateAt(span jomini.Span) {
	text := w.tree.Unquoted(span)
	if date, ok := jomini.ParseGameDate(text); ok && !date.IsValid() {
		w.addFinding(CheckDate, span, DescribeReference(Reference{Key: text}))
	}
}

// judgeReferences sets as inferred each reference that is no mistake where nothing defines its
// key: one of no database, a key script saves, a call anything may answer, a widget's type, and,
// with the cause, a key written with a parameter or after an event target's colon.
func judgeReferences(references []Reference) {
	for position := range references {
		reference := &references[position]
		if reference.Inferred || reference.Database == "" || schema.IsSavedDatabase(reference.Database) ||
			reference.Caller == schema.AnyCall || reference.Caller == schema.GUIWidgetTypeCalls {
			reference.Inferred = true

			continue
		}

		switch {
		case isPrefixed(reference.Key):
			reference.Inferred, reference.Cause = true, schema.CauseEventTargetKey
		case strings.Contains(reference.Key, "$"):
			reference.Inferred, reference.Cause = true, schema.CauseParameterValue
		}
	}
}

// isPrefixed reports whether a chain writes a key after an event target's colon, as scope:x, in an
// event target's parentheses too.
func isPrefixed(chain string) bool {
	return slices.ContainsFunc(jomini.SplitChain(chain, 0), func(step jomini.ChainStep) bool {
		return !step.Prefix.IsEmpty() || !step.Argument.IsEmpty() && isPrefixed(chain[step.Argument.Start:step.Argument.End])
	})
}
