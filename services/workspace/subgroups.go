package workspace

import (
	"cmp"
	"slices"
	"strings"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/lang"
)

type subgroupRule struct {
	Game     string
	Database string
	Field    string // "" for the subgroup field of the database's facts
	Default  string // the subgroup of a definition that does not write the field

	// Titles are the localization keys of the subgroups that are not called by their own.
	Titles map[string]string

	// A definition without a field MarkField of MarkValue is in the subgroup Unmarked.
	MarkField string
	MarkValue string
	Unmarked  string
}

// subgroupRules holds the databases whose subgroups are more than the value of one field. They
// were read in the games' files and localization.
var subgroupRules = []subgroupRule{
	{
		Game:     game.CK3,
		Database: "districts",
		Field:    "type",
		Default:  "regular",
		Titles: map[string]string{
			"regular":        "game_concept_standard_districts",
			"special":        "game_concept_special_districts",
			"resource":       "game_concept_resource_districts",
			"holding":        "game_concept_holding_districts",
			"duchy_capital":  "game_concept_duchy_districts",
			"great_district": "game_concept_great_districts",
			"trade_post":     "game_concept_trade_post_districts",
			"entrepot":       "game_concept_entrepot_districts",
		},
	},
	{
		Game:     game.CK3,
		Database: "domiciles_types",
		Default:  "domiciles",
		Titles:   map[string]string{"domiciles": "game_concept_domiciles"},
	},
	{
		Game:      game.CK3,
		Database:  "innovations",
		Field:     "group",
		MarkField: "flag",
		MarkValue: "global_regular",
		Unmarked:  "culture_group_regional",
	},
	{
		Game:     game.Vic3,
		Database: "goods",
		Titles: map[string]string{
			"staple":     "STAPLE_FILTER_NAME",
			"industrial": "INDUSTRIAL_FILTER_NAME",
			"luxury":     "LUXURY_FILTER_NAME",
			"military":   "MILITARY_FILTER_NAME",
		},
	},
}

func (w *Workspace) lookupSubgroupRule(database string) subgroupRule {
	var rule subgroupRule
	position := slices.IndexFunc(subgroupRules, func(row subgroupRule) bool {
		return row.Game == w.Game.ID && row.Database == database
	})
	if position >= 0 {
		rule = subgroupRules[position]
	}

	if db := w.Schema.Databases[database]; db != nil {
		rule.Field = cmp.Or(rule.Field, db.Facts.Subgroup)
	}

	return rule
}

// LookupSubgroupField returns the field that names the subgroup of database's definitions, or ""
// where none does.
func (w *Workspace) LookupSubgroupField(database string) string {
	return w.lookupSubgroupRule(database).Field
}

// FindSubgroup returns the subgroup of definition as its file writes it, which is an event's
// namespace, or "" for none.
func (w *Workspace) FindSubgroup(definition index.Site) string {
	reference := w.Index.ToReference(definition)
	if w.Schema.LookupKind(reference.Database) == lang.KindEvent {
		namespace, _, _ := strings.Cut(reference.Name, ".")

		return namespace
	}

	rule := w.lookupSubgroupRule(reference.Database)
	if rule.Field == "" {
		return rule.Default
	}

	tree, statement, err := w.FindStatement(definition)
	if err != nil {
		return ""
	}

	isMarked := rule.MarkField == ""
	for child := range tree.Children(statement) {
		written := tree.Statements[child]
		if tree.Text(written.Key) == rule.MarkField && tree.Unquoted(written.Value) == rule.MarkValue {
			isMarked = true
		}
	}

	if !isMarked {
		return rule.Unmarked
	}

	value, _ := tree.FindChildValue(statement, rule.Field)

	return cmp.Or(value, rule.Default)
}

// DescribeSubgroup returns the title of subgroup, which FindSubgroup found for definition: that of
// the definition it names, else its own localization, else its words.
func (w *Workspace) DescribeSubgroup(definition index.Site, subgroup string) string {
	database := w.Index.ToReference(definition).Database
	if w.Schema.LookupKind(database) == lang.KindEvent {
		return subgroup
	}

	for _, site := range w.Index.ListReferences(definition) {
		reference := w.Index.ToReference(site)
		if reference.Name != subgroup {
			continue
		}

		if winner, ok := w.Index.FindKept(w.Schema, reference); ok {
			if title := w.LookupTitle(winner.Site); title != "" {
				return title
			}
		}
	}

	text, _, _ := w.LookupLocalization(cmp.Or(w.lookupSubgroupRule(database).Titles[subgroup], subgroup))

	return cmp.Or(w.PlainText(text), lang.TitleWord(lang.ToPhrase(subgroup)))
}
