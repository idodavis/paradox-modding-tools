package health

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"weak"

	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/lang"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/editor"
	"paradox-modding-tools/services/workspace"
)

const (
	checkCoverage          = "language-coverage"
	checkMissingDependency = "missing-dependency"
	checkStaleDumps        = "stale-dumps"
	checkUnmountedFolder   = "folder-the-game-never-reads"
	argsSep                = "\x00"
	factArgs               = "\x00args"
)

type reportBuild struct {
	snapshot reportSnapshot
	done     chan struct{}
	report   Report
	err      error
}

type reportSnapshot struct {
	workspace weak.Pointer[workspace.Workspace]
	index     weak.Pointer[index.Index]
	edits     int64
	config    int
}

// BuildReport returns the diagnostic report for order, or for the workspace's saved order when
// order is empty. Previewed load orders mutate no files and save no config.
func (s *Service) BuildReport(order []string) (Report, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return Report{}, err
	}

	if len(order) == 0 {
		order = listModIDs(ws.Order)
	}

	kept, isNew := s.findBuild(ws, order)
	if isNew {
		kept.report, kept.err = s.makeReport(ws, order)
		close(kept.done)
	}

	<-kept.done

	return kept.report, kept.err
}

func listModIDs(mods []workspace.Mod) []string {
	ids := make([]string, len(mods))
	for position, mod := range mods {
		ids[position] = mod.ID
	}

	return ids
}

func (s *Service) findBuild(ws *workspace.Workspace, order []string) (*reportBuild, bool) {
	now := reportSnapshot{
		workspace: weak.Make(ws),
		index:     weak.Make(ws.Index),
		edits:     ws.Edits(),
		config:    s.Workspace.Config.Revision(),
	}
	key := strings.Join(order, " ")
	own := strings.Join(listModIDs(ws.Order), " ")

	s.mu.Lock()
	defer s.mu.Unlock()

	if kept, ok := s.reports[key]; ok && kept.snapshot == now && !kept.failed() {
		return kept, false
	}

	next := &reportBuild{snapshot: now, done: make(chan struct{})}
	reports := map[string]*reportBuild{key: next}
	for other, kept := range s.reports {
		if other != key && kept.snapshot == now && (other == own || key == own) {
			reports[other] = kept
		}
	}

	s.reports = reports

	return next, true
}

func (b *reportBuild) failed() bool {
	select {
	case <-b.done:
		return b.err != nil
	default:
		return false
	}
}

func (s *Service) makeReport(ws *workspace.Workspace, order []string) (Report, error) {
	judgedWS, ids := ws, listModIDs(ws.Order)
	isPreview := !slices.Equal(order, ids)
	if isPreview {
		previewed, err := ws.WithOrder(order)
		if err != nil {
			return Report{}, err
		}

		judgedWS, ids = previewed, order
	}

	var record app.Workspace
	for _, entry := range s.Workspace.Config.Config().Workspaces {
		if entry.ID == ws.ID {
			record = entry
		}
	}

	checked := listCheckedMods(ids, record)
	compatibleWS := *judgedWS
	compatibleWS.Index = judgedWS.Index.Narrow(checked)
	compatible := compatibleWS.Index

	definitions, localizations := listOwnSites(judgedWS.Index)
	shared := slices.DeleteFunc(slices.Clone(localizations), func(site index.Site) bool {
		return !compatible.Covers(site.File)
	})
	kept, defined := findKept(&compatibleWS, compatible, definitions)
	paths, declared := listShippedPaths(compatible), listDeclared(judgedWS)

	lists := []func() []Diagnostic{
		func() []Diagnostic {
			var out []Diagnostic
			for _, reference := range defined {
				out = append(out, listDefinitionDiagnostics(&compatibleWS, compatible, reference, kept[reference])...)
			}

			return out
		},
		func() []Diagnostic {
			var out []Diagnostic
			for _, relPath := range paths {
				out = append(out, listPathDiagnostics(&compatibleWS, compatible, relPath)...)
			}

			return out
		},
		func() []Diagnostic { return listSharedLocalizations(&compatibleWS, compatible, shared) },
		func() []Diagnostic { return listDescriptors(judgedWS) },
		func() []Diagnostic { return listStaleDumps(judgedWS) },
		func() []Diagnostic { return listUnmountedFolders(judgedWS) },
		func() []Diagnostic { return s.listEditorDiagnostics(ws, judgedWS) },
		func() []Diagnostic { return listCoverage(judgedWS, localizations) },
	}
	results := make([][]Diagnostic, len(lists))
	var group sync.WaitGroup
	for position, list := range lists {
		group.Go(func() { results[position] = list() })
	}

	group.Wait()

	diagnostics := dropRepeatedTies(slices.Concat(results...))
	pairs := record.IgnoredPairs
	resolveDiagnostics(judgedWS, diagnostics, ids, declared, pairs)
	pairDiagnostics := listPairDiagnostics(judgedWS, compatible, diagnostics, pairs)
	report := groupReport(slices.Concat(diagnostics, pairDiagnostics), ids, s.listExternal())
	if isPreview {
		previous := ws.Index.Narrow(checked)
		report.Changes = append(
			listDefinitionChanges(judgedWS, previous, compatible, kept),
			listPathChanges(previous, compatible, paths)...,
		)
		slices.SortFunc(report.Changes, func(first, second WinnerChange) int {
			return cmp.Or(
				cmp.Compare(first.Database, second.Database),
				cmp.Compare(first.Key, second.Key),
			)
		})
	}

	return report, nil
}

func listOwnSites(modIndex *index.Index) (definitions, localizations []index.Site) {
	for _, file := range modIndex.ListOwnFiles() {
		for position, occurrence := range modIndex.Occurrences[file] {
			site := index.Site{File: file, Occurrence: int32(position)}
			if occurrence.Own {
				definitions = append(definitions, site)
			}

			if occurrence.Role == index.RoleLocalizes {
				localizations = append(localizations, site)
			}
		}
	}

	return definitions, localizations
}

func findKept(
	ws *workspace.Workspace, modIndex *index.Index, definitions []index.Site,
) (map[lang.Reference]index.Winner, []lang.Reference) {
	covered := slices.DeleteFunc(slices.Clone(definitions), func(site index.Site) bool {
		return !modIndex.Covers(site.File)
	})
	kept := make(map[lang.Reference]index.Winner)
	var defined []lang.Reference
	for _, reference := range listUnique(covered, modIndex.ToReference) {
		if winner, ok := modIndex.FindKept(ws.Schema, reference); ok {
			kept[reference] = winner
			defined = append(defined, reference)
		}
	}

	return kept, defined
}

func listDeclared(ws *workspace.Workspace) map[[2]string]bool {
	declared := make(map[[2]string]bool)
	for _, mod := range ws.Order {
		for _, dependency := range ws.ListDependencies(mod.ID) {
			declared[[2]string{mod.ID, dependency}] = true
		}
	}

	return declared
}

func listDescriptors(ws *workspace.Workspace) []Diagnostic {
	var diagnostics []Diagnostic
	for _, mod := range ws.Order {
		descriptor := mod.Descriptor
		if descriptor.Path == "" {
			continue
		}

		sites := []editor.Site{{
			Place: ws.Locate(descriptor.Path),
			Line:  1,
			Range: jomini.ToLineRange(1),
		}}
		for _, dependency := range descriptor.Dependencies {
			if _, ok := workspace.FindMod(ws.Order, dependency); ok {
				continue
			}

			depTitle := cmp.Or(dependency.Title, dependency.ID)
			modTitle := ws.DescribeMod(mod.ID)
			diagFacts := lang.DescribeReference(lang.Reference{Name: depTitle})
			diagFacts["mod"] = modTitle
			diagnostics = append(diagnostics, makeDiagnostic(
				ws.Index, checkMissingDependency, diagFacts, sites, modTitle, depTitle,
			))
		}
	}

	return diagnostics
}

func listStaleDumps(ws *workspace.Workspace) []Diagnostic {
	dumps := ws.Schema.Dumps
	if dumps.Current {
		return nil
	}

	dumpsVersion := cmp.Or(dumps.Version, "a version PMT does not know")
	diagFacts := map[string]string{
		"dumps":   dumpsVersion,
		"version": ws.Schema.Version,
	}

	return []Diagnostic{makeDiagnostic(
		ws.Index, checkStaleDumps, diagFacts, nil, dumpsVersion, ws.Schema.Version,
	)}
}

func listUnmountedFolders(ws *workspace.Workspace) []Diagnostic {
	var unmounted []int32
	for _, position := range ws.Index.ListOwnFiles() {
		folderName, _, nested := strings.Cut(ws.Index.Files[position].RelativePath, "/")
		if nested && !strings.HasPrefix(folderName, ".") && ws.Index.IsUnmounted(position) {
			unmounted = append(unmounted, position)
		}
	}

	folders := partition(unmounted, func(position int32) [2]string {
		folderName, _, _ := strings.Cut(ws.Index.Files[position].RelativePath, "/")

		return [2]string{ws.Index.Files[position].Origin, folderName}
	})
	diagnostics := make([]Diagnostic, len(folders))
	for position, folder := range folders {
		first := ws.Index.Files[folder[0]]
		folderName, _, _ := strings.Cut(first.RelativePath, "/")
		countText := strconv.Itoa(len(folder))
		diagFacts := map[string]string{"name": folderName, "count": countText}
		site := editor.Site{
			Place: ws.Locate(first.Path),
			Line:  1,
			Range: jomini.ToLineRange(1),
		}
		diagnostics[position] = makeDiagnostic(
			ws.Index, checkUnmountedFolder, diagFacts, []editor.Site{site}, folderName, countText,
		)
	}

	return diagnostics
}

func (s *Service) listEditorDiagnostics(
	baseWS, judgedWS *workspace.Workspace,
) []Diagnostic {
	if s.Editor == nil {
		return nil
	}

	var paths []string
	for _, position := range judgedWS.Index.ListOwnFiles() {
		if judgedWS.Index.Files[position].Format != files.FormatDescriptor {
			paths = append(paths, judgedWS.Index.Files[position].Path)
		}
	}

	for _, mod := range judgedWS.Order {
		if mod.Descriptor.Path != "" {
			paths = append(paths, mod.Descriptor.Path)
		}
	}

	judged := s.Editor.JudgeFiles(baseWS, paths)
	var diagnostics []Diagnostic
	for position, target := range paths {
		place := judgedWS.Locate(target)
		for _, diag := range judged[position] {
			site := editor.Site{
				Place: place,
				Line:  diag.Range.StartLine,
				Range: diag.Range,
			}
			row := makeDiagnostic(
				judgedWS.Index, diag.Code, maps.Clone(diag.Facts), []editor.Site{site},
			)
			row.Severity = diag.Severity
			row.Sentence = editor.DiagnosticSegments(diag)
			row.Judged = true
			if len(diag.Related) > 0 {
				row.Defined = makeRelatedSites(judgedWS, diag.Related)
			}

			diagnostics = append(diagnostics, row)
		}
	}

	return diagnostics
}

func makeRelatedSites(ws *workspace.Workspace, related []jomini.DiagnosticSite) []editor.Site {
	sites := make([]editor.Site, len(related))
	for position, item := range related {
		sites[position] = editor.Site{
			Place: ws.Locate(item.Path),
			Line:  max(item.Range.StartLine, 1),
			Range: item.Range,
		}
	}

	return sites
}

func listCoverage(ws *workspace.Workspace, localizations []index.Site) []Diagnostic {
	var diagnostics []Diagnostic
	byMod := groupLocalizations(ws.Index, localizations)
	for _, mod := range ws.Order {
		byLanguage := byMod[mod.ID]
		keys := len(listUnique(byLanguage[loc.BaseLanguage], func(site index.Site) string {
			return ws.Index.ToReference(site).Name
		}))
		if keys == 0 {
			continue
		}

		for _, language := range slices.Sorted(maps.Keys(byLanguage)) {
			if language == loc.BaseLanguage {
				continue
			}

			modTitle := ws.DescribeMod(mod.ID)
			haveText := strconv.Itoa(keys - len(listUntranslated(ws.Index, byLanguage, language)))
			ofText := strconv.Itoa(keys)
			diagFacts := lang.DescribeReference(lang.Reference{
				Database: lang.LocalizationDatabase,
				Name:     language,
			})
			diagFacts["mod"] = modTitle
			diagFacts["have"] = haveText
			diagFacts["of"] = ofText

			var sites []editor.Site
			filePositions := listUnique(byLanguage[language], func(site index.Site) int32 {
				return site.File
			})
			for _, file := range filePositions {
				sites = append(sites, makeFileSite(ws, ws.Index, file))
			}

			diagnostics = append(diagnostics, makeDiagnostic(
				ws.Index,
				checkCoverage,
				diagFacts,
				sites,
				modTitle,
				haveText,
				ofText,
				loc.DescribeLanguage(language),
			))
		}
	}

	return diagnostics
}

func dropRepeatedTies(diagnostics []Diagnostic) []Diagnostic {
	undecided := make(map[string]bool)
	for _, diag := range diagnostics {
		if diag.Code == checkUndecidedConflict {
			undecided[diag.Facts["database"]+":"+diag.Facts["name"]] = true
		}
	}

	return slices.DeleteFunc(diagnostics, func(diag Diagnostic) bool {
		return diag.Code == index.CheckConflictingPriority &&
			undecided[diag.Facts["database"]+":"+diag.Facts["name"]]
	})
}

func resolveDiagnostics(
	ws *workspace.Workspace,
	diagnostics []Diagnostic,
	order []string,
	declared map[[2]string]bool,
	pairs [][2]string,
) {
	forgiven := maps.Clone(declared)
	for _, pair := range pairs {
		forgiven[pair], forgiven[[2]string{pair[1], pair[0]}] = true, true
	}

	for position := range diagnostics {
		diag := &diagnostics[position]
		switch diag.Code {
		case checkConflict, checkFileConflict:
			winner, beaten := findWinnerOrigin(*diag), listBeaten(*diag)
			resolveConflict(ws, diag, winner, beaten, forgiven)
			resolveOrder(diag, winner, beaten, order, declared)

		case checkSharedLoc, checkUndecidedConflict:
			resolveForgiven(diag, forgiven)
			diag.Pairs = listEveryPair(diag.Mods)
		}
	}
}

func (s *Service) listExternal() map[string]bool {
	external := make(map[string]bool)
	for _, mod := range s.Workspace.ListMods() {
		if mod.External {
			external[mod.ID] = true
		}
	}

	return external
}

func groupReport(
	diagnostics []Diagnostic, order []string, external map[string]bool,
) Report {
	for position := range diagnostics {
		describeDiagnostic(&diagnostics[position])
	}

	folded := foldDiagnostics(
		diagnostics,
		func(diag Diagnostic) [4]string {
			return [4]string{
				diag.Code,
				findOwner(diag),
				diag.Key,
				editor.JoinSegments(diag.Sentence),
			}
		},
		func(first *Diagnostic, repeat Diagnostic) {
			first.Repeats = append(first.Repeats, repeat.Sites...)
		},
	)

	var conflicts, patchList []Diagnostic
	byMod := make(map[string][]Diagnostic)
	languages := make(map[string][]Diagnostic)
	patches := make(map[string][]Diagnostic)
	for _, diag := range folded {
		owner := findOwner(diag)
		switch {
		case diag.Question == editor.QuestionConflicts:
			conflicts = append(conflicts, diag)

		case diag.Question == editor.QuestionPatch:
			patches[owner] = append(patches[owner], diag)

		case diag.Code == checkCoverage:
			languages[owner] = append(languages[owner], diag)

		default:
			byMod[owner] = append(byMod[owner], diag)
		}
	}

	mods := make([]ReportGroup, len(order))
	var own, ownPatch []Diagnostic
	patchList = append(patchList, patches[""]...)
	for position, id := range order {
		mods[position] = makeGroup(id, byMod[id], languages[id])
		patchList = append(patchList, patches[id]...)
		if !external[id] {
			own = append(own, mods[position].Diagnostics...)
			ownPatch = append(ownPatch, patches[id]...)
		}
	}

	return Report{
		Tally:     makeTally(slices.Concat(conflicts, patches[""], ownPatch, own)),
		Conflicts: makeGroup("", conflicts, nil),
		Patch:     makeGroup("", patchList, nil),
		Mods:      mods,
		Own:       makeTally(own),
		OwnPatch:  makeTally(ownPatch),
		CheckedAt: time.Now(),
		Changes:   []WinnerChange{},
	}
}

func describeDiagnostic(diag *Diagnostic) {
	check, _ := facts.LookupCheck(diag.Code)
	diag.Label, diag.Topic = check.Title, check.Topic
	if len(diag.Sentence) == 0 {
		var args []string
		if raw, ok := diag.Facts[factArgs]; ok && raw != "" {
			args = strings.Split(raw, argsSep)
		}

		diag.Sentence = facts.FormatSegments(check.Sentence, args...)
	}

	delete(diag.Facts, factArgs)
	diag.Brief, diag.Why = splitBrief(*diag), splitWhy(*diag)

	switch {
	case len(diag.Sites) > 0:
		diag.Detail = diag.Sites[0].Place.RelativePath + ":" + strconv.Itoa(diag.Sites[0].Line)

	case diag.Facts["named"] != "":
		diag.Detail = "Names " + diag.Facts["named"]
	}
}

func splitBrief(diag Diagnostic) []facts.SentenceSegment {
	var segments []facts.SentenceSegment
	add := func(piece ...facts.SentenceSegment) {
		if len(segments) > 0 {
			segments = append(segments, facts.SentenceSegment{Text: " · "})
		}

		segments = append(segments, piece...)
	}

	if diag.Database != "" && diag.Database != "file" {
		add(facts.SentenceSegment{Text: diag.Database})
	}

	hasReferences := len(diag.References) > 0
	if hasReferences {
		defs := "Leaves out {count} definitions"
		places := " still used in {count} places"
		if diag.Facts["count"] == "1" {
			defs = "Leaves out {count} definition"
		}

		if diag.Facts["references"] == "1" {
			places = " still used in {count} place"
		}

		add(facts.FormatSegments(
			defs+places,
			diag.Facts["count"],
			diag.Facts["references"],
		)...)
	}

	if other := diag.Facts["other"]; other != "" {
		add(
			facts.SentenceSegment{Text: "only in "},
			facts.SentenceSegment{Text: other, Style: "mod"},
		)
	}

	if len(diag.Sites) > 0 && diag.Sites[0].Label != "" && !hasReferences {
		add(facts.SentenceSegment{Text: diag.Sites[0].Label})
	}

	return segments
}

func foldDiagnostics[Key comparable](
	diagnostics []Diagnostic,
	key func(Diagnostic) Key,
	merge func(first *Diagnostic, repeat Diagnostic),
) []Diagnostic {
	var folded []Diagnostic
	positions := make(map[Key]int)
	for _, diag := range diagnostics {
		position, repeated := positions[key(diag)]
		if !repeated {
			positions[key(diag)] = len(folded)
			folded = append(folded, diag)

			continue
		}

		folded[position].Count += diag.Count
		merge(&folded[position], diag)
	}

	return folded
}

func findOwner(diag Diagnostic) string {
	if len(diag.Mods) > 0 {
		return diag.Mods[0]
	}

	return diag.Origin
}

func makeGroup(mod string, diagnostics, languages []Diagnostic) ReportGroup {
	checks := partition(diagnostics, func(diag Diagnostic) [2]string {
		return [2]string{string(diag.Severity), diag.Code}
	})
	slices.SortStableFunc(checks, func(first, second []Diagnostic) int {
		severities := cmp.Compare(rankSeverity(first[0].Severity), rankSeverity(second[0].Severity))

		return cmp.Or(severities, cmp.Compare(countDiagnostics(second), countDiagnostics(first)))
	})

	group := ReportGroup{
		Tally:       makeTally(diagnostics),
		Mod:         mod,
		Diagnostics: []Diagnostic{},
		Languages:   slices.Clone(languages),
		Checks:      make([]CheckCount, len(checks)),
	}
	for position, check := range checks {
		slices.SortStableFunc(check, func(first, second Diagnostic) int {
			return cmp.Compare(weighDiagnostic(second), weighDiagnostic(first))
		})
		group.Diagnostics = append(group.Diagnostics, check...)
		group.Checks[position] = CheckCount{
			Code:     check[0].Code,
			Label:    check[0].Label,
			Severity: check[0].Severity,
			Count:    countDiagnostics(check),
		}
	}

	return group
}

func partition[Item any, Key comparable](items []Item, key func(Item) Key) [][]Item {
	var groups [][]Item
	positions := make(map[Key]int)
	for _, item := range items {
		position, grouped := positions[key(item)]
		if !grouped {
			position = len(groups)
			positions[key(item)] = position
			groups = append(groups, nil)
		}

		groups[position] = append(groups[position], item)
	}

	return groups
}

func rankSeverity(severity facts.Severity) int {
	return slices.IndexFunc(facts.ListSeverities(), func(row facts.SeverityRow) bool {
		return row.Key == severity
	})
}

func countDiagnostics(diagnostics []Diagnostic) int {
	count := 0
	for _, diag := range diagnostics {
		count += diag.Count
	}

	return count
}

func makeTally(diagnostics []Diagnostic) Tally {
	severities := facts.ListSeverities()
	tally := Tally{
		Counts:  make(map[facts.Severity]int, len(severities)),
		Phrases: make(map[facts.Severity]string),
	}
	for _, row := range severities {
		tally.Counts[row.Key] = 0
	}

	for _, diag := range diagnostics {
		tally.Counts[diag.Severity] += diag.Count
	}

	for _, row := range severities {
		if count := tally.Counts[row.Key]; count > 0 {
			tally.Phrases[row.Key] = editor.Plural(count, row.Noun, row.Nouns)
			tally.Worst = cmp.Or(tally.Worst, row.Key)
		}
	}

	return tally
}

func weighDiagnostic(diag Diagnostic) int {
	return diag.Count * max(1, countReferences(diag.References))
}

func countReferences(references []RemovedReference) int {
	count := 0
	for _, ref := range references {
		count += ref.Count
	}

	return count
}

func makeDiagnostic(
	modIndex *index.Index,
	code string,
	diagFacts map[string]string,
	sites []editor.Site,
	args ...string,
) Diagnostic {
	if diagFacts == nil {
		diagFacts = make(map[string]string)
	}

	if len(args) > 0 {
		diagFacts[factArgs] = strings.Join(args, argsSep)
	}

	kept, replaced := splitSites(sites, isKeptSite)
	sites = slices.Concat(kept, replaced)
	origin := ""
	switch {
	case len(kept) > 0:
		origin = kept[len(kept)-1].Place.Origin

	case len(sites) > 0:
		origin = sites[0].Place.Origin
	}

	check, _ := facts.LookupCheck(code)

	return Diagnostic{
		Code:     code,
		Question: check.Question,
		Severity: check.Severity,
		Key:      diagFacts["name"],
		Database: diagFacts["database"],
		Origin:   origin,
		Mods:     listMods(modIndex, listParties(sites)),
		Facts:    diagFacts,
		Sites:    sites,
		Count:    1,
	}
}

func setDiagnosticArgs(diag *Diagnostic, args ...string) {
	if diag.Facts == nil {
		diag.Facts = make(map[string]string)
	}

	diag.Facts[factArgs] = strings.Join(args, argsSep)
}

func splitSites(
	sites []editor.Site, test func(editor.Site) bool,
) (passed, rest []editor.Site) {
	for _, site := range sites {
		if test(site) {
			passed = append(passed, site)
		} else {
			rest = append(rest, site)
		}
	}

	return passed, rest
}

func isKeptSite(site editor.Site) bool {
	return site.Kept
}

func listParties(sites []editor.Site) []string {
	return listUnique(sites, func(site editor.Site) string { return site.Place.Origin })
}

func listMods(modIndex *index.Index, origins []string) []string {
	var ids []string
	for _, root := range modIndex.Roots {
		if root.Origin != files.OriginVanilla && slices.Contains(origins, root.Origin) {
			ids = append(ids, root.Origin)
		}
	}

	return ids
}

func listOrigins(modIndex *index.Index, sites []index.Site) []string {
	return listUnique(sites, func(site index.Site) string { return modIndex.File(site).Origin })
}

func listUnique[Item any, Key comparable](items []Item, key func(Item) Key) []Key {
	var keys []Key
	seen := make(map[Key]bool)
	for _, item := range items {
		if itemKey := key(item); !seen[itemKey] {
			seen[itemKey] = true
			keys = append(keys, itemKey)
		}
	}

	return keys
}

func isMod(modIndex *index.Index, site index.Site) bool {
	return modIndex.File(site).Origin != files.OriginVanilla
}

func listLoaded(modIndex *index.Index, sites []index.Site) []index.Site {
	return slices.DeleteFunc(slices.Clone(sites), func(site index.Site) bool {
		return !modIndex.IsLoaded(site.File)
	})
}

func makeFileSite(
	ws *workspace.Workspace, modIndex *index.Index, position int32,
) editor.Site {
	var defines []string
	for _, occurrence := range modIndex.Occurrences[position] {
		if occurrence.Own {
			defines = append(defines, modIndex.Names.Texts[occurrence.Name])
		}
	}

	return editor.Site{
		Place:   ws.Locate(modIndex.Files[position].Path),
		Line:    1,
		Range:   jomini.ToLineRange(1),
		Kept:    modIndex.IsLoaded(position),
		Defines: defines,
	}
}
