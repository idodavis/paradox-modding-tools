package loadorder

import (
	"cmp"
	"path"
	"slices"
	"strconv"
	"strings"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/patch"
	"paradox-modding-tools/internal/schema"
	"paradox-modding-tools/internal/texture"
)

// JudgeFile returns the findings of the file of a mod at a path: those of the walk, and those that
// take the load order to tell, in the order of their sites. A file is judged as its mod is played
// with the mods it depends on and no other. A file of the game has no findings.
func (l *LoadOrder) JudgeFile(filePath string) []document.Finding {
	file, ok := l.findScanned(filePath)
	judged, isMod := l.newJudge(file.Origin)
	if !ok || !isMod {
		return nil
	}

	return judged.judgeFile(file)
}

// A judge judges the files of one mod. It keeps what it has found of each name, so it is for one
// goroutine.
type judge struct {
	// LoadOrder is that of the game, the mod and the mods it depends on, and whole that of every
	// mod.
	*LoadOrder
	whole *LoadOrder
	mod   Mod

	// versionRange holds the patches after the version the mod is made for.
	versionRange patch.Patches

	named map[definitionName]namedDefinition

	// scripted holds the definition of each trigger and effect referred to so far.
	scripted map[writtenName]Definition
}

type definitionName struct{ database, key string }

// A namedDefinition is what the load order has under a name that a file refers to: whether it is
// defined for every file, and else the paths of the files that define it for themselves alone and
// the mod the judged one does not depend on that defines it, "" for none.
type namedDefinition struct {
	isDefined  bool
	localPaths []string
	elsewhere  string
}

// newJudge returns the judge of a mod's files, and false for an origin that is no mod's.
func (l *LoadOrder) newJudge(origin string) (*judge, bool) {
	mod, ok := l.FindMod(origin)
	if !ok {
		return nil, false
	}

	// A range that is not known tells of no patch.
	versionRange, _ := l.Patches.ListVersionRange(mod.GameVersion, l.InstallVersion)

	return &judge{
		LoadOrder: l.Filter(append(l.ListDependencies(origin), origin)), whole: l, mod: mod,
		versionRange: versionRange, named: map[definitionName]namedDefinition{}, scripted: map[writtenName]Definition{},
	}, true
}

// judgeFile returns the findings a file was given by its walk with those its occurrences make in
// the load order, in the order of their sites.
func (j *judge) judgeFile(file scannedFile) []document.Finding {
	findings, occurrences := slices.Clone(file.Findings), file.index.ListFileOccurrences(file.File)
	add := func(finding document.Finding, ok bool) {
		if ok {
			findings = append(findings, finding)
		}
	}

	changed, isFileChanged := j.judgeChangedFile(file.File.File)
	add(changed, isFileChanged)
	for _, occurrence := range occurrences {
		// What is found of a whole file is not told of each definition in it again.
		if occurrence.Role == document.RoleDefines && !isFileChanged {
			add(j.judgeChangedCopy(occurrence))
		}

		switch {
		case occurrence.Role == document.RoleDefines:
			add(j.judgeEntryMode(occurrence))
			add(j.judgePriority(occurrence))
			add(j.judgeTitle(occurrence, occurrences))
		case occurrence.Role == document.RoleLocalizes:
			add(j.judgeRepeated(occurrence, file.Language))
		case file.Language == "" || slices.Contains(j.Languages, file.Language):
			add(j.judgeReference(occurrence, occurrences))
			findings = append(findings, j.judgeParameters(occurrence)...)
		}
	}

	slices.SortStableFunc(findings, func(finding, other document.Finding) int {
		site, otherSite := finding.Sites[0].Range, other.Sites[0].Range

		return cmp.Or(
			cmp.Compare(site.StartLine, otherSite.StartLine), cmp.Compare(site.StartColumn, otherSite.StartColumn),
		)
	})

	return findings
}

// judgeChangedFile returns the finding of a mod's copy of a file of the game that a patch changed
// after the version the mod is made for, and none where the two are the same by now.
func (j *judge) judgeChangedFile(file files.File) (document.Finding, bool) {
	difference, version, ok := j.versionRange.LookupFile(file.RelativePath)
	if !ok {
		return document.Finding{}, false
	}

	_, hidden, _ := j.Mounts.FindLoaded(file.RelativePath)
	isSame := func(other files.File) bool {
		return other.Origin == files.OriginVanilla && j.hasSameContent(file, other)
	}
	if slices.ContainsFunc(hidden, isSame) {
		return document.Finding{}, false
	}

	sites := []document.Site{{Path: file.Path, Range: jomini.ToLineRange(1)}}

	return j.makeFinding("game-file-changed-under-the-copy", sites, difference, version.String()), true
}

// judgeChangedCopy returns the finding of a mod's copy of a definition of the game that a patch
// changed after the version the mod is made for, and none where the two are the same by now. What
// the game joins to its own is no copy of it.
func (j *judge) judgeChangedCopy(occurrence document.Occurrence) (document.Finding, bool) {
	database := j.Schema.Databases[occurrence.Database]
	isAdding := func(entryMode schema.EntryMode) bool {
		return entryMode.Key == occurrence.EntryMode && entryMode.Found == entryModeAdded
	}
	difference, version, ok := j.versionRange.Lookup(occurrence.Database, occurrence.Key)
	if !ok || occurrence.Local || database.SetsUp != "" || database.WinnerRule == winnerRuleMerged ||
		slices.ContainsFunc(j.Schema.EntryModes, isAdding) {
		return document.Finding{}, false
	}

	isSame := func(other Copy) bool { return other.Origin == files.OriginVanilla && other.Hash == occurrence.Hash }
	if slices.ContainsFunc(j.listCopies(occurrence.Database, occurrence.Key), isSame) {
		return document.Finding{}, false
	}

	sites, facts := []document.Site{occurrence.Site}, []string{occurrence.Key, difference.Difference, version.String()}

	return j.makeFinding("game-definition-changed-under-the-copy", sites, facts...), true
}

// judgeReference returns the finding of a reference that nothing defines, or that is read before
// what it needs. One the game renamed or removed after the version the mod is made for is told as
// that, and the title of a definition as its missing title. An optional one is not judged, and nor
// is the name of a file alone, which is in a folder no source tells.
func (j *judge) judgeReference(
	occurrence document.Occurrence, occurrences []document.Occurrence,
) (document.Finding, bool) {
	isLocalization := occurrence.Database == schema.ValueLocalization
	isTitle := isLocalization && occurrence.Own && slices.Contains(j.Schema.TitleFields, occurrence.Field)
	switch {
	case occurrence.Optional || occurrence.Database == schema.ValueFile && !strings.Contains(occurrence.Key, "/"):
		return document.Finding{}, false
	case isTitle && j.hasText(occurrence.Key), !isTitle && j.isDefined(occurrence):
		return j.judgeReadFirst(occurrence, occurrences)
	}

	if finding, ok := j.judgePatched(occurrence); ok {
		return finding, true
	}

	switch {
	case isTitle:
		return j.makeMissing("missing-title-localization", occurrence, occurrence.Key, occurrences[occurrence.Holder].Key), true
	case isLocalization:
		return j.makeMissing("unknown-localization-key", occurrence, occurrence.Key), true
	case occurrence.Database == schema.TextFormatting:
		return j.makeMissing("unknown-text-markup", occurrence, "no file defines the format "+occurrence.Key), true
	case occurrence.Database == schema.TextIcons:
		return j.makeMissing("unknown-text-markup", occurrence, "no file defines the icon "+occurrence.Key), true
	}

	return j.makeMissing("unresolved-reference", occurrence, describeDatabase(occurrence.Database), occurrence.Key), true
}

// makeMissing returns the finding of a check for a key that nothing defines, at an occurrence. The
// given facts fill the check's sentence, unless a mod that this one does not depend on has the key.
func (j *judge) makeMissing(check string, occurrence document.Occurrence, facts ...string) document.Finding {
	sites := []document.Site{occurrence.Site}
	if elsewhere := j.resolveName(occurrence.Database, occurrence.Key).elsewhere; elsewhere != "" {
		sentence := j.Schema.Checks[check].ElsewhereSentence
		facts = []string{j.whole.describeOrigin(elsewhere), occurrence.Key}

		return document.Finding{Check: check, Sentence: document.FillSentence(sentence, facts...), Sites: sites}
	}

	finding := j.makeFinding(check, sites, facts...)
	finding.Database, finding.Key = occurrence.Database, occurrence.Key

	return finding
}

// makeFinding returns a finding of a check, whose sentence the given facts fill.
func (l *LoadOrder) makeFinding(check string, sites []document.Site, facts ...string) document.Finding {
	return document.Finding{Check: check, Sentence: document.FillSentence(l.Schema.Checks[check].Sentence, facts...), Sites: sites}
}

// findElsewhere returns the mod that defines what a database's key names, of those the judged mod
// does not depend on, and false where none does.
func (j *judge) findElsewhere(database, key string) (string, bool) {
	if database == schema.ValueFile {
		return j.whole.findFileOrigin(key)
	}

	for _, named := range j.whole.listNamed(database, key) {
		for _, current := range j.whole.listCopies(named.Database, named.Key) {
			if !current.Local && !j.Mounts.Has(current.file) && j.whole.Mounts.IsLoaded(current.file) {
				return current.Origin, true
			}
		}
	}

	return "", false
}

// findFileOrigin returns the origin of what a path in script names: a file, as an image with
// another image's extension or a file with no extension is one too, or a folder of files. A path
// may leave out the folders it opens with, as mods/my_icon does those of the game's icons.
func (l *LoadOrder) findFileOrigin(scriptPath string) (string, bool) {
	// filePrefix stands before the path of a file that a mod gives the game's music.
	const filePrefix = "file:/"

	scriptPath = strings.TrimPrefix(scriptPath, filePrefix)
	if found, ok := texture.Resolve(scriptPath, l.findLoadedPath); ok {
		root, _ := l.Mounts.FindRoot(found)

		return root.Origin, true
	}

	foldedPath := "/" + strings.ToLower(strings.Trim(scriptPath, "/"))
	for position, file := range l.Mounts.Files {
		below := "/" + strings.ToLower(file.PathBelowStage())
		rest, ok := strings.CutPrefix(below, foldedPath)
		isNamed := ok && (strings.HasPrefix(rest, "/") || rest == path.Ext(below)) ||
			strings.HasSuffix(strings.TrimSuffix(below, path.Ext(below)), foldedPath)
		if isNamed && l.Mounts.IsLoaded(int32(position)) {
			return file.Origin, true
		}
	}

	return "", false
}

// isDefined reports whether what an occurrence refers to is defined for its file.
func (j *judge) isDefined(occurrence document.Occurrence) bool {
	named := j.resolveName(occurrence.Database, occurrence.Key)

	return named.isDefined || slices.Contains(named.localPaths, occurrence.Site.Path)
}

// resolveName returns what the load order has under a database's key, found the first time it is
// asked of.
func (j *judge) resolveName(database, key string) namedDefinition {
	name := definitionName{database: database, key: key}
	resolved, ok := j.named[name]
	if !ok {
		resolved = j.findNamed(database, key)
		if !resolved.isDefined {
			resolved.elsewhere, _ = j.findElsewhere(database, key)
		}

		j.named[name] = resolved
	}

	return resolved
}

// findNamed returns what resolveName does, without where else a name is defined. A definition of
// the mod's own counts where a mod it depends on hides its file too. A key that no file defines
// and that the game's own files refer to is one the game makes itself.
func (j *judge) findNamed(database, key string) namedDefinition {
	if database == schema.ValueFile {
		_, ok := j.findFileOrigin(key)

		return namedDefinition{isDefined: ok || j.isNamedByGame(database, key)}
	}

	asked, ok := j.lookupDatabase(database)
	if !ok || asked.Definitions[key] != nil && !asked.Definitions[key].Made {
		return namedDefinition{isDefined: true}
	}

	found, hasCopy := namedDefinition{}, false
	for _, named := range j.listNamed(database, key) {
		for _, current := range j.listCopies(named.Database, named.Key) {
			switch {
			case current.Local:
				found.localPaths = append(found.localPaths, current.Site.Path)
			case current.Origin == j.mod.Origin || j.Mounts.IsLoaded(current.file):
				found.isDefined = true
			default:
				hasCopy = true
			}
		}
	}

	found.isDefined = found.isDefined || !hasCopy && j.isNamedByGame(database, key)

	return found
}

// isNamedByGame reports whether a file of the game refers to a key.
func (j *judge) isNamedByGame(database, key string) bool {
	return slices.ContainsFunc(j.Indexes, func(rootIndex *index.Index) bool {
		return rootIndex.Root.Origin == files.OriginVanilla &&
			len(rootIndex.ListOccurrences(database, key, document.RoleRefers)) > 0
	})
}

// hasText reports whether a localization key has a text in one of the load order's languages.
func (j *judge) hasText(key string) bool {
	return slices.ContainsFunc(j.listCopies(schema.ValueLocalization, key), func(current Copy) bool {
		return slices.Contains(j.Languages, current.Language)
	})
}

// judgeReadFirst returns the finding of a reference whose definition must be read before it and is
// read after.
func (j *judge) judgeReadFirst(
	occurrence document.Occurrence, occurrences []document.Occurrence,
) (document.Finding, bool) {
	if !occurrence.Own {
		return document.Finding{}, false
	}

	holding, ok := j.Schema.Databases[occurrences[occurrence.Holder].Database]
	position, isListed := j.Mounts.FindFile(occurrence.Site.Path)
	if !ok || !isListed || holding.Fields[occurrence.Field] == nil || !holding.Fields[occurrence.Field].ReadFirst {
		return document.Finding{}, false
	}

	current := Copy{Occurrence: occurrence, file: position}
	defining := slices.DeleteFunc(j.listCopies(occurrence.Database, occurrence.Key), func(other Copy) bool {
		return !j.Mounts.IsLoaded(other.file)
	})
	isBefore := func(other Copy) bool { return j.compareRead(other, current) < 0 }
	if len(defining) == 0 || slices.ContainsFunc(defining, isBefore) {
		return document.Finding{}, false
	}

	definingPath := j.Mounts.Files[defining[0].file].RelativePath
	sites := []document.Site{occurrence.Site}

	return j.makeFinding("reference-read-before-its-definition", sites, occurrence.Key, definingPath), true
}

// judgePatched returns the finding of a reference to what a patch of the game renamed or removed
// after the version the mod is made for. The key of a word that a definition makes is told by what
// became of that definition.
func (j *judge) judgePatched(occurrence document.Occurrence) (document.Finding, bool) {
	sites := []document.Site{occurrence.Site}
	if occurrence.Database == schema.ValueFile {
		for _, stage := range append([]string{""}, j.Mounts.Roots[0].Stages...) {
			difference, version, _ := j.versionRange.LookupFile(path.Join(stage, occurrence.Key))
			if difference == patch.DifferenceRemoved {
				return j.makeFinding("removed-by-a-game-patch", sites, occurrence.Key, version.String()), true
			}
		}

		return document.Finding{}, false
	}

	for _, named := range j.listNamed(occurrence.Database, occurrence.Key) {
		difference, version, _ := j.versionRange.Lookup(named.Database, named.Key)
		switch difference.Difference {
		case patch.DifferenceRemoved:
			return j.makeFinding("removed-by-a-game-patch", sites, occurrence.Key, version.String()), true
		case patch.DifferenceRenamed:
			replacement := difference.Replacement
			if named.StarKey != "" {
				replacement = j.Schema.Databases[named.Database].FillStarKey(named.StarKey, replacement)
			}

			return j.makeFinding("renamed-by-a-game-patch", sites, occurrence.Key, replacement, version.String()), true
		}
	}

	return document.Finding{}, false
}

// judgeParameters returns the findings of a reference to a scripted definition: one for each
// parameter given there that the definition does not use, and one for each it uses with no default
// that is not given.
func (j *judge) judgeParameters(occurrence document.Occurrence) []document.Finding {
	if occurrence.Database != schema.Triggers && occurrence.Database != schema.Effects {
		return nil
	}

	name := writtenName{database: occurrence.Database, key: occurrence.Key}
	if slices.Contains(j.resolveName(name.database, name.key).localPaths, occurrence.Site.Path) {
		name.askedFrom = occurrence.Site.Path
	}

	definition, ok := j.scripted[name]
	if !ok {
		definition, _ = j.findDefinition(name.database, name.key, name.askedFrom)
		j.scripted[name] = definition
	}

	isScripted := definition.Key == occurrence.Key && len(definition.Copies) > 0 && definition.Copies[0].isTaken
	if !isScripted {
		return nil
	}

	var findings []document.Finding
	add := func(difference, parameter string) {
		sites, facts := []document.Site{occurrence.Site}, []string{difference, parameter, occurrence.Key}
		findings = append(findings, j.makeFinding("parameter-not-used-or-not-set", sites, facts...))
	}

	var keys []string
	for _, parameter := range definition.Copies[0].Parameters {
		key, _, hasDefault := strings.Cut(parameter, document.DefaultSeparator)
		keys = append(keys, key)
		if !hasDefault && !slices.Contains(occurrence.Parameters, key) {
			add("Unset", key)
		}
	}

	for _, key := range occurrence.Parameters {
		if !slices.Contains(keys, key) {
			add("Unused", key)
		}
	}

	return findings
}

// judgeEntryMode returns the finding of a definition whose entry mode finds nothing to change, and
// fails for it.
func (j *judge) judgeEntryMode(occurrence document.Occurrence) (document.Finding, bool) {
	database := j.Schema.Databases[occurrence.Database]
	isMode := func(entryMode schema.EntryMode) bool { return entryMode.Key == occurrence.EntryMode }
	position := slices.IndexFunc(j.Schema.EntryModes, isMode)
	isJudged := database.TakesEntryModes == schema.EntryModesAll || database.TakesEntryModes == schema.EntryModesReplace
	if position < 0 || !isJudged || j.Schema.EntryModes[position].Missing != entryModeError {
		return document.Finding{}, false
	}

	resolved := j.resolveCopies(database, j.listCopies(occurrence.Database, occurrence.Key))
	isIgnored := func(current Copy) bool {
		return current.CopyState == CopyStateIgnored && current.Site == occurrence.Site
	}
	if !slices.ContainsFunc(resolved, isIgnored) {
		return document.Finding{}, false
	}

	sites := []document.Site{occurrence.Site}

	return j.makeFinding("entry-mode-with-nothing-to-change", sites, occurrence.EntryMode, occurrence.Key), true
}

// judgePriority returns the finding of a definition whose copies share the highest priority, at the
// mod's first of them.
func (j *judge) judgePriority(occurrence document.Occurrence) (document.Finding, bool) {
	database := j.Schema.Databases[occurrence.Database]
	if database.PriorityField == "" {
		return document.Finding{}, false
	}

	isKnown := func(current Copy) bool { return current.CopyState != CopyStateUnknown }
	resolved := j.resolveCopies(database, j.listCopies(occurrence.Database, occurrence.Key))
	sites, ok := j.listSites(slices.DeleteFunc(resolved, isKnown), occurrence)
	if !ok {
		return document.Finding{}, false
	}

	return j.makeFinding("conflicting-priority", sites, occurrence.Key, database.PriorityField), true
}

// listSites returns the site of an occurrence and then those of the other copies, and false where
// it is not the mod's first copy of them.
func (j *judge) listSites(copies []Copy, occurrence document.Occurrence) ([]document.Site, bool) {
	slices.SortFunc(copies, j.compareRead)
	first := slices.IndexFunc(copies, func(current Copy) bool { return current.Origin == j.mod.Origin })
	if first < 0 || copies[first].Site != occurrence.Site {
		return nil, false
	}

	sites := []document.Site{occurrence.Site}
	for _, current := range slices.Delete(copies, first, first+1) {
		sites = append(sites, current.Site)
	}

	return sites, true
}

// judgeTitle returns the finding of a definition of the mod's own that writes no title, and that
// has no text under its own key or its database's title key.
func (j *judge) judgeTitle(
	occurrence document.Occurrence, occurrences []document.Occurrence,
) (document.Finding, bool) {
	database := j.Schema.Databases[occurrence.Database]
	if database.TitleKey == "" || occurrence.EntryMode != "" || occurrence.Local {
		return document.Finding{}, false
	}

	for _, held := range occurrences[occurrence.Position+1:] {
		if held.Holder < occurrence.Position {
			break
		}

		if held.Holder == occurrence.Position && held.Own && slices.Contains(j.Schema.TitleFields, held.Field) {
			return document.Finding{}, false
		}
	}

	isGame := func(current Copy) bool { return current.Origin == files.OriginVanilla }
	titleKey := placeKey(database.TitleKey, occurrence.Key)
	if j.hasText(titleKey) || j.hasText(occurrence.Key) ||
		slices.ContainsFunc(j.listCopies(occurrence.Database, occurrence.Key), isGame) {
		return document.Finding{}, false
	}

	title := document.Occurrence{Database: schema.ValueLocalization, Key: titleKey, Site: occurrence.Site}

	return j.makeMissing("missing-title-localization", title, titleKey, occurrence.Key), true
}

// judgeRepeated returns the finding of a localization key that the mod writes more than once in a
// language, at the first of its lines. One in a replace folder stands over another on purpose.
func (j *judge) judgeRepeated(occurrence document.Occurrence, language loc.Language) (document.Finding, bool) {
	copies := slices.DeleteFunc(j.listCopies(occurrence.Database, occurrence.Key), func(current Copy) bool {
		isOther := current.Origin != j.mod.Origin || current.Language != language

		return isOther || current.isReplacing || !j.Mounts.IsLoaded(current.file)
	})
	if len(copies) < 2 {
		return document.Finding{}, false
	}

	count := strconv.Itoa(len(copies))
	sites, ok := j.listSites(copies, occurrence)
	if !ok {
		return document.Finding{}, false
	}

	return j.makeFinding("duplicate-localization-key", sites, occurrence.Key, count, language.Describe()), true
}
