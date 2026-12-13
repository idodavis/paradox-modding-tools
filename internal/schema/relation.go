package schema

import (
	"slices"
	"strings"

	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/jomini"
)

// relation.go holds which keys tie a definition of one database to a definition of another, and
// as what: a building that takes a good, a technology that unlocks a law. It also holds where a
// database's definitions fire an event, an on_action or a decision outside an effect.

// A Relation is what ties two definitions, read from the end it runs from: a technology unlocks, a
// building takes.
type Relation string

// The relations.
const (
	// RelationLevel is a level of a building that leads to the next.
	RelationLevel Relation = "level"

	// RelationPart is a part of another: a building in its group, a production method in its group.
	RelationPart Relation = "part"

	// RelationConsumes uses up a good, and RelationProduces produces it.
	RelationConsumes Relation = "consumes"
	RelationProduces Relation = "produces"

	// RelationBoost raises what is produced of a good by a share, as CK3's
	// trade_good_wood_production_mult does.
	RelationBoost Relation = "boost"

	// RelationGives is what a building produces or boosts once a need is met, as inside CK3's
	// trade_good_need.
	RelationGives Relation = "gives"

	// RelationEmployment hires a pop type.
	RelationEmployment Relation = "employment"

	// RelationUnlock opens a definition, and RelationRequires must be researched first.
	RelationUnlock   Relation = "unlock"
	RelationRequires Relation = "requires"

	// RelationEra is a technology in its era or age.
	RelationEra Relation = "era"

	// RelationResource is a good in the places it is found.
	RelationResource Relation = "resource"

	// RelationAccess is a good the building of a Vic3 production method must reach before the
	// method can run.
	RelationAccess Relation = "access"
)

// A relationLabelRow is what a relation is called at each of its ends.
type relationLabelRow struct {
	// Own is said at the end the relation runs from, and Other at the end it runs to.
	Own   string
	Other string
}

// relationLabels holds what each relation is called at its two ends, as Almanac shows them. A wire
// says its relation in the words of its Own end.
var relationLabels = map[Relation]relationLabelRow{
	RelationAccess:     {Own: "Requires access to", Other: "Access required by"},
	RelationBoost:      {Own: "Boosts", Other: "Boosted by"},
	RelationConsumes:   {Own: "Consumes", Other: "Consumed by"},
	RelationEmployment: {Own: "Employs", Other: "Employed by"},
	RelationEra:        {Own: "Era", Other: "In it"},
	RelationGives:      {Own: "Gives", Other: "Given by"},
	RelationLevel:      {Own: "Replaced by", Other: "Replaces"},
	RelationPart:       {Own: "Part of", Other: "Holds"},
	RelationProduces:   {Own: "Produces", Other: "Produced by"},
	RelationRequires:   {Own: "Requires", Other: "Leads to"},
	RelationResource:   {Own: "Found in", Other: "Found here"},
	RelationUnlock:     {Own: "Unlocks", Other: "Unlocked by"},
}

// Describe returns what the relation is called at the end it runs from and at the end it runs to.
// It returns "" for both for a relation PMT does not know.
func (r Relation) Describe() (own, other string) {
	labelRow := relationLabels[r]

	return labelRow.Own, labelRow.Other
}

// A RelationRow is one way a game writes a relation between two definitions.
type RelationRow struct {
	Games []game.ID

	Relation Relation

	// Database holds the definitions that write the relation. Target is the database it names, and
	// "" for the one the reference names.
	Database, Target string

	// KeyPath is the keys from the definition down to the reference, as jomini.MatchKeyPath reads
	// them. For a relation written as a key it leads to the block that holds the key.
	KeyPath string

	// SpelledKey is the key a relation is written as, with %s for the target's key, as Vic3's
	// goods_input_%s_add. It is "" for a relation a reference writes.
	SpelledKey string

	// Nested is set where the definition is written inside its target's, as an EU5 unique
	// production method is inside its building. Named is set where it is named after its target,
	// as a CK3 county potential is after its good.
	Nested, Named bool

	// Backward is set where the relation runs from the target, as EU5's obsolete names the building
	// a new one replaces.
	Backward bool

	// AmountKey is the key beside the reference that holds the relation's amount, and "" where the
	// reference's own statement does. Share is set where the amount is a share of what is
	// produced: 0.25 is a quarter more.
	AmountKey string
	Share     bool

	// Counted is set where the definitions of one database that name a definition are one relation
	// with their number, as the locations that hold a raw material are.
	Counted bool
}

// MatchSpelledKey returns the target's key a key spells by the row's SpelledKey, as wood in
// goods_input_wood_add. It returns false for a row with no SpelledKey and for a key it does not
// fit.
func (r RelationRow) MatchSpelledKey(key string) (string, bool) {
	prefix, suffix, _ := strings.Cut(r.SpelledKey, "%s")
	fits := r.SpelledKey != "" && len(key) > len(prefix)+len(suffix) &&
		strings.HasPrefix(key, prefix) && strings.HasSuffix(key, suffix)
	if !fits {
		return "", false
	}

	return key[len(prefix) : len(key)-len(suffix)], true
}

// The databases several rows name.
const (
	ck3Buildings   = "buildings"
	ck3Goods       = "trade/trade_good_types"
	ck3Categories  = "trade/trade_good_categories"
	ck3Innovations = "culture/innovations"
	ck3NeedGives   = "trade_good_need/modifiers/**"
	vic3Methods    = "production_methods"
	vic3Regions    = "map_data/state_regions"
	eu5Buildings   = "building_types"
	eu5Methods     = "production_methods"
	eu5OwnMethods  = "building_types.unique_production_method"
	eu5Goods       = "goods"
	anyBlock       = "**"
)

// relationRows are the relations each game writes. The first row that fits a reference reads it,
// so a narrower key path comes first. Each cites the file and line in the game's folder that writes
// it.
var relationRows = []RelationRow{
	// common/buildings/01_industry.txt:174 and 186;
	// common/production_method_groups/01_industry.txt:96
	{Games: vic3, Relation: RelationPart, Database: "buildings", KeyPath: "building_group"},
	{Games: vic3, Relation: RelationPart, Database: "buildings", KeyPath: "production_method_groups", Backward: true},
	{
		Games: vic3, Relation: RelationPart, Database: "production_method_groups", KeyPath: "production_methods",
		Backward: true,
	},

	// common/building_groups/00_building_groups.txt:48
	{Games: vic3, Relation: RelationPart, Database: "building_groups", KeyPath: "parent_group"},

	// common/technology/technologies/10_production.txt:5 and 48
	{Games: vic3, Relation: RelationEra, Database: "technology/technologies", KeyPath: "era"},
	{Games: vic3, Relation: RelationRequires, Database: "technology/technologies", KeyPath: "unlocking_technologies"},

	// A technology unlocks whatever names it in unlocking_technologies:
	// common/buildings/01_industry.txt:179
	{Games: vic3, Relation: RelationUnlock, Database: "buildings", KeyPath: "unlocking_technologies", Backward: true},
	{Games: vic3, Relation: RelationUnlock, Database: vic3Methods, KeyPath: "unlocking_technologies", Backward: true},
	{Games: vic3, Relation: RelationUnlock, Database: "laws", KeyPath: "unlocking_technologies", Backward: true},
	{Games: vic3, Relation: RelationUnlock, Database: "decrees", KeyPath: "unlocking_technologies", Backward: true},
	{Games: vic3, Relation: RelationUnlock, Database: "parties", KeyPath: "unlocking_technologies", Backward: true},
	{
		Games: vic3, Relation: RelationUnlock, Database: "diplomatic_actions", KeyPath: "unlocking_technologies",
		Backward: true,
	},
	{
		Games: vic3, Relation: RelationUnlock, Database: "mobilization_options", KeyPath: "unlocking_technologies",
		Backward: true,
	},
	{
		Games: vic3, Relation: RelationUnlock, Database: "combat_unit_types", KeyPath: "unlocking_technologies",
		Backward: true,
	},
	{Games: vic3, Relation: RelationUnlock, Database: "ship_types", KeyPath: "unlocking_technologies", Backward: true},
	{
		Games: vic3, Relation: RelationUnlock, Database: "ship_modifications", KeyPath: "unlocking_technologies",
		Backward: true,
	},

	// A production method names what else unlocks it:
	// common/production_methods/05_military.txt:153, 01_industry.txt:161 and 414,
	// 08_monuments.txt:313 and 237, 02_agro.txt:21. No file defines the company categories that
	// unlocking_company_categories names (14_companies.txt:5), so no row reads them.
	{Games: vic3, Relation: RelationUnlock, Database: vic3Methods, KeyPath: "unlocking_laws", Backward: true},
	{Games: vic3, Relation: RelationUnlock, Database: vic3Methods, KeyPath: "unlocking_principles", Backward: true},
	{
		Games: vic3, Relation: RelationUnlock, Database: vic3Methods, KeyPath: "unlocking_production_methods",
		Backward: true,
	},
	{Games: vic3, Relation: RelationUnlock, Database: vic3Methods, KeyPath: "unlocking_identity", Backward: true},
	{Games: vic3, Relation: RelationUnlock, Database: vic3Methods, KeyPath: "unlocking_religions", Backward: true},
	{
		Games: vic3, Relation: RelationUnlock, Database: vic3Methods, KeyPath: "unlocking_geographic_regions",
		Backward: true,
	},

	// "those goods need to be accessible to the building to be able to activate this pm"
	// (common/production_methods/production_methods.md:29); 01_industry.txt:379
	{Games: vic3, Relation: RelationAccess, Database: vic3Methods, KeyPath: "required_input_goods"},

	// A method's goods and jobs are modifiers named after them:
	// common/production_methods/01_industry.txt:979, 983 and 987
	{
		Games: vic3, Relation: RelationConsumes, Database: vic3Methods, Target: "goods", KeyPath: anyBlock,
		SpelledKey: "goods_input_%s_add",
	},
	{
		Games: vic3, Relation: RelationProduces, Database: vic3Methods, Target: "goods", KeyPath: anyBlock,
		SpelledKey: "goods_output_%s_add",
	},
	{
		Games: vic3, Relation: RelationEmployment, Database: vic3Methods, Target: "pop_types", KeyPath: anyBlock,
		SpelledKey: "building_employment_%s_add",
	},

	// common/pop_needs/00_pop_needs.txt:9
	{Games: vic3, Relation: RelationConsumes, Database: "pop_needs", KeyPath: "entry/goods"},

	// A state region names the resource buildings it holds:
	// map_data/state_regions/00_west_europe.txt:12, 14 and 324
	{
		Games: vic3, Relation: RelationResource, Database: vic3Regions, KeyPath: "arable_resources", Backward: true,
		Counted: true,
	},
	{
		Games: vic3, Relation: RelationResource, Database: vic3Regions, KeyPath: "capped_resources/*", Backward: true,
		Counted: true,
	},
	{
		Games: vic3, Relation: RelationResource, Database: vic3Regions, KeyPath: "resource/type", Backward: true,
		Counted: true,
	},

	// common/buildings/regular_district_buildings/00_guild_district_buildings.txt:111
	{Games: ck3, Relation: RelationLevel, Database: ck3Buildings, KeyPath: "next_building"},

	// common/domiciles/buildings/00_camp_buildings.txt:117, and line 20, the domicile type a
	// building is part of
	{Games: ck3, Relation: RelationLevel, Database: "domiciles/buildings", KeyPath: "previous_building", Backward: true},
	{Games: ck3, Relation: RelationPart, Database: "domiciles/buildings", KeyPath: "allowed_domicile_types"},

	// common/districts/duchy_capital_districts.txt:5 and 35;
	// common/holdings/00_holdings.txt:6 and 8
	{Games: ck3, Relation: RelationPart, Database: "districts", KeyPath: "primary_building", Backward: true},
	{Games: ck3, Relation: RelationPart, Database: "districts", KeyPath: "buildings", Backward: true},
	{Games: ck3, Relation: RelationPart, Database: "holdings", KeyPath: "primary_district", Backward: true},
	{Games: ck3, Relation: RelationPart, Database: "holdings", KeyPath: "districts", Backward: true},

	// common/trade/trade_good_categories/00_trade_good_categories.txt:5
	{
		Games: ck3, Relation: RelationPart, Database: ck3Categories, Target: ck3Goods, KeyPath: "trade_goods",
		Backward: true,
	},

	// common/buildings/regular_district_buildings/00_guild_district_buildings.txt:73-75
	{
		Games: ck3, Relation: RelationConsumes, Database: ck3Buildings, KeyPath: "trade_good_need/trade_good",
		AmountKey: "amount",
	},
	{
		Games: ck3, Relation: RelationConsumes, Database: ck3Buildings, KeyPath: "trade_good_need/trade_good_category",
		AmountKey: "amount",
	},

	// A building's production is a modifier named after the good or the category of goods: _add a
	// number, _mult a share (resource_district_buildings/wood_district_buildings.txt:19,
	// 01_duchy_office_buildings.txt:990). Inside a need it is what meeting the need gives, and only
	// there do the game's files write _flat
	// (entrepot_district_buildings/00_entrepot_district_buildings.txt:256).
	{
		Games: ck3, Relation: RelationGives, Database: ck3Buildings, Target: ck3Goods, KeyPath: ck3NeedGives,
		SpelledKey: "%s_production_add",
	},
	{
		Games: ck3, Relation: RelationGives, Database: ck3Buildings, Target: ck3Goods, KeyPath: ck3NeedGives,
		SpelledKey: "%s_production_mult", Share: true,
	},
	{
		Games: ck3, Relation: RelationGives, Database: ck3Buildings, Target: ck3Goods, KeyPath: ck3NeedGives,
		SpelledKey: "%s_production_flat",
	},
	{
		Games: ck3, Relation: RelationGives, Database: ck3Buildings, Target: ck3Categories, KeyPath: ck3NeedGives,
		SpelledKey: "%s_production_mult", Share: true,
	},
	{
		Games: ck3, Relation: RelationProduces, Database: ck3Buildings, Target: ck3Goods, KeyPath: anyBlock,
		SpelledKey: "%s_production_add",
	},
	{
		Games: ck3, Relation: RelationBoost, Database: ck3Buildings, Target: ck3Goods, KeyPath: anyBlock,
		SpelledKey: "%s_production_mult", Share: true,
	},
	{
		Games: ck3, Relation: RelationBoost, Database: ck3Buildings, Target: ck3Categories, KeyPath: anyBlock,
		SpelledKey: "%s_production_mult", Share: true,
	},

	// common/culture/innovations/00_tribal_innovations.txt:465 and
	// 00_cultural_maa_innovations.txt:39
	{Games: ck3, Relation: RelationUnlock, Database: ck3Innovations, KeyPath: "unlock_*"},
	{Games: ck3, Relation: RelationEra, Database: ck3Innovations, KeyPath: "culture_era"},

	// A building tests the innovation it needs in can_construct:
	// common/buildings/00_duchy_capital_buildings.txt:2178
	{
		Games: ck3, Relation: RelationUnlock, Database: ck3Buildings, Target: ck3Innovations, KeyPath: "can_construct*/**",
		Backward: true,
	},

	// common/trade/county_potential_trade_goods/county_potential_trade_goods.txt:1
	{
		Games: ck3, Relation: RelationResource, Database: "trade/county_potential_trade_goods", Target: ck3Goods,
		Named: true, Backward: true,
	},

	// in_game/common/building_types/production_books.txt:72, 9 and 22; a building's possible
	// methods are at 00_unique_buildings_to_make_obsolete.txt:66
	{Games: eu5, Relation: RelationLevel, Database: eu5Buildings, KeyPath: "obsolete", Backward: true},
	{Games: eu5, Relation: RelationPart, Database: eu5Buildings, KeyPath: "category"},
	{Games: eu5, Relation: RelationPart, Database: eu5Buildings, KeyPath: "possible_production_methods", Backward: true},
	{Games: eu5, Relation: RelationPart, Database: eu5OwnMethods, Target: eu5Buildings, Nested: true},

	// A method writes the good it makes and its output, then each good it takes as a key and its
	// amount: building_types/production_books.txt:27-30. A unique method's keys are counted from
	// its building.
	{
		Games: eu5, Relation: RelationProduces, Database: eu5OwnMethods, Target: eu5Goods,
		KeyPath: "unique_production_methods/*/produced", AmountKey: "output",
	},
	{
		Games: eu5, Relation: RelationProduces, Database: eu5Methods, Target: eu5Goods, KeyPath: "produced",
		AmountKey: "output",
	},
	{
		Games: eu5, Relation: RelationConsumes, Database: eu5OwnMethods, Target: eu5Goods,
		KeyPath: "unique_production_methods/*/*",
	},
	{Games: eu5, Relation: RelationConsumes, Database: eu5Methods, Target: eu5Goods, KeyPath: "*"},

	// A building writes the pop type that works in it and how many:
	// in_game/common/building_types/production_books.txt:57 and 63
	{
		Games: eu5, Relation: RelationEmployment, Database: eu5Buildings, KeyPath: "pop_type",
		AmountKey: "employment_size",
	},

	// in_game/common/goods_demand/pop_demands.txt:15
	{Games: eu5, Relation: RelationConsumes, Database: "goods_demand", Target: eu5Goods, KeyPath: "*"},

	// in_game/common/advances/0_age_of_absolutism.txt:35 and 0_age_of_renaissance.txt:5 and 19
	{Games: eu5, Relation: RelationUnlock, Database: "advances", KeyPath: "unlock_*"},
	{Games: eu5, Relation: RelationEra, Database: "advances", KeyPath: "age"},
	{Games: eu5, Relation: RelationRequires, Database: "advances", KeyPath: "requires"},

	// in_game/map_data/location_templates.txt:1
	{
		Games: eu5, Relation: RelationResource, Database: "map_data/location_templates", Target: eu5Goods,
		KeyPath: "raw_material", Backward: true, Counted: true,
	},
}

// ListRelationRows returns the ways the game writes relations, in the order a reference is tried
// against them.
func (d *Dialect) ListRelationRows() []RelationRow {
	return slices.DeleteFunc(slices.Clone(relationRows), func(relationRow RelationRow) bool {
		return !d.Matches(relationRow.Games)
	})
}

// firingFields holds, by database, the keys in its definitions where the game runs the event,
// on_action or decision a value names, as an effect would. Each was read in the game's own files.
var firingFields = map[databaseName][]KeyReference{
	"council_tasks": {{Games: ck3, KeyPath: "monthly_on_action"}},
	"defines.define": {
		{Games: ck3, KeyPath: "DEFAULT_HOLDER_INFECTION_EVENT"},
		{Games: ck3, KeyPath: "DEFAULT_LIEGE_INFECTION_EVENT"},
		{Games: ck3, KeyPath: "DEFAULT_REALM_INFECTION_EVENT"},
	},
	"journal_entries": {
		{Games: vic3, KeyPath: "on_weekly_pulse/random_events/<number>"},
		{Games: vic3, KeyPath: "on_weekly_pulse/events"},
		{Games: vic3, KeyPath: "on_monthly_pulse/random_events/<number>"},
		{Games: vic3, KeyPath: "on_monthly_pulse/events"},
		{Games: vic3, KeyPath: "on_yearly_pulse/random_events/<number>"},
		{Games: vic3, KeyPath: "on_yearly_pulse/events"},
	},
	"puppets/actions":      {{Games: ck3, KeyPath: "decision"}},
	"schemes/scheme_types": {{Games: ck3, KeyPath: "on_monthly/**"}},
}

// ListFiringFields returns, by database, the keys of the game's definitions where the game runs
// what a value names.
func (d *Dialect) ListFiringFields() map[string][]KeyReference {
	listed := map[string][]KeyReference{}
	for database, references := range firingFields {
		for _, reference := range references {
			if d.Matches(reference.Games) {
				listed[string(database)] = append(listed[string(database)], reference)
			}
		}
	}

	return listed
}

// IsFiringField reports whether the game runs what a value names at the keys from a definition of
// a database down to the value, as an effect would.
func (d *Dialect) IsFiringField(database string, keys []string) bool {
	return slices.ContainsFunc(firingFields[databaseName(database)], func(reference KeyReference) bool {
		return d.Matches(reference.Games) && jomini.MatchKeyPath(reference.KeyPath, keys)
	})
}
