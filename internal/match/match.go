// Package match finds the choices of a list that fit what a person typed, the best first, and the
// key that a misspelled one was meant to be. It knows nothing of the games or of what a choice is:
// a caller gives the texts a choice is found by, and its own rule for two that fit equally well.
package match

import (
	"cmp"
	"iter"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// Range is a matched span in a choice's text: 1-based lines and UTF-16 columns, end exclusive.
type Range struct {
	StartLine   int `json:"startLineNumber"`
	StartColumn int `json:"startColumn"`
	EndLine     int `json:"endLineNumber"`
	EndColumn   int `json:"endColumn"`
}

type byteSpan struct {
	start int
	end   int
}

// A Search is what a person typed, read once. The zero Search is nothing typed, which every choice
// fits.
type Search struct {
	terms []searchTerm
}

// A searchTerm is one piece of what is typed.
type searchTerm struct {
	text string // in lower case

	isQuoted bool // it must be there as written
	isStart  bool // it must begin the name
	isNot    bool // it must not be there
}

// ParseSearch returns the search that a typed text asks for: terms split at spaces, all of which
// must fit, in any case. A term in double quotes must be there as written, with its spaces. One
// after ^ must begin the name, and one after ! must not be there. A mark with nothing after it yet
// asks for nothing.
func ParseSearch(typed string) Search {
	var search Search
	rest := strings.TrimSpace(foldCase(typed))
	for rest != "" {
		var next searchTerm
		next, rest = parseTerm(rest)
		if next.text != "" {
			search.terms = append(search.terms, next)
		}

		rest = strings.TrimSpace(rest)
	}

	return search
}

// parseTerm returns the first term of a typed text, and the text after it. Quotes not closed yet
// hold all that follows.
func parseTerm(text string) (first searchTerm, rest string) {
	text, first.isNot = strings.CutPrefix(text, "!")
	text, first.isStart = strings.CutPrefix(text, "^")
	text, first.isQuoted = strings.CutPrefix(text, `"`)
	if first.isQuoted {
		first.text, rest, _ = strings.Cut(text, `"`)

		return first, rest
	}

	end := strings.IndexFunc(text, unicode.IsSpace)
	if end < 0 {
		end = len(text)
	}
	first.text = text[:end]

	return first, text[end:]
}

// A Fit is how well a choice fits a search: as well as the search's worst term does.
type Fit uint8

// The ways a term fits a text, the best last. A text's name is what follows its last slash.
const (
	FitInside Fit = iota + 1 // it is inside the text
	FitPrefix                // it begins a word of the text
	FitStart                 // it begins the name
	FitWhole                 // it is the whole name
)

// A Hit is a choice that fits a search.
type Hit[Choice any] struct {
	Choice Choice `json:"choice"`
	Fit    Fit    `json:"fit"`

	// Ranges holds where the search fits each of the choice's texts, in order and none overlapping.
	Ranges [][]Range `json:"ranges"`
}

// List returns up to a limit of the choices that fit a search, the best first: by their fit, then
// by the caller's compare, then the shortest. Where nothing is typed they are in compare's order
// alone. A nil compare tells none apart.
//
// listTexts gives the texts a choice is found by: its label, then any others. A term may fit any of
// them. The texts are read before the next call, so listTexts may give one slice each time.
func List[Choice any](
	search Search, choices iter.Seq[Choice], listTexts func(Choice) []string,
	compare func(choice, other Choice) int, limit int,
) []Hit[Choice] {
	type rankedChoice struct {
		choice Choice
		fit    Fit
		length int
	}

	compareRanked := func(ranked, other rankedChoice) int {
		order := cmp.Compare(other.fit, ranked.fit)
		if order == 0 && compare != nil {
			order = compare(ranked.choice, other.choice)
		}
		if order == 0 && len(search.terms) > 0 {
			order = cmp.Compare(ranked.length, other.length)
		}

		return order
	}

	// Sorted and trimmed each batch. After the first, a choice no better than the last one kept is
	// passed over, so a long list that nearly all fits is neither held nor sorted whole.
	const batch = 512
	var listed []rankedChoice
	isTrimmed := false
	trim := func() {
		slices.SortStableFunc(listed, compareRanked)
		isTrimmed = limit > 0 && len(listed) >= limit
		listed = listed[:min(len(listed), max(limit, 0))]
	}

	spans := &textSpans{}
	for choice := range choices {
		texts := listTexts(choice)
		fit := search.match(texts, spans)
		ranked := rankedChoice{choice: choice, fit: fit, length: len(texts[0])}
		if fit == 0 || isTrimmed && compareRanked(ranked, listed[limit-1]) >= 0 {
			continue
		}

		listed = append(listed, ranked)
		if len(listed) >= limit+batch {
			trim()
		}
	}
	trim()

	hits := make([]Hit[Choice], len(listed))
	for position, ranked := range listed {
		texts := listTexts(ranked.choice)
		search.match(texts, spans)
		hits[position] = Hit[Choice]{Choice: ranked.choice, Fit: ranked.fit, Ranges: spans.toRanges(texts)}
	}

	return hits
}

// textSpans hold where a search fits the texts of one choice, by the text's position. One is used
// for each choice in turn, so that a long list makes none of its own for each.
type textSpans struct {
	folded []string // the texts in lower case
	spans  [][]byteSpan
}

// reset empties the spans for the texts of the next choice.
func (t *textSpans) reset(texts []string) {
	t.folded = t.folded[:0]
	for position, text := range texts {
		t.folded = append(t.folded, foldCase(text))
		if position == len(t.spans) {
			t.spans = append(t.spans, nil)
		}
		t.spans[position] = t.spans[position][:0]
	}
}

// toRanges returns the ranges of the spans of each text, in order, with those that overlap as one.
func (t *textSpans) toRanges(texts []string) [][]Range {
	ranges := make([][]Range, len(texts))
	for position, text := range texts {
		spans := t.spans[position]
		slices.SortFunc(spans, func(span, other byteSpan) int { return cmp.Compare(span.start, other.start) })

		var merged []byteSpan
		for _, span := range spans {
			if last := len(merged) - 1; last >= 0 && span.start <= merged[last].end {
				merged[last].end = max(merged[last].end, span.end)
			} else {
				merged = append(merged, span)
			}
		}

		for _, span := range merged {
			startLine, startCol := offsetToPos(text, span.start)
			endLine, endCol := offsetToPos(text, span.end)
			ranges[position] = append(ranges[position], Range{
				StartLine:   startLine,
				StartColumn: startCol,
				EndLine:     endLine,
				EndColumn:   endCol,
			})
		}
	}

	return ranges
}

func offsetToPos(text string, offset int) (line, col int) {
	line, col = 1, 1
	offset = min(max(offset, 0), len(text))
	for i := 0; i < offset; {
		if text[i] == '\n' {
			line++
			col = 1
			i++

			continue
		}

		r, size := utf8.DecodeRuneInString(text[i:offset])
		col += utf16.RuneLen(r)
		i += size
	}

	return line, col
}

// Fits reports whether a text is one that the search asks for.
func (s Search) Fits(text string) bool {
	return s.match([]string{text}, &textSpans{}) > 0
}

// match returns how the search fits a choice's texts, with where in the given spans, and 0 where a
// term fits none of them or where one that must not be there does.
func (s Search) match(texts []string, spans *textSpans) Fit {
	spans.reset(texts)
	worst := FitWhole
	for _, term := range s.terms {
		top, topPosition, topSpans := Fit(0), 0, []byteSpan(nil)
		for position, folded := range spans.folded {
			fit, found := term.match(folded, spans.spans[position])
			if fit > top {
				top, topPosition, topSpans = fit, position, found
			}
		}

		switch {
		case (top == 0) != term.isNot:
			return 0
		case !term.isNot:
			worst, spans.spans[topPosition] = min(worst, top), topSpans
		}
	}

	return worst
}

// match returns how the term fits a text in lower case, with where added to the given spans, and 0
// where it does not.
func (t searchTerm) match(text string, spans []byteSpan) (Fit, []byteSpan) {
	addFrom := func(start int) []byteSpan {
		return append(spans, byteSpan{start: start, end: start + len(t.text)})
	}

	nameStart := strings.LastIndexByte(text, '/') + 1
	switch name := text[nameStart:]; {
	case name == t.text:
		return FitWhole, addFrom(nameStart)
	case strings.HasPrefix(name, t.text):
		return FitStart, addFrom(nameStart)
	case t.isStart:
		return 0, nil
	}

	// The last place of each is taken, since a path's name is its last part.
	prefix, inside := -1, -1
	for next := strings.Index(text, t.text); next >= 0; next = strings.Index(text[inside+1:], t.text) {
		inside += 1 + next
		if before, _ := utf8.DecodeLastRuneInString(text[:inside]); inside == 0 || isSeparator(before) {
			prefix = inside
		}
	}

	switch {
	case prefix >= 0:
		return FitPrefix, addFrom(prefix)
	case inside >= 0:
		return FitInside, addFrom(inside)
	}

	return 0, nil
}

// foldCase returns a text in lower case, and as it is where that has another length, so that a span
// of one is a span of the other.
func foldCase(text string) string {
	if folded := strings.ToLower(text); len(folded) == len(text) {
		return folded
	}

	return text
}

func isSeparator(letter rune) bool { return !unicode.IsLetter(letter) && !unicode.IsDigit(letter) }

// FindGuess returns the key that a misspelled one was most likely meant to be, and false where none
// is near enough or several are equally near. Letters added, left out, replaced and swapped with
// the next are edits, and case is none.
//
// How many edits a key may be away grows with the length of the words that differ, since the words
// two keys share tell nothing of how near they are: STATE_ESTONIA and STATE_ISTRIA differ in three
// letters of seven. Two keys with other digits are never one misspelled, as two characters are not.
func FindGuess(key string, keys iter.Seq[string]) (string, bool) {
	const maxEdits = 3

	folded := foldCase(key)
	guess, minEdits, isShared := "", maxEdits, false
	for other := range keys {
		edits, ok := countEdits(folded, foldCase(other), minEdits)
		if !ok || other == key || other == guess {
			continue
		}

		isShared = guess != "" && edits == minEdits
		guess, minEdits = other, edits
	}

	// Judged last: where the nearest key cannot be meant, one further away is no better.
	if guess == "" || isShared || !isEditedKey(folded, foldCase(guess), minEdits) {
		return "", false
	}

	return guess, true
}

// countEdits returns how many edits make one text of another, and false where it takes more than a
// limit.
func countEdits(text, other string, limit int) (int, bool) {
	for edits := range limit + 1 {
		if isEditOf(text, other, edits) {
			return edits, true
		}
	}

	return 0, false
}

// isEditOf reports whether a number of edits is enough to make one text of another.
func isEditOf(text, other string, edits int) bool {
	if max(len(text)-len(other), len(other)-len(text)) > edits {
		return false
	}

	for text != "" && other != "" && text[0] == other[0] {
		text, other = text[1:], other[1:]
	}

	switch {
	case text == "" || other == "":
		return len(text)+len(other) <= edits
	case edits == 0:
		return false
	}

	isReordered := len(text) > 1 && len(other) > 1 && text[0] == other[1] && text[1] == other[0]

	return isReordered && isEditOf(text[2:], other[2:], edits-1) || isEditOf(text[1:], other[1:], edits-1) ||
		isEditOf(text[1:], other, edits-1) || isEditOf(text, other[1:], edits-1)
}

// isEditedKey reports whether a key may be another one misspelled by a number of edits: their
// digits are the same, and the key's own words are long enough for that many.
func isEditedKey(key, other string, edits int) bool {
	const lettersPerEdit = 4

	toNumbers := func(text string) string {
		return strings.Map(func(letter rune) rune {
			if unicode.IsDigit(letter) {
				return letter
			}

			return -1
		}, text)
	}

	return toNumbers(key) == toNumbers(other) && edits*lettersPerEdit <= countOwnLetters(key, other)
}

// countOwnLetters returns the length of a key's words, without those it begins and ends with as the
// other does.
func countOwnLetters(key, other string) int {
	letters, others := strings.FieldsFunc(key, isSeparator), strings.FieldsFunc(other, isSeparator)
	for len(letters) > 0 && len(others) > 0 && letters[0] == others[0] {
		letters, others = letters[1:], others[1:]
	}
	for len(letters) > 0 && len(others) > 0 && letters[len(letters)-1] == others[len(others)-1] {
		letters, others = letters[:len(letters)-1], others[:len(others)-1]
	}

	return len(strings.Join(letters, ""))
}
