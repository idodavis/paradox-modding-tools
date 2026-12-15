package document

import (
	"slices"
	"testing"
)

func TestFollowChain(t *testing.T) {
	gameSchema := buildSchema(t)
	text := `bold = {
	level = 3
	on_gain = {
		save_scope_as = owner_now
		capital_province = {
			root = { add_gold = 1 }
			prev = { add_gold = 1 }
			scope:owner_now = { add_gold = 1 }
			scope:other = { add_gold = 1 }
			scope:third = { }
			liege.capital_province = { }
		}
		every_in_list = { add_gold = 1 }
	}
}
`

	want := []string{
		"1 traits - -",
		"2 level - -",
		"3 on_gain character -",
		"4 save_scope_as character -",
		"5 capital_province province -",
		"6 root character -",
		"6 add_gold character -",
		"7 prev character -",
		"7 add_gold character -",
		"8 scope: character -",
		"8 add_gold character -",
		"9 scope: character -",
		"9 add_gold character -",
		"10 scope: - saved-elsewhere",
		"11 capital_province province -",
		"13 every_in_list - several-targets",
		"13 add_gold - several-targets",
	}
	if got := listRecords(walkText(gameSchema, traitsPath, text).Records); !slices.Equal(got, want) {
		t.Errorf("Walk() of common/traits/mod.txt, %q gave the records %q, want %q", text, got, want)
	}
}

func TestAddChainReferences(t *testing.T) {
	gameSchema := buildSchema(t)
	tests := []struct {
		text string
		want []string
	}{
		{
			text: "calm = { on_gain = { group_leader:martial = { add_gold = 1 } } }\n",
			want: []string{"defines traits calm", "refers groups martial"},
		},
		{
			text: "meek = { on_gain = { group_leader:root = { add_gold = 1 } } }\n",
			want: []string{"defines traits meek"},
		},
	}

	for _, test := range tests {
		got := listOccurrences(walkText(gameSchema, traitsPath, test.text))
		if !slices.Equal(got, test.want) {
			t.Errorf("Walk() of common/traits/mod.txt, %q gave the occurrences %q, want %q", test.text, got, test.want)
		}
	}
}

func TestLookupSavedScope(t *testing.T) {
	gameSchema := buildSchema(t)
	text := `bold = {
	level = 3
	on_gain = {
		capital_province = { save_temporary_scope_as = home }
		scope:home = { }
	}
	potential = {
		scope:home = { }
	}
}
`

	want := []string{
		"1 traits - -",
		"2 level - -",
		"3 on_gain character -",
		"4 capital_province province -",
		"4 save_temporary_scope_as province -",
		"5 scope: province -",
		"7 potential character -",
		"8 scope: - saved-elsewhere",
	}
	if got := listRecords(walkText(gameSchema, traitsPath, text).Records); !slices.Equal(got, want) {
		t.Errorf("Walk() of common/traits/mod.txt, %q gave the records %q, want %q", text, got, want)
	}
}

func TestFindWrongScope(t *testing.T) {
	gameSchema := buildSchema(t)
	tests := []struct {
		name string
		text string
		want []string
	}{
		{
			name: "trigger_in_a_scope_the_dumps_lead_to",
			text: "bold = {\n\tlevel = 3\n\ton_gain = {\n\t\tif = {\n\t\t\tlimit = { liege = { is_capital = yes } }\n\t\t}\n\t}\n}\n",
			want: []string{"wrong-scope 5: is_capital runs in province, not in character."},
		},
		{
			name: "event_target_in_a_scope_the_dumps_lead_to",
			text: "bold = {\n\tlevel = 3\n\ton_gain = {\n\t\tif = {\n\t\t\tlimit = { liege = { capital_province = { liege = { } } } }\n\t\t}\n\t}\n}\n",
			want: []string{"wrong-scope 5: liege runs in character, not in province."},
		},
		{
			name: "trigger_in_a_scope_that_was_counted",
			text: "bold = {\n\tlevel = 3\n\ton_gain = {\n\t\tif = {\n\t\t\tlimit = { is_capital = yes }\n\t\t}\n\t}\n}\n",
		},
		{
			name: "own_key_of_a_list_that_a_trigger_of_another_scope_has_too",
			text: "bold = {\n\tlevel = 3\n\ton_gain = {\n\t\tif = {\n\t\t\tlimit = { any_trait_in_category = { category = fame } }\n\t\t}\n\t}\n}\n",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := listFindings(walkText(gameSchema, traitsPath, test.text))
			if !slices.Equal(got, test.want) {
				t.Errorf("Walk() of common/traits/mod.txt, %q found %q, want %q", test.text, got, test.want)
			}
		})
	}
}
