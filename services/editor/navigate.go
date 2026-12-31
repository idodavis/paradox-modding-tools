package editor

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/files"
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
	Name string `json:"name"`

	// Title is a definition's title as the game shows it, or a localization key's text, and "" for
	// none.
	Title string `json:"title"`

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

	return locateSites(ws, sites, matchReference(ws, reference), false), nil
}

// locateUnindexed returns every site that names the event namespace or the parameter at offset, or
// nil where the word is neither.
func locateUnindexed(
	ws *workspace.Workspace,
	document lang.Document,
	place workspace.Place,
	offset int,
) []workspace.Site {
	cursor := findCursor(document, offset)
	tree, file := cursor.tree, cursor.record.Parent
	if file != nil && slices.Contains(file.Namespaces, cursor.statement) {
		return locateEvents(ws, tree.Unquoted(tree.Statements[cursor.statement].Value))
	}

	definition := findEntry(ws, document, offset)
	if definition == nil || !ws.Schema.Databases[definition.Database].Parameters {
		return nil
	}

	for _, parameter := range tree.ListParameters(definition.Statement) {
		if parameter.Span.Contains(offset) {
			return locateParameter(ws, tree, place, definition, tree.Text(parameter.Name))
		}
	}

	return nil
}

// locateEvents returns every site that defines or names an event of namespace.
func locateEvents(ws *workspace.Workspace, namespace string) []workspace.Site {
	isInside := func(reference lang.Reference) bool {
		return reference.Database == ws.Schema.Events &&
			strings.HasPrefix(reference.Name, namespace+".")
	}
	rank := func(name string) int { return strings.Index(name, namespace+".") }
	events := slices.Concat(
		ws.Index.ListNamed(index.RoleDefines, rank),
		ws.Index.ListNamed(index.RoleRefers, rank),
	)
	events = slices.DeleteFunc(events, func(site index.Site) bool {
		return !isInside(ws.Index.ToReference(site))
	})

	return locateSites(ws, events, isInside, true)
}

// locateParameter returns every place definition writes the parameter called name, and every call
// that gives it.
func locateParameter(
	ws *workspace.Workspace,
	tree *jomini.Tree,
	place workspace.Place,
	definition *lang.Copy,
	name string,
) []workspace.Site {
	var sites []workspace.Site
	for _, parameter := range tree.ListParameters(definition.Statement) {
		if tree.Text(parameter.Name) == name {
			sites = append(sites, workspace.LocateSpan(place, tree.Src, tree.Lines, parameter.Name))
		}
	}

	scripted := definition.ToReference()
	occurrences := listOccurrences(ws, place, scripted)
	for _, site := range locateSites(ws, occurrences, matchReference(ws, scripted), true) {
		caller, err := ws.LoadTree(site.Place.Path)
		if err != nil {
			continue
		}

		start := jomini.ToOffset(caller.Src, caller.Lines, site.Range.StartLine, site.Range.StartColumn)
		statement := caller.FindStatement(start)
		if caller.Statements[statement].Parent == 0 {
			continue // the scripted definition itself: a call never stands at the top of a file
		}

		if given, ok := caller.FindChild(statement, name); ok {
			key := caller.Statements[given].Key
			sites = append(sites, workspace.LocateSpan(site.Place, caller.Src, caller.Lines, key))
		}
	}

	return sites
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

// locateSites returns sites in the files as they are now. An open file gives every definition that
// matches, and its references where they are included, in place of its sites.
func locateSites(
	ws *workspace.Workspace,
	sites []index.Site,
	matches func(reference lang.Reference) bool,
	includeReferences bool,
) []workspace.Site {
	located, read := []workspace.Site{}, map[string]bool{}
	for _, site := range sites {
		targetPath := ws.Index.File(site).Path
		if _, open := ws.LookupBuffer(targetPath); !open {
			located = append(located, locateSite(ws, ws.Index, site))
		} else if !read[targetPath] {
			read[targetPath] = true
			located = append(located, listBufferSites(ws, targetPath, matches, includeReferences)...)
		}
	}

	return located
}

// matchReference returns whether another reference names what reference does.
func matchReference(
	ws *workspace.Workspace,
	reference lang.Reference,
) func(other lang.Reference) bool {
	name := ws.Index.ToCaseless(reference.Database, reference.Name)
	callable := slices.Contains(ws.Schema.CallableDatabases, reference.Database)

	return func(other lang.Reference) bool {
		sameDB := other.Database == reference.Database ||
			(callable && other.Database == lang.AnyCall)

		return sameDB && ws.Index.ToCaseless(reference.Database, other.Name) == name
	}
}

func listBufferSites(
	ws *workspace.Workspace,
	filePath string,
	matches func(reference lang.Reference) bool,
	includeReferences bool,
) []workspace.Site {
	document, err := ws.WalkDocument(filePath)
	if err != nil {
		return nil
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
	if sites := locateUnindexed(ws, document, place, offset); sites != nil {
		return sites, nil
	}

	_, reference := findReference(ws, document, place, offset)
	if reference.Name == "" {
		return []workspace.Site{}, nil
	}

	occurrences := dropOtherLanguages(ws, place, listOccurrences(ws, place, reference))

	return locateSites(ws, occurrences, matchReference(ws, reference), true), nil
}

// listOccurrences returns every site that defines or names reference's key as place sees it. What a
// file defines for itself, as every constant is, has none in another file.
func listOccurrences(
	ws *workspace.Workspace,
	place workspace.Place,
	reference lang.Reference,
) []index.Site {
	definitions := ws.Index.ResolveLocal(ws.Schema, reference, place.Position)
	isLocal := reference.Database == lang.ConstantsDatabase ||
		slices.ContainsFunc(definitions, func(site index.Site) bool {
			return ws.Index.Occurrence(site).Local
		})

	refs := slices.Clone(ws.Index.ListReferencesTo(ws.Schema, reference.Database, reference.Name))
	refs = slices.DeleteFunc(refs, func(refSite index.Site) bool {
		return (isLocal && refSite.File != place.Position) || ws.Index.IsSpelled(ws.Schema, refSite)
	})

	return slices.Concat(definitions, refs)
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

// Renaming is what renaming a key changes.
type Renaming struct {
	Edits []workspace.FileEdit `json:"edits"`

	// KeptKeys lists the localization keys built from the old name that stay, since the game builds
	// them from another definition of that name too.
	KeptKeys []string `json:"keptKeys"`

	// SkippedMods are the ids of the disabled mods that have the old name too, and keep it.
	SkippedMods []string `json:"skippedMods"`
}

// Rename returns the edits renaming the key at 1-based line and column across writable mod files,
// with the localization keys the game builds from the name of a definition.
func (s *Service) Rename(filePath string, line, column int, newName string) (Renaming, error) {
	if strings.TrimPrefix(newName, "@") == "" {
		return Renaming{}, errors.New("a key cannot be empty")
	}

	ws, document, err := s.loadDocument(filePath)
	if err != nil {
		return Renaming{}, err
	}

	place := ws.Locate(filePath)
	offset := jomini.ToOffset(document.Tree.Src, document.Tree.Lines, line, column)
	_, reference := findReference(ws, document, place, offset)
	if reference.Database == "" {
		if databases := ws.Index.ListDatabases(reference.Name); len(databases) > 1 {
			slices.Sort(databases)

			return Renaming{}, fmt.Errorf(
				"%s is written with no database, and more than one database defines it: %s",
				reference.Name,
				strings.Join(databases, ", "),
			)
		}
	}

	var kept []string
	edits := map[string][]workspace.Edit{}
	renameReference(ws, place, reference, newName, edits)
	if hasFolder(ws.Schema.Databases[reference.Database]) {
		occurrences := listOccurrences(ws, place, reference)
		renamed := ws.Schema.RenameTextKeys(reference, newName)
		for _, key := range slices.Sorted(maps.Keys(renamed)) {
			isOwn := slices.ContainsFunc(ws.Index.ListLocalizations(key), func(site index.Site) bool {
				return !ws.Locate(ws.Index.File(site).Path).ReadOnly
			})
			switch {
			case isOwn && isBuiltElsewhere(ws, key, reference.Name, occurrences):
				kept = append(kept, key)

			case isOwn:
				textKey := lang.Reference{Database: lang.LocalizationDatabase, Name: key}
				renameReference(ws, place, textKey, renamed[key], edits)
			}
		}
	}

	fileEdits, err := makeRenameEdits(ws, edits)

	return Renaming{
		Edits:       fileEdits,
		KeptKeys:    kept,
		SkippedMods: listSkippedMods(ws, place, reference),
	}, err
}

func listSkippedMods(
	ws *workspace.Workspace, place workspace.Place, reference lang.Reference,
) []string {
	isDisabled := func(mod workspace.Mod) bool { return mod.Disabled }
	if !slices.ContainsFunc(ws.Order, isDisabled) {
		return nil
	}

	seen := ws.SeeAll()
	naming := make(map[string]bool)
	for _, site := range listOccurrences(seen, place, reference) {
		naming[seen.Index.File(site).Origin] = true
	}

	var skipped []string
	for _, mod := range ws.Order {
		if mod.Disabled && naming[mod.ID] {
			skipped = append(skipped, mod.ID)
		}
	}

	return skipped
}

// renameReference adds, by path, the edits that write newName wherever a writable mod file defines
// or names reference's key.
func renameReference(
	ws *workspace.Workspace,
	place workspace.Place,
	reference lang.Reference,
	newName string,
	edits map[string][]workspace.Edit,
) {
	occurrences := listOccurrences(ws, place, reference)
	for _, site := range locateSites(ws, occurrences, matchReference(ws, reference), true) {
		if site.Place.ReadOnly || site.Range == (jomini.Range{}) {
			continue
		}

		edit := workspace.Edit{Range: site.Range, Text: newName}
		if reference.Database == lang.ConstantsDatabase {
			edit.Text = writeConstant(site, newName)
		}

		// One word may name a definition and its localization key.
		if path := site.Place.Path; !slices.Contains(edits[path], edit) {
			edits[path] = append(edits[path], edit)
		}
	}
}

// isBuiltElsewhere reports whether the game builds the localization key from a definition called
// name that is not among the renamed sites.
func isBuiltElsewhere(ws *workspace.Workspace, key, name string, renamed []index.Site) bool {
	// One word may define a name in two databases, as a CK3 trait's defines its track.
	isOther := func(site index.Site) bool {
		return !slices.ContainsFunc(renamed, func(own index.Site) bool {
			return own.File == site.File &&
				ws.Index.Occurrence(own).Span == ws.Index.Occurrence(site).Span
		})
	}

	return slices.ContainsFunc(ws.Index.ListDatabases(name), func(database string) bool {
		other := lang.Reference{Database: database, Name: name}
		_, isBuilt := ws.Schema.RenameTextKeys(other, name)[key]

		return isBuilt && database != lang.LocalizationDatabase &&
			hasFolder(ws.Schema.Databases[database]) &&
			slices.ContainsFunc(ws.Index.Resolve(ws.Schema, other), isOther)
	})
}

// makeRenameEdits returns the edits of each path. It fails where a closed file has changed since it
// was scanned, since the edits' ranges are the scan's.
func makeRenameEdits(
	ws *workspace.Workspace,
	edits map[string][]workspace.Edit,
) ([]workspace.FileEdit, error) {
	fileEdits := []workspace.FileEdit{}
	for _, path := range slices.Sorted(maps.Keys(edits)) {
		source, open := ws.LookupBuffer(path)
		if !open {
			content, err := files.ReadContent(path)
			if err != nil {
				return nil, err
			}

			position, _ := ws.Index.FindFile(path)
			if file := ws.Index.Files[position]; file.Hash != files.HashContent(content) {
				return nil, fmt.Errorf("%s has just changed on disk: rename again", file.RelativePath)
			}

			source = files.DecodeText(content).Text
		}

		fileEdits = append(fileEdits, workspace.MakeFileEdit(path, source, edits[path]))
	}

	return fileEdits, nil
}

// writeConstant returns name as site writes a constant: with its @ where it stands alone, and
// without in an expression.
func writeConstant(site workspace.Site, name string) string {
	name = strings.TrimPrefix(name, "@")
	start := jomini.ToOffset(site.Text, jomini.NewLines(site.Text), 1, site.Range.StartColumn)
	if strings.HasPrefix(site.Text[start:], "@") {
		return "@" + name
	}

	return name
}

// ListDocumentSymbols returns filePath's nested outline definitions or localization entries.
func (s *Service) ListDocumentSymbols(filePath string) ([]DocumentSymbol, error) {
	ws, err := s.Workspace.OpenWorkspaceFor(filePath)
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

// FindSymbols searches definitions by title and key, or localization keys by key alone when
// localization is true, ordering best fits first and mod files before install files.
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

	var titles map[index.Site]string
	role := index.RoleLocalizes
	if !localization {
		titles, role = ws.Titles(), index.RoleDefines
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

	ranked := ws.RankSites(sites, titles, searchText, limit)
	symbols := make([]WorkspaceSymbol, len(ranked))
	for position, site := range ranked {
		title := titles[site]
		if localization {
			title = ws.FillText(ws.Index.ToReference(site).Name, nil)
		}

		symbols[position] = makeSymbol(ws, site, title)
		symbols[position].Site = locateSite(ws, ws.Index, site)
	}

	return symbols, nil
}

// makeSymbol returns the symbol of a definition without its Site, which its caller finds.
func makeSymbol(ws *workspace.Workspace, site index.Site, title string) WorkspaceSymbol {
	reference := ws.Index.ToReference(site)

	return WorkspaceSymbol{
		Name:     reference.Name,
		Title:    title,
		Database: reference.Database,
		Label:    ws.Schema.DescribeDefinition(reference.Database, false),
	}
}
