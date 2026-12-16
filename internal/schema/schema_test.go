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
			"add_gold - Adds gold\nSupported Scopes: character\n\n--------------------\n\n" +
			"if - Runs its effects where its limit holds\nSupported Scopes: none\n"),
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
	cost = 10
}
craven = {
	category = personality
	potential = { is_adult = no }
	cost = {
		value = 10
		if = {
			limit = { is_adult = yes }
			add = 5
		}
	}
}
`)
	writeFile(t, folder, "localization/english/traits_l_english.yml",
		"l_english:\n trait_brave: \"Brave\"\n trait_craven: \"Craven\"\n")
	writeFile(t, folder, "gfx/interface/icons/traits/brave.dds", "")
	writeFile(t, folder, "gfx/interface/icons/traits/craven.dds", "")

	got, err := Build(game, "1.0", dumps, listFiles(t, folder), t.TempDir())
	if err != nil {
		t.Fatalf("Build() returned an error: %v", err)
	}

	want := &Database{
		Key:   "traits",
		Value: ValueModifiers,
		Fields: map[string]*Field{
			"category":  {Key: "category", Value: "categories", Source: SourceVanilla},
			"potential": {Key: "potential", OutputScopes: []string{"character"}, Value: ValueTriggers, Source: SourceVanilla},
			"on_gain":   {Key: "on_gain", OutputScopes: []string{"character"}, Value: ValueEffects, Source: SourceVanilla},
			"cost": {
				Key:    "cost",
				Value:  ValueNumber,
				Fields: map[string]*Field{"value": {Key: "value", Value: ValueNumber, Source: SourceVanilla}},
				Source: SourceVanilla,
			},
		},
		Source:     SourcePMT,
		Folder:     "common/traits",
		TakenAs:    "tracks",
		TitleKey:   "trait_%s",
		Icon:       "gfx/interface/icons/traits/%s.dds",
		WinnerRule: "last",
	}
	if diff := cmp.Diff(want, got.Databases["traits"]); diff != "" {
		t.Errorf("Build() of two traits, their titles, their icons and a cost written as a number and as a "+
			"block gave the database traits (-want +got):\n%s", diff)
	}
}

func TestBuild_ReadCache(t *testing.T) {
	game, _ := install.LookupGame(install.CK3)
	folder, cacheFolder := t.TempDir(), t.TempDir()
	writeFile(t, folder, "common/traits/00_traits.txt", "brave = { cost = 10 }\ncraven = { cost = 5 }\n")
	first, err := Build(game, "1.0", nil, listFiles(t, folder), cacheFolder)
	if err != nil {
		t.Fatalf("the first Build() returned an error: %v", err)
	}

	// A version's files do not change, so a file that did is how to tell a read from a build.
	writeFile(t, folder, "common/traits/00_traits.txt", "brave = { weight = 10 }\ncraven = { weight = 5 }\n")
	tests := []struct {
		version string
		want    string
	}{
		{version: "1.0", want: "cost"},
		{version: "1.1", want: "weight"},
	}

	for _, test := range tests {
		got, err := Build(game, test.version, nil, listFiles(t, folder), cacheFolder)
		if err != nil {
			t.Fatalf("Build() of version %s returned an error: %v", test.version, err)
		}

		if got.Databases["traits"].Fields[test.want] == nil {
			t.Errorf("Build() of version %s gave traits no field %q", test.version, test.want)
		}
		if same := got.Hash == first.Hash; same != (test.version == first.Version) {
			t.Errorf("Build() of version %s gave the hash of version %s: %t", test.version, first.Version, same)
		}
	}
}

func TestSchema_FindFileDefinition(t *testing.T) {
	gameSchema := &Schema{Databases: map[string]*Database{
		"event_window_widgets": {Key: "event_window_widgets", Folder: "gui/event_window_widgets", KeyedBy: KeyedByFile},
		"gui_types":            {Key: "gui_types", Folder: "gui", Subfolders: true},
	}}

	database, key, ok := gameSchema.FindFileDefinition("gui/event_window_widgets/feast.gui")
	if !ok || database.Key != "event_window_widgets" || key != "feast" {
		t.Errorf("FindFileDefinition() of a widget's file = %+v, %q, %t, want event_window_widgets, \"feast\", true", database, key, ok)
	}

	if database, key, ok := gameSchema.FindFileDefinition("gui/hud.gui"); ok {
		t.Errorf("FindFileDefinition(\"gui/hud.gui\") = %+v, %q, true, want false", database, key)
	}
}

func TestSchema_IsScope(t *testing.T) {
	gameSchema := &Schema{Databases: map[string]*Database{
		EventTargets: {Key: EventTargets, Definitions: map[string]*Field{
			"capital": {Key: "capital", OutputScopes: []string{"province"}},
			"liege":   {Key: "liege", OutputScopes: []string{"character"}},
			"prev":    {Key: "prev"},
		}},
	}}
	field := &Field{Key: "any_vassal", OutputScopes: []string{"character"}}

	tests := []struct {
		value string
		want  bool
	}{
		{value: "liege", want: true},
		{value: "PREV", want: true},
		{value: "capital"},
		{value: "brave"},
	}

	for _, test := range tests {
		if got := gameSchema.IsScope(field, test.value); got != test.want {
			t.Errorf("IsScope(%+v, %q) = %t, want %t", *field, test.value, got, test.want)
		}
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
