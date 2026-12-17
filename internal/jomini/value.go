package jomini

import (
	"path"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A TokenClass is what a key, a tag or a value is written as, read inside any quotes. The package
// comment says how each is written.
type TokenClass uint8

// The classes of a token, in the order Classify tries them but for TokenNone.
const (
	// TokenNone is a part a statement does not write, and an empty text.
	TokenNone TokenClass = iota

	TokenIdentifier
	TokenNumber
	TokenDate
	TokenEventID
	TokenChain
	TokenParenthesized
	TokenParameter
	TokenConstant
	TokenExpression
	TokenDataCall
	TokenText
)

// Classify returns what a text is written as, by the first rule of the package comment that fits.
func Classify(text string) TokenClass {
	switch {
	case text == "":
		return TokenNone
	case len(ListParameters(text, 0)) > 0:
		return TokenParameter
	case strings.HasPrefix(text, "@[") && strings.HasSuffix(text, "]"):
		return TokenExpression
	case strings.HasPrefix(text, "@") && Classify(text[1:]).IsIdentifier():
		return TokenConstant
	case strings.HasPrefix(text, "[") && strings.HasSuffix(text, "]"):
		return TokenDataCall
	case isNumber(text):
		return TokenNumber
	case isDate(text):
		return TokenDate
	case strings.TrimLeftFunc(text, isIdentifierRune) == "":
		return classifyIdentifier(text)
	}

	if _, ok := ParseParenthesized(text, 0); ok {
		return TokenParenthesized
	}

	return TokenText
}

// IsIdentifier reports whether the class is an identifier, a chain or an event id.
func (c TokenClass) IsIdentifier() bool {
	return c == TokenIdentifier || c == TokenChain || c == TokenEventID
}

// IsNumberKey reports whether the class is one that NumberKey stands for.
func (c TokenClass) IsNumberKey() bool {
	return c == TokenNumber || c == TokenDate
}

// isNumber reports whether a text is a number, with 0x values, a % and C floats as 3.0f.
func isNumber(text string) bool {
	if hex, ok := strings.CutPrefix(text, "0x"); ok {
		return hex != "" && strings.Trim(hex, "0123456789abcdefABCDEF") == ""
	}

	text = strings.TrimSuffix(text, "%")
	if text != "" && (text[0] == '-' || text[0] == '+') {
		text = text[1:]
	}

	whole, fraction, dotted := strings.Cut(text, ".")
	fraction = strings.TrimSuffix(fraction, "f")

	return isDigits(whole) && (!dotted || isDigits(fraction))
}

func isDate(text string) bool {
	_, ok := ParseGameDate(text)

	return ok
}

// classifyIdentifier returns an event id for a namespace, a dot and a number, as my_events.1, a
// chain for a text with a dot or a colon, and an identifier for any other.
func classifyIdentifier(text string) TokenClass {
	namespace, id, dotted := strings.Cut(text, ".")

	switch {
	case dotted && isAlphanumeric(namespace) && isDigits(id):
		return TokenEventID
	case strings.ContainsAny(text, ".:"):
		return TokenChain
	}

	return TokenIdentifier
}

// A GameDate is a date as the game writes one, as 1066.9.15.
type GameDate struct {
	Year  int `json:"year"`
	Month int `json:"month"`
	Day   int `json:"day"`
}

// ParseGameDate parses year.month.day, and reports false for a text of any other shape. A day not
// written is 0. Each part may be any number: IsValid says whether it is a day of a calendar.
func ParseGameDate(text string) (GameDate, bool) {
	text, negative := strings.CutPrefix(text, "-")
	parts := strings.Count(text, ".") + 1
	if parts < 2 || parts > 3 {
		return GameDate{}, false
	}

	var numbers [3]int
	for i := range parts {
		number, rest, _ := strings.Cut(text, ".")
		if !isDigits(number) {
			return GameDate{}, false
		}

		// The text is digits, so only a number past an int's range fails, and Atoi gives the
		// largest int for it.
		numbers[i], _ = strconv.Atoi(number)
		text = rest
	}

	date := GameDate{Year: numbers[0], Month: numbers[1], Day: numbers[2]}
	if negative {
		date.Year = -date.Year
	}

	return date, true
}

// IsValid reports whether the month is 1 to 12 and the day 0 to 31, where 0 is no day.
func (d GameDate) IsValid() bool {
	return d.Month >= 1 && d.Month <= 12 && d.Day >= 0 && d.Day <= 31
}

// A ChainStep is one step of a chain, as scope:x in scope:x.father.
type ChainStep struct {
	Span Span

	// Prefix and Key are the two sides of the first colon, as scope and x in scope:x. Both are
	// empty where either side has no text.
	Prefix Span
	Key    Span

	// Argument is the text in the step's parentheses, as scope:ruler in opinion(scope:ruler), and
	// empty for a step with none.
	Argument Span
}

// SplitChain returns the steps of a chain, as root and father of root.father. A dot in brackets or
// quotes splits nothing, and "" is one empty step. The base is where the text starts in its file,
// and the spans are the file's.
func SplitChain(text string, base int) []ChainStep {
	steps := make([]ChainStep, 0, strings.Count(text, ".")+1)
	start := 0
	for {
		step := ParseChainStep(text[start:], base+start)
		steps = append(steps, step)
		end := step.Span.End - base
		if end == len(text) {
			return steps
		}

		start = end + 1
	}
}

// ParseChainStep returns the first step of a chain, as root of root.father, as SplitChain splits
// it. The base is where the text starts in its file, and the spans are the file's.
func ParseChainStep(text string, base int) ChainStep {
	text = text[:countStep(text)]
	step := ChainStep{Span: Span{Start: base, End: base + len(text)}}

	// A colon inside the parentheses is the argument's own.
	head := text
	if open := strings.IndexByte(text, '('); open > 0 && strings.HasSuffix(text, ")") {
		step.Argument = Span{Start: base + open + 1, End: step.Span.End - 1}
		head = text[:open]
	}

	if prefix, key, ok := strings.Cut(head, ":"); ok && prefix != "" && key != "" {
		step.Prefix = Span{Start: base, End: base + len(prefix)}
		step.Key = Span{Start: step.Prefix.End + 1, End: step.Span.End}
	}

	return step
}

// countStep returns the length of the first step of a chain: to its first dot outside brackets and
// quotes, or to the end of the text.
func countStep(text string) int {
	depth, quoted := 0, false
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '"':
			quoted = !quoted
		case '[':
			depth++
		case ']':
			depth = max(depth-1, 0)
		case '.':
			if depth == 0 && !quoted {
				return i
			}
		}
	}

	return len(text)
}

// A Parameter is one parameter written in a text, as $AMOUNT$ or $AMOUNT|1$.
type Parameter struct {
	Span Span

	// Key is the parameter's key without the $, as AMOUNT.
	Key Span

	// Default is the text after the bar, as 1 in $AMOUNT|1$. It is empty without a bar, and in
	// $AMOUNT|$.
	Default Span
}

// ListParameters returns each parameter of a text, in the order written. A $ that starts none is
// read past. The base is where the text starts in its file, and the spans are the file's.
func ListParameters(text string, base int) []Parameter {
	var parameters []Parameter
	for cursor := 0; cursor < len(text); {
		start := strings.IndexByte(text[cursor:], '$')
		if start < 0 {
			break
		}

		start += cursor
		parameter, ok := parseParameter(text, start, base)
		if !ok {
			cursor = start + 1

			continue
		}

		parameters = append(parameters, parameter)
		cursor = parameter.Span.End - base
	}

	return parameters
}

// parseParameter parses the parameter whose $ is at an offset, and reports false where none is.
func parseParameter(text string, start, base int) (Parameter, bool) {
	end := len(text) - len(strings.TrimLeftFunc(text[start+1:], func(letter rune) bool {
		return isAlphanumericRune(letter) || letter == '%'
	}))
	if end == start+1 || end == len(text) {
		return Parameter{}, false
	}

	parameter := Parameter{Key: Span{Start: base + start + 1, End: base + end}}

	switch text[end] {
	case '$':
		parameter.Span = Span{Start: base + start, End: base + end + 1}

	case '|':
		closing := strings.IndexByte(text[end+1:], '$')
		if closing < 0 {
			return Parameter{}, false
		}

		parameter.Default = Span{Start: base + end + 1, End: base + end + 1 + closing}
		parameter.Span = Span{Start: base + start, End: parameter.Default.End + 1}

	default:
		return Parameter{}, false
	}

	return parameter, true
}

// NumberKey is the part of a key path that matches a key written as a number or a date, as
// random_list writes its keys.
const NumberKey = "<number>"

// MatchKeyPath reports whether the keys above a statement fit a key path: parts joined by /, each
// a glob, NumberKey, or ** for any depth. An empty path fits only the top of the file.
func MatchKeyPath(keyPath string, keys []string) bool {
	if keyPath == "" {
		return len(keys) == 0
	}

	return matchPathParts(keyPath, keys)
}

// matchPathParts reports whether the keys fit a key path of one part or more. A key path is matched
// at every value a file writes, so it is read in place, and a part with no glob is compared whole.
func matchPathParts(keyPath string, keys []string) bool {
	pathPart, rest, hasRest := strings.Cut(keyPath, "/")
	fitsRest := func(keys []string) bool {
		if !hasRest {
			return len(keys) == 0
		}

		return matchPathParts(rest, keys)
	}

	if pathPart == "**" {
		// what follows the only ** of a path fits the last keys alone, one key for each part
		if parts := strings.Count(rest, "/") + 1; hasRest && !strings.Contains(rest, "**") {
			return len(keys) >= parts && matchPathParts(rest, keys[len(keys)-parts:])
		}

		for skip := 0; skip <= len(keys); skip++ {
			if fitsRest(keys[skip:]) {
				return true
			}
		}

		return false
	}

	if len(keys) == 0 {
		return false
	}

	var fits bool
	switch {
	case pathPart == NumberKey:
		fits = Classify(keys[0]).IsNumberKey()
	case strings.ContainsAny(pathPart, `*?[\`):
		// Most keys do not end with the plain text a glob ends with, which is cheap to see. A
		// glob that is malformed fits no key, and its error says no more.
		if strings.HasSuffix(keys[0], pathPart[strings.LastIndexAny(pathPart, `*?]\`)+1:]) {
			fits, _ = path.Match(pathPart, keys[0])
		}
	default:
		fits = pathPart == keys[0]
	}

	return fits && fitsRest(keys[1:])
}

// ResolveNumber returns the number a span's text stands for: a number, a constant declared before
// it in the file, or an expression @[…] of them. It reports false for any other text, and for an
// expression it cannot work out, as one that divides by zero.
func (t *Tree) ResolveNumber(span Span) (float64, bool) {
	text := t.TextAt(span)
	if number, ok := ParseNumber(text); ok {
		return number, true
	}

	if Classify(text) == TokenConstant {
		return t.resolveConstant(text[1:], span.Start)
	}

	tokens := splitExpression(text, span.Start)
	if len(tokens) == 0 {
		return 0, false
	}

	number, cursor, ok := t.evaluate(tokens, 0, 1)

	return number, ok && cursor == len(tokens)
}

// ParseNumber parses a number as script writes one. It reports false for other text, a constant and
// an expression among it, which ResolveNumber reads, and for a number with a %.
func ParseNumber(text string) (float64, bool) {
	if !isNumber(text) {
		return 0, false
	}

	if strings.HasPrefix(text, "0x") {
		integer, err := strconv.ParseInt(text, 0, 64)

		return float64(integer), err == nil
	}

	number, err := strconv.ParseFloat(strings.TrimSuffix(text, "f"), 64)

	return number, err == nil
}

// resolveConstant returns the number of the last @key = value that ends at or before an offset,
// and false where there is none or its value is no number.
func (t *Tree) resolveConstant(key string, offset int) (float64, bool) {
	declared := "@" + key
	count := sort.Search(len(t.Statements), func(i int) bool { return t.Statements[i].Span.Start >= offset })

	for statement := count - 1; statement > 0; statement-- {
		current := t.Statements[statement]
		if current.Span.End <= offset && t.TextAt(current.Key) == declared && t.TextAt(current.Operator) == "=" {
			return t.ResolveNumber(current.Value)
		}
	}

	return 0, false
}

// ListConstants returns the span of each constant's key in an expression @[…], without its @. It
// returns nothing for a text that holds anything but numbers, keys, operators and brackets. The
// base is where the text starts in its file, and the spans are the file's.
func ListConstants(text string, base int) []Span {
	var spans []Span
	for _, span := range splitExpression(text, base) {
		token := text[span.Start-base : span.End-base]

		switch {
		// A number, an operator or a bracket names no constant.
		case isNumber(token), operatorWeight(token) > 0, token == "(", token == ")":
		case isAlphanumeric(token):
			spans = append(spans, span)
		default:
			return nil
		}
	}

	return spans
}

// splitExpression splits an expression @[…] into the spans of its tokens, with white space left
// out. It returns nothing for a text that is no expression.
func splitExpression(text string, base int) []Span {
	inner, ok := strings.CutPrefix(text, "@[")
	if !ok {
		return nil
	}

	inner, ok = strings.CutSuffix(inner, "]")
	if !ok {
		return nil
	}

	var tokens []Span
	for offset := 0; offset < len(inner); {
		rest := inner[offset:]
		first, length := utf8.DecodeRuneInString(rest)

		switch {
		case unicode.IsSpace(first):
			offset += length

			continue

		case first == '.' || unicode.IsDigit(first):
			length = len(rest) - len(strings.TrimLeft(rest, "0123456789."))

		case isAlphanumericRune(first):
			length = len(rest) - len(strings.TrimLeftFunc(rest, isAlphanumericRune))
		}

		start := base + len("@[") + offset
		tokens = append(tokens, Span{Start: start, End: start + length})
		offset += length
	}

	return tokens
}

// evaluate works out the expression from a token while its operators bind at least as tightly as
// the given weight. It returns the number and the index of the next token, and false for a part
// it cannot work out.
func (t *Tree) evaluate(tokens []Span, cursor, weight int) (float64, int, bool) {
	left, cursor, ok := t.evaluateOperand(tokens, cursor)

	for ok && cursor < len(tokens) {
		operator := t.TextAt(tokens[cursor])
		if operatorWeight(operator) < weight {
			break
		}

		var right float64
		right, cursor, ok = t.evaluate(tokens, cursor+1, operatorWeight(operator)+1)

		switch {
		// A part it cannot work out ends the loop.
		case !ok:
		case operator == "+":
			left += right
		case operator == "-":
			left -= right
		case operator == "*":
			left *= right
		case right == 0:
			ok = false
		default:
			left /= right
		}
	}

	return left, cursor, ok
}

// evaluateOperand works out the operand that starts at a token. It returns the number and the
// index of the next token.
func (t *Tree) evaluateOperand(tokens []Span, cursor int) (float64, int, bool) {
	if cursor >= len(tokens) {
		return 0, cursor, false
	}

	text := t.TextAt(tokens[cursor])
	switch text {
	case "-":
		number, next, ok := t.evaluateOperand(tokens, cursor+1)

		return -number, next, ok

	case "(":
		number, next, ok := t.evaluate(tokens, cursor+1, 1)
		if !ok || next >= len(tokens) || t.TextAt(tokens[next]) != ")" {
			return 0, next, false
		}

		return number, next + 1, true
	}

	if number, ok := ParseNumber(text); ok {
		return number, cursor + 1, true
	}

	number, ok := t.resolveConstant(text, tokens[0].Start)

	return number, cursor + 1, ok
}

// operatorWeight returns how tightly an operator of an expression binds, and 0 for a text that is
// none.
func operatorWeight(text string) int {
	switch text {
	case "+", "-":
		return 1
	case "*", "/":
		return 2
	}

	return 0
}

func isIdentifierRune(letter rune) bool {
	return letter >= utf8.RuneSelf || unicode.IsLetter(letter) || unicode.IsDigit(letter) ||
		strings.ContainsRune("_-.':|", letter)
}

func isDigits(text string) bool {
	return text != "" && strings.Trim(text, "0123456789") == ""
}

// isAlphanumeric reports whether a text is a run of ASCII letters, digits and underscores.
func isAlphanumeric(text string) bool {
	return text != "" && strings.TrimLeftFunc(text, isAlphanumericRune) == ""
}

func isAlphanumericRune(letter rune) bool {
	return letter < utf8.RuneSelf && (unicode.IsLetter(letter) || unicode.IsDigit(letter) || letter == '_')
}
