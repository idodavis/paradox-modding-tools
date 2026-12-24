// Package jomini parses the text of Paradox script, GUI and asset files into a tree, and works out
// edits from it. It answers only what the text says: where each statement starts and ends, what its
// parts are written as, and how a change is written into the text. What a key means is another
// package's question, and this package knows no game.
//
// # The tree
//
// A Tree holds the statements of one text in the order written. The first is the file itself, whose
// children are the top statements, and a block's children sit right after it:
//
//	a = { b = 1 c = 2 } d = 3
//
//	0  the file    children 1, 4
//	1  a = { … }   children 2, 3
//	2  b = 1
//	3  c = 2
//	4  d = 3
//
// A reader holds a Statement and asks it: what its parts say, by Key, Value and those beside them,
// and what stands around it, by Children, Descendants, Ancestors and the Find methods. What Parse
// sees in a text the tree keeps, its comments and constants too, so no caller searches for them.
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
// Statement.Hash hashes a statement's tokens, so white space and comments change nothing.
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
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// A Tree is the parse of one text, with the text itself. It is not changed once Parse returns
// it, so it is safe to read from several goroutines.
type Tree struct {
	Text     string
	Comments []Span
	Errors   []ParseError
	Lines    Lines

	statements []Statement

	// constants holds the position of each @key = value among the statements.
	constants []int32
}

// File returns the statement that is the whole file.
func (t *Tree) File() *Statement { return &t.statements[0] }

// Len returns how many statements the tree has, the file among them.
func (t *Tree) Len() int { return len(t.statements) }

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

// LookupStatementAt returns the statement a range covers, and false where it covers none whole, as
// the range of a text that has changed since.
func (t *Tree) LookupStatementAt(textRange Range) (*Statement, bool) {
	statement := t.LocateStatement(ToOffset(t.Text, t.Lines, textRange.StartLine, textRange.StartColumn))

	return statement, !statement.IsFile() && ToRange(t.Text, t.Lines, statement.Span) == textRange
}

// LocateStatement returns the innermost statement that covers a byte offset, and the file where no
// other does.
func (t *Tree) LocateStatement(offset int) *Statement {
	// The last statement that starts at or before the offset is the deepest that can cover it.
	statement := &t.statements[sort.Search(len(t.statements)-1, func(i int) bool {
		return t.statements[i+1].Span.Start > offset
	})]

	for !statement.IsFile() && !statement.Span.Contains(offset) {
		statement = statement.Parent()
	}

	return statement
}

// FindConstant returns the @key = value that gives a constant its value, the last one written, and
// false where none does. The key is given with its @.
func (t *Tree) FindConstant(key string) (*Statement, bool) {
	for _, position := range slices.Backward(t.constants) {
		if constant := &t.statements[position]; constant.Key() == key {
			return constant, true
		}
	}

	return nil, false
}

// ListFolds returns the span of each block over more than one line, in the order they open.
func (t *Tree) ListFolds() []Span {
	var folds []Span
	for statement := range t.File().Descendants() {
		block := statement.BlockSpan
		if statement.IsBlock() && t.Lines.ToTextPosition(block.End).Line > t.Lines.ToTextPosition(block.Start).Line {
			folds = append(folds, block)
		}
	}

	return folds
}

// A Statement is one statement of a tree: a key, an operator and a value, a value alone, or a
// block with or without a tag. A part it does not write is an empty span and an empty text.
type Statement struct {
	// Position is the statement's place among those of its tree. The file's is 0.
	Position int32

	Span         Span
	KeySpan      Span // empty for a value alone
	OperatorSpan Span
	TagSpan      Span

	// ValueSpan is a single token's text, quotes and all, and BlockSpan runs from the opening brace
	// to the closing one. Each is empty where the statement writes the other.
	ValueSpan Span
	BlockSpan Span

	// KeyClass, TagClass and ValueClass are what each part is written as, TokenNone for a part
	// the statement does not write.
	KeyClass, TagClass, ValueClass TokenClass

	tree *Tree

	// parent is the position of the block that holds the statement, and last one past that of its
	// last descendant.
	parent, last int32
}

// Text returns the whole statement as it is written.
func (s *Statement) Text() string { return s.tree.TextAt(s.Span) }

// Inside returns what the statement's block holds as it is written, without its braces, and "" for
// a statement with no block.
func (s *Statement) Inside() string {
	return strings.TrimSuffix(strings.TrimPrefix(s.tree.TextAt(s.BlockSpan), "{"), "}")
}

// Key returns the statement's key as it is written, quotes and all.
func (s *Statement) Key() string { return s.tree.TextAt(s.KeySpan) }

// Operator returns the statement's operator.
func (s *Statement) Operator() string { return s.tree.TextAt(s.OperatorSpan) }

// Tag returns the statement's tag without quotes.
func (s *Statement) Tag() string { return s.tree.Unquoted(s.TagSpan) }

// Value returns the statement's plain value without quotes.
func (s *Statement) Value() string { return s.tree.Unquoted(s.ValueSpan) }

// UnquotedValueSpan returns where Value is written.
func (s *Statement) UnquotedValueSpan() Span { return s.tree.UnquotedSpan(s.ValueSpan) }

// IsFile reports whether the statement is the whole file.
func (s *Statement) IsFile() bool { return s.Position == 0 }

// IsBlock reports whether the statement's value is a block.
func (s *Statement) IsBlock() bool { return !s.BlockSpan.IsEmpty() }

// IsValueAlone reports whether the statement is a value alone, as a list's items are, and no
// block.
func (s *Statement) IsValueAlone() bool { return s.KeySpan.IsEmpty() && !s.IsBlock() }

// IsComparison reports whether the statement compares its key with its value, as >= does, and does
// not give it one, as = and ?= do.
func (s *Statement) IsComparison() bool {
	operator := s.Operator()

	return operator != "" && operator != "=" && operator != "?="
}

// Parent returns the statement whose block holds this one, the file for a top statement, and nil
// for the file.
func (s *Statement) Parent() *Statement {
	if s.IsFile() {
		return nil
	}

	return &s.tree.statements[s.parent]
}

// Ancestors yields the statements whose blocks this one is written in, the innermost first. The
// file is none of them.
func (s *Statement) Ancestors() iter.Seq[*Statement] {
	return func(yield func(*Statement) bool) {
		for position := s.parent; position > 0; position = s.tree.statements[position].parent {
			if !yield(&s.tree.statements[position]) {
				return
			}
		}
	}
}

// Children yields the statements written straight in the statement's block, in the order written.
func (s *Statement) Children() iter.Seq[*Statement] {
	return func(yield func(*Statement) bool) {
		// A child's last is where its next sibling starts.
		for child := s.Position + 1; child < s.last; child = s.tree.statements[child].last {
			if !yield(&s.tree.statements[child]) {
				return
			}
		}
	}
}

// ChildrenNamed yields the children with a key, in the order written.
func (s *Statement) ChildrenNamed(key string) iter.Seq[*Statement] {
	return func(yield func(*Statement) bool) {
		for child := range s.Children() {
			if child.Key() == key && !yield(child) {
				return
			}
		}
	}
}

// Descendants yields the statements written in the statement's block at any depth, in the order
// written.
func (s *Statement) Descendants() iter.Seq[*Statement] {
	return func(yield func(*Statement) bool) {
		for position := s.Position + 1; position < s.last; position++ {
			if !yield(&s.tree.statements[position]) {
				return
			}
		}
	}
}

// FindFirstChild returns the first child, and false where the statement has none.
func (s *Statement) FindFirstChild() (*Statement, bool) {
	for child := range s.Children() {
		return child, true
	}

	return nil, false
}

// FindChild returns the child with a key, and false where none has it. Where several have it, the
// last is returned, as the game keeps the last.
func (s *Statement) FindChild(key string) (*Statement, bool) {
	var found *Statement
	for child := range s.ChildrenNamed(key) {
		found = child
	}

	return found, found != nil
}

// FindChildValue returns the value of the child FindChild finds, and false where there is none or
// the key is "".
func (s *Statement) FindChildValue(key string) (string, bool) {
	child, ok := s.FindChild(key)
	if !ok || key == "" {
		return "", false
	}

	return child.Value(), true
}

// FindLead returns the value alone just before the statement in its block, as scripted_trigger is
// in scripted_trigger x = { }, and false where there is none.
func (s *Statement) FindLead() (*Statement, bool) {
	lead, ok := s.FindSiblingBefore()

	return lead, ok && lead.IsValueAlone()
}

// FindSiblingBefore returns the statement before this one in its block, and false for the first.
func (s *Statement) FindSiblingBefore() (*Statement, bool) {
	// The statement just above is the last one of the block before, or the block both are in.
	before := s.Position - 1
	for before > s.parent && s.tree.statements[before].parent != s.parent {
		before = s.tree.statements[before].parent
	}

	if before <= s.parent {
		return nil, false
	}

	return &s.tree.statements[before], true
}

// FindSiblingAfter returns the statement after this one in its block, and false for the last.
func (s *Statement) FindSiblingAfter() (*Statement, bool) {
	if s.last == s.tree.statements[s.parent].last {
		return nil, false
	}

	return &s.tree.statements[s.last], true
}

// ListConstants returns each @key = value above the statement that its text names, and those that
// these name in turn, in the order written. Of several with one key it is the last.
func (s *Statement) ListConstants() []*Statement {
	text := s.Text()

	var used []*Statement
	for _, position := range slices.Backward(s.tree.constants) {
		constant := &s.tree.statements[position]
		isListed := slices.ContainsFunc(used, func(other *Statement) bool { return other.Key() == constant.Key() })
		if isListed || constant.Span.End > s.Span.Start {
			continue
		}

		// An expression names a constant without its @, as @[half * 2] does.
		named := regexp.MustCompile(`@(\[[^\]]*\b)?` + regexp.QuoteMeta(constant.Key()[1:]) + `\b`)
		if named.MatchString(text) {
			text += constant.Text()
			used = append(used, constant)
		}
	}

	slices.Reverse(used)

	return used
}

// FindComment returns the comment lines just above the statement, each without its number signs,
// joined by newlines, and false where there are none. A comment after code on its line is not one
// of them.
func (s *Statement) FindComment() (string, bool) {
	t, start := s.tree, s.Span.Start
	line := t.Lines.ToTextPosition(start).Line
	after := sort.Search(len(t.Comments), func(i int) bool { return t.Comments[i].Start >= start })

	var lines []string
	for position := after - 1; position >= 0; position-- {
		comment := t.Comments[position]
		if t.Lines.ToTextPosition(comment.Start).Line != line-len(lines)-1 || !t.IsAlone(comment) {
			break
		}

		lines = append(lines, strings.TrimSpace(strings.TrimLeft(t.TextAt(comment), "#")))
	}

	slices.Reverse(lines)

	return strings.Join(lines, "\n"), len(lines) > 0
}

// Hash returns the hash of the statement's tokens after its key, with white space and comments left
// out. So a block laid out anew hashes the same, and so does a definition renamed with nothing else
// changed. The hash is the same in every run of the app.
func (s *Statement) Hash() uint64 {
	start := s.Span.Start
	if !s.KeySpan.IsEmpty() {
		start = s.KeySpan.End
	}

	text := s.tree.Text[start:s.Span.End]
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

// ResolveValueSpan returns the span from the statement's tag, value or block to its end, and an
// empty span where it writes none.
func (s *Statement) ResolveValueSpan() Span {
	for _, span := range []Span{s.TagSpan, s.ValueSpan, s.BlockSpan} {
		if !span.IsEmpty() {
			return Span{Start: span.Start, End: max(s.ValueSpan.End, s.BlockSpan.End)}
		}
	}

	return Span{}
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
