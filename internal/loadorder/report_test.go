package loadorder

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"testing"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/patch"
)

func TestLoadOrder_Judge(t *testing.T) {
	vanilla := map[string]string{traitsPath: "brave = { opposites = { craven } }\ncraven = { opposites = { brave } }"}
	first := map[string]string{
		"common/traits/a.txt": "calm = { opposites = { gone gone } }\ncold = { opposites = { lost } }",
		"notes/plan.txt":      "",
	}
	last := map[string]string{"common/traits/b.txt": "calm = { opposites = { gone } }"}

	tests := []struct {
		name      string
		options   JudgeOptions
		mods      [2]Mod
		conflicts []string
		first     []string
		last      []string
		tally     map[string]int
	}{
		{
			name: "every_finding", conflicts: []string{"conflict 1"},
			first: []string{"unresolved-reference 2", "unresolved-reference 1", "folder-the-game-never-reads 1"},
			last:  []string{"unresolved-reference 1"}, tally: map[string]int{"critical": 1, "error": 4, "warning": 1},
		},
		{
			name: "ignored_check", options: JudgeOptions{IgnoredChecks: []string{"unresolved-reference", "wrong-value"}},
			conflicts: []string{"conflict 1"}, first: []string{"folder-the-game-never-reads 1"},
			tally: map[string]int{"critical": 1, "warning": 1},
		},
		{
			name: "ignored_pair", options: JudgeOptions{IgnoredPairs: [][2]string{{firstMod, lastMod}}},
			first: []string{"unresolved-reference 2", "unresolved-reference 1", "folder-the-game-never-reads 1"},
			last:  []string{"unresolved-reference 1"}, tally: map[string]int{"error": 4, "warning": 1},
		},
		{
			name: "external_mod", mods: [2]Mod{{IsExternal: true}, {}}, conflicts: []string{"conflict 1"},
			first: []string{"unresolved-reference 2", "unresolved-reference 1", "folder-the-game-never-reads 1"},
			last:  []string{"unresolved-reference 1"}, tally: map[string]int{"critical": 1, "error": 1},
		},
		{
			name: "ignored_mod", mods: [2]Mod{{}, {IsIgnored: true}},
			first: []string{"unresolved-reference 2", "unresolved-reference 1", "folder-the-game-never-reads 1"},
			last:  []string{"unresolved-reference 1"}, tally: map[string]int{"error": 4, "warning": 1},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			l := makeLoadOrder(t, install.CK3, vanilla, first, last)
			for position, mod := range test.mods {
				l.Mods[position].IsExternal, l.Mods[position].IsIgnored = mod.IsExternal, mod.IsIgnored
			}

			report := l.Judge(test.options)
			sections := []ReportSection{report.Conflicts, report.Mods[0], report.Mods[1]}
			for position, want := range [][]string{test.conflicts, test.first, test.last} {
				if got := listCounts(sections[position]); !slices.Equal(got, want) {
					t.Errorf("Judge() has %q in section %d, want %q", got, position, want)
				}
			}

			if !maps.Equal(report.Tally, test.tally) {
				t.Errorf("Judge() has the tally %v, want %v", report.Tally, test.tally)
			}
		})
	}
}

func TestLoadOrder_JudgeReplacedFile(t *testing.T) {
	const sharedPath = "common/traits/a.txt"
	l := makeLoadOrder(t, install.CK3,
		map[string]string{traitsPath: "brave = { opposites = { craven } }\ncraven = { opposites = { brave } }"},
		map[string]string{sharedPath: "calm = { opposites = { gone } }", "common/traits/b.txt": "cold = { opposites = { lost } }"},
		map[string]string{sharedPath: "calm = { opposites = { brave } }"},
	)

	report := l.Judge(JudgeOptions{})
	if got, want := listCounts(report.Conflicts), []string{"file-conflict 1"}; !slices.Equal(got, want) {
		t.Errorf("Judge() has the conflicts %q, want %q", got, want)
	}

	var got []string
	for _, finding := range report.Mods[0].Findings {
		got = append(got, finding.Check+" "+filepath.Base(finding.Sites[0].Path))
	}
	if want := []string{"unresolved-reference b.txt"}; !slices.Equal(got, want) {
		t.Errorf("Judge() has the findings %q of the first mod, want %q", got, want)
	}
}

func TestLoadOrder_JudgeIgnoredCounts(t *testing.T) {
	l := makeLoadOrder(t, install.CK3,
		map[string]string{traitsPath: "brave = { opposites = { craven } }\ncraven = { opposites = { brave } }"},
		map[string]string{"common/traits/a.txt": "calm = { opposites = { gone } }"},
		map[string]string{"common/traits/b.txt": "calm = { opposites = { calm } }"},
	)
	report := l.Judge(JudgeOptions{
		IgnoredChecks: []string{"wrong-value", "unresolved-reference"},
		IgnoredPairs:  [][2]string{{lastMod, firstMod}, {firstMod, "gone"}},
	})

	if want := []int{0, 1}; !slices.Equal(report.IgnoredCheckCounts, want) {
		t.Errorf("Judge() counts %v for the checks left out, want %v", report.IgnoredCheckCounts, want)
	}
	if want := []int{1, 0}; !slices.Equal(report.IgnoredPairCounts, want) {
		t.Errorf("Judge() counts %v for the pairs left out, want %v", report.IgnoredPairCounts, want)
	}
}

func TestLoadOrder_JudgePatch(t *testing.T) {
	l := makeLoadOrder(t, install.CK3,
		map[string]string{
			traitsPath: "brave = { index = 1 }\ncraven = { index = 2 }", "common/traits/same.txt": "calm = { index = 3 }",
		},
		map[string]string{
			traitsPath: "brave = { index = 4 }", "common/traits/same.txt": "calm = { index = 3 }",
			"common/traits/z.txt": "craven = { index = 5 }\ncalm = { index = 3 }",
		},
	)
	l.InstallVersion, l.Mods[0].GameVersion = install.ParseVersion("1.1"), install.ParseVersion("1.0")
	l.Patches = patch.Patches{{
		Base: install.ParseVersion("1.0"), Version: install.ParseVersion("1.1"),
		KeyDifferences: map[string][]patch.KeyDifference{"traits": {
			{Key: "brave", Difference: patch.DifferenceChanged}, {Key: "calm", Difference: patch.DifferenceChanged},
			{Key: "craven", Difference: patch.DifferenceChanged},
		}},
		ChangedFiles: []string{traitsPath, "common/traits/same.txt"},
	}}

	var got []string
	for _, finding := range l.Judge(JudgeOptions{}).Patch.Findings {
		got = append(got, finding.Check+": "+document.JoinSentence(finding.Sentence))
	}

	want := []string{
		"game-definition-changed-under-the-copy: The game's own craven was changed in version 1.1.",
		"game-file-changed-under-the-copy: The game's own copy of this file was changed in version 1.1.",
		"made-for-another-game-version: The first mod is made for game version 1.0, and the installed one is 1.1.",
	}
	if !slices.Equal(got, want) {
		t.Errorf("Judge() has the patch findings %q, want %q", got, want)
	}
}

func TestLoadOrder_resolveFixingOrder(t *testing.T) {
	tests := []struct {
		mods []Mod
		want []string
	}{
		{mods: []Mod{{Origin: "a"}, {Origin: "b", Dependencies: []string{"a"}}}},
		{
			mods: []Mod{{Origin: "a", Dependencies: []string{"b"}}, {Origin: "b", Dependencies: []string{"c"}}, {Origin: "c"}},
			want: []string{"c", "b", "a"},
		},
		{mods: []Mod{{Origin: "a", Dependencies: []string{"b"}}, {Origin: "b", Dependencies: []string{"a"}}}},
	}

	for _, test := range tests {
		l := &LoadOrder{BuildOptions: BuildOptions{Mods: test.mods}}
		if got := l.resolveFixingOrder(); !slices.Equal(got, test.want) {
			t.Errorf("resolveFixingOrder() of %+v = %q, want %q", test.mods, got, test.want)
		}
	}
}

func TestLoadOrder_judgeMods(t *testing.T) {
	l := makeLoadOrder(t, install.EU5,
		map[string]string{
			"in_game/common/laws/a.txt":        "harvest = { a = 1 }",
			"main_menu/common/bookmarks/a.txt": "age = { setup_folder = \"setup/1337\" }",
			"main_menu/setup/1337/core.txt":    "character_db = { king = { } }",
		},
		map[string]string{
			"common/laws/b.txt": "", "common/laws/c.txt": "", ".metadata/metadata.json": "", "README.md": "",
			"in_game/tools/a.txt": "", "main_menu/setup/1337/mod.txt": "", "main_menu/setup/1400/mod.txt": "",
		},
	)
	l.Mods[0].MissingDependencies, l.Mods[0].DescriptorPath = []string{"Base mod"}, "metadata.json"

	var got []string
	for _, finding := range l.judgeMods() {
		got = append(got, document.JoinSentence(finding.Sentence))
	}

	want := []string{
		"The first mod depends on Base mod, which the workspace does not have.",
		"The game never reads the folder common. Files in it: 2.",
		"The game never reads the folder in_game/tools. Files in it: 1.",
		"The game never reads the folder main_menu/setup/1400. Files in it: 1.",
	}
	if !slices.Equal(got, want) {
		t.Errorf("judgeMods() = %q, want %q", got, want)
	}
}

func TestLoadOrder_countUnknown(t *testing.T) {
	l := makeLoadOrder(t, install.CK3, map[string]string{traitsPath: "brave = { index = 1 }"},
		map[string]string{"common/decisions/a.txt": "rest = { gone = 1 lost = 2 }"})

	want := []UnknownCount{{UnknownCause: "unknown-key", Count: 2}}
	if got := l.countUnknown(); !slices.Equal(got, want) {
		t.Errorf("countUnknown() = %+v, want %+v", got, want)
	}
}

func TestReportFinding_makeID(t *testing.T) {
	made := ReportFinding{Finding: document.Finding{
		Check: "conflict", Sentence: []document.SentencePart{{Text: "Both define "}, {Text: "brave"}},
		Sites: []document.Site{{Path: "a.txt"}},
	}}

	if want, got := "conflict\x00Both define brave\x00a.txt", made.makeID(); got != want {
		t.Errorf("makeID() = %q, want %q", got, want)
	}
}

// listCounts returns each finding of a section as its check and its count.
func listCounts(section ReportSection) []string {
	var list []string
	for _, finding := range section.Findings {
		list = append(list, fmt.Sprintf("%s %d", finding.Check, finding.Count))
	}

	return list
}
