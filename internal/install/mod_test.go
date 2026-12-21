package install

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"paradox-modding-tools/internal/files"
)

func TestBuildNewMod(t *testing.T) {
	setEmptyHome(t)
	installFolder, userDataFolder, parentFolder := t.TempDir(), t.TempDir(), t.TempDir()
	writeFile(t, installFolder, launcherFile, toJSON(t, map[string]string{"gameDataPath": userDataFolder, "rawVersion": "1.21.2"}))

	options := NewModOptions{Name: "Été & Co", Description: "A line", ParentFolder: parentFolder, Language: "french"}
	script := "name=\"Été & Co\"\nversion=\"1.0\"\nsupported_version=\"1.21.*\"\n"
	metadata := "{\n\t\"name\": \"Été & Co\",\n\t\"id\": \"ete_co\",\n\t\"version\": \"1.0\",\n\t\"game_id\": \"eu5\",\n" +
		"\t\"supported_game_version\": \"1.21.*\",\n\t\"short_description\": \"A line\",\n\t\"tags\": [],\n" +
		"\t\"relationships\": [],\n\t\"game_custom_data\": {\n\t\t\"replace_paths\": []\n\t}\n}\n"

	tests := []struct {
		id      ID
		folder  string
		folders []string
		texts   map[string]string
	}{
		{
			id: CK3, folder: filepath.Join(parentFolder, "ete_co"), folders: []string{"common", "events", "localization"},
			texts: map[string]string{
				"descriptor.mod": script,
				"localization/french/ete_co_l_french.yml": "l_french:\n",
			},
		},
		{
			id: EU5, folder: filepath.Join(userDataFolder, "mod", "ete_co"),
			folders: []string{"in_game/common", "in_game/events", "main_menu/localization"},
			texts: map[string]string{
				".metadata/metadata.json":                           metadata,
				"main_menu/localization/french/ete_co_l_french.yml": "l_french:\n",
			},
		},
	}

	for _, test := range tests {
		want := NewMod{
			Folder: test.folder, LocalizationFolder: test.folders[len(test.folders)-1],
			Version: "1.0", GameVersion: ParseVersion("1.21.*"), Texts: map[string]files.Text{},
		}
		for _, relativePath := range test.folders {
			want.Folders = append(want.Folders, files.Join(test.folder, relativePath))
		}

		for relativePath, text := range test.texts {
			want.Texts[files.Join(test.folder, relativePath)] = files.NewText(relativePath, text)
			if strings.HasSuffix(relativePath, ".yml") {
				want.LocalizationPath = files.Join(test.folder, relativePath)
			}
		}

		if test.id == CK3 {
			text := script + `path="` + filepath.ToSlash(test.folder) + "\"\n"
			want.LauncherDescriptorPath = filepath.Join(userDataFolder, "mod", "ete_co.mod")
			want.Texts[want.LauncherDescriptorPath] = files.NewText("descriptor.mod", text)
		}

		options.Folders = test.folders
		got, err := BuildNewMod(games[test.id], installFolder, options)
		if err != nil {
			t.Fatalf("BuildNewMod(%s) returned an error: %v", test.id, err)
		}
		if diff := cmp.Diff(want, got, cmp.Comparer(isSameVersion)); diff != "" {
			t.Errorf("BuildNewMod(%s) (-want +got):\n%s", test.id, diff)
		}
	}
}

func TestBuildNewModErrors(t *testing.T) {
	setEmptyHome(t)
	installFolder, userDataFolder := t.TempDir(), t.TempDir()
	writeUserDataFolder(t, installFolder, userDataFolder)
	makeFolder(t, filepath.Join(userDataFolder, "mod", "my_mod"))
	writeFile(t, userDataFolder, "mod/old_mod.mod", "")

	for _, name := range []string{"", "模组", "My mod", "Old mod"} {
		if got, err := BuildNewMod(games[CK3], installFolder, NewModOptions{Name: name}); err == nil {
			t.Errorf("BuildNewMod() of a mod named %q = %+v, want an error", name, got)
		}
	}
}

func TestVerifyModFolder(t *testing.T) {
	installFolder, modFolder, emptyFolder := t.TempDir(), t.TempDir(), t.TempDir()
	writeFile(t, installFolder, "game/descriptor.mod", "")
	writeFile(t, modFolder, "descriptor.mod", "")

	tests := []struct {
		folder  string
		wantErr bool
	}{
		{folder: modFolder},
		{folder: emptyFolder, wantErr: true},
		{folder: filepath.Join(installFolder, "game"), wantErr: true},
		{folder: filepath.Join(modFolder, "missing"), wantErr: true},
	}

	for _, test := range tests {
		if err := VerifyModFolder(games[CK3], installFolder, test.folder); (err != nil) != test.wantErr {
			t.Errorf("VerifyModFolder(%q) = %v, want an error: %t", test.folder, err, test.wantErr)
		}
	}
}

func TestFindThumbnail(t *testing.T) {
	tests := []struct {
		name      string
		id        ID
		thumbnail string
		written   []string
		want      string
	}{
		{name: "named", id: CK3, thumbnail: "a.png", written: []string{"a.png", "thumbnail.png"}, want: "a.png"},
		{name: "named_missing", id: CK3, thumbnail: "a.png", written: []string{"thumbnail.jpg"}, want: "thumbnail.jpg"},
		{
			name: "game_folder", id: EU5, thumbnail: "thumbnail.png", written: []string{"thumbnail.png", ".metadata/thumbnail.png"},
			want: ".metadata/thumbnail.png",
		},
		{name: "beside_descriptor", id: Vic3, written: []string{".metadata/thumbnail.png"}, want: ".metadata/thumbnail.png"},
		{name: "none", id: CK3, written: []string{"other.png"}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			folder := t.TempDir()
			for _, relativePath := range test.written {
				writeFile(t, folder, relativePath, "")
			}

			want := ""
			if test.want != "" {
				want = files.Join(folder, test.want)
			}

			got, ok := FindThumbnail(games[test.id], folder, Descriptor{Thumbnail: test.thumbnail})
			if got != want || ok != (want != "") {
				t.Errorf("FindThumbnail() = %q, %t, want %q", got, ok, want)
			}
		})
	}
}
