package health

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/lang"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/services/editor"
	"paradox-modding-tools/services/workspace"
)

const (
	checkConflict          = "conflict"
	checkFileConflict      = "file-conflict"
	checkUndecidedConflict = "undecided-conflict"
	checkSharedLoc         = "localization-key-in-several-mods"
	checkOverride          = "override-of-the-game"
	checkCopyNeverUsed     = "copy-never-used"
	checkRemovedKeys       = "removed-keys"
)

func listDefinitionDiagnostics(
	ws *workspace.Workspace,
	modIndex *index.Index,
	reference lang.Reference,
	winner index.Winner,
) []Diagnostic {
	sites := listLoaded(modIndex, modIndex.ResolveLocal(ws.Schema, reference, -1))
	database := ws.Schema.Databases[reference.Database]
	var rule lang.WinnerRule
	if database != nil {
		rule = database.WinnerRule
	}

	diagnostics := listBlockConflicts(ws, modIndex, sites, rule.Once)
	if winner.Reason == lang.ReasonUnsettled {
		cause := describeCause(winner, rule)
		if diag, ok := makeUndecided(ws, modIndex, sites, cause); ok {
			diagnostics = append(diagnostics, diag)
		}

		return diagnostics
	}

	if rule.KeepsEvery() {
		return diagnostics
	}

	origins := listOrigins(modIndex, sites)
	modCount := len(origins)
	hasGame := slices.Contains(origins, files.OriginVanilla)
	if hasGame {
		modCount--
	}

	copies := editor.ResolveSites(ws, modIndex, sites, &winner)
	if modCount >= 2 && isMod(modIndex, winner.Site) {
		diag := makeDiagnostic(modIndex, checkConflict, lang.DescribeReference(reference), copies)
		if len(listBeaten(diag)) > 0 {
			diag.Comparable = true
			diagnostics = append(diagnostics, diag)
		}
	}

	if !hasGame || modCount == 0 {
		return diagnostics
	}

	kept := slices.IndexFunc(sites, func(site index.Site) bool {
		return isMod(modIndex, site) && modIndex.ResolveSite(winner, site).Kept
	})
	if kept >= 0 {
		diagFacts := lang.DescribeReference(reference)
		diagFacts["kept"] = describeKept(ws.Schema, modIndex, sites[kept])
		modTitle := ws.DescribeMod(modIndex.File(sites[kept]).Origin)
		subject := diagFacts["database"] + " " + reference.Name
		diag := makeDiagnostic(
			modIndex, checkOverride, diagFacts, copies, modTitle, subject,
		)
		diagnostics = append(diagnostics, diag)
	}

	if !isMod(modIndex, winner.Site) {
		diagnostics = append(diagnostics, listUnusedCopies(ws, modIndex, sites, winner)...)
	}

	return diagnostics
}

func listBlockConflicts(
	ws *workspace.Workspace, modIndex *index.Index, sites []index.Site, blocks []string,
) []Diagnostic {
	var diagnostics []Diagnostic
	for _, block := range blocks {
		var writers []index.Site
		for _, site := range sites {
			if writesBlock(ws, site, block) {
				writers = append(writers, site)
			}
		}

		hasOtherFile := slices.ContainsFunc(writers, func(site index.Site) bool {
			return site.File != writers[0].File
		})
		if !hasOtherFile {
			continue
		}

		why := "two copies of its " + block + " block conflict"
		if diag, ok := makeUndecided(ws, modIndex, writers, why); ok {
			diagnostics = append(diagnostics, diag)
		}
	}

	return diagnostics
}

func writesBlock(ws *workspace.Workspace, site index.Site, block string) bool {
	tree, statement, err := ws.FindStatement(site)
	if err != nil {
		return false
	}

	_, ok := tree.FindChild(statement, block)

	return ok
}

func makeUndecided(
	ws *workspace.Workspace, modIndex *index.Index, definitions []index.Site, why string,
) (Diagnostic, bool) {
	unsettled := &index.Winner{Reason: lang.ReasonUnsettled}
	sites := editor.ResolveSites(ws, modIndex, definitions, unsettled)
	parties := listParties(sites)
	if len(parties) < 2 {
		return Diagnostic{}, false
	}

	ref := modIndex.ToReference(definitions[0])
	diagFacts := lang.DescribeReference(ref)
	modsJoined := describeMods(ws, parties)
	diagFacts["mods"], diagFacts["why"] = modsJoined, why
	diag := makeDiagnostic(
		modIndex, checkUndecidedConflict, diagFacts, sites, modsJoined, ref.Name, why,
	)
	diag.Comparable = true

	return diag, true
}

func describeCause(winner index.Winner, rule lang.WinnerRule) string {
	switch winner.Cause {
	case lang.CausePriority:
		return "both have the same override priority; give one a higher " + rule.PriorityKey

	case lang.CauseKeyword:
		return "no source says that the folder takes the " + winner.Prefix +
			" entry mode, or what the game does with it"

	case lang.CauseInject:
		return "the folder takes REPLACE only, and whether " + winner.Prefix +
			" is refused or replaces is not documented"
	}

	return "it is not documented whether a replace_path drops another mod's files"
}

func describeKept(schema *lang.Schema, modIndex *index.Index, site index.Site) string {
	mode, ok := modIndex.FindMode(schema, site)
	switch {
	case !ok:
		return "the game keeps the mod's"

	case mode.Replaces():
		return "the mod's entry replaces the game's"
	}

	return "the mod adds to the game's entry"
}

func listUnusedCopies(
	ws *workspace.Workspace, modIndex *index.Index, sites []index.Site, winner index.Winner,
) []Diagnostic {
	reference := modIndex.ToReference(sites[0])
	var diagnostics []Diagnostic
	for _, mod := range listMods(modIndex, listOrigins(modIndex, sites)) {
		var copies []index.Site
		isKept := false
		for _, site := range sites {
			origin := modIndex.File(site).Origin
			if origin != mod && origin != files.OriginVanilla {
				continue
			}

			copies = append(copies, site)
			isKept = isKept || (origin == mod && modIndex.ResolveSite(winner, site).Kept)
		}

		if isKept {
			continue
		}

		diagFacts := lang.DescribeReference(reference)
		winnerTitle := ws.DescribeMod(modIndex.File(winner.Site).Origin)
		beatenTitle := ws.DescribeMod(mod)
		diagFacts["winner"], diagFacts["beaten"] = winnerTitle, beatenTitle
		copySites := editor.ResolveSites(ws, modIndex, copies, &winner)
		diagnostics = append(diagnostics, makeDiagnostic(
			modIndex, checkCopyNeverUsed, diagFacts, copySites, reference.Name, beatenTitle,
		))
	}

	return diagnostics
}

func listShippedPaths(modIndex *index.Index) []string {
	var paths []string
	groups := make(map[string]bool)
	for _, position := range modIndex.ListOwnFiles() {
		file := modIndex.Files[position]
		loaded, copies, ok := modIndex.FindLoaded(file.RelativePath)
		if ok {
			copies = append(copies, loaded)
		}

		isCopy := slices.ContainsFunc(copies, func(other files.File) bool {
			return other.FoldedPath == file.FoldedPath
		})
		if !modIndex.IsGameFolder(position) || !isCopy || groups[copies[0].FoldedPath] {
			continue
		}

		groups[copies[0].FoldedPath] = true
		paths = append(paths, file.RelativePath)
	}

	slices.SortFunc(paths, func(first, second string) int {
		return cmp.Compare(strings.ToLower(first), strings.ToLower(second))
	})

	return paths
}

func listPathDiagnostics(
	ws *workspace.Workspace, modIndex *index.Index, relPath string,
) []Diagnostic {
	installed, shipped := splitSites(makeFileSites(ws, modIndex, relPath), func(site editor.Site) bool {
		return site.Place.Origin == files.OriginVanilla
	})
	kept := slices.ContainsFunc(shipped, isKeptSite)
	var diagnostics []Diagnostic
	if len(listParties(shipped)) >= 2 && kept {
		ref := lang.Reference{Database: lang.FilesDatabase, Name: shipped[0].Place.RelativePath}
		conflict := makeDiagnostic(modIndex, checkFileConflict, lang.DescribeReference(ref), shipped)
		conflict.Removed = listRemoved(conflict.Sites)
		diagnostics = append(diagnostics, conflict)
	}

	if len(installed) == 0 {
		return diagnostics
	}

	ref := lang.Reference{Database: lang.FilesDatabase, Name: installed[0].Place.RelativePath}
	diagFacts := lang.DescribeReference(ref)
	diagFacts["kept"] = "the game keeps its own"
	var references []RemovedReference
	var referrers []string
	if kept {
		diagFacts["kept"] = "the game keeps the mod's"
		references, referrers = listRemovedReferences(ws, modIndex, installed[0].Place.Path)
	}

	code := checkOverride
	if len(references) > 0 {
		code = checkRemovedKeys
	}

	combined := slices.Concat(installed[:1], shipped)
	override := makeDiagnostic(modIndex, code, diagFacts, combined)
	override.Removed = listRemoved(override.Sites)
	if len(references) > 0 {
		describeRemoved(ws, modIndex, &override, references)
	} else {
		setDiagnosticArgs(
			&override,
			ws.DescribeMod(override.Origin),
			"file "+installed[0].Place.RelativePath,
		)
	}

	hasOtherReferrer := slices.ContainsFunc(referrers, func(origin string) bool {
		return origin != override.Origin && origin != files.OriginVanilla
	})
	if hasOtherReferrer {
		override.Question = editor.QuestionConflicts
	}

	return append(diagnostics, override)
}

func makeFileSites(
	ws *workspace.Workspace, modIndex *index.Index, relPath string,
) []editor.Site {
	loaded, hidden, ok := modIndex.FindLoaded(relPath)
	if ok {
		hidden = append(hidden, loaded)
	}

	sites := make([]editor.Site, len(hidden))
	for position, file := range hidden {
		listed, _ := modIndex.FindFile(file.Path)
		sites[position] = makeFileSite(ws, modIndex, listed)
	}

	if ok && len(sites) > 1 {
		last := &sites[len(sites)-1]
		last.Reason = lang.ReasonPath
		last.Label = lang.LookupWinnerReasonLabel(lang.ReasonPath)
	}

	return sites
}

func listRemoved(sites []editor.Site) []string {
	kept, replaced := splitSites(sites, isKeptSite)
	keptKeys := listDefines(kept)

	return slices.DeleteFunc(listDefines(replaced), func(key string) bool {
		return slices.Contains(keptKeys, key)
	})
}

func listDefines(sites []editor.Site) []string {
	var keys []string
	for _, site := range sites {
		keys = append(keys, site.Defines...)
	}

	return listUnique(keys, func(key string) string { return key })
}

func listRemovedReferences(
	ws *workspace.Workspace, modIndex *index.Index, filePath string,
) ([]RemovedReference, []string) {
	position, ok := modIndex.FindFile(filePath)
	if !ok {
		return nil, nil
	}

	var definitions []index.Site
	for number, occurrence := range modIndex.Occurrences[position] {
		if occurrence.Own && !occurrence.Local {
			definitions = append(definitions, index.Site{
				File:       position,
				Occurrence: int32(number),
			})
		}
	}

	var references []RemovedReference
	var referrers []string
	for _, reference := range listUnique(definitions, modIndex.ToReference) {
		if len(listLoaded(modIndex, modIndex.ResolveLocal(ws.Schema, reference, -1))) > 0 {
			continue
		}

		loaded := listLoaded(
			modIndex,
			modIndex.ListReferencesTo(ws.Schema, reference.Database, reference.Name),
		)
		if len(loaded) > 0 {
			references = append(references, RemovedReference{
				Key:   reference.Name,
				Count: len(loaded),
				First: editor.ToSite(ws, modIndex, loaded[0]),
			})
		}

		referrers = append(referrers, listOrigins(modIndex, loaded)...)
	}

	slices.SortStableFunc(references, func(first, second RemovedReference) int {
		return cmp.Compare(second.Count, first.Count)
	})

	return references, referrers
}

func describeRemoved(
	ws *workspace.Workspace,
	modIndex *index.Index,
	diag *Diagnostic,
	references []RemovedReference,
) {
	kept := diag.Sites[0]
	vanillaIdx := slices.IndexFunc(diag.Sites, func(site editor.Site) bool {
		return site.Place.Origin == files.OriginVanilla
	})
	original := diag.Sites[vanillaIdx]

	modTitle := ws.DescribeMod(diag.Origin)
	total := strconv.Itoa(len(listDefines([]editor.Site{original})))
	removed := strconv.Itoa(len(listRemoved([]editor.Site{kept, original})))
	stillUsed := strconv.Itoa(len(references))
	noun := "definitions"

	position, _ := modIndex.FindFile(original.Place.Path)
	if counts := modIndex.CountDefinitions(position); len(counts) == 1 {
		for database := range counts {
			noun = lang.DescribeDefinition(database, true)
		}
	}

	diag.References = references
	diag.Facts["mod"] = modTitle
	diag.Facts["total"] = total
	diag.Facts["removed"] = removed
	diag.Facts["count"] = stillUsed
	diag.Facts["references"] = strconv.Itoa(countReferences(references))
	diag.Facts["definitions"] = noun
	setDiagnosticArgs(diag, modTitle, removed, total, noun, stillUsed)
}

func listSharedLocalizations(
	ws *workspace.Workspace, modIndex *index.Index, localizations []index.Site,
) []Diagnostic {
	groups := partition(listLoaded(modIndex, localizations), func(site index.Site) [2]string {
		return [2]string{modIndex.Language(site), modIndex.ToReference(site).Name}
	})

	var diagnostics []Diagnostic
	for _, sites := range groups {
		origins := listOrigins(modIndex, sites)
		if len(origins) < 2 {
			continue
		}

		reference, language := modIndex.ToReference(sites[0]), modIndex.Language(sites[0])
		mods := listMods(modIndex, origins)
		diagFacts := lang.DescribeReference(reference)
		diagFacts["language"] = language
		diagFacts["mods"] = describeMods(ws, mods)

		var shown *index.Winner
		winnerOrigin := mods[len(mods)-1]
		if winner, ok := modIndex.FindLocalizationInLanguage(ws.Schema, reference.Name, language); ok {
			shown = &winner
			if winner.Reason != lang.ReasonUnsettled {
				winnerOrigin = modIndex.File(winner.Site).Origin
			}
		}

		others := slices.DeleteFunc(slices.Clone(mods), func(id string) bool {
			return id == winnerOrigin
		})
		winnerTitle := ws.DescribeMod(winnerOrigin)
		diag := makeDiagnostic(
			modIndex,
			checkSharedLoc,
			diagFacts,
			editor.ResolveSites(ws, modIndex, sites, shown),
			winnerTitle,
			describeMods(ws, others),
			reference.Name,
			loc.DescribeLanguage(language),
			winnerTitle,
		)
		diagnostics = append(diagnostics, diag)
	}

	return diagnostics
}

func findWinnerOrigin(diag Diagnostic) string {
	for _, site := range diag.Sites {
		if site.Kept && site.Reason != lang.ReasonInjected && site.Reason != lang.ReasonCombined {
			return site.Place.Origin
		}
	}

	return diag.Origin
}

func listBeaten(diag Diagnostic) []string {
	return slices.DeleteFunc(slices.Clone(diag.Mods), func(id string) bool {
		return slices.ContainsFunc(diag.Sites, func(site editor.Site) bool {
			return site.Kept && site.Place.Origin == id
		})
	})
}

func resolveConflict(
	ws *workspace.Workspace,
	diag *Diagnostic,
	winner string,
	beaten []string,
	forgiven map[[2]string]bool,
) {
	winnerTitle := ws.DescribeMod(winner)
	beatenTitle := describeMods(ws, beaten)
	diag.Facts["winner"] = winnerTitle
	diag.Facts["beaten"] = beatenTitle
	setDiagnosticArgs(diag, winnerTitle, beatenTitle, diag.Key, winnerTitle)

	check, _ := facts.LookupCheck(diag.Code)
	forgivenSeverity := cmp.Or(check.DependencySeverity, facts.SeverityInfo)
	diag.Severity = forgivenSeverity
	diag.Pairs = make([][2]string, len(beaten))
	for position, id := range beaten {
		if !forgiven[[2]string{winner, id}] {
			diag.Severity = facts.SeverityCritical
		}

		diag.Pairs[position] = [2]string{winner, id}
		if slices.Index(diag.Mods, id) < slices.Index(diag.Mods, winner) {
			diag.Pairs[position] = [2]string{id, winner}
		}
	}
}

func resolveOrder(
	diag *Diagnostic,
	winner string,
	beaten, order []string,
	declared map[[2]string]bool,
) {
	isDecided := diag.Code == checkFileConflict ||
		slices.ContainsFunc(diag.Sites, func(site editor.Site) bool {
			return site.Kept && site.Reason == lang.ReasonLastInLoadOrder
		})
	if !isDecided || diag.Severity != facts.SeverityCritical ||
		len(beaten) != 1 || !declared[[2]string{beaten[0], winner}] {
		return
	}

	rest := slices.DeleteFunc(slices.Clone(order), func(id string) bool {
		return id == beaten[0]
	})
	diag.Order = slices.Insert(rest, slices.Index(rest, winner)+1, beaten[0])
}

func resolveForgiven(diag *Diagnostic, forgiven map[[2]string]bool) {
	for _, pair := range listEveryPair(listParties(diag.Sites)) {
		if !forgiven[pair] && !forgiven[[2]string{pair[1], pair[0]}] {
			return
		}
	}

	diag.Severity = facts.SeverityInfo
}

func listEveryPair(ids []string) [][2]string {
	var pairs [][2]string
	for position, first := range ids {
		for _, second := range ids[position+1:] {
			pairs = append(pairs, [2]string{first, second})
		}
	}

	return pairs
}

func splitWhy(diag Diagnostic) []facts.SentenceSegment {
	kept := slices.IndexFunc(diag.Sites, func(site editor.Site) bool {
		row, ok := facts.LookupWinnerReason(string(site.Reason))

		return site.Kept && ok && row.Sentence != ""
	})
	if kept < 0 || diag.Facts["winner"] == "" || diag.Database == "file" {
		return nil
	}

	winner := diag.Sites[kept]
	reasonRow, _ := facts.LookupWinnerReason(string(winner.Reason))
	var beaten []string
	for _, site := range diag.Sites {
		if site.Kept || site.Place.Origin == files.OriginVanilla {
			continue
		}

		file := site.Place.RelativePath
		if site.Place.Folder == winner.Place.Folder {
			file = site.Place.Name
		}

		beaten = append(beaten, file)
	}

	return facts.FormatSegments(
		reasonRow.Sentence,
		winner.Place.Folder+"/",
		winner.Place.Name,
		lang.JoinList(beaten, "and"),
	)
}

func describeMods(ws *workspace.Workspace, modIDs []string) string {
	titles := make([]string, len(modIDs))
	for position, id := range modIDs {
		titles[position] = ws.DescribeMod(id)
	}

	return lang.JoinList(titles, "and")
}

func listDefinitionChanges(
	ws *workspace.Workspace,
	baseIndex, modIndex *index.Index,
	kept map[lang.Reference]index.Winner,
) []WinnerChange {
	var changes []WinnerChange
	for reference, winner := range kept {
		if !hasSingleWinner(ws, reference, winner) {
			continue
		}

		previous, known := baseIndex.FindKept(ws.Schema, reference)
		if known && !hasSingleWinner(ws, reference, previous) {
			continue
		}

		before := ""
		if known {
			before = baseIndex.File(previous.Site).Origin
		}

		if after := modIndex.File(winner.Site).Origin; after != before {
			changes = append(changes, WinnerChange{
				Database: lang.DescribeDefinition(reference.Database, false),
				Key:      reference.Name,
				Before:   before,
				After:    after,
			})
		}
	}

	return changes
}

func hasSingleWinner(
	ws *workspace.Workspace, reference lang.Reference, winner index.Winner,
) bool {
	database := ws.Schema.Databases[reference.Database]

	return database != nil && !database.WinnerRule.KeepsEvery() &&
		winner.Reason != lang.ReasonUnsettled
}

func listPathChanges(
	baseIndex, modIndex *index.Index, paths []string,
) []WinnerChange {
	var changes []WinnerChange
	for _, relPath := range paths {
		previous, _, _ := baseIndex.FindLoaded(relPath)
		current, _, _ := modIndex.FindLoaded(relPath)
		if previous.Origin != current.Origin {
			changes = append(changes, WinnerChange{
				Database: lang.DescribeDefinition(lang.FilesDatabase, false),
				Key:      relPath,
				Before:   previous.Origin,
				After:    current.Origin,
			})
		}
	}

	return changes
}
