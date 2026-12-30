package lang

import (
	"slices"
	"testing"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/facts"
)

func TestSchema_WalkSavedScope(t *testing.T) {
	const character, title = "character", "landed_title"
	effects := map[string]*Symbol{
		"save_scope_as": {
			Kind: SymbolEffect,
			Field: &Spec{
				Source: facts.Certain, ValueKind: ValueReference, Database: SavedScopesDatabase, Defines: true,
			},
		},
		"add_gold": {Kind: SymbolEffect, Scopes: []string{character}, Source: facts.Certain},
	}
	for key, sym := range effects {
		sym.Database, sym.Key = EffectsDatabase, key
	}

	branch := &Spec{ValueKind: ValueBlock, Shape: ShapeEffects}
	built := &Schema{
		Constructs: []*Symbol{
			{Key: "if", Kind: SymbolConditional, Field: branch},
			{Key: "else", Kind: SymbolConditional, Field: branch},
		},
		Databases: map[string]*Database{
			"my_effects": {
				Name:  "my_effects",
				Files: []string{"common/my_effects"},
				Field: &Spec{Shape: ShapeEffects, Scope: character},
			},
			EffectsDatabase: {Name: EffectsDatabase, Symbols: effects},
			EventTargetsDatabase: {Name: EventTargetsDatabase, Symbols: map[string]*Symbol{
				"scope:":         {Database: EventTargetsDatabase, Key: "scope:"},
				"capital_county": {Database: EventTargetsDatabase, Key: "capital_county", Target: title},
			}},
			ScopeTypesDatabase: {Name: ScopeTypesDatabase, Symbols: map[string]*Symbol{
				character: {Key: character, Runs: true},
				title:     {Key: title, Runs: true},
			}},
		},
	}

	tests := []struct {
		name string
		text string
		want int
	}{
		{
			name: "two_types",
			text: "e = { if = { save_scope_as = target } else = { capital_county = { save_scope_as = target } } " +
				"scope:target = { add_gold = 1 } }",
		},
		{
			name: "one_type",
			text: "e = { capital_county = { save_scope_as = target } scope:target = { add_gold = 1 } }",
			want: 1,
		},
		{
			name: "one_type_and_an_unknown",
			text: "e = { capital_county = { save_scope_as = target } scope:x = { save_scope_as = target } " +
				"scope:target = { add_gold = 1 } }",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			file := game.File{RelativePath: "common/my_effects/a.txt", Format: game.FormatScript}
			_, diagnostics := built.Walk(jomini.Parse(test.text), file, nil)
			got := 0
			for _, diag := range diagnostics {
				if diag.Code == CheckWrongScope {
					got++
				}
			}

			if got != test.want {
				t.Errorf("Walk() gives %d of %s, want %d: %+v", got, CheckWrongScope, test.want, diagnostics)
			}
		})
	}
}

func TestResolveMacroReplacesParameters(t *testing.T) {
	macros := &Schema{
		DataTypes: map[string]DataType{
			GlobalType: {
				Functions: map[string]DataFunction{
					"IsZero": {
						Name:      "IsZero",
						Arguments: []string{"Value"},
						Expansion: "EqualTo_int32(Value, '(int32)0')",
					},
				},
			},
		},
	}

	dataCall, ok := jomini.ParseCall("IsZero(GetPlayer.GetGold)", 0)
	if !ok {
		t.Fatal("ParseCall returned false")
	}

	expanded := macros.ResolveMacro(dataCall, "")
	if len(expanded.Steps) != 1 || expanded.Steps[0].Text != "EqualTo_int32" {
		t.Fatalf("ResolveMacro steps = %+v, want [EqualTo_int32]", expanded.Steps)
	}

	argument := expanded.Steps[0].Arguments[0]
	if argument.DataCall == nil || argument.DataCall.Steps[0].Text != "GetPlayer" || argument.Span.IsEmpty() {
		t.Errorf("first argument = %+v, want GetPlayer data call with non-empty span", argument)
	}
}

func TestFromFactsTypeAndMerge(t *testing.T) {
	parsed, err := facts.ParseType("key from localization or text block")
	if err != nil {
		t.Fatalf("ParseType returned error: %v", err)
	}

	spec := FromFactsType(parsed, facts.Certain, nil, nil)
	if spec.ValueKind != ValueReference || spec.Database != LocalizationDatabase || spec.Shape != ShapeChoice {
		t.Errorf("FromFactsType(localization or text block) = %+v", spec)
	}

	multi, err := facts.ParseType("number or formula block or boolean")
	if err != nil {
		t.Fatalf("ParseType returned error: %v", err)
	}

	multiSpec := FromFactsType(multi, facts.Certain, nil, nil)
	if !multiSpec.AcceptsValue(ValueNumber) || !multiSpec.AcceptsValue(ValueBool) ||
		multiSpec.Shape != ShapeFormula || !multiSpec.TakesScriptValues {
		t.Errorf("FromFactsType(number or formula block or boolean) = %+v", multiSpec)
	}

	factsField := &Spec{
		Source:    facts.Source{Kind: facts.SourceFacts, Certainty: facts.CertaintyCertain},
		ValueKind: ValueReference,
		Database:  "traits",
	}
	countedField := &Spec{
		Source:      facts.Source{Kind: facts.SourceCounted, Certainty: facts.CertaintyPossible},
		ValueKind:   ValueString,
		Description: "From doc",
		SeenCount:   12,
	}
	factsField.Merge(countedField)
	if factsField.ValueKind != ValueReference || factsField.Database != "traits" {
		t.Errorf("Merge overwrote higher-ranked ValueKind/Database: %+v", factsField)
	}

	if factsField.Description != "From doc" || factsField.SeenCount != 12 ||
		factsField.Source.Kind != facts.SourceFacts {
		t.Errorf("Merge failed to fill Description/SeenCount or weakened Source: %+v", factsField)
	}
}

func TestFactsGamesDecodeAndConvert(t *testing.T) {
	for _, gameID := range facts.Games() {
		loaded, err := facts.LoadGame(gameID)
		if err != nil {
			t.Fatalf("%s LoadGame: %v", gameID, err)
		}

		if len(loaded.Databases) == 0 {
			t.Errorf("%s: no databases loaded", gameID)
		}

		if len(loaded.Script.Conditionals) == 0 || len(loaded.Script.Effects) == 0 {
			t.Errorf("%s: script sections empty", gameID)
		}
	}

	modes := AllEntryModes()
	if !slices.ContainsFunc(modes, func(m facts.EntryMode) bool { return m.Word == "REPLACE" }) {
		t.Errorf("AllEntryModes() = %+v, want REPLACE present", modes)
	}
}
