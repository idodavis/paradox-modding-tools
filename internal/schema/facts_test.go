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
	got.merge(&Field{Value: ValueEffects, Fields: map[string]*Field{"fallback": {Value: ValueEffects}}})

	want := &Field{
		Key:         "switch",
		Description: "Switch on a trigger",
		Scopes:      []string{"character"},
		Value:       ValueEffects,
		Fields: map[string]*Field{
			"trigger":  {Key: "trigger", Source: SourceDumps},
			"fallback": {Key: "fallback", Value: ValueEffects, Source: SourcePMT},
		},
		Source: SourcePMT,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("merge() of a fact's value and field into a field of the dumps (-want +got):\n%s", diff)
	}
}

func TestListStaleFacts(t *testing.T) {
	gameSchema := &Schema{Databases: map[string]*Database{
		"common/buildings": {Key: "common/buildings"},
		Effects: {Key: Effects, Definitions: map[string]*Field{
			"switch": {Key: "switch", Description: "Switch on a trigger", Value: ValueEffects, Source: SourcePMT},
			"gone":   {Key: "gone", Value: ValueFields, Source: SourcePMT},
		}},
	}}
	stated := &Schema{Databases: map[string]*Database{
		"common/buildings": nil,
		Effects:            {Definitions: map[string]*Field{"switch": {Value: ValueEffects}, "gone": {Value: ValueFields}}},
	}}

	got := listStaleFacts(gameSchema, stated, func(*Field) bool { return false })

	want := []string{
		"common/buildings: no file of the game is in this folder",
		"effects definition gone: the game no longer names it",
	}
	if !slices.Equal(got, want) {
		t.Errorf("listStaleFacts() of a folder with no file, an effect the dumps list and one they do not = %q, want %q",
			got, want)
	}
}
