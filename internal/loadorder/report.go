package loadorder

import (
	"cmp"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/schema"
)

// JudgeOptions are what the user leaves out of a report. A mod's IsIgnored is in its Mod.
type JudgeOptions struct {
	// IgnoredChecks are the ids of checks, and IgnoredPairs the origins of each two mods whose
	// conflicts are left out.
	IgnoredChecks []string
	IgnoredPairs  [][2]string
}

// A Report is the findings for one load order, counted and in the order a page shows them.
type Report struct {
	// Conflicts holds what the mods do to each other, Patch what the game's patches did under
	// them, and Mods the findings of each mod's own files, in load order.
	Conflicts ReportSection   `json:"conflicts"`
	Patch     ReportSection   `json:"patch"`
	Mods      []ReportSection `json:"mods"`

	// Tally counts the findings of every section but those of the external mods.
	Tally map[string]int `json:"tally"`

	// IgnoredCheckCounts and IgnoredPairCounts hold how many findings each member of the options'
	// IgnoredChecks and IgnoredPairs leaves out, in their order.
	IgnoredCheckCounts []int `json:"ignoredCheckCounts"`
	IgnoredPairCounts  []int `json:"ignoredPairCounts"`

	// UnknownCounts holds how many records of the mods' files were not judged, for each cause that
	// has one, the most first.
	UnknownCounts []UnknownCount `json:"unknownCounts"`

	// FixingOrder is the load order that has every mod after those it depends on and else stays as
	// it is, which fixes each finding that IsFixedByOrder. It is empty where this one is it.
	FixingOrder []string `json:"fixingOrder"`
}

// A ReportSection is one section of a report.
type ReportSection struct {
	// Origin is the mod the section is about, and "" for one about every mod.
	Origin string `json:"origin"`

	// Findings are ordered by their severity, then by how many their check has in the section, then
	// by their own count. Tally holds how many have each severity.
	Findings []ReportFinding `json:"findings"`
	Tally    map[string]int  `json:"tally"`
}

// A ReportFinding is a finding as a report tells it. Those of one check with one sentence, in the
// same files, are one, with the sites of each.
type ReportFinding struct {
	document.Finding

	// Origins are the mods it is about, the winner first in a conflict.
	Origins  []string `json:"origins"`
	Severity string   `json:"severity"`
	Count    int      `json:"count"`

	// IsFixedByOrder is whether the report's FixingOrder fixes it.
	IsFixedByOrder bool `json:"isFixedByOrder"`
}

// An UnknownCount is how many records one cause leaves unknown. The schema's UnknownCauses holds
// its words.
type UnknownCount struct {
	UnknownCause string `json:"unknownCause"`
	Count        int    `json:"count"`
}

// Judge returns the report of the load order. It scans no file again, and reads only those whose
// bytes or whose blocks must be compared.
func (l *LoadOrder) Judge(options JudgeOptions) Report {
	var judged []string
	for _, mod := range l.Mods {
		if !mod.IsIgnored {
			judged = append(judged, mod.Origin)
		}
	}

	findings := slices.Concat(l.Filter(judged).judgeConflicts(), l.judgeMods(), l.judgeModFiles())
	report := Report{
		IgnoredCheckCounts: make([]int, len(options.IgnoredChecks)),
		IgnoredPairCounts:  make([]int, len(options.IgnoredPairs)),
		UnknownCounts:      l.countUnknown(), Tally: map[string]int{}, FixingOrder: l.resolveFixingOrder(),
	}
	findings = slices.DeleteFunc(findings, func(finding ReportFinding) bool { return report.ignores(options, finding) })

	bySection := map[string][]ReportFinding{}
	for _, finding := range findings {
		// Two mods' copies of one priority are a conflict, and one mod's are of its own files.
		section := l.Schema.Checks[finding.Check].Question
		switch {
		case len(finding.Origins) > 1:
			section = schema.QuestionConflicts
		case section == "":
			section = finding.Origins[0]
		}

		bySection[section] = append(bySection[section], finding)
		if mod, _ := l.FindMod(finding.Origins[0]); !mod.IsExternal || section == schema.QuestionConflicts {
			report.Tally[finding.Severity] += finding.Count
		}
	}

	report.Conflicts = l.makeSection("", bySection[schema.QuestionConflicts])
	report.Patch = l.makeSection("", bySection[schema.QuestionPatch])
	for _, mod := range l.Mods {
		report.Mods = append(report.Mods, l.makeSection(mod.Origin, bySection[mod.Origin]))
	}

	return report
}

// ignores reports whether the options leave a finding out, and counts it for what does.
func (r *Report) ignores(options JudgeOptions, finding ReportFinding) bool {
	if position := slices.Index(options.IgnoredChecks, finding.Check); position >= 0 {
		r.IgnoredCheckCounts[position] += finding.Count

		return true
	}

	position := slices.IndexFunc(options.IgnoredPairs, func(pair [2]string) bool {
		return len(finding.Origins) == 2 && slices.Contains(finding.Origins, pair[0]) && slices.Contains(finding.Origins, pair[1])
	})
	if position >= 0 {
		r.IgnoredPairCounts[position] += finding.Count
	}

	return position >= 0
}

// makeReportFinding returns a finding as a report tells it, about the given mods. The game is none
// of them.
func (l *LoadOrder) makeReportFinding(finding document.Finding, origins ...string) ReportFinding {
	isGame := func(origin string) bool { return origin == files.OriginVanilla }

	return ReportFinding{
		Finding: finding, Origins: slices.DeleteFunc(origins, isGame), Count: 1,
		Severity: l.Schema.Checks[finding.Check].Severity,
	}
}

// makeSection returns the section of the given findings, with those that are the same but for
// their lines as one.
func (l *LoadOrder) makeSection(origin string, findings []ReportFinding) ReportSection {
	section := ReportSection{Origin: origin, Findings: []ReportFinding{}, Tally: map[string]int{}}
	positions, checkCounts := map[string]int{}, map[string]int{}
	for _, finding := range findings {
		section.Tally[finding.Severity] += finding.Count
		checkCounts[finding.Check] += finding.Count

		key := finding.makeID()
		position, ok := positions[key]
		if !ok {
			positions[key] = len(section.Findings)
			section.Findings = append(section.Findings, finding)

			continue
		}

		same := &section.Findings[position]
		same.Count += finding.Count
		same.Sites = slices.Concat(same.Sites, finding.Sites)
	}

	rank := func(severity string) int {
		return slices.IndexFunc(l.Schema.Severities, func(label schema.Label) bool { return label.Key == severity })
	}
	slices.SortStableFunc(section.Findings, func(finding, other ReportFinding) int {
		return cmp.Or(
			cmp.Compare(rank(finding.Severity), rank(other.Severity)),
			cmp.Compare(checkCounts[other.Check], checkCounts[finding.Check]),
			cmp.Compare(finding.Check, other.Check), cmp.Compare(other.Count, finding.Count),
		)
	})

	return section
}

// makeID returns what tells a finding from any other of its section, whatever lines it is on: its
// check, its sentence and the files of its sites.
func (f ReportFinding) makeID() string {
	id := []string{f.Check}
	for _, sentencePart := range f.Sentence {
		id = append(id, sentencePart.Text)
	}

	for _, site := range f.Sites {
		id = append(id, site.Path)
	}

	return strings.Join(id, "\x00")
}

// countUnknown returns how many records of the mods' files each cause leaves unknown.
func (l *LoadOrder) countUnknown() []UnknownCount {
	counts := map[string]int{}
	for _, rootIndex := range l.listModIndexes() {
		for _, file := range rootIndex.Files {
			for cause, count := range file.UnknownCounts {
				counts[cause] += count
			}
		}
	}

	unknownCounts := []UnknownCount{}
	for _, cause := range slices.Sorted(maps.Keys(counts)) {
		unknownCounts = append(unknownCounts, UnknownCount{UnknownCause: cause, Count: counts[cause]})
	}
	slices.SortStableFunc(unknownCounts, func(current, other UnknownCount) int { return cmp.Compare(other.Count, current.Count) })

	return unknownCounts
}

// listModIndexes returns the indexes of the mods the load order has.
func (l *LoadOrder) listModIndexes() []*index.Index {
	var indexes []*index.Index
	for _, rootIndex := range l.Indexes {
		if _, ok := l.FindMod(rootIndex.Root.Origin); ok {
			indexes = append(indexes, rootIndex)
		}
	}

	return indexes
}

// resolveFixingOrder returns the origins of the mods with each after those it depends on, and nil
// where the load order has them so. Two mods that depend on each other stay as they are.
func (l *LoadOrder) resolveFixingOrder() []string {
	var order, current []string
	var add func(origin string)
	add = func(origin string) {
		mod, ok := l.FindMod(origin)
		if !ok || slices.Contains(order, origin) {
			return
		}

		for _, dependency := range mod.Dependencies {
			if !l.isDependency(origin, dependency) {
				add(dependency)
			}
		}

		order = append(order, origin)
	}

	for _, mod := range l.Mods {
		current = append(current, mod.Origin)
		add(mod.Origin)
	}

	if slices.Equal(order, current) {
		return nil
	}

	return order
}

// judgeModFiles returns the findings of every file of the mods, as JudgeFile gives those of one. A
// file that another mod's stands in place of has none here, since the game never reads it.
func (l *LoadOrder) judgeModFiles() []ReportFinding {
	var findings []ReportFinding
	for _, mod := range l.Mods {
		// Each goroutine has a judge of its own.
		judges := make([]*judge, files.Workers)
		scanned := slices.DeleteFunc(l.listScanned(mod.Origin), func(file scannedFile) bool {
			position, ok := l.Mounts.FindFile(file.Path)
			if !ok {
				return false
			}

			hiding, _ := l.Mounts.FindHiding(position)

			return hiding.HidingRule == files.HidingShadowed && hiding.Root.Origin != mod.Origin
		})
		found := make([][]document.Finding, len(scanned))
		files.Each(len(scanned), func(running, position int) {
			if judges[running] == nil {
				judges[running], _ = l.newJudge(mod.Origin)
			}

			found[position] = judges[running].judgeFile(scanned[position])
		})

		for _, finding := range slices.Concat(found...) {
			findings = append(findings, l.makeReportFinding(finding, mod.Origin))
		}
	}

	return findings
}

// judgeMods returns what is found of each mod as a whole: a dependency the workspace lacks, the
// game version it is made for, and the folders the game never reads.
func (l *LoadOrder) judgeMods() []ReportFinding {
	var findings []ReportFinding
	for _, mod := range l.Mods {
		var sites []document.Site
		if mod.DescriptorPath != "" {
			sites = []document.Site{{Path: mod.DescriptorPath, Range: jomini.ToLineRange(1)}}
		}

		for _, missing := range mod.MissingDependencies {
			finding := l.makeFinding("missing-dependency", sites, l.describeOrigin(mod.Origin), missing)
			findings = append(findings, l.makeReportFinding(finding, mod.Origin))
		}

		if matches, judged := mod.GameVersion.Match(l.InstallVersion); judged && !matches {
			facts := []string{l.describeOrigin(mod.Origin), mod.GameVersion.String(), l.InstallVersion.String()}
			finding := l.makeFinding("made-for-another-game-version", sites, facts...)
			findings = append(findings, l.makeReportFinding(finding, mod.Origin))
		}
	}

	return append(findings, l.judgeFolders()...)
}

// judgeFolders returns the finding of each folder of a mod that the game never reads, at its first
// file: a first folder that the game has none of, or, in a game with stages, that is no stage, and
// one of the setup that no definition names. A folder whose name begins with a dot is no folder of
// a game, and the misspelled localization folder has a check of its own.
func (l *LoadOrder) judgeFolders() []ReportFinding {
	const ignoredFolder = "localisation"

	type modFolder struct{ origin, folder string }
	var folders []modFolder
	first, counts := map[modFolder]files.File{}, map[modFolder]int{}
	isRead := map[modFolder]bool{}
	for position, file := range l.Mounts.Files {
		folder, _, isNested := strings.Cut(file.RelativePath, "/")
		if file.Origin == files.OriginVanilla || !l.Mounts.IsListed(int32(position)) || !isNested || strings.HasPrefix(folder, ".") {
			continue
		}

		below := file.PathBelowStage()
		belowFolder, _, _ := strings.Cut(below, "/")
		_, isSetup := l.Schema.FindSetupDatabase(below)
		switch {
		case l.Mounts.IsUnmounted(int32(position)):
		case !l.Mounts.IsVanillaFolder(int32(position)) && belowFolder != below && belowFolder != ignoredFolder:
			folder = path.Join(file.Stage, belowFolder)
		case isSetup && file.Format == files.FormatScript:
			folder = path.Dir(file.RelativePath)
			place := modFolder{origin: file.Origin, folder: folder}
			isRead[place] = isRead[place] || len(l.listReadBy(file, map[string]bool{})) > 0
		default:
			continue
		}

		place := modFolder{origin: file.Origin, folder: folder}
		if counts[place] == 0 {
			folders, first[place] = append(folders, place), file
		}

		counts[place]++
	}

	var findings []ReportFinding
	for _, place := range folders {
		if isRead[place] {
			continue
		}

		sites := []document.Site{{Path: first[place].Path, Range: jomini.ToLineRange(1)}}
		finding := l.makeFinding("folder-the-game-never-reads", sites, place.folder, strconv.Itoa(counts[place]))
		findings = append(findings, l.makeReportFinding(finding, place.origin))
	}

	return findings
}
