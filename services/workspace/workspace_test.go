package workspace

import (
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/services/app"
)

const (
	ck3          = "ck3"
	vic3         = "vic3"
	eu5          = "eu5"
	fixtureModID = "mod-a"
)

var createApp = sync.OnceFunc(func() { application.New(application.Options{}) })

var warmStages = []string{"Reading your mods"}

func resolveFixture(t *testing.T, parts ...string) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join(append([]string{"..", "..", "internal", "testdata"}, parts...)...))
	if err != nil {
		t.Fatal(err)
	}

	return dir
}

func copyMod(t *testing.T, gameID string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(resolveFixture(t, "mods", gameID))); err != nil {
		t.Fatal(err)
	}

	return dir
}

func openConfig(t *testing.T, gameID, installPath string, mods ...app.Mod) *app.ConfigFile {
	t.Helper()
	createApp()
	for _, variable := range []string{"APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_CACHE_HOME"} {
		t.Setenv(variable, t.TempDir())
	}

	config, err := app.OpenConfig()
	if err != nil {
		t.Fatal(err)
	}

	err = config.Update("", func(records *app.Config) error {
		records.Installs = []app.Install{{ID: "i1", Game: gameID, Path: installPath}}
		records.Workspaces = []app.Workspace{{
			ID:       "w1",
			Name:     "Test",
			Install:  "i1",
			Mods:     mods,
			Language: "english",
		}}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return config
}

func listOpenStages(t *testing.T, config *app.ConfigFile) (*Workspace, []string, []string) {
	t.Helper()
	var stages, timings []string
	var stage string
	var started time.Time
	finish := func() {
		if stage != "" {
			timings = append(timings, fmt.Sprintf("%s %s", stage, time.Since(started).Round(time.Millisecond)))
		}
	}

	opening := time.Now()
	wsp := &Service{Config: config, Build: "test"}
	ws, err := wsp.openWorkspace("w1", func(next string, percent int) {
		if percent > 0 {
			return
		}

		finish()
		stage, started = next, time.Now()
		stages = append(stages, next)
	}, func([]FileChange) {})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(ws.Close)
	finish()

	return ws, stages, append(timings, fmt.Sprintf("open %s", time.Since(opening).Round(time.Millisecond)))
}

func openFixture(t *testing.T) (*Workspace, string) {
	t.Helper()
	dir := copyMod(t, ck3)
	config := openConfig(t, ck3, resolveFixture(t, ck3), app.Mod{ID: fixtureModID, Folder: dir})
	ws, _, _ := listOpenStages(t, config)

	return ws, dir
}

func TestOpenLoadsCachesOnSecondOpen(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "gone")
	config := openConfig(
		t,
		ck3,
		resolveFixture(t, ck3),
		app.Mod{ID: fixtureModID, Folder: copyMod(t, ck3)},
		app.Mod{ID: "mod-b", Folder: missing},
	)
	older := filepath.Join(config.Folders.Cache, ck3, "older")
	stray := filepath.Join(config.Folders.Cache, ck3, "stray.txt")
	if err := os.MkdirAll(older, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(stray, []byte("stray"), 0o644); err != nil {
		t.Fatal(err)
	}

	ws, stages, _ := listOpenStages(t, config)
	wantStages := []string{
		"Listing the game's files",
		"Reading the game's documentation",
		"Reading the game's files",
		"Indexing names",
		"Reading your mods",
	}
	if !slices.Equal(stages, wantStages) {
		t.Errorf("first open stages = %v, want %v", stages, wantStages)
	}

	dumpsAt := ws.Schema.Dumps.WrittenAt.Unix()
	checksum := game.ReadChecksum(resolveFixture(t, ck3))
	cacheName := fmt.Sprintf("%s-%s-%d-0-test", ws.Schema.Version, checksum, dumpsAt)
	folder := filepath.Join(config.Folders.Cache, ck3, cacheName)
	for _, name := range []string{schemaFile, indexFile} {
		if _, err := os.Stat(filepath.Join(folder, name)); err != nil {
			t.Errorf("missing cache %s: %v", name, err)
		}
	}

	if _, err := os.Stat(older); err == nil {
		t.Error("the cache of another version was kept")
	}

	if _, err := os.Stat(stray); err == nil {
		t.Error("a file beside the caches' folder was kept")
	}

	if len(ws.Order) != 2 || ws.Order[0].Descriptor.Name != "Fixture Mod" ||
		ws.Order[0].Broken || !ws.Order[1].Broken {
		t.Errorf("mods = %+v", ws.Order)
	}

	if len(ws.Index.Roots) != len(ws.Install.Roots)+1 || len(ws.Index.Files) <= len(ws.Install.Files) {
		t.Errorf("mod index has %d roots and %d files over install's %d and %d",
			len(ws.Index.Roots), len(ws.Index.Files), len(ws.Install.Roots), len(ws.Install.Files))
	}

	ws.Close()

	warm, stages, _ := listOpenStages(t, config)
	if !slices.Equal(stages, warmStages) {
		t.Errorf("second open stages = %v, want %v", stages, warmStages)
	}

	if len(warm.Install.Files) != len(ws.Install.Files) ||
		len(warm.Schema.Databases) != len(ws.Schema.Databases) {
		t.Error("the caches loaded another install")
	}
}

func TestOpenFailsOnUnknownRecords(t *testing.T) {
	config := openConfig(t, ck3, resolveFixture(t, ck3))
	wsp := &Service{Config: config, Build: "test"}
	if _, err := wsp.openWorkspace("w2", func(string, int) {}, func([]FileChange) {}); err == nil {
		t.Error("an unknown workspace opened")
	}

	err := config.Update("", func(records *app.Config) error {
		records.Workspaces[0].Install = "i2"

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := wsp.openWorkspace("w1", func(string, int) {}, func([]FileChange) {}); err == nil {
		t.Error("a workspace on an unknown install opened")
	}

	err = config.Update("", func(records *app.Config) error {
		records.Workspaces[0].Install = "i1"
		records.Installs[0].Game = "hoi4"

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := wsp.openWorkspace("w1", func(string, int) {}, func([]FileChange) {}); err == nil {
		t.Error("an unknown game opened")
	}
}

func TestLocateSaysWhereFileSits(t *testing.T) {
	ws, dir := openFixture(t)
	events := ws.Locate(filepath.Join(dir, "events", "m_events.txt"))
	if events.RelativePath != "events/m_events.txt" || events.Origin != fixtureModID ||
		events.Root != dir || events.ReadOnly || events.Database != "events" ||
		events.Format != game.FormatScript {
		t.Errorf("a mod's file = %+v", events.File)
	}

	vanilla := ws.Locate(filepath.Join(resolveFixture(t, ck3), "game", "events", "v_events.txt"))
	if vanilla.RelativePath != "events/v_events.txt" || vanilla.Origin != game.OriginVanilla ||
		!vanilla.ReadOnly {
		t.Errorf("a game's file = %+v", vanilla)
	}

	if fresh := ws.Locate(filepath.Join(dir, "events", "m_fresh.txt")); fresh.Root != dir {
		t.Errorf("a file the index lacks = %+v", fresh)
	}

	outside := ws.Locate(filepath.Join(t.TempDir(), "x.txt"))
	if outside.Root != "" || outside.RelativePath != "" || outside.FoldedPath == "" {
		t.Errorf("a path outside the roots = %+v", outside)
	}
}

func TestListRootsPutsModsBeforeGame(t *testing.T) {
	ws, dir := openFixture(t)
	want := []game.Root{
		{Folder: dir, Origin: fixtureModID},
		{Folder: filepath.Join(resolveFixture(t, ck3), "game"), Origin: game.OriginVanilla},
	}
	isRoot := func(place Place, root game.Root) bool {
		return place.Path == root.Folder && place.Origin == root.Origin
	}
	if roots := (&Service{state: ws.state}).ListRoots(); !slices.EqualFunc(roots, want, isRoot) {
		t.Errorf("roots = %v, want %v", roots, want)
	}
}

func TestLookupLocalizationPrefersReplaceFolder(t *testing.T) {
	ws, dir := openFixture(t)
	text, winner, ok := ws.LookupLocalization("v_key")
	if !ok || text != "Replaced text" || ws.Index.File(winner.Site).Origin != fixtureModID {
		t.Errorf("v_key = %q %v %v", text, winner, ok)
	}

	text, winner, ok = ws.LookupLocalization("v.1.t")
	if !ok || text != "Hello" || ws.Index.File(winner.Site).Origin != game.OriginVanilla {
		t.Errorf("v.1.t = %q %v %v", text, winner, ok)
	}

	french := *ws
	french.Language = "french"
	if text, _, ok = french.LookupLocalization("v_key"); !ok || text != "Replaced text" {
		t.Errorf("v_key in French = %q %v", text, ok)
	}

	if _, _, ok = ws.LookupLocalization("no_such_key"); ok {
		t.Error("a key nobody writes was found")
	}

	replacing := filepath.Join(dir, "localization", "english", "v_l_english.yml")
	if err := os.MkdirAll(filepath.Dir(replacing), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(replacing, []byte("l_english:\n other:0 \"Other\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := ws.Rescan([]FileChange{{Path: replacing}}); err != nil {
		t.Fatal(err)
	}

	if _, _, ok = ws.Current().LookupLocalization("v.1.t"); ok {
		t.Error("a localization entry of a replaced file was found")
	}
}

func TestLookupTitleReadsTitleKey(t *testing.T) {
	ws, _ := openFixture(t)
	for _, want := range []struct{ database, name, title string }{
		{"traits", "brave", "Brave"},
		{ws.Schema.Concepts, "v_concept", "Fixture concept"},
		{ws.Schema.Events, "v.1", "Hello"},
		{"on_actions", "on_birth", ""},
	} {
		site := findDefinition(t, ws.Index, want.database, want.name)
		if title := ws.LookupTitle(site); title != want.title {
			t.Errorf("LookupTitle(%s %s) = %q, want %q", want.database, want.name, title, want.title)
		}
	}
}

func findDefinition(t *testing.T, idx *index.Index, database, name string) index.Site {
	t.Helper()
	for _, site := range idx.ListDefinitions(database) {
		if idx.ToReference(site).Name == name {
			return site
		}
	}

	t.Fatalf("no definition %s in %s", name, database)

	return index.Site{}
}

func TestFindStatementFindsDefinition(t *testing.T) {
	ws, dir := openFixture(t)
	for _, name := range []string{"m.1", "v.1"} {
		site := findDefinition(t, ws.Index, "events", name)
		tree, statement, err := ws.FindStatement(site)
		if err != nil || tree.Text(tree.Statements[statement].Key) != name {
			t.Errorf("%s: statement %d, %v", name, statement, err)
		}
	}

	site := findDefinition(t, ws.Index, "traits", "bold")
	if err := os.Remove(filepath.Join(dir, "common", "traits", "m_traits.txt")); err != nil {
		t.Fatal(err)
	}

	if _, statement, err := ws.FindStatement(site); err == nil {
		t.Errorf("a missing file: statement %d, no error", statement)
	}
}

func TestLoadTreeUsesBufferThenCache(t *testing.T) {
	ws, dir := openFixture(t)
	path := filepath.Join(dir, "events", "m_events.txt")
	ws.SetText(path, "buffered = yes", "")
	tree, err := ws.LoadTree(path)
	if err != nil || tree.Src != "buffered = yes" {
		t.Fatalf("buffer's tree = %v, %v", tree, err)
	}

	ws.CloseBuffer(path)
	read, err := ws.LoadTree(path)
	if err != nil || read.Src == "buffered = yes" || !strings.HasPrefix(read.Src, "namespace = m") {
		t.Fatalf("tree of the file = %v, %v", read, err)
	}

	if again, _ := ws.LoadTree(path); again != read {
		t.Error("the file was parsed twice")
	}

	if _, err := ws.LoadTree(filepath.Join(dir, "events", "none.txt")); err == nil {
		t.Error("a missing file loaded")
	}
}

func TestRescanFollowsDisk(t *testing.T) {
	ws, dir := openFixture(t)
	ws.state.watcher.Close()
	before := ws
	fresh := filepath.Join(dir, "events", "m_fresh.txt")
	content := []byte("namespace = m\n\nm.9 = { type = character_event }\n")
	if err := os.WriteFile(fresh, content, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := ws.Rescan([]FileChange{{Path: fresh}}); err != nil {
		t.Fatal(err)
	}

	after := ws.Current()
	if after.Index == before.Index ||
		len(after.Index.ListDefinitions("events")) != len(before.Index.ListDefinitions("events"))+1 {
		t.Error("a new file added no definition")
	}

	if _, ok := before.Index.FindFile(fresh); ok {
		t.Error("the index snapshot held by an earlier request changed")
	}

	if position, ok := after.Index.FindFile(fresh); !ok || !after.Index.IsLoaded(position) {
		t.Error("a new file is not loaded")
	}

	copied := filepath.Join(dir, "events", "copied")
	for _, folder := range []string{"deep", ".hidden"} {
		if err := os.MkdirAll(filepath.Join(copied, folder), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(filepath.Join(copied, folder, "m_copied.txt"), []byte("x = 1"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := after.Rescan([]FileChange{{Path: copied}}); err != nil {
		t.Fatal(err)
	}

	latest := after.Current()
	if _, ok := latest.Index.FindFile(filepath.Join(copied, "deep", "m_copied.txt")); !ok {
		t.Error("a folder copied into the mod was not indexed")
	}

	if _, ok := latest.Index.FindFile(filepath.Join(copied, ".hidden", "m_copied.txt")); ok {
		t.Error("a file in a hidden folder was indexed")
	}

	vanillaPath := filepath.Join(resolveFixture(t, ck3), "game", "events", "v_events.txt")
	if err := latest.Rescan([]FileChange{{Path: vanillaPath}}); err != nil ||
		latest.Current().Index != latest.Index {
		t.Errorf("a file of the install changed the index: %v", err)
	}
}

func TestRescanDropsDeletedFiles(t *testing.T) {
	ws, dir := openFixture(t)
	ws.state.watcher.Close()
	fresh := filepath.Join(dir, "events", "m_fresh.txt")
	content := []byte("namespace = m\n\nm.9 = { type = character_event }\n")
	if err := os.WriteFile(fresh, content, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := ws.Rescan([]FileChange{{Path: fresh}}); err != nil {
		t.Fatal(err)
	}

	traits := filepath.Join(dir, "common", "traits")
	if err := os.RemoveAll(traits); err != nil {
		t.Fatal(err)
	}

	if err := ws.Rescan([]FileChange{{Path: traits, Deleted: true}}); err != nil {
		t.Fatal(err)
	}

	if _, ok := ws.Current().Index.FindFile(filepath.Join(traits, "m_traits.txt")); ok {
		t.Error("a deleted folder kept its file")
	}

	if err := os.Remove(fresh); err != nil {
		t.Fatal(err)
	}

	if err := ws.Rescan([]FileChange{{Path: fresh, Deleted: true}}); err != nil {
		t.Fatal(err)
	}

	if _, ok := ws.Current().Index.FindFile(fresh); ok {
		t.Error("a deleted file stayed in the index")
	}
}

func watchReports(t *testing.T, dir string) func() map[string][]bool {
	t.Helper()
	var mu sync.Mutex
	reports := map[string][]bool{}
	watcher, err := startWatcher([]string{dir}, func(changes []FileChange) {
		mu.Lock()
		defer mu.Unlock()
		for _, change := range changes {
			reports[change.Path] = append(reports[change.Path], change.Deleted)
		}
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(watcher.Close)

	return func() map[string][]bool {
		mu.Lock()
		defer mu.Unlock()

		return maps.Clone(reports)
	}
}

func writeFile(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("x = 1"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestStartWatcherReportsChangeOnce(t *testing.T) {
	dir := t.TempDir()
	reports := watchReports(t, dir)
	file := filepath.Join(dir, "a.txt")
	writeFile(t, file)
	writeFile(t, file)
	later := filepath.Join(dir, "later")
	if err := os.Mkdir(later, 0o755); err != nil {
		t.Fatal(err)
	}

	time.Sleep(500 * time.Millisecond)
	inside := filepath.Join(later, "b.txt")
	writeFile(t, inside)
	time.Sleep(500 * time.Millisecond)
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}

	time.Sleep(500 * time.Millisecond)
	if got := reports()[file]; !slices.Equal(got, []bool{false, true}) {
		t.Errorf("reports of a file written twice and removed = %v", got)
	}

	if got := reports()[inside]; len(got) != 1 || got[0] {
		t.Errorf("reports of a file in a folder made later = %v", got)
	}
}

func TestStartWatcherSkipsHiddenFolders(t *testing.T) {
	dir := t.TempDir()
	hidden, metadata := filepath.Join(dir, ".hidden"), filepath.Join(dir, ".metadata")
	for _, folder := range []string{hidden, metadata} {
		if err := os.Mkdir(folder, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	reports := watchReports(t, dir)
	hiddenLater := filepath.Join(dir, ".later")
	if err := os.Mkdir(hiddenLater, 0o755); err != nil {
		t.Fatal(err)
	}

	time.Sleep(500 * time.Millisecond)
	for _, folder := range []string{hidden, metadata, hiddenLater} {
		writeFile(t, filepath.Join(folder, "f.txt"))
	}

	time.Sleep(500 * time.Millisecond)
	got := reports()
	skipped := []string{
		hidden,
		hiddenLater,
		filepath.Join(hidden, "f.txt"),
		filepath.Join(hiddenLater, "f.txt"),
	}
	for _, path := range skipped {
		if len(got[path]) != 0 {
			t.Errorf("reports of %s, a hidden folder or a file in one = %v", path, got[path])
		}
	}

	if len(got[filepath.Join(metadata, "f.txt")]) != 1 {
		t.Errorf("reports of a file in .metadata = %v", got)
	}
}

func TestCreateModFolderMakesSkeleton(t *testing.T) {
	versions := map[string]string{ck3: "1.20.1.2", eu5: "build 12345"}
	supported := map[string]string{ck3: "1.20.*", eu5: ""}
	for _, gameID := range []string{ck3, eu5} {
		row := game.LookupGame(gameID)
		holder := filepath.Join(t.TempDir(), "mod")
		launcherDir := filepath.Join(t.TempDir(), "launcher")
		// EU5 reads mods from its launcher's mod folder alone, whatever Dir is.
		folder := filepath.Join(map[string]string{ck3: holder, eu5: launcherDir}[gameID], "my_new_mod")
		mod := NewMod{Name: "My New Mod", Dir: holder, Folders: row.ModFolderPaths()}
		written := madeFiles{launchers: map[string][]byte{}}
		resolved, err := resolveModFolder(row, launcherDir, versions[gameID], mod)
		if err != nil || resolved.Path != folder {
			t.Fatalf("%s: %q, %v", gameID, resolved.Path, err)
		}

		if err := written.createModFolder(row, resolved, mod); err != nil {
			t.Fatalf("%s: %v", gameID, err)
		}

		for _, rel := range row.ModFolderPaths() {
			if stat, err := os.Stat(files.Join(folder, rel)); err != nil || !stat.IsDir() {
				t.Errorf("%s: no folder %s", gameID, rel)
			}
		}

		read, err := game.ReadDescriptor(row, folder)
		if err != nil || read.Name != "My New Mod" || read.Version != "1.0" ||
			read.SupportedVersion != supported[gameID] ||
			read.Path != files.Join(folder, row.Descriptor) {
			t.Errorf("%s: descriptor %+v, %v", gameID, read, err)
		}

		launcher, err := os.ReadFile(filepath.Join(launcherDir, "my_new_mod.mod"))
		hasLauncher := err == nil
		if hasLauncher != (gameID == ck3) || (hasLauncher &&
			(!strings.Contains(string(launcher), `path="`+filepath.ToSlash(folder)+`"`) ||
				!strings.Contains(string(launcher), `supported_version="1.20.*"`))) {
			t.Errorf("%s: launcher file %q, %v", gameID, launcher, err)
		}

		if err := written.createModFolder(row, resolved, mod); err == nil {
			t.Errorf("%s: a folder that exists was made again", gameID)
		}
	}

	cases := map[string]string{
		"1.3.11":  "1.3.*",
		"1.20":    "1.20.*",
		"build 7": "",
		"1.x":     "",
		"":        "",
	}
	for version, want := range cases {
		if got := ToSupportedVersion(version); got != want {
			t.Errorf("ToSupportedVersion(%q) = %q, want %q", version, got, want)
		}
	}
}

func TestServiceReadsOpenWorkspace(t *testing.T) {
	config := openConfig(
		t, ck3, resolveFixture(t, ck3), app.Mod{ID: fixtureModID, Folder: copyMod(t, ck3)},
	)
	wsp := &Service{Config: config}
	if _, err := wsp.OpenWorkspace(); err == nil || wsp.State().Open ||
		wsp.ListRoots() != nil || wsp.Locate("x").Root != "" {
		t.Error("a service with no workspace answered")
	}

	ws, _, _ := listOpenStages(t, config)
	wsp.state = ws.state
	state := wsp.State()
	if !state.Open || state.ID != "w1" || state.Game.ID != ck3 ||
		len(wsp.ListMods()) != 1 || state.Install.ID != "i1" {
		t.Errorf("state = %+v", state)
	}

	modFolder := ws.Order[0].Folder
	children, err := wsp.ListFolder(modFolder)
	if err != nil || len(children) != 4 || !children[0].IsDir ||
		children[3].Name != "descriptor.mod" || children[3].IsDir {
		t.Errorf("mod entries = %+v, %v", children, err)
	}

	fonts := filepath.Join(resolveFixture(t, ck3), "game", "fonts")
	if children, err = wsp.ListFolder(fonts); err != nil || len(children) != 2 {
		t.Errorf("fonts with binaries hidden = %+v, %v", children, err)
	}

	err = config.Update("", func(records *app.Config) error {
		records.Settings = map[string]string{"code.hideBinaries": "false"}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if children, err = wsp.ListFolder(fonts); err != nil || len(children) != 3 {
		t.Errorf("fonts with binaries shown = %+v, %v", children, err)
	}

	read, err := wsp.Read(filepath.Join(modFolder, "events", "m_events.txt"))
	if err != nil || read.Place.Origin != fixtureModID ||
		!strings.HasPrefix(read.Text.Text, "namespace = m") {
		t.Errorf("read = %+v, %v", read.Place, err)
	}

	serve := func(path string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/?path="+url.QueryEscape(path), nil)
		wsp.ServeHTTP(recorder, request)

		return recorder
	}
	served := serve(filepath.Join(modFolder, "descriptor.mod"))
	if served.Code != http.StatusOK || !strings.Contains(served.Body.String(), "Fixture Mod") {
		t.Errorf("a mod's file = %d", served.Code)
	}

	tex := serve(filepath.Join(resolveFixture(t, ck3), "game", "gfx", "interface", "v_bg.dds"))
	if tex.Code != http.StatusOK || tex.Header().Get("Content-Type") != "image/png" ||
		!strings.HasPrefix(tex.Body.String(), "\x89PNG") {
		t.Errorf("a texture = %d %s", tex.Code, tex.Header().Get("Content-Type"))
	}

	if outside := serve(filepath.Join(t.TempDir(), "x.txt")); outside.Code != http.StatusForbidden {
		t.Errorf("a path outside the roots = %d", outside.Code)
	}
}

func TestServiceRefusesGameFiles(t *testing.T) {
	config := openConfig(
		t, ck3, resolveFixture(t, ck3), app.Mod{ID: fixtureModID, Folder: copyMod(t, ck3)},
	)
	ws, _, _ := listOpenStages(t, config)
	wsp := &Service{Config: config, state: ws.state}
	modFolder := ws.Order[0].Folder
	vanilla := filepath.Join(resolveFixture(t, ck3), "game", "events", "v_events.txt")
	mine := filepath.Join(modFolder, "events", "m_events.txt")
	_, writeErr := wsp.Write(vanilla, files.Text{})
	_, deleteErr := wsp.Delete(vanilla)
	_, deleteRootErr := wsp.Delete(filepath.Join(resolveFixture(t, ck3), "game"))
	refusals := map[string]error{
		"Write":         writeErr,
		"CreateFile":    wsp.CreateFile(filepath.Join(filepath.Dir(vanilla), "new.txt")),
		"Rename from":   wsp.Rename(vanilla, filepath.Join(modFolder, "moved.txt")),
		"Rename to":     wsp.Rename(mine, filepath.Join(filepath.Dir(vanilla), "moved.txt")),
		"Delete":        deleteErr,
		"Delete a root": deleteRootErr,
	}
	for method, err := range refusals {
		if err == nil || !strings.Contains(err.Error(), "game's own files") {
			t.Errorf("%s of the game's files = %v", method, err)
		}
	}

	for _, path := range []string{vanilla, mine} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("a refused change touched %s: %v", path, err)
		}
	}
}

func TestReorderModsRefusesRepeatedMod(t *testing.T) {
	config := openConfig(
		t,
		ck3,
		resolveFixture(t, ck3),
		app.Mod{ID: "a", Folder: copyMod(t, ck3)},
		app.Mod{ID: "b", Folder: copyMod(t, ck3)},
	)
	wsp := &Service{Config: config}
	for _, order := range [][]string{{"a", "a"}, {"a"}, {"a", "b", "c"}, {"a", "b", "b"}, nil} {
		if err := wsp.ReorderMods("w1", order); err == nil {
			t.Errorf("the order %v was accepted", order)
		}
	}

	if mods := config.Config().Workspaces[0].Mods; len(mods) != 2 || mods[0].ID != "a" || mods[1].ID != "b" {
		t.Errorf("a refused order changed the mods = %+v", mods)
	}
}

func TestResolveSlotFindsFreeSlot(t *testing.T) {
	var mods []app.Mod
	for number := 1; number <= 16; number++ {
		want := fmt.Sprintf("o%d", number)
		if slot := resolveSlot(mods); slot != want {
			t.Errorf("with %d mods slot = %s, want %s", len(mods), slot, want)
		}

		mods = append(mods, app.Mod{Color: want})
	}

	if slot := resolveSlot(mods); slot != "o1" {
		t.Errorf("with sixteen mods slot = %s, want o1", slot)
	}

	extra := slices.Concat(mods, []app.Mod{{Color: "#ff0000"}, {Color: "#00ff00"}})
	if slot := resolveSlot(extra); slot != "o3" {
		t.Errorf("with eighteen mods slot = %s, want o3", slot)
	}

	if slot := resolveSlot([]app.Mod{{Color: "o1"}, {Color: "#123456"}, {Color: "o3"}}); slot != "o2" {
		t.Errorf("with a gap slot = %s, want o2", slot)
	}
}

func TestOpenInstalls(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping real-install gate in short mode")
	}

	for _, gameID := range []string{ck3, vic3, eu5} {
		t.Run(gameID, func(t *testing.T) {
			variable := "PMT_TEST_INSTALL_" + strings.ToUpper(gameID)
			install := os.Getenv(variable)
			if install == "" {
				t.Skipf("%s is not set", variable)
			}

			mod := app.Mod{ID: fixtureModID, Folder: resolveFixture(t, "mods", gameID)}
			config := openConfig(t, gameID, install, mod)
			cold, stages, timings := listOpenStages(t, config)
			t.Logf("cold open: stages %v, times %v", stages, timings)
			for _, root := range cold.Install.Roots {
				t.Logf("install root %s (%s)", root.Folder, root.Origin)
			}

			t.Logf("cold: install index %d files, mod index %d files",
				len(cold.Install.Files), len(cold.Index.Files))
			cold.Close()

			warm, stages, timings := listOpenStages(t, config)
			t.Logf("warm open: stages %v, times %v", stages, timings)
			t.Logf("warm: install index %d files, mod index %d files",
				len(warm.Install.Files), len(warm.Index.Files))
			if !slices.Equal(stages, warmStages) || len(warm.Install.Files) != len(cold.Install.Files) {
				t.Errorf("the warm open scanned %v and holds %d files", stages, len(warm.Install.Files))
			}
		})
	}
}

func TestRowsReadInstalls(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping real-install gate in short mode")
	}

	for _, gameID := range []string{ck3, vic3, eu5} {
		t.Run(gameID, func(t *testing.T) {
			variable := "PMT_TEST_INSTALL_" + strings.ToUpper(gameID)
			install := os.Getenv(variable)
			if install == "" {
				t.Skipf("%s is not set", variable)
			}

			ws, _, _ := listOpenStages(t, openConfig(t, gameID, install))
			databases := slices.Sorted(maps.Keys(ws.Schema.Databases))
			checkPictures := func(dbName string, rows []facts.Picture, kind lang.PictureKind) {
				for _, pic := range rows {
					shows := func(site index.Site) bool {
						return slices.ContainsFunc(ws.listPicturePaths(site, pic, kind), func(rowPath string) bool {
							_, ok := ws.Index.FindIcon(ws.Schema, ws.Index.ToReference(site).Database, rowPath)

							return ok
						})
					}
					reads := func(database string) bool {
						return (dbName == "" || dbName == database) &&
							slices.ContainsFunc(ws.Index.ListDefinitions(database), shows)
					}
					if !slices.ContainsFunc(databases, reads) {
						t.Errorf("picture %+v of %s reads nothing", pic, dbName)
					}
				}
			}

			for _, dbName := range databases {
				db := ws.Schema.Databases[dbName]
				checkPictures(dbName, db.Facts.Picture, lang.PictureIcon)
				checkPictures(dbName, db.Facts.Silhouette, lang.PictureIcon)
				checkPictures(dbName, db.Facts.Painting, lang.PicturePainting)
			}

			checkPictures("", ws.Schema.DefaultPictures, lang.PictureIcon)

			loaded, err := facts.LoadGame(gameID)
			if err != nil {
				t.Fatal(err)
			}

			// The schema also holds patterns counted in vanilla, many of them of another language.
			for _, db := range loaded.Databases {
				for _, tmpl := range slices.Concat(db.Item.TitleKey, db.Item.DescriptionKey) {
					written := func(site index.Site) bool {
						key := ws.Index.ToReference(site).Name
						for _, spelled := range []string{key, strings.ToUpper(key)} {
							if _, _, ok := ws.LookupLocalization(strings.ReplaceAll(tmpl, "*", spelled)); ok {
								return true
							}
						}

						return false
					}
					reads := func(database string) bool {
						return (db.Name == "*" || db.Name == database) &&
							slices.ContainsFunc(ws.Index.ListDefinitions(database), written)
					}
					if !slices.ContainsFunc(databases, reads) {
						t.Errorf("key pattern %s of %s reads nothing", tmpl, db.Name)
					}
				}
			}

			verifyFactsDatabasesExist(t, gameID, ws.Game, ws.Schema)
		})
	}
}

func verifyFactsDatabasesExist(
	t *testing.T, gameID string, info *game.Game, built *lang.Schema,
) {
	t.Helper()
	loaded, err := facts.LoadGame(gameID)
	if err != nil {
		t.Fatal(err)
	}

	seen := make(map[string]bool)
	for _, chain := range info.EventPainting.Chains {
		for _, step := range chain.Steps {
			if step.Names != "" {
				seen[step.Names] = true
			}
		}
	}

	isBacked := func(name string) bool {
		owner := built.Databases[name]
		if owner == nil {
			return false
		}

		if len(owner.Files) > 0 || owner.IsDynamic() || slices.Contains(lang.DumpDatabases, name) {
			return true
		}

		switch name {
		case lang.DefinesDatabase, lang.GUITypesDatabase, lang.GUITemplatesDatabase,
			lang.EventNamespacesDatabase, lang.ConstantsDatabase,
			"character_db", "dynasty_manager":
			return true
		}

		return false
	}
	check := func(db, where string) {
		if db == "" || db == lang.LocalizationDatabase || db == lang.FilesDatabase || seen[db] {
			return
		}

		seen[db] = true
		if !isBacked(db) {
			t.Errorf("%s: facts name unknown database %q (in %s)", gameID, db, where)
		}
	}
	checkType := func(tp facts.Type, where string) {
		for _, term := range tp.Terms {
			check(term.Database, where)
		}
	}
	checkFields := func(fields facts.FieldMap, where string) {
		for _, f := range fields {
			if db, ok := strings.CutPrefix(f.Name, "key from "); ok {
				check(db, where)
			}

			checkType(f.Item, where+"."+f.Name)
		}
	}

	for _, section := range []facts.Ordered[facts.Entry]{
		loaded.Script.Conditionals, loaded.Script.LogicalOperators, loaded.Script.ControlFlow,
		loaded.Script.Effects, loaded.Script.Triggers, loaded.Script.EventTargets,
		loaded.Script.WidgetProperties,
	} {
		for _, item := range section {
			checkType(item.Item.Accepts, item.Name)
			checkFields(item.Item.Fields, item.Name)
		}
	}

	for _, item := range loaded.Script.Iterators {
		checkType(item.Item.Accepts, item.Name)
		checkFields(item.Item.Fields, item.Name)
	}

	for _, item := range loaded.Script.DataFunctions {
		for _, arg := range item.Item.Accepts {
			checkType(arg, item.Name)
		}
	}

	for _, blk := range loaded.Types.Blocks {
		checkType(blk.Item.Accepts, blk.Name)
		checkFields(blk.Item.Fields, blk.Name)
	}

	for _, db := range loaded.Databases {
		if db.Name == "*" {
			continue
		}

		checkType(db.Item.Accepts, db.Name)
		checkFields(db.Item.Fields, db.Name)
		for _, target := range db.Item.Key.Databases {
			check(target, db.Name+".key")
		}

		check(db.Item.SecondKeysOf, db.Name+".second_keys_of")
		for _, rel := range db.Item.Relations {
			for _, target := range rel.Item.Targets {
				check(target, db.Name+".relations."+rel.Name)
			}
		}
	}
}
