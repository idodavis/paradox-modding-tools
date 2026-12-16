package index

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/schema"
)

// The files of the mod that the tests of the package scan.
const (
	traitsPath            = "common/traits/00_traits.txt"
	eventsPath            = "events/feast.txt"
	localizationPath      = "localization/english/mod_l_english.yml"
	otherLocalizationPath = "localization/french/mod_l_french.yml"
)

func TestIndex_Filter(t *testing.T) {
	gameSchema, folder := makeMod(t)
	index := Scan(gameSchema, mountMod(t, folder), 0, ScanOptions{CacheFolder: t.TempDir()})

	filtered := index.Filter(func(file File) bool { return file.RelativePath != traitsPath })
	if got := filtered.ListDefinitions("traits"); got != nil {
		t.Errorf("ListDefinitions(%q) once their file is left out = %+v, want none", "traits", got)
	}
	if got := filtered.ListOccurrences("traits", "brave"); got != nil {
		t.Errorf("ListOccurrences(%q, %q) once their file is left out = %+v, want none", "traits", "brave", got)
	}

	want := []string{"defines events feast.1 2"}
	if got := listWritten(filtered.ListOccurrences("events", "feast.1")); !slices.Equal(got, want) {
		t.Errorf("ListOccurrences(%q, %q) of a file that is kept = %q, want %q", "events", "feast.1", got, want)
	}
	if got := index.ListDefinitions("traits"); len(got) != 2 {
		t.Errorf("Filter() left the index it was called on with the traits %+v, want two", got)
	}
	if index.Filter(func(File) bool { return true }) != index {
		t.Error("Filter() that every file fits returned another index, want the same")
	}
}

func TestIndex_ListOccurrences(t *testing.T) {
	gameSchema, folder := makeMod(t)
	index := Scan(gameSchema, mountMod(t, folder), 0, ScanOptions{CacheFolder: t.TempDir()})

	tests := []struct {
		database string
		key      string
		roles    []string
		want     []string
	}{
		{database: "traits", key: "brave", want: []string{"defines traits brave 1", "refers traits brave 5"}},
		{database: "traits", key: "brave", roles: []string{document.RoleRefers}, want: []string{"refers traits brave 5"}},
		{database: "events", key: "feast.1", want: []string{"defines events feast.1 2"}},
		{database: "events", key: "brave"},
		{database: "traits", key: "missing"},
		{database: "missing", key: "craven"},
	}

	for _, test := range tests {
		if got := listWritten(index.ListOccurrences(test.database, test.key, test.roles...)); !slices.Equal(got, test.want) {
			t.Errorf("ListOccurrences(%q, %q, %q) = %q, want %q", test.database, test.key, test.roles, got, test.want)
		}
	}
}

func TestIndex_ListOccurrencesAnyCase(t *testing.T) {
	gameSchema, folder := makeMod(t)
	gameSchema.Databases["traits"].AnyCase = true
	writeFile(t, folder, traitsPath, "Brave = { }\ncraven = { opposites = { BRAVE } }\n")
	writeFile(t, folder, localizationPath, "\xEF\xBB\xBFl_english:\n Brave: \"Brave\"\n")
	options := ScanOptions{CacheFolder: t.TempDir()}

	// The second scan reads the first one's cache.
	for range 2 {
		index := Scan(gameSchema, mountMod(t, folder), 0, options)
		want := []string{"defines traits Brave 1", "refers traits BRAVE 2"}
		if got := listWritten(index.ListOccurrences("traits", "brave")); !slices.Equal(got, want) {
			t.Errorf("ListOccurrences(%q, %q) = %q, want %q", "traits", "brave", got, want)
		}

		if got := index.ListOccurrences(schema.ValueLocalization, "brave"); got != nil {
			t.Errorf("ListOccurrences(%q, %q) = %+v, want none", schema.ValueLocalization, "brave", got)
		}
		if got := index.ListOccurrences(schema.ValueLocalization, "Brave"); len(got) != 1 {
			t.Errorf("ListOccurrences(%q, %q) = %+v, want one", schema.ValueLocalization, "Brave", got)
		}
	}
}

func TestIndex_ListDefinitions(t *testing.T) {
	gameSchema, folder := makeMod(t)
	index := Scan(gameSchema, mountMod(t, folder), 0, ScanOptions{CacheFolder: t.TempDir()})

	want := []string{"defines traits brave 1", "defines traits craven 4"}
	if got := listWritten(index.ListDefinitions("traits")); !slices.Equal(got, want) {
		t.Errorf("ListDefinitions(%q) = %q, want %q", "traits", got, want)
	}
	if got := index.ListDefinitions("missing"); got != nil {
		t.Errorf("ListDefinitions(%q) = %+v, want none", "missing", got)
	}
}

func TestIndex_ListFileOccurrences(t *testing.T) {
	gameSchema, folder := makeMod(t)
	writeFile(t, folder, "common/scripted_effects/a.txt", "gift = { give = $AMOUNT$ to = $TARGET|root$ }\n")
	index := Scan(gameSchema, mountMod(t, folder), 0, ScanOptions{CacheFolder: t.TempDir()})

	for _, file := range index.Files {
		text, err := files.ReadText(file.Path)
		if err != nil {
			t.Fatalf("read %s: %v", file.RelativePath, err)
		}

		want := document.Walk(gameSchema, file.File, text).Occurrences
		if diff := cmp.Diff(want, index.ListFileOccurrences(file)); diff != "" {
			t.Errorf("ListFileOccurrences() of %s against the walk's (-want +got):\n%s", file.RelativePath, diff)
		}
	}
}

func TestIndex_ListHeld(t *testing.T) {
	gameSchema, folder := makeMod(t)
	index := Scan(gameSchema, mountMod(t, folder), 0, ScanOptions{CacheFolder: t.TempDir()})
	defining := index.ListDefinitions("traits")[0]

	want := []string{"refers traits craven 2"}
	if got := listWritten(index.ListHeld(defining)); !slices.Equal(got, want) {
		t.Errorf("ListHeld() of brave = %q, want %q", got, want)
	}

	defining.Site.Path = filepath.Join(t.TempDir(), "elsewhere.txt")
	if got := index.ListHeld(defining); got != nil {
		t.Errorf("ListHeld() of a definition in another root = %+v, want none", got)
	}
}

func TestIndex_FindHolder(t *testing.T) {
	gameSchema, folder := makeMod(t)
	index := Scan(gameSchema, mountMod(t, folder), 0, ScanOptions{CacheFolder: t.TempDir()})
	occurrences := index.ListOccurrences("traits", "brave")

	want := index.ListDefinitions("traits")[1]
	if holder, ok := index.FindHolder(occurrences[1]); !ok || !cmp.Equal(holder, want) {
		t.Errorf("FindHolder() of a reference craven holds = %+v, %t, want %+v, true", holder, ok, want)
	}
	if holder, ok := index.FindHolder(occurrences[0]); ok {
		t.Errorf("FindHolder() of a definition written in none = %+v, true, want false", holder)
	}
}

func TestIndex_FindFile(t *testing.T) {
	gameSchema, folder := makeMod(t)
	index := Scan(gameSchema, mountMod(t, folder), 0, ScanOptions{CacheFolder: t.TempDir()})

	if file, ok := index.FindFile(traitsPath); !ok || file.RelativePath != traitsPath {
		t.Errorf("FindFile(%q) = %+v, %t, want the file, true", traitsPath, file, ok)
	}
	if file, ok := index.FindFile("common/traits/missing.txt"); ok {
		t.Errorf("FindFile() of a path with no file = %+v, true, want false", file)
	}
}

// makeMod writes a mod of two traits, an event and their localization, and returns the schema of a
// game that has the same files, and the mod's folder.
func makeMod(t *testing.T) (*schema.Schema, string) {
	t.Helper()

	folder := t.TempDir()
	writeFile(t, folder, traitsPath, "brave = {\n\topposites = { craven }\n}\ncraven = {\n\topposites = { brave }\n}\n")
	writeFile(t, folder, eventsPath, "namespace = feast\nfeast.1 = { type = character_event }\n")
	writeFile(t, folder, localizationPath, "\xEF\xBB\xBFl_english:\n trait_brave: \"Brave\"\n trait_craven: \"Craven\"\n")
	writeFile(t, folder, otherLocalizationPath, "\xEF\xBB\xBFl_french:\n trait_brave: \"Courageux\"\n")
	writeFile(t, folder, "README.md", "A mod.\n")

	game, _ := install.LookupGame(install.CK3)
	gameSchema, err := schema.Build(game, "1.0", nil, mountMod(t, folder).Files, t.TempDir())
	if err != nil {
		t.Fatalf("build the schema: %v", err)
	}

	return gameSchema, folder
}

func mountMod(t *testing.T, folder string) *files.Mounts {
	t.Helper()

	mounts, err := files.Mount([]files.Root{{Folder: folder, Origin: "mod"}})
	if err != nil {
		t.Fatalf("mount the mod: %v", err)
	}

	return mounts
}

func writeFile(t *testing.T, folder, relativePath, text string) {
	t.Helper()

	if err := files.WriteContent(filepath.Join(folder, relativePath), []byte(text)); err != nil {
		t.Fatalf("write %s: %v", relativePath, err)
	}
}

func deletePath(t *testing.T, folder, relativePath string) {
	t.Helper()

	if err := os.RemoveAll(filepath.Join(folder, relativePath)); err != nil {
		t.Fatalf("delete %s: %v", relativePath, err)
	}
}

// listWritten returns each occurrence as its role, its database, its key and its line.
func listWritten(occurrences []document.Occurrence) []string {
	var written []string
	for _, occurrence := range occurrences {
		written = append(written, fmt.Sprintf("%s %s %s %d",
			occurrence.Role, occurrence.Database, occurrence.Key, occurrence.Site.Range.StartLine))
	}

	return written
}
