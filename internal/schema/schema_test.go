package schema

import (
	"slices"
	"strings"
	"testing"

	"paradox-modding-tools/internal/files"
)

func TestSource_Outranks(t *testing.T) {
	tests := []struct {
		source Source
		other  Source
		want   bool
	}{
		{source: SourceRows, other: SourceDumps, want: true},
		{source: SourceDumps, other: SourceRows, want: false},
		{source: SourceDocFiles, other: SourceVanilla, want: true},
		{source: SourceVanilla, other: SourceVanilla, want: false},
		{source: SourceGuess, other: SourceNone, want: true},
		{source: SourceNone, other: SourceNone, want: false},
		{source: SourceNone, other: SourceGuess, want: false},
	}

	for _, test := range tests {
		if got := test.source.Outranks(test.other); got != test.want {
			t.Errorf("Source(%d).Outranks(%d) = %v, want %v", test.source, test.other, got, test.want)
		}
	}
}

func TestSource_CanAccuse(t *testing.T) {
	tests := []struct {
		source Source
		want   bool
	}{
		{source: SourceNone, want: false},
		{source: SourceRows, want: false},
		{source: SourceDumps, want: true},
		{source: SourceDocFiles, want: true},
		{source: SourceWiki, want: true},
		{source: SourceVanilla, want: false},
		{source: SourceGuess, want: false},
		{source: SourceDefinitions, want: true},
	}

	for _, test := range tests {
		if got := test.source.CanAccuse(); got != test.want {
			t.Errorf("Source(%d).CanAccuse() = %v, want %v", test.source, got, test.want)
		}
	}
}

func TestSource_Declares(t *testing.T) {
	tests := []struct {
		source Source
		want   bool
	}{
		{source: SourceNone, want: false},
		{source: SourceRows, want: true},
		{source: SourceDumps, want: true},
		{source: SourceDocFiles, want: true},
		{source: SourceWiki, want: false},
		{source: SourceVanilla, want: false},
	}

	for _, test := range tests {
		if got := test.source.Declares(); got != test.want {
			t.Errorf("Source(%d).Declares() = %v, want %v", test.source, got, test.want)
		}
	}
}

func TestSource_IsInferred(t *testing.T) {
	tests := []struct {
		source Source
		want   bool
	}{
		{source: SourceDumps, want: false},
		{source: SourceVanilla, want: true},
		{source: SourceGuess, want: true},
		{source: SourceDefinitions, want: false},
	}

	for _, test := range tests {
		if got := test.source.IsInferred(); got != test.want {
			t.Errorf("Source(%d).IsInferred() = %v, want %v", test.source, got, test.want)
		}
	}
}

func TestUnknownCause_Describe(t *testing.T) {
	causes := []UnknownCause{
		CauseScopeUnnamed, CauseListScope, CauseDocFileScope, CauseUnknownLine, CauseSeveralDatabases,
		CauseDumpsVersion, CauseTypeDatabases, CauseArgumentScope, CauseVanillaKey, CauseNoScopeType,
		CauseParameterScope, CauseStartScope, CauseUnlistedKey, CauseArgumentKey, CauseFieldFirst, CauseInferredKeys,
		CauseSavedScopeType, CauseParameterKey, CauseParameterType, CauseParameterGiven, CauseChainScope,
		CauseChainStep, CauseSavedScopeMissing, CausePrefixDatabase, CausePrefixScope, CauseDataCallStep,
		CauseUnregistered, CauseUnregisteredBefore, CauseMacroRepeated, CauseGUIEditor, CauseEventNamespaces,
		CausePriorityTie, CauseEntryModePrefix, CauseInject, CauseReplacePath,
	}

	for _, cause := range causes {
		if got := cause.Describe(); !strings.HasPrefix(got, "PMT does not ") || !strings.Contains(got, ", because ") {
			t.Errorf("%q.Describe() = %q, want a sentence that says what PMT does not do and why", cause, got)
		}
	}

	if got := UnknownCause("nothing").Describe(); got != "" {
		t.Errorf(`"nothing".Describe() = %q, want ""`, got)
	}
}

func TestFact_Resolve(t *testing.T) {
	tests := []struct {
		fact   Fact[string]
		value  string
		source Source
		want   Fact[string]
	}{
		{fact: Fact[string]{}, value: "new", source: SourceVanilla, want: Fact[string]{Value: "new", Source: SourceVanilla}},
		{
			fact: Fact[string]{Value: "old", Source: SourceVanilla}, value: "new", source: SourceDumps,
			want: Fact[string]{Value: "new", Source: SourceDumps},
		},
		{
			fact: Fact[string]{Value: "old", Source: SourceDumps}, value: "new", source: SourceDumps,
			want: Fact[string]{Value: "old", Source: SourceDumps},
		},
		{
			fact: Fact[string]{Value: "old", Source: SourceRows}, value: "new", source: SourceWiki,
			want: Fact[string]{Value: "old", Source: SourceRows},
		},
	}

	for _, test := range tests {
		got := test.fact
		got.Resolve(test.value, test.source)
		if got != test.want {
			t.Errorf("%+v.Resolve(%q, %d) gave %+v, want %+v", test.fact, test.value, test.source, got, test.want)
		}
	}
}

func TestFact_Take(t *testing.T) {
	tests := []struct {
		fact  Fact[string]
		other Fact[string]
		want  Fact[string]
	}{
		{
			fact: Fact[string]{Value: "old", Source: SourceWiki}, other: Fact[string]{},
			want: Fact[string]{Value: "old", Source: SourceWiki},
		},
		{
			fact: Fact[string]{Value: "old", Source: SourceWiki}, other: Fact[string]{Value: "new", Source: SourceDumps},
			want: Fact[string]{Value: "new", Source: SourceDumps},
		},
	}

	for _, test := range tests {
		got := test.fact
		got.Take(test.other)
		if got != test.want {
			t.Errorf("%+v.Take(%+v) gave %+v, want %+v", test.fact, test.other, got, test.want)
		}
	}
}

func TestSchema_MatchValue(t *testing.T) {
	schema := makeChainSchema()
	schema.Databases["laws"] = &Database{Name: "laws", Declaration: Declaration{FoldsCase: true}}

	tests := []struct {
		expected Expected
		text     string
		want     bool
	}{
		{expected: Expected{ValueType: ValueTypeBoolean}, text: "yes", want: true},
		{expected: Expected{ValueType: ValueTypeBoolean}, text: "maybe", want: false},
		{expected: Expected{ValueType: ValueTypeNumber}, text: "-1.5", want: true},
		{expected: Expected{ValueType: ValueTypeNumber}, text: "my_value", want: false},
		{expected: Expected{ValueType: ValueTypeDate}, text: "1066.9.15", want: true},
		{expected: Expected{ValueType: ValueTypeDate}, text: "1066", want: false},
		{expected: Expected{ValueType: ValueTypeChoice, Choices: []string{"left", "right"}}, text: `"left"`, want: true},
		{expected: Expected{ValueType: ValueTypeChoice, Choices: []string{"left"}}, text: "LEFT", want: false},
		{
			expected: Expected{ValueType: ValueTypeChoice, Database: "laws", Choices: []string{"left"}}, text: "LEFT",
			want: true,
		},
		{expected: Expected{ValueType: ValueTypeReference}, text: "brave", want: true},
		{expected: Expected{ValueType: ValueTypeReference}, text: "12", want: false},
		{expected: Expected{ValueType: ValueTypeEventTarget}, text: "root.father", want: true},
		{expected: Expected{ValueType: ValueTypeEventTarget}, text: "brave", want: false},
		{expected: Expected{ValueType: ValueTypeEventTarget, Database: "traits"}, text: "brave", want: true},
		{expected: Expected{ValueType: ValueTypeColor}, text: "red", want: false},
		{expected: Expected{ValueType: ValueTypeBlock}, text: "x", want: false},
		{expected: Expected{ValueType: ValueTypeText}, text: `"Any words"`, want: true},
		{expected: Expected{ValueType: ValueTypeText}, text: "12", want: false},
		{expected: Expected{ValueType: ValueTypeDataCall}, text: `"[GetPlayer.GetName]"`, want: true},
		{expected: Expected{ValueType: ValueTypeDataCall}, text: "GetPlayer", want: false},
		{expected: Expected{ValueType: ValueTypeUnknown}, text: "{", want: true},
	}

	for _, test := range tests {
		if got := schema.MatchValue(test.expected, test.text); got != test.want {
			t.Errorf("MatchValue(%+v, %q) = %v, want %v", test.expected, test.text, got, test.want)
		}
	}
}

func TestField_Take(t *testing.T) {
	field := &Field{Facts: Facts{Keys: Fact[string]{Value: "cultures", Source: SourceVanilla}}}
	field.Take(Facts{
		Default:     Fact[string]{Value: "yes", Source: SourceDocFiles},
		Description: Fact[string]{Value: "A trait.", Source: SourceDumps},
		Keys:        Fact[string]{Value: "traits", Source: SourceRows},
	})

	want := Facts{
		Default:     Fact[string]{Value: "yes", Source: SourceDocFiles},
		Description: Fact[string]{Value: "A trait.", Source: SourceDumps},
		Keys:        Fact[string]{Value: "cultures", Source: SourceVanilla},
	}
	if field.Default != want.Default || field.Description != want.Description || field.Keys != want.Keys {
		t.Errorf("Take() gave %+v, want %+v, with Keys left as it was", field.Facts, want)
	}
}

func TestField_BuildChild(t *testing.T) {
	field := &Field{}
	first := field.BuildChild("opinion", SourceVanilla)
	second := field.BuildChild("opinion", SourceDumps)

	if first != second || first.Source != SourceVanilla {
		t.Errorf("BuildChild() twice gave %p and %p with source %d, want one field with the first source, %d",
			first, second, first.Source, SourceVanilla)
	}
}

func TestSchema_FindDatabase(t *testing.T) {
	traits := &Database{Name: "traits", Declaration: Declaration{Folder: "common/traits"}}
	setup := &Database{Name: SetupFolder, Declaration: Declaration{Folder: SetupFolder}}
	schema := &Schema{
		Databases: map[string]*Database{"traits": traits, SetupFolder: setup},
		Setups:    []string{"setup/1337"},
	}

	tests := []struct {
		relativePath string
		stage        string
		want         *Database
	}{
		{relativePath: "common/traits/00_traits.txt", want: traits},
		{relativePath: "in_game/common/traits/sub/01_traits.txt", stage: "in_game", want: traits},
		{relativePath: "in_game/setup/1337/00_countries.txt", stage: "in_game", want: setup},
		{relativePath: "setup/start/00_countries.txt", want: nil},
		{relativePath: "common/unknown/00.txt", want: nil},
	}

	for _, test := range tests {
		got, ok := schema.FindDatabase(files.File{RelativePath: test.relativePath, Stage: test.stage})
		if got != test.want || ok != (test.want != nil) {
			t.Errorf("FindDatabase(%q) = %v, %v, want %v", test.relativePath, got, ok, test.want)
		}
	}
}

func TestSchema_LookupType(t *testing.T) {
	schema := &Schema{Databases: map[string]*Database{
		"events": {Declaration: Declaration{DatabaseType: TypeEvent}},
		"traits": {},
	}}

	tests := []struct {
		database string
		want     DatabaseType
		wantOK   bool
	}{
		{database: "events", want: TypeEvent, wantOK: true},
		{database: "traits", want: "", wantOK: false},
		{database: "missing", want: "", wantOK: false},
	}

	for _, test := range tests {
		got, ok := schema.LookupType(test.database)
		if got != test.want || ok != test.wantOK {
			t.Errorf("LookupType(%q) = %q, %v, want %q, %v", test.database, got, ok, test.want, test.wantOK)
		}
	}
}

func TestSchema_FindDatabaseByClass(t *testing.T) {
	traits, innovations := &Database{Name: "traits"}, &Database{Name: "culture/innovations"}
	schema := &Schema{
		Databases:     map[string]*Database{"traits": traits, "culture/innovations": innovations},
		TypeDatabases: map[string]string{"trait": "traits"},
	}

	tests := []struct {
		dumpClassName string
		want          *Database
	}{
		{dumpClassName: "CTraitDatabase", want: traits},
		{dumpClassName: "CCultureInnovationTypeDatabase", want: innovations},
		{dumpClassName: "CCultureTraditionDatabase", want: nil},
		{dumpClassName: "CUnknownDatabase", want: nil},
	}

	for _, test := range tests {
		got, ok := schema.FindDatabaseByClass(test.dumpClassName)
		if got != test.want || ok != (test.want != nil) {
			t.Errorf("FindDatabaseByClass(%q) = %v, %v, want %v", test.dumpClassName, got, ok, test.want)
		}
	}
}

func TestSchema_ResolveTypeDatabase(t *testing.T) {
	schema := &Schema{TypeDatabases: map[string]string{"government": "governments", "faith": ""}}

	tests := []struct {
		dataType  string
		want      string
		wantCause UnknownCause
	}{
		{dataType: "Government", want: "governments"},
		{dataType: "GovernmentType", want: "governments"},
		{dataType: "Faith", wantCause: CauseTypeDatabases},
		{dataType: "FaithType", wantCause: CauseTypeDatabases},
		{dataType: "Character"},
	}

	for _, test := range tests {
		got, cause := schema.ResolveTypeDatabase(test.dataType)
		if got != test.want || cause != test.wantCause {
			t.Errorf("ResolveTypeDatabase(%q) = %q, %q, want %q, %q", test.dataType, got, cause, test.want,
				test.wantCause)
		}
	}
}

func TestSchema_LookupDefinition(t *testing.T) {
	schema := makeChainSchema()

	tests := []struct {
		database string
		key      string
		want     string
	}{
		{database: DumpTriggers, key: "has_trait", want: "has_trait"},
		{database: DumpTriggers, key: "HAS_TRAIT", want: "has_trait"},
		{database: DumpTriggers, key: "add_gold"},
		{database: "nowhere", key: "has_trait"},
	}

	for _, test := range tests {
		definition, ok := schema.LookupDefinition(test.database, test.key)
		if got := describeFound(definition, ok); got != test.want {
			t.Errorf("LookupDefinition(%q, %q) = %q, want %q", test.database, test.key, got, test.want)
		}
	}
}

func TestSchema_FindDefinition(t *testing.T) {
	schema := makeChainSchema()

	tests := []struct {
		key  string
		want string
	}{
		{key: "add_gold", want: DumpEffects},
		{key: "has_trait", want: DumpTriggers},
		{key: "father", want: DumpEventTargets},
		{key: "both", want: DumpEffects},
		{key: "brave"},
	}

	for _, test := range tests {
		got := ""
		if definition, ok := schema.FindDefinition(test.key); ok {
			got = definition.Database
		}

		if got != test.want {
			t.Errorf("FindDefinition(%q) found one of %q, want one of %q", test.key, got, test.want)
		}
	}
}

func TestSchema_DeclaresModifier(t *testing.T) {
	schema := makeChainSchema()

	tests := []struct {
		key  string
		want bool
	}{
		{key: "monthly_prestige", want: true},
		{key: "brave", want: false},
	}

	for _, test := range tests {
		if got := schema.DeclaresModifier(test.key); got != test.want {
			t.Errorf("DeclaresModifier(%q) = %v, want %v", test.key, got, test.want)
		}
	}

	if got := (&Schema{}).DeclaresModifier("monthly_prestige"); got {
		t.Errorf("DeclaresModifier of a schema with no dumps = %v, want false", got)
	}
}

func TestSchema_ModifierDatabase(t *testing.T) {
	tests := []struct {
		modifierTypes string
		want          string
	}{
		{modifierTypes: "modifier_type_definitions", want: "modifier_type_definitions"},
		{modifierTypes: "", want: modifierFormats},
	}

	for _, test := range tests {
		schema := &Schema{ModifierTypes: test.modifierTypes}
		if got := schema.ModifierDatabase(); got != test.want {
			t.Errorf("ModifierDatabase() with modifier types %q = %q, want %q", test.modifierTypes, got, test.want)
		}
	}
}

func TestSchema_FindKeyCall(t *testing.T) {
	schema := makeChainSchema()

	tests := []struct {
		key  string
		want string
	}{
		{key: "aptitude(court_jester)", want: "aptitude"},
		{key: "culture(scope:target)", want: "culture"},
		{key: "title(scope:target)", want: "title:"},
		{key: "unknown(root)"},
		{key: "aptitude"},
	}

	for _, test := range tests {
		_, definition, ok := schema.FindKeyCall(test.key, 0)
		if got := describeFound(definition, ok); got != test.want {
			t.Errorf("FindKeyCall(%q) found %q, want %q", test.key, got, test.want)
		}
	}
}

func TestSchema_ListStarKeys(t *testing.T) {
	schema := makeChainSchema()
	triggers := schema.Databases[DumpTriggers]
	relation, holder, courtHolder := triggers.Definitions["has_relation_*"], triggers.Definitions["*_holder"],
		triggers.Definitions["court_*_holder"]

	tests := []struct {
		database string
		key      string
		want     []*Definition
	}{
		{database: DumpTriggers, key: "has_relation_rival", want: []*Definition{relation}},
		{database: DumpTriggers, key: "HAS_RELATION_RIVAL", want: []*Definition{relation}},
		{database: DumpTriggers, key: "has_relation_friend", want: []*Definition{holder}},
		{database: DumpTriggers, key: "court_jester_holder", want: []*Definition{courtHolder}},
		{database: DumpTriggers, key: "title_holder", want: []*Definition{holder}},
		{database: DumpTriggers, key: "has_relation_"},
		{database: DumpTriggers, key: "has_relation_a.b"},
		{database: DumpTriggers, key: "brave"},
		{database: DumpTriggers, key: "has_trait"},
		{database: "nowhere", key: "has_relation_rival"},
	}

	for _, test := range tests {
		got := schema.ListStarKeys(test.database, test.key)
		if !slices.Equal(got, test.want) {
			t.Errorf("ListStarKeys(%q, %q) = %v, want %v", test.database, test.key, listKeys(got), listKeys(test.want))
		}
	}
}

func TestSchema_JoinNested(t *testing.T) {
	schema := &Schema{Databases: map[string]*Database{"defines": {Declaration: Declaration{Separator: "|"}}}}

	tests := []struct {
		database string
		holder   string
		key      string
		want     string
	}{
		{database: "defines.define", holder: "NAI", key: "X", want: "NAI|X"},
		{database: "defines.define", holder: "", key: "X", want: "X"},
		{database: "laws.policy", holder: "law", key: "X", want: "X"},
		{database: "defines", holder: "NAI", key: "X", want: "X"},
	}

	for _, test := range tests {
		if got := schema.JoinNested(test.database, test.holder, test.key); got != test.want {
			t.Errorf("JoinNested(%q, %q, %q) = %q, want %q", test.database, test.holder, test.key, got, test.want)
		}
	}
}

func TestSchema_SplitNested(t *testing.T) {
	schema := &Schema{Databases: map[string]*Database{"defines": {Declaration: Declaration{Separator: "|"}}}}

	tests := []struct {
		database string
		nested   string
		want     string
	}{
		{database: "defines.define", nested: "NAI|X", want: "X"},
		{database: "defines.define", nested: "X", want: "X"},
		{database: "laws.policy", nested: "a|b", want: "a|b"},
	}

	for _, test := range tests {
		if got := schema.SplitNested(test.database, test.nested); got != test.want {
			t.Errorf("SplitNested(%q, %q) = %q, want %q", test.database, test.nested, got, test.want)
		}
	}
}

func TestSchema_LookupScripted(t *testing.T) {
	gameEffect, modEffect, newEffect := &Definition{Key: "my_effect"}, &Definition{Key: "my_effect"},
		&Definition{Key: "new_effect"}
	lawA := &Definition{Key: "law_a"}
	schema := &Schema{Databases: map[string]*Database{
		"scripted_effects": {Name: "scripted_effects", Definitions: map[string]*Definition{"my_effect": gameEffect}},
		"laws": {
			Name: "laws", Declaration: Declaration{FoldsCase: true}, Definitions: map[string]*Definition{"law_a": lawA},
		},
	}}

	tests := []struct {
		name     string
		winners  map[string]*Definition
		database string
		key      string
		want     *Definition
		wantOK   bool
	}{
		{name: "the_game_own", database: "scripted_effects", key: "my_effect", want: gameEffect, wantOK: true},
		{
			name:     "the_workspace_winner",
			winners:  map[string]*Definition{"scripted_effects:my_effect": modEffect},
			database: "scripted_effects",
			key:      "my_effect",
			want:     modEffect,
			wantOK:   true,
		},
		{
			name:     "no_copy_left",
			winners:  map[string]*Definition{"scripted_effects:my_effect": nil},
			database: "scripted_effects",
			key:      "my_effect",
		},
		{
			name:     "only_a_mod_defines_it",
			winners:  map[string]*Definition{"scripted_effects:new_effect": newEffect},
			database: "scripted_effects",
			key:      "new_effect",
			want:     newEffect,
			wantOK:   true,
		},
		{name: "in_any_letter_case", database: "laws", key: "LAW_A", want: lawA, wantOK: true},
		{name: "not_defined", database: "scripted_effects", key: "other_effect"},
		{name: "no_such_database", database: "scripted_triggers", key: "my_effect"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, ok := schema.LookupScripted(test.winners, test.database, test.key)
			if got != test.want || ok != test.wantOK {
				t.Errorf("LookupScripted(%v, %q, %q) = %+v, %v, want %+v, %v",
					test.winners, test.database, test.key, got, ok, test.want, test.wantOK)
			}
		})
	}
}

func TestWalkField(t *testing.T) {
	field := &Field{}
	field.BuildChild("b", SourceRows).BuildChild("c", SourceRows)
	field.BuildChild("a", SourceRows)

	var got []string
	WalkField(field, func(key string, _ *Field) { got = append(got, key) })

	if want := []string{"a", "b", "c"}; !slices.Equal(got, want) {
		t.Errorf("WalkField() visited %v, want %v", got, want)
	}
}

func TestIsStartDatabase(t *testing.T) {
	tests := []struct {
		database string
		want     bool
	}{
		{database: SetupFolder, want: true},
		{database: SetupFolder + ".character", want: true},
		{database: "setup/startup", want: false},
		{database: "traits", want: false},
	}

	for _, test := range tests {
		if got := IsStartDatabase(test.database); got != test.want {
			t.Errorf("IsStartDatabase(%q) = %v, want %v", test.database, got, test.want)
		}
	}
}

func TestToPhrase(t *testing.T) {
	tests := []struct {
		text string
		want string
	}{
		{text: "GovernmentType", want: "government type"},
		{text: "government_type", want: "government type"},
		{text: "Building2Type", want: "building2 type"},
		{text: "GUI", want: "gui"},
	}

	for _, test := range tests {
		if got := ToPhrase(test.text); got != test.want {
			t.Errorf("ToPhrase(%q) = %q, want %q", test.text, got, test.want)
		}
	}
}

func TestJoinList(t *testing.T) {
	tests := []struct {
		texts       []string
		conjunction string
		want        string
	}{
		{texts: nil, conjunction: "and", want: ""},
		{texts: []string{"A"}, conjunction: "and", want: "A"},
		{texts: []string{"A", "B"}, conjunction: "or", want: "A or B"},
		{texts: []string{"A", "B", "C"}, conjunction: "and", want: "A, B and C"},
	}

	for _, test := range tests {
		if got := JoinList(test.texts, test.conjunction); got != test.want {
			t.Errorf("JoinList(%q, %q) = %q, want %q", test.texts, test.conjunction, got, test.want)
		}
	}
}

// makeChainSchema returns a schema with a few definitions of the dumps of each database.
func makeChainSchema() *Schema {
	culturesKey := &Field{Facts: Facts{Value: Fact[Expected]{
		Value: Expected{ValueType: ValueTypeReference, Database: "culture/cultures"}, Source: SourceDumps,
	}}}
	holder := &Definition{Key: "*_holder"}

	return &Schema{Databases: map[string]*Database{
		DumpEffects: makeDatabase(DumpEffects, &Definition{Key: "add_gold"}, &Definition{Key: "both"}),
		DumpTriggers: makeDatabase(DumpTriggers,
			&Definition{Key: "has_trait"}, &Definition{Key: "both"}, &Definition{Key: "aptitude"},
			&Definition{Key: "has_relation_*", StarDatabases: []string{"relations"}},
			&Definition{Key: "has_relation_friend", StarKeys: []*Definition{holder}},
			holder, &Definition{Key: "court_*_holder"},
		),
		DumpEventTargets: makeDatabase(DumpEventTargets,
			&Definition{Key: EventTargetRoot}, &Definition{Key: EventTargetThis}, &Definition{Key: EventTargetPrevious},
			&Definition{Key: "father", Scopes: []string{"character"}, Target: "character"},
			&Definition{Key: "culture", Scopes: []string{"character"}, Target: "culture"},
			&Definition{Key: "culture:", Prefixed: true, Scopes: []string{"character"}, Target: "culture", Field: culturesKey},
			&Definition{Key: "title:", Prefixed: true, Target: "title"},
			&Definition{Key: "scope:", Prefixed: true},
			&Definition{Key: "wild_target", Wild: true},
			&Definition{Key: "num_vassals", Scopes: []string{"character"}},
		),
		DumpScopeTypes: makeDatabase(DumpScopeTypes,
			&Definition{Key: "character", Runs: true}, &Definition{Key: "none", Runs: true}, &Definition{Key: "value"},
		),
		DumpModifiers: makeDatabase(DumpModifiers, &Definition{Key: "monthly_prestige"}),
	}}
}

// makeDatabase returns a database of the given definitions, each given the database's name, with
// its keys sorted and its star keys listed.
func makeDatabase(name string, definitions ...*Definition) *Database {
	database := &Database{Name: name, Definitions: map[string]*Definition{}}
	for _, definition := range definitions {
		definition.Database = name
		database.Definitions[definition.Key] = definition
		database.Keys = append(database.Keys, definition.Key)
		if strings.Contains(definition.Key, "*") {
			database.StarKeys = append(database.StarKeys, definition)
		}
	}

	slices.Sort(database.Keys)

	return database
}

// describeFound returns "" where a lookup found nothing.
func describeFound(definition *Definition, ok bool) string {
	if !ok {
		return ""
	}

	return definition.Key
}

func listKeys(definitions []*Definition) []string {
	keys := make([]string, len(definitions))
	for position, definition := range definitions {
		keys[position] = definition.Key
	}

	return keys
}
