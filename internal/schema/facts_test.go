package schema

import (
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"paradox-modding-tools/internal/install"
)

func TestDecodeFacts(t *testing.T) {
	tests := []install.ID{install.CK3, install.Vic3, install.EU5}

	for _, test := range tests {
		if _, err := decodeFacts(test); err != nil {
			t.Errorf("decodeFacts(%q) returned an error: %v", test, err)
		}
	}
}

func TestField_merge(t *testing.T) {
	got := &Field{
		Key:         "switch",
		Description: "Switch on a trigger",
		Scopes:      []string{"character"},
		Value:       ValueFields,
		Fields:      map[string]*Field{"trigger": {Key: "trigger", Source: SourceDumps}},
		Source:      SourceDumps,
	}
	got.merge(&Field{Value: ValueEffects, Keys: "traits", Fields: map[string]*Field{"fallback": {Value: ValueEffects}}})

	want := &Field{
		Key:         "switch",
		Description: "Switch on a trigger",
		Scopes:      []string{"character"},
		Value:       ValueEffects,
		Fields: map[string]*Field{
			"trigger":  {Key: "trigger", Source: SourceDumps},
			"fallback": {Key: "fallback", Value: ValueEffects, Source: SourcePMT},
		},
		Keys:   "traits",
		Source: SourcePMT,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("merge() of a fact's value, keys and field into a field of the dumps (-want +got):\n%s", diff)
	}
}

func TestListStaleFacts(t *testing.T) {
	gameSchema := &Schema{Databases: map[string]*Database{
		"buildings": {Key: "buildings", Folder: "common/buildings"},
		Effects: {Key: Effects, Definitions: map[string]*Field{
			"switch": {Key: "switch", Description: "Switch on a trigger", Value: ValueEffects, Source: SourcePMT},
			"gone":   {Key: "gone", Value: ValueFields, Source: SourcePMT},
			"add":    {Key: "add", Arguments: []string{"Arg0"}, Source: SourcePMT},
		}},
		"events":        {Key: "events", Folder: "events"},
		"landed_titles": {Key: "landed_titles", Folder: "common/landed_titles"},
		"animations":    {Key: "animations", Fields: map[string]*Field{CaseKey: {Key: CaseKey, Source: SourcePMT}}},
		"policy":        {Key: "policy", Folder: "common/laws"},
		"province":      {Key: "province", File: "map_data/definition.csv"},
		"titles":        {Key: "titles", Folder: "history/titles"},
		"trait_groups":  {Key: "trait_groups", Folder: "common/traits"},
	}}
	stated := &Schema{
		Databases: map[string]*Database{
			"buildings": {Folder: "common/buildings"},
			Effects: {Definitions: map[string]*Field{
				"switch": {Value: ValueEffects}, "gone": {Value: ValueFields}, "add": {Value: "traits"},
			}},
			"animations":   {Fields: map[string]*Field{CaseKey: {}}},
			"events":       {Folder: "events", PriorityField: "id_override_priority", ScopeField: "scope"},
			"policy":       {Folder: "common/laws", NestedIn: []string{"*"}},
			"province":     {File: "map_data/definition.csv"},
			"titles":       {Folder: "history/titles", SetsUp: "landed_titles"},
			"trait_groups": {Folder: "common/traits", KeyedBy: "group", TakenAs: "traits"},
		},
		Leads: map[string]Lead{"type": {Database: "gui_types"}},
	}
	read := &vanilla{
		definitions: map[string]map[string]bool{
			"landed_titles": {"k_spain": true},
			"titles":        {"k_france": true},
			"trait_groups":  {"education": true},
		},
		paths: map[string]bool{"events": true, "common/laws": true, "history/titles": true, "common/traits": true},
	}

	got := listStaleFacts(gameSchema, stated, read, func(*Field) bool { return false })

	want := []string{
		"buildings: no file of the game is in its folder, common/buildings",
		"effects definition gone: the game no longer names it",
		"events: no source names its priority field, id_override_priority",
		"events: no definition writes its scope field, scope",
		"policy: no file defines where its row says its definitions are written",
		"province: the game has no file map_data/definition.csv",
		"titles: it sets up no definition of landed_titles",
		"trait_groups: its row names no database, traits",
		"lead type: it names no database, gui_types",
	}
	if !slices.Equal(got, want) {
		t.Errorf("listStaleFacts() of a row of each sort that no longer holds, and an effect the dumps list = %q, want %q",
			got, want)
	}
}
