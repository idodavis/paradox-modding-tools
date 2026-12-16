package loadorder

import (
	"slices"
	"testing"

	"paradox-modding-tools/internal/install"
)

func TestLoadOrder_FillRecords(t *testing.T) {
	l := makeLoadOrder(t, install.CK3,
		map[string]string{
			traitsPath:                       "brave = { index = 1 level = 2 }",
			"common/on_action/a.txt":         "on_birth = { events = { a.1 } }",
			"gui/event_window_widgets/a.gui": "widget = { alpha = 1 }",
		},
		map[string]string{"common/on_action/b.txt": "on_birth = { effect = { } }"},
	)

	tests := []struct {
		database string
		key      string
		want     []string
	}{
		{database: "traits", key: "brave", want: []string{"index", "level"}},
		{database: "on_action", key: "on_birth", want: []string{"events", "effect"}},
		{database: "event_window_widgets", key: "a", want: []string{"widget"}},
	}

	var definitions []Definition
	for _, test := range tests {
		definition, ok := l.Lookup(test.database, test.key, "")
		if !ok {
			t.Fatalf("Lookup(%q, %q) finds none", test.database, test.key)
		}

		definitions = append(definitions, definition)
	}

	l.FillRecords(definitions)
	for position, test := range tests {
		var got []string
		for _, record := range definitions[position].Records {
			got = append(got, record.Key)
		}

		if !slices.Equal(got, test.want) {
			t.Errorf("FillRecords() of %q gives %q, want %q", test.key, got, test.want)
		}
	}
}
