package schema

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/jomini"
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
		Source:        SourcePMT,
		Label:         "traits",
		SingularLabel: "trait",
		IconName:      "i-lucide-flag",
		Folder:        "common/traits",
		TakenAs:       "tracks",
		GroupField:    "category",
		TitleKey:      "trait_%s",
		Icon:          "gfx/interface/icons/traits/%s.dds",
		WinnerRule:    "last",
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

func TestSchema_FindOwnDatabase(t *testing.T) {
	gameSchema := &Schema{Databases: map[string]*Database{
		"events":       {Key: "events", Folder: "events", Subfolders: true},
		"traits":       {Key: "traits", Folder: "common/traits"},
		"trait_groups": {Key: "trait_groups", Folder: "common/traits", KeyedBy: "group"},
		"province":     {Key: "province", File: "map_data/definition.csv"},
	}}

	tests := []struct {
		relativePath string
		want         string
	}{
		{relativePath: "common/traits/00_traits.txt", want: "traits"},
		{relativePath: "events/feasts/feast.txt", want: "events"},
		{relativePath: "map_data/definition.csv", want: "province"},
		{relativePath: "common/traits/below/00_traits.txt"},
		{relativePath: "map_data/default.map"},
	}

	for _, test := range tests {
		got, ok := gameSchema.FindOwnDatabase(test.relativePath)
		if ok != (test.want != "") || ok && got.Key != test.want {
			t.Errorf("FindOwnDatabase(%q) = %+v, %t, want %q", test.relativePath, got, ok, test.want)
		}
	}
}

func TestSchema_FindSetupDatabase(t *testing.T) {
	gameSchema := &Schema{Databases: map[string]*Database{
		"setup":     {Key: "setup", Folder: "setup", Subfolders: true, ReadBy: "bookmarks"},
		"countries": {Key: "countries", Folder: "setup/countries"},
	}}

	tests := []struct {
		relativePath string
		want         bool
	}{
		{relativePath: "setup/1337/02_core.txt", want: true},
		{relativePath: "setup/countries/france.txt"},
		{relativePath: "common/bookmarks/00_bookmarks.txt"},
	}

	for _, test := range tests {
		if database, got := gameSchema.FindSetupDatabase(test.relativePath); got != test.want {
			t.Errorf("FindSetupDatabase(%q) = %+v, %t, want %t", test.relativePath, database, got, test.want)
		}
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

func TestSchema_ListDataCallKeys(t *testing.T) {
	gameSchema := &Schema{Databases: map[string]*Database{
		DataTypes: {Key: DataTypes, Definitions: map[string]*Field{
			GlobalDataType: {Key: GlobalDataType, Fields: map[string]*Field{
				"Concept": {Key: "Concept", Value: "game_concepts"},
				"Concat":  {Key: "Concat"},
			}},
		}},
		"game_concepts": {Key: "game_concepts"},
	}}

	tests := []struct {
		text string
		want []string
	}{
		{text: "Concept('culture', 'people')", want: []string{"culture"}},
		{text: "Concat(Concept('culture', 'people'), 'faith')", want: []string{"culture"}},
		{text: "Concept('a culture', 'people')"},
		{text: "Concept(GetName, 'people')"},
		{text: "Concept"},
	}

	for _, test := range tests {
		dataCall, ok := jomini.ParseDataCall(test.text, 0)
		if !ok {
			t.Fatalf("ParseDataCall(%q) parsed nothing", test.text)
		}

		var got []string
		for _, key := range gameSchema.ListDataCallKeys(dataCall) {
			got = append(got, test.text[key.Start:key.End])
		}

		if !slices.Equal(got, test.want) {
			t.Errorf("ListDataCallKeys(%q) = %q, want %q", test.text, got, test.want)
		}
	}
}

func TestSchema_ListStarKeyMatches(t *testing.T) {
	gameSchema := &Schema{Databases: map[string]*Database{
		"alias":         {Key: "alias", TakenAs: "game_concepts", Texts: []string{"%s_icon"}},
		"game_concepts": {Key: "game_concepts", Texts: []string{"%s_icon"}},
		"geographic_regions": {
			Key: "geographic_regions", KeyPrefix: "geographic_region_", Triggers: []string{"any_state_in_%s"},
		},
		"scripted_lists":    {Key: "scripted_lists", Triggers: []string{"any_%s"}},
		"scripted_triggers": {Key: "scripted_triggers", Triggers: []string{KeyPlace}, Effects: []string{"%s_effect"}},
	}}

	tests := []struct {
		list string
		key  string
		want []StarKeyMatch
	}{
		{
			list: Triggers, key: "any_state_in_europe",
			want: []StarKeyMatch{
				{StarKey: "any_state_in_%s", Database: "geographic_regions", Key: "geographic_region_europe"},
				{StarKey: "any_%s", Database: "scripted_lists", Key: "state_in_europe"},
				{StarKey: KeyPlace, Database: "scripted_triggers", Key: "any_state_in_europe"},
			},
		},
		{list: Triggers, key: "any_", want: []StarKeyMatch{{StarKey: KeyPlace, Database: "scripted_triggers", Key: "any_"}}},
		{list: Modifiers, key: "any_state_in_europe"},
		{
			list: "game_concepts", key: "policies_icon",
			want: []StarKeyMatch{
				{StarKey: "%s_icon", Database: "alias", Key: "policies"},
				{StarKey: "%s_icon", Database: "game_concepts", Key: "policies"},
			},
		},
	}

	for _, test := range tests {
		if got := gameSchema.ListStarKeyMatches(test.list, test.key); !slices.Equal(got, test.want) {
			t.Errorf("ListStarKeyMatches(%q, %q) = %+v, want %+v", test.list, test.key, got, test.want)
		}
	}
}

func TestSchema_fillDefaults(t *testing.T) {
	gameSchema := &Schema{
		EntryModesFolder: "common", EntryModesWinnerRule: "first", WinnerRule: "last",
		Databases: map[string]*Database{
			"characters": {Key: "characters", Folder: "common/characters", SetsUp: "people"},
			"colors":     {Key: "colors", Folder: "common/colors", NestedIn: []string{"colors"}},
			"events":     {Key: "events", Folder: "events"},
			"genes":      {Key: "genes", Folder: "common/genes", NestedIn: []string{"*"}, TakesEntryModes: EntryModesAll},
			"laws":       {Key: "laws", Folder: "common/laws"},
			"policies":   {Key: "policies", Folder: "common/laws", NestedIn: []string{"*"}},
			"sounds":     {Key: "sounds", Folder: "common/sounds", TakesEntryModes: EntryModesNone},
		},
	}

	gameSchema.fillDefaults()

	got := map[string][2]string{}
	for key, database := range gameSchema.Databases {
		got[key] = [2]string{database.TakesEntryModes, database.WinnerRule}
	}

	want := map[string][2]string{
		"characters": {EntryModesAll, ""},
		"colors":     {EntryModesNone, "last"},
		"events":     {"", "last"},
		"genes":      {EntryModesAll, "first"},
		"laws":       {EntryModesAll, "first"},
		"policies":   {EntryModesNone, "first"},
		"sounds":     {EntryModesNone, "last"},
	}
	if !maps.Equal(got, want) {
		t.Errorf("fillDefaults() gave each database the entry modes and the winner rule %q, want %q", got, want)
	}
}

func TestDatabase_FillStarKey(t *testing.T) {
	database := &Database{KeyPrefix: "geographic_region_"}
	tests := []struct {
		starKey string
		key     string
		want    string
	}{
		{starKey: "any_state_in_%s", key: "geographic_region_europe", want: "any_state_in_europe"},
		{starKey: "any_state_in_%s", key: "europe", want: "any_state_in_europe"},
	}

	for _, test := range tests {
		if got := database.FillStarKey(test.starKey, test.key); got != test.want {
			t.Errorf("FillStarKey(%q, %q) = %q, want %q", test.starKey, test.key, got, test.want)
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
