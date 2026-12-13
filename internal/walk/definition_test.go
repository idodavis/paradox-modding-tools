package walk

import (
	"slices"
	"testing"

	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/schema"
)

func TestWalker_findDefinition(t *testing.T) {
	gameSchema := makeWalkSchema()
	tests := []struct {
		name         string
		relativePath string
		text         string
		want         []string
	}{
		{name: "constant", relativePath: "common/traits/traits.txt", text: "@size = 1", want: []string{"constant:@size"}},
		{name: "top_block", relativePath: "common/traits/traits.txt", text: "brave = { }", want: []string{"traits:brave"}},
		{
			name:         "event_of_a_namespace_above_it",
			relativePath: "events/test.txt",
			text:         "test.1 = { }\nnamespace = test\ntest.2 = { }",
			want:         []string{"events:test.2"},
		},
		{
			name:         "inline_definition",
			relativePath: "events/test.txt",
			text:         "scripted_effect inline_effect = { }",
			want:         []string{"scripted_effects:inline_effect"},
		},
		{
			name:         "nested_definition",
			relativePath: "common/defines/00_defines.txt",
			text:         "NGame = { START_YEAR = 867 }",
			want:         []string{"defines:NGame", "defines.define:NGame|START_YEAR"},
		},
		{
			name:         "gui_type_and_window",
			relativePath: "gui/window.gui",
			text:         "types buttons { type my_button = button { } }\nwindow = { name = \"main\" }",
			want:         []string{"gui.type:my_button", "gui.widget:main"},
		},
		{
			name:         "asset",
			relativePath: "gfx/models/horse.asset",
			text:         "entity = { name = \"horse_entity\" }",
			want:         []string{"asset.entity:horse_entity"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			contexts, _ := Walk(gameSchema, jomini.Parse(test.text), makeWalkFile(test.relativePath), nil, nil)
			var got []string
			for _, context := range contexts {
				if context.Defines {
					got = append(got, Reference{Database: context.Copy.Database, Key: context.Copy.Key}.ToID())
				}
			}

			if !slices.Equal(got, test.want) {
				t.Errorf("Walk(%q) defines %q, want %q", test.text, got, test.want)
			}
		})
	}
}

func TestFindTextKey(t *testing.T) {
	tree := jomini.Parse("e = {\n" +
		"\ttitle = e.t\n" +
		"\tdesc = { triggered_desc = { trigger = { } desc = e.d } }\n" +
		"\topt = \"A sentence.\"\n" +
		"}")
	tests := []struct {
		key  string
		want string
		ok   bool
	}{
		{key: schema.TitleKey, want: "e.t", ok: true},
		{key: schema.DescriptionKey, want: "e.d", ok: true},
		{key: "opt"},
		{key: "missing"},
	}

	for _, test := range tests {
		statement, ok := FindTextKey(tree, 1, test.key)
		got := ""
		if ok {
			got = tree.Unquoted(tree.Statements[statement].Value)
		}

		if got != test.want || ok != test.ok {
			t.Errorf("FindTextKey(%q) = %q, %v, want %q, %v", test.key, got, ok, test.want, test.ok)
		}
	}
}
