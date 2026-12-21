package editor

import (
	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loadorder"
	"paradox-modding-tools/services/workspace"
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
	Definition *loadorder.Definition `json:"definition,omitempty"`

	// CanRename is whether Rename can give the definition another key: every copy of it is in a
	// mod of the user's own.
	CanRename bool `json:"canRename"`

	// Override is the definition around the position that Override copies into a mod, and nil
	// where the file is of a mod of the user's own or no such definition is around.
	Override *document.Occurrence `json:"override,omitempty"`

	// Keys are the keys of the blocks around the position, the outermost first.
	Keys []string `json:"keys"`
}

// A writtenWord is the key or the value of a statement that a position is at.
type writtenWord struct {
	statement int32

	// span is where it stands, without the quotes of a value, and empty where the position is at
	// neither.
	span       jomini.Span
	isKey      bool
	tokenClass jomini.TokenClass
}

// DescribeCaret returns what stands at a line and a column of a file, both as an editor counts
// them, in the file's text as it is typed: the word there, PMT's hover card of it, the definition
// it names and the keys around it. The hover card, the word's menu, go to definition and the tip
// all read this one answer.
//
// The word is found one way for all of them. It is the shortest key of a definition written there,
// and on a prefix the name after its colon, as bob anywhere on character:bob. Else it is the step
// of a chain or of a data call there, and else the key or the value of the statement there.
func (s *Service) DescribeCaret(path string, line, column int) (Caret, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return Caret{}, err
	}

	loadOrder := open.LoadOrder
	gameSchema, walked := loadOrder.Schema, loadOrder.FindDocument(path)
	text, lines := walked.Text.Text, walked.SplitLines()
	offset := jomini.ToOffset(text, lines, line, column)
	around := walked.ListRecordsAt(line, column)
	written := findWritten(walked.Tree, around, offset)
	caret := Caret{Keys: listKeysAround(around)}
	if overridable, ok := loadOrder.FindOverridable(path, offset); ok {
		caret.Override = &overridable
	}

	hoverCard := &HoverCard{Category: findCategory(walked, line, column)}

	var word jomini.Span
	named, isNamed := findNamed(walked, written, line, column, offset)
	switch {
	case isNamed:
		word = jomini.ToSpan(text, lines, named.Site.Range)
		caret.Definition = describeNamed(loadOrder, hoverCard, named)
	case findFormat(loadOrder, path) == files.FormatDescriptor:
		word = describeDescriptorKey(gameSchema, hoverCard, text, offset)
	case walked.Tree == nil:
		word = describeLocalization(gameSchema, hoverCard, text, lines.Span(line-1), offset)
	case !written.span.IsEmpty():
		word = describeWritten(open, hoverCard, path, around, written, offset)
	}

	if word.IsEmpty() {
		return caret, nil
	}

	hoverCard.Sentence = trimExamples(hoverCard.Sentence)
	caret.Word, caret.Range = text[word.Start:word.End], jomini.ToRange(text, lines, word)
	caret.CanRename = caret.Definition != nil && loadOrder.CanRename(*caret.Definition)
	if hoverCard.Label != "" || len(hoverCard.Facts) > 0 || hoverCard.Color != nil {
		hoverCard.Short = describeShortly(hoverCard, caret.Definition)
		caret.HoverCard = hoverCard
	}

	return caret, nil
}

// ListReferences returns every place that refers to a definition, for a peek. askedFrom is the
// path of the file the key is written in, whose own definitions stand before every other, and ""
// for none.
func (s *Service) ListReferences(database, definitionKey, askedFrom string) ([]loadorder.Reference, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return nil, err
	}

	return open.LoadOrder.ListReferences(database, definitionKey, askedFrom), nil
}

// findWritten returns the key or the value that an offset is at in the innermost of the statements
// around it, whose records are given the outermost first. Its end counts, so a caret just after a
// word is at the word.
func findWritten(tree *jomini.Tree, around []document.Record, offset int) writtenWord {
	if tree == nil || len(around) == 0 {
		return writtenWord{}
	}

	statement, ok := tree.LookupStatementAt(around[len(around)-1].Site.Range)
	if !ok {
		return writtenWord{}
	}

	current := tree.Statements[statement]
	value := tree.UnquotedSpan(current.Value)
	switch {
	case isAt(current.Key, offset):
		return writtenWord{statement: statement, span: current.Key, isKey: true, tokenClass: current.KeyClass}
	case isAt(value, offset):
		return writtenWord{statement: statement, span: value, tokenClass: current.ValueClass}
	}

	return writtenWord{statement: statement}
}

// isAt reports whether an offset is in a span or at its end.
func isAt(span jomini.Span, offset int) bool {
	return !span.IsEmpty() && span.Start <= offset && offset <= span.End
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

// findCategory returns what an editor colors the word at a line and a column as, and none where
// it colors none there.
func findCategory(walked *document.Document, line, column int) document.Category {
	for _, token := range walked.ListTokens(line, line) {
		if token.Range.Contains(line, column) {
			return token.Category
		}
	}

	return 0
}

// findNamed returns the occurrence a position is at: the shortest written there, and on the prefix
// of a chain's step the one of the name after its colon.
func findNamed(walked *document.Document, written writtenWord, line, column, offset int) (document.Occurrence, bool) {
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

// describeWritten fills the hover card of the key or the value of a statement of script that an
// offset is at, given the records of the statements around it, the outermost first. It returns
// where its word stands: the step of a chain or of a data call there, an empty span where none
// is, and else the key or the value whole.
func describeWritten(
	open *workspace.OpenWorkspace, hoverCard *HoverCard, path string, around []document.Record, written writtenWord,
	offset int,
) jomini.Span {
	loadOrder := open.LoadOrder
	gameSchema, tree := loadOrder.Schema, loadOrder.FindDocument(path).Tree
	record := around[len(around)-1]

	switch {
	case written.tokenClass == jomini.TokenChain:
		return describeStep(gameSchema, hoverCard, tree, record, written, offset)
	case written.tokenClass == jomini.TokenDataCall:
		dataCall, ok := tree.ParseBracketed(written.span)
		if !ok {
			return jomini.Span{}
		}

		return describeDataCall(gameSchema, hoverCard, dataCall, offset)
	case written.isKey:
		describeKey(gameSchema, hoverCard, tree, around, written.statement)
		if findFormat(loadOrder, path) == files.FormatGUI {
			describeWidget(loadOrder, hoverCard, around)
		}

		// A history entry's key is its date.
		date, ok := jomini.ParseGameDate(tree.Text[written.span.Start:written.span.End])
		if ok && date.IsValid() && written.tokenClass == jomini.TokenDate {
			addFact(gameSchema, hoverCard, factDate, describeDate(findCalendar(open, path), date))
		}
	default:
		describeValue(gameSchema, hoverCard, tree, record, written.statement)
		if date, ok := findDate(record); ok {
			addFact(gameSchema, hoverCard, factDate, describeDate(findCalendar(open, path), date))
		}
	}

	return written.span
}

// findFormat returns the format of the file at a path, and none for a file in no root.
func findFormat(loadOrder *loadorder.LoadOrder, path string) files.Format {
	position, ok := loadOrder.Mounts.FindFile(path)
	if !ok {
		return ""
	}

	return loadOrder.Mounts.Files[position].Format
}
