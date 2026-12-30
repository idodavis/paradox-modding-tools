package editor

import (
	"cmp"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/lang"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/match"
	"paradox-modding-tools/services/workspace"
)

// Fix is one quick fix offered for a diagnostic, with its edits grouped by file path.
type Fix struct {
	Title   string            `json:"title"`
	Code    string            `json:"code"`
	IsGuess bool              `json:"isGuess,omitempty"`
	Edits   map[string][]Edit `json:"edits"`
	Creates string            `json:"creates,omitempty"`
	Reveal  *Site             `json:"reveal,omitempty"`
	Summary string            `json:"summary,omitempty"`
}

// NewFileDraft is the starter file name and text created in a mod folder.
type NewFileDraft struct {
	Name string     `json:"name"`
	Text files.Text `json:"text"`
}

// Format returns the edits formatting a script file while keeping its indentation, or an empty
// list for read-only, non-script or unparseable files.
func (s *Service) Format(filePath string, tabSize int, insertSpaces bool) ([]Edit, error) {
	ws, tree, err := s.loadTree(filePath)
	if err != nil {
		return nil, err
	}

	place := ws.Locate(filePath)
	if place.ReadOnly || !place.Format.IsScript() || len(tree.Diagnostics) > 0 {
		return []Edit{}, nil
	}

	unit := tree.Indentation()
	if unit == "" {
		unit = "\t"
		if insertSpaces && tabSize > 0 {
			unit = strings.Repeat(" ", tabSize)
		}
	}

	return ToEdits(tree.Src, tree.Lines, tree.Format(unit)), nil
}

// DescribeIndentation returns what filePath indents with ("Tabs" or "4 spaces"), or "" when flat.
func (s *Service) DescribeIndentation(filePath string) (string, error) {
	_, tree, err := s.loadTree(filePath)
	if err != nil {
		return "", err
	}

	switch unit := tree.Indentation(); {
	case unit == "":
		return "", nil

	case unit[0] == '\t':
		return "Tabs", nil

	default:
		return strconv.Itoa(len(unit)) + " spaces", nil
	}
}

// ListFixes returns quick fixes for each diagnostic in diagnostics that offers one.
func (s *Service) ListFixes(filePath string, diagnostics []jomini.Diagnostic) ([]Fix, error) {
	ws, document, err := s.loadDocument(filePath)
	if err != nil {
		return nil, err
	}

	tree := document.Tree
	place := ws.Locate(filePath)
	walkCursor := func(diagnostic jomini.Diagnostic) cursor {
		offset := jomini.ToOffset(
			tree.Src,
			tree.Lines,
			diagnostic.Range.StartLine,
			diagnostic.Range.StartColumn,
		)

		return findCursor(document, offset)
	}

	fixes := []Fix{}
	for _, diagnostic := range diagnostics {
		var (
			title   string
			edits   []Edit
			isGuess bool
		)
		switch diagnostic.Code {
		case index.CheckUnresolved:
			title, edits = buildReferenceFix(ws.Schema, ws.Index, walkCursor(diagnostic), diagnostic)
			isGuess = true

		case index.CheckMissingKey:
			title, edits = buildMissingFix(ws.Schema, walkCursor(diagnostic), diagnostic)

		case lang.CheckMisplacedEntryMode:
			title, edits = "Delete the mode", []Edit{{Range: diagnostic.Range}}

		case CheckSupportedVersion:
			title, edits = buildVersionFix(ws.Schema.Version, diagnostic)
		}

		if len(edits) > 0 {
			fixes = append(fixes, Fix{
				Title:   title,
				Code:    diagnostic.Code,
				IsGuess: isGuess,
				Edits:   map[string][]Edit{filePath: edits},
			})
		}
	}

	hasMissingKey := slices.IndexFunc(diagnostics, func(diagnostic jomini.Diagnostic) bool {
		return keyFacts[diagnostic.Code] != ""
	})
	if hasMissingKey >= 0 {
		if fix, ok := s.buildKeysFix(ws, place, diagnostics[hasMissingKey].Code); ok {
			fixes = append(fixes, fix)
		}
	}

	return fixes, nil
}

func buildVersionFix(version string, diagnostic jomini.Diagnostic) (string, []Edit) {
	supported := workspace.ToSupportedVersion(version)
	if supported == "" {
		return "", nil
	}

	return "Set to " + supported, []Edit{{Range: diagnostic.Range, Text: supported}}
}

func (s *Service) buildKeysFix(
	ws *workspace.Workspace,
	place workspace.Place,
	code string,
) (Fix, bool) {
	mod, ok := s.Workspace.LookupMod(place.Origin)
	if !ok || place.ReadOnly || mod.Descriptor.Name == "" {
		return Fix{}, false
	}

	target, ok := workspace.FindLocalizationFile(
		ws.Game,
		mod.Folder,
		mod.Descriptor.Name,
		loc.BaseLanguage,
	)
	if !ok {
		return Fix{}, false
	}

	diagnostics, _ := s.JudgeFile(ws, place.Path)
	var keys []string
	for _, diagnostic := range s.listEnabled(ws.ID, diagnostics) {
		fact, hasKey := keyFacts[diagnostic.Code]
		if key := diagnostic.Facts[fact]; hasKey && key != "" && !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}

	if len(keys) == 0 {
		return Fix{}, false
	}

	text, _ := ws.LoadSource(target)
	subject := keys[0]
	if len(keys) > 1 {
		subject = fmt.Sprintf("%d missing keys", len(keys))
	}

	title, creates := fmt.Sprintf("Add %s to %s", subject, filepath.Base(target)), ""
	if strings.TrimSpace(text) == "" {
		creates = target
		title += ", a new file"
		text = loc.Encode(loc.BaseLanguage, nil)
	}

	entries := make([]loc.Entry, len(keys))
	for position, key := range keys {
		entries[position] = loc.Entry{Key: key}
	}

	addition := loc.EncodeAddition(text, entries)
	fix := buildAppendFix(ws, target, text, addition, strings.Index(addition, `""`)+1)
	fix.Code, fix.Title, fix.Creates = code, title, creates

	return fix, true
}

func buildAppendFix(
	ws *workspace.Workspace,
	target, source, addition string,
	caret int,
) Fix {
	end := jomini.Span{Start: len(source), End: len(source)}
	whole := source + addition
	point := jomini.Span{Start: len(source) + caret, End: len(source) + caret}
	reveal := jomini.ToRange(whole, jomini.NewLines(whole), point)

	return Fix{
		Edits: map[string][]Edit{
			target: {{Range: jomini.ToRange(source, jomini.NewLines(source), end), Text: addition}},
		},
		Reveal: &Site{Place: ws.Locate(target), Line: reveal.StartLine, Range: reveal},
	}
}

func buildReferenceFix(
	schema *lang.Schema,
	modIndex *index.Index,
	cursor cursor,
	diagnostic jomini.Diagnostic,
) (string, []Edit) {
	for _, reference := range cursor.record.References {
		if reference.Span.Start != cursor.offset {
			continue
		}

		var keys []string
		for _, site := range modIndex.ListDefinitions(reference.Database) {
			keys = append(keys, modIndex.ToReference(site).Name)
		}

		database := schema.Databases[reference.Database]
		if callableDumpDatabase(database) != "" && cursor.record.Parent != nil {
			for _, dump := range symbolDatabases {
				if cursor.record.Parent.TakesDatabase(dump) {
					keys = slices.Concat(keys, schema.ListKeys(dump))
				}
			}
		}

		if guess, ok := match.FindGuess(reference.Name, slices.Values(keys)); ok {
			return "Change to " + guess, []Edit{{Range: diagnostic.Range, Text: guess}}
		}
	}

	return "", nil
}

func buildMissingFix(
	schema *lang.Schema,
	cursor cursor,
	diagnostic jomini.Diagnostic,
) (string, []Edit) {
	tree, definition, key := cursor.tree, cursor.record.Definition, diagnostic.Facts["key"]
	if definition == nil || !tree.Statements[definition.Statement].IsBlock() {
		return "", nil
	}

	database := schema.Databases[definition.Database]
	if database == nil {
		return "", nil
	}

	child := database.Field.Child(key)
	if child == nil || child.Default == "" {
		return "", nil
	}

	statement := key + " = " + child.Default
	insertion := tree.BuildInsertion(definition.Statement, []string{statement})

	return "Add " + statement, ToEdits(tree.Src, tree.Lines, []jomini.Edit{insertion})
}

func hasFolder(database *lang.Database) bool {
	return DatabaseFolder(database) != ""
}

// DraftFile returns the starter file name and text for creating a new file inside folder.
func (s *Service) DraftFile(folder string) (NewFileDraft, error) {
	ws, err := s.Workspace.FindWritable(folder)
	if err != nil {
		return NewFileDraft{}, err
	}

	place := ws.Locate(folder)
	mod, ok := s.Workspace.LookupMod(place.Origin)
	if !ok {
		return NewFileDraft{}, fmt.Errorf("the mod %s is not in the workspace", place.Origin)
	}

	dbName := place.Database
	if dbName == "" {
		if matches, _ := lang.RankDatabases(ws.Schema.Databases, place.StageRelativePath(), true); len(matches) > 0 {
			dbName = matches[0]
		}
	}

	if database := ws.Schema.Databases[dbName]; hasFolder(database) {
		namespace := buildNamespace(database, resolveModStem(mod), "")
		base := path.Base(resolveEntryRelativePath(mod, place.RelativePath, ""))

		return makeNewFileDraft(place.RelativePath, findFreeName(folder, base, path.Ext(base)), namespace), nil
	}

	if language := s.findLanguage(place.RelativePath); language != "" {
		ending := "_" + loc.ToLanguageKey(language) + ".yml"
		name := findFreeName(folder, resolveModStem(mod)+ending, ending)

		return makeNewFileDraft(place.RelativePath, name, loc.Encode(language, nil)), nil
	}

	extension := findScriptExtension(ws, place.RelativePath)

	return makeNewFileDraft(place.RelativePath, findFreeName(folder, "new_file"+extension, extension), ""), nil
}

func makeNewFileDraft(folderRel, name, text string) NewFileDraft {
	encoding := files.Classify(path.Join(folderRel, name)).DefaultEncoding()

	return NewFileDraft{Name: name, Text: files.Text{Text: text, Encoding: encoding}}
}

func findFreeName(folder, base, ending string) string {
	stem := strings.TrimSuffix(base, ending)
	free := base
	for count := 2; files.IsFile(files.Join(folder, free)) || files.IsFolder(files.Join(folder, free)); count++ {
		free = stem + "_" + strconv.Itoa(count) + ending
	}

	return free
}

func (s *Service) findLanguage(folder string) string {
	language := loc.FindFolderLanguage(folder + "/")
	languages, _ := s.Workspace.ListLanguages(s.Workspace.State().Install.ID)
	hasLanguage := slices.ContainsFunc(languages, func(installed loc.Language) bool {
		return installed.Folder == language
	})
	if hasLanguage {
		return language
	}

	return ""
}

func findScriptExtension(ws *workspace.Workspace, folder string) string {
	parent := cmp.Or(folder, ".")

	var extensions []string
	for _, file := range ws.Install.Files {
		extension := strings.ToLower(path.Ext(file.RelativePath))
		isScript := files.Classify("a/x" + extension).IsScript()
		if isScript &&
			strings.EqualFold(path.Dir(file.RelativePath), parent) &&
			!slices.Contains(extensions, extension) {
			extensions = append(extensions, extension)
		}
	}

	if len(extensions) == 1 {
		return extensions[0]
	}

	return ".txt"
}

func resolveEntryRelativePath(mod workspace.Mod, folder, prefix string) string {
	return path.Join(folder, prefix+resolveModStem(mod)+"_"+path.Base(folder)+".txt")
}

func resolveModStem(mod workspace.Mod) string {
	return files.ToSlug(filepath.Base(mod.Folder))
}

func buildNamespace(database *lang.Database, key, source string) string {
	if database == nil || database.Rule.Kind != lang.KindEvent {
		return ""
	}

	namespace, _, _ := strings.Cut(key, ".")
	tree := jomini.Parse(source)
	for statement := range tree.Children(0) {
		current := tree.Statements[statement]
		if tree.Unquoted(current.Key) == lang.EventNamespaceKey &&
			tree.Unquoted(current.Value) == namespace {
			return ""
		}
	}

	return lang.EventNamespaceKey + " = " + namespace + "\n\n"
}

// BuildOverride returns a Fix copying the definition at 1-based line and column into modID so the
// game keeps the copy, or nil when no overridable definition sits there.
func (s *Service) BuildOverride(
	filePath string,
	line, column int,
	modID string,
) (fix *Fix, err error) {
	defer func() {
		if modID == "" {
			err = nil
		}
	}()

	ws, document, err := s.loadDocument(filePath)
	if err != nil {
		return nil, err
	}

	tree := document.Tree
	place := ws.Locate(filePath)
	definition := findEntry(ws, document, jomini.ToOffset(tree.Src, tree.Lines, line, column))
	if definition == nil {
		return nil, nil
	}

	database := ws.Schema.Databases[definition.Database]
	mod, err := s.findOverrideMod(place, modID)
	if err != nil {
		return nil, err
	}

	sites := ws.Index.Resolve(lang.Reference{Database: definition.Database, Name: definition.Name})
	alreadyDefined := slices.ContainsFunc(sites, func(site index.Site) bool {
		return ws.Index.File(site).Origin == mod.ID
	})
	if alreadyDefined {
		return nil, fmt.Errorf(
			"%s defines the %s %s already",
			ws.DescribeMod(mod.ID),
			lang.DescribeDefinition(definition.Database, false),
			definition.Name,
		)
	}

	return buildOverrideFix(ws, tree, place, mod, database, definition, sites)
}

func buildOverrideFix(
	ws *workspace.Workspace,
	tree *jomini.Tree,
	place workspace.Place,
	mod workspace.Mod,
	database *lang.Database,
	definition *lang.Copy,
	sites []index.Site,
) (*Fix, error) {
	entry, side, err := writeOverride(tree, ws.Index, definition, database, sites)
	if err != nil {
		return nil, err
	}

	rivals := listRivals(ws.Index, sites, database.WinnerRule)
	folder := resolveOverrideFolder(ws.Index, place, database, rivals, side)
	prefix, ok := findPrefix(ws.Game, ws.Index, mod, folder, side, rivals)
	if !ok {
		order := "after"
		if side < 0 {
			order = "before"
		}

		return nil, fmt.Errorf("no file name in %s makes the copy load %s the other copies", folder, order)
	}

	target := files.Join(mod.Folder, resolveEntryRelativePath(mod, folder, prefix))
	source, _ := ws.LoadSource(target)
	override := buildEntryFix(ws, target, source, buildNamespace(database, definition.Name, source)+entry)
	override.Title = "Override " + definition.Name + " in " + ws.DescribeMod(mod.ID)
	override.Summary = database.WinnerRule.Describe()

	return &override, nil
}

func findEntry(ws *workspace.Workspace, document lang.Document, offset int) *lang.Copy {
	record := findCursor(document, offset).record
	for record != nil && (!record.Defines || record.Category != lang.CategoryDefinition) {
		record = record.Parent
	}

	if record == nil ||
		record.Definition.Statement == 0 ||
		!hasFolder(ws.Schema.Databases[record.Definition.Database]) {
		return nil
	}

	return record.Definition
}

func (s *Service) findOverrideMod(place workspace.Place, modID string) (workspace.Mod, error) {
	mods := s.Workspace.ListMods()
	if modID == "" {
		position := slices.IndexFunc(mods, func(mod workspace.Mod) bool {
			return !mod.Broken && !mod.External && mod.ID != place.Origin
		})
		if position < 0 {
			return workspace.Mod{}, errors.New("the workspace has no other mod that can hold the copy")
		}

		return mods[position], nil
	}

	position := slices.IndexFunc(mods, func(mod workspace.Mod) bool { return mod.ID == modID })
	if position < 0 || mods[position].Broken {
		return workspace.Mod{}, fmt.Errorf("the workspace has no mod %s with a folder", modID)
	}

	mod := mods[position]
	_, err := s.Workspace.FindWritable(mod.Folder)

	return mod, err
}

func writeOverride(
	tree *jomini.Tree,
	modIndex *index.Index,
	definition *lang.Copy,
	database *lang.Database,
	sites []index.Site,
) (string, int, error) {
	winnerRule := database.WinnerRule
	entry := tree.Text(tree.Statements[definition.Statement].Span)
	switch {
	case len(winnerRule.Modes) > 0:
		return buildModeCopy(tree, definition, database), 1, nil

	case winnerRule.Keep == lang.PolicyFirst:
		return entry, -1, nil

	case winnerRule.KeepsEvery():
		return "", 0, errors.New("the game joins every copy of a definition of this kind, so a mod adds to it instead of overriding it")

	case winnerRule.Keep == lang.PolicyPriority:
		highest := 0
		for position, site := range sites {
			if priority := int(modIndex.Occurrence(site).Priority); position == 0 || priority > highest {
				highest = priority
			}
		}

		return buildPriorityCopy(tree, definition, winnerRule, highest+1), 0, nil
	}

	return entry, 1, nil
}

func listRivals(
	modIndex *index.Index,
	sites []index.Site,
	winnerRule lang.WinnerRule,
) []index.Site {
	if len(winnerRule.Modes) == 0 {
		return sites
	}

	rivals := []index.Site{}
	for _, site := range sites {
		if modIndex.Occurrence(site).Mode != 0 {
			rivals = append(rivals, site)
		}
	}

	return rivals
}

func resolveOverrideFolder(
	modIndex *index.Index,
	place workspace.Place,
	database *lang.Database,
	rivals []index.Site,
	side int,
) string {
	if side > 0 && len(rivals) > 0 {
		last := slices.MaxFunc(rivals, func(first, second index.Site) int {
			return modIndex.ComparePaths(first.File, second.File)
		})

		return path.Dir(modIndex.File(last).RelativePath)
	}

	return path.Join(place.Stage, DatabaseFolder(database))
}

func findPrefix(
	row *game.Game,
	modIndex *index.Index,
	mod workspace.Mod,
	folder string,
	side int,
	rivals []index.Site,
) (string, bool) {
	const maxPrefix = 8

	if side == 0 {
		return "", true
	}

	others := make([]string, len(rivals))
	for position, site := range rivals {
		others[position] = modIndex.File(site).StageRelativePath()
	}

	fill := "z"
	if side < 0 {
		fill = "0"
	}

	for count := range maxPrefix + 1 {
		prefix := ""
		if count > 0 {
			prefix = strings.Repeat(fill, count) + "_"
		}

		_, trial := files.SplitStage(resolveEntryRelativePath(mod, folder, prefix), row.Stages)
		loses := slices.ContainsFunc(others, func(other string) bool {
			return files.CompareLoadOrder(trial, other)*side <= 0
		})
		if !loses {
			return prefix, true
		}
	}

	return "", false
}

func buildEntryFix(ws *workspace.Workspace, target, source, entry string) Fix {
	gap := ""
	if strings.TrimSpace(source) != "" {
		trailing := source[len(strings.TrimRight(source, "\r\n")):]
		gap = strings.Repeat("\n", max(2-strings.Count(trailing, "\n"), 0))
	}

	fix := buildAppendFix(ws, target, source, gap+entry, len(gap))
	if !files.IsFile(target) {
		fix.Creates = target
	}

	return fix
}

func buildModeCopy(
	tree *jomini.Tree,
	definition *lang.Copy,
	database *lang.Database,
) string {
	statement := tree.Statements[definition.Statement]
	entry := "REPLACE:" + tree.Src[definition.Span.Start:statement.Span.End]
	isWrapped := slices.ContainsFunc(database.Rule.Sources, func(src lang.DatabaseSource) bool {
		return src.Inside != "" && src.Inside != "**"
	})
	if !isWrapped || statement.Parent == 0 {
		return entry
	}

	holder := tree.Statements[statement.Parent]

	return tree.Text(holder.Key) + " = {\n" + cmp.Or(tree.Indentation(), "\t") + entry + "\n}"
}

func buildPriorityCopy(
	tree *jomini.Tree,
	definition *lang.Copy,
	winnerRule lang.WinnerRule,
	priority int,
) string {
	statement := tree.Statements[definition.Statement]
	edit := tree.BuildInsertion(
		definition.Statement,
		[]string{winnerRule.PriorityKey + " = " + strconv.Itoa(priority)},
	)
	if child, ok := tree.FindChild(definition.Statement, winnerRule.PriorityKey); ok {
		edit = jomini.Edit{Span: tree.Statements[child].Value, Text: strconv.Itoa(priority)}
	}

	text := jomini.ApplyEdits(tree.Src, []jomini.Edit{edit})

	return text[statement.Span.Start : statement.Span.End+len(edit.Text)-(edit.Span.End-edit.Span.Start)]
}
