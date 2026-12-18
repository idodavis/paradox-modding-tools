package document

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/schema"
)

// The files of a mod that the tests of the package walk.
const (
	traitsPath       = "common/traits/mod.txt"
	localizationPath = "localization/english/mod_l_english.yml"
	guiPath          = "gui/mod.gui"
)

func TestWalk(t *testing.T) {
	gameSchema := buildSchema(t)
	tests := []struct {
		name         string
		relativePath string
		text         string
		want         []string
	}{
		{
			name:         "block_never_closed",
			relativePath: traitsPath,
			text:         "brave = {\n\tlevel = 2\n",
			want:         []string{"unclosed-block 1: This block is opened and never closed."},
		},
		{
			name:         "brace_with_no_block",
			relativePath: traitsPath,
			text:         "brave = { level = 2 }\n}\n",
			want:         []string{"unexpected-brace 2: This closing brace has no block to close."},
		},
		{
			name:         "string_never_closed",
			relativePath: traitsPath,
			text:         "brave = { level = 2 }\nname = \"brave\n",
			want:         []string{"unclosed-string 2: This string is opened and never closed."},
		},
		{
			name:         "operator_with_no_value",
			relativePath: traitsPath,
			text:         "brave = {\n\tlevel =\n}\n",
			want:         []string{"missing-value 2: This key has an operator and no value."},
		},
		{
			name:         "format_that_is_not_walked",
			relativePath: "gfx/interface/icons/traits/brave.dds",
			text:         "brave = {",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := listFindings(walkText(gameSchema, test.relativePath, test.text))
			if !slices.Equal(got, test.want) {
				t.Errorf("Walk() of %s, %q found %q, want %q", test.relativePath, test.text, got, test.want)
			}
		})
	}
}

func TestDocument_CountUnknown(t *testing.T) {
	text := "bold = {\n\tlevel = 2\n\tunheard = 1\n\tunheard = { other = 1 }\n}\n"

	want := map[string]int{causeUnknownKey: 3}
	if got := walkText(buildSchema(t), traitsPath, text).CountUnknown(); !maps.Equal(got, want) {
		t.Errorf("CountUnknown() of common/traits/mod.txt, %q = %v, want %v", text, got, want)
	}
}

func TestDocument_FindOccurrence(t *testing.T) {
	const text = "bold = {\n\tlevel = 2\n}\nshy = { level = 1 }\n"
	walked := walkText(buildSchema(t), traitsPath, text)

	tests := []struct {
		line, column int
		want         string
		wantOK       bool
	}{
		{line: 1, column: 1, want: "bold", wantOK: true},
		{line: 1, column: 5, want: "bold", wantOK: true},
		{line: 1, column: 6},
		{line: 3, column: 1},
		{line: 4, column: 2, want: "shy", wantOK: true},
		{line: 40, column: 1},
	}

	for _, test := range tests {
		got, ok := walked.FindOccurrence(test.line, test.column)
		if got.Key != test.want || ok != test.wantOK {
			t.Errorf("FindOccurrence(%d, %d) of %q = %q, %t, want %q, %t",
				test.line, test.column, text, got.Key, ok, test.want, test.wantOK)
		}
	}
}

func TestFillSentence(t *testing.T) {
	got := FillSentence("{code} runs in {}, not in {code}.", "is_adult", "character")
	want := []SentencePart{
		{Text: "is_adult", Style: "code"}, {Text: " runs in "}, {Text: "character"}, {Text: ", not in "},
		{Style: "code"}, {Text: "."},
	}
	if !slices.Equal(got, want) {
		t.Errorf("FillSentence() with two facts for three places = %+v, want %+v", got, want)
	}
}

// buildSchema returns the schema of a small game: a few effects, triggers and event targets in its
// dumps, and files of traits, events, scripted triggers and effects, and localization. It is built
// as Europa Universalis V, whose rows say where the definitions of its last five folders are
// written.
func buildSchema(t *testing.T) *schema.Schema {
	t.Helper()

	const title = "Documentation:\n\n--------------------\n\n"
	const dashes = "\n--------------------\n\n"
	dumps := map[string][]byte{
		"effects.log": []byte(title +
			"add_gold - Adds gold\nSupported Scopes: character\n" + dashes +
			"if - Runs its effects where its limit holds\nif = { limit = { <triggers> } <effects> }\nSupported Scopes: none\n" + dashes +
			"else - Runs where the if before it did not\nelse = { <effects> }\nSupported Scopes: none\n" + dashes +
			"every_vassal - Iterate through all vassals\nevery_vassal = { limit = { <triggers> } <effects> }\n" +
			"Supported Scopes: character\nSupported Targets: character\n" + dashes +
			"every_in_list - Iterate through all items in list\nevery_in_list = { limit = { <triggers> } <effects> }\n" +
			"Supported Scopes: none\n" + dashes +
			"random - Runs its effects by chance\nrandom = { chance = 20 modifier = { <triggers> } <effects> }\n" +
			"Supported Scopes: none\n" + dashes +
			"add_trait_xp -Adds experience of a trait, add_trait_xp = { trait = X value = Y }\nSupported Scopes: character\n"),
		"triggers.log": []byte(title +
			"is_adult - Is the character an adult\nTraits: yes/no\nSupported Scopes: character\n" + dashes +
			"is_capital - Is the province a capital\nTraits: yes/no\nSupported Scopes: province\n" + dashes +
			"gold - The character's gold\nTraits: <, <=, =, !=, >, >=\nSupported Scopes: character\n" + dashes +
			"category - The category of the artifact\nSupported Scopes: artifact\n" + dashes +
			"any_trait_in_category - Iterate through the traits of a category\n" +
			"any_trait_in_category = { category = fame <triggers> }\n" +
			"Supported Scopes: none\nSupported Targets: trait\n"),
		"event_targets.log": []byte(title +
			"liege - The character's liege\nInput Scopes: character\nOutput Scopes: character\n" + dashes +
			"capital_province - The character's capital\nInput Scopes: character\nOutput Scopes: province\n" + dashes +
			"group_leader - The leader of a group\nRequires Data: yes\nInput Scopes: none\nOutput Scopes: character\n"),
		"event_scopes.log": []byte("character:\n  triggers and effects\nprovince:\n  triggers and effects\n"),
		"data_types_script.txt": []byte("Character.GetName\nDefinition type: Function\nReturn type: CString\n\n" +
			"-----------------------\n\n" +
			"GetPlayer\nDescription: The player's character\nDefinition type: Global promote\nReturn type: Character\n"),
	}

	folder := t.TempDir()
	vanilla := map[string]string{
		"common/traits/_traits.info": "brave = {\n\t# How brave the character is (int, required)\n\tlevel = 2\n}\n",
		"common/groups/_groups.info": "martial = {\n\t# How many traits the group has (int)\n\tsize = 2\n}\n",
		"common/traits/00_traits.txt": "brave = {\n\tlevel = 2\n\tgroup = martial\n\tdesc = brave_desc\n" +
			"\tpotential = { is_adult = yes }\n\ton_gain = { add_gold = 5 }\n\tmixed = { is_adult = yes add_gold = 1 }\n" +
			"\topposites = { craven }\n}\n" +
			"craven = {\n\tlevel = 1\n\tgroup = martial\n\tdesc = craven_desc\n" +
			"\tpotential = { is_adult = no }\n\ton_gain = { add_gold = 1 }\n\topposites = { brave }\n}\n",
		"common/groups/00_groups.txt":              "martial = { }\n",
		"common/scripted_triggers/00_triggers.txt": "is_grown = { is_adult = yes }\n",
		"common/scripted_effects/00_effects.txt":   "pay = { add_gold = 1 }\n",
		"common/script_values/00_values.txt":       "wage = { value = 2 add = 1 }\n",
		"events/feast.txt": "namespace = feast\n" +
			"feast.1 = { immediate = { add_gold = 1 group_leader:martial = { add_gold = 1 } } }\n",
		"common/named_colors/00_colors.txt": "colors = { red = { 1 0 0 } }\n",
		"common/laws/00_laws.txt":           "marriage = {\n\tcustom_tags = { }\n\tmonogamy = { }\n}\n",
		"common/defines/00_defines.txt":     "NGame = { END_DATE = 9 }\n",
		"setup/templates/tribe.txt":         "starting_technology_level = 0\n",
		"setup/1337/05_characters.txt":      "character_db = { old_one = { } }\n",
		"gui/00_base.gui":                   "types Base {\n\ttype widget = widget {\n\t\tsize = { 10 10 }\n\t}\n\ttype button = button { }\n}\n",
		"localization/english/traits_l_english.yml": "l_english:\n brave: \"Brave\"\n craven: \"Craven\"\n" +
			" brave_desc: \"Fears nothing\"\n craven_desc: \"Fears much\"\n",
	}
	for relativePath, text := range vanilla {
		filePath := filepath.Join(folder, filepath.FromSlash(relativePath))
		if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
			t.Fatalf("write %s: %v", relativePath, err)
		}

		if err := os.WriteFile(filePath, []byte(text), 0o644); err != nil {
			t.Fatalf("write %s: %v", relativePath, err)
		}
	}

	list, err := files.Walk(files.Root{Folder: folder, Origin: files.OriginVanilla})
	if err != nil {
		t.Fatalf("list the files of %s: %v", folder, err)
	}

	game, _ := install.LookupGame(install.EU5)
	gameSchema, err := schema.Build(game, "1.0", dumps, list, t.TempDir())
	if err != nil {
		t.Fatalf("build the schema: %v", err)
	}

	return gameSchema
}

// walkText returns the document of a mod's file with the given text, saved with a byte order mark.
func walkText(gameSchema *schema.Schema, relativePath, text string) *Document {
	return Walk(gameSchema, toFile(relativePath), files.Text{Text: text, Encoding: files.EncodingUTF8BOM})
}

// toFile returns the file of a mod at a path from the mod's folder.
func toFile(relativePath string) files.File {
	file, _ := files.ToFile(files.Root{Folder: "mod"}, filepath.Join("mod", filepath.FromSlash(relativePath)))

	return file
}

// listFindings returns each finding of a document as its check, its line and its sentence.
func listFindings(walked *Document) []string {
	var findings []string
	for _, finding := range walked.Findings {
		var sentence strings.Builder
		for _, sentencePart := range finding.Sentence {
			sentence.WriteString(sentencePart.Text)
		}

		findings = append(findings, fmt.Sprintf("%s %d: %s", finding.Check, finding.Sites[0].Range.StartLine, sentence.String()))
	}

	return findings
}

// listOccurrences returns each occurrence of a document as its role, its database and its key,
// and its entry mode where it has one.
func listOccurrences(walked *Document) []string {
	var occurrences []string
	for _, occurrence := range walked.Occurrences {
		written := []string{occurrence.Role, occurrence.Database, occurrence.Key, occurrence.EntryMode}
		occurrences = append(occurrences, strings.TrimSpace(strings.Join(written, " ")))
	}

	return occurrences
}

// listRecords returns each record of a list and of the records below it as its line, its field's
// key, its scope and its cause, with a dash where it has none.
func listRecords(records []Record) []string {
	var list []string
	for _, record := range records {
		key := "-"
		if record.Field != nil {
			key = record.Field.Key
		}

		scope, cause := cmp.Or(record.Scope, "-"), cmp.Or(record.UnknownCause, "-")
		list = append(list, fmt.Sprintf("%d %s %s %s", record.Site.Range.StartLine, key, scope, cause))
		list = append(list, listRecords(record.Records)...)
	}

	return list
}
