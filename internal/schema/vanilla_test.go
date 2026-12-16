package schema

import (
	"maps"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
)

func TestNameFolders(t *testing.T) {
	gameSchema := &Schema{Databases: map[string]*Database{
		"achievement_groups": {Key: "achievement_groups", File: "common/achievement_groups.txt"},
		"decisions":          {Key: "decisions", Folder: "common/decisions", Subfolders: true},
		Modifiers:            {Key: Modifiers},
	}}
	list := []files.File{
		{RelativePath: "common/achievement_groups.txt", Format: files.FormatScript},
		{RelativePath: "common/artifacts/types/00_types.txt", Format: files.FormatScript},
		{RelativePath: "common/buildings/00_buildings.txt", Format: files.FormatScript},
		{RelativePath: "common/court_positions/types/00_types.txt", Format: files.FormatScript},
		{RelativePath: "common/decisions/dlc/00_decisions.txt", Format: files.FormatScript},
		{RelativePath: "common/domiciles/buildings/00_buildings.txt", Format: files.FormatScript},
		{RelativePath: "common/modifiers/00_modifiers.txt", Format: files.FormatScript},
		{RelativePath: "common/traits/00_traits.txt", Format: files.FormatScript},
		{RelativePath: "credits.txt", Format: files.FormatScript},
		{RelativePath: "gfx/interface/icons/traits/brave.dds", Format: files.FormatImage},
	}

	nameFolders(gameSchema, list)

	got := map[string]string{}
	for key, database := range gameSchema.Databases {
		got[key] = database.Folder
	}

	want := map[string]string{
		"achievement_groups":    "",
		"artifacts_types":       "common/artifacts/types",
		"buildings":             "common/buildings",
		"common_modifiers":      "common/modifiers",
		"court_positions_types": "common/court_positions/types",
		"decisions":             "common/decisions",
		"domiciles_buildings":   "common/domiciles/buildings",
		Modifiers:               "",
		"traits":                "common/traits",
	}
	if !maps.Equal(got, want) {
		t.Errorf("nameFolders() gave the folder of each database as %+v, want %+v", got, want)
	}

	wantStale := []string{"common_modifiers: its folder's name, modifiers, is the name of a list of the dumps"}
	if !slices.Equal(gameSchema.StaleFacts, wantStale) {
		t.Errorf("nameFolders() reported %q, want %q", gameSchema.StaleFacts, wantStale)
	}
}

func TestDeclareWidgetKeys(t *testing.T) {
	gameSchema := &Schema{
		Databases: map[string]*Database{GUITypes: {
			Key: GUITypes, Folder: "gui", Fields: map[string]*Field{"text": {Key: "text", Value: ValueLocalization, Source: SourcePMT}},
		}},
		Leads: map[string]Lead{"type": {Database: GUITypes}, "template": {Database: GUITemplates}},
	}
	texts := []string{
		"types Mod { type big_button = button { text = \"BIG\" } }\ntemplate red { color = red }\n",
		"window = { big_button = { size = { 10 10 } } }\n",
	}
	read, readFiles := &vanilla{widgetKeys: map[string]bool{}}, make([]vanillaFile, len(texts))
	for position, text := range texts {
		readFiles[position].listWidgetKeys(gameSchema, jomini.Parse(text))
	}

	declareWidgetKeys(gameSchema, read, readFiles)

	got := slices.Sorted(maps.Keys(gameSchema.Databases[GUITypes].Fields))
	want := []string{"button", "color", "size", "template", "text", "type", "window"}
	if !slices.Equal(got, want) {
		t.Errorf("declareWidgetKeys() of %q gave the GUI types the fields %q, want %q", texts, got, want)
	}

	gotWritten, wantWritten := slices.Sorted(maps.Keys(read.widgetKeys)), append([]string{"big_button"}, want...)
	if !slices.Equal(gotWritten, wantWritten) {
		t.Errorf("declareWidgetKeys() of %q gave the keys written %q, want %q", texts, gotWritten, wantWritten)
	}
}

func TestCountVanilla(t *testing.T) {
	tests := []struct {
		name   string
		fields map[string]*Field
		text   string
		want   map[string]*Field
	}{
		{
			name: "value_that_stands_for_no_definition",
			text: "mill = { good = wool }\nfarm = { good = none }\n",
			want: map[string]*Field{"good": {Key: "good", Value: "goods", Source: SourceVanilla}},
		},
		{
			name:   "word_beside_a_number",
			fields: map[string]*Field{"tax_level": {Key: "tax_level", Value: ValueNumber, Source: SourcePMT}},
			text:   "mill = { tax_level = 5 }\nfarm = { tax_level = low }\n",
			want: map[string]*Field{
				"tax_level": {Key: "tax_level", Value: ValueNumber, Choices: []string{"low"}, Source: SourcePMT},
			},
		},
		{
			name: "block_that_works_a_number_out",
			text: "mill = { cost = { add = 5 multiply = 2 } }\n",
			want: map[string]*Field{"cost": {
				Key:   "cost",
				Value: ValueNumber,
				Fields: map[string]*Field{
					"add":      {Key: "add", Value: ValueNumber, Source: SourceVanilla},
					"multiply": {Key: "multiply", Value: ValueNumber, Source: SourceVanilla},
				},
				Source: SourceVanilla,
			}},
		},
		{
			name: "block_that_works_a_number_out_beside_a_word",
			text: "mill = { cost = { add = 5 } }\nfarm = { cost = free }\n",
			want: map[string]*Field{"cost": {
				Key:        "cost",
				Value:      ValueNumber,
				PlainValue: ValueKey,
				Fields:     map[string]*Field{"add": {Key: "add", Value: ValueNumber, Source: SourceVanilla}},
				Source:     SourceVanilla,
			}},
		},
		{
			name: "block_of_modifiers_with_a_key_of_its_own",
			text: "mill = { gives = { tax_mult = 1 } }\nfarm = { gives = { tax_mult = 2 scale = 3 } }\n",
			want: map[string]*Field{"gives": {
				Key:    "gives",
				Value:  ValueModifiers,
				Fields: map[string]*Field{"scale": {Key: "scale", Value: ValueNumber, Source: SourceVanilla}},
				Source: SourceVanilla,
			}},
		},
		{
			name: "own_key_that_a_trigger_has_too",
			text: "mill = { price = { gold = 10 } }\n",
			want: map[string]*Field{"price": {
				Key:    "price",
				Value:  ValueFields,
				Fields: map[string]*Field{"gold": {Key: "gold", Value: ValueNumber, Source: SourceVanilla}},
				Source: SourceVanilla,
			}},
		},
		{
			name: "event_target_compared_among_triggers",
			text: "mill = { potential = { is_adult = yes liege = prev } }\n",
			want: map[string]*Field{"potential": {
				Key:          "potential",
				OutputScopes: []string{"character"},
				Value:        ValueTriggers,
				Fields:       map[string]*Field{},
				Source:       SourceVanilla,
			}},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := countBuildings(t, test.fields, test.text)
			if diff := cmp.Diff(test.want, got); diff != "" {
				t.Errorf("countVanilla() of the buildings %q gave the fields (-want +got):\n%s", test.text, diff)
			}
		})
	}
}

func TestListWrittenShared(t *testing.T) {
	count, custom, add := &Field{Key: "count"}, &Field{Key: "custom"}, &Field{Key: "add"}
	c := &counter{
		gameSchema: &Schema{Databases: map[string]*Database{
			Triggers: {Fields: map[string]*Field{"count": count}},
			Effects:  {Fields: map[string]*Field{"custom": custom}},
		}},
		scriptValues: &Database{Fields: map[string]*Field{"add": add}},
		tallies:      map[*Field]*tally{{Key: "count"}: {}, {Key: "add"}: {}, {Key: "gold"}: {}},
	}

	want := map[*Field]bool{count: true, custom: false, add: true}
	if got := c.listWrittenShared(); !maps.Equal(got, want) {
		t.Errorf("listWrittenShared() = %v, want %v", got, want)
	}
}

func TestPickNamedDatabase(t *testing.T) {
	c := &counter{named: listNamedDatabases(&Schema{Databases: map[string]*Database{
		"goods":     {Key: "goods", Folder: "common/goods"},
		"goods_gfx": {Key: "goods_gfx", Folder: "gfx/goods_gfx"},
	}})}
	databases := []string{"goods", "goods_gfx"}

	tests := []struct {
		field *Field
		want  string
	}{
		{field: &Field{Key: "goods"}, want: "goods"},
		{field: &Field{Key: "state_goods"}, want: "goods"},
		{field: &Field{Key: "g:", OutputScopes: []string{"goods"}}, want: "goods"},
		{field: &Field{Key: "price"}},
	}

	for _, test := range tests {
		if got := c.pickNamedDatabase(test.field, databases); got != test.want {
			t.Errorf("pickNamedDatabase(%+v, %q) = %q, want %q", *test.field, databases, got, test.want)
		}
	}
}

func TestResolveKeys(t *testing.T) {
	tests := []struct {
		name   string
		fields map[string]*Field
		text   string
		want   map[string]*Field
	}{
		{
			name: "list_of_definitions",
			text: "mill = { state_goods = { wool iron } }\n",
			want: map[string]*Field{"state_goods": {Key: "state_goods", Keys: "goods", Source: SourceVanilla}},
		},
		{
			name:   "list_whose_database_a_fact_states",
			fields: map[string]*Field{"goods_gfx": {Key: "goods_gfx", Keys: "goods", Source: SourcePMT}},
			text:   "mill = { goods_gfx = { wool iron } }\n",
			want:   map[string]*Field{"goods_gfx": {Key: "goods_gfx", Keys: "goods", Source: SourcePMT}},
		},
		{
			name: "numbers_alone_under_a_databases_name_and_under_another",
			text: "mill = { provinces = { 1 2 } ages = { 1 2 } }\n",
			want: map[string]*Field{
				"provinces": {Key: "provinces", Keys: "province", Source: SourceVanilla},
				"ages":      {Key: "ages", Source: SourceVanilla},
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := countBuildings(t, test.fields, test.text)
			if diff := cmp.Diff(test.want, got); diff != "" {
				t.Errorf("countVanilla() of the buildings %q gave the fields (-want +got):\n%s", test.text, diff)
			}
		})
	}
}

func TestCountStarKeys_Placeholders(t *testing.T) {
	modifiers := map[string]*Field{"$TERRAIN$_advantage": {}, "$SALARY$_mult": {}, "$GONE$_mult": {}, "$NEW$_mult": {}}
	gameSchema := &Schema{
		EmptyValues:  []string{"none"},
		Placeholders: map[string]string{"TERRAIN": "terrain_types", "SALARY": "none", "GONE": "missing", "OLD": "terrain_types"},
		Databases: map[string]*Database{
			Triggers: {Key: Triggers}, Effects: {Key: Effects}, Modifiers: {Key: Modifiers, Definitions: modifiers},
			"terrain_types": {Key: "terrain_types"},
		},
	}

	countStarKeys(gameSchema, &vanilla{})

	want := []string{
		"placeholder NEW: it has no row",
		"placeholder GONE: it names no database, missing",
		"placeholder OLD: the dumps write it no longer",
	}
	if !slices.Equal(gameSchema.StaleFacts, want) {
		t.Errorf("countStarKeys() gave the stale facts %q, want %q", gameSchema.StaleFacts, want)
	}
	if got := gameSchema.Databases["terrain_types"].Modifiers; !slices.Equal(got, []string{"%s_advantage"}) {
		t.Errorf("countStarKeys() gave terrain_types the modifiers %q, want %q", got, []string{"%s_advantage"})
	}
}

func TestDeclareMade(t *testing.T) {
	gameSchema := &Schema{
		Placeholders: map[string]string{"TERRAIN_TYPE": "terrain_types"},
		Databases: map[string]*Database{
			Effects: {Key: Effects, Definitions: map[string]*Field{
				"every_country": {Key: "every_country", OutputScopes: []string{"country"}, Value: ValueEffects, Source: SourceDumps},
			}},
			Triggers: {Key: Triggers, Definitions: map[string]*Field{
				"any_country": {Key: "any_country", OutputScopes: []string{"country"}, Value: ValueTriggers, Source: SourceDumps},
			}},
			Modifiers: {Key: Modifiers, Definitions: map[string]*Field{
				"$TERRAIN_TYPE$_advantage": {Key: "$TERRAIN_TYPE$_advantage", Source: SourceDumps},
			}},
			"modifier_types": {Key: "modifier_types", Folder: "common/modifier_types", Modifiers: []string{KeyPlace}},
			"scripted_lists": {
				Key:      "scripted_lists",
				Fields:   map[string]*Field{"base": {Key: "base", Relation: RelationParent}},
				Folder:   "common/scripted_lists",
				Triggers: []string{"any_%s"},
				Effects:  []string{"every_%s"},
			},
		},
	}
	const listsPath = "common/scripted_lists/00_lists.txt"
	tree := jomini.Parse("princely_state = { base = country }\n")
	read := &vanilla{
		scripts: []script{{
			tree: tree, relativePath: listsPath, defined: maps.Collect(gameSchema.ListDefinitions(tree, listsPath)),
		}},
		definitions: map[string]map[string]bool{"modifier_types": {"tax_mult": true}, "terrain_types": {"plains": true}},
	}

	declareMade(gameSchema, read)

	tests := []struct {
		list string
		key  string
		want *Field
	}{
		{
			list: Effects,
			key:  "every_princely_state",
			want: &Field{
				Key: "every_princely_state", OutputScopes: []string{"country"}, Value: ValueEffects, Source: SourceDumps, Made: true,
			},
		},
		{
			list: Triggers,
			key:  "any_princely_state",
			want: &Field{
				Key: "any_princely_state", OutputScopes: []string{"country"}, Value: ValueTriggers, Source: SourceDumps, Made: true,
			},
		},
		{list: Modifiers, key: "plains_advantage", want: &Field{Key: "plains_advantage", Source: SourceDumps, Made: true}},
		{list: Modifiers, key: "tax_mult", want: &Field{Key: "tax_mult", Source: SourceVanilla, Made: true}},
	}

	for _, test := range tests {
		if diff := cmp.Diff(test.want, gameSchema.Databases[test.list].Definitions[test.key]); diff != "" {
			t.Errorf("declareMade() gave the %s the key %s as (-want +got):\n%s", test.list, test.key, diff)
		}
	}
}

func TestFindNamedDatabase(t *testing.T) {
	named := listNamedDatabases(&Schema{Databases: map[string]*Database{
		"activities_types": {Key: "activities_types", Folder: "common/activities/types"},
		"artifacts_types":  {Key: "artifacts_types", Folder: "common/artifacts/types"},
		"estates":          {Key: "estates", Folder: "common/estates"},
		"policies":         {Key: "policies", Folder: "common/policies"},
		"province":         {Key: "province", File: "map_data/definition.csv"},
	}})

	tests := []struct {
		name       string
		want       string
		wantShared bool
	}{
		{name: "estate", want: "estates"},
		{name: "estate_type", want: "estates"},
		{name: "policy", want: "policies"},
		{name: "provinces", want: "province"},
	}

	for _, test := range tests {
		got, isShared := findNamedDatabase(named, test.name)
		if got == nil || got.Key != test.want || isShared {
			t.Errorf("findNamedDatabase(named, %q) = %+v, %t, want the database %s, false", test.name, got, isShared, test.want)
		}
	}

	if got, isShared := findNamedDatabase(named, "type"); got == nil || !isShared {
		t.Errorf("findNamedDatabase(named, \"type\") = %+v, %t, want a database, true", got, isShared)
	}

	if got, isShared := findNamedDatabase(named, "price"); got != nil || isShared {
		t.Errorf("findNamedDatabase(named, \"price\") = %+v, %t, want nil, false", got, isShared)
	}
}

// countBuildings returns the fields of the buildings of a small game once its files are counted:
// the buildings the given text defines, two goods with their pictures of the same keys, two
// provinces and a script value. fields are those a source has said of the buildings already.
func countBuildings(t *testing.T, fields map[string]*Field, text string) map[string]*Field {
	t.Helper()

	folder := t.TempDir()
	writeFile(t, folder, "common/buildings/00_buildings.txt", text)
	writeFile(t, folder, "common/goods/00_goods.txt", "wool = { }\niron = { }\n")
	writeFile(t, folder, "common/script_values/00_values.txt", "wage = { add = 1 multiply = 3 }\n")
	writeFile(t, folder, "gfx/goods_gfx/00_goods.txt", "wool = { }\niron = { }\n")
	writeFile(t, folder, "map_data/definition.csv", "1;0;0;1;FIRST\n2;0;0;2;SECOND\n")

	gameSchema := &Schema{EmptyValues: []string{"none"}, Databases: map[string]*Database{
		CustomLocalization: {Key: CustomLocalization},
		DataTypes:          {Key: DataTypes},
		Effects:            {Key: Effects},
		EventTargets: {Key: EventTargets, Definitions: map[string]*Field{
			"liege": {Key: "liege", OutputScopes: []string{"character"}, Source: SourceDumps},
			"prev":  {Key: "prev", Source: SourcePMT},
		}},
		Modifiers:  {Key: Modifiers, Definitions: map[string]*Field{"tax_mult": {Key: "tax_mult", Source: SourceDumps}}},
		OnActions:  {Key: OnActions},
		ScopeTypes: {Key: ScopeTypes},
		Triggers: {Key: Triggers, Definitions: map[string]*Field{
			"gold":     {Key: "gold", Scopes: []string{"character"}, Value: ValueNumber, Source: SourceDumps},
			"is_adult": {Key: "is_adult", Scopes: []string{"character"}, Value: ValueBoolean, Source: SourceDumps},
		}},
		"buildings":     {Key: "buildings", Fields: fields, Folder: "common/buildings"},
		"province":      {Key: "province", File: "map_data/definition.csv"},
		"script_values": {Key: "script_values", Value: ValueNumber, Folder: "common/script_values", Numbers: []string{KeyPlace}},
	}}
	list := listFiles(t, folder)
	countVanilla(gameSchema, &Schema{}, readVanilla(gameSchema, list))

	return gameSchema.Databases["buildings"].Fields
}
