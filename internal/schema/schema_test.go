package schema

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
)

func TestBuild(t *testing.T) {
	game, _ := install.LookupGame(install.CK3)
	dumps := map[string][]byte{
		"effects.log": []byte("Effect Documentation:\n\n--------------------\n\n" +
			"add_gold - Adds gold\nSupported Scopes: character\n"),
		"triggers.log": []byte("Trigger Documentation:\n\n--------------------\n\n" +
			"is_adult - Is the character an adult\nTraits: yes/no\nSupported Scopes: character\n"),
	}

	folder := t.TempDir()
	writeFile(t, folder, "common/categories/00_categories.txt", "personality = { }\n")
	writeFile(t, folder, "common/traits/00_traits.txt", `
brave = {
	category = personality
	potential = { is_adult = yes }
	on_gain = { add_gold = 5 }
}
craven = {
	category = personality
	potential = { is_adult = no }
}
`)
	writeFile(t, folder, "localization/english/traits_l_english.yml",
		"l_english:\n trait_brave: \"Brave\"\n trait_craven: \"Craven\"\n")
	writeFile(t, folder, "gfx/interface/icons/traits/brave.dds", "")
	writeFile(t, folder, "gfx/interface/icons/traits/craven.dds", "")

	got, err := Build(game, "1.0", dumps, listFiles(t, folder))
	if err != nil {
		t.Fatalf("Build() returned an error: %v", err)
	}

	want := &Database{
		Key: "common/traits",
		Fields: map[string]*Field{
			"category":  {Key: "category", Value: "common/categories", Source: SourceVanilla},
			"potential": {Key: "potential", OutputScopes: []string{"character"}, Value: ValueTriggers, Source: SourceVanilla},
			"on_gain":   {Key: "on_gain", OutputScopes: []string{"character"}, Value: ValueEffects, Source: SourceVanilla},
		},
		Folder:   "common/traits",
		TitleKey: "trait_%s",
		Icon:     "gfx/interface/icons/traits/%s.dds",
	}
	if diff := cmp.Diff(want, got.Databases["common/traits"]); diff != "" {
		t.Errorf("Build() of two traits, their titles and their icons gave the database common/traits "+
			"(-want +got):\n%s", diff)
	}
}

func writeFile(t *testing.T, folder, relativePath, text string) {
	t.Helper()

	filePath := filepath.Join(folder, filepath.FromSlash(relativePath))
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		t.Fatalf("write %s: %v", relativePath, err)
	}

	if err := os.WriteFile(filePath, []byte(text), 0o644); err != nil {
		t.Fatalf("write %s: %v", relativePath, err)
	}
}

func listFiles(t *testing.T, folder string) []files.File {
	t.Helper()

	list, err := files.Walk(files.Root{Folder: folder, Origin: files.OriginVanilla})
	if err != nil {
		t.Fatalf("list the files of %s: %v", folder, err)
	}

	return list
}
