package schema

import (
	"slices"
	"testing"

	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/loc"
)

func TestLookupDialect(t *testing.T) {
	tests := []struct {
		id     game.ID
		wantOK bool
	}{
		{id: game.CK3, wantOK: true},
		{id: game.Vic3, wantOK: true},
		{id: game.EU5, wantOK: true},
		{id: "hoi4", wantOK: false},
	}

	for _, test := range tests {
		dialect, ok := LookupDialect(test.id)
		if ok != test.wantOK || ok && dialect.ID != test.id {
			t.Errorf("LookupDialect(%q) = %v, %v, want the game's own dialect: %v", test.id, dialect, ok, test.wantOK)
		}
	}
}

func TestDialect_Matches(t *testing.T) {
	vic3Dialect, _ := LookupDialect(game.Vic3)

	tests := []struct {
		dialect *Dialect
		games   []game.ID
		want    bool
	}{
		{dialect: vic3Dialect, games: nil, want: true},
		{dialect: vic3Dialect, games: vic3AndEU5, want: true},
		{dialect: vic3Dialect, games: ck3AndEU5, want: false},
		{dialect: nil, games: nil, want: true},
		{dialect: nil, games: ck3, want: false},
	}

	for _, test := range tests {
		if got := test.dialect.Matches(test.games); got != test.want {
			t.Errorf("Matches(%v) of %v = %v, want %v", test.games, test.dialect, got, test.want)
		}
	}
}

func TestDialect_FindLocReplacement(t *testing.T) {
	ck3Dialect, _ := LookupDialect(game.CK3)

	tests := []struct {
		relativePath string
		language     loc.Language
		want         int
		wantOK       bool
	}{
		{relativePath: "localization/replace/english/a_l_english.yml", language: "english", want: 0, wantOK: true},
		{relativePath: "localization/english/replace/a_l_english.yml", language: "english", want: 1, wantOK: true},
		{relativePath: "localization/english/a_l_english.yml", language: "english", want: -1, wantOK: false},
		{relativePath: "localization/replace/english/a_l_english.yml", language: "french", want: -1, wantOK: false},
	}

	for _, test := range tests {
		got, ok := ck3Dialect.FindLocReplacement(test.relativePath, test.language)
		if got != test.want || ok != test.wantOK {
			t.Errorf("FindLocReplacement(%q, %q) = %d, %v, want %d, %v",
				test.relativePath, test.language, got, ok, test.want, test.wantOK)
		}
	}
}

func TestIsBoolean(t *testing.T) {
	tests := []struct {
		value string
		want  bool
	}{
		{value: "yes", want: true},
		{value: "no", want: true},
		{value: "Yes", want: false},
		{value: "1", want: false},
	}

	for _, test := range tests {
		if got := IsBoolean(test.value); got != test.want {
			t.Errorf("IsBoolean(%q) = %v, want %v", test.value, got, test.want)
		}
	}
}

func TestListDumpDatabases(t *testing.T) {
	want := []string{DumpEffects, DumpTriggers, DumpEventTargets, DumpScopeTypes, DumpModifiers}
	if got := ListDumpDatabases(); !slices.Equal(got, want) {
		t.Errorf("ListDumpDatabases() = %v, want %v", got, want)
	}
}

func TestDialect_ListKeywords(t *testing.T) {
	isProgressElse := func(keyword Keyword) bool { return keyword.Parent == "progress_condition" }

	tests := []struct {
		id   game.ID
		want bool
	}{
		{id: game.CK3, want: false},
		{id: game.Vic3, want: true},
	}

	for _, test := range tests {
		dialect, _ := LookupDialect(test.id)
		if got := slices.ContainsFunc(dialect.ListKeywords(), isProgressElse); got != test.want {
			t.Errorf("ListKeywords() of %q lists the else of a progress condition: %v, want %v", test.id, got, test.want)
		}
	}
}

func TestDialect_LookupKeyword(t *testing.T) {
	vic3Dialect, _ := LookupDialect(game.Vic3)

	tests := []struct {
		shape      Shape
		parent     string
		key        string
		block      bool
		wantParent string
		wantShape  Shape
		wantOK     bool
	}{
		{shape: ShapeTriggers, key: "OR", block: true, wantShape: ShapeTriggers, wantOK: true},
		{shape: ShapeEffects, key: "if", block: true, wantShape: ShapeEnclosing, wantOK: true},
		{shape: ShapeTriggers, key: "limit", block: false, wantOK: false},
		{shape: ShapeEffects, parent: "progress_condition", key: "else", block: true, wantParent: "progress_condition", wantShape: ShapeEnclosing, wantOK: true},
		{shape: ShapeEffects, parent: "random_list", key: "10", block: true, wantParent: "random_list", wantShape: ShapeEffects, wantOK: true},
		{shape: ShapeTriggers, parent: "switch", key: "trigger", block: false, wantParent: "switch", wantOK: true},
		{shape: ShapeValue, key: "add", block: false, wantShape: ShapeValue, wantOK: true},
		{shape: ShapeTriggers, key: "add", block: false, wantOK: false},
		{shape: ShapeWidget, key: "if", block: true, wantOK: false},
		{shape: ShapeEffects, key: "every_vassal", block: true, wantOK: false},
	}

	for _, test := range tests {
		got, ok := vic3Dialect.LookupKeyword(test.shape, test.parent, test.key, test.block)
		if got.Parent != test.wantParent || got.Shape != test.wantShape || ok != test.wantOK {
			t.Errorf("LookupKeyword(%q, %q, %q, %v) = parent %q, shape %q, %v, want %q, %q, %v",
				test.shape, test.parent, test.key, test.block, got.Parent, got.Shape, ok,
				test.wantParent, test.wantShape, test.wantOK)
		}
	}
}

func TestDialect_ListBlockKeywords(t *testing.T) {
	ck3Dialect, _ := LookupDialect(game.CK3)

	var got []string
	for _, keyword := range ck3Dialect.ListBlockKeywords(ShapeDescription, "") {
		got = append(got, keyword.Key)
	}

	if want := []string{"first_valid", "random_valid", "triggered_desc", "trigger", "desc"}; !slices.Equal(got, want) {
		t.Errorf("ListBlockKeywords(%q, \"\") = %v, want %v", ShapeDescription, got, want)
	}
}

func TestMatchListIterator(t *testing.T) {
	tests := []struct {
		key     string
		wantKey string
		wantOK  bool
	}{
		{key: "every_vassal", wantKey: "every_*", wantOK: true},
		{key: "any_courtier", wantKey: "any_*", wantOK: true},
		{key: "ordered_child", wantKey: "ordered_*", wantOK: true},
		{key: "add_gold", wantKey: "", wantOK: false},
	}

	for _, test := range tests {
		got, ok := MatchListIterator(test.key)
		if got.Key != test.wantKey || ok != test.wantOK {
			t.Errorf("MatchListIterator(%q) = %q, %v, want %q, %v", test.key, got.Key, ok, test.wantKey, test.wantOK)
		}
	}
}

func TestLookupShapeRow(t *testing.T) {
	tests := []struct {
		shape      Shape
		wantCaller string
		wantOK     bool
	}{
		{shape: ShapeTriggers, wantCaller: CallTrigger, wantOK: true},
		{shape: ShapeWidget, wantCaller: GUIWidgetTypeCalls, wantOK: true},
		{shape: ShapeDescription, wantCaller: "", wantOK: true},
		{shape: ShapeEnclosing, wantCaller: "", wantOK: false},
	}

	for _, test := range tests {
		got, ok := LookupShapeRow(test.shape)
		if got.Caller != test.wantCaller || ok != test.wantOK {
			t.Errorf("LookupShapeRow(%q) = caller %q, %v, want %q, %v", test.shape, got.Caller, ok, test.wantCaller, test.wantOK)
		}
	}
}
