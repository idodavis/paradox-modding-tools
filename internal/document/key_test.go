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
			name: "key_the_dumps_do_not_give_an_effect",
			text: "bold = {\n\tlevel = 3\n\ton_gain = {\n\t\tadd_trait_xp = { trait = brave bogus = 1 }\n\t}\n}\n",
			want: []string{"unknown-key 4: bogus is not a key that add_trait_xp takes."},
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
			name: "block_a_chain_is_compared_with",
			text: "bold = {\n\tlevel = 3\n\tpotential = { liege.gold > { value = wage } }\n}\n",
			want: []string{"defines traits bold", "refers script_values wage"},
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
