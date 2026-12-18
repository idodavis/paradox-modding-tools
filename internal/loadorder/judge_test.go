package loadorder

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/patch"
)

func TestLoadOrder_JudgeFile(t *testing.T) {
	vanilla := map[string]string{
		traitsPath: "brave = { opposites = { craven } icon = \"gfx/brave.dds\" }\n" +
			"craven = { opposites = { brave } icon = \"gfx/brave.dds\" }\n",
		"common/scripted_relations/a.txt": "rival = { opposites = { friend } }\nfriend = { opposites = { rival made_by_game } }\n",
		"gfx/brave.dds":                   "",
		"gfx/traits/brave.dds":            "",
		"gui/widgets.gui":                 "widget = { using = frame }\ntemplate frame { }\n",
		eventsPath:                        "namespace = feast\nfeast.1 = { title = trait_brave desc = trait_craven }",
		localizationPath:                  "l_english:\n trait_brave: \"Brave\"\n trait_craven: \"Craven\"\n",
	}

	tests := []struct {
		name         string
		relativePath string
		text         string
		other        map[string]string
		dependencies []string
		want         []string
	}{
		{
			name: "known", relativePath: "common/traits/a.txt",
			text:         "calm = { opposites = { brave calm cold } icon = \"gfx/brave.png\" }\ncold = { }",
			other:        map[string]string{"localization/english/a_l_english.yml": "l_english:\n trait_calm: \"Calm\"\n trait_cold: \"Cold\"\n"},
			dependencies: []string{lastMod},
		},
		{
			name: "unresolved", relativePath: "common/traits/a.txt", text: "brave = {\n\topposites = { gone }\n}",
			want: []string{"2 unresolved-reference: Nothing in traits is named gone."},
		},
		{
			name: "only_in_another_mod", relativePath: "common/traits/a.txt", text: "brave = { opposites = { calm } }",
			other: map[string]string{"common/traits/z.txt": "calm = { }"},
			want: []string{
				"1 unresolved-reference: Only The last mod has calm, and this mod does not depend on it.",
			},
		},
		{
			name: "missing_file", relativePath: "common/traits/a.txt", text: "brave = { icon = \"gfx/gone.dds\" }",
			want: []string{"1 unresolved-reference: Nothing in the files the game reads is named gfx/gone.dds."},
		},
		{
			name: "file_by_the_end_of_its_path", relativePath: "common/traits/a.txt",
			text: "brave = { icon = \"traits/brave\" }\ncraven = { icon = \"file:/gfx/traits/brave.dds\" }",
		},
		{
			name: "local_template", relativePath: "gui/a.gui", text: "local_template own { }\nwidget = { using = own }",
		},
		{
			name: "local_template_of_another_file", relativePath: "gui/a.gui", text: "widget = { using = own }",
			other: map[string]string{"gui/b.gui": "local_template own { }"},
			want:  []string{"1 unresolved-reference: Nothing in gui templates is named own."},
		},
		{
			name: "made_by_the_game", relativePath: "common/scripted_relations/a.txt",
			text: "rival = { opposites = { made_by_game } }",
		},
		{
			name: "renamed", relativePath: "common/traits/a.txt", text: "brave = { opposites = { bold } }",
			want: []string{"1 renamed-by-a-game-patch: The game renamed bold to brave in version 1.1."},
		},
		{
			name: "removed", relativePath: "common/traits/a.txt", text: "brave = { opposites = { shy } }",
			want: []string{"1 removed-by-a-game-patch: The game removed shy in version 1.1."},
		},
		{
			name: "parameters", relativePath: "common/scripted_effects/a.txt",
			text: "gift = { $AMOUNT$ = yes $TARGET|root$ = yes $AMOUNT|1$ = yes }\n" +
				"known = {\n\tgift = { AMOUNT = 5 }\n\tgift = { AMOUNT = 5 TARGET = scope:friend }\n}\n" +
				"unknown = {\n\tgift = yes\n\tgift = { AMOUNT = 5 SIZE = 2 }\n}",
			want: []string{
				"7 parameter-not-used-or-not-set: Unset parameter AMOUNT for gift.",
				"8 parameter-not-used-or-not-set: Unused parameter SIZE for gift.",
			},
		},
		{
			name: "parameters_of_the_files_own_effect", relativePath: "common/scripted_effects/a.txt",
			text: "scripted_effect gift = { $SIZE$ = yes }\n" +
				"feast = {\n\tgift = { SIZE = 2 }\n\tgift = { AMOUNT = 5 }\n}",
			other:        map[string]string{"common/scripted_effects/b.txt": "gift = { $AMOUNT$ = yes }"},
			dependencies: []string{lastMod},
			want: []string{
				"4 parameter-not-used-or-not-set: Unset parameter SIZE for gift.",
				"4 parameter-not-used-or-not-set: Unused parameter AMOUNT for gift.",
			},
		},
		{
			name: "missing_title", relativePath: "common/traits/a.txt", text: "brave = { }\ncalm = { }",
			want: []string{
				"2 missing-title-localization: The title trait_calm of calm has no text, in the workspace's language or in English.",
			},
		},
		{
			name: "missing_event_texts", relativePath: "events/a.txt",
			text: "namespace = a\na.1 = {\n\ttitle = a.1.t\n\tdesc = a.1.desc\n}",
			want: []string{
				"3 missing-title-localization: The title a.1.t of a.1 has no text, in the workspace's language or in English.",
				"4 unknown-localization-key: Nothing defines the localization key a.1.desc.",
			},
		},
		{
			name: "same_priority", relativePath: "events/a.txt", text: "namespace = a\na.1 = { }\na.1 = { }",
			want: []string{
				"2 conflicting-priority: a.1 is defined more than once with the same id_override_priority. " +
					"No source says which copy the game uses.",
			},
		},
		{
			name: "repeated_localization", relativePath: "localization/english/a_l_english.yml",
			text: "l_english:\n calm: \"Calm\"\n calm: \"$gone$\"\n",
			want: []string{
				"2 duplicate-localization-key: The localization key calm is written 2 times in English.",
				"3 unknown-localization-key: Nothing defines the localization key gone.",
			},
		},
		{
			name: "another_language", relativePath: "localization/french/a_l_french.yml", text: "l_french:\n calm: \"$gone$\"\n",
		},
		{
			name: "known_text_markup", relativePath: "localization/english/a_l_english.yml",
			text: "l_english:\n calm: \"#WEAK Calm#! @gold:2! [county|E] [counties|E] [Nbsp]\"\n",
			other: map[string]string{
				"common/game_concepts/a.txt": "county = { alias = { counties } }",
				"gui/formats.gui":            "textformatting = { format = { name = \"weak\" } }\ntexticon = { icon = gold }",
			},
			dependencies: []string{lastMod},
		},
		{
			name: "unknown_text_markup", relativePath: "localization/english/a_l_english.yml",
			text: "l_english:\n calm: \"#gone Calm#!\"\n cold: \"@gone!\"\n warm: \"[gone|E]\"\n",
			want: []string{
				"2 unknown-text-markup: This is not text markup the game reads: no file defines the format gone.",
				"3 unknown-text-markup: This is not text markup the game reads: no file defines the icon gone.",
				"4 unresolved-reference: Nothing in game concepts is named gone.",
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			l := makeLoadOrder(t, install.CK3, vanilla, map[string]string{test.relativePath: test.text}, test.other)
			l.InstallVersion, l.Mods[0].GameVersion = install.ParseVersion("1.1"), install.ParseVersion("1.0")
			l.Patches = patch.Patches{{
				Base: install.ParseVersion("1.0"), Version: install.ParseVersion("1.1"),
				KeyDifferences: map[string][]patch.KeyDifference{"traits": {
					{Key: "bold", Difference: patch.DifferenceRenamed, Replacement: "brave"},
					{Key: "shy", Difference: patch.DifferenceRemoved},
				}},
			}}

			l.Mods[0].Dependencies = test.dependencies
			if got := listFindings(l.JudgeFile(findFirst(t, l, test.relativePath).Path)); !slices.Equal(got, test.want) {
				t.Errorf("JudgeFile() of %s = %q, want %q", test.relativePath, got, test.want)
			}
		})
	}
}

func TestLoadOrder_JudgeFileUnsaved(t *testing.T) {
	const relativePath = "common/traits/a.txt"
	l := makeLoadOrder(t, install.CK3,
		map[string]string{traitsPath: "brave = { opposites = { craven } }\ncraven = { opposites = { brave } }"},
		map[string]string{relativePath: "calm = { opposites = { cold } }\ncold = { opposites = { calm } }"},
	)

	tests := []struct {
		text string
		want []string
	}{
		{text: "warm = { opposites = { warm } }"},
		{
			text: "warm = { opposites = { cold } }",
			want: []string{"1 unresolved-reference: Nothing in traits is named cold."},
		},
	}

	file := findFirst(t, l, relativePath)
	for _, test := range tests {
		typed := l.Refresh(nil, map[string]*document.Document{file.FoldedPath: walkText(l, file, test.text)})
		if got := listFindings(typed.JudgeFile(file.Path)); !slices.Equal(got, test.want) {
			t.Errorf("JudgeFile() of the text %q = %q, want %q", test.text, got, test.want)
		}
	}
}

func TestLoadOrder_JudgeFileEntryMode(t *testing.T) {
	const relativePath = "in_game/common/laws/b.txt"
	vanilla := map[string]string{"in_game/common/laws/a.txt": "harvest = { a = 1 }"}

	tests := []struct {
		text string
		want []string
	}{
		{text: "INJECT:harvest = { b = 1 }"},
		{text: "TRY_INJECT:sowing = { b = 1 }"},
		{
			text: "INJECT:sowing = { b = 1 }",
			want: []string{
				"1 entry-mode-with-nothing-to-change: INJECT needs a definition to change, and nothing defines sowing.",
			},
		},
	}

	for _, test := range tests {
		l := makeLoadOrder(t, install.EU5, vanilla, map[string]string{relativePath: test.text})
		if got := listFindings(l.JudgeFile(findFirst(t, l, relativePath).Path)); !slices.Equal(got, test.want) {
			t.Errorf("JudgeFile() of %q = %q, want %q", test.text, got, test.want)
		}
	}
}

func TestLoadOrder_JudgeFileReadFirst(t *testing.T) {
	const relativePath = "main_menu/setup/mod/b.txt"
	tests := []struct {
		text  string
		other string
		want  []string
	}{
		{text: "character_db = { son = { father = king } }", other: "main_menu/setup/mod/a.txt"},
		{
			text: "character_db = { son = { father = king } }", other: "main_menu/setup/mod/c.txt",
			want: []string{
				"1 reference-read-before-its-definition: The game reads king in main_menu/setup/mod/c.txt, " +
					"after this line, which needs it.",
			},
		},
	}

	for _, test := range tests {
		l := makeLoadOrder(t, install.EU5, map[string]string{"main_menu/setup/1337/a.txt": "character_db = { old = { } queen = { father = old } }"},
			map[string]string{relativePath: test.text, test.other: "character_db = { king = { } }"})
		if got := listFindings(l.JudgeFile(findFirst(t, l, relativePath).Path)); !slices.Equal(got, test.want) {
			t.Errorf("JudgeFile() beside %s = %q, want %q", test.other, got, test.want)
		}
	}
}

// findFirst returns the first mod's file at a relative path.
func findFirst(t *testing.T, l *LoadOrder, relativePath string) files.File {
	t.Helper()

	position, ok := l.Mounts.FindFile(filepath.Join(l.Mounts.Roots[1].Folder, relativePath))
	if !ok {
		t.Fatalf("find the mod's file %s: none", relativePath)
	}

	return l.Mounts.Files[position]
}

// walkText returns the document of a text typed in a file.
func walkText(l *LoadOrder, file files.File, text string) *document.Document {
	return document.Walk(l.Schema, file, files.Text{Text: text, Encoding: file.Format.DefaultEncoding()})
}

// listFindings returns each finding as its line, its check and its sentence.
func listFindings(findings []document.Finding) []string {
	var list []string
	for _, finding := range findings {
		line := finding.Sites[0].Range.StartLine
		list = append(list, fmt.Sprintf("%d %s: %s", line, finding.Check, document.JoinSentence(finding.Sentence)))
	}

	return list
}
