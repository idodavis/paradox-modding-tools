// Package jomini parses the text of Paradox script, GUI and asset files into a tree, and works out
// edits from it. It answers only what the text says: where each statement starts and ends, what its
// parts are written as, and how a change is written into the text. What a key means is another
// package's question, and this package knows no game.
//
// # The tree
//
// A Tree holds the statements of one text in one slice, in the order written. Statement 0 is the
// file itself, and a block's children sit right after it. A statement knows its Parent and its
// Last, one past its last descendant, so its children are the statements between it and Last:
//
//	a = { b = 1 c = 2 } d = 3
//
//	0  the file    children 1, 4
//	1  a = { … }   Last 4, children 2, 3
//	2  b = 1       Last 3
//	3  c = 2       Last 4
//	4  d = 3       Last 5
//
// Every part of a statement is a Span of the text, never a copy. The tree keeps the text, so what
// lies between two spans, white space and comments, is given back as written. Every offset counts
// UTF-8 bytes, and so does a TextPosition's column. A Range counts as an editor does.
//
// # The syntax
//
// Parse reads the script language by these rules:
//
//   - A statement is a key, an operator and a value, or a value alone. The operators are =, ==,
//     !=, <, >, <=, >= and ?=.
//   - A value is one token or a block in braces. A token before a block is the block's tag, as rgb
//     in color = rgb { 255 0 0 }, and so is list before a quoted text, as in
//     pattern = list "faction_patterns_list".
//   - A value alone just before a statement in its block is the statement's lead: scripted_trigger
//     in scripted_trigger x = { }, template in template x { } and blockoverride in
//     blockoverride "x" { }.
//   - A quoted text is one token, and a backslash escapes the character after it. It may run over
//     several lines.
//   - A [ … ] inside a token is part of it, spaces and all. It ends at its closing ] or at the end
//     of its line.
//   - A comma or a semicolon separates tokens as white space does. CK3 writes
//     NOTIFICATION_MESSAGE_RELATIONS = { "friend", "rival", "nemesis" } and
//     map_objects_sunny_sun_elevation = 0.4;.
//   - A # starts a comment, which runs to the end of its line.
//   - A line ends at \n, \r\n or a lone \r.
//
// # Token classes
//
// Parse gives each key, tag and value of a statement its TokenClass, read inside any quotes.
// Classify decides it by the first of these rules that fits:
//
//   - A text that holds a parameter anywhere is a parameter, as $TRAIT$ and has_$FLAG$_flag are.
//     A parameter is $KEY$ or $KEY|default$: its key is ASCII letters, digits, underscores and %,
//     and its default runs to the next $.
//   - @[…] is an expression of numbers, constants, the four operators and brackets, and @ before
//     a key is a constant, as @size is. A constant stands for the value of the last @key = value
//     written before it in the file.
//   - A text that starts with [ and ends with ] is a data call, as [Root.GetName] is.
//   - A number is an optional sign, digits, an optional fraction and an optional %, or a 0x
//     hexadecimal value. A fraction may end in the f of a C float, as in 3.0f.
//   - A date is year.month.day, as in 1066.9.15. A year and a month alone, as in 1066.9, are a
//     number.
//   - A text of letters, digits, characters outside ASCII and the characters _ - . ' : | is an
//     event id where it is a namespace, a dot and a number, as feast.1001 is, else a chain where it
//     holds a dot or a colon, as root.father, scope:x and define:NGame|START_DATE are, else an
//     identifier, as brave is.
//   - An identifier with one argument in parentheses that end it is parenthesized, as
//     opinion(scope:ruler) is.
//   - Anything else is text, such as a quoted text with spaces.
//
// A chain splits into its steps at each dot outside brackets and quotes, as scope:x.var:y.z does,
// and a step into its prefix and its key at its first colon. A key path is parts joined by /, each
// a glob, <number> for a key written as a number or a date, or ** for any depth.
//
// # Data calls
//
// A GUI file and a localization text write a data call between brackets, as in
// [Root.GetCharacter.GetName]. A data call is steps joined by dots. A step may take arguments in
// parentheses, and may be cast by a type in parentheses before it, as in
// (int_bool)GetPlayer.IsAlive. An argument is a text in single quotes, a number or a nested data
// call. A localization's data call may end in a suffix after |, which says how the game shows the
// value, as in [GetName|U].
//
// # Colors
//
// A part of rgb, or of a block with no tag, is out of 255, or out of 1 when red, green and blue
// are each at most 1. A fourth part is the alpha. hsv is out of 1, and hsv360 has its hue out of
// 360 and the rest out of 100. A hex block holds one number of six hex digits, or eight with the
// alpha first, with or without 0x: CK3 writes hex{ 50779b } and EU5 hex{ 0xff684b33 }. A color is
// written back as its block wrote it: in the same scale, with an alpha only where the block had
// one, and a hex number with its 0x as it was.
//
// # Edits
//
// Tree.Edit works out every change made to a text without typing: a value replaced in the form it
// was written in, lines added before or after a statement or as a block's last, in the file's own
// indentation and line ending, a statement removed with its lines, a statement moved among its
// siblings, and Format, which replaces white space alone. Its answer carries the hash of the text,
// and applying it to any other text is refused.
//
// HashStatement hashes a statement's tokens, so white space and comments change nothing, and
// Compare pairs two trees' statements by their keys and compares them by that hash.
//
// # Robustness
//
// Parse never fails. It keeps the statements it could read, and gives each place where the text
// breaks the syntax as a ParseError, with no sentence:
//
//   - BlockNotClosed, missing: a block is never closed, and runs to the end of the text.
//   - BlockNotOpened, unexpected: a closing brace at the top closes nothing, and is skipped.
//   - TextNotClosed, missing: a quoted text is never closed, and runs to the end of the text.
//   - MissingValue, missing: a key and an operator have no value after them.
//   - DepthLimit, the limit: a block opened deeper than 1,000 levels is skipped to its matching
//     closing brace, since the parser recurses once per level and a Go stack overflow is fatal.
//     The tree stays flat and valid.
//
// Parse reads past an operator with no key before it, which it leaves out. Tree.Edit and
// Edits.Apply never panic: a request they cannot meet, and edits that overlap, are an error.
package jomini

import (
	"hash/fnv"
	"iter"
	"slices"
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// A Tree is the parse of one text, with the text itself. It is not changed once Parse returns
// it, so it is safe to read from several goroutines.
type Tree struct {
	Text       string
	Statements []Statement
	Comments   []Span
	Errors     []ParseError
	Lines      Lines
}

// TextAt returns the text a span covers.
func (t *Tree) TextAt(span Span) string { return t.Text[span.Start:span.End] }

// Unquoted returns the text a span covers, without the quotes around it.
func (t *Tree) Unquoted(span Span) string { return t.TextAt(t.UnquotedSpan(span)) }

// UnquotedSpan returns a span without the quotes around it. A span of one quote gives an empty
// span.
func (t *Tree) UnquotedSpan(span Span) Span {
	text := t.TextAt(span)
	if strings.HasPrefix(text, `"`) {
		span.Start++
	}

	if strings.HasSuffix(text, `"`) && span.End > span.Start {
		span.End--
	}

	return span
}

// ParseBracketed parses the text a span covers, inside any quotes, as a data call between
// brackets, and reports false where it is none.
func (t *Tree) ParseBracketed(span Span) (DataCall, bool) {
	return ParseBracketed(t.Unquoted(span), t.UnquotedSpan(span).Start)
}

// Children yields the direct children of a statement in the order written.
func (t *Tree) Children(statement int32) iter.Seq[int32] {
	return func(yield func(int32) bool) {
		last := t.Statements[statement].Last
		// A child's Last is where its next sibling starts.
		for child := statement + 1; child < last; child = t.Statements[child].Last {
			if !yield(child) {
				return
			}
		}
	}
}

// FindLead returns the value alone just before a statement in its block, as scripted_trigger is
// in scripted_trigger x = { }, and false where there is none.
func (t *Tree) FindLead(statement int32) (int32, bool) {
	lead := statement - 1
	if lead < 1 || t.Statements[lead].Parent != t.Statements[statement].Parent || !t.Statements[lead].IsValueAlone() {
		return 0, false
	}

	return lead, true
}

// LookupStatement returns the statement that starts at a byte offset, and false where none does.
func (t *Tree) LookupStatement(start int) (int32, bool) {
	statement := t.LocateStatement(start)

	return statement, statement > 0 && t.Statements[statement].Span.Start == start
}

// LookupStatementAt returns the statement a range covers, and false where it covers none whole, as
// the range of a text that has changed since.
func (t *Tree) LookupStatementAt(textRange Range) (int32, bool) {
	statement, ok := t.LookupStatement(ToOffset(t.Text, t.Lines, textRange.StartLine, textRange.StartColumn))

	return statement, ok && ToRange(t.Text, t.Lines, t.Statements[statement].Span) == textRange
}

// LocateStatement returns the innermost statement that covers a byte offset, or 0, the file,
// where no other statement does.
func (t *Tree) LocateStatement(offset int) int32 {
	// The last statement that starts at or before the offset is the deepest that can cover it.
	statement := int32(sort.Search(len(t.Statements)-1, func(i int) bool {
		return t.Statements[i+1].Span.Start > offset
	}))

	for statement > 0 && !t.Statements[statement].Span.Contains(offset) {
		statement = t.Statements[statement].Parent
	}

	return statement
}

// FindChildValue returns the unquoted value of the child FindChild finds, and false where there
// is none or the key is "".
func (t *Tree) FindChildValue(statement int32, key string) (string, bool) {
	if key == "" {
		return "", false
	}

	child, ok := t.FindChild(statement, key)
	if !ok {
		return "", false
	}

	return t.Unquoted(t.Statements[child].Value), true
}

// FindChild returns the child of a statement with the given key, and false where none has it.
// Where several have it, the last is returned, as the game keeps the last.
func (t *Tree) FindChild(statement int32, key string) (int32, bool) {
	match, ok := int32(0), false
	for child := range t.Children(statement) {
		if t.TextAt(t.Statements[child].Key) == key {
			match, ok = child, true
		}
	}

	return match, ok
}

// FindComment returns the comment lines just above a statement, joined by newlines, and false
// where there are none. A comment after code on its own line is not one of them.
func (t *Tree) FindComment(statement int32) (string, bool) {
	start := t.Statements[statement].Span.Start
	line := t.Lines.ToTextPosition(start).Line
	after := sort.Search(len(t.Comments), func(i int) bool { return t.Comments[i].Start >= start })

	var lines []string
	for position := after - 1; position >= 0; position-- {
		comment := t.Comments[position]
		above := line - len(lines) - 1
		if t.Lines.ToTextPosition(comment.Start).Line != above ||
			strings.TrimSpace(t.Text[t.Lines.Span(above).Start:comment.Start]) != "" {
			break
		}

		lines = append(lines, strings.TrimSpace(t.TextAt(comment)))
	}

	slices.Reverse(lines)

	return strings.Join(lines, "\n"), len(lines) > 0
}

// ListFolds returns the span of each block over more than one line, in the order they open.
func (t *Tree) ListFolds() []Span {
	var folds []Span
	for _, statement := range t.Statements {
		block := statement.Block
		if statement.IsBlock() && t.Lines.ToTextPosition(block.End).Line > t.Lines.ToTextPosition(block.Start).Line {
			folds = append(folds, block)
		}
	}

	return folds
}

// HashStatement returns the hash of a statement's tokens after its key, with white space and
// comments left out. So a block laid out anew hashes the same, and so does a definition renamed
// with nothing else changed. The hash is the same in every run of the app.
func (t *Tree) HashStatement(statement int32) uint64 {
	current := t.Statements[statement]
	start := current.Span.Start
	if !current.Key.IsEmpty() {
		start = current.Key.End
	}

	text := t.Text[start:current.Span.End]
	tokens, _ := lex(text)
	joined := make([]byte, 0, len(text)+len(tokens))
	for _, token := range tokens {
		// A zero byte ends each token, so that a b and ab differ.
		joined = append(append(joined, text[token.span.Start:token.span.End]...), 0)
	}

	hash := fnv.New64a()
	hash.Write(joined) // a hash's Write never returns an error

	return hash.Sum64()
}

// A Statement is one statement of a text: a key, an operator and a value, a value alone, or a
// block with or without a tag. A part it does not write is an empty span.
type Statement struct {
	// Parent is the block that holds the statement: 0 for a top statement and for the file.
	Parent int32

	// Last is one past the statement's last descendant, so its children are
	// Statements[i+1:Last].
	Last int32

	Span     Span
	Key      Span // empty for a value alone
	Operator Span
	Tag      Span

	// Value is a single token's text, quotes and all, and Block runs from the opening brace to the
	// closing one. Each is empty where the statement writes the other.
	Value Span
	Block Span

	// KeyClass, TagClass and ValueClass are what each part is written as, TokenNone for a part
	// the statement does not write.
	KeyClass, TagClass, ValueClass TokenClass
}

// IsBlock reports whether the statement's value is a block.
func (s Statement) IsBlock() bool { return !s.Block.IsEmpty() }

// IsValueAlone reports whether the statement is a value alone, as a list's items are, and no
// block.
func (s Statement) IsValueAlone() bool { return s.Key.IsEmpty() && !s.IsBlock() }

// ResolveValueSpan returns the span from the statement's tag, value or block to its end, and an
// empty span where it writes none.
func (s Statement) ResolveValueSpan() Span {
	for _, span := range []Span{s.Tag, s.Value, s.Block} {
		if !span.IsEmpty() {
			return Span{Start: span.Start, End: max(s.Value.End, s.Block.End)}
		}
	}

	return Span{}
}

// IsComparison reports whether an operator compares a key with a value, as >= does, and does not
// give it one, as = and ?= do. It is false for an empty text.
func IsComparison(operator string) bool {
	return operator != "" && operator != "=" && operator != "?="
}

// A StatementDifference is one top statement that two trees of a file write differently. Before
// and After are its statement in each tree, 0 where that tree has none: an added statement has no
// Before, and a removed one no After.
type StatementDifference struct {
	Key    string
	Before int32
	After  int32
}

// Compare returns the top statements that two trees write differently. It pairs them by their
// unquoted key, the first of a key in one tree with the first in the other, and a pair differs
// where their HashStatement does, so a block only laid out anew is no difference. The differences
// are in the order of the first tree, then those only the second has, in its order.
func Compare(before, after *Tree) []StatementDifference {
	unpaired := map[string][]int32{}
	for statement := range after.Children(0) {
		key := after.Unquoted(after.Statements[statement].Key)
		unpaired[key] = append(unpaired[key], statement)
	}

	var differences []StatementDifference
	for statement := range before.Children(0) {
		difference := StatementDifference{Key: before.Unquoted(before.Statements[statement].Key), Before: statement}
		if rest := unpaired[difference.Key]; len(rest) > 0 {
			difference.After, unpaired[difference.Key] = rest[0], rest[1:]
		}

		if difference.After == 0 || before.HashStatement(statement) != after.HashStatement(difference.After) {
			differences = append(differences, difference)
		}
	}

	for statement := range after.Children(0) {
		// What is left of a key's statements are its last ones, met here in order.
		key := after.Unquoted(after.Statements[statement].Key)
		if rest := unpaired[key]; len(rest) > 0 && rest[0] == statement {
			differences = append(differences, StatementDifference{Key: key, After: statement})
			unpaired[key] = rest[1:]
		}
	}

	return differences
}

// A ParseError is one place where a text breaks its syntax. It carries no sentence: the words a
// modder reads for it are written where it is shown.
type ParseError struct {
	ID     ParseErrorID `json:"id"`
	Damage Damage       `json:"damage"`
	Span   Span         `json:"span"`
}

// A ParseErrorID names one way a text breaks its syntax. The type is open: this package declares
// the script's five below, and a package that parses another format declares its own as
// constants of this type.
type ParseErrorID string

// The ways a script text breaks the syntax. The package comment says what each is.
const (
	BlockNotClosed ParseErrorID = "block-not-closed"
	BlockNotOpened ParseErrorID = "block-not-opened"
	TextNotClosed  ParseErrorID = "text-not-closed"
	MissingValue   ParseErrorID = "missing-value"
	DepthLimit     ParseErrorID = "depth-limit"
)

// A Damage is the sort of break a ParseError is.
type Damage uint8

const (
	// DamageMissing is something expected that is absent, as the brace that closes a block.
	DamageMissing Damage = iota + 1

	// DamageUnexpected is something present that fits nowhere, as a brace that closes nothing.
	DamageUnexpected

	// DamageLimit is text past a limit of the parser.
	DamageLimit
)

// A Span is a half-open stretch of a text, in bytes.
type Span struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// IsEmpty reports whether the span covers no bytes.
func (s Span) IsEmpty() bool { return s.Start == s.End }

// Contains reports whether a byte offset lies inside the span.
func (s Span) Contains(offset int) bool { return s.Start <= offset && offset < s.End }

// A TextPosition is a line and a column of a text, both from 0. The column counts UTF-8 bytes.
type TextPosition struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

// Lines is where each line of a text starts and ends. A line ends at \n, \r\n or a lone \r.
type Lines struct {
	starts []int
	ends   []int // where each line's line ending starts

	// isASCII says of each line that every character of it is one byte, so that a column of it
	// counts the same in bytes and in UTF-16 code units. A game writes a list of a hundred thousand
	// numbers on one line, and a column there is never counted from the line's start.
	isASCII []bool

	length int
	ending string
}

// NewLines returns the lines of a text.
func NewLines(text string) Lines {
	lines := Lines{starts: []int{0}, length: len(text), ending: "\n"}
	isASCII := true
	for i := 0; i < len(text); i++ {
		length := countLineBreak(text, i)
		if length == 0 {
			isASCII = isASCII && text[i] < utf8.RuneSelf

			continue
		}

		lines.ends, lines.isASCII = append(lines.ends, i), append(lines.isASCII, isASCII)
		if length == 2 {
			lines.ending = "\r\n"
		}

		i += length - 1
		lines.starts, isASCII = append(lines.starts, i+1), true
	}

	lines.ends, lines.isASCII = append(lines.ends, len(text)), append(lines.isASCII, isASCII)

	return lines
}

// Count returns the number of lines, at least one.
func (l Lines) Count() int { return len(l.starts) }

// Ending returns the line ending an edit of the text writes: \r\n where any line ends so, else \n.
func (l Lines) Ending() string { return l.ending }

// ToTextPosition returns the line and the column of a byte offset, held to the text.
func (l Lines) ToTextPosition(offset int) TextPosition {
	offset = min(max(offset, 0), l.length)
	line := sort.Search(len(l.starts), func(i int) bool { return l.starts[i] > offset }) - 1

	return TextPosition{Line: line, Column: offset - l.starts[line]}
}

// Span returns the span of a line, counted from 0, without its line ending.
func (l Lines) Span(line int) Span {
	return Span{Start: l.starts[line], End: l.ends[line]}
}

// A Range is a span as an editor counts it: lines and columns from one, columns in UTF-16 code
// units, the end left out.
type Range struct {
	StartLine   int `json:"startLineNumber"`
	StartColumn int `json:"startColumn"`
	EndLine     int `json:"endLineNumber"`
	EndColumn   int `json:"endColumn"`
}

// Contains reports whether an editor's line and column are in the range or at its end, where a
// caret just after a word still is at the word.
func (r Range) Contains(line, column int) bool {
	isAfterStart := line > r.StartLine || line == r.StartLine && column >= r.StartColumn
	isBeforeEnd := line < r.EndLine || line == r.EndLine && column <= r.EndColumn

	return isAfterStart && isBeforeEnd
}

// ToRange returns the range of a span of a text.
func ToRange(text string, lines Lines, span Span) Range {
	start, end := lines.ToTextPosition(span.Start), lines.ToTextPosition(span.End)

	return Range{
		StartLine: start.Line + 1, StartColumn: countColumn(text, lines, start) + 1,
		EndLine: end.Line + 1, EndColumn: countColumn(text, lines, end) + 1,
	}
}

// ToLineRange returns the empty range at the start of a line, counted from one.
func ToLineRange(line int) Range {
	return Range{StartLine: line, StartColumn: 1, EndLine: line, EndColumn: 1}
}

// ToSpan returns the span of a range of a text.
func ToSpan(text string, lines Lines, textRange Range) Span {
	return Span{
		Start: ToOffset(text, lines, textRange.StartLine, textRange.StartColumn),
		End:   ToOffset(text, lines, textRange.EndLine, textRange.EndColumn),
	}
}

// ToWholeLines returns the span of the lines a span takes, with the line ending after them, where
// it has them to itself, and else the span as it is.
func ToWholeLines(text string, lines Lines, span Span) Span {
	last := lines.ToTextPosition(span.End).Line
	start, end := lines.Span(lines.ToTextPosition(span.Start).Line).Start, lines.Span(last).End
	if strings.TrimSpace(text[start:span.Start]+text[span.End:end]) != "" {
		return span
	}
	if last+1 < lines.Count() {
		end = lines.Span(last + 1).Start
	}

	return Span{Start: start, End: end}
}

// ToOffset returns the byte offset of an editor's line and column, held to the text.
func ToOffset(text string, lines Lines, line, column int) int {
	span := lines.Span(min(max(line-1, 0), lines.Count()-1))
	units := 0
	for offset, letter := range text[span.Start:span.End] {
		if units >= column-1 {
			return span.Start + offset
		}

		units += utf16.RuneLen(letter)
	}

	return span.End
}

// CountUnits returns the length of a text in UTF-16 code units, as an editor counts it. A
// character above U+FFFF counts two.
func CountUnits(text string) int {
	units := 0
	for _, letter := range text {
		units += utf16.RuneLen(letter)
	}

	return units
}

func countColumn(text string, lines Lines, position TextPosition) int {
	if lines.isASCII[position.Line] {
		return position.Column
	}

	start := lines.Span(position.Line).Start

	return CountUnits(text[start : start+position.Column])
}

// countLineBreak returns the length of the line break at an offset: 2 for \r\n, 1 for \n or a
// lone \r, and 0 where none is there.
func countLineBreak(text string, offset int) int {
	switch {
	case text[offset] == '\n':
		return 1
	case text[offset] != '\r':
		return 0
	case offset+1 < len(text) && text[offset+1] == '\n':
		return 2
	}

	return 1
}
