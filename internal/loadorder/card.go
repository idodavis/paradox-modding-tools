package loadorder

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/schema"
	"paradox-modding-tools/internal/texture"
)

// A HoverCard is what PMT says of one word of a file, beside what the definition it names says of
// itself. Its words are the game's own, and where PMT words a thing, a row of the facts'.
type HoverCard struct {
	// Label is what the word is, as trait, effect or keyword, and Category what an editor colors it
	// as, none where it colors it as nothing.
	Label    string            `json:"label"`
	Category document.Category `json:"category"`

	// Sentence is what the game's documentation says of the word, and Short the hover card in one
	// line, for the tip.
	Sentence string `json:"sentence,omitempty"`
	Short    string `json:"short,omitempty"`

	// Comment is the comment lines above the word's definition, without their number signs.
	Comment string `json:"comment,omitempty"`

	// UnknownCause says why PMT does not know the scope the word is written in, or what it takes,
	// and is "" where it knows both.
	UnknownCause string `json:"unknownCause,omitempty"`

	// Facts are the facts of the word, in the order the schema's HoverCardFacts lists them, each
	// with its words as its sentence.
	Facts []schema.Label `json:"facts,omitempty"`

	// Source is the source that says what the word takes, as schema.SourceVanilla where only the
	// game's own files show it.
	Source string `json:"source,omitempty"`

	// Color is the color the word's block writes, and Image the path on disk of the image the word
	// names.
	Color *jomini.Color `json:"color,omitempty"`
	Image string        `json:"image,omitempty"`

	// Taken are the records a widget of a GUI file takes from its type and its templates, and
	// Replaced those of a line's key that the line stands over, in the order the game applies
	// them. Each is without what its block holds.
	Taken    []document.Record `json:"taken,omitempty"`
	Replaced []document.Record `json:"replaced,omitempty"`
}

// The keys of the labels a hover card and a completion give, whose words pmt.yaml's
// hover_card_words holds.
const (
	LabelKeyword         = "keyword"
	LabelKey             = "key"
	LabelParameter       = "parameter"
	LabelConstant        = "constant"
	LabelDataFunction    = "data-function"
	LabelDescriptorKey   = "descriptor-key"
	LabelLocalizationKey = "localization-key"
	LabelImage           = "image"
)

// A Caret is what stands at one position of a file.
type Caret struct {
	// Word is the word there as it is written, and Range where it stands. A prefix and the name
	// after its colon are one word, the name. Word is "" where no word stands there.
	Word  string       `json:"word"`
	Range jomini.Range `json:"range"`

	// HoverCard is what PMT says of the word, and nil where it has nothing to say.
	HoverCard *HoverCard `json:"hoverCard,omitempty"`

	// Definition is the definition the word names, its copies with the one the game uses first,
	// and nil for a word that names none.
	Definition *Definition `json:"definition,omitempty"`

	// CanRename is whether Rename can give the definition another key: every copy of it is in a
	// mod of the user's own.
	CanRename bool `json:"canRename"`

	// Override is the definition around the position that Override copies into a mod, and nil
	// where the file is of a mod of the user's own or no such definition is around.
	Override *document.Occurrence `json:"override,omitempty"`

	// Keys are the keys of the blocks around the position, the outermost first.
	Keys []string `json:"keys"`
}

// A writtenToken is the key or the value of a statement that a position is at.
type writtenToken struct {
	statement int32

	// span is where it stands, without the quotes of a value, and empty where the position is at
	// neither.
	span       jomini.Span
	isKey      bool
	tokenClass jomini.TokenClass
}

// DescribeCaret returns what stands at a line and a column of a file, both as an editor counts
// them, in the file's text as it is typed: the word there, PMT's hover card of it, the definition
// it names and the keys around it. describeDate words a date the word is, in the calendar of the
// file's mod.
//
// The word is found one way for every reader. It is the shortest key of a definition written
// there, and on a prefix the name after its colon, as bob anywhere on character:bob. Else it is
// the step of a chain or of a data call there, and else the key or the value of the statement
// there.
func (l *LoadOrder) DescribeCaret(path string, line, column int, describeDate func(jomini.GameDate) string) Caret {
	walked := l.FindDocument(path)
	text, lines := walked.Text.Text, walked.SplitLines()
	offset := jomini.ToOffset(text, lines, line, column)
	around := walked.ListRecordsAt(line, column)
	written := findWritten(walked.Tree, around, offset)
	caret := Caret{Keys: listKeysAround(around)}
	if overridable, ok := l.FindOverridable(path, offset); ok {
		caret.Override = &overridable
	}

	hoverCard := &HoverCard{Category: walked.FindCategory(line, column)}

	var word jomini.Span
	named, isNamed := findNamed(walked, written, line, column, offset)
	switch {
	case isNamed:
		word = jomini.ToSpan(text, lines, named.Site.Range)
		caret.Definition = l.FillNamed(hoverCard, named)
	case l.findFormat(path) == files.FormatDescriptor:
		word = fillDescriptorKey(l.Schema, hoverCard, text, offset)
	case walked.Tree == nil:
		word = fillLocalization(l.Schema, hoverCard, text, lines.Span(line-1), offset)
	case !written.span.IsEmpty():
		word = l.fillWritten(hoverCard, path, around, written, offset, describeDate)
	}

	if word.IsEmpty() {
		return caret
	}

	hoverCard.Sentence = TrimExamples(hoverCard.Sentence)
	caret.Word, caret.Range = text[word.Start:word.End], jomini.ToRange(text, lines, word)
	caret.CanRename = caret.Definition != nil && l.CanRename(*caret.Definition)
	if hoverCard.Label != "" || len(hoverCard.Facts) > 0 || hoverCard.Color != nil {
		hoverCard.Short = DescribeShortly(hoverCard, caret.Definition)
		caret.HoverCard = hoverCard
	}

	return caret
}

// FillNamed fills the hover card of a word that names a definition, and returns the definition,
// nil where nothing defines it. A path of an image is said as the image. A definition is called by
// its database, with what the dumps say of its key, what a call of it returns and the parameters it
// is given, and the comment and the color of the copy the game uses first.
func (l *LoadOrder) FillNamed(hoverCard *HoverCard, named document.Occurrence) *Definition {
	gameSchema := l.Schema
	if named.Database == schema.ValueFile {
		l.fillImage(hoverCard, named.Key)

		return nil
	}

	hoverCard.Label = gameSchema.HoverCardWords[LabelLocalizationKey]
	if asked, ok := gameSchema.Databases[named.Database]; ok {
		hoverCard.Label = asked.SingularLabel
	}

	definition, ok := l.Lookup(named.Database, named.Key, named.Site.Path)
	if !ok {
		return nil
	}

	if definition.Field != nil {
		FillField(gameSchema, hoverCard, definition.Field, true)
	}

	// The key of such a definition is itself a trigger, or stands where a number does.
	if defining, ok := gameSchema.Databases[definition.Database]; ok {
		hoverCard.Label = defining.SingularLabel
		switch {
		case slices.Contains(defining.Triggers, schema.KeyPlace):
			addFact(gameSchema, hoverCard, document.FactReturns, gameSchema.ValueLabels[schema.ValueBoolean])
		case slices.Contains(defining.Numbers, schema.KeyPlace):
			addFact(gameSchema, hoverCard, document.FactReturns, gameSchema.ValueLabels[schema.ValueNumber])
		}
	}

	if len(definition.Copies) == 0 {
		return &definition
	}

	first := definition.Copies[0]
	addFact(gameSchema, hoverCard, document.FactTakes, ListParameters(first)...)
	if tree := l.FindDocument(first.Site.Path).Tree; tree != nil {
		at := first.Site.Range
		statement := tree.LocateStatement(jomini.ToOffset(tree.Text, tree.Lines, at.StartLine, at.StartColumn))
		hoverCard.Comment, _ = tree.FindComment(statement)
		if color, ok := tree.ToColor(statement); ok {
			hoverCard.Color = &color
		}
	}

	return &definition
}

// fillWritten fills the hover card of the key or the value of a statement of script that an offset
// is at, given the records of the statements around it, the outermost first. It returns where its
// word stands: the step of a chain or of a data call there, an empty span where none is, and else
// the key or the value whole.
func (l *LoadOrder) fillWritten(
	hoverCard *HoverCard, path string, around []document.Record, written writtenToken, offset int,
	describeDate func(jomini.GameDate) string,
) jomini.Span {
	gameSchema, tree := l.Schema, l.FindDocument(path).Tree
	record := around[len(around)-1]

	switch {
	case written.tokenClass == jomini.TokenChain:
		return fillStep(gameSchema, hoverCard, tree, record, written, offset)
	case written.tokenClass == jomini.TokenDataCall:
		dataCall, ok := tree.ParseBracketed(written.span)
		if !ok {
			return jomini.Span{}
		}

		return fillDataCall(gameSchema, hoverCard, dataCall, offset)
	case written.isKey:
		fillKey(gameSchema, hoverCard, tree, around, written.statement)
		if l.findFormat(path) == files.FormatGUI {
			l.fillWidget(hoverCard, around)
		}

		// A history entry's key is its date.
		date, ok := jomini.ParseGameDate(tree.Text[written.span.Start:written.span.End])
		if ok && date.IsValid() && written.tokenClass == jomini.TokenDate {
			addFact(gameSchema, hoverCard, document.FactDate, describeDate(date))
		}
	default:
		fillValue(gameSchema, hoverCard, tree, record, written.statement)
		if date, ok := FindDate(record); ok {
			addFact(gameSchema, hoverCard, document.FactDate, describeDate(date))
		}
	}

	return written.span
}

// findFormat returns the format of the file at a path, and none for a file in no root.
func (l *LoadOrder) findFormat(path string) files.Format {
	position, ok := l.Mounts.FindFile(path)
	if !ok {
		return ""
	}

	return l.Mounts.Files[position].Format
}

// fillImage fills the hover card of the path of an image the game reads, with what the image's
// header says of it, as 256×256 dds, BC7_UNORM. A path of no image says nothing.
func (l *LoadOrder) fillImage(hoverCard *HoverCard, scriptPath string) {
	imagePath, ok := l.FindTexture(scriptPath)
	if !ok {
		return
	}

	header, err := texture.ReadHeader(imagePath)
	if err != nil {
		return
	}

	gameSchema := l.Schema
	hoverCard.Label, hoverCard.Image = gameSchema.HoverCardWords[LabelImage], imagePath
	size := fmt.Sprintf("%d×%d %s", header.Width, header.Height, header.Format)
	addFact(gameSchema, hoverCard, document.FactImage, size, header.PixelFormat)
	if header.Mipmaps > 1 {
		addFact(gameSchema, hoverCard, document.FactMipLevels, strconv.Itoa(header.Mipmaps))
	}
}

// fillWidget adds to the hover card of a key of a GUI file what the game reads from elsewhere,
// given the records of the statements around the key, the outermost first. For a widget it is
// what the widget takes from its type and its templates, less each plain value a later line stands
// over. For a line of a widget with a plain value it is the plain records of the line's key that
// the line stands over. A block stands over none: a widget holds many of one key.
func (l *LoadOrder) fillWidget(hoverCard *HoverCard, around []document.Record) {
	record := around[len(around)-1]
	isPlain := func(written document.Record) bool { return written.Value != "" || written.Tag != "" }
	strip := func(written document.Record) document.Record {
		return document.Record{
			Key: written.Key, Keyword: written.Keyword, Tag: written.Tag, Value: written.Value, Site: written.Site,
		}
	}

	applied := l.ListApplied(record)
	for position, taken := range applied {
		at := taken.Site.Range
		isOwn := taken.Site.Path == record.Site.Path && record.Site.Range.Contains(at.StartLine, at.StartColumn)
		isReplaced := isPlain(taken) && slices.ContainsFunc(applied[position+1:], func(later document.Record) bool {
			return later.Key == taken.Key
		})
		if !isOwn && !isReplaced {
			hoverCard.Taken = append(hoverCard.Taken, strip(taken))
		}
	}

	if len(around) < 2 || !isPlain(record) {
		return
	}

	for _, other := range l.ListApplied(around[len(around)-2]) {
		if other.Site == record.Site {
			return
		}

		if other.Key == record.Key && isPlain(other) {
			hoverCard.Replaced = append(hoverCard.Replaced, strip(other))
		}
	}
}

// FillField gives a hover card the game's sentence of a key and, in place of the facts it has,
// the facts the schema gives of the key written with a block or with a plain value.
func FillField(gameSchema *schema.Schema, hoverCard *HoverCard, field *schema.Field, isBlock bool) {
	hoverCard.Sentence, hoverCard.Source = field.Description, field.Source
	hoverCard.Facts = document.ListFieldFacts(gameSchema, field, isBlock)
}

// FillDataFunction fills the hover card of a data function, with the data type it returns.
func FillDataFunction(gameSchema *schema.Schema, hoverCard *HoverCard, function *schema.Field) {
	hoverCard.Label = gameSchema.HoverCardWords[LabelDataFunction]
	hoverCard.Sentence, hoverCard.Source = function.Description, function.Source
	addFact(gameSchema, hoverCard, document.FactReturns, function.OutputScopes...)
}

// TrimExamples returns the sentence of a definition of the dumps, which writes its examples under
// it: a hover card and a completion show none.
func TrimExamples(sentence string) string {
	first, _, _ := strings.Cut(sentence, "\n")

	return first
}

// DescribeShortly returns a hover card in one line: the first sentence of what the game's
// documentation says of the word, else what a player reads of the definition it names, and else
// that of the comment above it. The tip shows it with the fact of what the word acts on.
func DescribeShortly(hoverCard *HoverCard, definition *Definition) string {
	short := hoverCard.Sentence
	if short == "" && definition != nil {
		short = cmp.Or(definition.Title, definition.Description)
	}
	if short == "" {
		short = strings.ReplaceAll(hoverCard.Comment, "\n", " ")
	}

	if first, _, ok := strings.Cut(short, ". "); ok {
		return first + "."
	}

	return short
}

// ListParameters returns the parameters the block of a definition's copy uses, each without its
// default.
func ListParameters(defining Copy) []string {
	parameters := make([]string, len(defining.Parameters))
	for position, parameter := range defining.Parameters {
		parameters[position], _, _ = strings.Cut(parameter, document.DefaultSeparator)
	}

	return parameters
}

// FindDate returns the date a record's plain value writes where its key takes one, and false for
// any other value and for a date no calendar has.
func FindDate(record document.Record) (jomini.GameDate, bool) {
	date, ok := jomini.ParseGameDate(record.Value)

	return date, ok && date.IsValid() && record.Field != nil && record.Field.Value == schema.ValueDate
}

// findWritten returns the key or the value that an offset is at in the innermost of the statements
// around it, whose records are given the outermost first. Its end counts, so a caret just after a
// word is at the word.
func findWritten(tree *jomini.Tree, around []document.Record, offset int) writtenToken {
	if tree == nil || len(around) == 0 {
		return writtenToken{}
	}

	statement, ok := tree.LookupStatementAt(around[len(around)-1].Site.Range)
	if !ok {
		return writtenToken{}
	}

	current := tree.Statements[statement]
	value := tree.UnquotedSpan(current.Value)
	switch {
	case isAt(current.Key, offset):
		return writtenToken{statement: statement, span: current.Key, isKey: true, tokenClass: current.KeyClass}
	case isAt(value, offset):
		return writtenToken{statement: statement, span: value, tokenClass: current.ValueClass}
	}

	return writtenToken{statement: statement}
}

// listKeysAround returns the keys of the blocks among the statements around a position, whose
// records are given the outermost first.
func listKeysAround(around []document.Record) []string {
	var keys []string
	for _, record := range around {
		if record.Key != "" && record.Value == "" {
			keys = append(keys, record.Key)
		}
	}

	return keys
}

// findNamed returns the occurrence a position is at: the shortest written there, and on the prefix
// of a chain's step the one of the name after its colon.
func findNamed(walked *document.Document, written writtenToken, line, column, offset int) (document.Occurrence, bool) {
	if occurrence, ok := walked.FindOccurrence(line, column); ok {
		return occurrence, true
	}

	if written.tokenClass != jomini.TokenChain || written.span.IsEmpty() {
		return document.Occurrence{}, false
	}

	step, _ := findStep(walked.Tree.Text, written.span, offset)
	if step.Prefix.IsEmpty() {
		return document.Occurrence{}, false
	}

	name := jomini.ToRange(walked.Tree.Text, walked.Tree.Lines, step.Key)

	return walked.FindOccurrence(name.StartLine, name.StartColumn)
}

// fillDescriptorKey fills the hover card of the key of a mod's descriptor that an offset of its
// text is at, and returns where the key stands, an empty span where the word there is no such key.
func fillDescriptorKey(gameSchema *schema.Schema, hoverCard *HoverCard, text string, offset int) jomini.Span {
	game, ok := install.LookupGame(gameSchema.Game)
	if !ok {
		return jomini.Span{}
	}

	isKeyLetter := func(letter byte) bool { return letter == '_' || letter >= 'a' && letter <= 'z' }
	word := jomini.Span{Start: min(offset, len(text)), End: min(offset, len(text))}
	for word.Start > 0 && isKeyLetter(text[word.Start-1]) {
		word.Start--
	}

	for word.End < len(text) && isKeyLetter(text[word.End]) {
		word.End++
	}

	sentence, ok := game.DescriptorKeys[text[word.Start:word.End]]
	if !ok {
		return jomini.Span{}
	}

	hoverCard.Label, hoverCard.Sentence = gameSchema.HoverCardWords[LabelDescriptorKey], sentence

	return word
}

// fillLocalization fills the hover card of the data function that an offset is at in a line of a
// localization file, and returns where it stands, an empty span where none is there. The line's key
// and the keys its text names are occurrences, which FillNamed says.
func fillLocalization(gameSchema *schema.Schema, hoverCard *HoverCard, text string, line jomini.Span, offset int) jomini.Span {
	localization, _ := loc.ParseLocalization(text[line.Start:line.End], line.Start)
	for _, segment := range localization.Segments {
		if segment.DataCall != nil && isAt(segment.Span, offset) {
			return fillDataCall(gameSchema, hoverCard, *segment.DataCall, offset)
		}
	}

	return jomini.Span{}
}

// fillStep fills the hover card of the step of a chain that an offset is at, where it is an event
// target, and returns where the step stands, given the record of the chain's statement. Only the
// last step of a key with a plain value takes that value: any other leads on. The last step of a
// key says the scope the chain acts on.
func fillStep(
	gameSchema *schema.Schema, hoverCard *HoverCard, tree *jomini.Tree, record document.Record, written writtenToken,
	offset int,
) jomini.Span {
	step, isLast := findStep(tree.Text, written.span, offset)
	eventTargets := gameSchema.Databases[schema.EventTargets]
	if target := eventTargets.Definitions[document.ToStepKey(tree.Text, step)]; target != nil {
		hoverCard.Label = eventTargets.SingularLabel
		isBlock := !isLast || !written.isKey || tree.Statements[written.statement].IsBlock()
		FillField(gameSchema, hoverCard, target, isBlock)
	}

	if isLast && written.isKey {
		addFact(gameSchema, hoverCard, document.FactActsOn, record.Scope)
	}

	return step.Span
}

// findStep returns the step of a chain that an offset is at, and whether it is the chain's last.
func findStep(text string, chain jomini.Span, offset int) (step jomini.ChainStep, isLast bool) {
	steps := jomini.SplitChain(text[chain.Start:chain.End], chain.Start)
	for position, step := range steps {
		if isAt(step.Span, offset) {
			return step, position == len(steps)-1
		}
	}

	return steps[len(steps)-1], true
}

// fillDataCall fills the hover card of the data function that an offset is at in a data call,
// with the data type it returns, and returns where it stands. The span is empty where no step is
// there or the data type it is called on is not known. A data call among a step's arguments comes
// before the step, so the innermost step is the one said.
func fillDataCall(gameSchema *schema.Schema, hoverCard *HoverCard, dataCall jomini.DataCall, offset int) jomini.Span {
	for dataType, step := range gameSchema.ListDataCallSteps(dataCall) {
		function := dataType.Fields[step.Text]
		if function == nil || !isAt(step.Span, offset) {
			continue
		}

		FillDataFunction(gameSchema, hoverCard, function)

		return step.Span
	}

	return jomini.Span{}
}

// fillKey fills the hover card of a statement's key that names no definition, given the records
// of the statements around it, the outermost first: a keyword, an effect, a trigger or an event
// target of the dumps, a parameter given to a scripted definition, or a key of its block. It says
// what the schema says of the key, the scope it acts on or why that is not known, the share of a
// choice written by its weight in a listed effect's block, and the color of its block.
func fillKey(
	gameSchema *schema.Schema, hoverCard *HoverCard, tree *jomini.Tree, around []document.Record, statement int32,
) {
	record, current := around[len(around)-1], tree.Statements[statement]
	words := gameSchema.HoverCardWords
	switch hoverCard.Category {
	case document.CategoryKeyword:
		hoverCard.Label = words[LabelKeyword]
	case document.CategoryParameter:
		hoverCard.Label = words[LabelParameter]
	}

	if record.Field != nil {
		if list, ok := gameSchema.FindList(record.Field); ok && hoverCard.Label == "" {
			hoverCard.Label = list.SingularLabel
		}

		FillField(gameSchema, hoverCard, record.Field, current.IsBlock())
	}

	hoverCard.Label = cmp.Or(hoverCard.Label, words[LabelKey])
	hoverCard.UnknownCause = gameSchema.UnknownCauses[record.UnknownCause]
	addFact(gameSchema, hoverCard, document.FactActsOn, record.Scope)
	if color, ok := tree.ToColor(statement); ok {
		hoverCard.Color = &color
	}

	if len(around) < 2 {
		return
	}

	holder := around[len(around)-2]
	if holder.Reference != nil && slices.Contains(holder.Reference.Parameters, record.Key) {
		hoverCard.Label = words[LabelParameter]
		addFact(gameSchema, hoverCard, document.FactGivenTo, holder.Key)
	}

	if holder.Field == nil || !current.IsBlock() || current.KeyClass != jomini.TokenNumber {
		return
	}

	if _, isListed := gameSchema.FindList(holder.Field); isListed {
		addFact(gameSchema, hoverCard, document.FactWeight, findWeight(tree, statement))
	}
}

// findWeight returns the share a statement has among the statements of its block whose keys are
// numbers, in percent, as 25 for 10 beside 30, and "" where it rounds to none.
func findWeight(tree *jomini.Tree, statement int32) string {
	own, sum := 0.0, 0.0
	for sibling := range tree.Children(tree.Statements[statement].Parent) {
		number, ok := tree.ResolveNumber(tree.Statements[sibling].Key)
		if !ok {
			continue
		}

		sum += number
		if sibling == statement {
			own = number
		}
	}

	if sum == 0 || math.Round(own*100/sum) == 0 {
		return ""
	}

	return strconv.FormatFloat(math.Round(own*100/sum), 'f', 0, 64)
}

// fillValue fills the hover card of a statement's plain value that names no definition, given the
// statement's record: a parameter, a constant with its number, one of the words its key takes,
// which is called by that key, or an event target.
func fillValue(
	gameSchema *schema.Schema, hoverCard *HoverCard, tree *jomini.Tree, record document.Record, statement int32,
) {
	words := gameSchema.HoverCardWords
	switch hoverCard.Category {
	case document.CategoryParameter:
		hoverCard.Label = words[LabelParameter]
	case document.CategoryConstant:
		hoverCard.Label = words[LabelConstant]
		if number, ok := tree.ResolveNumber(tree.Statements[statement].Value); ok {
			addFact(gameSchema, hoverCard, document.FactNumber, strconv.FormatFloat(number, 'f', -1, 64))
		}
	case document.CategoryChoice:
		hoverCard.Label = record.Key
		hoverCard.Sentence, hoverCard.Source = record.Field.Description, record.Field.Source
		addFact(gameSchema, hoverCard, document.FactTakes, document.DescribeTaken(gameSchema, record.Field))
	case document.CategoryEventTarget:
		eventTargets := gameSchema.Databases[schema.EventTargets]
		if target := eventTargets.Definitions[strings.ToLower(record.Value)]; target != nil {
			hoverCard.Label = eventTargets.SingularLabel
			FillField(gameSchema, hoverCard, target, true)
		}
	}
}

// addFact gives a hover card the fact of a key, as document.AddFact words it.
func addFact(gameSchema *schema.Schema, hoverCard *HoverCard, factKey string, words ...string) {
	hoverCard.Facts = document.AddFact(gameSchema, hoverCard.Facts, factKey, words...)
}

// isAt reports whether an offset is in a span or at its end.
func isAt(span jomini.Span, offset int) bool {
	return !span.IsEmpty() && span.Start <= offset && offset <= span.End
}
