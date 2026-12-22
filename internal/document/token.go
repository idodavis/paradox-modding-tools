package document

import (
	"cmp"

	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/schema"
)

// A Category is what a word of a file is, by which an editor colors it. Comments, quoted text,
// operators and braces have none: an editor tells those by itself. The zero Category is none.
type Category uint8

const (
	// CategoryKeyword is a word the dumps list whose block holds script, as if, limit and
	// every_vassal.
	CategoryKeyword Category = iota + 1

	// CategoryEffect is any other effect the dumps list.
	CategoryEffect

	// CategoryTrigger is any other trigger the dumps list.
	CategoryTrigger

	// CategoryEventTarget leads to a scope: an event target, a chain that starts with one, and a
	// saved scope.
	CategoryEventTarget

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

	// CategoryScriptedDefinition is a scripted effect or trigger written as a key, as
	// my_effect = yes.
	CategoryScriptedDefinition

	// CategoryDataCall is a data call, as [GetName].
	CategoryDataCall

	// CategoryChoice is one of the words a field takes, as low in tax_level = low.
	CategoryChoice

	// CategoryNumber is a number and a date.
	CategoryNumber

	// CategoryBoolean is yes or no.
	CategoryBoolean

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

// A spanCategory is the category the walk decided for a word of a localization file.
type spanCategory struct {
	span     jomini.Span
	category Category
}

// ListTokens returns each word that begins on the lines from first to last, as an editor counts
// them, with what it is, in the order written and none over another. In script, a word is a
// definition where the file defines it there, even after an entry mode, as my_law in
// REPLACE:my_law; else what the walk decided of it; else a reference where it names a definition;
// else what its writing tells, as a number's does. A key that nothing tells of is a field, and a
// value that nothing tells of is no token. A file of neither script nor localization has none.
func (d *Document) ListTokens(first, last int) []Token {
	text, lines := d.Text.Text, d.SplitLines()
	first, last = max(first, 1), min(last, lines.Count())
	if first > last {
		return nil
	}

	bounds := jomini.Span{Start: lines.Span(first - 1).Start, End: lines.Span(last-1).End + 1}
	var tokens []Token
	add := func(span jomini.Span, category Category) {
		tokens = addToken(tokens, jomini.ToRange(text, lines, span), category)
	}

	if d.Tree == nil {
		for _, decided := range d.localizationCategories {
			if bounds.Contains(decided.span.Start) {
				add(decided.span, decided.category)
			}
		}

		return tokens
	}

	// A definition's site ends where its statement's key or value does, and starts after the entry
	// mode written before it.
	definitions, references := map[[2]int]jomini.Range{}, map[jomini.Range]bool{}
	for _, occurrence := range d.Occurrences {
		at := occurrence.Site.Range
		switch {
		case at.StartLine < first || at.StartLine > last:
		case occurrence.Role == RoleDefines:
			definitions[[2]int{at.EndLine, at.EndColumn}] = at
		case occurrence.Role == RoleRefers:
			references[at] = true
		}
	}

	addWord := func(span jomini.Span, decided, written Category) {
		textRange := jomini.ToRange(text, lines, span)
		if defined, ok := definitions[[2]int{textRange.EndLine, textRange.EndColumn}]; ok {
			tokens = addToken(tokens, defined, CategoryDefinition)

			return
		}

		if references[textRange] && decided == 0 {
			decided = CategoryReference
		}

		tokens = addToken(tokens, textRange, cmp.Or(decided, written))
	}

	for position := 1; position < len(d.Tree.Statements); position++ {
		statement, decided := d.Tree.Statements[position], d.categories[position]
		if bounds.Contains(statement.Key.Start) && !statement.Key.IsEmpty() {
			written := cmp.Or(categorizeWritten(statement.KeyClass, d.Tree.TextAt(statement.Key)), CategoryField)
			addWord(statement.Key, decided.key, written)
		}

		if value := d.Tree.UnquotedSpan(statement.Value); bounds.Contains(value.Start) && !value.IsEmpty() {
			addWord(value, decided.value, categorizeWritten(statement.ValueClass, d.Tree.TextAt(value)))
		}
	}

	return tokens
}

// FindCategory returns what an editor colors the word at a line and a column as, and none where
// it colors none there.
func (d *Document) FindCategory(line, column int) Category {
	for _, token := range d.ListTokens(line, line) {
		if token.Range.Contains(line, column) {
			return token.Category
		}
	}

	return 0
}

// SplitLines returns the lines of the document's text, which its tree has where it has one.
func (d *Document) SplitLines() jomini.Lines {
	if d.Tree != nil {
		return d.Tree.Lines
	}

	return jomini.NewLines(d.Text.Text)
}

// addToken returns the tokens with the token of a word added, where it has a category. An editor
// colors a word on one line alone, and a word written inside the one before it, as a key in a
// format's name, is left to that one.
func addToken(tokens []Token, textRange jomini.Range, category Category) []Token {
	isWord := textRange.StartLine == textRange.EndLine && textRange.StartColumn < textRange.EndColumn
	isInside := len(tokens) > 0 && tokens[len(tokens)-1].Range.EndLine == textRange.StartLine &&
		tokens[len(tokens)-1].Range.EndColumn > textRange.StartColumn
	if category == 0 || !isWord || isInside {
		return tokens
	}

	return append(tokens, Token{Range: textRange, Category: category})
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
		return CategoryDataCall
	}

	if schema.IsBoolean(text) {
		return CategoryBoolean
	}

	return 0
}
