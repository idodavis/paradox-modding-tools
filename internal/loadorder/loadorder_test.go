package loadorder

import (
	"path/filepath"
	"slices"
	"testing"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/schema"
)

// The origins of the mods makeLoadOrder makes, in load order.
const (
	firstMod = "first"
	lastMod  = "last"
)

// The files several tests of the package write.
const (
	traitsPath       = "common/traits/00_traits.txt"
	eventsPath       = "events/feast.txt"
	localizationPath = "localization/english/mod_l_english.yml"
)

func TestBuild(t *testing.T) {
	l := makeLoadOrder(t, install.CK3,
		map[string]string{"common/traits/b.txt": "", "common/traits/below/a.txt": ""},
		map[string]string{"common/traits/a.txt": ""},
	)

	if want := []loc.Language{loc.BaseLanguage}; !slices.Equal(l.Languages, want) {
		t.Errorf("Build() has the languages %q, want %q", l.Languages, want)
	}

	var got []string
	for rank := range int32(len(l.ranks)) {
		got = append(got, l.Mounts.Files[slices.Index(l.ranks, rank)].RelativePath)
	}

	want := []string{"common/traits/a.txt", "common/traits/b.txt", "common/traits/below/a.txt"}
	if !slices.Equal(got, want) {
		t.Errorf("Build() ranks the files as %q, want %q", got, want)
	}
}

func TestLoadOrder_Filter(t *testing.T) {
	l := makeLoadOrder(t, install.CK3,
		map[string]string{traitsPath: "brave = { index = 1 }\n"},
		map[string]string{"common/traits/first.txt": "brave = { index = 2 }\n"},
		map[string]string{"common/traits/last.txt": "brave = { index = 3 }\n"},
	)

	tests := []struct {
		origins []string
		want    []string
	}{
		{origins: nil, want: []string{files.OriginVanilla}},
		{origins: []string{firstMod}, want: []string{files.OriginVanilla, firstMod}},
		{origins: []string{firstMod, lastMod}, want: []string{files.OriginVanilla, firstMod, lastMod}},
	}

	for _, test := range tests {
		var got []string
		for _, found := range l.Filter(test.origins).listCopies("traits", "brave") {
			got = append(got, found.Origin)
		}

		if !slices.Equal(got, test.want) {
			t.Errorf("Filter(%q) has the copies of %q, want %q", test.origins, got, test.want)
		}
	}
}

func TestLoadOrder_ListDependencies(t *testing.T) {
	l := &LoadOrder{BuildOptions: BuildOptions{Mods: []Mod{
		{Origin: "base"},
		{Origin: "middle", Dependencies: []string{"base", "top"}},
		{Origin: "top", Dependencies: []string{"middle", "gone"}},
	}}}

	tests := []struct {
		origin string
		want   []string
	}{
		{origin: "base"},
		{origin: "top", want: []string{"base", "middle"}},
		{origin: "gone"},
	}

	for _, test := range tests {
		if got := l.ListDependencies(test.origin); !slices.Equal(got, test.want) {
			t.Errorf("ListDependencies(%q) = %q, want %q", test.origin, got, test.want)
		}
	}
}

// makeLoadOrder writes the files of a game and of up to two mods, each by its relative path, and
// returns their load order. The game writes no dumps.
func makeLoadOrder(t *testing.T, id install.ID, vanilla map[string]string, mods ...map[string]string) *LoadOrder {
	t.Helper()

	game, _ := install.LookupGame(id)
	vanillaRoot := files.Root{Folder: writeFiles(t, vanilla), Origin: files.OriginVanilla, Stages: game.Stages}
	options := BuildOptions{}
	mounts, err := files.Mount([]files.Root{vanillaRoot})
	if err != nil {
		t.Fatalf("mount the game: %v", err)
	}

	options.Schema, err = schema.Build(game, "1.0", nil, mounts.Files, t.TempDir())
	if err != nil {
		t.Fatalf("build the schema: %v", err)
	}

	var modRoots []files.Root
	for position, written := range mods {
		origin := []string{firstMod, lastMod}[position]
		modRoots = append(modRoots, files.Root{Folder: writeFiles(t, written), Origin: origin, Stages: game.Stages})
		options.Mods = append(options.Mods, Mod{Origin: origin, Name: "The " + origin + " mod"})
	}

	options.Mounts, err = mounts.Mount(modRoots)
	if err != nil {
		t.Fatalf("mount the mods: %v", err)
	}

	for root := range options.Mounts.Roots {
		scanned := index.Scan(options.Schema, options.Mounts, root, index.ScanOptions{CacheFolder: t.TempDir()})
		options.Indexes = append(options.Indexes, scanned)
	}

	return Build(options)
}

// writeFiles writes files by their relative paths below a new folder, and returns it. A
// localization file gets its byte order mark.
func writeFiles(t *testing.T, written map[string]string) string {
	t.Helper()

	folder := t.TempDir()
	for relativePath, text := range written {
		if files.Classify(relativePath) == files.FormatLocalization {
			text = "\xEF\xBB\xBF" + text
		}

		if err := files.WriteContent(filepath.Join(folder, relativePath), []byte(text)); err != nil {
			t.Fatalf("write %s: %v", relativePath, err)
		}
	}

	return folder
}
