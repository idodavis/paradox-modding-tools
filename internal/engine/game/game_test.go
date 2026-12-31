package game

import (
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"paradox-modding-tools/internal/files"
)

func TestListGames(t *testing.T) {
	games := ListGames()
	if len(games) != 3 {
		t.Fatalf("len(ListGames()) = %d, want 3", len(games))
	}

	for _, id := range []string{CK3, Vic3, EU5} {
		g := LookupGame(id)
		if g == nil || g.ID != id || g.Name == "" || g.SteamAppID == 0 || len(g.ModFolders) == 0 {
			t.Errorf("LookupGame(%q) = %+v", id, g)
		}
	}

	if got := LookupGame("unknown"); got != nil {
		t.Errorf("LookupGame(unknown) = %+v, want nil", got)
	}
}

func TestReadVersion(t *testing.T) {
	if got := LookupGame(CK3).ReadVersion("", writeLauncher(t,
		`{ "rawVersion": "1.12.5", "version": "Scythe v1.12.5" }`)); got != "1.12.5" {
		t.Fatalf("version = %q, want 1.12.5", got)
	}

	empty, err := json.Marshal(map[string]string{"gameDataPath": t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if got := LookupGame(CK3).ReadVersion("", writeLauncher(t, string(empty))); got != "" {
		t.Fatalf("missing file version = %q, want empty", got)
	}

	if got := LookupGame(CK3).ReadVersion("", writeLauncher(t,
		`{ "version": "1.13.11 (Chamomile)" }`)); got != "1.13.11" {
		t.Fatalf("codename strip = %q, want 1.13.11", got)
	}
}

func TestFindUserDataFolder(t *testing.T) {
	userData := t.TempDir()
	raw, err := json.Marshal(map[string]string{"gameDataPath": userData})
	if err != nil {
		t.Fatal(err)
	}

	install := writeLauncher(t, string(raw))
	got := LookupGame(CK3).FindUserDataFolder("", install)
	if got != filepath.Clean(userData) {
		t.Fatalf("FindUserDataFolder = %q, want %q", got, userData)
	}
}

func TestUserDataFolderLinux(t *testing.T) {
	if systemKey() != "linux" {
		t.Skip("XDG and Proton prefixes are Linux")
	}

	t.Run("xdg_beats_missing_documents", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		xdgHome := filepath.Join(home, "xdg")
		t.Setenv("XDG_DATA_HOME", xdgHome)
		want := filepath.Join(xdgHome, "Paradox Interactive", "Crusader Kings III")
		if err := os.MkdirAll(want, 0o755); err != nil {
			t.Fatal(err)
		}

		documents := filepath.Join(home, "Documents")
		if got := LookupGame(CK3).FindUserDataFolder(documents, ""); got != want {
			t.Fatalf("FindUserDataFolder = %q, want %q", got, want)
		}
	})

	t.Run("proton_when_xdg_absent", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("XDG_DATA_HOME", "")
		want := filepath.Join(
			home, ".local", "share", "Steam", "steamapps", "compatdata", "1158310",
			"pfx", "drive_c", "users", "steamuser",
			"Documents", "Paradox Interactive", "Crusader Kings III",
		)
		if err := os.MkdirAll(want, 0o755); err != nil {
			t.Fatal(err)
		}

		documents := filepath.Join(home, "Documents")
		if got := LookupGame(CK3).FindUserDataFolder(documents, ""); got != want {
			t.Fatalf("FindUserDataFolder = %q, want %q", got, want)
		}
	})
}

func TestSteamLibrariesLinkedRoots(t *testing.T) {
	if systemKey() != "linux" {
		t.Skip("the ~/.steam/steam convention is Linux's")
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	real := filepath.Join(home, ".local", "share", "Steam")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".steam"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(home, ".steam", "steam")); err != nil {
		t.Skipf("cannot symlink here: %v", err)
	}

	got := findSteamLibraries()
	count := 0
	for _, library := range got {
		if library == real {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("findSteamLibraries() = %v, want %q exactly once", got, real)
	}
}

func TestReadInstallUpdatedAt(t *testing.T) {
	if got := ReadInstallUpdatedAt(""); !got.IsZero() {
		t.Errorf("empty path = %v, want zero", got)
	}
	if got := ReadInstallUpdatedAt(filepath.Join(t.TempDir(), "nope")); !got.IsZero() {
		t.Errorf("missing install = %v, want zero", got)
	}

	root := t.TempDir()
	bin := filepath.Join(root, "binaries")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	launcher := filepath.Join(root, "launcher")
	if err := os.MkdirAll(launcher, 0o755); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(72 * time.Hour)
	settings := filepath.Join(launcher, "launcher-settings.json")
	if err := os.WriteFile(settings, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(settings, future, future); err != nil {
		t.Fatal(err)
	}

	exe := filepath.Join(bin, "game.exe")
	if err := os.WriteFile(exe, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(exe, old, old); err != nil {
		t.Fatal(err)
	}
	got := ReadInstallUpdatedAt(root)
	if got.Sub(old).Abs() > time.Minute {
		t.Fatalf("ReadInstallUpdatedAt = %v, want the binary's %v", got, old)
	}

	now := time.Now()
	if err := os.Chtimes(exe, now, now); err != nil {
		t.Fatal(err)
	}
	if updated := ReadInstallUpdatedAt(root); !updated.After(got) {
		t.Errorf("rewriting the binary did not move the timestamp: %v then %v", got, updated)
	}

	flat := t.TempDir()
	if err := os.WriteFile(filepath.Join(flat, "game.exe"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if ReadInstallUpdatedAt(flat).IsZero() {
		t.Error("no binaries/ folder should fall back to the install root")
	}
}

func writeLauncher(t *testing.T, body string) string {
	t.Helper()

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "launcher"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "launcher", "launcher-settings.json")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	return dir
}

// TestClassifyFormat checks the format of one path per rule, the extension in either case.
func TestClassifyFormat(t *testing.T) {
	formats := map[string]Format{
		"localization/english/v_l_english.yml": FormatLocalization,
		"localisation/replace/x_l_french.YML":  FormatText,
		"launcher/settings.yml":                FormatText,
		"common/traits/v_traits.txt":           FormatScript,
		"sound/GUIDs.TXT":                      FormatScript,
		"gui/v_window.gui":                     FormatGUI,
		"gfx/models/v_shared.asset":            FormatAsset,
		"fonts/v.font":                         FormatFont,
		"gfx/interface/v.gfx":                  FormatGFX,
		"gfx/interface/v_bg.dds":               FormatImage,
		"gfx/interface/v.png":                  FormatImage,
		"gfx/interface/v.tga":                  FormatImage,
		"map_data/definition.csv":              FormatTable,
		"descriptor.mod":                       FormatDescriptor,
		".metadata/metadata.json":              FormatDescriptor,
		"sub/descriptor.mod":                   FormatText,
		"sub/metadata.json":                    FormatText,
		"gfx/shaders/v.fxh":                    FormatShader,
		"gfx/shaders/v.shader":                 FormatShader,
		"binaries/ck3.exe":                     FormatBinary,
		"fonts/Go-Regular.ttf":                 FormatBinary,
		"gfx/models/v_shared.mesh":             FormatBinary,
		"common/traits/_traits.info":           FormatReadme,
		"common/advances/readme.txt":           FormatReadme,
		"README.md":                            FormatMarkdown,
		"fonts/LICENSE":                        FormatText,
	}
	for rel, format := range formats {
		if Classify(rel) != format {
			t.Errorf("Classify(%q) = %q, want %q", rel, Classify(rel), format)
		}
	}
}

func TestWalkRoot(t *testing.T) {
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "ck3", "game"))
	if err != nil {
		t.Fatal(err)
	}
	root := Root{Folder: dir, Origin: "vanilla"}
	list, err := Walk(root)
	if err != nil || len(list) != 61 {
		t.Fatalf("Walk listed %d files, %v, want 61", len(list), err)
	}
	if !slices.IsSortedFunc(list, func(file, other File) int {
		return strings.Compare(file.RelativePath, other.RelativePath)
	}) {
		t.Error("the walk is not in order")
	}
	rel := "common/coat_of_arms/coat_of_arms/v_coats.txt"
	first := File{
		Path:         files.Join(dir, rel),
		FoldedPath:   files.FoldPath(files.Join(dir, rel)),
		RelativePath: rel,
		Origin:       "vanilla",
		Format:       FormatScript,
	}
	if list[0] != first {
		t.Errorf("first file = %+v, want %+v", list[0], first)
	}
	mod, descriptor := t.TempDir(), ".metadata/metadata.json"
	for _, rel := range []string{".git/HEAD", descriptor, "common/m.txt"} {
		if err := os.MkdirAll(filepath.Dir(files.Join(mod, rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(files.Join(mod, rel), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	list, err = Walk(Root{Folder: mod, Origin: "mod"})
	if err != nil || len(list) != 2 || list[0].RelativePath != descriptor || list[0].Format != FormatDescriptor {
		t.Errorf("Walk over a mod listed %+v, %v, want %s and common/m.txt", list, err, descriptor)
	}
}

func TestWalkInstalls(t *testing.T) {
	for _, env := range []string{"PMT_TEST_INSTALL_CK3", "PMT_TEST_INSTALL_VIC3", "PMT_TEST_INSTALL_EU5"} {
		t.Run(env, func(t *testing.T) {
			dir := os.Getenv(env)
			if dir == "" {
				t.Skipf("%s is not set", env)
			}
			list, err := Walk(Root{Folder: dir})
			if err != nil {
				t.Fatal(err)
			}
			var rels []string
			err = filepath.WalkDir(dir, func(path string, child fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if child.IsDir() && path != dir && strings.HasPrefix(child.Name(), ".") && child.Name() != ".metadata" {
					return fs.SkipDir
				}
				if rel, ok := files.ToRelativePath(dir, path); ok && !child.IsDir() {
					rels = append(rels, rel)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			slices.Sort(rels)
			if !slices.EqualFunc(list, rels, func(file File, rel string) bool { return file.RelativePath == rel }) {
				t.Errorf("Walk listed %d files, filepath.WalkDir %d", len(list), len(rels))
			}
		})
	}
}

func TestReadDescriptorReadsEachGamesFixture(t *testing.T) {
	want := map[string]Descriptor{
		CK3:  {Version: "1.0", SupportedVersion: "1.*", ReplacePaths: []string{"common/opinion_modifiers"}},
		Vic3: {Version: "1.0.0", ReplacePaths: []string{"common/genes"}},
		EU5:  {Version: "1.0.0", ReplacePaths: []string{"in_game/common/town_rights"}},
	}
	for gameID, descriptor := range want {
		dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "mods", gameID))
		if err != nil {
			t.Fatal(err)
		}

		row := LookupGame(gameID)
		descriptor.Name = "Fixture Mod"
		descriptor.Path = files.Join(dir, row.Descriptor)
		got, err := ReadDescriptor(row, dir)
		if err != nil || got.Path != descriptor.Path || got.Name != descriptor.Name ||
			got.Version != descriptor.Version || got.SupportedVersion != descriptor.SupportedVersion ||
			!slices.Equal(got.ReplacePaths, descriptor.ReplacePaths) || got.WorkshopID != "" {
			t.Errorf("%s: got %+v, %v, want %+v", gameID, got, err, descriptor)
		}
	}

	if _, err := ReadDescriptor(LookupGame(CK3), t.TempDir()); err == nil {
		t.Error("a folder with no descriptor was read")
	}
}

func TestWriteDescriptorKeepsOtherFields(t *testing.T) {
	changed := Descriptor{
		Name:             "Changed",
		Version:          "2.0",
		SupportedVersion: "1.*",
		Tags:             []string{"Gameplay", "Quoted tag"},
		ReplacePaths:     []string{"common/traits", "events"},
		WorkshopID:       "123",
	}
	keptByGame := map[string]string{
		CK3:  "replace_path",
		Vic3: `"multiplayer_synchronized": true`,
		EU5:  `"id": "fixture.mod"`,
	}
	for gameID, kept := range keptByGame {
		row := LookupGame(gameID)
		fixtureDir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "mods", gameID))
		if err != nil {
			t.Fatal(err)
		}

		dir := t.TempDir()
		if err := os.CopyFS(dir, os.DirFS(fixtureDir)); err != nil {
			t.Fatal(err)
		}

		changed.Thumbnail = files.Join(dir, path.Join(row.ThumbnailFolder, "thumb.png"))
		want := changed
		want.Path = files.Join(dir, row.Descriptor)
		if gameID != CK3 {
			want.WorkshopID, want.ID = "", "fixture.mod"
		}

		if gameID == CK3 {
			raw, err := os.ReadFile(want.Path)
			if err != nil {
				t.Fatal(err)
			}

			withExtra := slices.Concat(raw, []byte("\nunmodeled=\"kept\"\n"))
			if err := os.WriteFile(want.Path, withExtra, 0o644); err != nil {
				t.Fatal(err)
			}

			kept = `unmodeled="kept"`
		}

		if err := WriteDescriptor(row, dir, changed); err != nil {
			t.Fatal(err)
		}

		got, err := ReadDescriptor(row, dir)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: read back %+v, %v, want %+v", gameID, got, err, want)
		}

		if text, _ := os.ReadFile(want.Path); !strings.Contains(string(text), kept) {
			t.Errorf("%s: the descriptor lost %s:\n%s", gameID, kept, text)
		}
	}
}
