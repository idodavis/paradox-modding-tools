package document

import (
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"paradox-modding-tools/internal/schema"
)

func TestWalkValue(t *testing.T) {
	gameSchema := buildSchema(t)
	text := "bold = {\n\tlevel = wage\n\tgroup = martial\n\tdesc = brave_desc\n\tpotential = { gold > wage }\n}\n" +
		"calm = {\n\tlevel = 2\n\tgroup = none\n}\n"

	want := []string{
		"defines traits bold",
		"refers script_values wage",
		"refers groups martial",
		"refers localization brave_desc",
		"refers script_values wage",
		"defines traits calm",
	}
	if got := listOccurrences(walkText(gameSchema, traitsPath, text)); !slices.Equal(got, want) {
		t.Errorf("Walk() of common/traits/mod.txt, %q gave the occurrences %q, want %q", text, got, want)
	}
}

func TestWalkValueOwn(t *testing.T) {
	text := "bold = {\n\tlevel = 2\n\tdesc = feast.1.desc\n\ticon = \"gfx/bold.dds\"\n\ttexture = bold_picture\n" +
		"\tinside = { group = martial }\n}\n"
	gameSchema := buildSchema(t)
	gameSchema.Databases["traits"].Fields["icon"] = &schema.Field{Key: "icon"}
	gameSchema.Databases["traits"].Fields["texture"] = &schema.Field{Key: "texture"}
	gameSchema.Databases["traits"].Fields["inside"] = &schema.Field{
		Key: "inside", Value: schema.ValueFields, Fields: map[string]*schema.Field{"group": {Key: "group", Value: "groups"}},
	}

	var got []Occurrence
	for _, occurrence := range walkText(gameSchema, traitsPath, text).Occurrences {
		occurrence.Site, occurrence.Hash = Site{}, 0
		got = append(got, occurrence)
	}

	want := []Occurrence{
		{Database: "traits", Key: "bold", Role: RoleDefines, Holder: noHolder},
		{Database: schema.ValueLocalization, Key: "feast.1.desc", Role: RoleRefers, Position: 1, Field: "desc", Own: true},
		{Database: schema.ValueFile, Key: "gfx/bold.dds", Role: RoleRefers, Position: 2, Field: "icon", Own: true},
		{Database: schema.ValueFile, Key: "bold_picture", Role: RoleRefers, Position: 3, Field: "texture", Own: true},
		{Database: "groups", Key: "martial", Role: RoleRefers, Position: 4, Field: "group"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Walk() of common/traits/mod.txt, %q gave the occurrences (-want +got):\n%s", text, diff)
	}
}

func TestFindWrongValue(t *testing.T) {
	gameSchema := buildSchema(t)
	tests := []struct {
		name string
		text string
		want []string
	}{
		{
			name: "word_that_is_not_yes_or_no",
			text: "bold = {\n\tlevel = 3\n\ton_gain = {\n\t\tif = {\n\t\t\tlimit = { is_adult = maybe }\n\t\t}\n\t}\n}\n",
			want: []string{"wrong-value 5: is_adult takes yes or no, not maybe."},
		},
		{
			name: "yes_in_capitals",
			text: "bold = {\n\tlevel = 3\n\ton_gain = {\n\t\tif = {\n\t\t\tlimit = { is_adult = YES }\n\t\t}\n\t}\n}\n",
		},
		{
			name: "block_that_was_counted",
			text: "bold = {\n\tlevel = 3\n\tpotential = { is_adult = maybe }\n}\n",
		},
		{
			name: "date_no_calendar_has",
			text: "bold = {\n\tlevel = 3\n\t1066.13.1 = { }\n}\n",
			want: []string{"wrong-value 3: bold takes a date of the calendar, not 1066.13.1."},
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
