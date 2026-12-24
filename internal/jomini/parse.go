package jomini

import "strings"

// Parse reads a text into its tree. It never fails: a text that breaks the syntax gives the
// statements that could be read, and its parse errors in the tree's Errors.
func Parse(text string) *Tree {
	tokens, comments := lex(text)
	tree := &Tree{Text: text, Comments: comments, Lines: NewLines(text)}
	tree.statements = []Statement{{tree: tree, Span: Span{End: len(text)}}}

	(&parser{tree: tree, tokens: tokens}).parseStatements(0)
	tree.statements[0].last = int32(len(tree.statements))

	// A quoted text never closed runs to the end of the text, so only the last token can be one.
	if last := len(tokens) - 1; last >= 0 && text[tokens[last].span.Start] == '"' {
		if _, closed := countQuoted(text, tokens[last].span.Start); !closed {
			tree.Errors = append(tree.Errors, ParseError{ID: TextNotClosed, Damage: DamageMissing, Span: tokens[last].span})
		}
	}

	return tree
}

// A token is one piece of a text as the parser reads it.
type token struct {
	syntax syntax
	span   Span
}

// A syntax is what a token is to the parser. Zero is no token, past the end of the text.
type syntax uint8

const (
	// syntaxScalar is a key, a tag or a single value: a run of text, or a quoted text.
	syntaxScalar syntax = iota + 1

	syntaxOperator
	syntaxOpen
	syntaxClose
	syntaxComment
)

// lex splits a text into the tokens the parser reads and its comments, each in the order written.
func lex(text string) (tokens []token, comments []Span) {
	for i := 0; i < len(text); {
		letter := text[i]
		if isSeparator(letter) {
			i++

			continue
		}

		syntax, length := syntaxOperator, countOperator(text, i)
		switch {
		case letter == '{':
			syntax, length = syntaxOpen, 1
		case letter == '}':
			syntax, length = syntaxClose, 1
		case letter == '#':
			syntax, length = syntaxComment, countLine(text, i)
		case letter == '"':
			syntax = syntaxScalar
			length, _ = countQuoted(text, i)
		case length == 0:
			syntax, length = syntaxScalar, countScalar(text, i)
		}

		span := Span{Start: i, End: i + length}
		i = span.End
		if syntax == syntaxComment {
			comments = append(comments, span)

			continue
		}

		tokens = append(tokens, token{syntax: syntax, span: span})
	}

	return tokens, comments
}

func isSeparator(letter byte) bool {
	return letter <= ' ' || letter == ',' || letter == ';'
}

// countOperator returns the length of the operator at an offset, or 0 where none is there.
func countOperator(text string, offset int) int {
	letter, next := text[offset], byte(0)
	if offset+1 < len(text) {
		next = text[offset+1]
	}

	switch {
	case next == '=' && strings.IndexByte("=<>!?", letter) >= 0:
		return 2
	case letter == '=' || letter == '<' || letter == '>':
		return 1
	}

	return 0
}

// countLine returns the length from an offset to the end of its line, without the line ending.
func countLine(text string, offset int) int {
	if end := strings.IndexAny(text[offset:], "\r\n"); end >= 0 {
		return end
	}

	return len(text) - offset
}

// countQuoted returns the length of the quoted text that opens at an offset, and whether it is
// closed. One never closed runs to the end of the text.
func countQuoted(text string, offset int) (int, bool) {
	for i := offset + 1; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case '"':
			return i + 1 - offset, true
		}
	}

	return len(text) - offset, false
}

// countScalar returns the length of the run of text at an offset. A [ … ] inside it is part of it.
func countScalar(text string, offset int) int {
	end := offset
	for end < len(text) && !isScalarEnd(text, end) {
		if text[end] == '[' {
			end += CountBrackets(text, end)

			continue
		}

		end++
	}

	return end - offset
}

// isScalarEnd reports whether a run of text ends at an offset: at a separator, a brace, a # or an
// operator. A lone < or > ends nothing inside a run of text.
func isScalarEnd(text string, offset int) bool {
	letter := text[offset]

	return isSeparator(letter) || letter == '{' || letter == '}' || letter == '#' || letter == '=' ||
		countOperator(text, offset) == 2
}

// CountBrackets returns the length of the text in brackets that opens at an offset, to its
// matching ] or to the end of its line. Quotes are not read inside: the games' translations write
// unmatched ones, as ('recipient’) does.
func CountBrackets(text string, offset int) int {
	depth := 0
	for i := offset; i < len(text); i++ {
		switch text[i] {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return i + 1 - offset
			}
		case '\n', '\r':
			return i - offset
		}
	}

	return len(text) - offset
}

// A parser reads a text's tokens into its tree, one statement at a time.
type parser struct {
	tree   *Tree
	tokens []token
	cursor int // the next token to read
	depth  int // how many blocks are open at the cursor
}

// parseStatements reads the children of a statement, up to the brace that closes it. A closing
// brace at the top closes nothing, and is skipped.
func (p *parser) parseStatements(parent int32) {
	for p.cursor < len(p.tokens) {
		next := p.tokens[p.cursor]

		switch {
		case next.syntax == syntaxClose && parent > 0:
			return

		case next.syntax == syntaxClose:
			p.addError(BlockNotOpened, DamageUnexpected, next.span)
			p.cursor++

		// An operator with no key before it belongs to no statement.
		case next.syntax == syntaxOperator:
			p.cursor++

		default:
			p.parseStatement(parent)
		}
	}
}

// parseStatement reads one statement. A key and an operator with no value are an error at the
// operator.
func (p *parser) parseStatement(parent int32) {
	position := int32(len(p.tree.statements))
	first, second := p.peek(0), p.peek(1)
	p.tree.statements = append(p.tree.statements, Statement{
		tree: p.tree, Position: position, parent: parent, Span: Span{Start: first.span.Start},
	})

	keyed := first.syntax == syntaxScalar && second.syntax == syntaxOperator
	if keyed {
		p.tree.statements[position].KeySpan, p.tree.statements[position].OperatorSpan = first.span, second.span
		p.cursor += 2
	}

	p.parseValue(position)

	current := &p.tree.statements[position]
	if keyed && current.ResolveValueSpan().IsEmpty() {
		p.addError(MissingValue, DamageMissing, current.OperatorSpan)
	}

	current.KeyClass = Classify(p.tree.Unquoted(current.KeySpan))
	current.TagClass, current.ValueClass = Classify(current.Tag()), Classify(current.Value())
	if current.KeyClass == TokenConstant && current.Operator() == "=" {
		p.tree.constants = append(p.tree.constants, position)
	}

	current.last = int32(len(p.tree.statements))
	current.Span.End = p.tokens[p.cursor-1].span.End

	// A block never closed ends at the end of the text, past its last token.
	if current.IsBlock() {
		current.Span.End = current.BlockSpan.End
	}
}

// peek returns the token a number of tokens past the cursor, or no token past the end.
func (p *parser) peek(ahead int) token {
	if p.cursor+ahead >= len(p.tokens) {
		return token{}
	}

	return p.tokens[p.cursor+ahead]
}

// parseValue reads the value of the statement at a position from the cursor.
func (p *parser) parseValue(position int32) {
	first, second := p.peek(0), p.peek(1)
	current := &p.tree.statements[position]

	switch {
	// The end of the text or a closing brace leaves the value empty.
	case first.syntax == 0, first.syntax == syntaxClose:

	case first.syntax == syntaxOpen:
		p.parseBlock(position)

	// An operator written where a value goes is the value.
	case first.syntax == syntaxOperator:
		current.ValueSpan = first.span
		p.cursor++

	// A scalar before an operator is the next statement's key.
	case second.syntax == syntaxOperator:

	case second.syntax == syntaxOpen:
		current.TagSpan = first.span
		p.cursor++
		p.parseBlock(position)

	case second.syntax == syntaxScalar && p.tree.TextAt(first.span) == "list" && p.tree.Text[second.span.Start] == '"':
		current.TagSpan, current.ValueSpan = first.span, second.span
		p.cursor += 2

	default:
		current.ValueSpan = first.span
		p.cursor++
	}
}

// parseBlock reads the block that opens at the cursor, of the statement at a position. A block
// opened too deep is an error and skipped. One never closed is an error at its opening brace, and
// runs to the end of the text.
func (p *parser) parseBlock(position int32) {
	// The parser recurses once per level, and a Go stack overflow is fatal.
	const maxDepth = 1000

	open := p.tokens[p.cursor].span
	p.cursor++
	p.depth++

	switch {
	case p.depth > maxDepth:
		p.addError(DepthLimit, DamageLimit, open)
		p.skipBlock()
	default:
		p.parseStatements(position)
	}

	p.depth--

	if p.cursor < len(p.tokens) {
		p.tree.statements[position].BlockSpan = Span{Start: open.Start, End: p.tokens[p.cursor].span.End}
		p.cursor++

		return
	}

	p.tree.statements[position].BlockSpan = Span{Start: open.Start, End: len(p.tree.Text)}
	p.addError(BlockNotClosed, DamageMissing, open)
}

// skipBlock moves the cursor to the brace that closes the open block, or to the end.
func (p *parser) skipBlock() {
	for open := 1; p.cursor < len(p.tokens); p.cursor++ {
		switch p.tokens[p.cursor].syntax {
		case syntaxOpen:
			open++
		case syntaxClose:
			open--
			if open == 0 {
				return
			}
		}
	}
}

func (p *parser) addError(id ParseErrorID, damage Damage, span Span) {
	p.tree.Errors = append(p.tree.Errors, ParseError{ID: id, Damage: damage, Span: span})
}
