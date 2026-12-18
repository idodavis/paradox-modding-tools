package install

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"paradox-modding-tools/internal/files"
)

func TestListDLC(t *testing.T) {
	const (
		byteOrderMark = "\xef\xbb\xbf"
		script        = "name = \"The Northern Lords\"\nsteam_id = \"1303182\"\nlocalizable_name = \"DLC003_FP1\"\n"
	)

	tests := []struct {
		contents map[string]string
		want     []DLC
	}{
		{
			contents: map[string]string{
				"dlc003/dlc003.dlc":      script,
				"dlc003/dlc003.dlc.json": `{"name": "other", "steam_id": 1}`,
				"dlc004/dlc004.dlc":      "name = \"Not sold\"\n",
			},
			want: []DLC{{Name: "The Northern Lords", LocalizationKey: "DLC003_FP1", SteamID: "1303182"}},
		},
		{
			contents: map[string]string{
				"d000/d000.dlc.json": byteOrderMark + `{"name": "d000_shared", "steam_id": 0}`,
				"d008/d008.dlc.json": byteOrderMark +
					`{"name": "Fate of the Phoenix", "localizable_name": "D008", "steam_id": 4102820}`,
				"d009/d009.dlc.json": `{"name"`,
			},
			want: []DLC{{Name: "Fate of the Phoenix", LocalizationKey: "D008", SteamID: "4102820"}},
		},
		{},
	}

	for _, test := range tests {
		installFolder := t.TempDir()
		for relativePath, text := range test.contents {
			path := files.Join(installFolder, "game/dlc/"+relativePath)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatalf("make the folder of %s: %v", relativePath, err)
			}
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				t.Fatalf("write %s: %v", relativePath, err)
			}
		}

		if got := ListDLC(installFolder); !slices.Equal(got, test.want) {
			t.Errorf("ListDLC() of %q = %+v, want %+v", slices.Sorted(maps.Keys(test.contents)), got, test.want)
		}
	}
}
