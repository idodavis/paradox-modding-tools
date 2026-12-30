package lang

import (
	"slices"
	"testing"

	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/jomini"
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

func TestParseSpecAndMerge(t *testing.T) {
	spec, err := ParseSpec("<localization> or { <choice> }")
	if err != nil {
		t.Fatalf("ParseSpec returned error: %v", err)
	}

	if spec.ValueKind != ValueReference || spec.Database != LocalizationDatabase || spec.Shape != ShapeChoice {
		t.Errorf("ParseSpec(<localization> or { <choice> }) = %+v", spec)
	}

	factsField := &Field{
		Source:    facts.Source{Kind: facts.SourceFacts, Certainty: facts.CertaintyCertain},
		ValueKind: ValueReference,
		Database:  "traits",
	}
	countedField := &Field{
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

func TestFactsSectionsDecodeAcrossGames(t *testing.T) {
	for _, gameID := range facts.Games() {
		if _, err := facts.Rows[OverlayDefaults](gameID, "overlay"); err != nil {
			t.Errorf("%s overlay: %v", gameID, err)
		}

		if _, err := facts.Rows[EntryMode](gameID, "modes"); err != nil {
			t.Errorf("%s modes: %v", gameID, err)
		}

		if _, err := facts.Rows[DocFileTypeRow](gameID, "doc_types"); err != nil {
			t.Errorf("%s doc_types: %v", gameID, err)
		}

		if dbs, err := facts.Rows[DatabaseRule](gameID, "databases"); err != nil || len(dbs) == 0 {
			t.Errorf("%s databases: %d rows, err %v", gameID, len(dbs), err)
		}

		if keys, err := facts.Rows[KeyRow](gameID, "keys"); err != nil || len(keys) == 0 {
			t.Errorf("%s keys: %d rows, err %v", gameID, len(keys), err)
		}

		if _, err := facts.Rows[LocalizationRule](gameID, "localization"); err != nil {
			t.Errorf("%s localization: %v", gameID, err)
		}

		if _, err := facts.Rows[FunctionRow](gameID, "functions"); err != nil {
			t.Errorf("%s functions: %v", gameID, err)
		}

		if _, err := facts.Rows[KeyPattern](gameID, "patterns"); err != nil {
			t.Errorf("%s patterns: %v", gameID, err)
		}

		if _, err := facts.Rows[EmptyValueRow](gameID, "nulls"); err != nil {
			t.Errorf("%s nulls: %v", gameID, err)
		}

		if syms, err := facts.Rows[SymbolRow](gameID, "symbols"); err != nil || len(syms) == 0 {
			t.Errorf("%s symbols: %d rows, err %v", gameID, len(syms), err)
		}

		if _, err := facts.Rows[RelationRow](gameID, "relations"); err != nil {
			t.Errorf("%s relations: %v", gameID, err)
		}

		if _, err := facts.Rows[PictureRow](gameID, "pictures"); err != nil {
			t.Errorf("%s pictures: %v", gameID, err)
		}

		if _, err := facts.Rows[IconDatabaseRow](gameID, "icon_databases"); err != nil {
			t.Errorf("%s icon_databases: %v", gameID, err)
		}

		if _, err := facts.Rows[FiringFieldRow](gameID, "firing_fields"); err != nil {
			t.Errorf("%s firing_fields: %v", gameID, err)
		}
	}

	modes := AllEntryModes()
	if !slices.ContainsFunc(modes, func(m EntryMode) bool { return m.Word == "REPLACE" }) {
		t.Errorf("AllEntryModes() = %+v, want REPLACE present", modes)
	}
}
