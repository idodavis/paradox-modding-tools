package document

import (
	"slices"
	"testing"

	"paradox-modding-tools/internal/schema"
)

func TestWalkDefinitions(t *testing.T) {
	gameSchema := buildSchema(t)
	tests := []struct {
		name         string
		relativePath string
		text         string
		want         []string
	}{
		{
			name:         "definition_of_the_folders_database",
			relativePath: traitsPath,
			text:         "bold = { level = 3 }\n",
			want:         []string{"defines traits bold"},
		},
		{
			name:         "entry_mode_before_the_key",
			relativePath: traitsPath,
			text:         "REPLACE:brave = { level = 3 }\n",
			want:         []string{"defines traits brave REPLACE"},
		},
		{
			name:         "definitions_in_a_block_that_only_holds_them",
			relativePath: "common/named_colors/mod.txt",
			text:         "colors = { ruby = { 1 0 0 } }\n",
			want:         []string{"defines named_colors ruby"},
		},
		{
			name:         "definition_in_the_block_of_another",
			relativePath: "common/laws/mod.txt",
			text:         "succession = {\n\tcustom_tags = { }\n\tINJECT:elective = { }\n}\n",
			want:         []string{"defines laws succession", "defines policy elective INJECT"},
		},
		{
			name:         "keyed_by_its_group",
			relativePath: "common/defines/mod.txt",
			text:         "NGame = { START_DATE = 5 }\n",
			want:         []string{"defines defines NGame|START_DATE"},
		},
		{
			name:         "file_that_is_one_definition",
			relativePath: "setup/templates/mod.txt",
			text:         "starting_technology_level = 0\n",
			want:         []string{"defines templates mod"},
		},
		{
			name:         "top_statements_that_define_nothing",
			relativePath: "setup/1337/mod.txt",
			text:         "current_age = 5\ncharacter_db = { bold_one = { } }\n",
			want:         []string{"defines character_db bold_one"},
		},
		{
			name:         "constant_and_namespace_define_nothing",
			relativePath: "events/mod.txt",
			text:         "@cost = 5\nnamespace = hunt\nhunt.1 = { }\n",
			want:         []string{"defines events hunt.1"},
		},
		{
			name:         "lead_names_another_database",
			relativePath: "events/mod.txt",
			text:         "namespace = hunt\nscripted_trigger hunt_guest = { is_adult = yes }\n",
			want:         []string{"defines scripted_triggers hunt_guest"},
		},
		{
			name:         "folder_of_no_database",
			relativePath: "common/unknown/mod.txt",
			text:         "bold = { level = 3 }\n",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := listOccurrences(walkText(gameSchema, test.relativePath, test.text))
			if !slices.Equal(got, test.want) {
				t.Errorf("Walk() of %s, %q gave the occurrences %q, want %q", test.relativePath, test.text, got, test.want)
			}
		})
	}
}

func TestFindWrongNamespace(t *testing.T) {
	gameSchema := buildSchema(t)
	tests := []struct {
		name string
		text string
		want []string
	}{
		{
			name: "namespace_the_file_does_not_declare",
			text: "namespace = hunt\nhunt.1 = { }\nfeast.2 = { }\n",
			want: []string{"wrong-namespace 3: The event feast.2 is not in a namespace this file declares above it: hunt."},
		},
		{
			name: "file_that_declares_none",
			text: "feast.2 = { }\n",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := listFindings(walkText(gameSchema, "events/mod.txt", test.text))
			if !slices.Equal(got, test.want) {
				t.Errorf("Walk() of events/mod.txt, %q found %q, want %q", test.text, got, test.want)
			}
		})
	}
}

func TestDefineFile(t *testing.T) {
	gameSchema := buildSchema(t)
	gameSchema.Databases["event_window_widgets"] = &schema.Database{
		Key: "event_window_widgets", Folder: "gui/event_window_widgets", KeyedBy: schema.KeyedByFile,
	}

	tests := []struct {
		relativePath string
		want         []string
	}{
		{relativePath: "gui/event_window_widgets/feast.gui", want: []string{"defines event_window_widgets feast"}},
		{relativePath: "gui/mod.gui"},
	}

	for _, test := range tests {
		const text = "widget = { size = { 10 10 } }\n"
		got := listOccurrences(walkText(gameSchema, test.relativePath, text))
		if !slices.Equal(got, test.want) {
			t.Errorf("Walk() of %s, %q gave the occurrences %q, want %q", test.relativePath, text, got, test.want)
		}
	}
}

func TestWalkWidget(t *testing.T) {
	gameSchema := buildSchema(t)
	text := "types Mod {\n\ttype big_button = button {\n\t\ttext = \"[GetPlayer.Bogus]\"\n\t}\n}\ntemplate red {\n\tcolor = red\n}\n"
	walked := walkText(gameSchema, "gui/mod.gui", text)

	want := []string{"defines gui_types big_button", "defines gui_templates red"}
	if got := listOccurrences(walked); !slices.Equal(got, want) {
		t.Errorf("Walk() of gui/mod.gui, %q gave the occurrences %q, want %q", text, got, want)
	}

	wantFindings := []string{"unknown-data-function 3: Character has no data function Bogus."}
	if got := listFindings(walked); !slices.Equal(got, wantFindings) {
		t.Errorf("Walk() of gui/mod.gui, %q found %q, want %q", text, got, wantFindings)
	}
}
