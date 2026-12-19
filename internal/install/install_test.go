package install

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/loc"
)

func TestListInstalls(t *testing.T) {
	setEmptyHome(t)
	steam := stores[0]
	storeFolder := steam.listFolders()[0]
	otherLibrary, goneLibrary := t.TempDir(), t.TempDir()
	writeFile(t, storeFolder, steam.LibraryList, `"libraryfolders" { "1" { "path" "`+toVDF(otherLibrary)+
		`" } "2" { "path" "`+toVDF(goneLibrary)+`" } }`)

	writeInstall(t, storeFolder, `"StateFlags" "4"`, `{"rawVersion": "1.18.2"}`)
	writeInstall(t, otherLibrary, `"StateFlags" "1030"`, `{"rawVersion": "1.18.3"}`)
	writeFile(t, goneLibrary, "steamapps/appmanifest_1158310.acf", `"AppState" { "installdir" "Gone" }`)

	got := ListInstalls(games[CK3])

	want := []Install{
		{
			Store:        steam.Name,
			Folder:       filepath.Join(resolveLinks(t, storeFolder), "steamapps", "common", "Crusader Kings III"),
			Version:      ParseVersion("1.18.2"),
			InstallState: InstallWhole,
		},
		{
			Store:        steam.Name,
			Folder:       filepath.Join(resolveLinks(t, otherLibrary), "steamapps", "common", "Crusader Kings III"),
			Version:      ParseVersion("1.18.3"),
			InstallState: InstallUpdating,
		},
	}
	if diff := cmp.Diff(want, got, cmp.Comparer(isSameVersion)); diff != "" {
		t.Errorf("ListInstalls() of a library and the two its list names, one naming no folder on disk "+
			"(-want +got):\n%s", diff)
	}
}

func TestVerifyInstall(t *testing.T) {
	const executable, gameFile = "binaries/game.exe", "game/readme.txt"

	tests := []struct {
		name       string
		executable string
		written    []string
		wantErr    bool
	}{
		{name: "game_folder_and_program", executable: executable, written: []string{gameFile, executable}},
		{name: "no_game_folder", executable: executable, written: []string{executable}, wantErr: true},
		{name: "no_program", executable: executable, written: []string{gameFile}, wantErr: true},
		{name: "no_program_named", written: []string{gameFile}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			folder := t.TempDir()
			for _, relativePath := range test.written {
				writeFile(t, folder, relativePath, "")
			}

			game := &Game{Name: "A Game", Executables: map[System]string{currentSystem(): test.executable}}
			if err := VerifyInstall(game, folder); (err != nil) != test.wantErr {
				t.Errorf("VerifyInstall() of a folder with %q = %v, want an error: %v", test.written, err, test.wantErr)
			}
		})
	}
}

func TestReadVersion(t *testing.T) {
	tests := []struct {
		name        string
		launcher    map[string]string
		debugLog    string
		revisionLog string
		manifest    string
		want        string
	}{
		{name: "launcher", launcher: map[string]string{"rawVersion": "1.12.5", "version": "Scythe v1.12.5"}, want: "1.12.5"},
		{name: "launcher_named", launcher: map[string]string{"version": "1.13.11 (Chamomile)"}, want: "1.13.11"},
		{
			name:     "debug_log",
			debugLog: "[12:00:00][game.cpp:1]: Feeding game version into checksum: 1.14.2\n",
			want:     "1.14.2",
		},
		{
			name:        "revision_log",
			revisionLog: "[12:00:00][game.cpp:1]: game_timestamp: 2025-01-02\n",
			want:        "build 2025-01-02",
		},
		{name: "manifest", manifest: `"AppState" { "buildid" "20871459" }`, want: "build 20871459"},
		{name: "nothing", want: ""},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			setEmptyHome(t)
			library, userDataFolder := t.TempDir(), t.TempDir()
			installFolder := filepath.Join(library, "steamapps", "common", "Crusader Kings III")
			launcher := map[string]string{"gameDataPath": userDataFolder}
			maps.Copy(launcher, test.launcher)

			writeFile(t, installFolder, launcherFile, toJSON(t, launcher))
			writeFile(t, userDataFolder, DebugLog, test.debugLog)
			writeFile(t, userDataFolder, "logs/code_revisions.log", test.revisionLog)
			writeFile(t, library, "steamapps/appmanifest_1158310.acf", test.manifest)

			got := ReadVersion(games[CK3], installFolder+string(filepath.Separator))
			if got.String() != test.want {
				t.Errorf("ReadVersion() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestReadVersionOldLog(t *testing.T) {
	setEmptyHome(t)
	installFolder, userDataFolder := t.TempDir(), t.TempDir()
	writeUserDataFolder(t, installFolder, userDataFolder)
	writeFile(t, installFolder, "binaries/ck3.exe", "")
	debugLog := writeFile(t, userDataFolder, DebugLog, "[12:00:00][game.cpp:1]: Feeding game version into checksum: 1.14.2\n")

	// The game was started before the install was last updated, so its log is of the version
	// before.
	before := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(debugLog, before, before); err != nil {
		t.Fatalf("set the debug log's time: %v", err)
	}

	if got := ReadVersion(games[CK3], installFolder); got.String() != "" {
		t.Errorf("ReadVersion() with a debug log older than the binaries = %q, want none", got)
	}
}

func TestResolveUserDataFolder(t *testing.T) {
	setEmptyHome(t)
	installFolder, userDataFolder := t.TempDir(), t.TempDir()
	writeUserDataFolder(t, installFolder, userDataFolder)

	if got := ResolveUserDataFolder(games[CK3], installFolder); got != userDataFolder {
		t.Errorf("ResolveUserDataFolder() with a launcher naming %q = %q, want it", userDataFolder, got)
	}
}

func TestListInstallRoots(t *testing.T) {
	installFolder := t.TempDir()
	for _, relativePath := range []string{"clausewitz/a.txt", "game/dlc/dlc002/a.txt", "game/dlc/dlc001/a.txt", "game/dlc/a.txt"} {
		writeFile(t, installFolder, relativePath, "")
	}

	game := games[EU5]
	got, err := ListInstallRoots(game, installFolder)
	if err != nil {
		t.Fatalf("ListInstallRoots() returned an error: %v", err)
	}

	var want []files.Root
	for _, relativePath := range []string{"clausewitz", "game", "game/dlc/dlc001", "game/dlc/dlc002"} {
		want = append(want, files.Root{Folder: files.Join(installFolder, relativePath), Origin: files.OriginVanilla, Stages: game.Stages})
	}

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("ListInstallRoots() of an install with no jomini folder (-want +got):\n%s", diff)
	}
}

func TestListLanguages(t *testing.T) {
	const (
		baseFile = "clausewitz/loading_screen/localization/languages.yml"
		gameFile = "game/main_menu/localization/languages.yml"
	)

	tests := []struct {
		name    string
		written map[string]string
		want    []loc.Language
	}{
		{name: "base", written: map[string]string{baseFile: "l_english:\nl_turkish:\n"}, want: []loc.Language{"english", "turkish"}},
		{
			name:    "game_over_base",
			written: map[string]string{baseFile: "l_english:\nl_turkish:\n", gameFile: "l_english:\nl_french:\n"},
			want:    []loc.Language{"english", "french"},
		},
		{name: "none", want: []loc.Language{loc.BaseLanguage}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			installFolder := t.TempDir()
			for relativePath, text := range test.written {
				writeFile(t, installFolder, relativePath, text)
			}

			if got := ListLanguages(games[EU5], installFolder); !slices.Equal(got, test.want) {
				t.Errorf("ListLanguages() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestListDumpFolders(t *testing.T) {
	setEmptyHome(t)
	installFolder, userDataFolder := t.TempDir(), t.TempDir()
	writeUserDataFolder(t, installFolder, userDataFolder)

	got := ListDumpFolders(games[CK3], installFolder)

	want := []string{
		files.Join(userDataFolder, "logs"), files.Join(userDataFolder, "docs"), files.Join(userDataFolder, "logs/data_types"),
	}
	if !slices.Equal(got, want) {
		t.Errorf("ListDumpFolders() = %q, want %q", got, want)
	}
}

func TestResolveProgram(t *testing.T) {
	const executable, debugFlag = "binaries/game.exe", "-debug_mode"

	tests := []struct {
		name     string
		launcher string
		wantPath string
		wantArgs []string
	}{
		{name: "launcher_naming_nothing", launcher: `{}`, wantPath: executable, wantArgs: []string{debugFlag}},
		{
			name:     "launcher_program",
			launcher: `{"exePath": "../binaries/other.exe", "exeArgs": ["-skiplauncher"]}`,
			wantPath: "binaries/other.exe",
			wantArgs: []string{"-skiplauncher", debugFlag},
		},
		{
			name:     "launcher_arguments_only",
			launcher: `{"exeArgs": ["-skiplauncher"]}`,
			wantPath: executable,
			wantArgs: []string{"-skiplauncher", debugFlag},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			installFolder := t.TempDir()
			writeFile(t, installFolder, launcherFile, test.launcher)

			game := &Game{
				Executables: map[System]string{currentSystem(): executable}, DebugArgs: []string{debugFlag},
			}
			path, args, ok := ResolveProgram(game, installFolder)
			if want := files.Join(installFolder, test.wantPath); path != want || !slices.Equal(args, test.wantArgs) || !ok {
				t.Errorf("ResolveProgram() = %q, %q, %v, want %q, %q, true", path, args, ok, want, test.wantArgs)
			}
		})
	}
}

func TestResolveProgramNone(t *testing.T) {
	path, args, ok := ResolveProgram(&Game{}, t.TempDir())
	if path != "" || len(args) != 0 || ok {
		t.Errorf("ResolveProgram() of a game with no program for this system = %q, %q, %v, want none", path, args, ok)
	}
}

func TestFindSteamSharedLibrary(t *testing.T) {
	installFolder := t.TempDir()
	game := &Game{SteamSharedLibrary: map[System]string{currentSystem(): "binaries/steam_api"}}

	got, ok := FindSteamSharedLibrary(game, installFolder)
	if want := files.Join(installFolder, "binaries/steam_api"); got != want || !ok {
		t.Errorf("FindSteamSharedLibrary() = %q, %v, want %q, true", got, ok, want)
	}
}

func TestFindSteamSharedLibraryNone(t *testing.T) {
	got, ok := FindSteamSharedLibrary(&Game{}, t.TempDir())
	if got != "" || ok {
		t.Errorf("FindSteamSharedLibrary() of a game with none for this system = %q, %v, want none", got, ok)
	}
}

func TestReadChecksum(t *testing.T) {
	installFolder := t.TempDir()
	writeFile(t, installFolder, "binaries/checksum.txt", " 1a2b3c \n")

	if got := ReadChecksum(installFolder); got != "1a2b3c" {
		t.Errorf("ReadChecksum() = %q, want %q", got, "1a2b3c")
	}
}

func TestReadChecksumNone(t *testing.T) {
	if got := ReadChecksum(t.TempDir()); got != "" {
		t.Errorf("ReadChecksum() of an install with no checksum = %q, want none", got)
	}
}

func TestReadInstallUpdatedAt(t *testing.T) {
	binariesTime := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	laterTime := binariesTime.Add(72 * time.Hour)

	tests := []struct {
		name    string
		written map[string]time.Time
		want    time.Time
	}{
		{
			name: "binaries_over_newer_files",
			written: map[string]time.Time{
				"binaries/ck3.exe":                binariesTime,
				"launcher/launcher-settings.json": laterTime,
				"readme.txt":                      laterTime,
			},
			want: binariesTime,
		},
		{name: "no_binaries", written: map[string]time.Time{"readme.txt": binariesTime}, want: binariesTime},
		{name: "files_in_folders_only", written: map[string]time.Time{"launcher/launcher-settings.json": laterTime}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			installFolder := t.TempDir()
			for relativePath, written := range test.written {
				path := writeFile(t, installFolder, relativePath, "")
				if err := os.Chtimes(path, written, written); err != nil {
					t.Fatalf("set the time of %s: %v", path, err)
				}
			}

			if got := ReadInstallUpdatedAt(installFolder); !got.Equal(test.want) {
				t.Errorf("ReadInstallUpdatedAt() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestReadInstallUpdatedAtNoFolder(t *testing.T) {
	if got := ReadInstallUpdatedAt(""); !got.IsZero() {
		t.Errorf(`ReadInstallUpdatedAt("") = %v, want the zero time`, got)
	}
}

func TestListModFolders(t *testing.T) {
	setEmptyHome(t)
	storeFolder := stores[0].listFolders()[0]
	makeFolder(t, storeFolder)
	workshopFolder := filepath.Join(resolveLinks(t, storeFolder), "steamapps", "workshop", "content", "1158310")
	writeFile(t, workshopFolder, "2217/descriptor.mod", "")
	writeFile(t, workshopFolder, "3301/descriptor.mod", "")
	writeFile(t, workshopFolder, "readme.txt", "")

	installFolder, userDataFolder := t.TempDir(), t.TempDir()
	writeUserDataFolder(t, installFolder, userDataFolder)
	writeFile(t, userDataFolder, "mod/my_mod/descriptor.mod", "")
	writeFile(t, userDataFolder, "mod/my_mod.mod", "")

	got := ListModFolders(games[CK3], installFolder)

	want := []string{
		filepath.Join(userDataFolder, "mod", "my_mod"),
		filepath.Join(workshopFolder, "2217"), filepath.Join(workshopFolder, "3301"),
	}
	if !slices.Equal(got, want) {
		t.Errorf("ListModFolders() = %q, want %q", got, want)
	}
}

func TestIsInWorkshop(t *testing.T) {
	workshopFolder := filepath.Join(t.TempDir(), "steamapps", "workshop", "content", "1158310")

	tests := []struct {
		folder string
		want   bool
	}{
		{folder: filepath.Join(workshopFolder, "2217"), want: true},
		{folder: workshopFolder, want: false},
	}

	for _, test := range tests {
		if got := IsInWorkshop([]string{workshopFolder}, test.folder); got != test.want {
			t.Errorf("IsInWorkshop(%q, %q) = %v, want %v", workshopFolder, test.folder, got, test.want)
		}
	}
}

func TestStore_ListLibraries(t *testing.T) {
	storeFolder, library := t.TempDir(), t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(library, link); err != nil {
		t.Skipf("no link can be made here: %v", err)
	}

	t.Setenv("PMT_TEST_STORE", storeFolder)
	testStore := store{
		Folders:     map[System][]environmentFolder{currentSystem(): {{Variable: "PMT_TEST_STORE", RelativePath: "Steam"}}},
		LibraryList: "libraryfolders.vdf",
	}
	writeFile(t, filepath.Join(storeFolder, "Steam"), testStore.LibraryList, `"libraryfolders" { "1" { "path" "`+
		toVDF(link)+`" } "2" { "path" "`+toVDF(library)+`" } }`)

	got := testStore.listLibraries()
	want := []string{resolveLinks(t, filepath.Join(storeFolder, "Steam")), resolveLinks(t, library)}
	if !slices.Equal(got, want) {
		t.Errorf("listLibraries() of a list naming a library and a link to it = %q, want %q", got, want)
	}
}

func TestReadInstallState(t *testing.T) {
	tests := []struct {
		manifest string
		want     InstallState
	}{
		{manifest: `"StateFlags"		"4"`, want: InstallWhole},
		{manifest: `"StateFlags" "6"`, want: InstallUpdating},
		{manifest: `"StateFlags" "1028"`, want: InstallUpdating},
		{manifest: `"StateFlags" "36"`, want: InstallMissingFiles},
		{manifest: `"StateFlags" "132"`, want: InstallMissingFiles},
		{manifest: `"StateFlags" "292"`, want: InstallUpdating},
		{manifest: `"installdir" "Crusader Kings III"`, want: InstallMissingFiles},
	}

	for _, test := range tests {
		if got := readInstallState([]byte(test.manifest)); got != test.want {
			t.Errorf("readInstallState(%q) = %q, want %q", test.manifest, got, test.want)
		}
	}
}

func TestExpandLauncherFolder(t *testing.T) {
	documents, err := documentsFolder()
	if err != nil {
		t.Fatalf("find the Documents folder: %v", err)
	}

	got := expandLauncherFolder("%USER_DOCUMENTS%/Paradox Interactive/Crusader Kings III")
	if want := filepath.Join(documents, "Paradox Interactive", "Crusader Kings III"); got != want {
		t.Errorf("expandLauncherFolder() of a folder in %%USER_DOCUMENTS%% = %q, want %q", got, want)
	}
}

// setEmptyHome points every folder a store or the user's data is looked for in at a new empty
// folder, so that a test reads nothing of this computer's, and returns that folder.
func setEmptyHome(t *testing.T) string {
	t.Helper()

	home := t.TempDir()
	for _, store := range stores {
		for _, folders := range store.Folders {
			for _, folder := range folders {
				t.Setenv(folder.Variable, home)
			}
		}
	}

	// Windows is not asked to move Documents: it keeps a failed answer for the life of the process.
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")

	return home
}

// writeInstall writes Crusader Kings III's manifest into a library with the given state, and its
// install folder with the given launcher file.
func writeInstall(t *testing.T, library, stateFlags, launcher string) {
	t.Helper()

	writeFile(t, library, "steamapps/appmanifest_1158310.acf",
		`"AppState" { "appid" "1158310" `+stateFlags+` "installdir" "Crusader Kings III" }`)
	writeFile(t, library, "steamapps/common/Crusader Kings III/"+launcherFile, launcher)
}

// writeUserDataFolder writes an install's launcher file naming its user data folder.
func writeUserDataFolder(t *testing.T, installFolder, userDataFolder string) {
	t.Helper()

	writeFile(t, installFolder, launcherFile, toJSON(t, map[string]string{"gameDataPath": userDataFolder}))
}

func writeFile(t *testing.T, folder, relativePath, text string) string {
	t.Helper()

	path := files.Join(folder, relativePath)
	makeFolder(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}

	return path
}

func makeFolder(t *testing.T, folder string) {
	t.Helper()

	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatalf("make the folder %s: %v", folder, err)
	}
}

func toJSON(t *testing.T, value map[string]string) string {
	t.Helper()

	content, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("write %v as JSON: %v", value, err)
	}

	return string(content)
}

// resolveLinks returns a folder with its links resolved, as a store lists its libraries.
func resolveLinks(t *testing.T, folder string) string {
	t.Helper()

	resolved, err := filepath.EvalSymlinks(folder)
	if err != nil {
		t.Fatalf("resolve the links of %s: %v", folder, err)
	}

	return resolved
}

// toVDF returns a path as a library list writes it, each backslash twice.
func toVDF(path string) string {
	return strings.ReplaceAll(path, `\`, `\\`)
}

func isSameVersion(version, other Version) bool {
	return version.String() == other.String()
}
