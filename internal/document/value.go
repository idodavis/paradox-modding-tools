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
// value's key where it takes a number and no word of the field's own is written. It keeps the scope
// a statement saves, and judges the value by what a declared field takes: a key of the block's own,
// or one read as script where a source says the block holds script.
func (w *walk) walkValue(statement int32, field *schema.Field, in block) *Occurrence {
	current := w.tree.Statements[statement]
	span := w.tree.UnquotedSpan(current.Value)
	value := w.tree.TextAt(span)
	takes := cmp.Or(field.PlainValue, field.Value)
	if in.findOwn(w.tree.TextAt(current.Key)) == field || in.isDeclared() {
		w.findWrongValue(current, field, value)
	}

	// Among an effect's own keys, what is saved is the scope of what the effect makes, which no
	// source tells.
	saved := in.scope
	if in.holds == schema.ValueFields {
		saved = scope{}
	}

	switch {
	case field.Value == schema.ValueSavedScope:
		saveScope(w.saving, value, saved)
		delete(w.temporaryScopes, value)
	case field.Value == schema.ValueTemporaryScope:
		saveScope(w.temporaryScopes, value, saved)
	case strings.HasSuffix(field.Key, ":"):
		// A prefix names what is written after its colon. Its value is a scope it is compared with,
		// as this is in c:FRA = this.
	case slices.Contains(field.Choices, value) || w.schema.IsScope(field, value):
		// A word of the field's own and a scope name no definition.
	case w.namesDefinition(current, takes):
		return w.addReference(takes, span, field.Key)
	case current.ValueClass != jomini.TokenIdentifier || w.scriptValues.Key == "":
	case takes == schema.ValueNumber && w.triggers[value] == nil && w.eventTargets[strings.ToLower(value)] == nil:
		return w.addReference(w.scriptValues.Key, span, field.Key)
	}

	return nil
}

// namesDefinition reports whether a statement's plain value names a definition of a database, or a
// localization key where that is what the key given says. A value that stands for no definition, as
// none in holding = none, names none. A number names one where a database's keys are numbers, as a
// character's in the games' history.
func (w *walk) namesDefinition(current jomini.Statement, key string) bool {
	database := w.schema.Databases[key]
	isKey := current.ValueClass == jomini.TokenIdentifier || current.ValueClass == jomini.TokenEventID
	if key == schema.ValueLocalization {
		return isKey
	}

	isDefinition := database != nil && database.HasFiles() && (isKey || current.ValueClass == jomini.TokenNumber)

	return isDefinition && !slices.Contains(w.schema.EmptyValues, w.tree.Unquoted(current.Value))
}

// findWrongValue adds a finding for a value that is not what its field takes: another word than
// yes or no, a word that is none of the field's choices, or a date no calendar has. It finds one
// only where the dumps or a doc file say what the field takes. The choices of a number stand beside
// every number, a script value's key among them, and no word is wrong there.
func (w *walk) findWrongValue(current jomini.Statement, field *schema.Field, value string) {
	isDeclared := field.Source == schema.SourceDumps || field.Source == schema.SourceDocFile
	isPlain := current.ValueClass == jomini.TokenIdentifier || current.ValueClass == jomini.TokenNumber
	takes := ""
	switch {
	case !isDeclared || field.Value == schema.ValueNumber:
	case field.Value == schema.ValueDate:
		w.findWrongDate(current.Value, field.Key)
	case field.Value == schema.ValueBoolean && isPlain && !schema.IsBoolean(value):
		takes = "yes or no"
	case len(field.Choices) > 0 && current.ValueClass == jomini.TokenIdentifier && !slices.Contains(field.Choices, value):
		takes = "one of " + strings.Join(field.Choices, ", ")
	}

	if takes != "" {
		w.find("wrong-value", current.Value, field.Key, takes, value)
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
func (w *walk) findWrongDateKey(current jomini.Statement) {
	if current.KeyClass != jomini.TokenDate {
		return
	}

	parentKey := w.tree.TextAt(w.tree.Statements[current.Parent].Key)
	w.findWrongDate(current.Key, cmp.Or(parentKey, path.Base(w.file.Path)))
}
