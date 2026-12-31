package mcp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/engine/loc"
	"paradox-modding-tools/internal/engine/patch"
	"paradox-modding-tools/internal/engine/schema"
	"paradox-modding-tools/internal/match"
	"paradox-modding-tools/services/almanac"
	"paradox-modding-tools/services/editor"
	"paradox-modding-tools/services/health"
	"paradox-modding-tools/services/wiki"
	"paradox-modding-tools/services/workspace"
)

type editorPosition struct {
	Path   string `json:"path" jsonschema:"the file's absolute path"`
	Line   int    `json:"line" jsonschema:"the line, counted from one"`
	Column int    `json:"column" jsonschema:"the column, counted from one"`
}

type fileRequest struct {
	Path string `json:"path" jsonschema:"the file's absolute path"`
}

type judgeRequest struct {
	Path string `json:"path" jsonschema:"the file's absolute path"`
	Text string `json:"text,omitempty" jsonschema:"text to judge in place of the file's own; leave it out for the file as it is"`
}

type searchRequest struct {
	Search string `json:"search" jsonschema:"the text to find"`
	Limit  int    `json:"limit,omitempty" jsonschema:"the most answers wanted; 50 if left out"`
}

type diagnosticFilter struct {
	Mod      string `json:"mod,omitempty" jsonschema:"a mod's id: only the diagnostics about it"`
	Code     string `json:"code,omitempty" jsonschema:"a check's code from list_checks, such as wrong-scope or language-coverage"`
	Severity string `json:"severity,omitempty" jsonschema:"critical, error, warning or info"`
	Limit    int    `json:"limit,omitempty" jsonschema:"the most diagnostics wanted; 50 if left out"`
}

type canvasRequest struct {
	Subject string          `json:"subject" jsonschema:"a node's id from find_subjects, such as events:my_mod.0001 or goods:books"`
	Filter  *almanac.Filter `json:"filter,omitempty" jsonschema:"what is drawn, every part given; Almanac's defaults if left out"`
}

type nodeRequest struct {
	ID string `json:"id" jsonschema:"the node's id, as find_subjects and build_canvas give it"`
}

type wikiPageRequest struct {
	Title string `json:"title" jsonschema:"the wiki page's title, as search_pages gives it"`
}

type lexiconFilter struct {
	Database string `json:"database" jsonschema:"effect, trigger, event_target, scope_type, modifier, on_action or data_function"`
	Search   string `json:"search,omitempty" jsonschema:"text the row's key holds"`
	Since    string `json:"since,omitempty" jsonschema:"a game version from list_patches: only what the game changed after it"`
	Limit    int    `json:"limit,omitempty" jsonschema:"the most rows wanted; 50 if left out"`
}

type patchFilter struct {
	Version string `json:"version" jsonschema:"the game version, as list_patches gives it"`
	Mod     string `json:"mod,omitempty" jsonschema:"a mod's id: only the articles that touch it"`
	Search  string `json:"search,omitempty" jsonschema:"text an article, a key or a file's path holds"`
	Limit   int    `json:"limit,omitempty" jsonschema:"the most rows of each list wanted; 50 if left out"`
}

type guideRequest struct {
	Topic string `json:"topic,omitempty" jsonschema:"pages, workflow, rules or workspace; leave it out for the list"`
}

type folderDatabase struct {
	database *lang.Database
	folder   string
}

const (
	defaultLimit = 50
	settingTips  = "general.tips"

	guideTopics = `PMT's guide has four topics:
- pages: each page of PMT and its controls, and what show can bring to the front on it.
- workflow: how to make a change with PMT's tools, from finding a key to judging the file.
- rules: for each of the game's folders, which copy the game keeps when several definitions share a key, and what a ` +
		`mod writes to override one.
- workspace: the open workspace's game, its mods in load order with their folders, and the game's folders.`

	guideWorkflow = `How to make a change with PMT:
1. Find what to change. find_symbols finds a definition by its title or key in the mods and the game; definition and ` +
		`references follow a key; list_symbols lists a file's definitions; search_text searches the files' text. ` +
		`read_file reads any file of the workspace or the game, with the user's unsaved text.
2. Learn what is valid. hover says what a symbol, field or value is, complete lists what fits at a position, and ` +
		`signature what an effect, scripted effect or scripted trigger takes. build_lexicon lists the game's effects, ` +
		`triggers, event targets, scope types, modifiers, on actions and data functions; search_pages and read_page ` +
		`read the game's wiki.
   After a game update, list_patches lists the game's versions and read_patch gives what one changed: the ` +
		`Modding Co-op's notes, renamed keys, changed symbols and changed game files. build_lexicon with since ` +
		`lists what changed after a version.
3. Write it in the mod that should own it, never in the game's files: with your own file tools, or with ` +
		`apply_edit, rename and write_scaffold, which preview first.
4. Check it. diagnose the file, or your text before you write it. build_report gives Health's diagnostics: how the ` +
		`mods touch the same definitions and files, each mod's own diagnostics, and each language's coverage of its ` +
		`localization (the language-coverage check). Fix the diagnostics you brought in.
5. Show the user. show opens the file at the lines you changed, or the page that shows the result, such as an ` +
		`event you wired in Almanac.

Almanac: find_subjects finds an event, an on action, a decision, a scripted effect, a good, a building, a ` +
		`production method or a technology. build_canvas gives what Almanac draws of one: what fires an event and ` +
		`what it fires, who produces and who consumes a good, a building's levels and production methods, a ` +
		`technology's tree. build_detail gives one node's texts, script, relations and cost.

Localization: a mod's localization files are YAML under localization/<language>/, each beginning with ` +
		`l_<language>: and saved with a byte order mark. write_scaffold writes the keys a language lacks, with the ` +
		`base language's text as the placeholder.`

	guideShow = `What show brings to the front. A file in Code: path, with startLine and endLine to select lines, ` +
		`and for a coat-of-arms file coat, drawn in the Visual view, and picks, the option each of its random lists ` +
		`is drawn at. A word looked up in Code's Wiki pane: lookup. A page: page, its id, and query, which the ` +
		`pages below take; the others take none. show verifies each and says what is wrong instead of showing it.`
)

var readsOnly = &sdk.ToolAnnotations{ReadOnlyHint: true}

func (s *Service) addEditorTools(server *sdk.Server) {
	sdk.AddTool(server, &sdk.Tool{
		Name:        "diagnose",
		Title:       "Check a file for diagnostics",
		Annotations: readsOnly,
		Description: "Lists a file's diagnostics as PMT's editor shows them, or the diagnostics " +
			"of text you would write there.",
	}, answer(func(request judgeRequest) ([]jomini.Diagnostic, error) {
		if request.Text != "" {
			return s.Editor.JudgeText(request.Path, request.Text)
		}

		return s.Editor.Judge(request.Path)
	}))

	sdk.AddTool(server, &sdk.Tool{
		Name:        "definition",
		Title:       "Find where a key is defined",
		Annotations: readsOnly,
		Description: "Finds where the key at a position is defined, in the mods and the game.",
	}, answer(func(request editorPosition) ([]workspace.Site, error) {
		return s.Editor.Definition(request.Path, request.Line, request.Column)
	}))

	sdk.AddTool(server, &sdk.Tool{
		Name:        "references",
		Title:       "Find where a key is referred to",
		Annotations: readsOnly,
		Description: "Finds every place the key at a position is defined or referred to.",
	}, answer(func(request editorPosition) ([]workspace.Site, error) {
		return s.Editor.References(request.Path, request.Line, request.Column)
	}))

	sdk.AddTool(server, &sdk.Tool{
		Name:        "list_symbols",
		Title:       "List a file's definitions",
		Annotations: readsOnly,
		Description: "Lists a file's definitions, nested as they are written, or a localization " +
			"file's keys.",
	}, answer(func(request fileRequest) ([]editor.DocumentSymbol, error) {
		return s.Editor.ListDocumentSymbols(request.Path)
	}))

	sdk.AddTool(server, &sdk.Tool{
		Name:        "find_symbols",
		Title:       "Find definitions by title or key",
		Annotations: readsOnly,
		Description: "Finds definitions in the mods and the game by the title the game shows or by " +
			"their key. Each answer has both; the title is empty where the game shows none.",
	}, answer(func(request searchRequest) ([]editor.WorkspaceSymbol, error) {
		return s.Editor.FindSymbols(request.Search, false, resolveLimit(request.Limit, defaultLimit))
	}))

	sdk.AddTool(server, &sdk.Tool{
		Name:        "complete",
		Title:       "List what fits at a position",
		Annotations: readsOnly,
		Description: "Lists what can be written at a position: the keys and values that fit there.",
	}, answer(func(request editorPosition) (editor.CompletionList, error) {
		return s.Editor.Complete(request.Path, request.Line, request.Column)
	}))

	sdk.AddTool(server, &sdk.Tool{
		Name:        "hover",
		Title:       "Look up a symbol, field or definition",
		Annotations: readsOnly,
		Description: "Says what the symbol, field, definition or value at a position is and where " +
			"it is defined, as PMT's hover card does.",
	}, answer(func(request editorPosition) (*editor.HoverCard, error) {
		return s.Editor.Hover(request.Path, request.Line, request.Column)
	}))

	sdk.AddTool(server, &sdk.Tool{
		Name:        "signature",
		Title:       "Look up what an effect takes",
		Annotations: readsOnly,
		Description: "Says what the effect, scripted effect or scripted trigger being filled in " +
			"at a position takes.",
	}, answer(func(request editorPosition) (*editor.Signature, error) {
		return s.Editor.Signature(request.Path, request.Line, request.Column)
	}))
}

func (s *Service) addPageTools(server *sdk.Server) {
	sdk.AddTool(server, &sdk.Tool{
		Name:        "build_report",
		Title:       "Get Health's diagnostics",
		Annotations: readsOnly,
		Description: "Gives Health's diagnostics for the workspace's load order: conflicts across " +
			"mods, each mod's own diagnostics, and each language's localization coverage (the " +
			"language-coverage check). The diagnostics come in groups: conflicts, what the game's patches " +
			"changed under the mods, and each mod, with tallies by severity and check. A diagnostic's " +
			"count says how many it folds.",
	}, answer(s.buildReport))

	sdk.AddTool(server, &sdk.Tool{
		Name:        "list_overview",
		Title:       "Count what each mod holds",
		Annotations: readsOnly,
		Description: "Counts what each mod holds: its definitions by database, its files and its " +
			"localization keys.",
	}, answer(func(struct{}) ([]health.Overview, error) {
		return s.Health.ListOverview()
	}))

	sdk.AddTool(server, &sdk.Tool{
		Name:        "list_checks",
		Title:       "List Health's checks",
		Annotations: readsOnly,
		Description: "Lists Health's checks: each one's code, question, severity and message, and " +
			"in whenElsewhere the message where only a mod that this one does not depend on has the key.",
	}, answer(func(struct{}) (any, error) {
		return s.Health.ListChecks(), nil
	}))

	sdk.AddTool(server, &sdk.Tool{
		Name:        "find_subjects",
		Title:       "Find what Almanac draws",
		Annotations: readsOnly,
		Description: "Finds what Almanac can draw, by key or title: events, on actions, " +
			"decisions, messages and scripted effects, and the games' goods, buildings, " +
			"production methods, technologies, innovations and advances.",
	}, answer(func(request searchRequest) ([]almanac.Node, error) {
		return s.Almanac.FindSubjects(
			request.Search, resolveLimit(request.Limit, defaultLimit),
		), nil
	}))

	sdk.AddTool(server, &sdk.Tool{
		Name:        "build_canvas",
		Title:       "Draw a subject as Almanac does",
		Annotations: readsOnly,
		Description: "Gives what Almanac draws of a subject, as nodes and the wires between them. " +
			"An event, on action, decision, message or scripted effect: what fires it and what it " +
			"fires, step by step, each firing with the blocks it sits in and its delay. A good: " +
			"the buildings that produce it with what they consume, and the buildings and needs " +
			"that consume it. A building or a production method: its levels with what each " +
			"produces, consumes, employs, costs and gives, its production methods and what the " +
			"filter's picked ones come to. A technology, an innovation or an advance: its tree, " +
			"with what each requires, gives and unlocks.",
	}, answer(s.buildCanvas))

	sdk.AddTool(server, &sdk.Tool{
		Name:        "build_detail",
		Title:       "Read an Almanac node",
		Annotations: readsOnly,
		Description: "Gives one Almanac node's detail: what it is listed under and costs, its " +
			"texts, what it fires and what fires it, every relation it has to goods, buildings " +
			"and technologies, the game rules it reads, the game's copy it replaces, and its " +
			"script.",
	}, answer(s.buildDetail))
}

func (s *Service) addReferenceTools(server *sdk.Server) {
	sdk.AddTool(server, &sdk.Tool{
		Name:        "search_pages",
		Title:       "Search the game's wiki",
		Annotations: readsOnly,
		Description: "Finds the game wiki's modding pages that hold a search text.",
	}, answer(func(request searchRequest) ([]string, error) {
		pages, err := s.Wiki.SearchPages(request.Search)

		return pages[:min(len(pages), resolveLimit(request.Limit, defaultLimit))], err
	}))

	sdk.AddTool(server, &sdk.Tool{
		Name:        "read_page",
		Title:       "Read a wiki page",
		Annotations: readsOnly,
		Description: "Reads a page of the game's wiki, as HTML.",
	}, answer(func(request wikiPageRequest) (wiki.Page, error) {
		return s.Wiki.ReadPage(request.Title)
	}))

	sdk.AddTool(server, &sdk.Tool{
		Name:        "build_lexicon",
		Title:       "Look up the game's effects and triggers",
		Annotations: readsOnly,
		Description: "Lists the game's effects, triggers, event targets, scope types, modifiers, " +
			"on actions or data functions, each with what it does and where it runs. With since, " +
			"only the ones the game added, changed or removed after that version, each with what " +
			"happened to it and in which version.",
	}, answer(s.buildLexicon))

	sdk.AddTool(server, &sdk.Tool{
		Name:        "list_patches",
		Title:       "List the game's patches",
		Annotations: readsOnly,
		Description: "Lists the game's patches (its versions), newest first: each one's page of " +
			"patch notes on the wiki, to read with read_page, whether what it changed is known, " +
			"and the user's mods made for it. Use this and read_patch for any question about a " +
			"game update, before the web.",
	}, answer(func(struct{}) (any, error) {
		return s.PatchCenter.ListPatches()
	}))

	sdk.AddTool(server, &sdk.Tool{
		Name:        "read_patch",
		Title:       "Read what a game patch changed",
		Annotations: readsOnly,
		Description: "Gives what one game patch changed for modders, against the version before " +
			"it: the Modding Co-op's written notes as HTML, the keys it renamed, the symbols and " +
			"game definitions it added, changed or removed, and the game files it changed. " +
			"build_report says which of these a mod runs into.",
	}, answer(s.readPatch))
}

func (s *Service) addAppTools(server *sdk.Server) {
	sdk.AddTool(server, &sdk.Tool{
		Name:        "read_guide",
		Title:       "Read PMT's guide",
		Annotations: readsOnly,
		Description: "Reads PMT's guide: its pages and their controls, how to make a change with " +
			"PMT, which copy the game keeps of a definition in each folder, or the open " +
			"workspace's mods and folders.",
	}, answer(s.readGuide))

	sdk.AddTool(server, &sdk.Tool{
		Name:        "describe_view",
		Title:       "See what is in front of you",
		Annotations: readsOnly,
		Description: "Says what the user has in front of them in PMT: the page shown, what it " +
			"shows, and the file, lines or subject they have selected.",
	}, answer(s.describeView))

	sdk.AddTool(server, &sdk.Tool{
		Name:        "show",
		Title:       "Show something in PMT",
		Annotations: readsOnly,
		Description: "Brings a file, a page or a Wiki lookup to the front in PMT's main app " +
			"window. read_guide's pages topic says what each page can show.",
	}, answer(s.show))
}

func answer[In, Out any](respond func(In) (Out, error)) sdk.ToolHandlerFor[In, any] {
	return func(
		_ context.Context, _ *sdk.CallToolRequest, input In,
	) (*sdk.CallToolResult, any, error) {
		output, err := respond(input)

		return nil, output, err
	}
}

func resolveLimit(limit, fallback int) int {
	if limit < 1 {
		return fallback
	}

	return limit
}

func (s *Service) buildReport(filter diagnosticFilter) (health.Report, error) {
	var errs []error
	if filter.Mod != "" {
		errs = append(errs, s.verifyMod(filter.Mod))
	}

	if filter.Code != "" {
		errs = append(errs, s.verifyCheckCode(filter.Code))
	}

	severityRows := s.Health.ListSeverities()
	severities := make([]string, 0, len(severityRows))
	for _, row := range severityRows {
		severities = append(severities, string(row.Key))
	}

	if filter.Severity != "" && !slices.Contains(severities, filter.Severity) {
		errs = append(errs, fmt.Errorf(
			"a diagnostic's severity is %s, not %q",
			lang.JoinList(severities, "or"), filter.Severity,
		))
	}

	if err := errors.Join(errs...); err != nil {
		return health.Report{}, err
	}

	report, err := s.Health.BuildReport(nil)
	room := resolveLimit(filter.Limit, defaultLimit)
	pick := func(diagnostics []health.Diagnostic) []health.Diagnostic {
		matches := make([]health.Diagnostic, 0, len(diagnostics))
		for _, diag := range diagnostics {
			modMatches := filter.Mod == "" || diag.Origin == filter.Mod ||
				slices.Contains(diag.Mods, filter.Mod)
			codeMatches := filter.Code == "" || diag.Code == filter.Code
			severityMatches := filter.Severity == "" || string(diag.Severity) == filter.Severity
			if modMatches && codeMatches && severityMatches {
				matches = append(matches, diag)
			}
		}

		matches = matches[:min(len(matches), room)]
		room -= len(matches)

		return matches
	}

	// Health caches the built report, so trim diagnostics on a shallow copy.
	report.Conflicts.Diagnostics = pick(report.Conflicts.Diagnostics)
	report.Patch.Diagnostics = pick(report.Patch.Diagnostics)
	report.Mods = slices.Clone(report.Mods)
	for pos := range report.Mods {
		group := &report.Mods[pos]
		group.Diagnostics = pick(group.Diagnostics)
		group.Languages = pick(group.Languages)
	}

	return report, err
}

func (s *Service) buildCanvas(request canvasRequest) (almanac.Canvas, error) {
	filter := s.Almanac.Defaults()
	if request.Filter != nil {
		filter = *request.Filter
	}

	drawn, err := s.Almanac.BuildCanvas(request.Subject, filter)

	return drawn, hintNode(err)
}

func (s *Service) buildDetail(request nodeRequest) (almanac.Detail, error) {
	detail, err := s.Almanac.BuildDetail(request.ID)

	return detail, hintNode(err)
}

func (s *Service) buildLexicon(filter lexiconFilter) ([]editor.LexiconRow, error) {
	end := ""
	if filter.Since != "" {
		end = s.Workspace.State().Install.Version
	}

	rows, err := s.Editor.BuildLexicon(filter.Database, filter.Since, end)
	rowKey := func(row editor.LexiconRow) string { return row.Key }

	return pickRows(rows, filter.Search, filter.Limit, rowKey), err
}

func (s *Service) readPatch(filter patchFilter) (patch.Patch, error) {
	errs := []error{s.verifyPatch(filter.Version)}
	if filter.Mod != "" {
		errs = append(errs, s.verifyMod(filter.Mod))
	}

	if err := errors.Join(errs...); err != nil {
		return patch.Patch{}, err
	}

	gamePatch, err := s.PatchCenter.FindPatch(filter.Version)
	if err == nil && gamePatch.Version == "" {
		err = fmt.Errorf(
			"PMT does not know what %s changed; list_patches marks the versions it knows as "+
				"known, and read_page reads this one's patch notes from the wiki",
			filter.Version,
		)
	}

	if err != nil || filter.Mod == "" {
		return cutPatch(gamePatch, filter), err
	}

	ties, err := s.PatchCenter.ListTies()
	gamePatch.Articles = slices.DeleteFunc(
		slices.Clone(gamePatch.Articles),
		func(article patch.Article) bool {
			for _, tie := range ties {
				if tie.ModID == filter.Mod && tie.Version == filter.Version && tie.ID == article.ID {
					return false
				}
			}

			return true
		},
	)

	return cutPatch(gamePatch, filter), err
}

func cutPatch(gamePatch patch.Patch, filter patchFilter) patch.Patch {
	changeKey := func(change schema.KeyChange) string { return change.Key }
	gamePatch.Articles = pickRows(
		gamePatch.Articles, filter.Search, filter.Limit,
		func(article patch.Article) string { return article.Title + " " + article.HTML },
	)
	gamePatch.KeyRenames = pickRows(
		gamePatch.KeyRenames, filter.Search, filter.Limit,
		func(rename patch.KeyRename) string { return rename.Key + " " + rename.Replacement },
	)
	gamePatch.DumpChanges = pickRows(
		gamePatch.DumpChanges, filter.Search, filter.Limit, changeKey,
	)
	gamePatch.DefinitionChanges = pickRows(
		gamePatch.DefinitionChanges, filter.Search, filter.Limit, changeKey,
	)
	gamePatch.GameFiles = pickRows(
		gamePatch.GameFiles, filter.Search, filter.Limit,
		func(file patch.GameFile) string { return file.RelativePath },
	)

	return gamePatch
}

func pickRows[T any](rows []T, searchText string, limit int, text func(row T) string) []T {
	search := match.ParseSearch(searchText)
	matched := []T{}
	for _, row := range rows {
		if search.Fits(text(row)) {
			matched = append(matched, row)
		}
	}

	return matched[:min(len(matched), resolveLimit(limit, defaultLimit))]
}

func (s *Service) readGuide(request guideRequest) (string, error) {
	switch request.Topic {
	case "":
		return guideTopics, nil

	case "pages":
		return s.describePages(), nil

	case "workflow":
		return guideWorkflow, nil

	case "rules":
		return s.describeRules()

	case "workspace":
		return s.describeWorkspace()
	}

	return "", fmt.Errorf(
		"PMT's guide has no topic %q; its topics are pages, workflow, rules and workspace",
		request.Topic,
	)
}

func (s *Service) describePages() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	var guide strings.Builder
	for _, page := range s.pages {
		fmt.Fprintf(
			&guide, "# %s (%s)\n\n%s\n\n",
			page.Title, page.ID, strings.Join(page.Help, "\n\n"),
		)
	}

	guide.WriteString(guideShow)

	var pageIDs []string
	keysByPage := make(map[string][]string)
	for _, row := range queryKeys {
		if _, ok := keysByPage[row.Page]; !ok {
			pageIDs = append(pageIDs, row.Page)
		}

		values := ""
		if len(row.Values) > 0 {
			values = lang.JoinList(row.Values, "or") + ": "
		}

		keysByPage[row.Page] = append(
			keysByPage[row.Page],
			fmt.Sprintf("%s (%s%s)", row.Key, values, row.Help),
		)
	}

	for _, id := range pageIDs {
		fmt.Fprintf(&guide, "\n- %s: %s.", id, strings.Join(keysByPage[id], "; "))
	}

	return guide.String()
}

func (s *Service) describeRules() (string, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return "", err
	}

	folders := make(map[string][]string)
	for _, item := range listFolderDatabases(ws) {
		sentence := item.database.DescribeWinner()
		folders[sentence] = append(folders[sentence], item.folder)
	}

	sentences := slices.SortedFunc(maps.Keys(folders), func(first, second string) int {
		return cmp.Or(len(folders[second])-len(folders[first]), strings.Compare(first, second))
	})

	var guide strings.Builder
	guide.WriteString(
		"Which copy the game keeps when several definitions share a key, and the folders where " +
			"it does so:\n",
	)
	for _, sentence := range sentences {
		fmt.Fprintf(&guide, "\n%s\n%s\n", sentence, strings.Join(folders[sentence], ", "))
	}

	return guide.String(), nil
}

func (s *Service) describeWorkspace() (string, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return "", err
	}

	state := s.Workspace.State()
	version := cmp.Or(state.Install.Version, ws.Schema.Version)
	if state.Install.UpdatedSince {
		version += ", updated since"
	}

	var guide strings.Builder
	fmt.Fprintf(
		&guide,
		"Game: %s %s, installed at %s. Its files are read-only.\n",
		state.Game.Name, version, state.Install.Path,
	)
	fmt.Fprintf(
		&guide, "Language: %s, beside the base language, %s.\n",
		ws.Language, loc.BaseLanguage,
	)

	if tips, _ := s.Workspace.Config.LookupSetting(ws.ID, settingTips); tips == "true" {
		guide.WriteString("The user has Tips on: explain the game's terms when you use them.\n")
	}

	guide.WriteString("\nMods in load order:\n")
	for _, mod := range s.Workspace.ListMods() {
		var state string
		switch {
		case mod.Broken:
			state = ", a folder that is missing"

		case mod.Disabled:
			state = ", disabled: its files can be read and changed, but what they define is not loaded"
		}

		fmt.Fprintf(
			&guide, "- %s (id %s): %s%s\n",
			mod.Descriptor.Name, mod.ID, mod.Folder, state,
		)
	}

	guide.WriteString("\nFolders that are no mods, which the game does not read:\n")
	for _, folder := range ws.Folders {
		fmt.Fprintf(&guide, "- %s (id %s)\n", folder.Folder, folder.ID)
	}

	guide.WriteString("\nThe game's folders and what each holds:\n")
	for _, item := range listFolderDatabases(ws) {
		fmt.Fprintf(
			&guide, "- %s: %s\n",
			item.folder, ws.Schema.DescribeDefinition(item.database.Name, true),
		)
	}

	return guide.String(), nil
}

// listFolderDatabases returns each script folder once, with the database written at the top of its
// files. Where none is, as in genes, that is the database named as the folder is.
func listFolderDatabases(ws *workspace.Workspace) []folderDatabase {
	var listed []folderDatabase
	for name, database := range ws.Schema.Databases {
		folder := lang.DatabaseFolder(database)
		ranked, topCount := lang.RankDatabases(ws.Schema.Databases, folder, true)
		if (topCount > 0 && ranked[0] == name) || (topCount == 0 && path.Base(folder) == name) {
			listed = append(listed, folderDatabase{database: database, folder: folder})
		}
	}

	slices.SortFunc(listed, func(first, second folderDatabase) int {
		return strings.Compare(first.folder, second.folder)
	})

	return listed
}
