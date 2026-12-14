package schema

import "testing"

func TestFindDatabase(t *testing.T) {
	facts := &Schema{Databases: map[string]*Database{"common/buildings": nil, "common/achievement_groups.txt": nil}}

	tests := []struct {
		relativePath string
		want         string
	}{
		{relativePath: "common/traits/00_traits.txt", want: "common/traits"},
		{relativePath: "common/culture/traditions/00_traditions.txt", want: "common/culture/traditions"},
		{relativePath: "common/buildings/special_buildings/00_special.txt", want: "common/buildings"},
		{relativePath: "common/achievement_groups.txt", want: "common/achievement_groups.txt"},
		{relativePath: "credits.txt"},
	}

	for _, test := range tests {
		got := ""
		if database := findDatabase(&Schema{Databases: map[string]*Database{}}, facts, test.relativePath); database != nil {
			got = database.Folder
		}

		if got != test.want {
			t.Errorf("findDatabase(%q) gave the database of the folder %q, want %q", test.relativePath, got, test.want)
		}
	}
}
