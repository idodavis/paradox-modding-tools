package game

import (
	"slices"
	"testing"
)

func TestLookupGame(t *testing.T) {
	tests := []struct {
		id       ID
		wantName string
		wantOK   bool
	}{
		{id: CK3, wantName: "Crusader Kings III", wantOK: true},
		{id: Vic3, wantName: "Victoria 3", wantOK: true},
		{id: EU5, wantName: "Europa Universalis V", wantOK: true},
		{id: "hoi4", wantOK: false},
	}

	for _, test := range tests {
		game, ok := LookupGame(test.id)
		if game.Name != test.wantName || ok != test.wantOK {
			t.Errorf("LookupGame(%q) = %q, %v, want %q, %v", test.id, game.Name, ok, test.wantName, test.wantOK)
		}
	}
}

func TestListGames(t *testing.T) {
	var got []ID
	for _, game := range ListGames() {
		got = append(got, game.ID)
	}

	if want := []ID{CK3, EU5, Vic3}; !slices.Equal(got, want) {
		t.Errorf("ListGames() = %v, want %v, the order PMT shows them in", got, want)
	}
}
