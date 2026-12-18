package mcp

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/services/workspace"
)

func TestService_changeTools(t *testing.T) {
	tests := []struct {
		name      string
		tool      string
		arguments map[string]any
		want      string
		wantPath  string
		wantText  string
	}{
		{
			name: "apply_edit",
			tool: "apply_edit",
			arguments: map[string]any{
				"path": "~/feasts/common/traits/feasts_traits.txt", "key": "brave", "text": "brave = {\n\topposites = { calm }\n}\n",
			},
			want: "Replace brave:\n~/feasts/common/traits/feasts_traits.txt, line 1\n- brave = { }\n+ brave = {\n" +
				"+ \topposites = { calm }\n+ }",
			wantPath: "~/feasts/common/traits/feasts_traits.txt",
			wantText: "brave = {\r\n\topposites = { calm }\r\n}\r\nproud = { opposites = { clam } }\r\n",
		},
		{
			name:      "apply_edit_with_no_text",
			tool:      "apply_edit",
			arguments: map[string]any{"path": "~/feasts/common/traits/feasts_traits.txt", "key": "brave"},
			want:      "Remove brave:\n~/feasts/common/traits/feasts_traits.txt, line 1\n- brave = { }",
			wantPath:  "~/feasts/common/traits/feasts_traits.txt",
			wantText:  "proud = { opposites = { clam } }\r\n",
		},
		{
			name: "apply_edit_of_a_localization",
			tool: "apply_edit",
			arguments: map[string]any{
				"path": "~/feasts/" + textsPath, "key": "trait_proud", "text": `trait_proud: "Haughty"`,
			},
			want: "Replace trait_proud:\n~/feasts/localization/english/feasts_l_english.yml, line 3\n" +
				"-  trait_proud: \"Proud\"\n+  trait_proud: \"Haughty\"",
			wantPath: "~/feasts/" + textsPath,
			wantText: "\xef\xbb\xbfl_english:\n trait_brave: \"Brave\"\n trait_proud: \"Haughty\"\n",
		},
		{
			name: "apply_edit_of_a_gui_template",
			tool: "apply_edit",
			arguments: map[string]any{
				"path": "~/feasts/gui/feasts.gui", "key": "feast_text", "text": "template feast_text { alpha = 1 }",
			},
			want: "Replace feast_text:\n~/feasts/gui/feasts.gui, line 1\n- template feast_text { alpha = 0.5 }\n" +
				"+ template feast_text { alpha = 1 }",
			wantPath: "~/feasts/gui/feasts.gui",
			wantText: "template feast_text { alpha = 1 }\n",
		},
		{
			name:      "apply_fix",
			tool:      "apply_fix",
			arguments: map[string]any{"path": "~/feasts/common/traits/feasts_traits.txt", "line": 2},
			want: "Change to calm:\n~/feasts/common/traits/feasts_traits.txt, line 2\n" +
				"- proud = { opposites = { clam } }\n+ proud = { opposites = { calm } }",
			wantPath: "~/feasts/common/traits/feasts_traits.txt",
			wantText: "brave = { }\r\nproud = { opposites = { calm } }\r\n",
		},
		{
			name:      "write_missing_texts",
			tool:      "write_missing_texts",
			arguments: map[string]any{"mod": modID, "language": "french"},
			want: "Add the missing French keys:\n~/feasts/localization/french/feasts_l_french.yml, line 1\n+ l_french:\n" +
				"+  trait_brave:0 \"Brave\"\n+  trait_proud:0 \"Proud\"",
			wantPath: "~/feasts/localization/french/feasts_l_french.yml",
			wantText: "\xef\xbb\xbfl_french:\n trait_brave:0 \"Brave\"\n trait_proud:0 \"Proud\"\n",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service, home := makeService(t, changedMod)
			writeFile(t, home, "ck3/game/localization/languages.yml", "l_english:\n l_english: \"English\"\nl_french:\n l_french: \"French\"\n")
			client := connect(t, service)

			offered, isError := callTool(t, client, home, test.tool, test.arguments)
			token := regexp.MustCompile(`[A-Z2-7]{26}`).FindString(offered)
			want := test.want + "\n\nNothing has changed yet. To make this change, call the tool again with the token " + token + "."
			if offered != want || isError {
				t.Errorf("%s(%v) = %q, an error: %t, want %q", test.tool, test.arguments, offered, isError, want)
			}

			made, isError := callTool(t, client, home, test.tool, map[string]any{"token": token})
			if want := "Changed " + test.wantPath; made != want || isError {
				t.Errorf("%s with the token = %q, an error: %t, want %q", test.tool, made, isError, want)
			}

			content, err := os.ReadFile(filepath.Join(home, strings.TrimPrefix(test.wantPath, "~")))
			if err != nil {
				t.Fatalf("read the file: %v", err)
			}
			if string(content) != test.wantText {
				t.Errorf("the file is %q, want %q", content, test.wantText)
			}

			if again, isError := callTool(t, client, home, test.tool, map[string]any{"token": token}); !isError {
				t.Errorf("%s with a token used before = %q, want an error", test.tool, again)
			}
		})
	}
}

func TestService_changeToolsRefused(t *testing.T) {
	service, home := makeService(t, changedMod)
	writeFile(t, home, "feasts/common/traits/twice.txt", "kind = { }\nkind = { }\n")

	unsavedPath := writeFile(t, home, "feasts/common/traits/unsaved.txt", "cold = { }\n")
	opened, err := service.workspace.OpenText(unsavedPath)
	if err != nil {
		t.Fatalf("OpenText() returned an error: %v", err)
	}
	typed := []workspace.TextEdit{{Range: jomini.ToLineRange(1), Text: "# typed\n"}}
	if _, err := service.workspace.EditText(unsavedPath, opened.Version, typed); err != nil {
		t.Fatalf("EditText() returned an error: %v", err)
	}

	client := connect(t, service)
	tests := []struct {
		name      string
		tool      string
		arguments map[string]any
		want      string
		wantErr   bool
	}{
		{
			name:      "apply_edit_of_the_game",
			tool:      "apply_edit",
			arguments: map[string]any{"path": "~/ck3/game/" + traitsPath, "key": "calm", "text": "calm = { }"},
			want:      "the game's own files are not changed",
			wantErr:   true,
		},
		{
			name:      "apply_edit_of_an_external_mod",
			tool:      "apply_edit",
			arguments: map[string]any{"path": "~/other/common/traits/01_traits.txt", "key": "shy"},
			want:      "Other is an external mod, which PMT does not change",
			wantErr:   true,
		},
		{
			name:      "apply_edit_of_unsaved_text",
			tool:      "apply_edit",
			arguments: map[string]any{"path": "~/feasts/common/traits/unsaved.txt", "key": "cold"},
			want: "~/feasts/common/traits/unsaved.txt has changes the user has not saved; ask them to save or discard them " +
				"first",
			wantErr: true,
		},
		{
			name:      "apply_edit_of_a_key_written_twice",
			tool:      "apply_edit",
			arguments: map[string]any{"path": "~/feasts/common/traits/twice.txt", "key": "kind"},
			want: "~/feasts/common/traits/twice.txt has 2 definitions with the key \"kind\", and this takes one; " +
				"list_definitions lists them",
			wantErr: true,
		},
		{
			name:      "apply_edit_with_no_path",
			tool:      "apply_edit",
			arguments: map[string]any{"key": "brave"},
			want: `"" is no absolute path; read_guide with the topic workspace lists the folders of the mods and the ` +
				"game",
			wantErr: true,
		},
		{
			name:      "apply_fix_with_no_line",
			tool:      "apply_fix",
			arguments: map[string]any{"path": "~/feasts/common/traits/feasts_traits.txt"},
			want: "line 2 (unresolved-reference): Nothing in traits is named clam. The fix: Change to calm. It is a guess at " +
				"what was meant.",
		},
		{
			name:      "apply_fix_of_a_line_with_none",
			tool:      "apply_fix",
			arguments: map[string]any{"path": "~/feasts/common/traits/feasts_traits.txt", "line": 1},
			want: "PMT has no fix for a problem on line 1 of ~/feasts/common/traits/feasts_traits.txt; without a line this " +
				"lists the fixes there are",
			wantErr: true,
		},
		{
			name:      "apply_fix_of_a_file_with_none",
			tool:      "apply_fix",
			arguments: map[string]any{"path": "~/feasts/gui/feasts.gui"},
			want:      "PMT has no fix for a problem of ~/feasts/gui/feasts.gui.",
		},
		{
			name:      "write_missing_texts_of_an_external_mod",
			tool:      "write_missing_texts",
			arguments: map[string]any{"mod": externalID, "language": "english"},
			want: "the user has no mod of their own with the id \"other\"; read_guide with the topic workspace lists the " +
				"mods",
			wantErr: true,
		},
		{
			name:      "write_missing_texts_in_no_language",
			tool:      "write_missing_texts",
			arguments: map[string]any{"mod": modID, "language": "klingon"},
			want:      `the game has no language "klingon"; it has [english]`,
			wantErr:   true,
		},
		{
			name:      "write_missing_texts_with_none_missing",
			tool:      "write_missing_texts",
			arguments: map[string]any{"mod": modID, "language": "english"},
			want:      "The mod lacks no key in the language english.",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, isError := callTool(t, client, home, test.tool, test.arguments)
			if got != test.want || isError != test.wantErr {
				t.Errorf("%s(%v) = %q, an error: %t, want %q, %t", test.tool, test.arguments, got, isError, test.want, test.wantErr)
			}
		})
	}
}

func TestService_makeEditOfAChangedFile(t *testing.T) {
	service, home := makeService(t, changedMod)
	client := connect(t, service)

	offered, _ := callTool(t, client, home, "apply_edit", map[string]any{
		"path": "~/feasts/common/traits/feasts_traits.txt", "key": "brave",
	})
	token := regexp.MustCompile(`[A-Z2-7]{26}`).FindString(offered)

	path := files.Join(home, "feasts/common/traits/feasts_traits.txt")
	if err := files.WriteContent(path, []byte("bold = { }\n")); err != nil {
		t.Fatalf("change the file: %v", err)
	}

	if made, isError := callTool(t, client, home, "apply_edit", map[string]any{"token": token}); !isError {
		t.Errorf("apply_edit with the token = %q, want an error, since the file is another", made)
	}
	if content, err := os.ReadFile(path); err != nil || string(content) != "bold = { }\n" {
		t.Errorf("the file is %q, %v, want it left as it was", content, err)
	}
}

// changedMod is the files of the mod the tools change.
var changedMod = map[string]string{
	"common/traits/feasts_traits.txt": "brave = { }\r\nproud = { opposites = { clam } }\r\n",
	textsPath:                         "\xef\xbb\xbfl_english:\n trait_brave: \"Brave\"\n trait_proud: \"Proud\"\n",
	"gui/feasts.gui":                  "template feast_text { alpha = 0.5 }\n",
}
