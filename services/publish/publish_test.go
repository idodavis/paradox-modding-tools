package publish

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/wailsapp/wails/v3/pkg/application"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/fetch"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

const (
	fixtureModID   = "mod-a"
	descriptionRel = ".workshop/description.bbcode"
	changedRel     = "changed.txt"
	extraRel       = "extra.txt"
	goneRel        = "gone.txt"
	sameRel        = "same.txt"
)

var appOnce sync.Once

func TestService_ReadListing(t *testing.T) {
	dir := copyFixture(t, "mods", "ck3")
	svc := openService(
		t, resolveFixture(t, "ck3"),
		app.Mod{ID: fixtureModID, Folder: dir, WorkshopID: "1234"},
	)

	empty, err := svc.ReadListing(fixtureModID, "")
	if err != nil {
		t.Fatalf("ReadListing() empty: %v", err)
	}

	if empty.Description != "" || empty.Changelog != "" {
		t.Errorf(
			"ReadListing() empty = description %q, changelog %q; want both empty",
			empty.Description, empty.Changelog,
		)
	}

	if empty.Previews == nil || empty.Tags == nil || empty.DLC == nil {
		t.Errorf("ReadListing() empty = %+v, want non-nil slices", empty)
	}

	writeFiles(t, dir, map[string]string{
		descriptionRel:                  "[h1]Fixture[/h1]\n",
		".workshop/changelog.bbcode":    "[b]Fixed[/b]",
		".workshop/previews/b.png":      "b",
		".workshop/previews/a.png":      "a",
		".workshop/previews/videos.txt": "https://youtu.be/abc\n",
		".workshop/dlc.txt":             "1303183\n2071470\n",
	})

	listing, err := svc.ReadListing(fixtureModID, "")
	if err != nil {
		t.Fatalf("ReadListing() populated: %v", err)
	}

	if listing.WorkshopID != "1234" || listing.Title != "Fixture Mod" {
		t.Errorf(
			"ReadListing() = item %q titled %q, want %q titled %q",
			listing.WorkshopID, listing.Title, "1234", "Fixture Mod",
		)
	}

	if listing.Description != "[h1]Fixture[/h1]\n" || listing.Changelog != "[b]Fixed[/b]" {
		t.Errorf(
			"ReadListing() = description %q, changelog %q; want %q, %q",
			listing.Description, listing.Changelog, "[h1]Fixture[/h1]\n", "[b]Fixed[/b]",
		)
	}

	wantPreviews := []Preview{
		{Path: files.Join(dir, ".workshop/previews/a.png"), Kind: previewImage, Bytes: 1},
		{Path: files.Join(dir, ".workshop/previews/b.png"), Kind: previewImage, Bytes: 1},
		{Kind: previewVideo, URL: "https://youtu.be/abc", Video: "abc"},
	}
	if !slices.Equal(listing.Previews, wantPreviews) {
		t.Errorf("ReadListing() Previews = %+v, want %+v", listing.Previews, wantPreviews)
	}

	wantDLC := []string{"1303183", "2071470"}
	if !slices.Equal(listing.DLC, wantDLC) {
		t.Errorf("ReadListing() DLC = %v, want %v", listing.DLC, wantDLC)
	}
}

func TestService_WriteListing(t *testing.T) {
	dir := copyFixture(t, "mods", "ck3")
	svc := openService(t, resolveFixture(t, "ck3"), app.Mod{ID: fixtureModID, Folder: dir})

	listing, err := svc.ReadListing(fixtureModID, "")
	if err != nil {
		t.Fatalf("ReadListing() initial: %v", err)
	}

	listing.Title = "Renamed"
	listing.Tags = []string{"Balance", "Historical"}
	listing.Description = "[h1]New[/h1]\n"
	listing.Changelog = "[b]New[/b]"
	listing.DLC = []string{"1303183"}

	if err := svc.WriteListing(fixtureModID, "", listing); err != nil {
		t.Fatalf("WriteListing(): %v", err)
	}

	got, err := svc.ReadListing(fixtureModID, "")
	if err != nil {
		t.Fatalf("ReadListing() after write: %v", err)
	}

	if diff := cmp.Diff(listing, got); diff != "" {
		t.Errorf("ReadListing() after WriteListing() mismatch (-want +got):\n%s", diff)
	}
}

func TestService_ListUpload(t *testing.T) {
	dir := copyFixture(t, "mods", "ck3")
	writeFiles(t, dir, map[string]string{
		".hidden":                     "",
		".gitignore":                  "*.log\n",
		".workshop-ignore":            "secret/\n*.psd\n",
		"notes.log":                   "",
		".git/config":                 "",
		".metadata/metadata.json":     "{}",
		".workshop/previews/p.png":    "p",
		descriptionRel:                "text",
		"secret/key.txt":              "",
		"art/logo.psd":                "",
		"common/mod_things/extra.txt": "x",
	})
	svc := openService(t, resolveFixture(t, "ck3"), app.Mod{ID: fixtureModID, Folder: dir})

	upload, err := svc.ListUpload(fixtureModID, "")
	if err != nil {
		t.Fatalf("ListUpload(): %v", err)
	}

	wantExcluded := []string{
		".gitignore", ".hidden", ".workshop-ignore", "art/logo.psd", "notes.log", "secret/key.txt",
	}
	gotExcluded := slices.Sorted(maps.Keys(upload.Excluded))
	if !slices.Equal(gotExcluded, wantExcluded) {
		t.Errorf("ListUpload() Excluded = %v, want %v", gotExcluded, wantExcluded)
	}

	sent := make(map[string]bool, len(upload.Files))
	for _, file := range upload.Files {
		sent[file.RelativePath] = true
	}

	for _, rel := range []string{".metadata/metadata.json", "descriptor.mod", "common/mod_things/extra.txt"} {
		if !sent[rel] {
			t.Errorf("ListUpload() omitted %q, want included", rel)
		}
	}

	for _, rel := range []string{".git/config", descriptionRel, ".workshop/previews/p.png"} {
		if sent[rel] {
			t.Errorf("ListUpload() included %q, want omitted", rel)
		}
	}

	if upload.Bytes <= 0 {
		t.Errorf("ListUpload() Bytes = %d, want > 0", upload.Bytes)
	}
}

func TestService_CompareFiles(t *testing.T) {
	dir := copyFixture(t, "mods", "ck3")
	svc := openService(t, resolveFixture(t, "ck3"), app.Mod{ID: fixtureModID, Folder: dir})

	ws, _, err := svc.findMod(fixtureModID)
	if err != nil {
		t.Fatalf("findMod(): %v", err)
	}

	writeFiles(t, dir, map[string]string{sameRel: "1", changedRel: "2\n", extraRel: "3"})
	upload := Upload{Files: []game.File{
		{Path: filepath.Join(dir, sameRel), RelativePath: sameRel},
		{Path: filepath.Join(dir, changedRel), RelativePath: changedRel},
		{Path: filepath.Join(dir, extraRel), RelativePath: extraRel},
	}}
	src := uploadArchive{files: os.DirFS(dir), root: dir}
	hashes := buildHashes(src, upload.Files)

	steamFolder := t.TempDir()
	writeFiles(t, steamFolder, map[string]string{
		"descriptor.mod": "version=\"0.9\"\n",
		changedRel:       "old\n",
		goneRel:          "x",
	})
	snapshotPath := resolveSnapshotPath(svc.Workspace.Config.Folders.Cache, "1")
	err = app.WriteJSON(snapshotPath, Snapshot{
		WorkshopID: "1",
		Folder:     steamFolder,
		Files:      map[string]string{sameRel: hashes[sameRel], changedRel: "old", goneRel: "x"},
	})
	if err != nil {
		t.Fatalf("WriteJSON(snapshot): %v", err)
	}

	got, err := svc.compareFiles(ws, nil, Listing{WorkshopID: "1", Version: "1.0"}, src, upload)
	if err != nil {
		t.Fatalf("compareFiles(): %v", err)
	}

	want := []Difference{
		{Field: "version", Status: "changed", Before: "0.9", After: "1.0"},
		{Field: "file", RelativePath: changedRel, Status: "changed", Gained: 1, Lost: 1},
		{Field: "file", RelativePath: extraRel, Status: "added", Gained: 1},
		{Field: "file", RelativePath: goneRel, Status: "removed", Lost: 1},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("compareFiles() mismatch (-want +got):\n%s", diff)
	}

	if status := toComparisonStatus(Comparison{Files: got}); status != statusChanged {
		t.Errorf("toComparisonStatus() = %q, want %q", status, statusChanged)
	}
}

func TestService_ListDLC(t *testing.T) {
	install := copyFixture(t, "ck3")
	writeFiles(t, install, map[string]string{
		"game/dlc/dlc003_fp1/dlc003.dlc":      "name = \"The Northern Lords\"\nsteam_id = \"1303183\"\n",
		"game/dlc/dlc004_ep1/dlc004.dlc":      "name = \"No Id\"\n",
		"game/dlc/D008_phoenix/D008.dlc.json": "\xef\xbb\xbf{\"name\": \"d008\", \"localizable_name\": \"dlc_phoenix\", \"steam_id\": 3699010}",
		"game/dlc/D009_zero/D009.dlc.json":    "{\"name\": \"d009\", \"steam_id\": 0}",
		"game/dlc/D010_plain/D010.dlc.json":   "{\"name\": \"d010\", \"localizable_name\": \"missing\", \"steam_id\": \"42\"}",
		"game/dlc/D011_nothing/other.txt":     "",
		"game/localization/english/dlc_l_english.yml": "\xef\xbb\xbfl_english:\n" +
			" dlc_phoenix:0 \"Fate of the Phoenix\"\n",
	})
	dir := copyFixture(t, "mods", "ck3")
	svc := openService(t, install, app.Mod{ID: fixtureModID, Folder: dir})

	got, err := svc.ListDLC()
	if err != nil {
		t.Fatalf("ListDLC(): %v", err)
	}

	want := []DLC{
		{ID: "3699010", Name: "Fate of the Phoenix"},
		{ID: "42", Name: "d010"},
		{ID: "1303183", Name: "The Northern Lords"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("ListDLC() = %+v, want %+v", got, want)
	}
}

func resolveFixture(t *testing.T, parts ...string) string {
	t.Helper()

	rel := filepath.Join(append([]string{"..", "..", "internal", "testdata"}, parts...)...)
	dir, err := filepath.Abs(rel)
	if err != nil {
		t.Fatalf("resolve fixture: %v", err)
	}

	return dir
}

func copyFixture(t *testing.T, parts ...string) string {
	t.Helper()

	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(resolveFixture(t, parts...))); err != nil {
		t.Fatalf("copy fixture: %v", err)
	}

	return dir
}

func writeFiles(t *testing.T, dir string, texts map[string]string) {
	t.Helper()

	for rel, text := range texts {
		file := files.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", file, err)
		}

		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatalf("write %s: %v", file, err)
		}
	}
}

func openService(t *testing.T, install string, mods ...app.Mod) *Service {
	t.Helper()

	appOnce.Do(func() { application.New(application.Options{}) })
	for _, variable := range []string{"APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_CACHE_HOME"} {
		t.Setenv(variable, t.TempDir())
	}

	config, err := app.OpenConfig()
	if err != nil {
		t.Fatalf("OpenConfig(): %v", err)
	}

	err = config.Update("", func(records *app.Config) error {
		records.Installs = []app.Install{{ID: "i1", Game: "ck3", Path: install}}
		records.Workspaces = []app.Workspace{
			{ID: "w1", Name: "Test", Install: "i1", Mods: mods, Language: "english"},
		}

		return nil
	})
	if err != nil {
		t.Fatalf("config.Update(): %v", err)
	}

	// Pre-populate cached Steam tags so ReadListing never reaches the network.
	kept := Tags{Categories: []string{"Balance"}, Versions: []string{}}
	if err := app.WriteJSON(resolveTagsPath(config.Folders.Cache, 1158310), kept); err != nil {
		t.Fatalf("WriteJSON(tags): %v", err)
	}

	wsp := &workspace.Service{Config: config, Jobs: &app.Jobs{}, Build: "test"}
	wsp.Open("w1")
	t.Cleanup(func() { _ = wsp.ServiceShutdown() })
	if _, err := wsp.OpenWorkspace(); err != nil {
		t.Fatalf("OpenWorkspace(): %v", err)
	}

	return &Service{Workspace: wsp, Fetch: fetch.New(config.Folders.Cache)}
}
