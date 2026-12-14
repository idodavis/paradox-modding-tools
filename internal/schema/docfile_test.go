package schema

import (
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
}
`)

	gameSchema := &Schema{Databases: map[string]*Database{
		"common/traits":       {Key: "common/traits", Folder: "common/traits"},
		"common/trait_groups": {Key: "common/trait_groups", Folder: "common/trait_groups"},
	}}
	readDocFiles(gameSchema, listFiles(t, folder))

	want := &Database{
		Key:         "common/traits",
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
				Value:       "common/trait_groups",
				Source:      SourceDocFile,
			},
			"ruler_designer_cost": {Key: "ruler_designer_cost", Value: ValueNumber, Source: SourceDocFile},
			"valid_sex": {
				Key:     "valid_sex",
				Choices: []string{"all", "male", "female"},
				Source:  SourceDocFile,
			},
		},
		Source: SourceDocFile,
		Folder: "common/traits",
	}
	if diff := cmp.Diff(want, gameSchema.Databases["common/traits"]); diff != "" {
		t.Errorf("readDocFiles() of _traits.info gave the database common/traits (-want +got):\n%s", diff)
	}
}
