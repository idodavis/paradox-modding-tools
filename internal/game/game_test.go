package game

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

const (
	launcherTables = `
	CREATE TABLE playsets (id text PRIMARY KEY, name text NOT NULL, isActive boolean, loadOrder text,
		isRemoved boolean NOT NULL DEFAULT 0);
	CREATE TABLE mods (id text PRIMARY KEY, displayName text, dirPath text);
	CREATE TABLE playsets_mods (playsetId text NOT NULL, modId text NOT NULL, enabled boolean DEFAULT 1,
		position integer);`

	launcherRows = `
	INSERT INTO playsets (id, name, isActive, loadOrder, isRemoved) VALUES
		('playset-main', 'Main', 1, 'custom', 0),
		('playset-other', 'Other', 0, 'alphabetical', 0),
		('playset-plain', 'Plain', NULL, NULL, 0),
		('playset-removed', 'Removed', 0, NULL, 1);
	INSERT INTO mods (id, displayName, dirPath) VALUES
		('mod-flavor', 'Community Flavor Pack', 'C:\Steam\1158310\22'),
		('mod-quiet', 'Quieter Events', 'C:\Player\mod\quiet'),
		('mod-zipped', 'Zipped', NULL);
	INSERT INTO playsets_mods (playsetId, modId, enabled, position) VALUES
		('playset-main', 'mod-zipped', NULL, 2),
		('playset-main', 'mod-flavor', 1, 0),
		('playset-other', 'mod-gone', 1, 1),
		('playset-other', 'mod-quiet', 1, 0),
		('playset-main', 'mod-quiet', 0, 1);`

	twoPlaysetsJSON = `{
	"file_version": "1.0.0",
	"playsets": [
		{
			"name": "Initial playset",
			"isAutomaticallySorted": false,
			"orderedListMods": [
				{ "path": "C:/workshop/11/", "isEnabled": true },
				{ "path": "C:/workshop/22/", "isEnabled": false }
			]
		},
		{
			"name": "PMT",
			"isActive": true,
			"orderedListMods": [
				{ "path": "C:/workshop/33/", "isEnabled": true }
			]
		}
	]
}`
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
	if got := LookupGame(CK3).ReadVersion(writeLauncher(t,
		`{ "rawVersion": "1.12.5", "version": "Scythe v1.12.5" }`)); got != "1.12.5" {
		t.Fatalf("version = %q, want 1.12.5", got)
	}

	empty, err := json.Marshal(map[string]string{"gameDataPath": t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if got := LookupGame(CK3).ReadVersion(writeLauncher(t, string(empty))); got != "" {
		t.Fatalf("missing file version = %q, want empty", got)
	}

	if got := LookupGame(CK3).ReadVersion(writeLauncher(t,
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
	got := LookupGame(CK3).FindUserDataFolder(install)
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

		if got := LookupGame(CK3).FindUserDataFolder(""); got != want {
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

		if got := LookupGame(CK3).FindUserDataFolder(""); got != want {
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

func TestReadPlaysetsFile_Missing(t *testing.T) {
	for _, name := range []string{"launcher-v2.sqlite", "playsets.json"} {
		path := filepath.Join(t.TempDir(), name)
		got, err := ReadPlaysetsFile(path)
		if err != nil || got != nil {
			t.Errorf("ReadPlaysetsFile(%s) = %+v, %v; want nil, nil", name, got, err)
		}
	}
}

func TestReadPlaysetsFile_SQLite(t *testing.T) {
	databasePath := filepath.Join(t.TempDir(), "launcher-v2.sqlite")
	conn, err := sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatalf("open sqlite fixture: %v", err)
	}

	if _, err := conn.ExecContext(context.Background(), launcherTables+launcherRows); err != nil {
		_ = conn.Close()
		t.Fatalf("seed sqlite fixture: %v", err)
	}
	_ = conn.Close()

	got, err := ReadPlaysetsFile(databasePath)
	if err != nil {
		t.Fatalf("ReadPlaysetsFile(sqlite) error: %v", err)
	}

	want := []Playset{
		{
			Name:       "Main",
			Active:     true,
			Folders:    []string{`C:\Steam\1158310\22`},
			OffFolders: []string{`C:\Player\mod\quiet`},
		},
		{
			Name:    "Other",
			Folders: []string{`C:\Player\mod\quiet`},
		},
		{Name: "Plain"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("ReadPlaysetsFile(sqlite) mismatch (-want +got):\n%s", diff)
	}
}

func TestReadPlaysetsFile_JSON(t *testing.T) {
	jsonPath := filepath.Join(t.TempDir(), "playsets.json")
	if err := os.WriteFile(jsonPath, []byte(twoPlaysetsJSON), 0o644); err != nil {
		t.Fatalf("write json fixture: %v", err)
	}

	got, err := ReadPlaysetsFile(jsonPath)
	if err != nil {
		t.Fatalf("ReadPlaysetsFile(json) error: %v", err)
	}

	want := []Playset{
		{
			Name:       "Initial playset",
			Folders:    []string{"C:/workshop/11/"},
			OffFolders: []string{"C:/workshop/22/"},
		},
		{
			Name:    "PMT",
			Active:  true,
			Folders: []string{"C:/workshop/33/"},
		},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("ReadPlaysetsFile(json) mismatch (-want +got):\n%s", diff)
	}

	for _, invalid := range []string{`{"file_version": "1.0.1", "playsets": []}`, `{"playsets": []}`} {
		badPath := filepath.Join(t.TempDir(), "playsets.json")
		if err := os.WriteFile(badPath, []byte(invalid), 0o644); err != nil {
			t.Fatalf("write invalid json fixture: %v", err)
		}

		if _, err := ReadPlaysetsFile(badPath); !errors.Is(err, ErrUnsupportedPlaysetVersion) {
			t.Errorf("ReadPlaysetsFile(%s) error = %v, want ErrUnsupportedPlaysetVersion", invalid, err)
		}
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
