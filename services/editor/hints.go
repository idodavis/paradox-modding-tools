package editor

import (
	"fmt"
	"slices"
	"strings"

	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/services/workspace"
)

// Fold is one foldable block region in 1-based line numbers.
type Fold struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// Hint kinds drawn inline beside script statements.
const (
	HintDate = "date"
	HintText = "text"
)

// Hint is a text drawn inline beside the code at 1-based Line and UTF-16 Column.
type Hint struct {
	Line   int    `json:"line"`
	Column int    `json:"column"`
	Text   string `json:"text"`
	Kind   string `json:"kind"`
}

// ColorSite is one color literal written in a file.
type ColorSite struct {
	Range jomini.Range `json:"range"`
	Color jomini.RGBA  `json:"color"`
}

// Signature is the parameter list of a scripted definition at an invocation site. Active is the
// parameter at the cursor, else the first not written, or nil where all are.
type Signature struct {
	Label      string   `json:"label"`
	Parameters []string `json:"parameters"`
	Active     *int     `json:"active,omitempty"`
}

// ListFolds returns the blocks of filePath that span more than one line.
func (s *Service) ListFolds(filePath string) ([]Fold, error) {
	_, tree, err := s.loadTree(filePath)
	if err != nil {
		return nil, err
	}

	folds := []Fold{}
	for _, block := range tree.ListFolds() {
		folds = append(folds, Fold{
			Start: tree.Lines.ToPosition(block.Start).Line + 1,
			End:   tree.Lines.ToPosition(block.End).Line + 1,
		})
	}

	return folds, nil
}

// ListHints returns filePath's dates and localization texts as inlay hints.
func (s *Service) ListHints(filePath string) ([]Hint, error) {
	ws, document, err := s.loadDocument(filePath)
	if err != nil {
		return nil, err
	}

	mod, _ := s.Workspace.LookupMod(ws.Locate(filePath).Origin)
	tree, hints := document.Tree, []Hint{}
	for position := range document.Records {
		statement, record := int32(position), &document.Records[position]
		for _, reference := range record.References {
			if reference.Database != lang.LocalizationDatabase {
				continue
			}

			end := reference.Span.End
			if strings.HasPrefix(tree.Src[end:], `"`) {
				end++
			}

			if text := describeText(ws, reference.Name); text != "" {
				hints = append(hints, makeHint(tree, end, HintText, text))
			}
		}

		if date, ok := findDate(tree, statement, record); ok {
			end := tree.Statements[statement].Value.End
			hints = append(hints, makeHint(tree, end, HintDate, describeDate(mod.Calendar, date)))
		}
	}

	return hints, nil
}

func describeText(ws *workspace.Workspace, key string) string {
	const hintTextLength = 60

	text, _, ok := ws.LookupLocalization(key)
	if !ok {
		hasOtherLanguage := slices.ContainsFunc(ws.Index.ListLocalizations(key), func(site index.Site) bool {
			return ws.Index.IsLoaded(site.File)
		})
		if hasOtherLanguage {
			return ""
		}

		return "no text yet"
	}

	if characters := []rune(text); len(characters) > hintTextLength {
		text = string(characters[:hintTextLength]) + "…"
	}

	return `"` + text + `"`
}

func makeHint(tree *jomini.Tree, offset int, kind, text string) Hint {
	point := jomini.ToRange(tree.Src, tree.Lines, jomini.Span{Start: offset, End: offset})

	return Hint{Line: point.StartLine, Column: point.StartColumn, Text: text, Kind: kind}
}

// ListColorSites returns every color written in filePath.
func (s *Service) ListColorSites(filePath string) ([]ColorSite, error) {
	_, tree, err := s.loadTree(filePath)
	if err != nil {
		return nil, err
	}

	sites := []ColorSite{}
	for statement := int32(1); int(statement) < len(tree.Statements); statement++ {
		if color, ok := jomini.ToColor(tree, statement); ok {
			span := tree.Statements[statement].ResolveValueSpan()
			sites = append(sites, ColorSite{
				Range: jomini.ToRange(tree.Src, tree.Lines, span),
				Color: color,
			})
		}
	}

	return sites, nil
}

// PresentColor formats color in the color syntax written at colorRange, or in the game's coat
// color form when none is written there.
func (s *Service) PresentColor(
	filePath string,
	colorRange jomini.Range,
	color jomini.RGBA,
) (string, error) {
	ws, tree, err := s.loadTree(filePath)
	if err != nil {
		return "", err
	}

	offset := jomini.ToOffset(tree.Src, tree.Lines, colorRange.StartLine, colorRange.StartColumn)
	colorTag, parts, ok := jomini.ColorParts(tree, tree.FindStatement(offset))
	if !ok {
		coatColor := ws.Game.CoatColor
		colorTag, parts = coatColor.Tag, coatColor.Example
	}

	encoded, ok := jomini.EncodeColor(colorTag, parts, color)
	if !ok {
		return "", fmt.Errorf("the color form %q cannot be written", colorTag)
	}

	return strings.TrimSpace(colorTag + " { " + strings.Join(encoded, " ") + " }"), nil
}

// Signature returns parameter help for the scripted definition invoked at 1-based line and column,
// or nil when the cursor is not inside a parameterized call.
func (s *Service) Signature(filePath string, line, column int) (*Signature, error) {
	ws, document, err := s.loadDocument(filePath)
	if err != nil {
		return nil, err
	}

	tree := document.Tree
	offset := jomini.ToOffset(tree.Src, tree.Lines, line, column)
	callStmt, callee, key, ok := findScriptedCall(ws, findCursor(document, offset))
	if !ok {
		return nil, nil
	}

	parameters := listDeclared(callee)
	written := make([]bool, len(parameters))

	var active *int
	for child := range tree.Children(callStmt) {
		current := tree.Statements[child]
		position := slices.Index(parameters, tree.Unquoted(current.Key))
		if position < 0 {
			continue
		}

		written[position] = current.IsBlock() || !current.Value.IsEmpty()
		if current.Span.Start <= offset && offset <= current.Span.End {
			active = &position
		}
	}

	if next := slices.Index(written, false); active == nil && next >= 0 {
		active = &next
	}

	return &Signature{
		Label:      key + "(" + strings.Join(parameters, ", ") + ")",
		Parameters: parameters,
		Active:     active,
	}, nil
}

func findScriptedCall(ws *workspace.Workspace, cursor cursor) (int32, *lang.Spec, string, bool) {
	for statement, record := cursor.statement, cursor.record; statement > 0; {
		current := cursor.tree.Statements[statement]
		inBlock := current.IsBlock() &&
			cursor.offset > current.Block.Start &&
			cursor.offset < current.Block.End &&
			record.Field != nil
		if inBlock {
			var callees []lang.Reference
			for _, reference := range record.References {
				callees = append(callees, index.ListCallees(ws.Schema, reference)...)
			}

			for _, reference := range callees {
				database := ws.Schema.Databases[reference.Database]
				if reference.Name == cursor.tree.Unquoted(current.Key) &&
					database != nil && database.Parameters {
					return statement, record.Field, reference.Name, true
				}
			}
		}

		statement, record = current.Parent, record.Parent
	}

	return 0, nil, "", false
}
