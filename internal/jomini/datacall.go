package jomini

import (
	"slices"
	"strings"
	"unicode"
)

// A DataCall is one data call, as Root.GetCharacter.GetName.
type DataCall struct {
	Steps []DataCallStep `json:"steps"`

	// Suffix is the text after |, as U or %, which says how the game shows the value, and "" where
	// there is none.
	Suffix string `json:"suffix,omitempty"`

	Span Span `json:"span"`
}

// ParseBracketed parses a data call between brackets, as [Root.GetName], and reports false where
// the text is none. The base is where the text starts in its file, and the spans are the file's.
func ParseBracketed(text string, base int) (DataCall, bool) {
	inner, opens := strings.CutPrefix(text, "[")
	inner, closes := strings.CutSuffix(inner, "]")
	if !opens || !closes {
		return DataCall{}, false
	}

	return ParseDataCall(inner, base+1)
}

// ParseDataCall parses a data call written without brackets, as ParseBracketed does.
func ParseDataCall(text string, base int) (DataCall, bool) {
	cursor := countSpaces(text, 0)
	dataCall := DataCall{Span: Span{Start: base + cursor}}

	for cursor < len(text) {
		step, end, ok := parseStep(text, base, cursor)
		if !ok {
			break
		}

		dataCall.Steps = append(dataCall.Steps, step)
		dataCall.Span.End = base + end
		cursor = end + countSpaces(text, end)

		if cursor < len(text) && text[cursor] == '|' {
			dataCall.Suffix = strings.TrimSpace(text[cursor+1:])
			dataCall.Span.End = base + len(text)

			break
		}

		if cursor >= len(text) || text[cursor] != '.' {
			break
		}

		cursor += 1 + countSpaces(text, cursor+1)
	}

	if len(dataCall.Steps) == 0 {
		return DataCall{}, false
	}

	return dataCall, true
}

// ReplaceArguments returns a data call with each step and each argument that names one of the
// given arguments replaced by it, as a macro's data call is filled in with the arguments it was
// given. A replaced step's spans are emptied, as they lie in another file. The given data call is
// not changed.
func ReplaceArguments(dataCall DataCall, arguments map[string]DataCallArgument) DataCall {
	var steps []DataCallStep
	for _, step := range dataCall.Steps {
		argument, ok := arguments[step.Text]

		switch {
		case ok && argument.DataCall != nil:
			steps = append(steps, argument.DataCall.Steps...)

		case ok:
			steps = append(steps, DataCallStep{Text: argument.Text, Span: argument.Span})

		default:
			step.Span = Span{}
			step.Arguments = slices.Clone(step.Arguments)
			for i, inner := range step.Arguments {
				step.Arguments[i] = replaceArgument(inner, arguments)
			}

			steps = append(steps, step)
		}
	}

	return DataCall{Steps: steps, Suffix: dataCall.Suffix}
}

func replaceArgument(argument DataCallArgument, arguments map[string]DataCallArgument) DataCallArgument {
	if given, ok := arguments[argument.Text]; ok && !argument.Quoted {
		return given
	}

	argument.Span = Span{}
	if argument.DataCall != nil {
		dataCall := ReplaceArguments(*argument.DataCall, arguments)
		argument.DataCall = &dataCall
	}

	return argument
}

// A DataCallStep is one step of a data call, as GetName.
type DataCallStep struct {
	Text      string             `json:"text"`
	Span      Span               `json:"span"`
	Arguments []DataCallArgument `json:"arguments,omitempty"`

	// Cast is the type before the step, as int_bool in (int_bool)GetPlayer.IsAlive, and "" where
	// there is none.
	Cast string `json:"cast,omitempty"`
}

// ParseParenthesized parses a text that is one key with one argument in parentheses, as
// opinion(scope:ruler), and reports false for any other. The base is where the text starts in its
// file, and the spans are the file's.
func ParseParenthesized(text string, base int) (DataCallStep, bool) {
	if !strings.HasSuffix(text, ")") {
		return DataCallStep{}, false
	}

	dataCall, ok := ParseDataCall(text, base)
	if !ok || len(dataCall.Steps) != 1 || len(dataCall.Steps[0].Arguments) != 1 || dataCall.Span.End != base+len(text) {
		return DataCallStep{}, false
	}

	return dataCall.Steps[0], true
}

// parseStep parses the step at the cursor. It returns the step and where it ends, and false where
// no step starts there.
func parseStep(text string, base, cursor int) (DataCallStep, int, bool) {
	var step DataCallStep
	if cursor < len(text) && text[cursor] == '(' {
		closing := strings.IndexByte(text[cursor:], ')')
		if closing < 0 {
			return DataCallStep{}, cursor, false
		}

		step.Cast = text[cursor+1 : cursor+closing]
		cursor += closing + 1
	}

	end := len(text) - len(strings.TrimLeftFunc(text[cursor:], isAlphanumericRune))
	if end == cursor {
		return DataCallStep{}, cursor, false
	}

	step.Text, step.Span = text[cursor:end], Span{Start: base + cursor, End: base + end}

	if end < len(text) && text[end] == '(' {
		spans, next := splitArguments(text, end)
		for _, span := range spans {
			if argument, ok := parseArgument(text, span, base); ok {
				step.Arguments = append(step.Arguments, argument)
			}
		}

		end = next
	}

	return step, end, true
}

// splitArguments splits the arguments in the parentheses that open at the cursor, one span each,
// and returns where the parentheses end. Ones never closed run to the end of the text.
func splitArguments(text string, cursor int) ([]Span, int) {
	var spans []Span
	depth, quoted, start := 0, false, cursor+1

	for i := cursor; i < len(text); i++ {
		switch letter := text[i]; {
		case letter == '\'':
			quoted = !quoted

		// Single quotes hide commas and parentheses.
		case quoted:

		case letter == '(':
			depth++

		case letter == ')' && depth > 1:
			depth--

		case letter == ')', letter == ',' && depth == 1:
			spans = append(spans, Span{Start: start, End: i})
			start = i + 1

			if letter == ')' {
				return spans, i + 1
			}
		}
	}

	return append(spans, Span{Start: start, End: len(text)}), len(text)
}

// A DataCallArgument is one argument of a data call's step.
type DataCallArgument struct {
	Text string `json:"text"`

	// Span is where the text is written, without any quotes.
	Span Span `json:"span"`

	Quoted bool `json:"quoted"`

	// DataCall is the nested data call, and nil for a text or a number.
	DataCall *DataCall `json:"dataCall,omitempty"`
}

// parseArgument parses one argument, and reports false for white space alone.
func parseArgument(text string, span Span, base int) (DataCallArgument, bool) {
	start := span.Start + countSpaces(text[:span.End], span.Start)
	written := strings.TrimRightFunc(text[start:span.End], unicode.IsSpace)
	if written == "" {
		return DataCallArgument{}, false
	}

	argument := DataCallArgument{Text: written, Span: Span{Start: base + start, End: base + start + len(written)}}
	quoted := len(written) >= 2 && written[0] == '\'' && written[len(written)-1] == '\''

	switch {
	case quoted:
		argument.Text, argument.Quoted = written[1:len(written)-1], true
		argument.Span = Span{Start: argument.Span.Start + 1, End: argument.Span.End - 1}

	case isNumber(written):

	default:
		if dataCall, ok := ParseDataCall(written, base+start); ok {
			argument.DataCall = &dataCall
		}
	}

	return argument, true
}

func countSpaces(text string, offset int) int {
	return len(text[offset:]) - len(strings.TrimLeftFunc(text[offset:], unicode.IsSpace))
}
