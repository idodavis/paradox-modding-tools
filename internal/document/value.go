package document

import (
	"cmp"
	"path"
	"slices"
	"strings"

	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/schema"
)

// walkValue returns the reference a plain statement's value makes, and nil where it makes none:
// a definition's key or a localization key, where the statement's field takes one, and a script
// value's key where it takes a number and no word of the field's own is written. It returns the
// value's category where the field tells it, and none where it does not. It keeps the scope a
// statement saves, and judges the value by what a declared field takes: a key of the block's own,
// or one read as script where a source says the block holds script.
func (w *walk) walkValue(statement *jomini.Statement, field *schema.Field, in block) (*Occurrence, Category) {
	value, span, takes := statement.Value(), statement.UnquotedValueSpan(), field.TakenValue()
	if in.findOwn(statement.Key()) == field || in.isDeclared() {
		w.findWrongValue(statement, field)
	}

	// Among an effect's own keys, what is saved is the scope of what the effect makes, which no
	// source tells.
	saved := in.scope
	if in.shape == schema.ValueFields {
		saved = scope{}
	}

	switch {
	case field.Value == schema.ValueSavedScope:
		saveScope(w.saving, value, saved)
		delete(w.temporaryScopes, value)

		return nil, CategoryDefinition
	case field.Value == schema.ValueTemporaryScope:
		saveScope(w.temporaryScopes, value, saved)

		return nil, CategoryDefinition
	case strings.HasSuffix(field.Key, ":"):
		// A prefix names what is written after its colon. Its value is a scope it is compared with,
		// as this is in c:FRA = this.
	case slices.Contains(field.Choices, value):
		// A word of the field's own and a scope name no definition.
		return nil, CategoryChoice
	case w.schema.IsScope(field, value):
		return nil, CategoryEventTarget
	case w.namesFile(statement, field):
		return w.addReference(schema.ValueFile, span, field.Key), 0
	case w.namesDefinition(statement, takes):
		return w.addReference(takes, span, field.Key), 0
	case w.namesIcon(statement, field):
		return w.addReference(schema.ValueFile, span, field.Key), 0
	case statement.ValueClass != jomini.TokenIdentifier || w.scriptValues.Key == "":
	case takes == schema.ValueNumber && w.triggers[value] == nil && w.eventTargets[strings.ToLower(value)] == nil:
		// A key that takes words of its own beside a number may take one vanilla never writes.
		w.isOptional = w.isOptional || len(field.Choices) > 0

		return w.addReference(w.scriptValues.Key, span, field.Key), 0
	}

	return nil, 0
}

// namesFile reports whether a statement's plain value is the path of a file: one its field takes,
// or one with a folder in it that is written for the definition's icon.
func (w *walk) namesFile(statement *jomini.Statement, field *schema.Field) bool {
	value := statement.Value()
	isPlain := statement.ValueClass == jomini.TokenIdentifier || statement.ValueClass == jomini.TokenText

	return isPlain && value != "" && field.Value == schema.ValueFile ||
		w.namesIcon(statement, field) && strings.Contains(value, "/")
}

// namesIcon reports whether a statement's plain value is written for the definition's icon: a
// path, or the name of a file alone, which stands in a folder the statement does not tell.
func (w *walk) namesIcon(statement *jomini.Statement, field *schema.Field) bool {
	value := statement.Value()
	isPlain := statement.ValueClass == jomini.TokenIdentifier || statement.ValueClass == jomini.TokenText

	return isPlain && value != "" && slices.Contains(w.schema.IconFields, field.Key) &&
		!slices.Contains(w.schema.EmptyValues, value)
}

// namesDefinition reports whether a statement's plain value names a definition of a database, or a
// localization key where that is what the key given says, which may have dots, as feast.1.t has. A
// value that stands for no definition, as none in holding = none, names none. A number names one
// where a database's keys are numbers, as a character's in the games' history.
func (w *walk) namesDefinition(statement *jomini.Statement, key string) bool {
	database := w.schema.Databases[key]
	isKey := statement.ValueClass == jomini.TokenIdentifier || statement.ValueClass == jomini.TokenEventID
	if key == schema.ValueLocalization {
		return isKey || statement.ValueClass == jomini.TokenChain && !strings.Contains(statement.Value(), ":")
	}

	isDefinition := database != nil && database.HasFiles() && (isKey || statement.ValueClass == jomini.TokenNumber)

	return isDefinition && !slices.Contains(w.schema.EmptyValues, statement.Value())
}

// findWrongValue adds a finding for a value that is not what its field takes: another word than
// yes or no, a word that is none of the field's choices, or a date no calendar has. It finds one
// only where the dumps or a doc file say what the field takes. The choices of a number stand beside
// every number, a script value's key among them, and no word is wrong there.
func (w *walk) findWrongValue(statement *jomini.Statement, field *schema.Field) {
	value, isWord := statement.Value(), statement.ValueClass == jomini.TokenIdentifier
	isDeclared := field.Source == schema.SourceDumps || field.Source == schema.SourceDocFile
	isPlain := isWord || statement.ValueClass == jomini.TokenNumber
	takes := ""
	switch {
	case !isDeclared || field.Value == schema.ValueNumber:
	case field.Value == schema.ValueDate:
		w.findWrongDate(statement.ValueSpan, field.Key)
	case field.Value == schema.ValueBoolean && isPlain && !schema.IsBoolean(value):
		takes = "yes or no"
	case len(field.Choices) > 0 && isWord && !slices.Contains(field.Choices, value):
		takes = "one of " + strings.Join(field.Choices, ", ")
	}

	if takes != "" {
		w.find("wrong-value", statement.ValueSpan, field.Key, takes, value)
	}
}

// findWrongDate adds a finding for a date no calendar has, as 1066.13.1, written at a span.
// fieldKey is the key that takes the date.
func (w *walk) findWrongDate(span jomini.Span, fieldKey string) {
	written := w.tree.Unquoted(span)
	if date, ok := jomini.ParseGameDate(written); !ok || date.IsValid() {
		return
	}

	w.find("wrong-value", span, fieldKey, "a date of the calendar", written)
}

// findWrongDateKey adds a finding for a statement whose key is a date no calendar has. What takes
// it is the key of the block it is written in, and the file for a top statement.
func (w *walk) findWrongDateKey(statement *jomini.Statement) {
	if statement.KeyClass == jomini.TokenDate {
		w.findWrongDate(statement.KeySpan, cmp.Or(statement.Parent().Key(), path.Base(w.file.Path)))
	}
}
