package schema

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestParseDefinitions(t *testing.T) {
	// a dump file's own title, and the line of dashes its first entry follows
	const title = "Documentation:\n\n--------------------\n\n"

	tests := []struct {
		name string
		text string
		want map[string]*Field
	}{
		{
			name: "example_of_its_own_fields",
			text: title + "add_opinion - Adds an opinion, add_opinion = { modifier = X days/months = Y }\n" +
				"Supported Scopes: character\n",
			want: map[string]*Field{"add_opinion": {
				Key:         "add_opinion",
				Description: "Adds an opinion, add_opinion = { modifier = X days/months = Y }",
				Scopes:      []string{"character"},
				Value:       ValueFields,
				Fields: map[string]*Field{
					"modifier": {Key: "modifier", Source: SourceDumps},
					"days":     {Key: "days", Source: SourceDumps},
					"months":   {Key: "months", Source: SourceDumps},
				},
				Source: SourceDumps,
			}},
		},
		{
			name: "example_of_script_after_one_of_a_filter",
			text: title + "any_vassal - Iterate through all vassals\n" +
				"any_vassal = { vassal_stance = parochial }\n" +
				"any_vassal = { <count=num/all> / <percent=fixed_point> <triggers> }\n" +
				"Supported Scopes: character\nSupported Targets: character\n",
			want: map[string]*Field{"any_vassal": {
				Key: "any_vassal",
				Description: "Iterate through all vassals\nany_vassal = { vassal_stance = parochial }\n" +
					"any_vassal = { <count=num/all> / <percent=fixed_point> <triggers> }",
				Scopes:       []string{"character"},
				OutputScopes: []string{"character"},
				Value:        ValueTriggers,
				Fields: map[string]*Field{
					"vassal_stance": {Key: "vassal_stance", Source: SourceDumps},
					"count":         {Key: "count", Source: SourceDumps},
					"percent":       {Key: "percent", Source: SourceDumps},
				},
				Source: SourceDumps,
			}},
		},
		{
			name: "event_target_that_takes_a_key",
			text: title + "title - Scope to a title\nRequires Data: yes\nInput Scopes: none\nOutput Scopes: landed_title\n",
			want: map[string]*Field{"title:": {
				Key:          "title:",
				Description:  "Scope to a title",
				OutputScopes: []string{"landed_title"},
				Value:        ValueKey,
				Source:       SourceDumps,
			}},
		},
		{
			name: "key_listed_twice",
			text: title + "add_gold - Adds gold\nSupported Scopes: province\n\n--------------------\n\n" +
				"add_gold - Adds gold to a character\nSupported Scopes: character\n",
			want: map[string]*Field{"add_gold": {
				Key:         "add_gold",
				Description: "Adds gold",
				Scopes:      []string{"character", "province"},
				Source:      SourceDumps,
			}},
		},
		{name: "wild_card", text: title + "scope - A saved scope\nWild Card: yes\nInput Scopes: none\n"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			database := &Database{}
			parseDefinitions(database, test.text)
			if diff := cmp.Diff(test.want, database.Definitions); diff != "" {
				t.Errorf("parseDefinitions(%q) gave the definitions (-want +got):\n%s", test.text, diff)
			}
		})
	}
}

func TestParseDataTypes(t *testing.T) {
	text := "Character.GetName\nDefinition type: Function\nReturn type: CString\n\n" +
		"-----------------------\n\n" +
		"GetPlayer\nDescription: The player's character\nDefinition type: Global promote\nReturn type: Character\n"

	database := &Database{}
	parseDataTypes(database, text)

	want := map[string]*Field{
		"Character": {
			Key: "Character",
			Fields: map[string]*Field{
				"GetName": {Key: "GetName", OutputScopes: []string{"CString"}, Source: SourceDumps},
			},
			Source: SourceDumps,
		},
		globalDataType: {
			Key: globalDataType,
			Fields: map[string]*Field{
				"GetPlayer": {
					Key:          "GetPlayer",
					Description:  "The player's character",
					OutputScopes: []string{"Character"},
					Source:       SourceDumps,
				},
			},
			Source: SourceDumps,
		},
	}
	if diff := cmp.Diff(want, database.Definitions); diff != "" {
		t.Errorf("parseDataTypes(%q) gave the data types (-want +got):\n%s", text, diff)
	}
}
