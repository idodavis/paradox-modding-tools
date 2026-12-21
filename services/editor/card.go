package editor

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loadorder"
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

// The ids of what a hover card calls a word, which pmt.yaml's hover_card_words holds the words of.
const (
	wordKeyword         = "keyword"
	wordKey             = "key"
	wordParameter       = "parameter"
	wordConstant        = "constant"
	wordDataFunction    = "data-function"
	wordDescriptorKey   = "descriptor-key"
	wordLocalizationKey = "localization-key"
	wordImage           = "image"
)

// The keys of a hover card's facts, which pmt.yaml's hover_card_facts lists.
const (
	factGivenTo   = "given-to"
	factNeeded    = "needed"
	factScopes    = "scopes"
	factTakes     = "takes"
	factReturns   = "returns"
	factLeadsTo   = "leads-to"
	factBlock     = "block"
	factDate      = "date"
	factNumber    = "number"
	factWeight    = "weight"
	factImage     = "image"
	factMipLevels = "mip-levels"
	factActsOn    = "acts-on"
)

// describeNamed fills the hover card of a word that names a definition, and returns the
// definition, nil where nothing defines it. A path of an image is said as the image. A definition
// is called by its database, with what the dumps say of its key, what a call of it returns and the
// parameters it is given, and the comment and the color of the copy the game uses first.
func describeNamed(loadOrder *loadorder.LoadOrder, hoverCard *HoverCard, named document.Occurrence) *loadorder.Definition {
	gameSchema := loadOrder.Schema
	if named.Database == schema.ValueFile {
		describeImage(loadOrder, hoverCard, named.Key)

		return nil
	}

	hoverCard.Label = gameSchema.HoverCardWords[wordLocalizationKey]
	if asked, ok := gameSchema.Databases[named.Database]; ok {
		hoverCard.Label = asked.SingularLabel
	}

	definition, ok := loadOrder.Lookup(named.Database, named.Key, named.Site.Path)
	if !ok {
		return nil
	}

	if definition.Field != nil {
		describeField(gameSchema, hoverCard, definition.Field, true)
	}

	// The key of such a definition is itself a trigger, or stands where a number does.
	if defining, ok := gameSchema.Databases[definition.Database]; ok {
		hoverCard.Label = defining.SingularLabel
		switch {
		case slices.Contains(defining.Triggers, schema.KeyPlace):
			addFact(gameSchema, hoverCard, factReturns, gameSchema.ValueLabels[schema.ValueBoolean])
		case slices.Contains(defining.Numbers, schema.KeyPlace):
			addFact(gameSchema, hoverCard, factReturns, gameSchema.ValueLabels[schema.ValueNumber])
		}
	}

	if len(definition.Copies) == 0 {
		return &definition
	}

	first := definition.Copies[0]
	addFact(gameSchema, hoverCard, factTakes, listParameters(first)...)
	if tree := loadOrder.FindDocument(first.Site.Path).Tree; tree != nil {
		at := first.Site.Range
		statement := tree.LocateStatement(jomini.ToOffset(tree.Text, tree.Lines, at.StartLine, at.StartColumn))
		comment, _ := tree.FindComment(statement)
		lines := strings.Split(comment, "\n")
		for position, line := range lines {
			lines[position] = strings.TrimSpace(strings.TrimLeft(line, "#"))
		}

		hoverCard.Comment = strings.Join(lines, "\n")
		if color, ok := tree.ToColor(statement); ok {
			hoverCard.Color = &color
		}
	}

	return &definition
}

// describeImage fills the hover card of the path of an image the game reads, with what the
// image's header says of it, as 256×256 dds, BC7_UNORM. A path of no image says nothing.
func describeImage(loadOrder *loadorder.LoadOrder, hoverCard *HoverCard, scriptPath string) {
	imagePath, ok := loadOrder.FindTexture(scriptPath)
	if !ok {
		return
	}

	header, err := texture.ReadHeader(imagePath)
	if err != nil {
		return
	}

	gameSchema := loadOrder.Schema
	hoverCard.Label, hoverCard.Image = gameSchema.HoverCardWords[wordImage], imagePath
	size := fmt.Sprintf("%d×%d %s", header.Width, header.Height, header.Format)
	addFact(gameSchema, hoverCard, factImage, size, header.PixelFormat)
	if header.Mipmaps > 1 {
		addFact(gameSchema, hoverCard, factMipLevels, strconv.Itoa(header.Mipmaps))
	}
}

// describeDescriptorKey fills the hover card of the key of a mod's descriptor that an offset of
// its text is at, and returns where the key stands, an empty span where the word there is no such
// key.
func describeDescriptorKey(gameSchema *schema.Schema, hoverCard *HoverCard, text string, offset int) jomini.Span {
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

	hoverCard.Label, hoverCard.Sentence = gameSchema.HoverCardWords[wordDescriptorKey], sentence

	return word
}

// describeLocalization fills the hover card of the data function that an offset is at in a line
// of a localization file, and returns where it stands, an empty span where none is there. The
// line's key and the keys its text names are occurrences, which describeNamed says.
func describeLocalization(gameSchema *schema.Schema, hoverCard *HoverCard, text string, line jomini.Span, offset int) jomini.Span {
	localization, _ := loc.ParseLocalization(text[line.Start:line.End], line.Start)
	for _, segment := range localization.Segments {
		if segment.DataCall != nil && isAt(segment.Span, offset) {
			return describeDataCall(gameSchema, hoverCard, *segment.DataCall, offset)
		}
	}

	return jomini.Span{}
}

// describeDataCall fills the hover card of the data function that an offset is at in a data call,
// with the data type it returns, and returns where it stands. The span is empty where no step is
// there or the data type it is called on is not known. A data call among a step's arguments comes
// before the step, so the innermost step is the one said.
func describeDataCall(gameSchema *schema.Schema, hoverCard *HoverCard, dataCall jomini.DataCall, offset int) jomini.Span {
	for dataType, step := range gameSchema.ListDataCallSteps(dataCall) {
		function := dataType.Fields[step.Text]
		if function == nil || !isAt(step.Span, offset) {
			continue
		}

		hoverCard.Label = gameSchema.HoverCardWords[wordDataFunction]
		hoverCard.Sentence, hoverCard.Source = function.Description, function.Source
		addFact(gameSchema, hoverCard, factReturns, function.OutputScopes...)

		return step.Span
	}

	return jomini.Span{}
}

// describeStep fills the hover card of the step of a chain that an offset is at, where it is an
// event target, and returns where the step stands, given the record of the chain's statement. Only
// the last step of a key with a plain value takes that value: any other leads on. The last step of
// a key says the scope the chain acts on.
func describeStep(
	gameSchema *schema.Schema, hoverCard *HoverCard, tree *jomini.Tree, record document.Record, written writtenWord,
	offset int,
) jomini.Span {
	step, isLast := findStep(tree.Text, written.span, offset)
	eventTargets := gameSchema.Databases[schema.EventTargets]
	if target := eventTargets.Definitions[document.ToStepKey(tree.Text, step)]; target != nil {
		hoverCard.Label = eventTargets.SingularLabel
		isBlock := !isLast || !written.isKey || tree.Statements[written.statement].IsBlock()
		describeField(gameSchema, hoverCard, target, isBlock)
	}

	if isLast && written.isKey {
		addFact(gameSchema, hoverCard, factActsOn, record.Scope)
	}

	return step.Span
}

// describeKey fills the hover card of a statement's key that names no definition, given the
// records of the statements around it, the outermost first: a keyword, an effect, a trigger or an
// event target of the dumps, a parameter given to a scripted definition, or a key of its block.
// It says what the schema says of the key, the scope it acts on or why that is not known, the
// share of a choice written by its weight in a listed effect's block, and the color of its block.
func describeKey(
	gameSchema *schema.Schema, hoverCard *HoverCard, tree *jomini.Tree, around []document.Record, statement int32,
) {
	record, current := around[len(around)-1], tree.Statements[statement]
	words := gameSchema.HoverCardWords
	switch hoverCard.Category {
	case document.CategoryKeyword:
		hoverCard.Label = words[wordKeyword]
	case document.CategoryParameter:
		hoverCard.Label = words[wordParameter]
	}

	if record.Field != nil {
		if list, ok := gameSchema.FindList(record.Field); ok && hoverCard.Label == "" {
			hoverCard.Label = list.SingularLabel
		}

		describeField(gameSchema, hoverCard, record.Field, current.IsBlock())
	}

	hoverCard.Label = cmp.Or(hoverCard.Label, words[wordKey])
	hoverCard.UnknownCause = gameSchema.UnknownCauses[record.UnknownCause]
	addFact(gameSchema, hoverCard, factActsOn, record.Scope)
	if color, ok := tree.ToColor(statement); ok {
		hoverCard.Color = &color
	}

	if len(around) < 2 {
		return
	}

	holder := around[len(around)-2]
	if holder.Reference != nil && slices.Contains(holder.Reference.Parameters, record.Key) {
		hoverCard.Label = words[wordParameter]
		addFact(gameSchema, hoverCard, factGivenTo, holder.Key)
	}

	if holder.Field == nil || !current.IsBlock() || current.KeyClass != jomini.TokenNumber {
		return
	}

	if _, isListed := gameSchema.FindList(holder.Field); isListed {
		addFact(gameSchema, hoverCard, factWeight, findWeight(tree, statement))
	}
}

// describeWidget adds to the hover card of a key of a GUI file what the game reads from elsewhere,
// given the records of the statements around the key, the outermost first. For a widget it is
// what the widget takes from its type and its templates, less each plain value a later line stands
// over. For a line of a widget with a plain value it is the plain records of the line's key that
// the line stands over. A block stands over none: a widget holds many of one key.
func describeWidget(loadOrder *loadorder.LoadOrder, hoverCard *HoverCard, around []document.Record) {
	record := around[len(around)-1]
	isPlain := func(written document.Record) bool { return written.Value != "" || written.Tag != "" }
	strip := func(written document.Record) document.Record {
		return document.Record{
			Key: written.Key, Keyword: written.Keyword, Tag: written.Tag, Value: written.Value, Site: written.Site,
		}
	}

	applied := loadOrder.ListApplied(record)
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

	for _, other := range loadOrder.ListApplied(around[len(around)-2]) {
		if other.Site == record.Site {
			return
		}

		if other.Key == record.Key && isPlain(other) {
			hoverCard.Replaced = append(hoverCard.Replaced, strip(other))
		}
	}
}

// describeValue fills the hover card of a statement's plain value that names no definition, given
// the statement's record: a parameter, a constant with its number, one of the words its key takes,
// which is called by that key, or an event target.
func describeValue(
	gameSchema *schema.Schema, hoverCard *HoverCard, tree *jomini.Tree, record document.Record, statement int32,
) {
	words := gameSchema.HoverCardWords
	switch hoverCard.Category {
	case document.CategoryParameter:
		hoverCard.Label = words[wordParameter]
	case document.CategoryConstant:
		hoverCard.Label = words[wordConstant]
		if number, ok := tree.ResolveNumber(tree.Statements[statement].Value); ok {
			addFact(gameSchema, hoverCard, factNumber, strconv.FormatFloat(number, 'f', -1, 64))
		}
	case document.CategoryChoice:
		hoverCard.Label = record.Key
		hoverCard.Sentence, hoverCard.Source = record.Field.Description, record.Field.Source
		addFact(gameSchema, hoverCard, factTakes, describeTaken(gameSchema, record.Field))
	case document.CategoryLink:
		eventTargets := gameSchema.Databases[schema.EventTargets]
		if target := eventTargets.Definitions[strings.ToLower(record.Value)]; target != nil {
			hoverCard.Label = eventTargets.SingularLabel
			describeField(gameSchema, hoverCard, target, true)
		}
	}
}

// describeField fills a hover card with what the schema says of a key: the game's sentence of it,
// the scopes the dumps say it is supported in, and whether its block must write it. A key with a
// plain value says what it takes. A key with a block, or one that leads on, says what its block
// holds, and an effect, a trigger or an event target of the dumps what it leads to.
func describeField(gameSchema *schema.Schema, hoverCard *HoverCard, field *schema.Field, isBlock bool) {
	hoverCard.Sentence, hoverCard.Source = field.Description, field.Source
	addFact(gameSchema, hoverCard, factScopes, field.Scopes...)
	if field.Required {
		addFact(gameSchema, hoverCard, factNeeded)
	}

	if !isBlock {
		addFact(gameSchema, hoverCard, factTakes, describeTaken(gameSchema, field))

		return
	}

	if _, isListed := gameSchema.FindList(field); isListed {
		addFact(gameSchema, hoverCard, factLeadsTo, field.OutputScopes...)
	}

	addFact(gameSchema, hoverCard, factBlock, gameSchema.BlockLabels[field.Value])
}

// describeTaken returns what a key takes where it is written with a plain value, in words: what
// its value is, a script value's key beside a number among script, and each word of its own. A
// key that takes none of those takes a scope of the scope types it leads to. It is "" where no
// source says.
func describeTaken(gameSchema *schema.Schema, field *schema.Field) string {
	value := field.TakenValue()
	taken := []string{gameSchema.ValueLabels[value]}
	if named, ok := gameSchema.Databases[value]; ok && named.HasFiles() {
		taken = append(taken, named.SingularLabel)
	}

	if _, isListed := gameSchema.FindList(field); isListed && value == schema.ValueNumber {
		taken = append(taken, gameSchema.FindScriptValues().SingularLabel)
	}

	taken = slices.DeleteFunc(append(taken, field.Choices...), func(word string) bool { return word == "" })
	if len(taken) == 0 {
		taken = field.OutputScopes
	}

	return strings.Join(taken, ", ")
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

// trimExamples returns the sentence of an entry of the dumps, which writes its examples under it:
// a hover card and a completion show none.
func trimExamples(sentence string) string {
	first, _, _ := strings.Cut(sentence, "\n")

	return first
}

// describeShortly returns a hover card in one line: the first sentence of what the game's
// documentation says of the word, else what a player reads of the definition it names, and else
// that of the comment above it. The tip shows it with the fact of what the word acts on.
func describeShortly(hoverCard *HoverCard, definition *loadorder.Definition) string {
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

// addFact gives a hover card the fact of a key, in place of the one it has of that key, and keeps
// its facts in the order the schema lists them. The fact says the words given, which stand in the
// braces of its own sentence where that has some, and its own sentence where none is given. A
// fact with nothing to say is not added.
func addFact(gameSchema *schema.Schema, hoverCard *HoverCard, factKey string, words ...string) {
	findPosition := func(fact schema.Label) int {
		return slices.IndexFunc(gameSchema.HoverCardFacts, func(listed schema.Label) bool { return listed.Key == fact.Key })
	}

	position := findPosition(schema.Label{Key: factKey})
	if position < 0 {
		return
	}

	fact := gameSchema.HoverCardFacts[position]
	words = slices.DeleteFunc(slices.Clone(words), func(word string) bool { return word == "" })
	hasBraces := strings.Contains(fact.Sentence, "{")
	switch {
	case len(words) == 0 && hasBraces:
		return
	case hasBraces:
		fact.Sentence = document.JoinSentence(document.FillSentence(fact.Sentence, words...))
	case len(words) > 0:
		fact.Sentence = strings.Join(words, ", ")
	}

	if fact.Sentence == "" {
		return
	}

	hoverCard.Facts = slices.DeleteFunc(hoverCard.Facts, func(other schema.Label) bool { return other.Key == factKey })
	hoverCard.Facts = append(hoverCard.Facts, fact)
	slices.SortFunc(hoverCard.Facts, func(fact, other schema.Label) int {
		return cmp.Compare(findPosition(fact), findPosition(other))
	})
}
