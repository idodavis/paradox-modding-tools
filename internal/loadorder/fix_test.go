package loadorder

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/jomini"
)

func TestLoadOrder_FindFix(t *testing.T) {
	const modPath, groupsPath = "common/traits/a.txt", "common/groups/a.txt"
	vanilla := map[string]string{
		traitsPath:                    "brave = { opposites = { craven } }\ncraven = { opposites = { brave } }\n",
		"common/groups/_groups.info":  "martial = {\n\t# How many traits the group has (int, required)\n\tsize = 2\n}\n",
		"common/groups/00_groups.txt": "martial = { size = 1 }\n",
		localizationPath:              "l_english:\n trait_brave: \"Brave\"\n trait_craven: \"Craven\"\n",
	}

	// NAME stands for the mod's folder, which the test alone names. A | is where the caret goes.
	tests := []struct {
		name         string
		check        string
		relativePath string
		text         string
		written      string // the text of the mod's English file, "" for none
		wantLabel    string
		wantIsGuess  bool
		want         string
	}{
		{
			name: "nearest_key", check: "unresolved-reference", relativePath: modPath,
			text:      "brave = { opposites = { cravne } }\ncraven = { opposites = { brave cravne } }\n",
			wantLabel: "Change to craven", wantIsGuess: true,
			want: "brave = { opposites = { craven| } }\ncraven = { opposites = { brave craven } }\n",
		},
		{
			name: "no_key_near", check: "unresolved-reference", relativePath: modPath,
			text: "brave = { opposites = { something_else } }\n",
		},
		{
			name: "missing_key", check: "missing-key", relativePath: groupsPath, text: "learning = {\n\tcolor = red\n}\n",
			wantLabel: "Add size", want: "learning = {\n\tcolor = red\n\tsize = |\n}\n",
		},
		{
			name: "missing_key_on_one_line", check: "missing-key", relativePath: groupsPath, text: "learning = { }\n",
			wantLabel: "Add size", want: "learning = { size = | }\n",
		},
		{
			name: "missing_texts", check: "missing-title-localization", relativePath: modPath,
			text: "calm = { }\ncold = { }\n", written: "l_english:\n warm: \"Warm\"",
			wantLabel: "Add 2 missing keys to NAME_l_english.yml",
			want:      "l_english:\n warm: \"Warm\"\n trait_calm:0 \"|\"\n trait_cold:0 \"\"\n",
		},
		{
			name: "missing_text_in_a_new_file", check: "missing-title-localization", relativePath: modPath,
			text: "calm = { }\n", wantLabel: "Add trait_calm to NAME_l_english.yml, a new file",
			want: "l_english:\n trait_calm:0 \"|\"\n",
		},
		{name: "check_with_no_fix", check: "unexpected-brace", relativePath: modPath, text: "brave = { } }\n"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			l := makeLoadOrder(t, install.CK3, vanilla, map[string]string{test.relativePath: test.text})
			folder := l.Mounts.Roots[1].Folder
			name := filepath.Base(folder)
			if test.written != "" {
				writeFile(t, folder, "localization/english/"+name+"_l_english.yml", test.written)
			}

			fix, ok := l.FindFix(findFinding(t, l, findFirst(t, l, test.relativePath), test.check))
			wantLabel := strings.ReplaceAll(test.wantLabel, "NAME", name)
			if ok != (test.want != "") || fix.Label != wantLabel || fix.IsGuess != test.wantIsGuess {
				t.Fatalf("FindFix() = %+v, %t, want %q, a guess = %t", fix, ok, wantLabel, test.wantIsGuess)
			}
			if got := applyFix(t, l, fix); got != test.want {
				t.Errorf("FindFix() writes %q, want %q", got, test.want)
			}
		})
	}
}

func TestLoadOrder_FindFixEntryMode(t *testing.T) {
	const relativePath = "in_game/events/mod.txt"
	l := makeLoadOrder(t, install.EU5,
		map[string]string{"in_game/events/feast.txt": "namespace = feast\nfeast.1 = { }\n"},
		map[string]string{relativePath: "namespace = feast\nREPLACE:feast.1 = { }\n"},
	)

	file := findFirst(t, l, relativePath)
	finding := findFinding(t, l, file, "misplaced-entry-mode")
	fix, ok := l.FindFix(finding)
	if !ok || fix.Label != "Delete the mode" {
		t.Fatalf("FindFix() = %+v, %t, want the mode deleted", fix, ok)
	}

	const fixed = "namespace = feast\nfeast.1 = { }\n"
	if got := strings.Replace(applyFix(t, l, fix), "|", "", 1); got != fixed {
		t.Errorf("FindFix() writes %q, want %q", got, fixed)
	}

	l.Mods[0].IsExternal = true
	if fix, ok := l.FindFix(finding); ok {
		t.Errorf("FindFix() in an external mod = %+v, want none", fix)
	}

	l.Mods[0].IsExternal = false
	typed := l.Refresh(nil, map[string]*document.Document{file.FoldedPath: walkText(l, file, fixed)})
	if fix, ok := typed.FindFix(finding); ok {
		t.Errorf("FindFix() of a finding that is gone = %+v, want none", fix)
	}
}

func TestLoadOrder_FindFixGameVersion(t *testing.T) {
	const text = "name=\"My mod\"\nsupported_version=\"1.0.*\"\n"
	tests := []struct {
		installVersion string
		isExternal     bool
		want           string
	}{
		{installVersion: "1.2.3", want: "name=\"My mod\"\nsupported_version=\"1.2.*\"\n"},
		{installVersion: "a_build"},
		{installVersion: "1.2.3", isExternal: true},
	}

	for _, test := range tests {
		l := makeLoadOrder(t, install.CK3, nil, map[string]string{"descriptor.mod": text})
		path := files.Join(l.Mounts.Roots[1].Folder, "descriptor.mod")
		l.Mods[0].DescriptorPath, l.Mods[0].IsExternal = path, test.isExternal
		l.InstallVersion = install.ParseVersion(test.installVersion)

		sites := []document.Site{{Path: path, Range: jomini.ToLineRange(1)}}
		fix, _ := l.FindFix(document.Finding{Check: "made-for-another-game-version", Sites: sites})
		if got := strings.Replace(applyFix(t, l, fix), "|", "", 1); got != test.want {
			t.Errorf("FindFix() on version %s, external = %t, writes %q, want %q", test.installVersion, test.isExternal, got, test.want)
		}
	}
}

func TestLoadOrder_FindFixElsewhere(t *testing.T) {
	const relativePath = "common/traits/a.txt"
	l := makeLoadOrder(t, install.CK3,
		map[string]string{traitsPath: "brave = { opposites = { craven } }\ncraven = { opposites = { brave } }\n"},
		map[string]string{relativePath: "brave = { opposites = { cravens } }\n"},
		map[string]string{"common/traits/z.txt": "cravens = { }\n"},
	)

	finding := findFinding(t, l, findFirst(t, l, relativePath), "unresolved-reference")
	if fix, ok := l.FindFix(finding); ok {
		t.Errorf("FindFix() of a key another mod has = %+v, want none", fix)
	}
}

func TestLoadOrder_BuildMissingTexts(t *testing.T) {
	const before = "l_french:\n calm: \"Calme\"\n"
	l := makeLoadOrder(t, install.CK3, nil, map[string]string{
		"localization/english/a_l_english.yml": "l_english:\n calm:1 \"Calm\"\n cold: \"Cold\"\n",
		"localization/english/b_l_english.yml": "l_english:\n warm: \"$calm$ #bold er#!\"\n",
		"localization/french/a_l_french.yml":   before,
		"localization/german/b_l_german.yml":   "l_german:\n warm: \"Warm\"\n",
	})

	edit, err := l.BuildMissingTexts(firstMod, "french")
	if err != nil {
		t.Fatalf("BuildMissingTexts() in French returned an error: %v", err)
	}

	folder := files.Join(l.Mounts.Roots[1].Folder, "localization/french")
	end := jomini.Span{Start: len(before), End: len(before)}
	text := files.NewText("localization/french/b_l_french.yml", "l_french:\n warm:0 \"$calm$ #bold er#!\"\n")
	want := FileEdit{Label: "Add the missing French keys", Parts: []EditPart{
		{Work: WorkEdit, Path: files.Join(folder, "a_l_french.yml"), Edits: jomini.Edits{
			Hash: jomini.HashText(before), Edits: []jomini.Edit{{Span: end, Text: " cold:0 \"Cold\"\n"}},
		}},
		{Work: WorkCreate, Path: files.Join(folder, "b_l_french.yml"), Text: &text},
	}}
	if diff := cmp.Diff(want, edit); diff != "" {
		t.Errorf("BuildMissingTexts() in French mismatch (-want +got):\n%s", diff)
	}

	if edit, err := l.BuildMissingTexts(firstMod, "english"); err != nil || len(edit.Parts) > 0 {
		t.Errorf("BuildMissingTexts() in English = %+v, %v, want nothing to write", edit, err)
	}
	if edit, err := l.BuildMissingTexts(files.OriginVanilla, "french"); err == nil {
		t.Errorf("BuildMissingTexts() of the game = %+v, want an error", edit)
	}
}

// findFinding returns the first finding a check made in a file, with the sites of every other that
// says the same, as a report has it.
func findFinding(t *testing.T, l *LoadOrder, file files.File, check string) document.Finding {
	t.Helper()

	findings := slices.DeleteFunc(l.JudgeFile(file.Path), func(finding document.Finding) bool { return finding.Check != check })
	if len(findings) == 0 {
		t.Fatalf("find what %s finds in %s: nothing", check, file.RelativePath)
	}

	return findings[0]
}

// applyFix returns the text of the file that a fix changes, after it, with | where the caret goes,
// and "" for the empty fix.
func applyFix(t *testing.T, l *LoadOrder, fix Fix) string {
	t.Helper()

	if len(fix.Parts) == 0 {
		return ""
	}

	var applied string
	if editPart := fix.Parts[0]; editPart.Text != nil {
		applied = editPart.Text.Text
	} else {
		text, err := l.ReadText(editPart.Path)
		if err != nil {
			t.Fatalf("read the text to fix: %v", err)
		}

		if applied, err = editPart.Edits.Apply(text.Text); err != nil {
			t.Fatalf("apply the fix: %v", err)
		}
	}

	caret := jomini.ToSpan(applied, jomini.NewLines(applied), fix.Caret.Range).Start

	return applied[:caret] + "|" + applied[caret:]
}
