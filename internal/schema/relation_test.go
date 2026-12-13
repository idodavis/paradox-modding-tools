package schema

import (
	"testing"

	"paradox-modding-tools/internal/game"
)

func TestRelation_Describe(t *testing.T) {
	tests := []struct {
		relation  Relation
		wantOwn   string
		wantOther string
	}{
		{relation: RelationProduces, wantOwn: "Produces", wantOther: "Produced by"},
		{relation: RelationLevel, wantOwn: "Replaced by", wantOther: "Replaces"},
		{relation: RelationAccess, wantOwn: "Requires access to", wantOther: "Access required by"},
		{relation: "fires", wantOwn: "", wantOther: ""},
	}

	for _, test := range tests {
		own, other := test.relation.Describe()
		if own != test.wantOwn || other != test.wantOther {
			t.Errorf("%q.Describe() = %q, %q, want %q, %q", test.relation, own, other, test.wantOwn, test.wantOther)
		}
	}
}

func TestRelationRow_MatchSpelledKey(t *testing.T) {
	tests := []struct {
		spelledKey string
		key        string
		want       string
		wantOK     bool
	}{
		{spelledKey: "goods_input_%s_add", key: "goods_input_wood_add", want: "wood", wantOK: true},
		{spelledKey: "%s_production_mult", key: "trade_good_wood_production_mult", want: "trade_good_wood", wantOK: true},
		{spelledKey: "goods_input_%s_add", key: "goods_input__add", wantOK: false},
		{spelledKey: "goods_input_%s_add", key: "goods_output_wood_add", wantOK: false},
		{spelledKey: "", key: "anything", wantOK: false},
	}

	for _, test := range tests {
		got, ok := RelationRow{SpelledKey: test.spelledKey}.MatchSpelledKey(test.key)
		if got != test.want || ok != test.wantOK {
			t.Errorf("MatchSpelledKey(%q) of %q = %q, %v, want %q, %v",
				test.key, test.spelledKey, got, ok, test.want, test.wantOK)
		}
	}
}

func TestDialect_ListRelationRows(t *testing.T) {
	tests := []struct {
		id        game.ID
		wantCount int
	}{
		{id: game.CK3, wantCount: 21},
		{id: game.Vic3, wantCount: 30},
		{id: game.EU5, wantCount: 14},
	}

	for _, test := range tests {
		dialect, _ := LookupDialect(test.id)
		relationRows := dialect.ListRelationRows()
		for _, relationRow := range relationRows {
			if !dialect.Matches(relationRow.Games) {
				t.Errorf("ListRelationRows() of %q lists a row of %v", test.id, relationRow.Games)
			}
		}

		if len(relationRows) != test.wantCount {
			t.Errorf("ListRelationRows() of %q lists %d rows, want %d", test.id, len(relationRows), test.wantCount)
		}
	}
}

func TestDialect_IsFiringField(t *testing.T) {
	tests := []struct {
		id       game.ID
		database string
		keys     []string
		want     bool
	}{
		{id: game.CK3, database: "council_tasks", keys: []string{"monthly_on_action"}, want: true},
		{id: game.CK3, database: "schemes/scheme_types", keys: []string{"on_monthly", "if", "events"}, want: true},
		{id: game.Vic3, database: "journal_entries", keys: []string{"on_weekly_pulse", "random_events", "10"}, want: true},
		{id: game.Vic3, database: "council_tasks", keys: []string{"monthly_on_action"}, want: false},
		{id: game.CK3, database: "traits", keys: []string{"icon"}, want: false},
	}

	for _, test := range tests {
		dialect, _ := LookupDialect(test.id)
		if got := dialect.IsFiringField(test.database, test.keys); got != test.want {
			t.Errorf("IsFiringField(%q, %q) of %q = %v, want %v", test.database, test.keys, test.id, got, test.want)
		}
	}
}
