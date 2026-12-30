package editor

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/match"
	"paradox-modding-tools/services/workspace"
)

// DocumentSymbol is one definition or localization entry in a file's outline.
type DocumentSymbol struct {
	Name      string           `json:"name"`
	Title     string           `json:"title"`
	Database  string           `json:"database"`
	Kind      string           `json:"kind"`
	Range     jomini.Range     `json:"range"`
	NameRange jomini.Range     `json:"nameRange"`
	Children  []DocumentSymbol `json:"children,omitempty"`
}

// WorkspaceSymbol is one definition or localization entry matched across the workspace.
type WorkspaceSymbol struct {
	Name     string         `json:"name"`
	Database string         `json:"database"`
	Label    string         `json:"label,omitempty"`
	Site     workspace.Site `json:"site"`
}

// Definition returns the definition sites of the key at 1-based line and column, kept copies
// first, or the image file named there.
func (s *Service) Definition(filePath string, line, column int) ([]workspace.Site, error) {
	ws, document, err := s.loadDocument(filePath)
	if err != nil {
		return nil, err
	}

	place := ws.Locate(filePath)
	offset := jomini.ToOffset(document.Tree.Src, document.Tree.Lines, line, column)
	_, reference := findReference(ws, document, place, offset)
	if reference.Database == lang.FilesDatabase {
		recDB := findCursor(document, offset).record.Database
		target, ok := ws.Index.FindIcon(ws.Schema, recDB, reference.Name)
		if !ok {
			return []workspace.Site{}, nil
		}

		return []workspace.Site{{Place: ws.Locate(target), Line: 1, Range: jomini.ToLineRange(1)}}, nil
	}

	if reference.Name == "" {
		return []workspace.Site{}, nil
	}

	declared := ws.Schema.LookupSymbol(reference.Database, reference.Name)
	if declared != nil && declared.Path != "" {
		return []workspace.Site{{
			Place: ws.Locate(declared.Path),
			Line:  declared.Line,
			Range: jomini.ToLineRange(declared.Line),
		}}, nil
	}

	sites, _ := listSites(ws, place, reference)

	return locateSites(ws, reference, sites, false), nil
}

func findReference(
	ws *workspace.Workspace,
	document lang.Document,
	place workspace.Place,
	offset int,
) (jomini.Span, lang.Reference) {
	if place.Format == game.FormatLocalization {
		_, reference := describeLocalization(ws, document, offset)

		return reference.Span, reference
	}

	cursor := findCursor(document, offset)
	span, reference := findHit(cursor)

	return span, resolveHit(ws.Schema, ws.Index, place, reference, cursor.record.References)
}

func resolveHit(
	schema *lang.Schema,
	modIndex *index.Index,
	place workspace.Place,
	reference lang.Reference,
	references []lang.Reference,
) lang.Reference {
	atSpan := slices.DeleteFunc(slices.Clone(references), func(other lang.Reference) bool {
		return other.Span != reference.Span
	})
	if reference.Database == lang.AnyCall {
		atSpan = index.ListCallees(schema, reference)
	}

	for _, option := range atSpan {
		if len(modIndex.ResolveLocal(schema, option, place.Position)) > 0 {
			return option
		}
	}

	if reference.Database == lang.AnyCall {
		reference.Database = ""
	}

	return reference
}

func locateSites(
	ws *workspace.Workspace,
	reference lang.Reference,
	sites []index.Site,
	includeReferences bool,
) []workspace.Site {
	located, read := []workspace.Site{}, map[string]bool{}
	for _, site := range sites {
		targetPath := ws.Index.File(site).Path
		if _, open := ws.LookupBuffer(targetPath); !open {
			located = append(located, locateSite(ws, ws.Index, site))
		} else if !read[targetPath] {
			read[targetPath] = true
			located = append(located, listBufferSites(ws, targetPath, reference, includeReferences)...)
		}
	}

	return located
}

func listBufferSites(
	ws *workspace.Workspace,
	filePath string,
	reference lang.Reference,
	includeReferences bool,
) []workspace.Site {
	document, err := ws.WalkDocument(filePath)
	if err != nil {
		return nil
	}

	name := ws.Index.ToCaseless(reference.Database, reference.Name)
	callable := slices.Contains(ws.Schema.CallableDatabases, reference.Database)
	matches := func(other lang.Reference) bool {
		sameDB := other.Database == reference.Database ||
			(callable && other.Database == lang.AnyCall)

		return sameDB && ws.Index.ToCaseless(reference.Database, other.Name) == name
	}

	var spans []jomini.Span
	for _, records := range [][]lang.Record{document.Records, document.EntryRecords} {
		for position := range records {
			record := &records[position]
			if record.Defines && matches(record.Definition.ToReference()) {
				spans = append(spans, record.Definition.Span)
			}

			for _, other := range record.References {
				if includeReferences && matches(other) {
					spans = append(spans, other.Span)
				}
			}
		}
	}

	place, tree := ws.Locate(filePath), document.Tree
	located := make([]workspace.Site, len(spans))
	for position, span := range spans {
		located[position] = workspace.LocateSpan(place, tree.Src, tree.Lines, span)
	}

	return located
}

// References returns every site defining or referring to the key at 1-based line and column,
// excluding other-language localization entries.
func (s *Service) References(filePath string, line, column int) ([]workspace.Site, error) {
	ws, document, err := s.loadDocument(filePath)
	if err != nil {
		return nil, err
	}

	place := ws.Locate(filePath)
	offset := jomini.ToOffset(document.Tree.Src, document.Tree.Lines, line, column)
	_, reference := findReference(ws, document, place, offset)
	if reference.Name == "" {
		return []workspace.Site{}, nil
	}

	occurrences := dropOtherLanguages(ws, place, listOccurrences(ws, place, reference))

	return locateSites(ws, reference, occurrences, true), nil
}

func listOccurrences(
	ws *workspace.Workspace,
	place workspace.Place,
	reference lang.Reference,
) []index.Site {
	refs := slices.Clone(ws.Index.ListReferencesTo(ws.Schema, reference.Database, reference.Name))
	refs = slices.DeleteFunc(refs, func(refSite index.Site) bool {
		return ws.Index.IsSpelled(ws.Schema, refSite)
	})

	return slices.Concat(ws.Index.ResolveLocal(ws.Schema, reference, place.Position), refs)
}

// PrepareRename returns the range of the key at 1-based line and column when only writable mod
// files define it, or nil otherwise.
func (s *Service) PrepareRename(filePath string, line, column int) (*jomini.Range, error) {
	ws, document, err := s.loadDocument(filePath)
	if err != nil {
		return nil, err
	}

	place := ws.Locate(filePath)
	offset := jomini.ToOffset(document.Tree.Src, document.Tree.Lines, line, column)
	span, reference := findReference(ws, document, place, offset)
	if reference.Name == "" {
		return nil, nil
	}

	sites := ws.Index.ResolveLocal(ws.Schema, reference, place.Position)
	hasReadOnly := slices.ContainsFunc(sites, func(site index.Site) bool {
		return ws.Locate(ws.Index.File(site).Path).ReadOnly
	})
	if len(sites) == 0 || hasReadOnly {
		return nil, nil
	}

	renamable := jomini.ToRange(document.Tree.Src, document.Tree.Lines, span)

	return &renamable, nil
}

// Rename returns the edits renaming the key at 1-based line and column across writable mod files.
func (s *Service) Rename(
	filePath string,
	line, column int,
	newName string,
) (map[string][]workspace.Edit, error) {
	if newName == "" {
		return nil, errors.New("a key cannot be empty")
	}

	ws, document, err := s.loadDocument(filePath)
	if err != nil {
		return nil, err
	}

	place := ws.Locate(filePath)
	offset := jomini.ToOffset(document.Tree.Src, document.Tree.Lines, line, column)
	_, reference := findReference(ws, document, place, offset)
	if reference.Database == "" {
		if databases := ws.Index.ListDatabases(reference.Name); len(databases) > 1 {
			slices.Sort(databases)

			return nil, fmt.Errorf(
				"%s is written with no database, and more than one database defines it: %s",
				reference.Name,
				strings.Join(databases, ", "),
			)
		}
	}

	edits := map[string][]workspace.Edit{}
	for _, site := range locateSites(ws, reference, listOccurrences(ws, place, reference), true) {
		if !site.Place.ReadOnly && site.Range != (jomini.Range{}) {
			edits[site.Place.Path] = append(
				edits[site.Place.Path],
				workspace.Edit{Range: site.Range, Text: newName},
			)
		}
	}

	return edits, nil
}

// ListDocumentSymbols returns filePath's nested outline definitions or localization entries.
func (s *Service) ListDocumentSymbols(filePath string) ([]DocumentSymbol, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, err
	}

	return ListFileDocumentSymbols(ws, filePath)
}

// ListFileDocumentSymbols returns filePath's nested outline definitions against ws.
func ListFileDocumentSymbols(ws *workspace.Workspace, filePath string) ([]DocumentSymbol, error) {
	document, err := ws.WalkDocument(filePath)
	if err != nil {
		return nil, err
	}

	place := ws.Locate(filePath)
	if place.Format == game.FormatLocalization {
		symbols := make([]DocumentSymbol, len(document.Entries.Entries))
		for position, entry := range document.Entries.Entries {
			text, _, _ := ws.LookupLocalization(entry.Key)
			reference := lang.Reference{
				Database: lang.LocalizationDatabase,
				Name:     entry.Key,
				Span:     entry.KeySpan,
			}
			symbols[position] = makeDocumentSymbol(ws, document.Tree, reference, entry.Span, text)
		}

		return symbols, nil
	}

	return listWalkedSymbols(ws, document), nil
}

func listWalkedSymbols(ws *workspace.Workspace, document lang.Document) []DocumentSymbol {
	tree, symbols := document.Tree, []DocumentSymbol{}
	var indices []int
	var ends []int32

	for position := range document.Records {
		statement, record := int32(position), &document.Records[position]
		for len(ends) > 0 && ends[len(ends)-1] <= statement {
			indices, ends = indices[:len(indices)-1], ends[:len(ends)-1]
		}

		if !record.Defines || record.Definition.Database == lang.ConstantsDatabase {
			continue
		}

		reference := record.Definition.ToReference()
		title := ws.LookupStatementTitle(tree, statement, reference)

		siblings := &symbols
		for _, idx := range indices {
			siblings = &(*siblings)[idx].Children
		}

		*siblings = append(
			*siblings,
			makeDocumentSymbol(ws, tree, reference, tree.Statements[statement].Span, title),
		)
		indices = append(indices, len(*siblings)-1)
		ends = append(ends, tree.Statements[statement].Last)
	}

	return symbols
}

func makeDocumentSymbol(
	ws *workspace.Workspace,
	tree *jomini.Tree,
	reference lang.Reference,
	span jomini.Span,
	title string,
) DocumentSymbol {
	return DocumentSymbol{
		Name:      reference.Name,
		Title:     title,
		Database:  reference.Database,
		Kind:      ws.Schema.DescribeDefinition(reference.Database, false),
		Range:     jomini.ToRange(tree.Src, tree.Lines, span),
		NameRange: jomini.ToRange(tree.Src, tree.Lines, reference.Span),
	}
}

// FindSymbols searches definitions (or localization keys when localization is true) using
// internal/match, ordering best fits first and mod files before install files.
func (s *Service) FindSymbols(
	searchText string,
	localization bool,
	limit int,
) ([]WorkspaceSymbol, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, err
	}

	if strings.TrimSpace(searchText) == "" || limit <= 0 {
		return []WorkspaceSymbol{}, nil
	}

	role := index.RoleDefines
	if localization {
		role = index.RoleLocalizes
	}

	sites := ws.Index.ListNamed(role, func(string) int { return 0 })
	if localization {
		listed := map[string]bool{}
		sites = slices.DeleteFunc(sites, func(site index.Site) bool {
			key := ws.Index.ToReference(site).Name
			if listed[key] {
				return true
			}

			listed[key] = true

			return false
		})
	}

	installCount := int32(len(ws.Install.Files))
	hits := match.List(
		match.ParseSearch(searchText),
		slices.Values(sites),
		func(site index.Site) []string {
			return []string{ws.Index.ToReference(site).Name}
		},
		func(first, second index.Site) int {
			firstVanilla := first.File < installCount
			secondVanilla := second.File < installCount
			if firstVanilla != secondVanilla {
				if firstVanilla {
					return 1
				}

				return -1
			}

			return cmp.Or(
				cmp.Compare(first.File, second.File),
				cmp.Compare(first.Occurrence, second.Occurrence),
			)
		},
		limit,
	)

	symbols := make([]WorkspaceSymbol, len(hits))
	for position, hit := range hits {
		reference := ws.Index.ToReference(hit.Choice)
		symbols[position] = WorkspaceSymbol{
			Name:     reference.Name,
			Database: reference.Database,
			Label:    ws.Schema.DescribeDefinition(reference.Database, false),
			Site:     locateSite(ws, ws.Index, hit.Choice),
		}
	}

	return symbols, nil
}
