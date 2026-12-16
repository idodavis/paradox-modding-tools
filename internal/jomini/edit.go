package jomini

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode"
)

// An Edit is one change to a text: a span and the text that replaces it. An empty span adds the
// text, and an empty text removes the span.
type Edit struct {
	Span Span   `json:"span"`
	Text string `json:"text"`
}

// Edits are the edits worked out for one text, in order and none overlapping, with the hash of
// that text. They apply to it alone.
type Edits struct {
	Hash  string `json:"hash"`
	Edits []Edit `json:"edits"`
}

// ErrStaleEdits is the error of edits applied to a text other than the one they were made for.
var ErrStaleEdits = errors.New("the edits were made for another text")

// Apply returns the text with the edits made. It returns ErrStaleEdits where the text's hash is
// not the edits' own, and an error where the edits are out of order, overlap or reach past the
// end of the text.
func (e Edits) Apply(text string) (string, error) {
	if HashText(text) != e.Hash {
		return "", ErrStaleEdits
	}

	if err := verifyOrder(e.Edits, len(text)); err != nil {
		return "", err
	}

	var applied strings.Builder
	applied.Grow(len(text))
	cursor := 0
	for _, edit := range e.Edits {
		applied.WriteString(text[cursor:edit.Span.Start])
		applied.WriteString(edit.Text)
		cursor = edit.Span.End
	}

	applied.WriteString(text[cursor:])

	return applied.String(), nil
}

// ToUndo returns the edits that take the edits back, given the text they were made for and the
// one Apply returned.
func (e Edits) ToUndo(text, applied string) Edits {
	undo := Edits{Hash: HashText(applied)}
	offset := 0
	for _, edit := range e.Edits {
		start := edit.Span.Start + offset
		undo.Edits = append(undo.Edits, Edit{
			Span: Span{Start: start, End: start + len(edit.Text)}, Text: text[edit.Span.Start:edit.Span.End],
		})
		offset += len(edit.Text) - (edit.Span.End - edit.Span.Start)
	}

	return undo
}

// An EditRequest is one change to a tree's text made without typing, which Tree.Edit works out.
type EditRequest struct {
	Act EditAct

	// Statement is the statement the act is done to or beside. Format takes none.
	Statement int32

	// Target is the sibling whose place a moved statement takes.
	Target int32

	// Value is what ReplaceValue writes.
	Value string

	// Lines are what AddBefore, AddAfter and AddLast add, written with no indentation.
	Lines []string

	// Indentation is what Format indents each level with.
	Indentation string
}

// An EditAct is one of the changes Tree.Edit works out.
type EditAct uint8

// The changes Tree.Edit works out.
const (
	// ReplaceValue replaces a statement's value in the form it was written in: a single value
	// written in quotes keeps them where Value has none, and a block is replaced with its tag.
	ReplaceValue EditAct = iota + 1

	// AddBefore and AddAfter add lines just before or just after a statement. Where the statement
	// has its lines to itself, they go on lines of their own at its indentation; where it shares a
	// line, they go beside it on that line, with a space between.
	AddBefore
	AddAfter

	// AddLast adds lines as a block's last statements, or at the end of the file for statement 0.
	// Where the closing brace shares its line with other text, they go before it on that line.
	AddLast

	// Remove removes a statement, with its lines where it has them to itself.
	Remove

	// Move moves a statement to where a sibling is, the Target: after it where the sibling is
	// below, before it where it is above. It is a Remove and an AddAfter or AddBefore.
	Move

	// Format lays the text out evenly: one Indentation for each open block, one space between
	// tokens, and operators spaced as most of the file spaces them. It replaces white space alone.
	// White space with a comma or a semicolon in it is kept as it is written, its line breaks and
	// indentation with it.
	Format
)

// Edit works out the edits that make the given changes to the tree's text. Lines are added in the
// file's own indentation, one level more for each brace opened above them, and joined by its own
// line ending. It returns an error where a request names a statement the tree does not have, a
// block it cannot add to, a value it cannot write in the old one's form or a place after a block
// never closed, and where two requests would change the same text.
func (t *Tree) Edit(requests ...EditRequest) (Edits, error) {
	edits := make([]Edit, 0, len(requests))
	for _, request := range requests {
		made, err := t.makeEdits(request)
		if err != nil {
			return Edits{}, err
		}

		edits = append(edits, made...)
	}

	// Of two edits that start together, the one that adds comes first, before the one that
	// replaces.
	slices.SortStableFunc(edits, func(first, second Edit) int {
		return cmp.Or(cmp.Compare(first.Span.Start, second.Span.Start), cmp.Compare(first.Span.End, second.Span.End))
	})
	if err := verifyOrder(edits, len(t.Text)); err != nil {
		return Edits{}, err
	}

	return Edits{Hash: HashText(t.Text), Edits: edits}, nil
}

// Indentation returns what one level of nesting is indented with in the text, and "" where no
// statement is indented.
func (t *Tree) Indentation() string {
	for statement := int32(1); int(statement) < len(t.Statements); statement++ {
		start := t.Statements[statement].Span.Start
		indentation := t.Text[t.lineStart(start):start]

		depth := 0
		for parent := t.Statements[statement].Parent; parent > 0; parent = t.Statements[parent].Parent {
			depth++
		}

		if depth > 0 && indentation != "" && strings.TrimSpace(indentation) == "" {
			return indentation[:len(indentation)/depth]
		}
	}

	return ""
}

func (t *Tree) makeEdits(request EditRequest) ([]Edit, error) {
	if request.Act == Format {
		return t.format(request.Indentation), nil
	}

	// Statement 0 is the file, which only AddLast takes.
	first := int32(1)
	if request.Act == AddLast {
		first = 0
	}

	if request.Statement < first || int(request.Statement) >= len(t.Statements) {
		return nil, fmt.Errorf("the tree has no statement %d to edit", request.Statement)
	}

	switch request.Act {
	case ReplaceValue:
		return t.replaceValue(request.Statement, request.Value)
	case AddBefore, AddAfter:
		return t.addBeside(request.Act, request.Statement, request.Lines)
	case AddLast:
		return t.addLast(request.Statement, request.Lines)
	case Remove:
		return []Edit{{Span: t.spanLines(request.Statement)}}, nil
	case Move:
		return t.move(request.Statement, request.Target)
	}

	return nil, fmt.Errorf("no edit act %d", request.Act)
}

func (t *Tree) replaceValue(statement int32, value string) ([]Edit, error) {
	current := t.Statements[statement]
	span := current.Value
	if current.IsBlock() {
		span = current.ResolveValueSpan()
	}

	if span.IsEmpty() {
		return nil, fmt.Errorf("statement %d has no value to replace", statement)
	}

	if t.Text[span.Start] == '"' && !strings.HasPrefix(value, `"`) {
		if strings.Contains(value, `"`) {
			return nil, fmt.Errorf("the value %q cannot be written in quotes, as statement %d's was", value, statement)
		}

		value = `"` + value + `"`
	}

	return []Edit{{Span: span, Text: value}}, nil
}

// addBeside returns the edit that adds lines just before or just after a statement.
func (t *Tree) addBeside(act EditAct, statement int32, lines []string) ([]Edit, error) {
	if act == AddAfter {
		if err := t.verifyClosed(statement); err != nil {
			return nil, err
		}
	}

	span := t.Statements[statement].Span
	if !t.isAlone(span) {
		joined := strings.Join(lines, " ")
		if act == AddBefore {
			return []Edit{{Span: Span{Start: span.Start, End: span.Start}, Text: joined + " "}}, nil
		}

		return []Edit{{Span: Span{Start: span.End, End: span.End}, Text: " " + joined}}, nil
	}

	start := t.lineStart(span.Start)
	indented := t.indentLines(lines, t.Text[start:span.Start])
	if act == AddBefore {
		return []Edit{{Span: Span{Start: start, End: start}, Text: indented + t.Lines.Ending()}}, nil
	}

	end := t.lineEnd(span.End)

	return []Edit{{Span: Span{Start: end, End: end}, Text: t.Lines.Ending() + indented}}, nil
}

// verifyClosed returns an error where a block never closed opens inside a statement, or inside
// the file for statement 0. Such a block runs to the end of the text, so text placed after the
// statement would land in it.
func (t *Tree) verifyClosed(statement int32) error {
	span := t.Statements[statement].Span
	for _, parseError := range t.Errors {
		if parseError.ID == BlockNotClosed && span.Start <= parseError.Span.Start && parseError.Span.Start < span.End {
			return fmt.Errorf("statement %d holds a block never closed, which text after it would land in", statement)
		}
	}

	return nil
}

// isAlone reports whether a span has its lines to itself: nothing but white space before it on
// its first line and after it on its last.
func (t *Tree) isAlone(span Span) bool {
	return strings.TrimSpace(t.Text[t.lineStart(span.Start):span.Start]) == "" &&
		strings.TrimSpace(t.Text[span.End:t.lineEnd(span.End)]) == ""
}

// lineStart returns where the line that holds an offset starts.
func (t *Tree) lineStart(offset int) int {
	return t.Lines.Span(t.Lines.ToTextPosition(offset).Line).Start
}

// lineEnd returns where the line that holds an offset ends, before its line ending.
func (t *Tree) lineEnd(offset int) int {
	return t.Lines.Span(t.Lines.ToTextPosition(offset).Line).End
}

func (t *Tree) addLast(statement int32, lines []string) ([]Edit, error) {
	if err := t.verifyClosed(statement); err != nil {
		return nil, err
	}

	ending := t.Lines.Ending()
	if statement == 0 {
		added := t.indentLines(lines, "") + ending
		// A text whose last line is not ended has it ended first.
		if !t.Lines.Span(t.Lines.Count() - 1).IsEmpty() {
			added = ending + added
		}

		return []Edit{{Span: Span{Start: len(t.Text), End: len(t.Text)}, Text: added}}, nil
	}

	block := t.Statements[statement].Block
	if block.IsEmpty() {
		return nil, fmt.Errorf("statement %d has no block to add to", statement)
	}

	closing := block.End - 1
	start := t.lineStart(closing)
	if leading := t.Text[start:closing]; strings.TrimSpace(leading) != "" {
		added := strings.Join(lines, " ") + " "
		if strings.TrimRight(leading, " \t") == leading {
			added = " " + added
		}

		return []Edit{{Span: Span{Start: closing, End: closing}, Text: added}}, nil
	}

	added := t.indentLines(lines, t.Text[start:closing]+t.indentationUnit()) + ending

	return []Edit{{Span: Span{Start: start, End: start}, Text: added}}, nil
}

// indentLines joins lines by the text's line ending, each after the given indentation and one
// level more for each brace the lines above it left open. A line that starts with a closing brace
// is a level out.
func (t *Tree) indentLines(lines []string, indentation string) string {
	unit, depth := t.indentationUnit(), 0
	indented := make([]string, len(lines))
	for position, line := range lines {
		levels := depth
		if strings.HasPrefix(line, "}") {
			levels--
		}

		depth += strings.Count(line, "{") - strings.Count(line, "}")
		indented[position] = indentation + strings.Repeat(unit, max(levels, 0)) + line
	}

	return strings.Join(indented, t.Lines.Ending())
}

// indentationUnit returns what one level of nesting is indented with: the text's own, or a tab
// where it has none.
func (t *Tree) indentationUnit() string {
	return cmp.Or(t.Indentation(), "\t")
}

// spanLines returns the span of the whole lines a statement takes, with the line ending after
// them, where it has them to itself, and else the statement's own span.
func (t *Tree) spanLines(statement int32) Span {
	span := t.Statements[statement].Span
	if !t.isAlone(span) {
		return span
	}

	last := t.Lines.ToTextPosition(span.End).Line
	end := t.Lines.Span(last).End
	if last+1 < t.Lines.Count() {
		end = t.Lines.Span(last + 1).Start
	}

	return Span{Start: t.lineStart(span.Start), End: end}
}

func (t *Tree) move(statement, target int32) ([]Edit, error) {
	if target < 1 || int(target) >= len(t.Statements) || t.Statements[target].Parent != t.Statements[statement].Parent {
		return nil, fmt.Errorf("statement %d has no sibling %d to move to", statement, target)
	}

	if target == statement {
		return nil, nil
	}

	act := AddBefore
	if target > statement {
		act = AddAfter
	}

	// The moved text is one line to indentLines, so its own lines keep their indentation, which
	// is already its siblings'.
	added, err := t.addBeside(act, target, []string{t.TextAt(t.Statements[statement].Span)})
	if err != nil {
		return nil, err
	}

	return append(added, Edit{Span: t.spanLines(statement)}), nil
}

func (t *Tree) format(indentation string) []Edit {
	gap, ending := t.operatorGap(), t.Lines.Ending()

	var edits []Edit
	space := func(start, end int, text string) {
		if t.Text[start:end] != text {
			edits = append(edits, Edit{Span: Span{Start: start, End: end}, Text: text})
		}
	}

	var before token
	end, depth := 0, 0
	for position, current := range t.listTokens() {
		// A closing brace is outside the block it closes. One at the top closes nothing.
		if current.syntax == syntaxClose && depth > 0 {
			depth--
		}

		spacing := t.Text[end:current.span.Start]
		breaks := countLineBreaks(spacing)
		switch {
		// White space with a comma or a semicolon in it stays as it is written.
		case strings.TrimSpace(spacing) != "":
		case breaks > 0:
			space(end, current.span.Start, strings.Repeat(ending, breaks)+strings.Repeat(indentation, depth))
		case position == 0:
			space(end, current.span.Start, "")
		case current.syntax != syntaxComment && (before.syntax == syntaxOperator || current.syntax == syntaxOperator):
			space(end, current.span.Start, gap)
		default:
			space(end, current.span.Start, " ")
		}

		before, end = current, current.span.End
		if current.syntax == syntaxComment {
			space(current.span.Start+len(strings.TrimRightFunc(t.TextAt(current.span), unicode.IsSpace)), end, "")
		}

		if current.syntax == syntaxOpen {
			depth++
		}
	}

	if rest := t.Text[end:]; strings.TrimSpace(rest) == "" {
		space(end, len(t.Text), strings.Repeat(ending, countLineBreaks(rest)))
	}

	return edits
}

// listTokens returns the text's tokens and its comments as one list, in the order written.
func (t *Tree) listTokens() []token {
	tokens, comments := lex(t.Text)
	merged := make([]token, 0, len(tokens)+len(comments))
	for _, comment := range comments {
		before := sort.Search(len(tokens), func(i int) bool { return tokens[i].span.Start > comment.Start })
		merged = append(merged, tokens[:before]...)
		merged = append(merged, token{syntax: syntaxComment, span: comment})
		tokens = tokens[before:]
	}

	return append(merged, tokens...)
}

// operatorGap returns the space to write around an operator: none where most of the file's
// operators follow their key directly, else one space.
func (t *Tree) operatorGap() string {
	tight, operators := 0, 0
	for _, statement := range t.Statements {
		if statement.Operator.IsEmpty() {
			continue
		}

		operators++
		if statement.Key.End == statement.Operator.Start {
			tight++
		}
	}

	if tight > operators-tight {
		return ""
	}

	return " "
}

// HashText returns the hash that Edits carry of the text they were made for: the text's SHA-256,
// in hex.
func HashText(text string) string {
	sum := sha256.Sum256([]byte(text))

	return hex.EncodeToString(sum[:])
}

// verifyOrder returns an error unless each edit lies inside a text of the given length and starts
// at or after the end of the edit before it.
func verifyOrder(edits []Edit, length int) error {
	end := 0
	for _, edit := range edits {
		if edit.Span.Start < end || edit.Span.End < edit.Span.Start || edit.Span.End > length {
			return fmt.Errorf("the edit of %d to %d overlaps another or leaves the text", edit.Span.Start, edit.Span.End)
		}

		end = edit.Span.End
	}

	return nil
}

// countLineBreaks returns how many line breaks a text holds, by the rule NewLines reads lines by.
func countLineBreaks(text string) int {
	count := 0
	for i := 0; i < len(text); i++ {
		if length := countLineBreak(text, i); length > 0 {
			count++
			i += length - 1
		}
	}

	return count
}
