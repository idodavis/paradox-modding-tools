package document

import (
	"slices"
	"testing"
)

func TestLookupKey(t *testing.T) {
	gameSchema := buildSchema(t)
	text := `bold = {
	level = 3
	potential = {
		is_adult = yes
		is_grown = yes
		liege = { is_adult = yes }
	}
	on_gain = {
		every_vassal = { add_gold = 1 }
		pay = yes
	}
	mixed = { is_adult = yes }
	other = { deep = 1 }
}
`

	want := []string{
		"1 traits - -",
		"2 level - -",
		"3 potential character -",
		"4 is_adult character -",
		"5 - character -",
		"6 liege character -",
		"6 is_adult character -",
		"8 on_gain character -",
		"9 every_vassal character -",
		"9 add_gold character -",
		"10 - character -",
		"12 mixed - unknown-block",
		"12 - - unknown-key",
		"13 - - unknown-key",
		"13 - - unknown-key",
	}
	if got := listRecords(walkText(gameSchema, traitsPath, text).Records); !slices.Equal(got, want) {
		t.Errorf("Walk() of common/traits/mod.txt, %q gave the records %q, want %q", text, got, want)
	}
}

func TestLookupScript(t *testing.T) {
	gameSchema := buildSchema(t)
	text := `bold = {
	level = 3
	potential = {
		IS_ADULT = yes
		any_trait_in_category = {
			category = fame
			count >= 2
		}
	}
	on_gain = {
		random = {
			chance = 20
			add = 5
		}
		add = 5
	}
}
`

	want := []string{
		"1 traits - -",
		"2 level - -",
		"3 potential character -",
		"4 is_adult character -",
		"5 any_trait_in_category trait -",
		"6 category trait -",
		"7 count trait -",
		"10 on_gain character -",
		"11 random character -",
		"12 chance character -",
		"13 add character -",
		"15 - character -",
	}
	if got := listRecords(walkText(gameSchema, traitsPath, text).Records); !slices.Equal(got, want) {
		t.Errorf("Walk() of common/traits/mod.txt, %q gave the records %q, want %q", text, got, want)
	}
}

func TestLookupKeyFindings(t *testing.T) {
	gameSchema := buildSchema(t)
	tests := []struct {
		name string
		text string
		want []string
	}{
		{
			name: "else_after_a_limit",
			text: "bold = {\n\tlevel = 3\n\ton_gain = {\n\t\tif = {\n\t\t\tlimit = { is_adult = yes }\n\t\t\telse = { add_gold = 1 }\n\t\t}\n\t}\n}\n",
			want: []string{"else-without-if 6: else must come right after if or else_if."},
		},
		{
			name: "else_after_an_if",
			text: "bold = {\n\tlevel = 3\n\ton_gain = {\n\t\tif = {\n\t\t\tif = { add_gold = 2 }\n\t\t\telse = { add_gold = 1 }\n\t\t}\n\t}\n}\n",
		},
		{
			name: "key_an_example_of_the_dumps_leaves_out",
			text: "bold = {\n\tlevel = 3\n\ton_gain = {\n\t\tadd_trait_xp = { trait = brave bogus = 1 }\n\t}\n}\n",
		},
		{
			name: "key_a_doc_file_says_must_be_written",
			text: "bold = {\n\tgroup = martial\n}\n",
			want: []string{"missing-key 1: traits does not write level, which it must."},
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

func TestFindUnknownKey(t *testing.T) {
	text := "learned = {\n\tsize = 1\n\tbogus = 1\n}\n"
	want := []string{"unknown-key 3: bogus is not a key that groups takes."}
	if got := listFindings(walkText(buildSchema(t), "common/groups/mod.txt", text)); !slices.Equal(got, want) {
		t.Errorf("Walk() of common/groups/mod.txt, %q found %q, want %q", text, got, want)
	}
}

func TestFindKeyDatabase(t *testing.T) {
	gameSchema := buildSchema(t)
	tests := []struct {
		name string
		text string
		want []string
	}{
		{
			name: "list_of_definitions",
			text: "bold = {\n\tlevel = 3\n\topposites = { craven none }\n}\n",
			want: []string{"defines traits bold", "refers traits craven"},
		},
		{
			name: "keys_that_definitions_make",
			text: "bold = {\n\tlevel = 3\n\tpotential = { is_grown = yes wage > 1 }\n\ton_gain = { pay = yes }\n}\n",
			want: []string{"defines traits bold", "refers triggers is_grown", "refers script_values wage", "refers effects pay"},
		},
		{
			name: "block_of_a_list_a_mod_makes",
			text: "bold = {\n\tlevel = 3\n\ton_gain = { every_rival = { limit = { is_grown = yes } pay = yes } }\n}\n",
			want: []string{"defines traits bold", "refers effects every_rival", "refers triggers is_grown", "refers effects pay"},
		},
		{
			name: "parameters_of_a_scripted_effect",
			text: "bold = {\n\tlevel = 3\n\ton_gain = { pay = { AMOUNT = wage } }\n}\n",
			want: []string{"defines traits bold", "refers effects pay"},
		},
		{
			name: "block_a_chain_is_compared_with",
			text: "bold = {\n\tlevel = 3\n\tpotential = { liege.gold > { value = wage } }\n}\n",
			want: []string{"defines traits bold", "refers script_values wage"},
		},
		{
			name: "scripted_modifier_in_a_block_that_works_a_number_out",
			text: "bold = {\n\tlevel = { value = 2 likely = yes }\n}\n",
			want: []string{"defines traits bold", "refers effects likely"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := listOccurrences(walkText(gameSchema, traitsPath, test.text))
			if !slices.Equal(got, test.want) {
				t.Errorf("Walk() of common/traits/mod.txt, %q gave the occurrences %q, want %q", test.text, got, test.want)
			}
		})
	}
}

func TestAddReferenceOptional(t *testing.T) {
	gameSchema := buildSchema(t)
	tests := []struct {
		text string
		want bool
	}{
		{text: "bold = { level = 3 on_gain = { group_leader:gone = { add_gold = 1 } } }"},
		{text: "bold = { level = 3 on_gain = { group_leader:gone ?= { add_gold = 1 } } }", want: true},
		{text: "bold = { level = 3 potential = { exists = group_leader:gone } }", want: true},
		{text: "bold = { level = 3 on_gain = { gone = yes } }"},
		{text: "bold = { level = 3 on_gain = { $EFFECT$ = { gone = yes } } }", want: true},
		{text: "bold = { level = 3 on_gain = { ordered_rival = { gone = yes } } }", want: true},
		{text: "bold = { level = { value = 2 gone = yes } }", want: true},
	}

	for _, test := range tests {
		occurrences := walkText(gameSchema, traitsPath, test.text).Occurrences
		position := slices.IndexFunc(occurrences, func(occurrence Occurrence) bool { return occurrence.Key == "gone" })
		if position < 0 || occurrences[position].Optional != test.want {
			t.Errorf("Walk() of common/traits/mod.txt, %q gave the occurrences %+v, want gone with Optional = %t", test.text, occurrences, test.want)
		}
	}
}
