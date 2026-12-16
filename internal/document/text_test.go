package document

import (
	"slices"
	"testing"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/schema"
)

func TestWalkLocalizations(t *testing.T) {
	gameSchema := buildSchema(t)
	tests := []struct {
		text string
		want []string
	}{
		{text: "Bold as $brave$, says [GetPlayer.GetName]", want: []string{"refers localization brave"}},
		{text: "#WEAK;italic Bold#! @gold:2!", want: []string{
			"refers textformatting WEAK", "refers textformatting italic", "refers texticon gold",
		}},
		{text: "A [culture|E] of [Concept('faith', '$brave$')]", want: []string{
			"refers game_concepts culture", "refers localization brave", "refers game_concepts faith",
		}},
	}

	for _, test := range tests {
		walked := walkText(gameSchema, localizationPath, "l_english:\n bold: \""+test.text+"\"\n")
		want := append([]string{"localizes localization bold"}, test.want...)
		if got := listOccurrences(walked); !slices.Equal(got, want) {
			t.Errorf("Walk() of a localization, %q gave the occurrences %q, want %q", test.text, got, want)
		}

		if got := listFindings(walked); len(got) != 0 {
			t.Errorf("Walk() of a localization, %q found %q, want nothing", test.text, got)
		}
	}
}

func TestWalkSegmentOptional(t *testing.T) {
	gameSchema := buildSchema(t)
	gameSchema.Databases["game_concepts"].KeyPrefix = "concept_"
	tests := []struct {
		text string
		want bool
	}{
		{text: "[culture|E]"},
		{text: "[culture|Ul]", want: true},
		{text: "[culture]", want: true},
		{text: "[concept_culture]"},
	}

	for _, test := range tests {
		occurrences := walkText(gameSchema, localizationPath, "l_english:\n bold: \""+test.text+"\"\n").Occurrences
		if len(occurrences) != 2 || occurrences[1].Optional != test.want {
			t.Errorf("Walk() of a localization, %q gave the occurrences %+v, want the second with Optional = %t",
				test.text, occurrences, test.want)
		}
	}
}

func TestWalkLocalizationsFindings(t *testing.T) {
	gameSchema := buildSchema(t)
	tests := []struct {
		name         string
		relativePath string
		text         files.Text
		want         []string
	}{
		{
			name:         "no_byte_order_mark",
			relativePath: localizationPath,
			text:         files.Text{Text: "l_english:\n bold: \"Bold\"\n", Encoding: files.EncodingUTF8},
			want:         []string{"missing-byte-order-mark 1: The game reads a localization file only with a UTF-8 byte order mark."},
		},
		{
			name:         "folder_the_game_does_not_read",
			relativePath: "localisation/english/mod_l_english.yml",
			text:         files.Text{Text: "l_english:\n bold: \"Bold\"\n", Encoding: files.EncodingUTF8BOM},
			want:         []string{"wrong-localization-folder 1: The game reads the folder localization, not localisation."},
		},
		{
			name:         "header_of_another_language",
			relativePath: localizationPath,
			text:         files.Text{Text: "l_french:\n bold: \"Bold\"\n", Encoding: files.EncodingUTF8BOM},
			want:         []string{"header-of-another-language 1: The file is named for english, but its header says french."},
		},
		{
			name:         "line_above_the_header",
			relativePath: localizationPath,
			text:         files.Text{Text: " bold: \"Bold\"\nl_english:\n", Encoding: files.EncodingUTF8BOM},
			want:         []string{"line-above-header 1: This line is above the localization header, so the game does not read it."},
		},
		{
			name:         "line_that_is_no_key_and_text",
			relativePath: localizationPath,
			text:         files.Text{Text: "l_english:\n what is this\n", Encoding: files.EncodingUTF8BOM},
			want:         []string{"malformed-line 2: The game cannot read this line as a localization key and its text."},
		},
		{
			name:         "string_never_closed",
			relativePath: localizationPath,
			text:         files.Text{Text: "l_english:\n bold: \"Bold\n", Encoding: files.EncodingUTF8BOM},
			want:         []string{"unclosed-string 2: This string is opened and never closed."},
		},
		{
			name:         "data_call_never_closed",
			relativePath: localizationPath,
			text:         files.Text{Text: "l_english:\n bold: \"Bold [GetPlayer\"\n", Encoding: files.EncodingUTF8BOM},
			want: []string{
				"unknown-text-markup 2: This is not text markup the game reads: the [ of a data call has no ] after it on its line.",
			},
		},
		{
			name:         "data_function_its_data_type_lacks",
			relativePath: localizationPath,
			text:         files.Text{Text: "l_english:\n bold: \"Bold [GetPlayer.Bogus]\"\n", Encoding: files.EncodingUTF8BOM},
			want:         []string{"unknown-data-function 2: Character has no data function Bogus."},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := listFindings(Walk(gameSchema, toFile(test.relativePath), test.text))
			if !slices.Equal(got, test.want) {
				t.Errorf("Walk() of %s, %q found %q, want %q", test.relativePath, test.text.Text, got, test.want)
			}
		})
	}
}

func TestHashText(t *testing.T) {
	gameSchema := buildSchema(t)
	const before, after = "l_english:\n bold: \"Bold\"\n", "l_english:\n bold:1 \"Bolder\"\n"

	hash := walkText(gameSchema, localizationPath, before).Occurrences[0].Hash
	otherHash := walkText(gameSchema, localizationPath, after).Occurrences[0].Hash
	if hash == 0 || hash == otherHash {
		t.Errorf("Walk() of %q and of %q gave the hashes %d and %d, want two that differ and are not 0",
			before, after, hash, otherHash)
	}
}

func TestWalkTableRows(t *testing.T) {
	gameSchema := buildSchema(t)
	gameSchema.Databases["province"] = &schema.Database{Key: "province", File: "map_data/definition.csv"}

	tests := []struct {
		relativePath string
		want         []string
	}{
		{relativePath: "map_data/definition.csv", want: []string{"defines province 1", "defines province 2"}},
		{relativePath: "map_data/adjacencies.csv"},
	}

	for _, test := range tests {
		const text = "#id;red;green;blue\n1;0;0;1\n2;0;0;2\n"
		got := listOccurrences(walkText(gameSchema, test.relativePath, text))
		if !slices.Equal(got, test.want) {
			t.Errorf("Walk() of %s, %q gave the occurrences %q, want %q", test.relativePath, text, got, test.want)
		}
	}
}
