package schema

import (
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestReadDocFiles(t *testing.T) {
	folder := t.TempDir()
	writeFile(t, folder, "common/traits/_traits.info", `# A trait is something a character has.

brave = {
	# Who may have the trait.
	potential = { }

	# How brave the character is (int, required)
	level = 2

	group = <trait_group> # the group of traits it is in
	ruler_designer_cost = 20
	valid_sex = all/male/female
	days/months = 5
	opposite = <trait id>

	# scope:owner = the character who gains it
	on_gain = { }
}
`)

	gameSchema := &Schema{Databases: map[string]*Database{
		"traits":       {Key: "traits", Folder: "common/traits"},
		"trait_groups": {Key: "trait_groups", Folder: "common/trait_groups"},
	}}
	readDocFiles(gameSchema, listFiles(t, folder))

	want := &Database{
		Key:         "traits",
		Description: "A trait is something a character has.",
		Fields: map[string]*Field{
			"potential": {Key: "potential", Description: "Who may have the trait.", Source: SourceDocFile},
			"level": {
				Key:         "level",
				Description: "How brave the character is (int, required)",
				Value:       ValueNumber,
				Required:    true,
				Source:      SourceDocFile,
			},
			"group": {
				Key:         "group",
				Description: "the group of traits it is in",
				Value:       "trait_groups",
				Source:      SourceDocFile,
			},
			"ruler_designer_cost": {Key: "ruler_designer_cost", Value: ValueNumber, Source: SourceDocFile},
			"valid_sex": {
				Key:     "valid_sex",
				Choices: []string{"all", "male", "female"},
				Source:  SourceDocFile,
			},
			"days":     {Key: "days", Value: ValueNumber, Source: SourceDocFile},
			"months":   {Key: "months", Value: ValueNumber, Source: SourceDocFile},
			"opposite": {Key: "opposite", Value: "traits", Source: SourceDocFile},
			"on_gain": {
				Key:         "on_gain",
				Description: "scope:owner = the character who gains it",
				Source:      SourceDocFile,
			},
		},
		Source: SourceDocFile,
		Folder: "common/traits",
	}
	if diff := cmp.Diff(want, gameSchema.Databases["traits"]); diff != "" {
		t.Errorf("readDocFiles() of _traits.info gave the database traits (-want +got):\n%s", diff)
	}
}

func TestWalkFields(t *testing.T) {
	fields := map[string]*Field{
		"cost":  {Key: "cost", Fields: map[string]*Field{"value": {Key: "value"}, "add": {Key: "add"}, "if": {Key: "if"}}},
		"group": {Key: "group"},
		"level": {Key: "level"},
		"brave": {Key: "brave"},
	}

	var got []string
	walkFields(fields, func(field *Field) { got = append(got, field.Key) })

	want := []string{"brave", "cost", "add", "if", "value", "group", "level"}
	if !slices.Equal(got, want) {
		t.Errorf("walkFields() of four fields and three in one of them visited %q, want %q", got, want)
	}
}
