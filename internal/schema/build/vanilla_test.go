package build

import (
	"maps"
	"testing"

	"paradox-modding-tools/internal/schema"
)

func TestSplitStarKey(t *testing.T) {
	tests := []struct {
		key  string
		want map[string]string
	}{
		{
			key: "has_relation_rival",
			want: map[string]string{
				"*_relation_rival": "has", "*_rival": "has_relation", "has_*_rival": "relation", "has_*": "relation_rival",
				"has_relation_*": "rival",
			},
		},
		{key: "die", want: map[string]string{}},
	}

	for _, test := range tests {
		if got := maps.Collect(splitStarKey(test.key)); !maps.Equal(got, test.want) {
			t.Errorf("splitStarKey(%q) = %v, want %v", test.key, got, test.want)
		}
	}
}

func TestResolveShapeFact(t *testing.T) {
	tests := []struct {
		name    string
		counted fieldCount
		want    schema.Shape
	}{
		{
			name:    "value_keys_and_triggers",
			counted: fieldCount{shapes: map[schema.Shape]int{schema.ShapeValue: 2, schema.ShapeTriggers: 1}},
			want:    schema.ShapeValue,
		},
		{
			name:    "fields_and_triggers",
			counted: fieldCount{shapes: map[schema.Shape]int{schema.ShapeFields: 2, schema.ShapeTriggers: 1}},
			want:    schema.ShapeUnknown,
		},
		{
			name:    "an_ambiguous_key",
			counted: fieldCount{shapes: map[schema.Shape]int{schema.ShapeEffects: 3, shapeAmbiguous: 1}},
			want:    schema.ShapeUnknown,
		},
		{
			name:    "calls_of_scripted_triggers",
			counted: fieldCount{proof: proof{shapes: []schema.Shape{schema.ShapeTriggers, schema.ShapeValue}, isSet: true}},
			want:    schema.ShapeTriggers,
		},
		{name: "nothing_counted"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := resolveShapeFact(test.counted); got != test.want {
				t.Errorf("resolveShapeFact(%+v) = %q, want %q", test.counted, got, test.want)
			}
		})
	}
}
