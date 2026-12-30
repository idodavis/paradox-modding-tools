package lang

import (
	"slices"
	"testing"

	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/facts"
)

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
