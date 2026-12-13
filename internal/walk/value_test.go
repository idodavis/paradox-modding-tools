package walk

import (
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/schema"
)

func TestWalker_lookupValue(t *testing.T) {
	gameSchema := makeWalkSchema()
	tests := []struct {
		name string
		text string
		want valued
	}{
		{
			name: "constant_that_holds_a_picture",
			text: "@brave_icon = gfx/brave.dds\nbrave = { icon = @brave_icon }",
			want: valued{
				ValueCategory: CategoryConstant,
				References:    []referred{{Key: "constant:@brave_icon"}, {Key: "file:gfx/brave.dds"}},
			},
		},
		{
			name: "parameter",
			text: "brave = { opposites = $OPPOSITE$ }",
			want: valued{ValueCategory: CategoryParameter, Cause: schema.CauseParameterValue},
		},
		{
			name: "key_a_firm_source_says_the_field_names",
			text: "brave = { opposites = craven }",
			want: valued{ValueCategory: CategoryReference, References: []referred{{Key: "traits:craven"}}},
		},
		{
			name: "key_only_the_games_files_say_the_field_names",
			text: "brave = { group = craven }",
			want: valued{
				ValueCategory: CategoryReference,
				References:    []referred{{Key: "traits:craven", Inferred: true, Cause: schema.CauseVanillaDatabase}},
			},
		},
		{
			name: "image_nothing_else_names",
			text: "brave = { level = x.dds }",
			want: valued{
				ValueCategory: CategoryReference,
				References:    []referred{{Key: "file:x.dds", Inferred: true, Cause: schema.CauseImageFolder}},
			},
		},
		{
			name: "data_call_inside_a_text",
			text: "brave = { opposites = \"a [GetName] b\" }",
			want: valued{Cause: schema.CauseValueDataCall},
		},
		{
			name: "chain_of_event_targets",
			text: "brave = { level = root.father }",
			want: valued{
				ValueCategory: CategoryEventTarget,
				References:    []referred{{Key: "links:root", Inferred: true}, {Key: "links:father", Inferred: true}},
				Cause:         schema.CauseNumberValue,
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			contexts, _ := Walk(gameSchema, jomini.Parse(test.text), makeWalkFile("common/traits/traits.txt"), nil, nil)
			last := contexts[len(contexts)-1]
			got := valued{ValueCategory: last.ValueCategory, Cause: last.Cause}
			for _, reference := range last.References {
				got.References = append(got.References,
					referred{Key: reference.ToID(), Inferred: reference.Inferred, Cause: reference.Cause})
			}

			if diff := cmp.Diff(test.want, got); diff != "" {
				t.Errorf("Walk(%q), the last statement's value (-want +got):\n%s", test.text, diff)
			}
		})
	}
}

func TestWalker_judgeValue(t *testing.T) {
	gameSchema := makeWalkSchema()
	tests := []struct {
		text string
		want []CheckID
	}{
		{text: "brave = { level = 1 }"},
		{text: "brave = { level = \"a b\" }", want: []CheckID{CheckValue}},
		{text: "brave = { level = my_value }"},
		{text: "brave = { born = 1066.13.1 }", want: []CheckID{CheckDate}},
		{text: "brave = { born = 1066.9.15 }"},
	}

	for _, test := range tests {
		_, findings := Walk(gameSchema, jomini.Parse(test.text), makeWalkFile("common/traits/traits.txt"), nil, nil)
		var got []CheckID
		for _, finding := range findings {
			got = append(got, finding.Check)
		}

		if !slices.Equal(got, test.want) {
			t.Errorf("Walk(%q) findings = %v, want %v", test.text, got, test.want)
		}
	}
}

func TestIsPrefixed(t *testing.T) {
	tests := []struct {
		chain string
		want  bool
	}{
		{chain: "scope:target", want: true},
		{chain: "root.father", want: false},
		{chain: "opinion(scope:target)", want: true},
		{chain: "brave", want: false},
	}

	for _, test := range tests {
		if got := isPrefixed(test.chain); got != test.want {
			t.Errorf("isPrefixed(%q) = %v, want %v", test.chain, got, test.want)
		}
	}
}

// valued is what a test reads of a statement's value.
type valued struct {
	ValueCategory Category
	References    []referred
	Cause         schema.UnknownCause
}

// referred is what a test reads of a reference: its database and key as ToID gives them.
type referred struct {
	Key      string
	Inferred bool
	Cause    schema.UnknownCause
}
