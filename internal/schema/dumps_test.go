package schema

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

func TestReadDumps(t *testing.T) {
	const effectsFile, dataFile = "effects.log", "data_types_gui.txt"
	firstTime := time.Unix(1_000_000_000, 0)
	folder, otherFolder := t.TempDir(), t.TempDir()
	written := []struct {
		folder string
		name   string
		text   string
		at     time.Time
	}{
		{folder: folder, name: effectsFile, text: "old effects", at: firstTime},
		{folder: otherFolder, name: effectsFile, text: "new effects", at: firstTime.Add(2 * time.Hour)},
		{folder: otherFolder, name: dataFile, text: "data types", at: firstTime.Add(time.Hour)},
		{folder: folder, name: "error.log", text: "errors", at: firstTime},
	}
	for _, file := range written {
		writeFile(t, file.folder, file.name, file.text)
		if err := os.Chtimes(filepath.Join(file.folder, file.name), file.at, file.at); err != nil {
			t.Fatalf("set the time of %s: %v", file.name, err)
		}
	}

	folders := []string{folder, otherFolder, filepath.Join(folder, "missing")}
	found := map[string][]byte{effectsFile: []byte("new effects"), dataFile: []byte("data types")}
	tests := []struct {
		name      string
		folders   []string
		updatedAt time.Time
		want      Dumps
	}{
		{
			name: "written_after_update", folders: folders, updatedAt: firstTime.Add(time.Hour),
			want: Dumps{Files: found, DumpsState: DumpsOwn, IsCurrent: true},
		},
		{
			name: "one_written_before_update", folders: folders, updatedAt: firstTime.Add(90 * time.Minute),
			want: Dumps{Files: found, DumpsState: DumpsOlder},
		},
		{name: "no_folders", want: Dumps{DumpsState: DumpsNone}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if diff := cmp.Diff(test.want, ReadDumps(test.folders, test.updatedAt)); diff != "" {
				t.Errorf("ReadDumps() of an install updated at %s (-want +got):\n%s", test.updatedAt, diff)
			}
		})
	}
}

func TestResolveDumps(t *testing.T) {
	dumpFiles := map[string][]byte{"effects.log": []byte("effects")}
	own := Dumps{Files: dumpFiles, DumpsState: DumpsOwn, IsCurrent: true}
	older := Dumps{Files: dumpFiles, DumpsState: DumpsOlder}
	snapshot := Dumps{Files: dumpFiles, DumpsState: DumpsSnapshot, IsCurrent: true}
	oldSnapshot := Dumps{Files: dumpFiles, DumpsState: DumpsSnapshot}

	tests := []struct {
		ranked []Dumps
		want   DumpsState
	}{
		{ranked: []Dumps{own, snapshot}, want: DumpsOwn},
		{ranked: []Dumps{older, snapshot}, want: DumpsSnapshot},
		{ranked: []Dumps{older, oldSnapshot}, want: DumpsOlder},
		{ranked: []Dumps{{DumpsState: DumpsNone}, oldSnapshot}, want: DumpsSnapshot},
		{ranked: []Dumps{{DumpsState: DumpsDigest, IsCurrent: true}}, want: DumpsNone},
	}

	for _, test := range tests {
		if got := ResolveDumps(test.ranked...); got.DumpsState != test.want {
			t.Errorf("ResolveDumps(%+v) = %q, want %q", test.ranked, got.DumpsState, test.want)
		}
	}
}

func TestParseDumps(t *testing.T) {
	const title = "Documentation:\n\n--------------------\n\n"
	databases := ParseDumps(map[string][]byte{
		"custom_localization.log": []byte(title + "GetHeir:\nScope: character\n"),
		"data_types_common.txt":   []byte("Character.GetName\nDefinition type: Function\nReturn type: CString\n"),
		"data_types_gui.txt":      []byte("Window.Close\nDefinition type: Function\nReturn type: void\n"),
		"effects.log":             []byte(title + "every_vassal - Iterate through all vassals\nSupported Scopes: character\n"),
		"error.log":               []byte(title + "not_read - Not read\n"),
		"event_scopes.log":        []byte("character:\nTriggers can be checked\n"),
		"event_targets.log":       []byte(title + "liege - Scope to the liege\nOutput Scopes: character\n"),
		"modifiers.log":           []byte("Tag: tax, Categories: county\n"),
		"on_actions.log":          []byte(title + "on_birth:\nExpected Scope: character\n"),
	})

	got := map[string][]string{}
	for key, database := range databases {
		got[key] = slices.Sorted(maps.Keys(database.Definitions))
	}
	want := map[string][]string{
		CustomLocalization: {"GetHeir"},
		DataTypes:          {"Character", "Window"},
		Effects:            {"every_vassal"},
		EventTargets:       {"liege"},
		Modifiers:          {"tax"},
		OnActions:          {"on_birth"},
		ScopeTypes:         {"character"},
		Triggers:           nil,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("ParseDumps() gave each database the definitions (-want +got):\n%s", diff)
	}

	if scopes := databases[Effects].Definitions["every_vassal"].OutputScopes; scopes != nil {
		t.Errorf("ParseDumps() gave every_vassal the output scopes %q, which the dumps do not say", scopes)
	}
}

func TestParseDumps_NoFiles(t *testing.T) {
	for key, database := range ParseDumps(nil) {
		if database.Definitions == nil {
			t.Errorf("ParseDumps() of no files gave %s no map of definitions, want an empty one to add to", key)
		}
	}
}

func TestParseDefinitions(t *testing.T) {
	// a dump file's own title, and the line of dashes its first entry follows
	const title = "Documentation:\n\n--------------------\n\n"

	tests := []struct {
		name string
		text string
		want map[string]*Field
	}{
		{
			name: "effect_with_an_example",
			text: title + "add_opinion - Adds an opinion, add_opinion = { modifier = X }\nSupported Scopes: character\n",
			want: map[string]*Field{"add_opinion": {
				Key:         "add_opinion",
				Description: "Adds an opinion, add_opinion = { modifier = X }",
				Scopes:      []string{"character"},
				Value:       ValueFields,
				Fields:      map[string]*Field{"modifier": {Key: "modifier", Source: SourceDumps}},
				Source:      SourceDumps,
			}},
		},
		{
			name: "event_target_that_takes_a_key",
			text: title + "title - Scope to a title\nRequires Data: yes\nInput Scopes: none\nOutput Scopes: landed_title\n",
			want: map[string]*Field{"title:": {
				Key:          "title:",
				Description:  "Scope to a title",
				OutputScopes: []string{"landed_title"},
				Value:        ValueKey,
				Source:       SourceDumps,
			}},
		},
		{
			name: "key_listed_twice",
			text: title + "add_gold - Adds gold\nSupported Scopes: province\n\n--------------------\n\n" +
				"add_gold - Adds gold to a character\nSupported Scopes: character\n",
			want: map[string]*Field{"add_gold": {
				Key:         "add_gold",
				Description: "Adds gold",
				Scopes:      []string{"character", "province"},
				Source:      SourceDumps,
			}},
		},
		{name: "wild_card", text: title + "scope - A saved scope\nWild Card: yes\nInput Scopes: none\n"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			database := &Database{}
			parseDefinitions(database, test.text)
			if diff := cmp.Diff(test.want, database.Definitions); diff != "" {
				t.Errorf("parseDefinitions(%q) gave the definitions (-want +got):\n%s", test.text, diff)
			}
		})
	}
}

func TestParseExample(t *testing.T) {
	tests := []struct {
		key  string
		text string
		want *Field
	}{
		{
			key:  "add_opinion",
			text: "add_opinion = { modifier = X days/months = Y }",
			want: &Field{
				Key:   "add_opinion",
				Value: ValueFields,
				Fields: map[string]*Field{
					"modifier": {Key: "modifier", Source: SourceDumps},
					"days":     {Key: "days", Source: SourceDumps},
					"months":   {Key: "months", Source: SourceDumps},
				},
				Source: SourceDumps,
			},
		},
		{
			key: "any_vassal",
			text: "any_vassal = { vassal_stance = parochial }\n" +
				"any_vassal = { <count=num/all> / <percent=fixed_point> <triggers> }",
			want: &Field{
				Key:   "any_vassal",
				Value: ValueTriggers,
				Fields: map[string]*Field{
					"vassal_stance": {Key: "vassal_stance", Source: SourceDumps},
					"count":         {Key: "count", Value: ValueNumber, Choices: []string{"all"}, Source: SourceDumps},
					"percent":       {Key: "percent", Value: ValueNumber, Source: SourceDumps},
				},
				Source: SourceDumps,
			},
		},
		{
			key:  "every_in_list",
			text: "Iterate. list = name or variable = name\nevery_in_list = { limit = { <triggers> } <effects> }",
			want: &Field{
				Key:   "every_in_list",
				Value: ValueEffects,
				Fields: map[string]*Field{
					"list":     {Key: "list", Source: SourceDumps},
					"variable": {Key: "variable", Source: SourceDumps},
					"limit":    {Key: "limit", Value: ValueTriggers, Source: SourceDumps},
				},
				Source: SourceDumps,
			},
		},
		{
			key:  "random_vassal",
			text: "random_vassal = { count >= 3 weight = { mtth } <effects> }",
			want: &Field{
				Key:   "random_vassal",
				Value: ValueEffects,
				Fields: map[string]*Field{
					"count":  {Key: "count", Source: SourceDumps},
					"weight": {Key: "weight", Value: ValueNumber, Source: SourceDumps},
				},
				Source: SourceDumps,
			},
		},
		{
			key: "every_trait_in_category",
			text: "any_trait_in_category = { category = fame/health }\n" +
				"every_trait_in_category = { limit = { <triggers> } <effects> }",
			want: &Field{
				Key:   "every_trait_in_category",
				Value: ValueEffects,
				Fields: map[string]*Field{
					"category": {Key: "category", Source: SourceDumps},
					"limit":    {Key: "limit", Value: ValueTriggers, Source: SourceDumps},
				},
				Source: SourceDumps,
			},
		},
		{
			key:  "any_ruler",
			text: "Can optionally filter by:\n* tier:\t\ttier_filter = kingdom (no baronies)\nany_ruler = { <triggers> }",
			want: &Field{
				Key:    "any_ruler",
				Value:  ValueTriggers,
				Fields: map[string]*Field{"tier_filter": {Key: "tier_filter", Source: SourceDumps}},
				Source: SourceDumps,
			},
		},
	}

	for _, test := range tests {
		got := &Field{Key: test.key}
		parseExample(got, test.text)
		if diff := cmp.Diff(test.want, got); diff != "" {
			t.Errorf("parseExample(%s, %q) gave the field (-want +got):\n%s", test.key, test.text, diff)
		}
	}
}

func TestParseDataTypes(t *testing.T) {
	text := "Character.GetName( Arg0, Arg1 )\nDefinition type: Function\nReturn type: CString\n\n" +
		"-----------------------\n\n" +
		"GetPlayer\nDescription: The player's character\nDefinition type: Global promote\nReturn type: Character\n"

	database := &Database{}
	parseDataTypes(database, text)

	want := map[string]*Field{
		"Character": {
			Key: "Character",
			Fields: map[string]*Field{
				"GetName": {
					Key:          "GetName",
					OutputScopes: []string{"CString"},
					Arguments:    []string{"Arg0", "Arg1"},
					Source:       SourceDumps,
				},
			},
			Source: SourceDumps,
		},
		GlobalDataType: {
			Key: GlobalDataType,
			Fields: map[string]*Field{
				"GetPlayer": {
					Key:          "GetPlayer",
					Description:  "The player's character",
					OutputScopes: []string{"Character"},
					Source:       SourceDumps,
				},
			},
			Source: SourceDumps,
		},
	}
	if diff := cmp.Diff(want, database.Definitions); diff != "" {
		t.Errorf("parseDataTypes(%q) gave the data types (-want +got):\n%s", text, diff)
	}
}
