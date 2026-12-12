package game

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestListUserFolders(t *testing.T) {
	tests := []struct {
		name        string
		xdgDataHome string
		wantXDG     string
	}{
		{name: "xdg_set", xdgDataHome: "$HOME/xdg", wantXDG: "xdg"},
		{name: "xdg_unset", wantXDG: ".local/share"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			home := setEmptyHome(t)
			t.Setenv("XDG_DATA_HOME", strings.ReplaceAll(test.xdgDataHome, "$HOME", home))

			game, _ := LookupGame(CK3)
			got := listUserFolders(game)

			want := []string{filepath.Join(home, test.wantXDG), filepath.Join(home, "Documents")}
			for _, storeFolder := range []string{
				".steam/steam", ".local/share/Steam", ".var/app/com.valvesoftware.Steam/.local/share/Steam",
				"snap/steam/common/.local/share/Steam",
			} {
				want = append(want, filepath.Join(home, storeFolder,
					"steamapps/compatdata/1158310/pfx/drive_c/users/steamuser/Documents"))
			}

			if !slices.Equal(got, want) {
				t.Errorf("listUserFolders() = %q, want %q", got, want)
			}
		})
	}
}
