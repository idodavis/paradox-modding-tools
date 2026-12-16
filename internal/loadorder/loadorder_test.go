package loadorder

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"paradox-modding-tools/internal/document"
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

func TestLoadOrder_Refresh(t *testing.T) {
	l := makeLoadOrder(t, install.CK3,
		map[string]string{traitsPath: "brave = { }\ncraven = { opposites = { brave } }\n"},
		map[string]string{"common/traits/a.txt": "calm = { opposites = { brave } }\n", "common/traits/b.txt": "cold = { }\n"},
	)
	folder := l.Mounts.Roots[1].Folder
	file := findFirst(t, l, "common/traits/a.txt")

	typed := map[string]*document.Document{file.FoldedPath: walkText(l, file, "warm = { opposites = { brave } }\n")}
	writeFile(t, folder, "common/traits/a.txt", "saved = { }\n")
	writeFile(t, folder, "common/traits/c.txt", "just = { opposites = { brave } }\n")
	if err := os.Remove(filepath.Join(folder, "common/traits/b.txt")); err != nil {
		t.Fatalf("delete a file of the mod: %v", err)
	}

	changes := []files.FileChange{{Path: folder}}
	tests := []struct {
		name           string
		refreshed      *LoadOrder
		wantKeys       []string
		wantReferences []string
	}{
		{
			name: "nothing", refreshed: l.Refresh(nil, nil),
			wantKeys: []string{"brave", "calm", "cold", "craven"}, wantReferences: []string{"craven", "calm"},
		},
		{
			name: "typed", refreshed: l.Refresh(nil, typed),
			wantKeys: []string{"brave", "cold", "craven", "warm"}, wantReferences: []string{"craven", "warm"},
		},
		{
			name: "on_disk", refreshed: l.Refresh(changes, nil),
			wantKeys: []string{"brave", "craven", "just", "saved"}, wantReferences: []string{"craven", "just"},
		},
		{
			name: "typed_over_the_disk", refreshed: l.Refresh(changes, typed),
			wantKeys: []string{"brave", "craven", "just", "warm"}, wantReferences: []string{"craven", "warm", "just"},
		},
		{
			name: "closed", refreshed: l.Refresh(changes, typed).Refresh(nil, nil),
			wantKeys: []string{"brave", "craven", "just", "saved"}, wantReferences: []string{"craven", "just"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var keys, references []string
			for _, definition := range test.refreshed.List("traits") {
				keys = append(keys, definition.Key)
			}

			for _, reference := range test.refreshed.ListReferences("traits", "brave", "") {
				references = append(references, reference.Definition.Key)
			}

			if !slices.Equal(keys, test.wantKeys) {
				t.Errorf("Refresh() gives the traits %q, want %q", keys, test.wantKeys)
			}
			if !slices.Equal(references, test.wantReferences) {
				t.Errorf("Refresh() has brave referred to in %q, want %q", references, test.wantReferences)
			}
		})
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
	options := BuildOptions{Game: game}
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

		writeFile(t, folder, relativePath, text)
	}

	return folder
}

func writeFile(t *testing.T, folder, relativePath, text string) {
	t.Helper()

	if err := files.WriteContent(filepath.Join(folder, relativePath), []byte(text)); err != nil {
		t.Fatalf("write %s: %v", relativePath, err)
	}
}
