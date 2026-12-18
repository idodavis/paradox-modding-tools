package loadorder

import (
	"bytes"
	"maps"
	"os"
	"slices"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/schema"
)

// judgeConflicts returns what the mods do to each other and to the game: the findings of every
// definition, localization key and file that a mod and another mod or the game both have. One is
// made for each two that are in conflict, so that each is about two mods at most.
func (l *LoadOrder) judgeConflicts() []ReportFinding {
	var keys []definitionName
	for _, database := range slices.Sorted(maps.Keys(l.Schema.Databases)) {
		if l.Schema.Databases[database].SetsUp == "" {
			keys = append(keys, definitionName{database: database})
		}
	}

	for _, language := range l.listModLanguages() {
		keys = append(keys, definitionName{database: schema.ValueLocalization, key: string(language)})
	}

	found := make([][]ReportFinding, len(keys))
	files.Each(len(keys), func(_, position int) {
		if keys[position].database == schema.ValueLocalization {
			found[position] = l.judgeLocalizations(loc.Language(keys[position].key))
		} else {
			found[position] = l.judgeDefinitions(l.Schema.Databases[keys[position].database])
		}
	})

	return append(slices.Concat(found...), l.judgeFiles()...)
}

// listModLanguages returns the languages the mods have localization files in, in their order.
func (l *LoadOrder) listModLanguages() []loc.Language {
	languages := map[loc.Language]bool{}
	for _, rootIndex := range l.listModIndexes() {
		for _, file := range rootIndex.Files {
			if file.Language != "" {
				languages[file.Language] = true
			}
		}
	}

	return slices.Sorted(maps.Keys(languages))
}

// judgeDefinitions returns the findings of the definitions of a database that a mod and another
// mod or the game both have.
func (l *LoadOrder) judgeDefinitions(database *schema.Database) []ReportFinding {
	shared := map[string][]Copy{}
	for _, rootIndex := range l.listModIndexes() {
		for _, occurrence := range rootIndex.ListDefinitions(database.Key) {
			foldedKey := database.FoldKey(occurrence.Key)
			if _, ok := shared[foldedKey]; !ok && !occurrence.Local {
				shared[foldedKey] = l.listShared(database.Key, foldedKey, "")
			}
		}
	}

	maps.DeleteFunc(shared, func(_ string, copies []Copy) bool { return len(copies) == 0 })
	var findings []ReportFinding
	for _, definition := range l.resolveDefinitions(database, shared) {
		findings = append(findings, l.judgeRepeatedKey(&definition)...)
		findings = append(findings, l.judgeUnknownWinner(database, definition)...)
		findings = append(findings, l.judgeOverrides(database, definition)...)
		findings = append(findings, l.judgeNotTaken(definition, "conflict", definition.Key)...)
	}

	return findings
}

// judgeLocalizations returns the findings of the localization keys of a language that a mod and
// another mod or the game both write.
func (l *LoadOrder) judgeLocalizations(language loc.Language) []ReportFinding {
	shared := map[string][]Copy{}
	for _, rootIndex := range l.listModIndexes() {
		for _, file := range rootIndex.Files {
			if file.Language != language {
				continue
			}

			for _, occurrence := range rootIndex.ListFileOccurrences(file) {
				if _, ok := shared[occurrence.Key]; !ok && occurrence.Role == document.RoleLocalizes {
					shared[occurrence.Key] = l.listShared(schema.ValueLocalization, occurrence.Key, language)
				}
			}
		}
	}

	maps.DeleteFunc(shared, func(_ string, copies []Copy) bool { return len(copies) == 0 })
	var findings []ReportFinding
	for _, definition := range l.resolveDefinitions(l.localizations, shared) {
		facts := []string{definition.Key, language.Describe()}
		findings = append(findings, l.judgeNotTaken(definition, "localization-key-in-several-mods", facts...)...)
	}

	return findings
}

// listShared returns the copies of a key that a file other than its own may know, in one language
// where one is given, and none where they are all the game's or one mod's.
func (l *LoadOrder) listShared(database, key string, language loc.Language) []Copy {
	copies := slices.DeleteFunc(l.listCopies(database, key), func(current Copy) bool {
		return current.Local || current.Language != language
	})
	if !hasSeveralOrigins(copies) {
		return nil
	}

	return copies
}

func hasSeveralOrigins(copies []Copy) bool {
	return slices.ContainsFunc(copies, func(current Copy) bool { return current.Origin != copies[0].Origin })
}

// judgeNotTaken returns the finding of each mod whose changed copy the game uses another in place
// of: the given check's, with the given facts between the two mods and the winner, where that is
// another mod's, and that of a copy never used where it is the game's own.
func (l *LoadOrder) judgeNotTaken(definition Definition, check string, facts ...string) []ReportFinding {
	var findings []ReportFinding
	judged := map[string]bool{files.OriginVanilla: true}
	for _, current := range definition.Copies {
		judged[current.Origin] = judged[current.Origin] || current.isTaken
	}

	for _, current := range definition.Copies {
		isWinner := func(other Copy) bool {
			return other.isTaken && other.Origin == current.winnerOrigin && other.Hash == current.winnerHash
		}
		winner := slices.IndexFunc(definition.Copies, isWinner)
		if judged[current.Origin] || current.CopyState != CopyStateNotTaken || winner < 0 {
			continue
		}

		sites := []document.Site{definition.Copies[winner].Site, current.Site}
		mod := l.DescribeOrigin(current.Origin)
		switch {
		case current.isConflicting():
			winnerMod := l.DescribeOrigin(current.winnerOrigin)
			conflictFacts := slices.Concat([]string{mod, winnerMod}, facts, []string{winnerMod})
			finding := l.makeFinding(check, sites, conflictFacts...)
			findings = append(findings, l.makeConflict(finding, current.winnerOrigin, current.Origin))
		case current.winnerOrigin == files.OriginVanilla:
			finding := l.makeFinding("copy-never-used", sites, definition.Key, mod)
			findings = append(findings, l.makeReportFinding(finding, current.Origin))
		default:
			continue
		}

		judged[current.Origin] = true
	}

	return findings
}

// judgeRepeatedKey returns the finding of each two copies that the game joins and that both write a
// key one copy alone may. The game's own is the second of the two.
func (l *LoadOrder) judgeRepeatedKey(definition *Definition) []ReportFinding {
	if definition.repeatedKey == "" {
		return nil
	}

	isMod := func(current Copy) bool { return current.Origin != files.OriginVanilla }
	first := definition.repeatedCopies[slices.IndexFunc(definition.repeatedCopies, isMod)]
	var findings []ReportFinding
	judged := map[string]bool{first.Origin: true}
	for _, other := range definition.repeatedCopies {
		if judged[other.Origin] {
			continue
		}

		judged[other.Origin] = true
		firstMod, otherMod := l.DescribeOrigin(first.Origin), l.DescribeOrigin(other.Origin)
		finding := document.Finding{
			Check: "conflict", Sites: []document.Site{first.Site, other.Site},
			Sentence: document.FillSentence(
				l.Schema.Checks["conflict"].MergedSentence, firstMod, otherMod, definition.repeatedKey, definition.Key),
		}
		findings = append(findings, l.makeReportFinding(finding, first.Origin, other.Origin))
	}

	return findings
}

// judgeUnknownWinner returns the finding of two mods' copies that share the highest priority. Where
// one of the two depends on the other, it is found in that mod's own file.
func (l *LoadOrder) judgeUnknownWinner(database *schema.Database, definition Definition) []ReportFinding {
	var findings []ReportFinding
	first := definition.Copies[0]
	if first.CopyState != CopyStateUnknown {
		return nil
	}

	for _, other := range definition.Copies[1:] {
		if other.CopyState != CopyStateUnknown {
			continue
		}

		isMod := first.Origin != files.OriginVanilla && other.Origin != files.OriginVanilla
		isDependency := l.isDependency(first.Origin, other.Origin) || l.isDependency(other.Origin, first.Origin)
		if !isMod || other.Origin == first.Origin || isDependency {
			continue
		}

		sites := []document.Site{first.Site, other.Site}
		finding := l.makeFinding("conflicting-priority", sites, definition.Key, database.PriorityField)
		findings = append(findings, l.makeReportFinding(finding, first.Origin, other.Origin))
	}

	return findings
}

// judgeOverrides returns the finding of the mod's copy that the game uses in place of its own. A
// copy in a file of the game's that the mod has its own of is told with that file.
func (l *LoadOrder) judgeOverrides(database *schema.Database, definition Definition) []ReportFinding {
	winner := definition.Copies[0]
	isGame := func(current Copy) bool { return current.Origin == files.OriginVanilla }
	game := slices.IndexFunc(definition.Copies, isGame)
	if game < 0 || isGame(winner) || !winner.isTaken || database.WinnerRule == winnerRuleMerged || l.hasGameFile(winner.file) {
		return nil
	}

	sites := []document.Site{winner.Site, definition.Copies[game].Site}
	finding := l.makeFinding("override-of-the-game", sites, l.DescribeOrigin(winner.Origin), definition.Key)

	return []ReportFinding{l.makeReportFinding(finding, winner.Origin)}
}

// hasGameFile reports whether the game has a file of its own where a mod's is.
func (l *LoadOrder) hasGameFile(position int32) bool {
	_, hidden, _ := l.Mounts.FindLoaded(l.Mounts.Files[position].RelativePath)

	return slices.ContainsFunc(hidden, func(file files.File) bool { return file.Origin == files.OriginVanilla })
}

// judgeFiles returns the finding of each file of a mod that another mod's stands in place of, and
// of each that stands in place of the game's. Files that are the same are in no conflict, and one
// outside every folder of the game is none of its files.
func (l *LoadOrder) judgeFiles() []ReportFinding {
	var findings []ReportFinding
	for position, file := range l.Mounts.Files {
		isModFile := file.Origin != files.OriginVanilla && l.Mounts.Has(int32(position)) && l.Mounts.IsListed(int32(position))
		if !isModFile || file.Format == files.FormatDescriptor || !l.Mounts.IsVanillaFolder(int32(position)) {
			continue
		}

		mod := l.DescribeOrigin(file.Origin)
		site := document.Site{Path: file.Path, Range: jomini.ToLineRange(1)}
		loaded, hidden, ok := l.Mounts.FindLoaded(file.RelativePath)
		winnerSite := document.Site{Path: loaded.Path, Range: jomini.ToLineRange(1)}
		isGame := func(other files.File) bool { return other.Origin == files.OriginVanilla }
		switch game := slices.IndexFunc(hidden, isGame); {
		case !ok || l.Mounts.IsUnmounted(int32(position)):
		case loaded.Path != file.Path && loaded.Origin != file.Origin && !l.hasSameContent(file, loaded):
			winnerMod := l.DescribeOrigin(loaded.Origin)
			sites := []document.Site{winnerSite, site}
			finding := l.makeFinding("file-conflict", sites, mod, winnerMod, file.RelativePath, winnerMod)
			conflict := l.makeConflict(finding, loaded.Origin, file.Origin)
			conflict.IsFixedByOrder = l.isDependency(loaded.Origin, file.Origin)
			findings = append(findings, conflict)
		case loaded.Path == file.Path && game >= 0:
			sites := []document.Site{site, {Path: hidden[game].Path, Range: jomini.ToLineRange(1)}}
			finding := l.makeFinding("override-of-the-game", sites, mod, hidden[game].RelativePath)
			findings = append(findings, l.makeReportFinding(finding, file.Origin))
		}
	}

	return findings
}

// hasSameContent reports whether two files hold the same bytes, an open one those it would be saved
// with. One that cannot be read is not the same as another.
func (l *LoadOrder) hasSameContent(file, other files.File) bool {
	open, otherOpen := l.Documents[file.FoldedPath], l.Documents[other.FoldedPath]
	if open == nil && otherOpen == nil && file.Size != other.Size {
		return false
	}

	content, err := readContent(file, open)
	otherContent, otherErr := readContent(other, otherOpen)

	return err == nil && otherErr == nil && bytes.Equal(content, otherContent)
}

// readContent returns the content of a file, which is that of its document where it is open.
func readContent(file files.File, open *document.Document) ([]byte, error) {
	if open != nil {
		return open.Text.Encode(), nil
	}

	return os.ReadFile(file.Path)
}

// makeConflict returns a finding about a mod whose copy the game uses another mod's in place of,
// with the severity its check has where the winner depends on the other.
func (l *LoadOrder) makeConflict(finding document.Finding, winner, other string) ReportFinding {
	made := l.makeReportFinding(finding, winner, other)
	if severity := l.Schema.Checks[finding.Check].DependencySeverity; severity != "" && l.isDependency(other, winner) {
		made.Severity = severity
	}

	return made
}

// isDependency reports whether the second of two mods depends on the first, by itself or through
// another it depends on.
func (l *LoadOrder) isDependency(dependency, origin string) bool {
	return slices.Contains(l.ListDependencies(origin), dependency)
}
