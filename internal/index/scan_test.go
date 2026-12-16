package index

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/loc"
)

func TestScan(t *testing.T) {
	gameSchema, folder := makeMod(t)
	mounts := mountMod(t, folder)

	tests := []struct {
		languages []loc.Language
		want      []string
	}{
		{want: []string{traitsPath, eventsPath, localizationPath, otherLocalizationPath}},
		{languages: []loc.Language{loc.BaseLanguage}, want: []string{traitsPath, eventsPath, localizationPath}},
	}

	for _, test := range tests {
		index := Scan(gameSchema, mounts, 0, ScanOptions{Languages: test.languages, CacheFolder: t.TempDir()})

		var got []string
		for _, file := range index.Files {
			got = append(got, file.RelativePath)
		}

		if !slices.Equal(got, test.want) {
			t.Errorf("Scan() of the languages %q read %q, want %q", test.languages, got, test.want)
		}
	}
}

func TestScan_ReadCache(t *testing.T) {
	gameSchema, folder := makeMod(t)
	writeFile(t, folder, "events/binary.txt", "a\x00b")
	cacheFolder := t.TempDir()

	// Each scan but the first has the cache the one before it left.
	tests := []struct {
		name  string
		setup func()
	}{
		{name: "no_cache", setup: func() {}},
		{name: "nothing_changed", setup: func() {}},
		{name: "file_changed", setup: func() { writeFile(t, folder, traitsPath, "brave = { }\nshy = { opposites = { brave } }\n") }},
		{name: "file_added", setup: func() { writeFile(t, folder, "common/traits/01_traits.txt", "calm = { }\n") }},
		{name: "file_gone", setup: func() { deletePath(t, folder, eventsPath) }},
		{name: "cache_broken", setup: func() {
			paths, _ := filepath.Glob(filepath.Join(cacheFolder, "*"))
			for _, path := range paths {
				writeFile(t, "", path, "broken")
			}
		}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			test.setup()
			mounts := mountMod(t, folder)
			got := listByFile(Scan(gameSchema, mounts, 0, ScanOptions{CacheFolder: cacheFolder}))
			want := listByFile(Scan(gameSchema, mounts, 0, ScanOptions{CacheFolder: t.TempDir()}))
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("Scan() against one with no cache (-want +got):\n%s", diff)
			}
		})
	}
}

func TestScan_ReadChangedOnly(t *testing.T) {
	gameSchema, folder := makeMod(t)
	cacheFolder := t.TempDir()
	path := filepath.Join(folder, traitsPath)
	before := time.Unix(1_000_000_000, 0)
	after := before.Add(time.Second)

	// Each scan but the first has the cache the one before it left.
	tests := []struct {
		text      string
		changedAt time.Time
		wantKey   string
	}{
		{text: "calm = { }\n", changedAt: before, wantKey: "calm"},
		{text: "just = { }\n", changedAt: before, wantKey: "calm"},
		{text: "just = { }\n", changedAt: after, wantKey: "just"},
		{text: "lustful = { }\n", changedAt: after, wantKey: "lustful"},
	}

	for _, test := range tests {
		writeFile(t, folder, traitsPath, test.text)
		if err := os.Chtimes(path, test.changedAt, test.changedAt); err != nil {
			t.Fatalf("set the time of %s: %v", traitsPath, err)
		}

		index := Scan(gameSchema, mountMod(t, folder), 0, ScanOptions{CacheFolder: cacheFolder})
		got, want := listWritten(index.ListDefinitions("traits")), []string{"defines traits " + test.wantKey + " 1"}
		if !slices.Equal(got, want) {
			t.Errorf("Scan() once the file holds %q, changed at %s, gave %q, want %q", test.text, test.changedAt, got, want)
		}
	}
}

func TestIndex_Rescan(t *testing.T) {
	gameSchema, folder := makeMod(t)
	index := Scan(gameSchema, mountMod(t, folder), 0, ScanOptions{CacheFolder: t.TempDir()})
	before := listByFile(index)

	writeFile(t, folder, traitsPath, "brave = { }\nshy = { opposites = { brave } }\n")
	writeFile(t, folder, "common/new/traits.txt", "calm = { }\n")
	writeFile(t, folder, "events/feast/more.txt", "namespace = more\nmore.1 = { }\n")
	deletePath(t, folder, "localization/french")
	deletePath(t, folder, eventsPath)

	var changes []files.FileChange
	for _, relativePath := range []string{traitsPath, "common/new", "events", "events/feast", "localization/french"} {
		changes = append(changes, files.FileChange{Path: files.Join(folder, relativePath)})
	}

	changes = append(changes, files.FileChange{Path: files.Join(t.TempDir(), "elsewhere.txt")})
	got := listByFile(index.Rescan(gameSchema, changes))
	want := listByFile(Scan(gameSchema, mountMod(t, folder), 0, ScanOptions{CacheFolder: t.TempDir()}))
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Rescan() against a scan of the changed mod (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(before, listByFile(index)); diff != "" {
		t.Errorf("Rescan() changed the index it was called on (-want +got):\n%s", diff)
	}
}

// listByFile returns the occurrences of each file of an index, by the file's relative path.
func listByFile(index *Index) map[string][]document.Occurrence {
	occurrences := map[string][]document.Occurrence{}
	for _, file := range index.Files {
		occurrences[file.RelativePath] = index.ListFileOccurrences(file)
	}

	return occurrences
}
