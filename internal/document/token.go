package document

import (
	"cmp"

	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/schema"
)

// A Category is what a word of a file is, by which an editor colors it. Comments, quoted text,
// operators and braces have none: an editor tells those by itself. The zero Category is none.
type Category uint8

const (
	// CategoryKeyword is a word the dumps list whose block holds script, as if, limit and
	// every_vassal.
	CategoryKeyword Category = iota + 1

	// CategoryCommand is any other effect or trigger.
	CategoryCommand

	// CategoryLink leads to a scope: an event target, a chain, a saved scope.
	CategoryLink

	// CategoryField is a key of the block it is written in, and a key no source tells of.
	CategoryField

	// CategoryDefinition is a key where it is defined.
	CategoryDefinition

	// CategoryReference is a key where it is named.
	CategoryReference

	// CategoryParameter is a parameter, as $NAME$, and a key a text takes another text by.
	CategoryParameter

	// CategoryConstant is a script variable, as @name, and what is worked out from some, as
	// @[name * 2].
	CategoryConstant

	// CategoryCall is a key a definition of script makes, as a scripted effect's, and a data call,
	// as [GetName].
	CategoryCall

	// CategoryChoice is one of the words a field takes, as low in tax_level = low.
	CategoryChoice

	// CategoryNumber is a number, a date, and yes or no.
	CategoryNumber

	// CategoryFormat is a format of a text, as #bold.
	CategoryFormat

	// CategoryIcon is an icon in a text, as @gold_icon!.
	CategoryIcon
)

// A Token is one word of a file with what it is.
type Token struct {
	Range    jomini.Range `json:"range"`
	Category Category     `json:"category"`
}

// statementCategories are the categories the walk decided for the key of a statement and for its
// plain value, each none where it decided nothing.
type statementCategories struct{ key, value Category }

// ListTokens returns each word that begins on the lines from first to last, as an editor counts
// them, with what it is, in the order written and none over another. A word is a definition
// where the file defines it there; else what the walk decided of it; else a reference where it
// names a definition; else what its writing tells, as a number's does. A key that nothing tells
// of is a field, and a value that nothing tells of is no token.
func (d *Document) ListTokens(first, last int) []Token {
	roles := map[jomini.Range]string{}
	for _, occurrence := range d.Occurrences {
		if at := occurrence.Site.Range; at.StartLine >= first && at.StartLine <= last {
			roles[at] = occurrence.Role
		}
	}

	var tokens []Token
	add := func(textRange jomini.Range, decided, written Category) {
		category := cmp.Or(decided, written)
		switch role := roles[textRange]; {
		case role == RoleDefines || role == RoleLocalizes:
			category = CategoryDefinition
		case role == RoleRefers && decided == 0:
			category = CategoryReference
		}

		// An editor colors a word on one line alone. A word written inside another, as a key in a
		// format's name, is left to the one around it.
		isWord := textRange.StartLine == textRange.EndLine && textRange.StartColumn < textRange.EndColumn
		isInside := len(tokens) > 0 && tokens[len(tokens)-1].Range.EndLine == textRange.StartLine &&
			tokens[len(tokens)-1].Range.EndColumn > textRange.StartColumn
		if category != 0 && isWord && !isInside {
			tokens = append(tokens, Token{Range: textRange, Category: category})
		}
	}

	text, lines := d.Text.Text, d.SplitLines()
	first, last = max(first, 1), min(last, lines.Count())
	if first > last {
		return nil
	}

	bounds := jomini.Span{Start: lines.Span(first - 1).Start, End: lines.Span(last-1).End + 1}
	if d.Tree == nil {
		for line := first; line <= last; line++ {
			span := lines.Span(line - 1)
			localization, _ := loc.ParseLocalization(text[span.Start:span.End], span.Start)
			add(jomini.ToRange(text, lines, localization.KeySpan), 0, 0)
			for _, segment := range localization.Segments {
				add(jomini.ToRange(text, lines, segment.Span), segmentCategories[segment.SegmentClass], 0)
			}
		}
	}

	for position := 1; d.Tree != nil && position < len(d.Tree.Statements); position++ {
		statement, decided := d.Tree.Statements[position], d.categories[position]
		if bounds.Contains(statement.Key.Start) && !statement.Key.IsEmpty() {
			written := cmp.Or(categorizeWritten(statement.KeyClass, d.Tree.TextAt(statement.Key)), CategoryField)
			add(jomini.ToRange(text, lines, statement.Key), decided.key, written)
		}

		if value := d.Tree.UnquotedSpan(statement.Value); bounds.Contains(value.Start) && !value.IsEmpty() {
			written := categorizeWritten(statement.ValueClass, d.Tree.TextAt(value))
			add(jomini.ToRange(text, lines, value), decided.value, written)
		}
	}

	return tokens
}

// SplitLines returns the lines of the document's text, which its tree has where it has one.
func (d *Document) SplitLines() jomini.Lines {
	if d.Tree != nil {
		return d.Tree.Lines
	}

	return jomini.NewLines(d.Text.Text)
}

// segmentCategories holds what a segment of a localization's text is, by its class. Plain text and
// a line break are no token.
var segmentCategories = map[loc.SegmentClass]Category{
	loc.SegmentKey:      CategoryParameter,
	loc.SegmentDataCall: CategoryCall,
	loc.SegmentFormat:   CategoryFormat,
	loc.SegmentIcon:     CategoryIcon,
}

// categorizeWritten returns what the writing alone tells a word of script is, and none where it
// tells nothing.
func categorizeWritten(tokenClass jomini.TokenClass, text string) Category {
	switch tokenClass {
	case jomini.TokenNumber, jomini.TokenDate:
		return CategoryNumber
	case jomini.TokenParameter:
		return CategoryParameter
	case jomini.TokenConstant, jomini.TokenExpression:
		return CategoryConstant
	case jomini.TokenDataCall:
		return CategoryCall
	}

	if schema.IsBoolean(text) {
		return CategoryNumber
	}

	return 0
}
