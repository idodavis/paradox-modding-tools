package mcp

import (
	"strings"
	"testing"
)

func TestService_definitionTools(t *testing.T) {
	service, home := makeService(t, map[string]string{
		"common/traits/feasts_traits.txt": "brave = {\n\topposites = { calm }\n}\ncalm = { }\nbold = { opposites = { lustful } }\n",
		"events/feasts_events.txt":        "namespace = feasts\nscripted_trigger is_guest = { }\nfeasts.1 = { }\n",
		textsPath:                         "\xef\xbb\xbfl_english:\n trait_brave: \"Brave\"\n trait_brave_desc: \"Fears nothing.\"\n",
	})

	client := connect(t, service)
	tests := []struct {
		name      string
		tool      string
		arguments map[string]any
		want      string
		wantErr   bool
	}{
		{
			name:      "lookup_definition_at_a_place",
			tool:      "lookup_definition",
			arguments: map[string]any{"path": "~/feasts/common/traits/feasts_traits.txt", "line": 2, "column": 16},
			want: "calm, of the database traits, which the player reads as \"Calm\"\nIts description: Rests.\nThe game reads the files of common/traits in the order of their names and " +
				"uses the copy it reads last. common/traits/feasts_traits.txt comes after common/traits/00_traits.txt.\n" +
				"- ~/feasts/common/traits/feasts_traits.txt:4:1, of Feasts. The game uses this copy.\n" +
				"- ~/ck3/game/common/traits/00_traits.txt:2:1, of the game. The game uses another copy.",
		},
		{
			name:      "lookup_definition_by_key",
			tool:      "lookup_definition",
			arguments: map[string]any{"database": "traits", "key": "brave"},
			want: "brave, of the database traits, which the player reads as \"Brave\"\nIts description: Fears nothing.\n" +
				"- ~/feasts/common/traits/feasts_traits.txt:1:1, of Feasts",
		},
		{
			name:      "lookup_definition_of_an_effect",
			tool:      "lookup_definition",
			arguments: map[string]any{"database": "effects", "key": "add_gold"},
			want: "add_gold, of the database effects\nThe game says of it: Adds gold\nIt works in the scopes " +
				"character",
		},
		{
			name:      "lookup_definition_of_a_localization",
			tool:      "lookup_definition",
			arguments: map[string]any{"path": "~/feasts/" + textsPath, "line": 3, "column": 3},
			want: "trait_brave_desc, of the database localization, which the player reads as \"Fears nothing.\"\n" +
				"- ~/feasts/localization/english/feasts_l_english.yml:3:2, of Feasts, in english",
		},
		{
			name:      "lookup_definition_of_no_key",
			tool:      "lookup_definition",
			arguments: map[string]any{"path": "~/feasts/common/traits/feasts_traits.txt", "line": 3, "column": 1},
			want: "no key of a definition is at line 3, column 1 of ~/feasts/common/traits/feasts_traits.txt; read_file " +
				"gives its lines",
			wantErr: true,
		},
		{
			name:      "lookup_definition_that_is_missing",
			tool:      "lookup_definition",
			arguments: map[string]any{"database": "traits", "key": "gone"},
			want:      "neither the mods nor the game define gone in traits; find_definitions finds the keys there are",
			wantErr:   true,
		},
		{
			name:      "lookup_definition_in_an_unknown_database",
			tool:      "lookup_definition",
			arguments: map[string]any{"database": "trait", "key": "brave"},
			want:      `the game has no database "trait"; read_guide with the topic workspace lists them`,
			wantErr:   true,
		},
		{
			name:      "lookup_definition_with_no_key",
			tool:      "lookup_definition",
			arguments: map[string]any{"database": "traits"},
			want:      "give a path with a line and a column, or a database and a key",
			wantErr:   true,
		},
		{
			name:      "list_references",
			tool:      "list_references",
			arguments: map[string]any{"database": "traits", "key": "calm"},
			want:      "~/feasts/common/traits/feasts_traits.txt:2:16, in traits brave",
		},
		{
			name:      "list_references_with_the_mods_first",
			tool:      "list_references",
			arguments: map[string]any{"database": "traits", "key": "lustful"},
			want: "~/feasts/common/traits/feasts_traits.txt:5:24, in traits bold\n" +
				"~/ck3/game/common/traits/00_traits.txt:2:24, in traits calm",
		},
		{
			name:      "list_references_to_an_unused_key",
			tool:      "list_references",
			arguments: map[string]any{"database": "traits", "key": "shy"},
			want:      "Nothing in the mods or the game refers to shy.",
		},
		{
			name:      "list_references_to_a_missing_key",
			tool:      "list_references",
			arguments: map[string]any{"database": "traits", "key": "gone"},
			want:      "neither the mods nor the game define gone in traits; find_definitions finds the keys there are",
			wantErr:   true,
		},
		{
			name:      "list_definitions",
			tool:      "list_definitions",
			arguments: map[string]any{"path": "~/feasts/events/feasts_events.txt"},
			want:      "line 2: scripted_triggers is_guest\nline 3: events feasts.1",
		},
		{
			name:      "list_definitions_of_a_file_with_none",
			tool:      "list_definitions",
			arguments: map[string]any{"path": "~/feasts/descriptor.mod"},
			want:      "~/feasts/descriptor.mod defines nothing the game keeps by a key.",
		},
		{
			name:      "find_definitions",
			tool:      "find_definitions",
			arguments: map[string]any{"query": "brav"},
			want:      "traits brave, \"Brave\": ~/feasts/common/traits/feasts_traits.txt:1:1",
		},
		{
			name:      "find_definitions_in_one_database_with_a_limit",
			tool:      "find_definitions",
			arguments: map[string]any{"query": "l", "database": "traits", "limit": 1},
			want: "traits lustful, \"Lustful\": ~/ck3/game/common/traits/00_traits.txt:1:1\nThese are 1 of 3. Give a higher " +
				"limit to see more.",
		},
		{
			name:      "find_definitions_with_none",
			tool:      "find_definitions",
			arguments: map[string]any{"query": "zzzz"},
			want:      `no definition of the mods or the game has a key that fits "zzzz"; try fewer letters of it`,
			wantErr:   true,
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

func TestService_listChecks(t *testing.T) {
	service, _ := makeService(t, nil)

	got, err := service.listChecks(checksRequest{})
	if err != nil {
		t.Fatalf("listChecks() returned an error: %v", err)
	}

	open, err := service.workspace.VerifyOpen()
	if err != nil {
		t.Fatalf("VerifyOpen() returned an error: %v", err)
	}
	if count, want := len(strings.Split(got, "\n")), len(open.LoadOrder.Schema.Checks); count != want {
		t.Errorf("listChecks() has %d lines, want one for each of the %d checks", count, want)
	}
}
