package search

import (
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

const fixtureModID = "mod-a"

var startApp = sync.OnceValue(func() *application.App {
	return application.New(application.Options{})
})

func TestCollectText_RegexpAndWholeWord(t *testing.T) {
	include := "search_a.txt"
	_, wsp, _ := openService(t, func(folder string) {
		writeFile(t, folder, "common/search_a.txt",
			[]byte("add_gold = 1\nadd_gold_more = 2\n  Add_Gold = 3\ncafés café\n"))
	})
	ws, err := wsp.OpenWorkspace()
	if err != nil {
		t.Fatal(err)
	}

	whole := listHits(t, ws, TextSearch{Text: "add_gold", WholeWord: true, Include: include}, 1)
	if len(whole) != 2 || whole[0].Range.StartLine != 1 || whole[1].Range.StartLine != 3 {
		t.Fatalf("whole-word hits = %+v", whole)
	}

	if whole[1].Text != "  Add_Gold = 3" ||
		whole[1].Range.StartColumn != 3 ||
		whole[1].Range.EndColumn != 11 {
		t.Errorf("whole-word hit = %+v", whole[1])
	}

	regexpHits := listHits(t, ws, TextSearch{
		Text:      `add_gold\w*`,
		IsRegexp:  true,
		MatchCase: true,
		Include:   include,
	}, 1)
	if len(regexpHits) != 2 ||
		regexpHits[0].Range.StartLine != 1 ||
		regexpHits[1].Range.StartLine != 2 {
		t.Errorf("regexp hits = %+v", regexpHits)
	}

	accented := listHits(t, ws, TextSearch{Text: "café", WholeWord: true, Include: include}, 1)
	if len(accented) != 1 ||
		accented[0].Range.StartColumn != 7 ||
		accented[0].Range.EndColumn != 11 {
		t.Errorf("accented hits = %+v", accented)
	}
}

func TestCollectText_OpenBuffer(t *testing.T) {
	_, wsp, folder := openService(t, func(folder string) {
		writeFile(t, folder, "common/search_b.txt", []byte("on_disk = yes\n"))
	})
	ws, err := wsp.OpenWorkspace()
	if err != nil {
		t.Fatal(err)
	}

	ws.SetText(filepath.Join(folder, "common", "search_b.txt"), "in_editor = yes\n", "")

	hits := listHits(t, ws, TextSearch{Text: "in_editor", Include: "search_b.txt"}, 1)
	if len(hits) != 1 || hits[0].Text != "in_editor = yes" {
		t.Errorf("open buffer hits = %+v", hits)
	}
}

func TestService_ReplaceText_KeepsEncodingAndChangesOpenFile(t *testing.T) {
	service, wsp, folder := openService(t, func(folder string) {
		writeFile(t, folder, "common/closed.txt", []byte("caf\xe9 = 1\n"))
		writeFile(t, folder, "common/open.txt", []byte("caf\xe9 = 2\n"))
	})
	ws, err := wsp.OpenWorkspace()
	if err != nil {
		t.Fatal(err)
	}

	openPath := filepath.Join(folder, "common", "open.txt")
	ws.SetText(openPath, "café = 2\n", "")

	if count := replaceText(t, service, TextSearch{Text: "café"}, "thé$1"); count != 2 {
		t.Errorf("ReplaceText() = %d edits, want 2", count)
	}

	if content, _ := os.ReadFile(filepath.Join(folder, "common", "closed.txt")); string(content) != "th\xe9$1 = 1\n" {
		t.Errorf("closed.txt = %q", content)
	}

	if content, _ := os.ReadFile(openPath); string(content) != "th\xe9$1 = 2\n" {
		t.Errorf("open.txt = %q", content)
	}
}

func TestService_ReplaceText_CountsShownHits(t *testing.T) {
	service, wsp, folder := openService(t, func(folder string) {
		writeFile(t, folder, "common/empty.txt", []byte("ab\n"))
		writeFile(t, folder, "common/lines.txt", []byte("1\ny\n"))
		writeFile(t, folder, "common/crlf.txt", []byte("foo\r\n"))
	})
	empty := TextSearch{Text: "x*", IsRegexp: true, Include: "empty.txt"}
	for _, search := range []TextSearch{
		empty,
		{Text: `1\s+y`, IsRegexp: true, Include: "lines.txt"},
	} {
		if count := replaceText(t, service, search, "-"); count != 0 {
			t.Errorf("ReplaceText(%q) = %d edits, want 0", search.Text, count)
		}
	}

	for rel, want := range map[string]string{
		"empty.txt": "ab\n",
		"lines.txt": "1\ny\n",
		"crlf.txt":  "foo\r\n",
	} {
		if content, _ := os.ReadFile(filepath.Join(folder, "common", rel)); string(content) != want {
			t.Errorf("%s = %q, want %q", rel, content, want)
		}
	}

	ws, err := wsp.OpenWorkspace()
	if err != nil {
		t.Fatal(err)
	}

	search := TextSearch{Text: "foo$", IsRegexp: true, Include: "crlf.txt"}
	if hits := listHits(t, ws, search, 1); len(hits) != 1 || hits[0].Text != "foo" {
		t.Errorf("hits = %+v", hits)
	}

	if count := replaceText(t, service, search, "bar"); count != 1 {
		t.Errorf("ReplaceText(foo$) = %d edits, want 1", count)
	}

	if content, _ := os.ReadFile(filepath.Join(folder, "common", "crlf.txt")); string(content) != "bar\r\n" {
		t.Errorf("crlf.txt = %q, want %q", content, "bar\r\n")
	}
}

func TestService_SearchFiles(t *testing.T) {
	service, _, _ := openService(t, func(string) {})
	places := service.SearchFiles("EVENT", 1000)
	if len(places) < 2 || places[0].Origin != fixtureModID {
		t.Fatalf("SearchFiles(EVENT) = %+v", places)
	}

	vanilla := slices.IndexFunc(places, func(place workspace.Place) bool {
		return place.Origin == game.OriginVanilla
	})
	hasModAfterVanilla := vanilla >= 0 && slices.ContainsFunc(places[vanilla:], func(place workspace.Place) bool {
		return place.Origin == fixtureModID
	})
	if vanilla < 0 || hasModAfterVanilla {
		t.Errorf("vanilla index = %d, places = %+v", vanilla, places)
	}

	if shortList := service.SearchFiles("EVENT", 1); len(shortList) != 1 || shortList[0].Path != places[0].Path {
		t.Errorf("SearchFiles(EVENT, 1) = %+v", shortList)
	}

	filtered := service.SearchFiles("^m_events !v_events", 10)
	if len(filtered) != 1 || filtered[0].RelativePath != "events/m_events.txt" {
		t.Errorf("SearchFiles(^m_events !v_events) = %+v", filtered)
	}

	if none := service.SearchFiles("zzzzzz", 10); len(none) != 0 {
		t.Errorf("SearchFiles(zzzzzz) = %+v, want empty", none)
	}
}

func TestService_SearchLeavesOutDeletedFile(t *testing.T) {
	service, wsp, folder := openService(t, func(folder string) {
		writeFile(t, folder, "common/gone.txt", []byte("needle = 1\n"))
	})
	targetPath := filepath.Join(folder, "common", "gone.txt")
	offered := func() bool {
		return slices.ContainsFunc(service.SearchFiles("gone", 100), func(place workspace.Place) bool {
			return place.Path == targetPath
		})
	}
	if !offered() {
		t.Fatal("gone.txt was not offered before deletion")
	}

	if err := os.Remove(targetPath); err != nil {
		t.Fatal(err)
	}

	ws, err := wsp.OpenWorkspace()
	if err != nil {
		t.Fatal(err)
	}

	if err := ws.Rescan([]workspace.FileChange{{Path: targetPath, Deleted: true}}); err != nil {
		t.Fatal(err)
	}

	if offered() {
		t.Error("deleted file is still offered by SearchFiles")
	}

	ws, err = wsp.OpenWorkspace()
	if err != nil {
		t.Fatal(err)
	}

	search := TextSearch{Text: "needle"}
	if listed := listSearchedFiles(ws.Index, search); slices.ContainsFunc(listed, func(file game.File) bool {
		return file.Path == targetPath
	}) {
		t.Error("deleted file is still listed for text search")
	}

	if count := replaceText(t, service, search, "x"); count != 0 {
		t.Errorf("ReplaceText(deleted) = %d edits, want 0", count)
	}
}

// replaceText applies the edits of ReplaceText to the disk and returns how many there are.
func replaceText(t *testing.T, service *Service, search TextSearch, replacement string) int {
	t.Helper()

	edits, err := service.ReplaceText(search, replacement)
	if err != nil {
		t.Fatalf("finding the text to replace: %v", err)
	}

	if _, err := service.Workspace.EditFiles(edits); err != nil {
		t.Fatalf("replacing the text: %v", err)
	}

	count := 0
	for _, edit := range edits {
		count += len(edit.Edits)
	}

	return count
}

func resolveFixture(t *testing.T, parts ...string) string {
	t.Helper()

	folder, err := filepath.Abs(filepath.Join(append([]string{"..", "..", "internal", "testdata"}, parts...)...))
	if err != nil {
		t.Fatal(err)
	}

	return folder
}

func writeFile(t *testing.T, folder, rel string, content []byte) {
	t.Helper()

	target := filepath.Join(folder, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(target, content, 0o644); err != nil {
		t.Fatal(err)
	}
}

func openService(t *testing.T, prepare func(folder string)) (*Service, *workspace.Service, string) {
	t.Helper()

	startApp()
	folder := t.TempDir()
	if err := os.CopyFS(folder, os.DirFS(resolveFixture(t, "mods", "ck3"))); err != nil {
		t.Fatal(err)
	}

	prepare(folder)
	for _, variable := range []string{"APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_CACHE_HOME"} {
		t.Setenv(variable, t.TempDir())
	}

	config, err := app.OpenConfig()
	if err != nil {
		t.Fatal(err)
	}

	err = config.Update("", func(records *app.Config) error {
		records.Installs = []app.Install{{ID: "i1", Game: "ck3", Path: resolveFixture(t, "ck3")}}
		records.Workspaces = []app.Workspace{{
			ID:       "w1",
			Name:     "Test",
			Install:  "i1",
			Mods:     []app.Mod{{ID: fixtureModID, Folder: folder}},
			Language: "english",
		}}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	wsp := &workspace.Service{Config: config, Jobs: &app.Jobs{}, Build: "test"}
	wsp.Open("w1")
	t.Cleanup(func() { _ = wsp.ServiceShutdown() })
	if _, err := wsp.OpenWorkspace(); err != nil {
		t.Fatal(err)
	}

	return &Service{Workspace: wsp}, wsp, folder
}

func listHits(t *testing.T, ws *workspace.Workspace, search TextSearch, fileCount int) []workspace.Site {
	t.Helper()

	collected, _, err := CollectText(ws, search, maxHits, make(chan struct{}))
	if err != nil {
		t.Fatal(err)
	}

	if len(collected) != fileCount {
		t.Fatalf("CollectText(%+v) matched %d files, want %d", search, len(collected), fileCount)
	}

	var hits []workspace.Site
	for _, file := range collected {
		hits = append(hits, file.Hits...)
	}

	return hits
}
