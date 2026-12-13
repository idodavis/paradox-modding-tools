package build

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/schema"
)

func TestDeclareDumps(t *testing.T) {
	dumps := ParseDumps(map[string][]byte{
		"effects.log": []byte("Effects:\n--------------------\n\nswitch - Picks a case\nswitch = {\n\ttrigger = x\n}\n" +
			"--------------------\n\ncustom_tooltip - Shows a text\n" +
			"--------------------\n\nevery_vassal - Iterate through all vassals\nevery_vassal = {\n\tlimit = { <triggers> }\n" +
			"\t<effects> }\n"),
		"triggers.log": []byte("Triggers:\n--------------------\n\nswitch - Picks a case\n" +
			"--------------------\n\nany_vassal - Iterate through all vassals\nany_vassal = {\n\tcount = 2\n\t<triggers> }\n"),
	})
	gameSchema := makeSchema()
	dialect, _ := schema.LookupDialect(game.CK3)
	declareDumps(gameSchema, dialect, dumps)

	switchEffect, _ := gameSchema.LookupDefinition(schema.DumpEffects, "switch")
	switchTrigger, _ := gameSchema.LookupDefinition(schema.DumpTriggers, "switch")
	everyVassal, _ := gameSchema.LookupDefinition(schema.DumpEffects, "every_vassal")
	anyVassal, _ := gameSchema.LookupDefinition(schema.DumpTriggers, "any_vassal")
	customTooltip, _ := gameSchema.LookupDefinition(schema.DumpEffects, "custom_tooltip")
	savedScope, _ := gameSchema.LookupPrefixed(schema.SavedScopes)
	tests := []struct {
		name string
		got  bool
	}{
		{name: "shared_key_shares_one_field", got: switchEffect.Field == switchTrigger.Field},
		{name: "lists_of_one_key_share_keys", got: everyVassal.Field.Children["count"] == anyVassal.Field.Children["count"]},
		{
			name: "row_gives_custom_tooltip_a_database",
			got: cmp.Equal(customTooltip.Field.Value,
				schema.Fact[schema.Expected]{Value: localizationKey, Source: schema.SourceDumps}),
		},
		{
			name: "scope_takes_a_saved_scope",
			got: cmp.Equal(savedScope.Field.Value, schema.Fact[schema.Expected]{
				Value:  schema.Expected{ValueType: schema.ValueTypeReference, Database: schema.SavedScopes},
				Source: schema.SourceRows,
			}),
		},
		{name: "list_with_no_target_iterates", got: everyVassal.Iterates},
	}

	for _, test := range tests {
		if !test.got {
			t.Errorf("declareDumps(): %s does not hold", test.name)
		}
	}
}

func TestSplitExample(t *testing.T) {
	tests := []struct {
		text          string
		wantSentences string
		wantExample   string
	}{
		{
			text:          "Adds a trait\nadd_trait = {\n  trait = brave\n}",
			wantSentences: "Adds a trait",
			wantExample:   "add_trait = {\n\ttrait = brave\n}",
		},
		{
			text:          "Iterate\nordered_holy_site = {\nlimit = { <triggers> }\n<effects> }",
			wantSentences: "Iterate",
			wantExample:   "ordered_holy_site = {\n\tlimit = { <triggers> }\n\t<effects>\n}",
		},
		{text: "Adds gold\nadd_gold = 10", wantSentences: "Adds gold\nadd_gold = 10"},
		{text: "Picks one\nx = { y } - a sentence", wantSentences: "Picks one\nx = { y } - a sentence"},
	}

	for _, test := range tests {
		sentences, example := splitExample(test.text)
		if sentences != test.wantSentences || example != test.wantExample {
			t.Errorf("splitExample(%q) = %q, %q, want %q, %q", test.text, sentences, example, test.wantSentences, test.wantExample)
		}
	}
}

func TestParseArguments(t *testing.T) {
	tests := []struct {
		name      string
		key       string
		sentences string
		example   string
		want      *schema.Field
		wantFirst string
	}{
		{
			name: "placeholder_type_and_optional_sample",
			key:  "add_trait", example: "add_trait = {\n\ttrait = <trait_key>\n\tforce = <bool>\n\t[ age = 10 ]\n}",
			want: &schema.Field{Source: schema.SourceDumps, Children: map[string]*schema.Field{
				"trait": dumpsField(schema.Facts{Value: dumpsFact(schema.Expected{ValueType: schema.ValueTypeReference, Database: "traits"})}),
				"force": dumpsField(schema.Facts{Value: dumpsFact(schema.Expected{ValueType: schema.ValueTypeBoolean})}),
				"age": dumpsField(schema.Facts{
					Required: schema.Fact[schema.Requirement]{Value: schema.RequirementOptional, Source: schema.SourceDumps},
					Cause:    schema.CauseUnknownLine,
				}),
			}},
			wantFirst: "trait",
		},
		{
			name: "what_a_block_holds",
			key:  "every_vassal", example: "every_vassal = {\n\tlimit = { <triggers> }\n\t<effects>\n}",
			want: &schema.Field{
				Source: schema.SourceDumps, Facts: schema.Facts{Shape: schema.Fact[schema.Shape]{Value: schema.ShapeEffects, Source: schema.SourceDumps}},
				Children: map[string]*schema.Field{
					"limit": dumpsField(schema.Facts{Shape: schema.Fact[schema.Shape]{Value: schema.ShapeTriggers, Source: schema.SourceDumps}}),
				},
			},
			wantFirst: "limit",
		},
		{
			name: "sentence_key_to_a_scope",
			key:  "marry", sentences: "Marries two characters\ntarget = <character>",
			want: &schema.Field{Source: schema.SourceDumps, Children: map[string]*schema.Field{
				"target": dumpsField(schema.Facts{Value: dumpsFact(schema.Expected{ValueType: schema.ValueTypeEventTarget, Scope: "character"})}),
			}},
		},
		{name: "no_keys", key: "die", sentences: "Kills the character"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, first := parseArguments(makeSchema(), test.key, test.sentences, test.example)
			if diff := cmp.Diff(test.want, got); diff != "" || first != test.wantFirst {
				t.Errorf("parseArguments() first key %q, want %q; field mismatch (-want +got):\n%s", first, test.wantFirst, diff)
			}
		})
	}
}

func TestFindPlaceholderShape(t *testing.T) {
	tests := []struct {
		placeholder string
		want        schema.Shape
		wantOK      bool
	}{
		{placeholder: "triggers>", want: schema.ShapeTriggers, wantOK: true},
		{placeholder: "character_trigger>", want: schema.ShapeTriggers, wantOK: true},
		{placeholder: "effects>", want: schema.ShapeEffects, wantOK: true},
		{placeholder: "character>", want: "characters"},
	}

	for _, test := range tests {
		if got, ok := findPlaceholderShape(test.placeholder); got != test.want || ok != test.wantOK {
			t.Errorf("findPlaceholderShape(%q) = %q, %t, want %q, %t", test.placeholder, got, ok, test.want, test.wantOK)
		}
	}
}

func TestResolveTraits(t *testing.T) {
	tests := []struct {
		traits string
		want   schema.Expected
		wantOK bool
	}{
		{traits: "<, <=, =, !=, >, >=", want: schema.Expected{ValueType: schema.ValueTypeNumber, Values: true}, wantOK: true},
		{traits: "<, <=, =, >, >= valid date", want: schema.Expected{ValueType: schema.ValueTypeDate}, wantOK: true},
		{traits: "yes/no", want: schema.Expected{ValueType: schema.ValueTypeBoolean}, wantOK: true},
		{
			traits: "class CTraitDatabase key", want: schema.Expected{ValueType: schema.ValueTypeReference, Database: "traits"},
			wantOK: true,
		},
		{traits: "class CNothingDatabase key"},
		{traits: "character scope", want: schema.Expected{ValueType: schema.ValueTypeEventTarget, Scope: "character"}, wantOK: true},
		{
			traits: "country tag/country scope", want: schema.Expected{ValueType: schema.ValueTypeEventTarget, Scope: "country"},
			wantOK: true,
		},
		{
			traits: "Valid values: male, female, and any",
			want:   schema.Expected{ValueType: schema.ValueTypeChoice, Choices: []string{"male", "female", "any"}}, wantOK: true,
		},
		{traits: "something else"},
	}

	for _, test := range tests {
		got, ok := resolveTraits(makeSchema(), test.traits)
		if diff := cmp.Diff(test.want, got); diff != "" || ok != test.wantOK {
			t.Errorf("resolveTraits(%q) = %t, want %t; mismatch (-want +got):\n%s", test.traits, ok, test.wantOK, diff)
		}
	}
}

// localizationKey is what a value that names a localization key takes.
var localizationKey = schema.Expected{ValueType: schema.ValueTypeReference, Database: schema.Localization}

// makeSchema returns a schema of a database of traits, filed under the words "trait", and of the
// scope type character.
func makeSchema() *schema.Schema {
	return &schema.Schema{
		Game: game.CK3,
		Databases: map[string]*schema.Database{
			"traits": {Name: "traits", Field: &schema.Field{}},
			schema.DumpScopeTypes: {Name: schema.DumpScopeTypes, Definitions: map[string]*schema.Definition{
				"character": {Database: schema.DumpScopeTypes, Key: "character", Runs: true},
			}},
		},
		TypeDatabases: map[string]string{"trait": "traits"},
	}
}

func dumpsFact(expected schema.Expected) schema.Fact[schema.Expected] {
	return schema.Fact[schema.Expected]{Value: expected, Source: schema.SourceDumps}
}

func dumpsField(facts schema.Facts) *schema.Field {
	return &schema.Field{Source: schema.SourceDumps, Facts: facts}
}
