// values.go reads a statement's value during the walk: what it refers to,
// and whether it fits what its key takes.

package lang

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
)

// lookupValue records what a statement's value is and what it refers to. A
// value that names nothing but is a chain of links is a link; yes and no
// never are. A chain that names something, as location:london.owner, refers
// to its links first and then to what it names.
func (w *walker) lookupValue(context *Context, statement int32, level int) {
	current := w.tree.Statements[statement]
	if current.IsBlock() || current.Value.IsEmpty() {
		return
	}

	span := w.tree.UnquotedSpan(current.Value)
	text := w.tree.Text(span)
	before := len(context.References)

	switch current.ValueClass {
	case jomini.ClassParameter:
		context.ValueGroup = CategoryParameter

		return

	case jomini.ClassConstant, jomini.ClassExpression:
		context.ValueGroup = CategoryConstant
		if current.ValueClass == jomini.ClassConstant {
			context.References = append(context.References, Reference{Database: Constant, Name: text, Span: span})
			context.References = append(context.References, w.listConstantArt(context, level, text, span)...)
		}

		// an expression, as @[base * 2], refers to each constant it uses
		for _, token := range jomini.ListConstants(text, span.Start) {
			context.References = append(context.References,
				Reference{Database: Constant, Name: "@" + w.tree.Text(token), Span: token})
		}

		return
	}

	if call, ok := w.tree.ParseBracketed(current.Value); ok {
		context.ValueGroup, context.Call = CategoryCall, new(call)
		context.References = append(context.References, w.schema.ListCallReferences(call, context.Datacontext)...)

		return
	}

	isSaved := isSavedName(context, span)
	if text != "" && !strings.ContainsAny(text, "[$") && !isSaved {
		context.References = append(context.References, w.listNames(context, statement, level, span)...)
	}

	field := context.Field
	switch {
	// a name the statement saves, as in save_scope_as = x, is defined by
	// the value
	case isSaved && context.Defines && context.Definition.Span == span:
		context.ValueGroup = CategoryDefinition

	case isSaved || len(context.References) > before:
		context.ValueGroup = CategoryReference
		if strings.Contains(text, ":") && w.schema.isChain(text) {
			context.References = slices.Insert(context.References, before, w.schema.listLinkUses(text, span.Start)...)
		}

	case field != nil && field.Value.Value.ValueType == ValueTypeChoice && w.schema.MatchValue(field.Value.Value, text):
		context.ValueGroup = CategoryChoice

	case !slices.Contains(Bools, text) && w.schema.isChain(text):
		context.ValueGroup = CategoryLink
		context.References = append(context.References, w.schema.listLinkUses(text, span.Start)...)
	}
}

// listConstantArt returns the file a constant holds where the constant is
// written at a key that leads to its definition's art, as CK3's innovations
// write icon = @maa_icon. A file writes its constants among its first
// statements.
func (w *walker) listConstantArt(context *Context, level int, text string, span jomini.Span) []Reference {
	place, isArt := FindArt(w.dialect, w.schema, context.Database, w.listDefinitionKeys(level), text)
	value, isWritten := w.tree.FindChildValue(0, text)
	if !isArt || place.Target != File || !isWritten {
		return nil
	}

	return []Reference{{Database: File, Name: place.nameFile(value), Span: span, Art: place.Art}}
}

// nameFile returns the file a value names at a place: the value with the
// place's extension, in the place's folder where it does not start at the
// games' gfx folder, as CK3's type_icon = "duchy_buildings/dragon_kiln.dds".
func (k KeyReference) nameFile(value string) string {
	if k.Folder != "" && !strings.HasPrefix(value, "gfx/") {
		value = k.Folder + "/" + value
	}

	return value + k.Extension
}

// isSavedName reports whether the value is a name its own statement saves or
// reads back, as in has_character_flag = x. Such a value names nothing else,
// even where it looks like an event's id.
func isSavedName(context *Context, span jomini.Span) bool {
	if context.Defines && context.Definition.Span == span {
		database := context.Definition.Database
		if slices.Contains(Links, database) || database == SetupCharacters || database == SetupDynasties {
			return true
		}
	}

	return slices.ContainsFunc(context.References, func(reference Reference) bool {
		return reference.Span == span && slices.Contains(Links, reference.Database)
	})
}

// listNames returns the references a plain value makes: one in each database
// that its field, its keyword, its place or its block's shape says it may
// name, then a script value and the names after a link's colon.
func (w *walker) listNames(context *Context, statement int32, level int, span jomini.Span) []Reference {
	current := w.tree.Statements[statement]
	text, class := w.tree.Text(span), current.ValueClass

	// a math keyword's value such as opinion(scope:ruler) stands for the
	// command's number, so only its argument refers to anything
	step, command, isCall := w.schema.FindKeyCall(text, span.Start)
	if isCall && context.isMath() {
		return w.listArgumentReferences(command, command.Field, step.Arguments[0])
	}

	claim, databases := w.listClaimed(context, text, command)
	place, hasPlace := w.findPlace(context, statement, level, text)

	// a row of this package outranks what only the game's files suggest
	if hasPlace && context.Field != nil && context.Field.Value.Source == SourceVanilla {
		claim, databases = "", nil
	}

	// a switch's trigger may be a trigger such as has_culture, or a link
	if keyword := context.Keyword; keyword != nil && keyword.Names != "" && w.schema.LookupDefinition(keyword.Names, text) != nil {
		databases = append(databases, keyword.Names)
	}

	if hasPlace {
		databases = append(databases, place.Target)
		if place.Also != "" {
			databases = append(databases, place.Also)
		}
	}

	// a value with a space is literal text, since a message key has none
	if database := ShapeRows[findShape(context)].Values; database != "" && !hasPlace && !strings.Contains(text, " ") {
		databases = append(databases, database)
	}

	// an image names its file wherever nothing else is named; one no file has
	// accuses nothing, as it may sit below a folder the definition writes
	isImage := len(databases) == 0 && files.Classify(text) == files.FormatImage
	if isImage {
		databases = append(databases, File)
	}

	// an event id names an event where its field takes events, or takes
	// nothing, no row places it and an events file declares its namespace
	namespace, _, _ := strings.Cut(text, ".")
	if w.schema.Events != "" && w.file.Format == files.FormatScript && class == jomini.ClassEventID &&
		(claim == w.schema.Events ||
			claim == "" && !hasPlace && w.schema.LookupScripted(w.winners, EventNamespaces, namespace) != nil) {
		databases = append(databases, w.schema.Events)
	}

	// what only the game's files say a field takes accuses no mod
	isInferred := claim != "" && !context.Field.Value.Source.CanAccuse() && !slices.Contains(databases[1:], claim)

	var references []Reference
	for position, database := range databases {
		if slices.Contains(databases[:position], database) {
			continue
		}

		reference := w.makeReference(context, span, database, claim, place)
		reference.Inferred = reference.Inferred || position == 0 && (isInferred || isImage)
		references = append(references, reference)
	}

	links := jomini.Links(text, span.Start)
	if value, ok := w.findScriptValue(context, links, class, current.Value != span); ok {
		references = append(references, value)
	}

	return append(references, w.listPrefixed(links)...)
}

// makeReference returns the reference a value makes in one database: the
// file its place names, with the art it leads to, or the name its field's
// stem builds. A name of a database that needs no definition there accuses
// nothing, as a name of an effect's localization does not.
func (w *walker) makeReference(context *Context, span jomini.Span, database, claim string, place KeyReference) Reference {
	text := w.tree.Text(span)
	reference := Reference{Database: database, Name: text, Span: span}
	switch {
	case database == place.Target:
		reference.Name, reference.Literal, reference.Art = place.nameFile(text), place.Literal, place.Art
	case database == claim && context.Field.Value.Value.Stem != "":
		reference.Name = fmt.Sprintf(context.Field.Value.Value.Stem, text)
	}

	owner := w.schema.Databases[database]
	reference.Inferred = owner != nil && owner.Declaration.AllowsUndefined

	return reference
}

// isMath reports whether the statement's key is a math keyword, such as add.
func (c *Context) isMath() bool {
	return c.Keyword != nil && c.Keyword.Class == KeywordClassMath
}

// listArgumentReferences returns the references of an argument in
// parentheses after a command's name, as in
// aptitude(court_jester_court_position). The argument stands for one key of
// the command, so it names a definition of that key's database, unless it
// is a link.
func (w *walker) listArgumentReferences(command *Definition, arguments *Field, argument jomini.Argument) []Reference {
	field := arguments.findChild(command.ArgumentKey)
	if field != nil && field.Value.Value.ValueType == ValueTypeReference && field.Value.Value.Database != "" &&
		!w.schema.IsLink(argument.Text) {
		return []Reference{{
			Database: field.Value.Value.Database, Name: argument.Text, Span: argument.Span,
			Inferred: !field.Value.Source.CanAccuse(),
		}}
	}

	return w.listPrefixed(jomini.Links(argument.Text, argument.Span.Start))
}

// listPrefixed returns the references of the names a chain writes after a
// colon, as norse in culture:norse. A name that is itself a chain, as
// scope:overlord in relations:scope:overlord, gives that chain's references.
func (w *walker) listPrefixed(links []jomini.Link) []Reference {
	var references []Reference
	for _, link := range links {
		if link.Prefix.IsEmpty() {
			continue
		}

		label := w.tree.Text(link.Name)
		database, _ := w.schema.LookupPrefix(w.tree.Text(link.Prefix))

		switch {
		case !slices.Contains(Links, database) && w.schema.IsLink(label):
			references = append(references, w.listPrefixed(jomini.Links(label, link.Name.Start))...)
		case database != "":
			references = append(references, w.listLabelReferences(database, label, link.Name.Start)...)
		}
	}

	return references
}

// listLabelReferences returns the references of one name after a link's
// colon. Where the database joins names with a separator there are two:
// define:NAI|X names the group NAI and the define NAI|X.
func (w *walker) listLabelReferences(database, label string, start int) []Reference {
	owner := w.schema.Databases[database]
	if owner == nil || owner.Declaration.Separator == "" {
		return []Reference{{Database: database, Name: label, Span: jomini.Span{Start: start, End: start + len(label)}}}
	}

	holder, rest, _ := strings.Cut(label, owner.Declaration.Separator)
	references := []Reference{{Database: database, Name: holder, Span: jomini.Span{Start: start, End: start + len(holder)}}}
	key, _, _ := strings.Cut(rest, owner.Declaration.Separator)
	if key == "" {
		return references
	}

	keyStart := start + len(holder) + len(owner.Declaration.Separator)

	for _, nested := range owner.Nested {
		references = append(references, Reference{
			Database: nested, Name: w.schema.JoinNested(nested, holder, key),
			Span: jomini.Span{Start: keyStart, End: keyStart + len(key)},
		})
	}

	return references
}

// listClaimed returns the database the key's field says the value names,
// with its nested databases where the field allows them. command is what the
// value calls, if it is written as a call. It returns none where the key or
// the value is a link. A localization key may start like a link, as
// great_holy_war.0051.generic.start.tt does, so there only a whole chain of
// links counts as one.
func (w *walker) listClaimed(context *Context, text string, command *Definition) (string, []string) {
	field := context.Field
	if !field.claimsDatabase() || context.Category == CategoryLink {
		return "", nil
	}

	claim := field.Value.Value.Database
	isLink := w.schema.IsLink(text) || command != nil && command.Database == DumpLinks
	if isLink && (claim != Localization || w.schema.isChain(text)) {
		return "", nil
	}

	databases := []string{claim}
	if database := w.schema.Databases[claim]; database != nil && field.Value.Value.Nested {
		databases = append(databases, database.Nested...)
	}

	return claim, databases
}

// findPlace returns the row of the database a value names because of where
// it is written: its target, the folder of a file it names without one, and
// whether the game shows it as written. It returns false where the place
// names no database.
func (w *walker) findPlace(context *Context, statement int32, level int, text string) (KeyReference, bool) {
	key, keys := w.frames[level].label, w.listDefinitionKeys(level)

	// a GUI file's widgets name definitions by one key at any depth
	if widgets := w.schema.Databases[GUIWidgetDatabase]; w.file.Format == files.FormatGUI && widgets != nil {
		for _, row := range widgets.Declaration.References {
			if key == row.KeyPath {
				return row, true
			}
		}
	}

	database := w.schema.Databases[context.Database]
	if database != nil {
		for _, row := range database.Declaration.References {
			if jomini.MatchKeyPath(row.KeyPath, keys) {
				row.Target = cmp.Or(row.Target, database.Name)

				return row, true
			}
		}
	}

	// a definition's own name is no picture of it, as a GUI text icon's
	// icon = x names the icon
	isName := context.Definition != nil && context.Definition.Span == w.tree.UnquotedSpan(w.tree.Statements[statement].Value)
	if place, ok := FindArt(w.dialect, w.schema, context.Database, keys, text); ok && !isName {
		return place, true
	}

	if database != nil && (!context.Defines || !context.Definition.Alias) {
		if target, isAlias := database.Declaration.Aliases[key]; isAlias {
			return KeyReference{Target: cmp.Or(target, database.Name)}, true
		}
	}

	coat, folder, ok := w.findCoatDatabase(statement, level, text)

	return KeyReference{Target: coat, Folder: folder}, ok
}

// listDefinitionKeys returns the keys from the definition a statement is
// written inside down to the statement's own key, the keys its database's
// rows are written with, or from the top of the file outside any. A nested
// definition, as one of EU5's unique production methods, starts keys of its
// own.
func (w *walker) listDefinitionKeys(level int) []string {
	keys, definition := w.frames[level].path, w.frames[level].context.Definition
	for outer := level; outer > 0; outer-- {
		if frame := w.frames[outer]; frame.context.Defines && frame.context.Definition == definition {
			return keys[len(frame.path):]
		}
	}

	return keys
}

// FindArt returns what a value under a key path of a definition names on the
// way to the definition's art, and which art: the file of a picture row's
// key, an event's own picture file, or a step of an event's picture chain,
// the file its last step's definition names or the one that definition falls
// back on. A step's value with a slash is a file's path, which Vic3's video
// step also takes (events/brazil/amazonas.txt:15), and a matched step's
// values are names in its own database. A step that picks a block by a field
// is no place: the code that follows the chain reads that block itself. It
// returns false for a key that leads to no art.
func FindArt(dialect *Dialect, schema *Schema, database string, keys []string, value string) (KeyReference, bool) {
	for _, row := range DefinitionPictures {
		if row.Key != "" && row.Holds(dialect, database) && jomini.MatchKeyPath(row.Key, keys) {
			return KeyReference{Target: File, Folder: row.Folder, Art: row.Art()}, true
		}
	}

	picture, start := dialect.Events.Picture, schema.Events
	if database == start && picture.FileKey != "" && jomini.MatchKeyPath(picture.FileKey, keys) {
		return KeyReference{Target: File, Art: ArtPicture}, true
	}

	for _, chain := range picture.Chains {
		start = schema.Events
		for _, step := range chain.Steps {
			if start == database && !strings.Contains(step.Key, "[") && jomini.MatchKeyPath(step.Key, keys) {
				target := cmp.Or(step.Names, step.Database)
				if strings.Contains(value, "/") {
					target = File
				}

				return KeyReference{Target: target, Art: ArtPicture}, true
			}

			start = step.Database
		}

		switch {
		case start != database:
		case jomini.MatchKeyPath(chain.FileKey, keys):
			return KeyReference{Target: File, Art: ArtPicture}, true
		case chain.Fallback != "" && jomini.MatchKeyPath(chain.Fallback, keys):
			return KeyReference{Target: start, Art: ArtPicture}, true
		}
	}

	return KeyReference{}, false
}

// findCoatDatabase returns the database a value names inside a coat of arms,
// and the folder of a picture it names.
func (w *walker) findCoatDatabase(statement int32, level int, text string) (string, string, bool) {
	if w.database == nil || w.database.Name != CoatDatabase {
		return "", "", false
	}

	isSlot := func(key string) bool {
		return slices.ContainsFunc(CoatSlots, func(slot string) bool { return strings.EqualFold(slot, key) })
	}
	key, holder := w.frames[level].label, w.frames[level-1].label

	switch {
	case !w.tree.Statements[statement].Tag.IsEmpty():
		return CoatListsDatabase, "", true

	case isSlot(key) && !isSlot(text):
		return CoatColorsDatabase, "", true

	case key == CoatPatternKey:
		return File, CoatTextureFolders[key], true

	case key == CoatTextureKey && CoatTextureFolders[holder] != "":
		return File, CoatTextureFolders[holder], true
	}

	return "", "", false
}

// findScriptValue returns the reference a value makes to a script value: as
// the last link of a chain (root.my_value), as a math keyword's value
// (add = my_value), or as the value of a field that takes one. Where only
// the game's files say the field takes one, it accuses no mod.
func (w *walker) findScriptValue(
	context *Context, links []jomini.Link, class jomini.Class, isQuoted bool,
) (Reference, bool) {
	tail := links[len(links)-1].Span
	last := w.tree.Text(tail)
	isChain := len(links) > 1 && class != jomini.ClassEventID &&
		!slices.ContainsFunc(links[:len(links)-1], func(link jomini.Link) bool { return !w.schema.IsLink(w.tree.Text(link.Span)) })
	isMath := context.isMath()
	takesValue := context.Category != CategoryLink && context.Field != nil && context.Field.Value.Value.Values
	isCommand := w.schema.FindCommand(last) != nil

	switch {
	case w.schema.Values == "" || !isChain && !isMath && !takesValue:
		return Reference{}, false
	case !jomini.Classify(last).IsIdentifier() || isCommand || w.schema.IsLink(last) || slices.Contains(Bools, last):
		return Reference{}, false
	case isQuoted && !isChain, isMath && !w.takesNumber(findFormula(context)):
		return Reference{}, false
	}

	isInferred := !isChain && !isMath && !context.Field.Value.Source.CanAccuse()

	return Reference{Database: w.schema.Values, Name: last, Span: tail, Inferred: isInferred}, true
}

// findFormula returns the statement that opens the formula a statement is
// part of: the nearest block around it that is not a math keyword's, an
// if's, a link's or a list's.
func findFormula(context *Context) *Context {
	opener := context.Parent
	for opener.Parent != nil {
		keyword := opener.Keyword
		isInner := opener.Category == CategoryLink || opener.Iterates ||
			keyword != nil && (keyword.Class == KeywordClassMath || keyword.Shape == ShapeEnclosing)
		if !isInner {
			break
		}

		opener = opener.Parent
	}

	return opener
}

// takesNumber reports whether the key that opens a formula takes a number.
// It does unless a firm source says otherwise, as EU5's docs give a
// situation's secondary_map_color a color.
func (w *walker) takesNumber(opener *Context) bool {
	if opener.Field == nil || !opener.Field.Value.Source.CanAccuse() {
		return true
	}

	switch expected := opener.Field.Value.Value; expected.ValueType {
	case ValueTypeNumber, ValueTypeBlock, ValueTypeUnknown:
		return true
	case ValueTypeReference:
		return expected.Database == w.schema.Values
	}

	return false
}

// judgeValue records a problem for a value of a type its key does not take,
// as a word where a number goes. It does so only where a firm source states
// the type and every value the game's own files write there fits it.
func (w *walker) judgeValue(context *Context, statement int32) {
	field, current := context.Field, w.tree.Statements[statement]
	eligible := context.Category == CategoryField || context.Category == CategoryReference ||
		context.Category == CategoryCommand
	if !eligible || field == nil || !field.Value.IsStated() || !field.Value.Source.CanAccuse() || current.IsBlock() ||
		current.Value.IsEmpty() || context.ValueGroup == CategoryReference {
		return
	}

	expected, text := field.Value.Value, w.tree.Text(current.Value)
	if expected.Database == File || expected.ValueType == ValueTypeText || expected.ValueType == ValueTypeBlock {
		return
	}

	// where a number is expected the game also reads a script value, or a
	// trigger that returns a number
	if expected.ValueType == ValueTypeNumber && current.ValueClass.IsIdentifier() || strings.ContainsAny(text, "[$@") ||
		w.schema.MatchValue(expected, text) {
		return
	}

	for value := range field.Vanilla.Values {
		if !w.schema.MatchValue(expected, value) {
			return
		}
	}

	w.problems = append(w.problems, Problem{
		Code: ProblemValue, Span: current.Value, Expected: expected,
		Facts: DescribeReference(Reference{Name: w.tree.Unquoted(current.Key)}),
	})
}

// judgeDate records a problem for a date the game cannot have, as 1066.13.1,
// written as a key or as the value of a field a firm source says takes a
// date.
func (w *walker) judgeDate(context *Context, statement int32) {
	current := w.tree.Statements[statement]
	spans := make([]jomini.Span, 0, 2)
	if current.KeyClass == jomini.ClassDate {
		spans = append(spans, current.Key)
	}

	field := context.Field
	if field != nil && !current.IsBlock() && field.Value.Value.ValueType == ValueTypeDate && field.Value.Source.CanAccuse() {
		spans = append(spans, current.Value)
	}

	for _, span := range spans {
		if date, ok := jomini.ParseDate(w.tree.Unquoted(span)); ok && !date.IsValid() {
			w.record(ProblemDate, span, DescribeReference(Reference{Name: w.tree.Unquoted(span)}))
		}
	}
}

// judge marks as inferred each reference that is no mistake when nothing
// defines its name: a name script saves, a call anything may answer, a
// widget's type, and a name with a link's colon or a parameter in it.
func judge(references []Reference) {
	for position := range references {
		reference := &references[position]
		reference.Inferred = reference.Inferred || reference.Database == "" || slices.Contains(Links, reference.Database) ||
			reference.Caller == AnyCall || reference.Caller == GUITagCalls || hasPrefix(reference.Name) ||
			strings.Contains(reference.Name, "$")
	}
}

// hasPrefix reports whether a chain writes a name after a link's colon, as
// scope:x, inside a link's parentheses too.
func hasPrefix(chain string) bool {
	return slices.ContainsFunc(jomini.Links(chain, 0), func(link jomini.Link) bool {
		return !link.Prefix.IsEmpty() || !link.Argument.IsEmpty() && hasPrefix(chain[link.Argument.Start:link.Argument.End])
	})
}
