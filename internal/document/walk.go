// Package document walks one file of a game or a mod into what PMT knows of it: a record for each
// statement, an occurrence for each key the file defines, refers to or localizes, and a finding for
// each thing a check found that needs no other file. Walk is run once for a file, and no reader of
// its answer parses or walks the file again.
//
// The walk goes down a script file a block at a time. Of each block it knows the field the block
// is written for, what the block holds and the scope script acts on in it, and it looks each key up
// by those. What it cannot know it says: a record whose scope or field is not known holds the
// cause.
//
// Nothing here fails over what a file holds. A statement the schema says nothing of is a record
// with its cause, and text that breaks the syntax is a finding.
package document

import (
	"cmp"
	"maps"
	"math"
	"regexp"
	"sort"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/schema"
)

// A Document is one file parsed and walked.
type Document struct {
	// Text is the text the file was walked from, which an editor may not have saved yet.
	Text files.Text `json:"-"`

	// Tree is the text parsed, and nil for what is no script and no GUI file. categories holds
	// what the walk decided of each of its statements' words, by the statement's position.
	Tree       *jomini.Tree `json:"-"`
	categories []statementCategories

	// Namespaces are the namespaces a file of events declares, in the order written.
	Namespaces []string `json:"-"`

	// Language is the language a localization file is for, and "" for any other file.
	// localizationCategories holds what the walk decided of its words, in the order written.
	Language               loc.Language `json:"language,omitempty"`
	localizationCategories []spanCategory

	// Records holds the record of each top statement, in the order written. A localization file
	// has none.
	Records     []Record     `json:"records"`
	Occurrences []Occurrence `json:"occurrences"`
	Findings    []Finding    `json:"findings"`
}

// CountUnknown returns how many of the document's records have each cause of not being known, by
// the cause's id.
func (d *Document) CountUnknown() map[string]int {
	counts := map[string]int{}
	var count func(records []Record)
	count = func(records []Record) {
		for _, record := range records {
			if record.UnknownCause != "" {
				counts[record.UnknownCause]++
			}

			count(record.Records)
		}
	}

	count(d.Records)

	return counts
}

// A Record is what the walk decided at one statement.
type Record struct {
	// Statement is the statement, and nil for a row of a table file.
	Statement *jomini.Statement `json:"-"`

	// Key is the statement's key as written, and "" for a value alone. Keyword is the word a
	// statement of a GUI file has before it, as template in template x { }.
	Key     string `json:"key,omitempty"`
	Keyword string `json:"keyword,omitempty"`

	// Field is what the schema says of the statement's key, and nil where no source says.
	Field *schema.Field `json:"field,omitempty"`

	// Scope is the scope type script acts on at the statement: inside its braces for a block, and
	// where it is written for a plain statement. It is "" outside script and where it is not known.
	Scope string `json:"scope,omitempty"`

	// Shape is the shape of the statement's block, schema.ValueTriggers or one of the values beside
	// it, and "" for a plain statement and where nothing tells.
	Shape string `json:"shape,omitempty"`

	// UnknownCause is the id of why the scope or the field is not known, the field's where both
	// are not. The schema's UnknownCauses holds its words.
	UnknownCause string `json:"unknownCause,omitempty"`

	// Tag is the word before the statement's value or brace: rgb in color = rgb { }, list in
	// color1 = list "x", and button in type x = button { }.
	Tag string `json:"tag,omitempty"`

	// Value is the statement's plain value, without its quotes, and "" for a block.
	Value string `json:"value,omitempty"`

	// Number and Color are what the game reads for the value, as 0.5 for @half and red's color for
	// "red", and nil where it is no number and no color. loadorder's Resolve alone gives them.
	Number *float64      `json:"number,omitempty"`
	Color  *jomini.Color `json:"color,omitempty"`

	// Reference is the occurrence the statement makes where its key or its value names a
	// definition.
	Reference *Occurrence `json:"reference,omitempty"`

	Site    Site     `json:"site"`
	Records []Record `json:"records,omitempty"`
}

// An Occurrence is one writing of a key in a file.
type Occurrence struct {
	// Database is the key of the database the key is a definition of.
	Database string `json:"database"`
	Key      string `json:"key"`
	Role     string `json:"role"`
	Site     Site   `json:"site"`

	// Position is the occurrence's place among those of its file.
	Position int32 `json:"position"`

	// Holder is the position, among the file's occurrences, of the one that defines the definition
	// this one is written in, and noHolder for one written in none.
	Holder int32 `json:"holder"`

	// Field is the key a reference is given to, as add_trait. Own is whether that key is written
	// straight in its definition's block, as an event's title is and the name of its option is not.
	Field string `json:"field,omitempty"`
	Own   bool   `json:"own,omitempty"`

	// Optional is whether nothing is wrong where no definition has a reference's key: one that
	// script asks for with exists or ?=, or a word that may be a parameter's or the game's own.
	Optional bool `json:"optional,omitempty"`

	// Parameters holds, for a definition, each parameter its block uses: TARGET for $TARGET$, and
	// TARGET|root for one with a default wherever it is used. For a reference to a scripted
	// definition it holds each parameter given there, as TARGET.
	Parameters []string `json:"parameters,omitempty"`

	// EntryMode is the entry mode written before a defining occurrence's key, as REPLACE, and
	// Priority the override priority its definition writes, 0 where it writes none.
	EntryMode string `json:"entryMode,omitempty"`
	Priority  int32  `json:"priority,omitempty"`

	// Subgroup is the subgroup a defining occurrence's definition is listed under: the value it
	// writes under its database's SubgroupField, or its namespace where its files declare one.
	Subgroup string `json:"subgroup,omitempty"`

	// Hash is the hash of what is written after the key: a definition's block, a table row's other
	// columns or a localization's text. It is 0 for a reference.
	Hash uint64 `json:"hash,omitempty"`

	// Local is whether a defining occurrence is known in its own file alone, as a scripted trigger
	// an event file defines for itself is.
	Local bool `json:"local,omitempty"`

	// Date is the date of the block the occurrence is written in, as 1066.9.15 is for a holder a
	// title's history names there. The zero date is none.
	Date jomini.GameDate `json:"date,omitzero"`
}

// What an occurrence does with its key.
const (
	RoleDefines   = "defines"
	RoleRefers    = "refers"
	RoleLocalizes = "localizes"
)

// DefaultSeparator stands between a parameter's key and its default in an occurrence's Parameters.
const DefaultSeparator = "|"

// FindOccurrence returns the occurrence at a line and a column, both as an editor counts them, and
// false where none is. Of several it is the shortest, as a key inside a chain.
func (d *Document) FindOccurrence(line, column int) (Occurrence, bool) {
	var found Occurrence
	length := math.MaxInt
	for _, occurrence := range d.Occurrences {
		// A key is written on one line.
		at := occurrence.Site.Range
		if at.Contains(line, column) && at.EndColumn-at.StartColumn < length {
			found, length = occurrence, at.EndColumn-at.StartColumn
		}
	}

	return found, length < math.MaxInt
}

// ListDefining returns the occurrences that define a definition, in the order written.
func (d *Document) ListDefining() []Occurrence {
	var defining []Occurrence
	for _, occurrence := range d.Occurrences {
		if occurrence.Role == RoleDefines {
			defining = append(defining, occurrence)
		}
	}

	return defining
}

// ListRecordsAt returns the records of the statements around a line and a column, both as an
// editor counts them, the outermost first. It has none where no statement is written there.
func (d *Document) ListRecordsAt(line, column int) []Record {
	var around []Record
	for records := d.Records; ; {
		// The last record that starts at or before the place is the only one that can hold it.
		position := sort.Search(len(records), func(i int) bool {
			at := records[i].Site.Range

			return at.StartLine > line || at.StartLine == line && at.StartColumn > column
		}) - 1
		if position < 0 || !records[position].Site.Range.Contains(line, column) {
			return around
		}

		around = append(around, records[position])
		records = records[position].Records
	}
}

// FindDefinition returns the record of the statement that an occurrence of the document defines,
// and false where the text has none by now. A file that is one definition is defined at its start,
// and its record is the whole file's, which holds the document's records.
func (d *Document) FindDefinition(defining Occurrence) (Record, bool) {
	at := defining.Site.Range
	for _, record := range d.ListRecordsAt(at.StartLine, at.StartColumn) {
		made := record.Reference
		if made != nil && made.Role == RoleDefines && made.Position == defining.Position {
			return record, true
		}
	}

	if d.Tree == nil || at != jomini.ToLineRange(1) {
		return Record{}, false
	}

	whole := jomini.ToRange(d.Text.Text, d.Tree.Lines, jomini.Span{End: len(d.Text.Text)})

	return Record{
		Statement: d.Tree.File(), Reference: &defining, Site: Site{Path: defining.Site.Path, Range: whole},
		Records: d.Records,
	}, true
}

// noHolder is the Holder of an occurrence written in no definition.
const noHolder = -1

// A Finding is one thing a check found.
type Finding struct {
	// Check is the id of the finding's check, a key of the schema's Checks.
	Check    string         `json:"check"`
	Sentence []SentencePart `json:"sentence"`
	Sites    []Site         `json:"sites"`

	// Database and Key are the key it found missing: one that nothing defines, with its database,
	// or one that a block must write, with none. Both are "" for any other.
	Database string `json:"-"`
	Key      string `json:"-"`

	// Edit is the edit that fixes it, where the file alone tells it.
	Edit *jomini.Edit `json:"-"`
}

// A SentencePart is one piece of a finding's sentence.
type SentencePart struct {
	Text string `json:"text"`

	// Style is how the frontend draws a fact apart: code, path, language, mod or count. It is ""
	// for plain words.
	Style string `json:"style,omitempty"`
}

// A Site is one spot in a file.
type Site struct {
	Path  string       `json:"path"`
	Range jomini.Range `json:"range"`
}

// A walk is one walk of a file: what it has found so far, and what it knows of the definition it
// is in.
type walk struct {
	schema   *schema.Schema
	file     files.File
	text     string
	lines    jomini.Lines
	tree     *jomini.Tree
	document *Document

	effects, triggers, modifiers, eventTargets map[string]*schema.Field

	// sharedFields holds the fields any block of triggers may hold, as count, and those any block
	// of effects may, as custom, by what the block holds.
	sharedFields map[string]map[string]*schema.Field

	// widgetFields are the fields of the schema's GUI types.
	widgetFields map[string]*schema.Field

	// scriptValues is the database whose definitions' keys are written where a number stands. The
	// keys its own block holds, every block that works a number out holds too.
	scriptValues *schema.Database

	// required holds the keys a field's block must write, by the field, as far as the walk has
	// asked.
	required map[*schema.Field][]string

	// defined holds the database each statement that defines its key defines in, by the statement,
	// as the schema's ListDefinitions gives them.
	defined map[*jomini.Statement]*schema.Database

	// holder is the position of the occurrence that defines the definition the walk is in, and
	// date the date of the block it is in, the zero date in none.
	holder int32
	date   jomini.GameDate

	// definition is the statement of the definition the walk is in, nil in none, and isOwn whether
	// the statement it is at is written straight in that definition's block.
	definition *jomini.Statement
	isOwn      bool

	// isOptional is whether the reference the walk is at is optional.
	isOptional bool

	// declared is what the dumps declare of the definition the walk is in, and nil where they
	// declare nothing. ownScope is the scope the definition's own line or its database's row gives
	// its script, and the zero scope where neither says.
	declared *schema.Field
	ownScope scope

	// saving holds, by its key, each scope the definition the walk is in has saved so far, and
	// savedScopes every scope a first walk of the definition found it to save. temporaryScopes
	// holds each one saved for the evaluation the walk is in alone. countedScopes holds each scope
	// the definition uses and does not save, as scope:actor, with the scope type counted for it.
	savedScopes, saving, temporaryScopes, countedScopes map[string]scope
}

// Walk returns what one file holds, by its format: a script file's and a GUI file's records, a
// localization file's keys, the rows of a table file that is a database, and the occurrences and
// the findings of each. A file of any other format gives an empty document, but for the finding of
// a file in a localisation folder.
func Walk(gameSchema *schema.Schema, file files.File, text files.Text) *Document {
	w := &walk{
		schema: gameSchema, file: file, text: text.Text, document: &Document{Text: text}, holder: noHolder,
		scriptValues: gameSchema.FindScriptValues(),
		effects:      gameSchema.Databases[schema.Effects].Definitions,
		triggers:     gameSchema.Databases[schema.Triggers].Definitions,
		modifiers:    gameSchema.Databases[schema.Modifiers].Definitions,
		eventTargets: gameSchema.Databases[schema.EventTargets].Definitions,
		sharedFields: map[string]map[string]*schema.Field{
			schema.ValueTriggers: gameSchema.Databases[schema.Triggers].Fields,
			schema.ValueEffects:  gameSchema.Databases[schema.Effects].Fields,
		},
		required: map[*schema.Field][]string{},
	}
	if widgets, ok := gameSchema.Databases[schema.GUITypes]; ok {
		w.widgetFields = widgets.Fields
	}

	switch file.Format {
	case files.FormatLocalization:
		w.lines = jomini.NewLines(text.Text)
		w.walkLocalizations(text.Encoding)
	case files.FormatText:
		w.lines = jomini.NewLines(text.Text)
		w.findMisspelledFolder()
	case files.FormatTable:
		w.lines = jomini.NewLines(text.Text)
		w.walkTableRows()
	case files.FormatScript, files.FormatGUI:
		w.tree = jomini.Parse(text.Text)
		w.document.Tree, w.lines = w.tree, w.tree.Lines
		w.document.categories = make([]statementCategories, w.tree.Len())
		w.defined = maps.Collect(gameSchema.ListDefinitions(w.tree, file.PathBelowStage()))
		w.findParseErrors(w.tree.Errors)
	}

	switch file.Format {
	case files.FormatScript:
		w.walkDefinitions()
	case files.FormatGUI:
		w.defineFile()
		w.document.Records = w.walkWidgets(w.tree.File())
	}

	return w.document
}

// walkStatement returns the record of one statement written in a block, with the records of the
// statements its own block holds. A statement that defines its key is walked as a definition of
// its database, whatever block it is written in.
func (w *walk) walkStatement(statement *jomini.Statement, in block) Record {
	if database, ok := w.defined[statement]; ok {
		return w.walkDefinition(statement, database)
	}

	field, inside := w.lookupKey(statement, in)

	return w.makeRecord(statement, field, in, inside)
}

// makeRecord returns the record of a statement whose key takes the given field, with the records
// of the statements its block holds. in is the block it is written in, and inside the block its
// own braces open. The block of the file is all of it. What is written in a block whose key is a
// date has that date.
func (w *walk) makeRecord(statement *jomini.Statement, field *schema.Field, in, inside block) Record {
	w.isOwn = w.holder != noHolder && statement.Parent() == w.definition
	record := Record{
		Statement: statement, Key: statement.Key(), Field: field, Tag: statement.Tag(), Value: statement.Value(),
		Site: w.makeSite(statement.Span),
	}
	database, fieldKey := w.findKeyDatabase(statement, field, in)
	if database != "" {
		w.isOptional = in.hasUnknownKeys || in.shape == schema.ValueNumber
		reference := w.makeReference(database, cmp.Or(statement.KeySpan, statement.UnquotedValueSpan()), fieldKey)
		if field == nil {
			reference.Parameters = w.listKeys(statement)
		}

		record.Reference = w.addOccurrence(reference)
	}

	// A key that no field takes, and that names a definition with no field to give it to, is a
	// scripted effect or trigger written in a block of them.
	isCall := field == nil && database != "" && fieldKey == ""
	w.document.categories[statement.Position].key = w.categorizeKey(statement, field, in, isCall)
	w.isOptional = statement.Operator() == "?="
	record.Reference = cmp.Or(w.addChainReferences(statement.KeyClass, statement.KeySpan), record.Reference)
	w.isOptional = record.Key == "exists"
	if !statement.IsBlock() && !statement.IsFile() {
		valueSpan := statement.UnquotedValueSpan()
		record.Reference = cmp.Or(w.addChainReferences(statement.ValueClass, valueSpan), record.Reference)
		category := w.categorizeChain(statement.ValueClass, valueSpan)
		if field != nil {
			reference, decided := w.walkValue(statement, field, in)
			record.Reference, category = cmp.Or(reference, record.Reference), cmp.Or(decided, category)
		}

		w.document.categories[statement.Position].value = category
		record.Scope, record.UnknownCause = in.scope.scopeType, w.findCause(record, in)

		return record
	}

	isStart := !in.inScript && inside.holdsScript()
	if isStart {
		inside = w.startScript(statement, inside)
	}

	record.Scope, record.Shape, record.UnknownCause =
		inside.scope.scopeType, inside.shape, w.findCause(record, inside)
	date := w.date
	if statement.KeyClass == jomini.TokenDate {
		w.date, _ = jomini.ParseGameDate(record.Key)
	}

	for child := range statement.Children() {
		record.Records = append(record.Records, w.walkStatement(child, inside))
	}

	w.date = date

	// An evaluation ends with the outermost block that holds script.
	if isStart {
		clear(w.temporaryScopes)
	}

	if field != nil && inside.field == field {
		w.findMissingKeys(statement, field)
	}

	return record
}

// addOccurrence adds an occurrence to the document's, and returns it with its position.
func (w *walk) addOccurrence(occurrence Occurrence) *Occurrence {
	occurrence.Position = int32(len(w.document.Occurrences))
	w.document.Occurrences = append(w.document.Occurrences, occurrence)

	return &occurrence
}

// findParseErrors adds a finding for each parse error that a check is found by.
func (w *walk) findParseErrors(parseErrors []jomini.ParseError) {
	for _, parseError := range parseErrors {
		for id, check := range w.schema.Checks {
			if fact, ok := check.ParseErrors[string(parseError.ID)]; ok {
				w.find(id, parseError.Span, fact)
			}
		}
	}
}

// find adds a finding of the check of an id at a span of the file, and returns it. The facts fill
// the check's sentence in the order given. An id the schema has no check of finds nothing.
func (w *walk) find(id string, span jomini.Span, facts ...string) *Finding {
	check, ok := w.schema.Checks[id]
	if !ok {
		return &Finding{}
	}

	w.document.Findings = append(w.document.Findings, Finding{
		Check: id, Sentence: FillSentence(check.Sentence, facts...), Sites: []Site{w.makeSite(span)},
	})

	return &w.document.Findings[len(w.document.Findings)-1]
}

// factPlace is where a fact stands in a check's sentence: the style the frontend draws it in, in
// braces.
var factPlace = regexp.MustCompile(`\{(\w*)\}`)

// FillSentence returns a sentence of the schema in parts, with each fact where the sentence has its
// place, in the order given. A place with no fact left is empty.
func FillSentence(sentence string, facts ...string) []SentencePart {
	var parts []SentencePart
	last := 0
	for position, place := range factPlace.FindAllStringSubmatchIndex(sentence, -1) {
		if place[0] > last {
			parts = append(parts, SentencePart{Text: sentence[last:place[0]]})
		}

		fact := SentencePart{Style: sentence[place[2]:place[3]]}
		if position < len(facts) {
			// A fact as given keeps its file's whole text in memory for as long as the finding is.
			fact.Text = strings.Clone(facts[position])
		}

		parts, last = append(parts, fact), place[1]
	}

	if last < len(sentence) {
		parts = append(parts, SentencePart{Text: sentence[last:]})
	}

	return parts
}

// JoinSentence returns a sentence's parts as one text.
func JoinSentence(sentence []SentencePart) string {
	var joined strings.Builder
	for _, sentencePart := range sentence {
		joined.WriteString(sentencePart.Text)
	}

	return joined.String()
}

func (w *walk) makeSite(span jomini.Span) Site {
	return Site{Path: w.file.Path, Range: jomini.ToRange(w.text, w.lines, span)}
}
