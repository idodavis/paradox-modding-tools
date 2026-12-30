// edit.go applies edits, formats a tree's text and builds line insertions.

package jomini

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// Edit is one change to a text: a span replaced by a text. An empty span
// inserts and an empty text deletes.
type Edit struct {
	Span Span   `json:"span"`
	Text string `json:"text"`
}

// Apply returns text with edits applied, returning an error if any edit
// overlaps another or reaches outside text.
func Apply(text string, edits []Edit) (string, error) {
	if len(edits) == 0 {
		return text, nil
	}

	sorted := slices.SortedStableFunc(slices.Values(edits), func(first, second Edit) int {
		return cmp.Or(cmp.Compare(first.Span.Start, second.Span.Start), cmp.Compare(first.Span.End, second.Span.End))
	})

	var result strings.Builder
	result.Grow(len(text))
	cursor := 0
	for _, edit := range sorted {
		if edit.Span.Start < cursor || edit.Span.End < edit.Span.Start || edit.Span.End > len(text) {
			return "", fmt.Errorf("edit %d:%d overlaps another or reaches past end", edit.Span.Start, edit.Span.End)
		}

		result.WriteString(text[cursor:edit.Span.Start])
		result.WriteString(edit.Text)
		cursor = edit.Span.End
	}

	result.WriteString(text[cursor:])

	return result.String(), nil
}

// ApplyEdits returns the text with the edits applied. It panics if two edits
// overlap.
func ApplyEdits(text string, edits []Edit) string {
	edits = slices.SortedStableFunc(slices.Values(edits), func(first, second Edit) int {
		return cmp.Or(cmp.Compare(first.Span.Start, second.Span.Start), cmp.Compare(first.Span.End, second.Span.End))
	})

	var result strings.Builder
	cursor := 0

	for _, edit := range edits {
		if edit.Span.Start < cursor {
			panic("jomini: edits overlap")
		}

		result.WriteString(text[cursor:edit.Span.Start])
		result.WriteString(edit.Text)
		cursor = edit.Span.End
	}

	result.WriteString(text[cursor:])

	return result.String()
}

// LineEnding returns the line ending a text uses: CRLF where it has one, else
// LF.
func LineEnding(text string) string {
	if strings.Contains(text, "\r\n") {
		return "\r\n"
	}

	return "\n"
}

// Format returns the edits that lay the tree's text out evenly: the given
// indentation per open block, one space between tokens, operators spaced as
// most are. An edit only replaces white space, so a comma stays.
func (t *Tree) Format(unit string) []Edit {
	gap, ending := t.operatorGap(), LineEnding(t.Src)

	var edits []Edit
	var before token
	end, depth := 0, 0

	space := func(start, stop int, text string) {
		if t.Src[start:stop] != text {
			edits = append(edits, Edit{Span: Span{Start: start, End: stop}, Text: text})
		}
	}

	for position, current := range t.listTokens() {
		// A closing brace is outside the block it closes.
		if current.class == tokenClassClose {
			depth--
		}

		spacing := t.Src[end:current.span.Start]
		switch {
		case strings.TrimSpace(spacing) != "":
		case strings.Contains(spacing, "\n"):
			space(end, current.span.Start, strings.Repeat(ending, strings.Count(spacing, "\n"))+strings.Repeat(unit, max(depth, 0)))
		case position == 0:
			space(end, current.span.Start, "")
		case current.class != tokenClassComment && (before.class == tokenClassOperator || current.class == tokenClassOperator):
			space(end, current.span.Start, gap)
		default:
			space(end, current.span.Start, " ")
		}

		before, end = current, current.span.End
		if current.class == tokenClassComment {
			space(current.span.Start+len(strings.TrimRightFunc(t.Text(current.span), unicode.IsSpace)), end, "")
		}

		if current.class == tokenClassOpen {
			depth++
		}
	}

	if rest := t.Src[end:]; strings.TrimSpace(rest) == "" {
		space(end, len(t.Src), strings.Repeat(ending, strings.Count(rest, "\n")))
	}

	return edits
}

// operatorGap returns the space around operators: none if most follow their
// key directly, else one space.
func (t *Tree) operatorGap() string {
	tight, operators := 0, 0

	for _, statement := range t.Statements {
		if statement.Op.IsEmpty() {
			continue
		}

		operators++
		if statement.Key.End == statement.Op.Start {
			tight++
		}
	}

	if tight > operators-tight {
		return ""
	}

	return " "
}

// listTokens returns the tokens of the statements and comments in text order.
// A block gives its two braces. Text no statement holds gives none.
func (t *Tree) listTokens() []token {
	var tokens []token

	for _, statement := range t.Statements {
		tokens = append(tokens,
			token{class: tokenClassScalar, span: statement.Key}, token{class: tokenClassOperator, span: statement.Op},
			token{class: tokenClassScalar, span: statement.Tag}, token{class: tokenClassScalar, span: statement.Value})

		if block := statement.Block; statement.IsBlock() {
			tokens = append(tokens,
				token{class: tokenClassOpen, span: Span{Start: block.Start, End: block.Start + 1}},
				token{class: tokenClassClose, span: Span{Start: block.End - 1, End: block.End}})
		}
	}

	for _, comment := range t.Comments {
		tokens = append(tokens, token{class: tokenClassComment, span: comment})
	}

	tokens = slices.DeleteFunc(tokens, func(current token) bool { return current.span.IsEmpty() })
	slices.SortStableFunc(tokens, func(first, second token) int { return cmp.Compare(first.span.Start, second.span.Start) })

	return tokens
}

// Indentation returns what one level of nesting is indented with. It returns
// "" if no statement is indented.
func (t *Tree) Indentation() string {
	for statement := int32(1); int(statement) < len(t.Statements); statement++ {
		start := t.Statements[statement].Span.Start
		indent := t.Src[t.Lines.LineSpan(t.Lines.ToPosition(start).Line).Start:start]

		depth := 0
		for parent := t.Statements[statement].Parent; parent > 0; parent = t.Statements[parent].Parent {
			depth++
		}

		if depth > 0 && indent != "" && strings.TrimSpace(indent) == "" {
			return indent[:len(indent)/depth]
		}
	}

	return ""
}

// IndentLines joins the lines, each indented by the given indent and one level
// per open brace above it. A level is the tree's indentation or a tab.
func (t *Tree) IndentLines(lines []string, indent string) string {
	unit, depth := cmp.Or(t.Indentation(), "\t"), 0
	indented := make([]string, len(lines))

	for position, line := range lines {
		levels := depth
		if strings.HasPrefix(line, "}") {
			levels--
		}

		depth += strings.Count(line, "{") - strings.Count(line, "}")
		indented[position] = indent + strings.Repeat(unit, max(levels, 0)) + line
	}

	return strings.Join(indented, LineEnding(t.Src))
}

// BuildInsertion returns the edit that adds the lines as a block's last
// statements, on the closing brace's line if other text precedes it there.
func (t *Tree) BuildInsertion(block int32, lines []string) Edit {
	closing := t.Statements[block].Block.End - 1
	row := t.Lines.LineSpan(t.Lines.ToPosition(closing).Line)

	if leading := t.Src[row.Start:closing]; strings.TrimSpace(leading) != "" {
		text := strings.Join(lines, " ") + " "
		if strings.TrimRight(leading, " \t") == leading {
			text = " " + text
		}

		return Edit{Span: Span{Start: closing, End: closing}, Text: text}
	}

	indent := t.Src[row.Start:closing] + cmp.Or(t.Indentation(), "\t")

	return Edit{Span: Span{Start: row.Start, End: row.Start}, Text: t.IndentLines(lines, indent) + LineEnding(t.Src)}
}

// Add returns an Edit appending text at the end of block, or at the end of the
// file when block is 0. It returns false when block has no closed braces or an
// inline comment would swallow the closing brace.
func (t *Tree) Add(block int32, text string) (Edit, bool) {
	ending := LineEnding(t.Src)
	addedLines := splitScriptLines(text)
	if block == 0 {
		if t.hasUnclosed(0) {
			return Edit{}, false
		}

		body := indentScriptLines(addedLines, "", ending) + ending
		end := len(t.Src)
		lastSpan := t.Lines.LineSpan(t.Lines.CountLines() - 1)
		if lastSpan.End > lastSpan.Start {
			body = ending + body
		}

		return Edit{Span: Span{Start: end, End: end}, Text: body}, true
	}

	if block < 0 || int(block) >= len(t.Statements) || !t.Statements[block].IsBlock() || t.hasUnclosed(block) {
		return Edit{}, false
	}

	closing := t.Statements[block].Block.End - 1
	row := t.Lines.LineSpan(t.Lines.ToPosition(closing).Line)
	leading := t.Src[row.Start:closing]
	if strings.TrimSpace(leading) != "" {
		if hasScriptComment(text) {
			return Edit{}, false
		}

		inline := strings.Join(addedLines, " ") + " "
		if strings.TrimRight(leading, " \t") == leading {
			inline = " " + inline
		}

		return Edit{Span: Span{Start: closing, End: closing}, Text: inline}, true
	}

	body := indentScriptLines(addedLines, leading+cmp.Or(t.Indentation(), "\t"), ending) + ending

	return Edit{Span: Span{Start: row.Start, End: row.Start}, Text: body}, true
}

// AddBefore returns an Edit inserting text before statement (above any
// attached standalone comment).
func (t *Tree) AddBefore(statement int32, text string) (Edit, bool) {
	return t.addBeside(statement, text, false)
}

// AddAfter returns an Edit inserting text after statement.
func (t *Tree) AddAfter(statement int32, text string) (Edit, bool) {
	if t.hasUnclosed(statement) {
		return Edit{}, false
	}

	return t.addBeside(statement, text, true)
}

// SetValue returns an Edit replacing statement's value (including any tag)
// with value, preserving outer quotes on plain quoted scalars when value does
// not begin with a quote.
func (t *Tree) SetValue(statement int32, value string) (Edit, bool) {
	if statement <= 0 || int(statement) >= len(t.Statements) || t.hasUnclosed(statement) {
		return Edit{}, false
	}

	cur := t.Statements[statement]
	span := cur.ResolveValueSpan()
	if span.IsEmpty() {
		return Edit{}, false
	}

	lineEnd := t.Lines.LineSpan(t.Lines.ToPosition(span.End).Line).End
	if hasScriptAfter(t.Src[span.End:lineEnd]) && endsWithComment(value) {
		return Edit{}, false
	}

	isQuotedScalar := cur.Tag.IsEmpty() && !cur.IsBlock() && strings.HasPrefix(t.Text(cur.Value), `"`)
	if isQuotedScalar && !strings.HasPrefix(value, `"`) {
		if strings.Contains(value, `"`) {
			return Edit{}, false
		}

		value = `"` + value + `"`
	}

	replaced := t.indentFromStmtLine(cur.Span.Start, value)

	return Edit{Span: span, Text: replaced}, true
}

// Replace returns an Edit replacing statement's Span with text while leaving
// any attached comment above statement untouched.
func (t *Tree) Replace(statement int32, text string) (Edit, bool) {
	if statement <= 0 || int(statement) >= len(t.Statements) {
		return Edit{}, false
	}

	cur := t.Statements[statement]
	lineEnd := t.Lines.LineSpan(t.Lines.ToPosition(cur.Span.End).Line).End
	if hasScriptAfter(t.Src[cur.Span.End:lineEnd]) && endsWithComment(text) {
		return Edit{}, false
	}

	replaced := t.indentFromStmtLine(cur.Span.Start, text)

	return Edit{Span: cur.Span, Text: replaced}, true
}

// Delete returns an Edit removing statement, its attached comment, and its
// lines when no other script shares them.
func (t *Tree) Delete(statement int32) (Edit, bool) {
	if statement <= 0 || int(statement) >= len(t.Statements) {
		return Edit{}, false
	}

	cur := t.Statements[statement]
	start, end := cur.Span.Start, cur.Span.End
	if comment := t.CommentSpan(statement); !comment.IsEmpty() {
		start = comment.Start
	}

	if t.hasOwnLines(start, end) {
		firstLine := t.Lines.ToPosition(start).Line
		lastLine := t.Lines.ToPosition(end).Line
		start = t.Lines.LineSpan(firstLine).Start
		end = t.Lines.LineSpan(lastLine).End
		if lastLine+1 < t.Lines.CountLines() {
			end = t.Lines.LineSpan(lastLine + 1).Start
		}
	}

	return Edit{Span: Span{Start: start, End: end}}, true
}

// Move returns two edits moving statement beside sibling target in the same
// parent block.
func (t *Tree) Move(statement, target int32) ([]Edit, bool) {
	if statement <= 0 || target <= 0 || statement == target ||
		int(statement) >= len(t.Statements) || int(target) >= len(t.Statements) {
		return nil, false
	}

	if t.Statements[statement].Parent != t.Statements[target].Parent || t.hasUnclosed(statement) {
		return nil, false
	}

	moved := t.dedentStmt(statement)
	var (
		added Edit
		ok    bool
	)
	if t.Statements[target].Span.Start > t.Statements[statement].Span.Start {
		added, ok = t.AddAfter(target, moved)
	} else {
		added, ok = t.AddBefore(target, moved)
	}

	if !ok {
		return nil, false
	}

	deleted, ok := t.Delete(statement)
	if !ok {
		return nil, false
	}

	return []Edit{deleted, added}, true
}

func (t *Tree) addBeside(statement int32, text string, after bool) (Edit, bool) {
	if statement <= 0 || int(statement) >= len(t.Statements) {
		return Edit{}, false
	}

	cur := t.Statements[statement]
	start, end := cur.Span.Start, cur.Span.End
	addedLines := splitScriptLines(text)
	comment := t.CommentSpan(statement)
	aboveComment := !after && !comment.IsEmpty()
	if !aboveComment && !t.hasOwnLines(start, end) {
		if hasScriptComment(text) {
			return Edit{}, false
		}

		joined := strings.Join(addedLines, " ")
		if after {
			return Edit{Span: Span{Start: end, End: end}, Text: " " + joined}, true
		}

		return Edit{Span: Span{Start: start, End: start}, Text: joined + " "}, true
	}

	ending := LineEnding(t.Src)
	lineStart := t.Lines.LineSpan(t.Lines.ToPosition(start).Line).Start
	body := indentScriptLines(addedLines, t.Src[lineStart:start], ending)
	if after {
		lineEnd := t.Lines.LineSpan(t.Lines.ToPosition(end).Line).End

		return Edit{Span: Span{Start: lineEnd, End: lineEnd}, Text: ending + body}, true
	}

	target := start
	if aboveComment {
		target = comment.Start
	}

	pos := t.Lines.LineSpan(t.Lines.ToPosition(target).Line).Start

	return Edit{Span: Span{Start: pos, End: pos}, Text: body + ending}, true
}

func (t *Tree) indentFromStmtLine(start int, text string) string {
	lineStart := t.Lines.LineSpan(t.Lines.ToPosition(start).Line).Start
	base := ""
	if strings.TrimSpace(t.Src[lineStart:start]) == "" {
		base = t.Src[lineStart:start]
	}

	replaced := indentScriptLines(splitScriptLines(text), base, LineEnding(t.Src))

	return strings.TrimPrefix(replaced, base)
}

func (t *Tree) dedentStmt(statement int32) string {
	cur := t.Statements[statement]
	start, end := cur.Span.Start, cur.Span.End
	if comment := t.CommentSpan(statement); !comment.IsEmpty() {
		start = comment.Start
	}

	if t.hasOwnLines(start, end) {
		lineEnd := t.Lines.LineSpan(t.Lines.ToPosition(end).Line).End
		if strings.TrimSpace(t.Src[end:lineEnd]) != "" {
			end = lineEnd
		}
	}

	lineStart := t.Lines.LineSpan(t.Lines.ToPosition(start).Line).Start
	base := ""
	if strings.TrimSpace(t.Src[lineStart:start]) == "" {
		base = t.Src[lineStart:start]
	}

	rawLines := splitScriptLines(t.Src[start:end])
	if base != "" {
		for i := 1; i < len(rawLines); i++ {
			rawLines[i] = strings.TrimPrefix(rawLines[i], base)
		}
	}

	return strings.Join(rawLines, "\n")
}

func (t *Tree) hasOwnLines(start, end int) bool {
	first := t.Lines.LineSpan(t.Lines.ToPosition(start).Line)
	last := t.Lines.LineSpan(t.Lines.ToPosition(end).Line)

	return strings.TrimSpace(t.Src[first.Start:start]) == "" && !hasScriptAfter(t.Src[end:last.End])
}

func (t *Tree) hasUnclosed(statement int32) bool {
	span := Span{Start: 0, End: len(t.Src)}
	if statement > 0 && int(statement) < len(t.Statements) {
		span = t.Statements[statement].Span
	}

	return slices.ContainsFunc(t.Diagnostics, func(d Diagnostic) bool {
		return d.Code == "unclosed-block" && span.Start <= d.Span.Start && d.Span.Start < span.End
	})
}

func hasScriptAfter(rest string) bool {
	trimmed := strings.TrimLeft(rest, " \t,;")

	return trimmed != "" && !strings.HasPrefix(trimmed, "#")
}

func hasScriptComment(text string) bool {
	return len(Parse(text).Comments) > 0
}

func endsWithComment(text string) bool {
	comments := Parse(text).Comments
	if len(comments) == 0 {
		return false
	}

	return comments[len(comments)-1].End == len(text)
}

func splitScriptLines(text string) []string {
	var lines []string
	start, quoted := 0, false
	for i := 0; i < len(text); i++ {
		if quoted {
			if text[i] == '\\' && i+1 < len(text) {
				i++

				continue
			}

			if text[i] == '"' {
				quoted = false
			}

			continue
		}

		if text[i] == '"' {
			quoted = true

			continue
		}

		if text[i] == '\r' || text[i] == '\n' {
			lines = append(lines, text[start:i])
			if text[i] == '\r' && i+1 < len(text) && text[i+1] == '\n' {
				i++
			}

			start = i + 1
		}
	}

	return append(lines, text[start:])
}

func indentScriptLines(lines []string, base, ending string) string {
	out := make([]string, len(lines))
	for i, line := range lines {
		if line != "" {
			out[i] = base + line
		}
	}

	return strings.Join(out, ending)
}
