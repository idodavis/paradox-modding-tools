package walk

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/schema"
)

func TestReference_ToID(t *testing.T) {
	reference := Reference{Database: "traits", Key: "brave"}
	if got := reference.ToID(); got != "traits:brave" {
		t.Errorf("Reference{traits, brave}.ToID() = %q, want %q", got, "traits:brave")
	}
}

func TestDescribeReference(t *testing.T) {
	got := DescribeReference(Reference{Database: "scripted_effects", Key: "my_effect"})
	want := map[string]string{"key": "my_effect", "database": "scripted effect"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("DescribeReference(scripted_effects:my_effect) (-want +got):\n%s", diff)
	}
}

func TestBuildDocument(t *testing.T) {
	gameSchema := makeWalkSchema()
	tests := []struct {
		name string
		file files.File
		text string
		want []walked
	}{
		{
			name: "script",
			file: makeWalkFile("common/traits/traits.txt"),
			text: "brave = { icon = x }",
			want: []walked{
				{},
				{Key: "brave", Category: CategoryDefinition},
				{Key: "icon", Category: CategoryField, References: []string{"file:gfx/interface/icons/traits/x"}},
			},
		},
		{
			name: "localization",
			file: makeWalkFile("localization/english/x_l_english.yml"),
			text: "l_english:\n greeting:0 \"Hello $name$\"\n",
			want: []walked{{Category: CategoryDefinition, References: []string{"localization:name"}}},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			document := BuildDocument(gameSchema, test.file, files.Text{Text: test.text}, nil)
			got := listWalked(slices.Concat(document.Contexts, document.LocalizationContexts))
			if diff := cmp.Diff(test.want, got); diff != "" {
				t.Errorf("BuildDocument(%q) contexts (-want +got):\n%s", test.text, diff)
			}

			if document.ContentHash != jomini.HashText(test.text) {
				t.Errorf("BuildDocument(%q) hash = %q, want the text's own", test.text, document.ContentHash)
			}
		})
	}
}

func TestWalk(t *testing.T) {
	gameSchema := makeWalkSchema()

	const character = "character"
	tests := []struct {
		name      string
		immediate string
		want      []walked
	}{
		{
			name:      "event_target_moves_the_scope",
			immediate: "add_gold = 10 father = { add_gold = 5 }",
			want: []walked{
				{Key: "add_gold", Category: CategoryEffectOrTrigger, Scope: character, Cause: schema.CauseStartScope,
					References: []string{"effects:add_gold"}},
				{Key: "father", Category: CategoryEventTarget, Scope: character, Cause: schema.CauseStartScope,
					References: []string{"links:father"}},
				{Key: "add_gold", Category: CategoryEffectOrTrigger, Scope: character, References: []string{"effects:add_gold"}},
			},
		},
		{
			name:      "saved_scope_read_back",
			immediate: "save_scope_as = target scope:target = { add_gold = 1 }",
			want: []walked{
				{Key: "save_scope_as", Category: CategoryEffectOrTrigger, Scope: character, Cause: schema.CauseStartScope,
					References: []string{"effects:save_scope_as"}},
				{Key: "scope:target", Category: CategoryEventTarget, Scope: character, Cause: schema.CauseStartScope,
					References: []string{"links:scope:"}},
				{Key: "add_gold", Category: CategoryEffectOrTrigger, Scope: character, References: []string{"effects:add_gold"}},
			},
		},
		{
			name:      "list_of_no_scope_type",
			immediate: "every_courtier = { add_gold = 1 }",
			want: []walked{
				{Key: "every_courtier", Category: CategoryEffectOrTrigger, Cause: schema.CauseListScope,
					References: []string{"effects:every_courtier"}},
				{Key: "add_gold", Category: CategoryEffectOrTrigger, Cause: schema.CauseListScope, References: []string{"effects:add_gold"}},
			},
		},
		{
			name:      "key_with_a_parameter",
			immediate: "$KEY$ = { add_gold = 1 }",
			want: []walked{
				{Key: "$KEY$", Category: CategoryParameter, Cause: schema.CauseParameterKey},
				{Key: "add_gold", Category: CategoryEffectOrTrigger, Cause: schema.CauseParameterKey, References: []string{"effects:add_gold"}},
			},
		},
		{
			name:      "call_of_a_scripted_effect",
			immediate: "my_effect = { TARGET = root }",
			want: []walked{
				{Key: "my_effect", Category: CategoryCall, Cause: schema.CauseParameterScope,
					References: []string{"scripted_effects:my_effect"}},
				{Key: "TARGET", Category: CategoryField, Cause: schema.CauseParameterScope, References: []string{"links:root"}},
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// statements 1 to 3 are the namespace, the event and its immediate block
			text := "namespace = test\ntest.1 = { immediate = { " + test.immediate + " } }"
			contexts, _ := Walk(gameSchema, jomini.Parse(text), makeWalkFile("events/test.txt"), nil, nil)
			if diff := cmp.Diff(test.want, listWalked(contexts[4:])); diff != "" {
				t.Errorf("Walk(%q) inside immediate (-want +got):\n%s", text, diff)
			}
		})
	}
}

func TestWalk_Findings(t *testing.T) {
	gameSchema := makeWalkSchema()
	tests := []struct {
		name         string
		relativePath string
		text         string
		want         []CheckID
	}{
		{
			name:         "wrong_scope",
			relativePath: "events/test.txt",
			text:         "namespace = test\ntest.1 = { immediate = { father = { culture = { add_gold = 5 } } } }",
			want:         []CheckID{CheckScope},
		},
		{
			name:         "unknown_key",
			relativePath: "common/traits/traits.txt",
			text:         "brave = { strange = 1 }",
			want:         []CheckID{CheckUnknownKey},
		},
		{
			name:         "else_without_if",
			relativePath: "events/test.txt",
			text:         "namespace = test\ntest.1 = { immediate = { else = { add_gold = 1 } } }",
			want:         []CheckID{CheckFollows},
		},
		{
			name:         "else_after_if",
			relativePath: "events/test.txt",
			text:         "namespace = test\ntest.1 = { immediate = { if = { } else = { } } }",
		},
		{
			name:         "wrong_namespace",
			relativePath: "events/test.txt",
			text:         "namespace = test\nother.1 = { }",
			want:         []CheckID{CheckNamespace},
		},
		{
			name:         "missing_and_unknown_arguments",
			relativePath: "events/test.txt",
			text:         "namespace = test\ntest.1 = { immediate = { my_effect = { OTHER = 1 } } }",
			want:         []CheckID{CheckArgument, CheckArgument},
		},
		{
			name:         "parameter_the_holder_gives",
			relativePath: "common/scripted_effects/effects.txt",
			text:         "my_effect = { my_effect = { } }",
		},
		{
			name:         "inline_definition_called_above_it",
			relativePath: "events/test.txt",
			text:         "namespace = test\ntest.1 = { immediate = { inline_effect = { } } }\nscripted_effect inline_effect = { add_gold = $AMOUNT$ }",
			want:         []CheckID{CheckArgument},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, findings := Walk(gameSchema, jomini.Parse(test.text), makeWalkFile(test.relativePath), nil, nil)
			var got []CheckID
			for _, finding := range findings {
				got = append(got, finding.Check)
			}

			if !slices.Equal(got, test.want) {
				t.Errorf("Walk(%q) findings = %v, want %v", test.text, got, test.want)
			}
		})
	}
}

func TestWalkDeclarations(t *testing.T) {
	gameSchema := makeWalkSchema()
	tests := []struct {
		name         string
		relativePath string
		text         string
		want         []string
	}{
		{
			name:         "body_that_takes_parameters",
			relativePath: "common/scripted_effects/effects.txt",
			text:         "my_effect = { add_gold = $AMOUNT$ }",
			want:         []string{"", "my_effect", "add_gold"},
		},
		{
			name:         "definition_that_takes_none",
			relativePath: "common/traits/traits.txt",
			text:         "brave = { icon = x }",
			want:         []string{"", "brave", ""},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			contexts := walkDeclarations(gameSchema, jomini.Parse(test.text), makeWalkFile(test.relativePath), nil, nil)
			var got []string
			for _, context := range contexts {
				got = append(got, context.Key)
			}

			if !slices.Equal(got, test.want) {
				t.Errorf("walkDeclarations(%q) keys = %q, want %q", test.text, got, test.want)
			}
		})
	}
}

func TestLocalizations(t *testing.T) {
	gameSchema := makeWalkSchema()
	gameSchema.Concepts = "game_concepts"
	text := "l_english:\n faith:0 \"#bold [faith|E]#! @gold_icon! $other$\"\n"
	_, localizations, _ := loc.Parse(text, "localization/english/x_l_english.yml")

	want := []walked{{
		Category: CategoryDefinition,
		References: []string{
			"gui.format:bold", "game_concepts:faith", "gui.texticon:gold_icon", "localization:other",
		},
	}}
	if diff := cmp.Diff(want, listWalked(Localizations(gameSchema, localizations))); diff != "" {
		t.Errorf("Localizations(%q) (-want +got):\n%s", text, diff)
	}
}

func TestListDataCallReferences(t *testing.T) {
	gameSchema := makeDataCallSchema()
	tests := []struct {
		text string
		want []string
	}{
		{text: "Concept('faith')", want: []string{"game_concepts:faith"}},
		{text: "GetDefine('NAI', 'X')", want: []string{"defines:NAI", "defines.define:X"}},
		{text: "GetPlayer.GetName"},
		{text: "Unknown('x')", want: []string{":x"}},
	}

	for _, test := range tests {
		dataCall := parseDataCall(t, test.text)
		var got []string
		for _, reference := range ListDataCallReferences(gameSchema, dataCall, "") {
			got = append(got, reference.ToID())
		}

		if !slices.Equal(got, test.want) {
			t.Errorf("ListDataCallReferences(%q) = %q, want %q", test.text, got, test.want)
		}
	}
}

func TestFindCallee(t *testing.T) {
	gameSchema := makeWalkSchema()
	gameSchema.Databases[schema.DumpTriggers].Definitions["aptitude"] = &schema.Definition{Key: "aptitude"}
	tree := jomini.Parse("aptitude(court_jester) = 1\n\"has_trait\" = brave\nunknown(root) = 1\n")

	want := []string{"aptitude", "has_trait", "unknown(root)"}
	for position, key := range want {
		statement := int32(position + 1)
		if got := FindCallee(gameSchema, tree, statement); got != key {
			t.Errorf("FindCallee of statement %d = %q, want %q", statement, got, key)
		}
	}
}

// walked is what a test reads of a context.
type walked struct {
	Key        string
	Category   Category
	Scope      string
	Cause      schema.UnknownCause
	References []string
}

func listWalked(contexts []Context) []walked {
	all := make([]walked, len(contexts))
	for position, context := range contexts {
		all[position] = walked{Key: context.Key, Category: context.Category, Scope: context.Scope, Cause: context.Cause}
		for _, reference := range context.References {
			all[position].References = append(all[position].References, reference.ToID())
		}
	}

	return all
}

func makeWalkFile(relativePath string) files.File {
	return files.File{Path: relativePath, RelativePath: relativePath, Format: files.Classify(relativePath)}
}

// makeWalkSchema returns a CK3 schema of a few effects, triggers and event targets, and of the
// events, traits and scripted effects databases as the game's rows declare them.
func makeWalkSchema() *schema.Schema {
	dialect, _ := schema.LookupDialect(game.CK3)
	declared := func(shape schema.Shape) *schema.Field {
		return &schema.Field{Source: schema.SourceRows, Facts: schema.Facts{Shape: schema.Fact[schema.Shape]{Value: shape, Source: schema.SourceRows}}}
	}
	taking := func(valueType schema.ValueType, database string, source schema.Source) *schema.Field {
		expected := schema.Expected{ValueType: valueType, Database: database}

		return &schema.Field{Source: source, Facts: schema.Facts{Value: schema.Fact[schema.Expected]{Value: expected, Source: source}}}
	}
	traitsKey := taking(schema.ValueTypeReference, "traits", schema.SourceDumps)
	target := &schema.Field{Source: schema.SourceDefinitions}

	gameSchema := &schema.Schema{
		Game: game.CK3, Events: "events",
		InlineDatabases: map[string]string{"scripted_effect": "scripted_effects"},
		Callees:         map[string][]string{schema.CallEffect: {"scripted_effects"}},
		Databases: map[string]*schema.Database{
			schema.DumpEffects: makeDatabase(schema.DumpEffects,
				&schema.Definition{Key: "add_gold", Scopes: []string{"character"}},
				&schema.Definition{Key: "add_trait", Scopes: []string{"character"}, Field: traitsKey},
				&schema.Definition{Key: "every_courtier", Scopes: []string{"character"}, Iterates: true},
				&schema.Definition{Key: "save_scope_as"}, &schema.Definition{Key: "if"}, &schema.Definition{Key: "else"},
			),
			schema.DumpTriggers: makeDatabase(schema.DumpTriggers,
				&schema.Definition{Key: "has_trait", Scopes: []string{"character"}, Field: traitsKey},
			),
			schema.DumpEventTargets: makeDatabase(schema.DumpEventTargets,
				&schema.Definition{Key: schema.EventTargetRoot}, &schema.Definition{Key: schema.EventTargetThis},
				&schema.Definition{Key: schema.EventTargetPrevious},
				&schema.Definition{Key: "father", Scopes: []string{"character"}, Target: "character"},
				&schema.Definition{Key: "culture", Scopes: []string{"character"}, Target: "culture"},
				&schema.Definition{Key: "scope:", Prefixed: true},
			),
			schema.DumpScopeTypes: makeDatabase(schema.DumpScopeTypes,
				&schema.Definition{Key: "character", Runs: true}, &schema.Definition{Key: "culture", Runs: true},
			),
		},
	}

	for folder, field := range map[string]*schema.Field{
		"events": {Source: schema.SourceDocFiles, Children: map[string]*schema.Field{
			"immediate": declared(schema.ShapeEffects), "trigger": declared(schema.ShapeTriggers),
		}},
		"common/traits": {Source: schema.SourceDocFiles, Children: map[string]*schema.Field{
			"icon":      {Source: schema.SourceDocFiles},
			"opposites": taking(schema.ValueTypeReference, "traits", schema.SourceDocFiles),
			"group":     taking(schema.ValueTypeReference, "traits", schema.SourceVanilla),
			"level":     taking(schema.ValueTypeNumber, "", schema.SourceDocFiles),
			"born":      taking(schema.ValueTypeDate, "", schema.SourceDocFiles),
		}},
		"common/scripted_effects": {},
		"common/defines":          {},
	} {
		declaration, _ := dialect.FindDeclaration(folder)
		declaration.Folder = folder
		declaration.Nestings = dialect.ListNestings(declaration)
		database := makeDatabase(schema.ToDatabase(folder))
		database.Declaration, database.Field = declaration, field
		database.WinnerRule = dialect.ResolveWinnerRule(declaration, database.Name)
		gameSchema.Databases[database.Name] = database
	}

	gameSchema.Databases["scripted_effects"].Definitions["my_effect"] = &schema.Definition{
		Database: "scripted_effects", Key: "my_effect", Field: &schema.Field{Children: map[string]*schema.Field{"TARGET": target}},
	}

	return gameSchema
}

// makeDatabase returns a database of the given definitions, each given the database's name, with
// its keys sorted and its star keys listed.
func makeDatabase(name string, definitions ...*schema.Definition) *schema.Database {
	database := &schema.Database{Name: name, Definitions: map[string]*schema.Definition{}}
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
