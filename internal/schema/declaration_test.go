package schema

import (
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"paradox-modding-tools/internal/game"
)

func TestDeclaration_Database(t *testing.T) {
	tests := []struct {
		declaration Declaration
		want        string
	}{
		{declaration: Declaration{Folder: "common/traits"}, want: "traits"},
		{declaration: Declaration{Folder: "map_data/definition.csv"}, want: "map_data/definition"},
		{declaration: Declaration{Folder: "events"}, want: "events"},
		{declaration: Declaration{Name: "gui.type"}, want: "gui.type"},
	}

	for _, test := range tests {
		if got := test.declaration.Database(); got != test.want {
			t.Errorf("Database() of %+v = %q, want %q", test.declaration, got, test.want)
		}
	}
}

func TestDeclaration_DumpDatabase(t *testing.T) {
	tests := []struct {
		declaration Declaration
		want        string
	}{
		{declaration: Declaration{Shape: ShapeEffects, Callers: []string{CallEffect}}, want: DumpEffects},
		{declaration: Declaration{Shape: ShapeTriggers, Callers: []string{CallTrigger}}, want: DumpTriggers},
		{declaration: Declaration{Shape: ShapeValue, Callers: []string{CallValue}}, want: ""},
		{declaration: Declaration{Shape: ShapeEffects}, want: ""},
	}

	for _, test := range tests {
		if got := test.declaration.DumpDatabase(); got != test.want {
			t.Errorf("DumpDatabase() of %+v = %q, want %q", test.declaration, got, test.want)
		}
	}
}

func TestDeclaration_Proves(t *testing.T) {
	tests := []struct {
		callers []string
		want    []Shape
	}{
		{callers: []string{CallTrigger, CallValue}, want: []Shape{ShapeTriggers, ShapeValue}},
		{callers: []string{CallEffect}, want: []Shape{ShapeEffects}},
		{callers: []string{GUIWidgetTypeCalls}, want: nil},
	}

	for _, test := range tests {
		if got := (Declaration{Callers: test.callers}).Proves(); !slices.Equal(got, test.want) {
			t.Errorf("Proves() of callers %q = %q, want %q", test.callers, got, test.want)
		}
	}
}

func TestNesting_JoinDatabase(t *testing.T) {
	tests := []struct {
		nesting Nesting
		want    string
	}{
		{nesting: Nesting{Parent: "common/laws", Database: "policy"}, want: "laws.policy"},
		{nesting: Nesting{Parent: "common/landed_titles"}, want: "landed_titles"},
	}

	for _, test := range tests {
		if got := test.nesting.JoinDatabase(); got != test.want {
			t.Errorf("JoinDatabase() of %+v = %q, want %q", test.nesting, got, test.want)
		}
	}
}

func TestKeyReference_ToRelativePath(t *testing.T) {
	tests := []struct {
		keyReference KeyReference
		value        string
		want         string
	}{
		{keyReference: KeyReference{Folder: "gfx/interface/icons/traits"}, value: "brave.dds", want: "gfx/interface/icons/traits/brave.dds"},
		{keyReference: KeyReference{Folder: "gfx/interface/icons/traits"}, value: "gfx/brave.dds", want: "gfx/brave.dds"},
		{keyReference: KeyReference{Extension: ".txt"}, value: "setup/characters", want: "setup/characters.txt"},
	}

	for _, test := range tests {
		if got := test.keyReference.ToRelativePath(test.value); got != test.want {
			t.Errorf("%+v.ToRelativePath(%q) = %q, want %q", test.keyReference, test.value, got, test.want)
		}
	}
}

func TestDialect_FindDeclaration(t *testing.T) {
	tests := []struct {
		id          game.ID
		folder      string
		wantType    DatabaseType
		wantRootKey string
		wantOK      bool
	}{
		{id: game.CK3, folder: "events", wantType: TypeEvent, wantRootKey: "scope", wantOK: true},
		{id: game.Vic3, folder: "events", wantType: TypeEvent, wantOK: true},
		{id: game.CK3, folder: "common/on_actions", wantOK: false},
		{id: game.CK3, folder: "", wantOK: false},
	}

	for _, test := range tests {
		dialect, _ := LookupDialect(test.id)
		got, ok := dialect.FindDeclaration(test.folder)
		if got.DatabaseType != test.wantType || got.RootKey != test.wantRootKey || ok != test.wantOK {
			t.Errorf("FindDeclaration(%q) of %q = type %q, root key %q, %v, want %q, %q, %v",
				test.folder, test.id, got.DatabaseType, got.RootKey, ok, test.wantType, test.wantRootKey, test.wantOK)
		}
	}
}

func TestDialect_LookupDeclaration(t *testing.T) {
	tests := []struct {
		id         game.ID
		database   string
		wantFolder string
		wantOK     bool
	}{
		{id: game.CK3, database: "traits", wantFolder: "common/traits", wantOK: true},
		{id: game.EU5, database: "traits", wantOK: false},
		{id: game.EU5, database: "gui.type", wantOK: true},
		{id: game.Vic3, database: "customizable_localization", wantFolder: "common/customizable_localization", wantOK: true},
	}

	for _, test := range tests {
		dialect, _ := LookupDialect(test.id)
		got, ok := dialect.LookupDeclaration(test.database)
		if got.Folder != test.wantFolder || ok != test.wantOK {
			t.Errorf("LookupDeclaration(%q) of %q = folder %q, %v, want %q, %v",
				test.database, test.id, got.Folder, ok, test.wantFolder, test.wantOK)
		}
	}
}

func TestDialect_ListDeclarations(t *testing.T) {
	ck3Dialect, _ := LookupDialect(game.CK3)
	for _, declaration := range ck3Dialect.ListDeclarations() {
		if !ck3Dialect.Matches(declaration.Games) {
			t.Errorf("ListDeclarations() of CK3 lists %q, which holds for %v", declaration.Database(), declaration.Games)
		}
	}
}

func TestListCalledDatabases(t *testing.T) {
	want := []string{
		"gui.block", "gui.local_template", "gui.local_type", "gui.template", "gui.type", "script_values",
		"scripted_effects", "scripted_modifiers", "scripted_triggers",
	}
	if got := ListCalledDatabases(); !slices.Equal(got, want) {
		t.Errorf("ListCalledDatabases() = %q, want %q", got, want)
	}
}

func TestToDatabase(t *testing.T) {
	tests := []struct {
		folder string
		want   string
	}{
		{folder: "common/traits", want: "traits"},
		{folder: "common/culture/innovations", want: "culture/innovations"},
		{folder: "map_data/definitions.txt", want: "map_data/definitions"},
		{folder: "gfx/portraits/portrait_animations", want: "gfx/portraits/portrait_animations"},
	}

	for _, test := range tests {
		if got := ToDatabase(test.folder); got != test.want {
			t.Errorf("ToDatabase(%q) = %q, want %q", test.folder, got, test.want)
		}
	}
}

func TestDialect_ListNestings(t *testing.T) {
	tests := []struct {
		id     game.ID
		folder string
		want   []string
	}{
		// a nesting of every database below common is named after common itself
		{id: game.CK3, folder: "common/game_concepts", want: []string{"game_concepts", "common.parameter", "common.parameter"}},
		{id: game.Vic3, folder: "common/game_concepts", want: nil},
		{id: game.EU5, folder: "common/laws", want: []string{"laws.policy"}},
		{id: game.EU5, folder: "", want: nil},
	}

	for _, test := range tests {
		dialect, _ := LookupDialect(test.id)
		declaration, _ := dialect.FindDeclaration(test.folder)
		declaration.Folder = test.folder

		var got []string
		for _, nesting := range dialect.ListNestings(declaration) {
			got = append(got, nesting.JoinDatabase())
		}

		if !slices.Equal(got, test.want) {
			t.Errorf("ListNestings() of %q in %q = %q, want %q", test.folder, test.id, got, test.want)
		}
	}
}

func TestLookupFileType(t *testing.T) {
	tests := []struct {
		relativePath string
		want         FileType
		wantOK       bool
	}{
		{relativePath: "gui/frontend.GUI", want: FileType{ColorSuffix: "color", Shape: ShapeWidget}, wantOK: true},
		{relativePath: "fonts/fonts.font", want: FileType{KeyField: "name"}, wantOK: true},
		{relativePath: "map_data/definition.csv", wantOK: false},
	}

	for _, test := range tests {
		got, ok := LookupFileType(test.relativePath)
		if got != test.want || ok != test.wantOK {
			t.Errorf("LookupFileType(%q) = %+v, %v, want %+v, %v", test.relativePath, got, ok, test.want, test.wantOK)
		}
	}
}

func TestDialect_ListTextKeys(t *testing.T) {
	tests := []struct {
		id       game.ID
		database string
		key      string
		textKey  string
		want     []string
	}{
		{id: game.CK3, database: "traits", key: "brave", textKey: TitleKey, want: []string{"brave"}},
		{id: game.CK3, database: "traits", key: "brave", textKey: DescriptionKey, want: nil},
		{id: game.CK3, database: "events", key: "a.1", textKey: TitleKey, want: nil},
		{id: game.CK3, database: "lifestyles", key: "x", textKey: TitleKey, want: []string{"x_name"}},
		{id: game.CK3, database: "buildings", key: "x", textKey: TitleKey, want: []string{"x"}},
		{id: game.CK3, database: "buildings", key: "x", textKey: DescriptionKey, want: []string{"x_desc", "building_type_x_desc"}},
		{
			id: game.CK3, database: modifierFormats, key: "stewardship", textKey: TitleKey,
			want: []string{"stewardship", "MOD_STEWARDSHIP", "MOD_STEWARDSHIP_ADD", "MOD_MONTHLY_STEWARDSHIP"},
		},
		{
			id: game.CK3, database: "trade/trade_good_categories", key: "trade_category_all", textKey: TitleKey,
			want: []string{"game_concept_trade_goods"},
		},
		{id: game.Vic3, database: "messages", key: "x", textKey: TitleKey, want: []string{"notification_x_name"}},
	}

	for _, test := range tests {
		dialect, _ := LookupDialect(test.id)
		if got := dialect.ListTextKeys(test.database, test.key, test.textKey); !slices.Equal(got, test.want) {
			t.Errorf("ListTextKeys(%q, %q, %q) of %q = %q, want %q",
				test.database, test.key, test.textKey, test.id, got, test.want)
		}
	}
}

func TestPictureRow_Picture(t *testing.T) {
	tests := []struct {
		pictureRow PictureRow
		want       Picture
	}{
		{pictureRow: PictureRow{Key: "icon"}, want: PictureIcon},
		{pictureRow: PictureRow{Painting: true, Key: "background"}, want: PicturePainting},
	}

	for _, test := range tests {
		if got := test.pictureRow.Picture(); got != test.want {
			t.Errorf("Picture() of %+v = %d, want %d", test.pictureRow, got, test.want)
		}
	}
}

func TestPictureRow_Holds(t *testing.T) {
	ck3Dialect, _ := LookupDialect(game.CK3)

	tests := []struct {
		pictureRow PictureRow
		database   string
		want       bool
	}{
		{pictureRow: PictureRow{Games: ck3, Database: "traits"}, database: "traits", want: true},
		{pictureRow: PictureRow{Games: vic3, Database: "traits"}, database: "traits", want: false},
		{pictureRow: PictureRow{Games: ck3, Database: "traits"}, database: "buildings", want: false},
		{pictureRow: PictureRow{Key: "icon"}, database: "buildings", want: true},
	}

	for _, test := range tests {
		if got := test.pictureRow.Holds(ck3Dialect, test.database); got != test.want {
			t.Errorf("Holds(CK3, %q) of %+v = %v, want %v", test.database, test.pictureRow, got, test.want)
		}
	}
}

func TestDialect_ListDefinitionPictures(t *testing.T) {
	eu5Dialect, _ := LookupDialect(game.EU5)

	var got []string
	for _, pictureRow := range eu5Dialect.ListDefinitionPictures("advances") {
		got = append(got, pictureRow.Key+pictureRow.Path)
	}

	want := []string{"icon", "gfx/interface/advance/%s", "gfx/interface/advance/_default", "icon", "texture"}
	if !slices.Equal(got, want) {
		t.Errorf("ListDefinitionPictures(\"advances\") of EU5 = %q, want %q", got, want)
	}
}

func TestSchema_FindPictureReference(t *testing.T) {
	tests := []struct {
		id       game.ID
		database string
		keys     []string
		value    string
		want     KeyReference
		wantOK   bool
	}{
		{
			id: game.CK3, database: "traits", keys: []string{"icon"}, value: "brave.dds",
			want: KeyReference{Target: File, Folder: traitIcons, Picture: PictureIcon}, wantOK: true,
		},
		{
			id: game.Vic3, database: "buildings", keys: []string{"background"}, value: "x.dds",
			want: KeyReference{Target: File, Picture: PicturePainting}, wantOK: true,
		},
		{
			id: game.CK3, database: "events", keys: []string{"theme"}, value: "war",
			want: KeyReference{Target: "event_themes", Picture: PictureIcon}, wantOK: true,
		},
		{
			id: game.CK3, database: "event_backgrounds", keys: []string{"background", "reference"}, value: "x.dds",
			want: KeyReference{Target: File, Picture: PictureIcon}, wantOK: true,
		},
		{
			id: game.Vic3, database: "events", keys: []string{"event_image", "video"}, value: "gfx/x.bk2",
			want: KeyReference{Target: File, Picture: PictureIcon}, wantOK: true,
		},
		{
			id: game.Vic3, database: "gfx/media_aliases", keys: []string{"fallback"}, value: "other",
			want: KeyReference{Target: "gfx/media_aliases", Picture: PictureIcon}, wantOK: true,
		},
		{
			id: game.EU5, database: "events", keys: []string{"illustration_tags", "10"}, value: "angry",
			want: KeyReference{Target: illustrationTags, Picture: PictureIcon}, wantOK: true,
		},
		{
			id: game.EU5, database: "events", keys: []string{"image"}, value: "gfx/x.dds",
			want: KeyReference{Target: File, Picture: PictureIcon}, wantOK: true,
		},
		{id: game.CK3, database: "events", keys: []string{"title"}, value: "a.1.t", wantOK: false},
	}

	for _, test := range tests {
		schema := &Schema{Game: test.id, Events: "events"}
		got, ok := schema.FindPictureReference(test.database, test.keys, test.value)
		if diff := cmp.Diff(test.want, got); diff != "" || ok != test.wantOK {
			t.Errorf("FindPictureReference(%q, %q, %q) of %q = %v, want %v, and the reference (-want +got):\n%s",
				test.database, test.keys, test.value, test.id, ok, test.wantOK, diff)
		}
	}
}

func TestDialect_ListIconDatabases(t *testing.T) {
	eu5Dialect, _ := LookupDialect(game.EU5)

	var got []string
	for _, iconDatabase := range eu5Dialect.ListIconDatabases() {
		got = append(got, iconDatabase.Define)
	}

	if want := []string{"BUILDINGS_ICON_PATH", "SORT_BUTTON_ICON_PATH"}; !slices.Equal(got, want) {
		t.Errorf("ListIconDatabases() of EU5 = %q, want %q", got, want)
	}
}

func TestSchema_DescribeDatabase(t *testing.T) {
	schema := &Schema{Databases: map[string]*Database{
		"production_methods": {Declaration: Declaration{DatabaseType: TypeProductionMethod}},
		"events":             {Declaration: Declaration{DatabaseType: TypeEvent}},
	}}

	tests := []struct {
		database string
		want     DatabaseLabel
	}{
		{
			database: "scripted_effects",
			want:     DatabaseLabel{Label: "scripted effects", DatabaseGroup: GroupEffect, IconName: "i-lucide-zap"},
		},
		{
			database: "production_methods",
			want:     DatabaseLabel{Label: "production methods", DatabaseGroup: GroupEconomy, IconName: "i-lucide-cog"},
		},
		{
			database: "events",
			want:     DatabaseLabel{Label: "events", DatabaseGroup: GroupEvent, IconName: "i-lucide-app-window"},
		},
		{
			database: "state_traits",
			want:     DatabaseLabel{Label: "state traits", DatabaseGroup: GroupPlace, IconName: "i-lucide-map-pin"},
		},
		{database: "culture/eras", want: DatabaseLabel{Label: "eras", DatabaseGroup: GroupTechnology, IconName: "i-lucide-lightbulb"}},
		{database: "messages", want: DatabaseLabel{Label: "player messages", DatabaseGroup: GroupOnAction, IconName: "i-lucide-timer"}},
		{database: "map_data/definition", want: DatabaseLabel{Label: "definitions"}},
	}

	for _, test := range tests {
		if got := schema.DescribeDatabase(test.database); got != test.want {
			t.Errorf("DescribeDatabase(%q) = %+v, want %+v", test.database, got, test.want)
		}
	}
}

func TestDescribeDefinition(t *testing.T) {
	tests := []struct {
		database string
		want     string
	}{
		{database: "scripted_effects", want: "scripted effect"},
		{database: "culture/innovations", want: "innovation"},
		{database: "laws.policy", want: "policy"},
		{database: "casus_belli", want: "casus belli"},
		{database: "goods", want: "goods"},
		{database: "pop_needs", want: "pop need"},
		{database: "dynasty_houses", want: "dynasty house"},
		{database: SavedScopes, want: "saved scope"},
		{database: "", want: ""},
	}

	for _, test := range tests {
		if got := DescribeDefinition(test.database); got != test.want {
			t.Errorf("DescribeDefinition(%q) = %q, want %q", test.database, got, test.want)
		}
	}
}
