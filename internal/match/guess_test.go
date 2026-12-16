package match

import (
	"slices"
	"testing"
)

func TestFindGuess(t *testing.T) {
	keys := []string{
		"aggressive_attacker", "death_battle", "building_barrack", "STATE_ISTRIA", "STATE_SCANIA", "b_langshan", "EST",
		"character_100513", "x0130E0", "ideology_russian_patriarch", "map_danish", "map_sahnish", "brave", "brave",
	}
	tests := []struct {
		key    string
		want   string
		wantOK bool
	}{
		{key: "aggressive_attackre", want: "aggressive_attacker", wantOK: true},
		{key: "death_batlle", want: "death_battle", wantOK: true},
		{key: "building_barracks", want: "building_barrack", wantOK: true},
		{key: "ideology_russian_patriarchal", want: "ideology_russian_patriarch", wantOK: true},
		{key: "x0130e0", want: "x0130E0", wantOK: true},
		{key: "brvae", want: "brave", wantOK: true},

		// Three edits are too many for a word of seven letters, whatever comes before it.
		{key: "STATE_ESTONIA"},

		// A county is no duchy misspelled, and a tag of three letters is any other's neighbor.
		{key: "c_langshan"},
		{key: "ESP"},
		{key: "character_101513"},
		{key: "map_sanish"},
		{key: "brave"},
		{key: ""},
	}

	for _, test := range tests {
		got, ok := FindGuess(test.key, slices.Values(keys))
		if got != test.want || ok != test.wantOK {
			t.Errorf("FindGuess(%q) = %q, %t, want %q, %t", test.key, got, ok, test.want, test.wantOK)
		}
	}
}
