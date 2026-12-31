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

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/engine/loc"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/match"
	"paradox-modding-tools/services/workspace"
)

// Fix is one quick fix offered for a diagnostic, or an override.
type Fix struct {
	Title   string               `json:"title"`
	Code    string               `json:"code"`
	IsGuess bool                 `json:"isGuess,omitempty"`
	Edits   []workspace.FileEdit `json:"edits"`
	Reveal  *workspace.Site      `json:"reveal,omitempty"`
	Summary string               `json:"summary,omitempty"`
}

// Format returns the edits formatting a script file while keeping its indentation, or an empty
// list for read-only, non-script or unparseable files.
func (s *Service) Format(filePath string, tabSize int, insertSpaces bool) ([]workspace.Edit, error) {
	ws, tree, err := s.loadTree(filePath)
	if err != nil {
		return nil, err
	}

	place := ws.Locate(filePath)
	if place.ReadOnly || !place.Format.IsScript() || len(tree.Diagnostics) > 0 {
		return []workspace.Edit{}, nil
	}

	unit := tree.Indentation()
	if unit == "" {
		unit = "\t"
		if insertSpaces && tabSize > 0 {
			unit = strings.Repeat(" ", tabSize)
		}
	}

	return workspace.ToEdits(tree.Src, tree.Lines, tree.Format(unit)), nil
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
	fixes := []Fix{}
	for _, diagnostic := range diagnostics {
		var (
			title   string
			edits   []workspace.Edit
			isGuess bool
		)
		switch diagnostic.Code {
		case index.CheckUnresolved:
			at := diagnostic.Range
			offset := jomini.ToOffset(tree.Src, tree.Lines, at.StartLine, at.StartColumn)
			title, edits = buildReferenceFix(ws.Schema, ws.Index, findCursor(document, offset), diagnostic)
			isGuess = true

		case lang.CheckMisplacedEntryMode:
			title, edits = "Delete the mode", []workspace.Edit{{Range: diagnostic.Range}}

		case CheckSupportedVersion:
			title, edits = buildVersionFix(ws.Schema.Version, diagnostic)
		}

		if len(edits) > 0 {
			fixes = append(fixes, Fix{
				Title:   title,
				Code:    diagnostic.Code,
				IsGuess: isGuess,
				Edits:   []workspace.FileEdit{workspace.MakeFileEdit(filePath, tree.Src, edits)},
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

func buildVersionFix(version string, diagnostic jomini.Diagnostic) (string, []workspace.Edit) {
	supported := workspace.ToSupportedVersion(version)
	if supported == "" {
		return "", nil
	}

	return "Set to " + supported, []workspace.Edit{{Range: diagnostic.Range, Text: supported}}
}

func (s *Service) buildKeysFix(
	ws *workspace.Workspace,
	place workspace.Place,
	code string,
) (Fix, bool) {
	mod, err := s.Workspace.LookupMod(place.Origin)
	if err != nil || place.ReadOnly || mod.Descriptor.Name == "" {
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

	target = cmp.Or(findKeysFile(ws, place.Origin, keys[0]), target)
	text, _ := ws.LoadSource(target)
	subject := keys[0]
	if len(keys) > 1 {
		subject = lang.DescribeCount(len(keys)) + " missing keys"
	}

	title := fmt.Sprintf("Add %s to %s", subject, filepath.Base(target))
	if strings.TrimSpace(text) == "" {
		title += ", a new file"
	}

	entries := make([]loc.Entry, len(keys))
	for position, key := range keys {
		entries[position] = loc.Entry{Key: key}
	}

	addition := loc.EncodeAddition(text, loc.BaseLanguage, entries)
	fix := buildAppendFix(ws, target, text, addition, strings.Index(addition, `""`)+1)
	fix.Code, fix.Title = code, title

	return fix, true
}

// findKeysFile returns the mod's localization file with the most keys that begin as key does, by
// the longest beginning that any of them shares, or "" where none does.
func findKeysFile(ws *workspace.Workspace, origin, key string) string {
	end := strings.LastIndexAny(key, "._")
	if end < 0 {
		return ""
	}

	found, most := "", 0
	for _, pos := range ws.Index.ListOwnFiles() {
		file, count := ws.Index.Files[pos], 0
		for _, entry := range ws.Index.Occurrences[pos] {
			if file.Origin == origin && entry.Role == index.RoleLocalizes &&
				ws.Index.Languages.Texts[entry.Language] == loc.BaseLanguage &&
				strings.HasPrefix(ws.Index.Names.Texts[entry.Name], key[:end+1]) {
				count++
			}
		}

		if count > most {
			found, most = file.Path, count
		}
	}

	if found == "" {
		return findKeysFile(ws, origin, key[:end])
	}

	return found
}

func buildAppendFix(
	ws *workspace.Workspace,
	target, source, addition string,
	caret int,
) Fix {
	whole := source + addition
	point := jomini.Span{Start: len(source) + caret, End: len(source) + caret}
	reveal := jomini.ToRange(whole, jomini.NewLines(whole), point)

	return Fix{
		Edits:  []workspace.FileEdit{workspace.MakeAddition(target, source, addition)},
		Reveal: &workspace.Site{Place: ws.Locate(target), Line: reveal.StartLine, Range: reveal},
	}
}

func buildReferenceFix(
	schema *lang.Schema,
	modIndex *index.Index,
	cursor cursor,
	diagnostic jomini.Diagnostic,
) (string, []workspace.Edit) {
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
			for _, dump := range lang.EffectTriggerDatabases {
				if cursor.record.Parent.TakesDatabase(dump) {
					keys = slices.Concat(keys, schema.ListKeys(dump))
				}
			}
		}

		if guess, ok := match.FindGuess(reference.Name, slices.Values(keys)); ok {
			return "Change to " + guess, []workspace.Edit{{Range: diagnostic.Range, Text: guess}}
		}
	}

	return "", nil
}

func hasFolder(database *lang.Database) bool {
	return lang.DatabaseFolder(database) != ""
}

// DraftFile returns the edit that makes a new file inside folder, with a free name and the text
// such a file starts with.
func (s *Service) DraftFile(folder string) (workspace.FileEdit, error) {
	ws, err := s.Workspace.FindWritable(folder)
	if err != nil {
		return workspace.FileEdit{}, err
	}

	place := ws.Locate(folder)
	mod, err := s.Workspace.LookupMod(place.Origin)
	if err != nil {
		return workspace.FileEdit{}, err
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

		return draftFile(folder, base, path.Ext(base), namespace), nil
	}

	if language := s.findLanguage(place.RelativePath); language != "" {
		ending := "_" + loc.ToLanguageKey(language) + ".yml"

		return draftFile(folder, resolveModStem(mod)+ending, ending, loc.Encode(language, nil)), nil
	}

	extension := findScriptExtension(ws, place.RelativePath)

	return draftFile(folder, "new_file"+extension, extension, ""), nil
}

func draftFile(folder, base, ending, text string) workspace.FileEdit {
	return workspace.FileEdit{
		Path:  files.Join(folder, findFreeName(folder, base, ending)),
		Edits: []workspace.Edit{{Range: jomini.ToLineRange(1), Text: text}},
	}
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
		isScript := game.Classify("a/x" + extension).IsScript()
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
	if database == nil || database.Facts.Kind != lang.KindEvent {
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
// game keeps the copy, or nil when no overridable definition sits there. The constants and the
// scripted definitions it uses of its own file come with it.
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

	sites := ws.Index.Resolve(ws.Schema, definition.ToReference())
	alreadyDefined := slices.ContainsFunc(sites, func(site index.Site) bool {
		return ws.Index.File(site).Origin == mod.ID
	})
	if alreadyDefined {
		return nil, fmt.Errorf(
			"%s defines the %s %s already",
			ws.DescribeMod(mod.ID),
			ws.Schema.DescribeDefinition(definition.Database, false),
			definition.Name,
		)
	}

	return buildOverrideFix(ws, document, place, mod, database, definition, sites)
}

func buildOverrideFix(
	ws *workspace.Workspace,
	document lang.Document,
	place workspace.Place,
	mod workspace.Mod,
	database *lang.Database,
	definition *lang.Copy,
	sites []index.Site,
) (*Fix, error) {
	entry, side, err := writeOverride(ws, document.Tree, definition, database, sites)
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
	held := ws.WalkText(ws.Locate(target), source)
	entry, err = writeWithLocals(ws, document, definition, entry, held)
	if err != nil {
		return nil, err
	}

	override := buildEntryFix(ws, target, source, buildNamespace(database, definition.Name, source)+entry)
	override.Title = "Override " + definition.Name + " in " + ws.DescribeMod(mod.ID)
	override.Summary = database.DescribeWinner()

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
	if modID == "" {
		mods := s.Workspace.ListMods()
		position := slices.IndexFunc(mods, func(mod workspace.Mod) bool {
			return !mod.Broken && !mod.External && mod.ID != place.Origin
		})
		if position < 0 {
			return workspace.Mod{}, errors.New("the workspace has no other mod that can hold the copy")
		}

		return mods[position], nil
	}

	mod, err := s.Workspace.LookupModFolder(modID)
	if err != nil {
		return workspace.Mod{}, err
	}

	_, err = s.Workspace.FindWritable(mod.Folder)

	return mod, err
}

func writeOverride(
	ws *workspace.Workspace,
	tree *jomini.Tree,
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
		return "", 0, fmt.Errorf(
			"the game joins every copy of %s, so a mod adds to it instead of overriding it",
			lang.WithArticle(ws.Schema.DescribeDefinition(database.Name, false)),
		)

	case winnerRule.Keep == lang.PolicyPriority:
		highest := 0
		for position, site := range sites {
			if priority := int(ws.Index.Occurrence(site).Priority); position == 0 || priority > highest {
				highest = priority
			}
		}

		return buildPriorityCopy(tree, definition, database.Facts.Keep.Priority, highest+1), 0, nil
	}

	return entry, 1, nil
}

// writeWithLocals returns entry, a copy of definition, behind the constants and the scripted
// definitions of document that it uses and target lacks. It fails where target writes one of them
// otherwise.
func writeWithLocals(
	ws *workspace.Workspace,
	document lang.Document,
	definition *lang.Copy,
	entry string,
	target lang.Document,
) (string, error) {
	copied := ""
	for _, statement := range listLocals(document, definition.Statement) {
		local := document.Records[statement].Definition
		text := writeLocal(document.Tree, statement)
		held := target.FindDefinition(local.ToReference(), len(target.Records))
		switch {
		case held == nil:
			copied += text + "\n"

		case writeLocal(target.Tree, held.Statement) != text:
			return "", fmt.Errorf(
				"%s has a %s %s that differs from the one %s uses",
				path.Base(target.File.RelativePath),
				ws.Schema.DescribeDefinition(local.Database, false),
				local.Name,
				definition.Name,
			)
		}
	}

	if copied != "" {
		copied += "\n"
	}

	return copied + entry, nil
}

// listLocals returns the definitions statement's file has for itself that it uses, with those they
// use in turn, in the file's order.
func listLocals(document lang.Document, statement int32) []int32 {
	users := []int32{statement}
	for position := 0; position < len(users); position++ {
		user := users[position]
		used := document.Tree.ConstantsUsed(user)
		for _, record := range document.Records[user:document.Tree.Statements[user].Last] {
			for _, reference := range record.References {
				local := document.FindDefinition(reference, len(document.Records))
				if local != nil && local.Local && local.Database != lang.ConstantsDatabase {
					used = append(used, local.Statement)
				}
			}
		}

		for _, local := range used {
			if !slices.Contains(users, local) {
				users = append(users, local)
			}
		}
	}

	return slices.Sorted(slices.Values(users[1:]))
}

// writeLocal returns a local definition's script with its lead, as the scripted_trigger before it,
// and the same line ends whatever its file has.
func writeLocal(tree *jomini.Tree, statement int32) string {
	span := tree.Statements[statement].Span
	if lead, ok := tree.FindLead(statement); ok {
		span.Start = tree.Statements[lead].Span.Start
	}

	return strings.ReplaceAll(tree.Text(span), "\r\n", "\n")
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

	return path.Join(place.Stage, lang.DatabaseFolder(database))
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

		_, trial := game.SplitStage(resolveEntryRelativePath(mod, folder, prefix), row.Stages)
		loses := slices.ContainsFunc(others, func(other string) bool {
			return game.CompareLoadOrder(trial, other)*side <= 0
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

	return buildAppendFix(ws, target, source, gap+entry, len(gap))
}

func buildModeCopy(
	tree *jomini.Tree,
	definition *lang.Copy,
	database *lang.Database,
) string {
	statement := tree.Statements[definition.Statement]
	entry := "REPLACE:" + tree.Src[definition.Span.Start:statement.Span.End]
	if !database.IsWrapped() || statement.Parent == 0 {
		return entry
	}

	holder := tree.Statements[statement.Parent]

	return tree.Text(holder.Key) + " = {\n" + cmp.Or(tree.Indentation(), "\t") + entry + "\n}"
}

func buildPriorityCopy(
	tree *jomini.Tree,
	definition *lang.Copy,
	priorityKey string,
	priority int,
) string {
	statement := tree.Statements[definition.Statement]
	edit := tree.BuildInsertion(
		definition.Statement,
		[]string{priorityKey + " = " + strconv.Itoa(priority)},
	)
	if child, ok := tree.FindChild(definition.Statement, priorityKey); ok {
		edit = jomini.Edit{Span: tree.Statements[child].Value, Text: strconv.Itoa(priority)}
	}

	before := tree.Src[statement.Span.Start:edit.Span.Start]
	after := tree.Src[edit.Span.End:statement.Span.End]

	return before + edit.Text + after
}
