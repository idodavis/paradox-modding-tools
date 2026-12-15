package document

import (
	"slices"
	"testing"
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
