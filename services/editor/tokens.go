package editor

import (
	"cmp"
	"slices"
	"strings"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/engine/loc"
	"paradox-modding-tools/services/workspace"
)

// Legend describes the semantic token types and modifiers Monaco decodes against.
type Legend struct {
	Types     []string `json:"tokenTypes"`
	Modifiers []string `json:"tokenModifiers"`
}

// TextColors is a text's language as Monaco knows it, with the text's semantic tokens.
type TextColors struct {
	Language string   `json:"language"`
	Tokens   []uint32 `json:"tokens"`
}

const (
	tokenNumber lang.Category = "number"
	tokenFormat lang.Category = "format"
	tokenIcon   lang.Category = "icon"
	tokenString lang.Category = "string"
)

var legend = []lang.Category{
	lang.CategoryConditional,
	lang.CategoryLogic,
	lang.CategoryControlFlow,
	lang.CategoryFormulaStep,
	lang.CategoryIterator,
	lang.CategoryEffect,
	lang.CategoryTrigger,
	lang.CategoryEventTarget,
	lang.CategoryField,
	lang.CategoryArgument,
	lang.CategoryModifier,
	lang.CategoryValue,
	lang.CategoryDefinition,
	lang.CategoryReference,
	lang.CategoryParameter,
	lang.CategoryConstant,
	lang.CategoryExpression,
	lang.CategoryScripted,
	lang.CategoryDataCall,
	lang.CategoryLead,
	tokenNumber,
	tokenFormat,
	tokenIcon,
	tokenString,
}

var markupTokens = map[loc.Markup]lang.Category{
	loc.MarkupKey:    lang.CategoryParameter,
	loc.MarkupCall:   lang.CategoryDataCall,
	loc.MarkupFormat: tokenFormat,
	loc.MarkupIcon:   tokenIcon,
}

// Tokens returns the semantic tokens overlapping bounds in filePath, encoded as Monaco deltas.
func (s *Service) Tokens(filePath string, bounds jomini.Range) ([]uint32, error) {
	_, document, err := s.loadDocument(filePath)
	if err != nil {
		return nil, err
	}

	tree := document.Tree
	span := jomini.ToSpan(tree.Src, tree.Lines, bounds)

	return encodeTokens(tree.Src, tree.Lines, listTokens(document, span)), nil
}

// ColorText returns the colors of a text shown outside the editor, in the context of its file when
// filePath still holds the text at 1-based line. A text of no file is read as format, or as
// localization where it is that.
func (s *Service) ColorText(
	filePath string,
	format game.Format,
	text string,
	line int,
) (TextColors, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return TextColors{}, err
	}

	place := workspace.MakePlace(format)
	switch {
	case filePath != "":
		place = ws.Locate(filePath)

	case loc.IsLocalization(text):
		place = workspace.MakePlace(game.FormatLocalization)
	}

	tokens, ok := colorLines(ws, filePath, text, line)
	if !ok {
		document := ws.WalkText(place, text)
		bounds := jomini.Span{End: len(text)}
		tokens = encodeTokens(text, document.Tree.Lines, listTokens(document, bounds))
	}

	return TextColors{Language: place.Language, Tokens: tokens}, nil
}

func colorLines(
	ws *workspace.Workspace,
	filePath, text string,
	line int,
) ([]uint32, bool) {
	if filePath == "" || line < 1 {
		return nil, false
	}

	document, err := ws.WalkDocument(filePath)
	if err != nil {
		return nil, false
	}

	tree := document.Tree
	last := line - 1 + strings.Count(text, "\n")
	if last >= tree.Lines.CountLines() {
		return nil, false
	}

	bounds := jomini.Span{
		Start: tree.Lines.LineSpan(line - 1).Start,
		End:   tree.Lines.LineSpan(last).End,
	}
	if strings.ReplaceAll(tree.Text(bounds), "\r\n", "\n") != text {
		return nil, false
	}

	tokens := encodeTokens(tree.Src, tree.Lines, listTokens(document, bounds))
	if len(tokens) > 0 {
		tokens[0] -= uint32(line - 1)
	}

	return tokens, true
}

// ListLegend returns the token types and modifiers semantic tokens are encoded against.
func (s *Service) ListLegend() Legend {
	types := make([]string, len(legend))
	for position, category := range legend {
		types[position] = string(category)
	}

	return Legend{Types: types, Modifiers: []string{}}
}

type semanticToken struct {
	span     jomini.Span
	category lang.Category
}

func listTokens(document lang.Document, bounds jomini.Span) []semanticToken {
	tree := document.Tree
	var tokens []semanticToken
	add := func(span jomini.Span, category lang.Category) {
		if category != "" && span.End > bounds.Start && span.Start < bounds.End {
			tokens = append(tokens, semanticToken{span: span, category: category})
		}
	}

	for position := range document.Records {
		current, record := tree.Statements[position], &document.Records[position]
		keyCategory := cmp.Or(
			classifyKey(record),
			classifyPrimitive(tree, current.Key, current.KeyClass),
			lang.CategoryField,
		)
		add(current.Key, keyCategory)
		add(current.Value, classifyValue(tree, current, record))
		tagCategory := tokenString
		if current.Op.IsEmpty() {
			tagCategory = record.Category // the tag names the block, as in template x { }
		}

		add(current.Tag, tagCategory)
	}

	if document.Entries != nil {
		for _, entry := range document.Entries.Entries {
			add(entry.KeySpan, lang.CategoryDefinition)
			for _, segment := range entry.Segments {
				add(segment.Span, markupTokens[segment.Markup])
			}
		}
	}

	return tokens
}

func classifyKey(record *lang.Record) lang.Category {
	isWidget := record.Shape == lang.ShapeWidgets ||
		(record.Parent != nil && record.Parent.Shape == lang.ShapeWidgets)
	switch {
	case record.Iterates:
		return lang.CategoryIterator

	case (record.Category == lang.CategoryScripted || record.Category == lang.CategoryDataCall) && isWidget:
		return lang.CategoryField
	}

	return record.Category
}

func classifyValue(
	tree *jomini.Tree, current jomini.Statement, record *lang.Record,
) lang.Category {
	category := cmp.Or(
		record.ValueGroup,
		classifyPrimitive(tree, current.Value, current.ValueClass),
	)
	// A word alone outside any block may be a sentence's, which the wikis write in their code.
	if category == "" && (current.Parent != 0 || !current.IsListed()) {
		return tokenString
	}

	return category
}

func classifyPrimitive(tree *jomini.Tree, span jomini.Span, class jomini.Class) lang.Category {
	if class == jomini.ClassNumber || class == jomini.ClassDate || slices.Contains(lang.Bools, tree.Text(span)) {
		return tokenNumber
	}

	return ""
}

func encodeTokens(text string, lines jomini.Lines, tokens []semanticToken) []uint32 {
	tokens = slices.DeleteFunc(tokens, func(current semanticToken) bool {
		return current.span.IsEmpty() || !slices.Contains(legend, current.category)
	})
	slices.SortFunc(tokens, func(first, second semanticToken) int {
		return first.span.Start - second.span.Start
	})

	encoded := make([]uint32, 0, len(tokens)*5)
	previousLine, previousColumn := 0, 0
	for _, current := range tokens {
		span := jomini.ToRange(text, lines, current.span)
		line, column := span.StartLine-1, span.StartColumn-1
		if span.StartLine != span.EndLine ||
			line < previousLine ||
			(line == previousLine && column < previousColumn) {
			continue
		}

		deltaColumn := column
		if line == previousLine {
			deltaColumn = column - previousColumn
		}

		encoded = append(
			encoded,
			uint32(line-previousLine),
			uint32(deltaColumn),
			uint32(span.EndColumn-span.StartColumn),
			uint32(slices.Index(legend, current.category)),
			0,
		)
		previousLine, previousColumn = line, column
	}

	return encoded
}
