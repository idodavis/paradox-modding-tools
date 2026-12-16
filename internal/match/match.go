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
	"unicode/utf8"

	"paradox-modding-tools/internal/jomini"
)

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
	FitLetters Fit = iota + 1 // the text has its letters in order, with others between
	FitInside                 // it is inside the text
	FitPrefix                 // it begins a word of the text
	FitStart                  // it begins the name
	FitWhole                  // it is the whole name
)

// A Hit is a choice that fits a search.
type Hit[Choice any] struct {
	Choice Choice `json:"choice"`
	Fit    Fit    `json:"fit"`

	// Ranges holds where the search fits each of the choice's texts, in order and none overlapping.
	Ranges [][]jomini.Range `json:"ranges"`
}

// List returns up to a limit of the choices that fit a search, the best first: by their fit, then
// by how few stretches of text they fit in, then by the caller's compare, then the shortest. Where
// nothing is typed they are in compare's order alone. A nil compare tells none apart.
//
// listTexts gives the texts a choice is found by: its label, then any others. A term may fit any of
// them, and a term's letters may stand apart in the label alone, since a long text has the letters
// of nearly any word. The texts are read before the next call, so listTexts may give one slice each
// time.
func List[Choice any](
	search Search, choices iter.Seq[Choice], listTexts func(Choice) []string,
	compare func(choice, other Choice) int, limit int,
) []Hit[Choice] {
	type rankedChoice struct {
		choice            Choice
		fit               Fit
		spanCount, length int
	}

	compareRanked := func(ranked, other rankedChoice) int {
		order := cmp.Or(cmp.Compare(other.fit, ranked.fit), cmp.Compare(ranked.spanCount, other.spanCount))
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
		ranked := rankedChoice{choice: choice, fit: fit, spanCount: spans.count(), length: len(texts[0])}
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
	spans  [][]jomini.Span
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

func (t *textSpans) count() int {
	count := 0
	for position := range t.folded {
		count += len(t.spans[position])
	}

	return count
}

// toRanges returns the ranges of the spans of each text, in order, with those that overlap as one.
func (t *textSpans) toRanges(texts []string) [][]jomini.Range {
	ranges := make([][]jomini.Range, len(texts))
	for position, text := range texts {
		spans := t.spans[position]
		slices.SortFunc(spans, func(span, other jomini.Span) int { return cmp.Compare(span.Start, other.Start) })

		var merged []jomini.Span
		for _, span := range spans {
			if last := len(merged) - 1; last >= 0 && span.Start <= merged[last].End {
				merged[last].End = max(merged[last].End, span.End)
			} else {
				merged = append(merged, span)
			}
		}

		lines := jomini.NewLines(text)
		for _, span := range merged {
			ranges[position] = append(ranges[position], jomini.ToRange(text, lines, span))
		}
	}

	return ranges
}

// match returns how the search fits a choice's texts, with where in the given spans, and 0 where a
// term fits none of them or where one that must not be there does.
func (s Search) match(texts []string, spans *textSpans) Fit {
	spans.reset(texts)
	worst := FitWhole
	for _, term := range s.terms {
		top, topPosition, topSpans := Fit(0), 0, []jomini.Span(nil)
		for position, folded := range spans.folded {
			fit, found := term.match(folded, position == 0, spans.spans[position])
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
func (t searchTerm) match(text string, isLabel bool, spans []jomini.Span) (Fit, []jomini.Span) {
	addFrom := func(start int) []jomini.Span {
		return append(spans, jomini.Span{Start: start, End: start + len(t.text)})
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
	case !isLabel || t.isQuoted || t.isNot:
		return 0, nil
	}

	return addLetters(text, t.text, spans)
}

// addLetters adds the spans of a text that hold the given letters in order, and returns 0 where it
// does not have them. Of several places it takes the one that begins last.
func addLetters(text, letters string, spans []jomini.Span) (Fit, []jomini.Span) {
	start := len(text)
	for rest := letters; rest != ""; {
		_, size := utf8.DecodeLastRuneInString(rest)
		start = strings.LastIndex(text[:start], rest[len(rest)-size:])
		if start < 0 {
			return 0, nil
		}

		rest = rest[:len(rest)-size]
	}

	// Read again from there, so that the last letters are the nearest and not the text's last.
	first := len(spans)
	for offset, rest := start, letters; rest != ""; {
		_, size := utf8.DecodeRuneInString(rest)
		offset += strings.Index(text[offset:], rest[:size])
		if last := len(spans) - 1; last >= first && spans[last].End == offset {
			spans[last].End += size
		} else {
			spans = append(spans, jomini.Span{Start: offset, End: offset + size})
		}

		offset, rest = offset+size, rest[size:]
	}

	return FitLetters, spans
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
