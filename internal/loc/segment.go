package loc

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"paradox-modding-tools/internal/jomini"
)

// A SegmentClass is what a segment of a text is. The package comment says how each is written.
type SegmentClass uint8

// The classes of a segment.
const (
	SegmentPlain SegmentClass = iota + 1
	SegmentKey
	SegmentDataCall
	SegmentFormat
	SegmentIcon
	SegmentLineBreak
)

// A Segment is one piece of a localization's text.
type Segment struct {
	SegmentClass SegmentClass `json:"segmentClass"`

	// Text is the piece without its markers: "" for a line break and for the end of a format.
	Text string `json:"text"`

	// Span runs over the markers too, and TextSpan over the Text alone.
	Span     jomini.Span `json:"span"`
	TextSpan jomini.Span `json:"textSpan"`

	// DataCall is the data call of a data call's segment, and nil where its text is none, as in
	// ['x'].
	DataCall *jomini.DataCall `json:"-"`
}

// ParseSegments splits a localization's text into its segments, in order. The base is where the
// text starts in its file, and the spans are the file's. A format's segment is followed by those
// of the data calls and keys in its name.
func ParseSegments(text string, base int) []Segment {
	var segments []Segment
	plain := 0
	for i := 0; i < len(text); {
		opening := parseOpening(text, i, base)
		if opening == nil {
			i++

			continue
		}

		if plain < i {
			segments = append(segments, makePlain(text, plain, i, base))
		}

		segments = append(segments, opening...)
		i = opening[0].Span.End - base
		plain = i
	}

	if plain < len(text) {
		segments = append(segments, makePlain(text, plain, len(text), base))
	}

	return segments
}

// ListKeys returns the keys a segment writes, each as a segment of its own: a key's, each name of
// a format such as #bold;italic, the keys inside a data call, and an icon's where no parameter
// makes part of it. An icon may take a value after its key, @aptitude:4!. A format that takes one
// is the game's own and has no key: #size:20.
func ListKeys(segment Segment) []Segment {
	switch segment.SegmentClass {
	case SegmentKey:
		return []Segment{segment}

	case SegmentIcon:
		segment.Text, _, _ = strings.Cut(segment.Text, ":")
		segment.TextSpan.End = segment.TextSpan.Start + len(segment.Text)
		if jomini.Classify(segment.Text).IsIdentifier() {
			return []Segment{segment}
		}

	case SegmentFormat:
		var keys []Segment
		start := segment.TextSpan.Start
		for key := range strings.SplitSeq(segment.Text, ";") {
			if !strings.Contains(key, ":") && jomini.Classify(key).IsIdentifier() {
				span := jomini.Span{Start: start, End: start + len(key)}
				keys = append(keys, Segment{SegmentClass: SegmentFormat, Text: key, Span: span, TextSpan: span})
			}

			start += len(key) + 1
		}

		return keys

	case SegmentDataCall:
		keys := ParseSegments(segment.Text, segment.TextSpan.Start)

		return slices.DeleteFunc(keys, func(key Segment) bool { return key.SegmentClass != SegmentKey })
	}

	return nil
}

// ToPlain returns the text a player reads of the segments this package can say alone: the plain
// segments, with each line break as a newline.
func ToPlain(segments []Segment) string {
	var plain strings.Builder
	for _, segment := range segments {
		switch segment.SegmentClass {
		case SegmentPlain:
			plain.WriteString(segment.Text)
		case SegmentLineBreak:
			plain.WriteByte('\n')
		}
	}

	return plain.String()
}

// listSegmentErrors returns a parse error for each mistake in the plain segments that leaves the
// text short of what its writer meant: a data call never closed on its line, and a format ended
// with #. or #, where the game ends one with #!.
func listSegmentErrors(segments []Segment) []jomini.ParseError {
	var errors []jomini.ParseError
	for _, segment := range segments {
		if segment.SegmentClass != SegmentPlain {
			continue
		}

		for offset := 0; offset < len(segment.Text); offset++ {
			marker := strings.IndexAny(segment.Text[offset:], "[#")
			if marker < 0 {
				break
			}

			offset += marker
			start, rest := segment.Span.Start+offset, segment.Text[offset:]
			switch {
			case rest[0] == '[' && isDataCallStart(rest[1:]):
				span := jomini.Span{Start: start, End: start + 1}
				errors = append(errors, jomini.ParseError{ID: DataCallNotClosed, Damage: jomini.DamageMissing, Span: span})
			case strings.HasPrefix(rest, "#.") || strings.HasPrefix(rest, "#,"):
				span := jomini.Span{Start: start, End: start + 2}
				errors = append(errors, jomini.ParseError{ID: WrongFormatEnd, Damage: jomini.DamageUnexpected, Span: span})
			}
		}
	}

	return errors
}

// parseOpening parses the segment whose marker is at an offset, followed by the segments in a
// format's name. It returns nil where no segment opens there.
func parseOpening(text string, start, base int) []Segment {
	segment := Segment{Span: jomini.Span{Start: base + start}}
	opening := 1
	switch text[start] {
	case '\\':
		if !strings.HasPrefix(text[start:], `\n`) {
			return nil
		}

		segment.SegmentClass, segment.Span.End, opening = SegmentLineBreak, base+start+2, 2

	case '$':
		closing, ok := findClosing(text, start, '$')
		if !ok || strings.HasPrefix(text[start+1:], "|") {
			return nil
		}

		// The format after a key's | is no part of the key.
		segment.Text, _, _ = strings.Cut(text[start+1:closing], "|")
		segment.SegmentClass, segment.Span.End = SegmentKey, base+closing+1

	case '[':
		end, ok := findDataCallEnd(text, start)
		if !ok {
			return nil
		}

		segment.SegmentClass, segment.Text, segment.Span.End = SegmentDataCall, text[start+1:end-1], base+end
		if dataCall, ok := jomini.ParseBracketed(text[start:end], base+start); ok {
			segment.DataCall = &dataCall
		}

	case '#':
		return parseFormat(text, start, base)

	case '@':
		closing, ok := findClosing(text, start, '!')
		if !ok {
			return nil
		}

		segment.SegmentClass, segment.Text, segment.Span.End = SegmentIcon, text[start+1:closing], base+closing+1

	default:
		return nil
	}

	textStart := base + start + opening
	segment.TextSpan = jomini.Span{Start: textStart, End: textStart + len(segment.Text)}

	return []Segment{segment}
}

// findClosing returns the offset of the next closing marker after the one at the start, and false
// where there is none, or where the text between them is empty or holds white space.
func findClosing(text string, start int, closing byte) (int, bool) {
	length := strings.IndexByte(text[start+1:], closing)
	if length <= 0 || strings.IndexFunc(text[start+1:start+1+length], unicode.IsSpace) >= 0 {
		return 0, false
	}

	return start + 1 + length, true
}

// findDataCallEnd returns the offset past the ] that closes the [ at the start, and false where
// it is not closed on its line or holds only white space.
func findDataCallEnd(text string, start int) (int, bool) {
	end := start + jomini.CountBrackets(text, start)
	if end-start < 2 || text[end-1] != ']' || strings.TrimSpace(text[start+1:end-1]) == "" {
		return 0, false
	}

	return end, true
}

// parseFormat parses the format at a #, with the segments of the data calls and keys in its name,
// or the end of a format: #!, or a # that ends the text. It returns nil where a . or a , follows
// the #, as the game writes no format so.
func parseFormat(text string, start, base int) []Segment {
	if strings.HasPrefix(text[start:], "#!") || start+1 == len(text) {
		end := base + min(start+2, len(text))

		return []Segment{{
			SegmentClass: SegmentFormat,
			Span:         jomini.Span{Start: base + start, End: end},
			TextSpan:     jomini.Span{Start: end, End: end},
		}}
	}

	end := start + 1 + countFormat(text, start+1)
	if end == start+1 || strings.ContainsAny(text[start+1:start+2], ".,") {
		return nil
	}

	// The white space that ends a format's name belongs to its segment.
	_, width := utf8.DecodeRuneInString(text[end:])
	format := Segment{
		SegmentClass: SegmentFormat,
		Text:         text[start+1 : end],
		Span:         jomini.Span{Start: base + start, End: base + end + width},
		TextSpan:     jomini.Span{Start: base + start + 1, End: base + end},
	}

	nested := ParseSegments(format.Text, base+start+1)
	nested = slices.DeleteFunc(nested, func(segment Segment) bool { return segment.SegmentClass == SegmentPlain })

	return append([]Segment{format}, nested...)
}

// countFormat returns the length of the format's name that starts at an offset: to its first
// white space outside a data call or a key, or to the end of the text.
func countFormat(text string, start int) int {
	for i := start; i < len(text); {
		letter, size := utf8.DecodeRuneInString(text[i:])
		if unicode.IsSpace(letter) {
			return i - start
		}

		next := i + size
		switch letter {
		case '[':
			if end, ok := findDataCallEnd(text, i); ok {
				next = end
			}
		case '$':
			if closing, ok := findClosing(text, i, '$'); ok {
				next = closing + 1
			}
		}

		i = next
	}

	return len(text) - start
}

func makePlain(text string, start, end, base int) Segment {
	span := jomini.Span{Start: base + start, End: base + end}

	return Segment{SegmentClass: SegmentPlain, Text: text[start:end], Span: span, TextSpan: span}
}

// isDataCallStart reports whether the text after a [ starts as a data call does, so that a lone
// [ in a sentence is no error.
func isDataCallStart(text string) bool {
	first, _ := utf8.DecodeRuneInString(text)

	return text != "" && (unicode.IsLetter(first) || strings.ContainsRune("_([", first))
}
