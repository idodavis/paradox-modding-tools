// amounts.go says numbers as the game shows them, and what a definition
// gives: each modifier with its name, its value, its tone, what it applies
// to and the conditions it holds under.

package almanac

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/lang"
	"paradox-modding-tools/services/workspace"
)

// Fact is one thing a definition says of itself: a modifier it gives, an
// amount on a card, or a line in the game's own words.
type Fact struct {
	// Label is the modifier's name, what an amount does, or the line, in the
	// game's words. Text is the value as the game shows it, "" for a
	// modifier that is simply on and for a line.
	Label string `json:"label"`
	Text  string `json:"text"`

	// Tone says whether the value is a gain or a loss, "" for neither.
	Tone Tone `json:"tone,omitempty"`

	// Where is what the modifier's block applies to, as "This Holding", ""
	// where the block says nothing of it.
	Where string `json:"where,omitempty"`

	// When holds the conditions the fact holds under, one for each key
	// written, nil for none.
	When []Condition `json:"when,omitempty"`

	// Need is the id of the good or category of a CK3 need, "" for any other
	// fact. A need's label is the game's heading for it, as "Supplied with 5
	// Cattle", and Facts are what meeting it gives.
	Need  string `json:"need,omitempty"`
	Facts []Fact `json:"facts,omitempty"`
}

// Tone says whether a value is good or bad for whoever has it.
type Tone string

// The tones. The zero value is neither.
const (
	ToneGain Tone = "gain"
	ToneLoss Tone = "loss"
)

// modifierBlock is a block of a database's definitions that holds what a
// definition gives, with what it applies to.
type modifierBlock struct {
	Games    []string
	Database string

	// Key is the block's key, "" for modifiers written loose among the
	// definition's own keys.
	Key string

	// Where is what the block's modifiers apply to, "" where nothing needs
	// saying.
	Where string
}

// modifierBlocks are the blocks that hold modifiers. A CK3 building's are
// not here: they are told by how their key ends.
var modifierBlocks = []modifierBlock{
	// common/culture/innovations/00_tribal_innovations.txt writes a modifier
	// block for each of these scopes
	{Games: []string{game.CK3}, Database: ck3Innovations, Key: "character_modifier", Where: "For the culture's characters"},
	{Games: []string{game.CK3}, Database: ck3Innovations, Key: "county_modifier", Where: "In the culture's counties"},
	{Games: []string{game.CK3}, Database: ck3Innovations, Key: "province_modifier", Where: "In the culture's provinces"},
	{Games: []string{game.CK3}, Database: ck3Innovations, Key: "culture_modifier", Where: "For the culture"},
	// common/production_methods/01_industry.txt:1922
	{Games: []string{game.Vic3}, Database: "production_methods", Key: "country_modifiers", Where: "For the country"},
	{Games: []string{game.Vic3}, Database: "production_methods", Key: "state_modifiers", Where: "In the state"},
	// common/technology/technologies/10_production.txt:11
	{Games: []string{game.Vic3}, Database: "technology/technologies", Key: "modifier"},
	// in_game/common/building_types/production_books.txt:20;
	// building_types/readme.txt:30-36 says what each block applies to
	{Games: []string{game.EU5}, Database: "building_types", Key: "modifier", Where: "In the location"},
	{Games: []string{game.EU5}, Database: "building_types", Key: "raw_modifier", Where: "In the location"},
	{Games: []string{game.EU5}, Database: "building_types", Key: "capital_modifier", Where: "In the location, if it is the capital"},
	{Games: []string{game.EU5}, Database: "building_types", Key: "market_center_modifier", Where: "In the location, if it is a market center"},
	{Games: []string{game.EU5}, Database: "building_types", Key: "capital_country_modifier", Where: "For the country, if built in its capital"},
	// in_game/common/advances/0_age_of_discovery.txt:307 writes
	// global_institution_growth_modifier = 0.20 beside the advance's age
	{Games: []string{game.EU5}, Database: "advances"},
}

// ck3Places names what a CK3 building's modifier block applies to, by the
// place its key starts with, with the key of the header a building's tooltip
// gives that block (localization/english/gui/holding_view_l_english.yml:
// 331-336): province_culture_modifier is under "This Holding:".
var ck3Places = []struct{ Key, Header string }{
	{"county_holder_character", "BUILDING_EFFECT_COUNTY_HOLDER_CHARACTER_HEADER"},
	{"duchy_capital_county", "BUILDING_EFFECT_DUCHY_CAPITAL_HEADER"},
	{"province", "BUILDING_EFFECT_PROVINCE_HEADER"},
	{"county", "BUILDING_EFFECT_COUNTY_HEADER"},
	{"market", "BUILDING_EFFECT_MARKET_HEADER"},
	{"character", "BUILDING_EFFECT_CHARACTER_HEADER"},
}

// The parts of a CK3 building's modifier block: how its key ends, and how
// the key of a block of the AI's weights starts, which is no bonus.
const (
	modifierEnding = "_modifier"
	aiPrefix       = "ai_"
)

// ck3BuildingDatabases are the databases whose modifier blocks are named for
// a place.
var ck3BuildingDatabases = []string{"buildings", "domiciles/buildings"}

// ck3Innovations is CK3's database of innovations. customKey is the key of a
// line an innovation gives in the game's words: custom = fabricate_claim_speed.
const (
	ck3Innovations = "culture/innovations"
	customKey      = "custom"
)

// The keys of a modifier's format (CK3 common/modifier_definition_formats,
// Vic3 and EU5 common/modifier_type_definitions).
const (
	formatPercent        = "percent"
	formatAlreadyPercent = "already_percent"
	formatDecimals       = "decimals"
	formatNoSign         = "no_difference_sign"
	formatSuffix         = "suffix"
	formatColor          = "color"
	colorBad             = "bad"
	colorNeutral         = "neutral"
	defaultDecimals      = 2
)

// listGives returns the modifiers a definition gives, and an innovation's
// lines. A statement that is a link is left out. It returns nil if the file
// changed since the scan.
func listGives(ws *workspace.Session, mods *index.Index, definition index.Site) []Fact {
	tree, statement, err := ws.FindStatement(mods, definition)
	if err != nil {
		return nil
	}

	database := mods.ToReference(definition).Database
	linked, needs := map[int32]bool{}, map[int32]index.Link{}
	for _, link := range mods.ListLinks(ws.Schema, definition) {
		use := mods.Occurrence(link.Use)
		if link.Use.File != definition.File || link.Source != definition {
			continue
		}

		linked[use.Statement] = true
		if link.Relation == index.RelationConsumes && link.AmountKey != "" {
			need := tree.Statements[use.Statement].Parent
			amount, _ := tree.FindChild(need, link.AmountKey)
			linked[amount], needs[need] = true, link
		}
	}

	references := readReferences(mods, definition)
	var facts []Fact
	for child := range tree.Children(statement) {
		key := tree.Text(tree.Statements[child].Key)
		where, isBlock := findPlace(ws, mods, database, key)
		need, isNeed := needs[child]
		switch {
		case isBlock:
			fact := Fact{Where: where}
			if isCK3Building(ws, database) {
				fact.When = listBlockConditions(ws, mods, tree, child, linked, references)
			}

			facts = append(facts, readModifiers(ws, mods, tree, child, linked, fact)...)

		case isNeed:
			facts = append(facts, readNeed(ws, mods, tree, child, linked, references, need))

		case key == customKey && database == ck3Innovations:
			text, _, _ := ws.LookupText(mods, tree.Unquoted(tree.Statements[child].Value))
			facts = append(facts, Fact{Label: cmp.Or(ws.FlattenText(mods, text), tree.Unquoted(tree.Statements[child].Value))})
		}
	}

	if _, isLoose := findPlace(ws, mods, database, ""); isLoose {
		facts = append(facts, readModifiers(ws, mods, tree, statement, linked, Fact{})...)
	}

	return facts
}

// readNeed returns a CK3 need as one fact: the game's heading for it, the
// conditions it holds under, and what meeting it gives, each modifier with
// what it applies to and its own block's conditions.
func readNeed(
	ws *workspace.Session, mods *index.Index, tree *jomini.Tree, statement int32, linked map[int32]bool,
	references map[int32]lang.Reference, link index.Link,
) Fact {
	need := Fact{
		Label: describeGiver(ws, mods, []index.Link{link})[0].Text, Need: mods.ToReference(link.Target).ToID(),
		When: listBlockConditions(ws, mods, tree, statement, linked, references),
	}
	for holder := range tree.Children(statement) {
		for block := range tree.Children(holder) {
			where, ok := findPlace(ws, mods, ck3BuildingDatabases[0], tree.Text(tree.Statements[block].Key))
			if ok {
				fact := Fact{Where: where, When: listBlockConditions(ws, mods, tree, block, linked, references)}
				need.Facts = append(need.Facts, readModifiers(ws, mods, tree, block, linked, fact)...)
			}
		}
	}

	return need
}

// isCK3Building reports whether a database holds CK3 buildings, whose blocks
// of modifiers are named for a place and hold under conditions.
func isCK3Building(ws *workspace.Session, database string) bool {
	return ws.Game.ID == game.CK3 && slices.Contains(ck3BuildingDatabases, database)
}

// findPlace returns what a block's modifiers apply to, and whether the block
// holds modifiers at all. A CK3 place is the header the game's tooltip gives
// it, without its colon; one with no row, or no text, is its key in words.
func findPlace(ws *workspace.Session, mods *index.Index, database, key string) (string, bool) {
	for _, row := range modifierBlocks {
		if row.Database == database && row.Key == key && slices.Contains(row.Games, ws.Game.ID) {
			return row.Where, true
		}
	}

	if !isCK3Building(ws, database) || !strings.HasSuffix(key, modifierEnding) || strings.HasPrefix(key, aiPrefix) {
		return "", false
	}

	for _, place := range ck3Places {
		if !strings.HasPrefix(key, place.Key) {
			continue
		}

		text, _, _ := ws.LookupText(mods, place.Header)

		return cmp.Or(strings.TrimSuffix(ws.FlattenText(mods, text), ":"), toWords(key)), true
	}

	return toWords(key), true
}

// readModifiers returns the modifiers a block writes, each starting from the
// given fact, which says what the block applies to and when.
func readModifiers(ws *workspace.Session, mods *index.Index, tree *jomini.Tree, block int32, linked map[int32]bool, fact Fact) []Fact {
	var facts []Fact
	for child := range tree.Children(block) {
		if modifier, ok := readModifier(ws, mods, tree, child, fact); ok && !linked[child] {
			facts = append(facts, modifier)
		}
	}

	return facts
}

// readModifier returns the fact of a statement that writes a modifier: a key
// the game knows as one, with a number, yes or no for its value. A modifier
// set to yes says no more than its name; one set to no says "No". It returns
// false for any other statement.
func readModifier(ws *workspace.Session, mods *index.Index, tree *jomini.Tree, statement int32, fact Fact) (Fact, bool) {
	current := tree.Statements[statement]
	key, value := tree.Text(current.Key), tree.Unquoted(current.Value)
	number, isNumber := resolveNumber(ws, mods, tree, current.Value)
	title := ws.LookupModifierTitle(mods, key)
	isModifier := title != "" || ws.Schema.DeclaresModifier(key)
	if current.IsBlock() || !isModifier || !isNumber && !slices.Contains(lang.Bools, value) {
		return Fact{}, false
	}

	fact.Label, fact.Text, fact.Tone = cmp.Or(title, key), "", ""
	switch {
	case isNumber:
		fact.Text, fact.Tone = formatModifier(ws, mods, key, number)
	case value != lang.Yes:
		fact.Text = "No"
	}

	return fact, true
}

// resolveNumber returns the number a value stands for: the number written, a
// constant's, or the one number a script value is defined as. It returns
// false for any other value.
func resolveNumber(ws *workspace.Session, mods *index.Index, tree *jomini.Tree, value jomini.Span) (float64, bool) {
	if number, ok := tree.ResolveNumber(value); ok {
		return number, true
	}

	if value.IsEmpty() {
		return 0, false
	}

	return ws.ResolveScriptValue(mods, tree.Unquoted(value))
}

// readAmount returns the amount of a link: the value of the key its row
// names beside it, else its own statement's value. It returns false where
// that is no number.
func readAmount(ws *workspace.Session, mods *index.Index, link index.Link) (float64, bool) {
	tree, statement, err := ws.FindStatement(mods, link.Use)
	if err != nil {
		return 0, false
	}

	if link.AmountKey != "" {
		beside, ok := tree.FindChild(tree.Statements[statement].Parent, link.AmountKey)
		if !ok {
			return 0, false
		}

		statement = beside
	}

	return resolveNumber(ws, mods, tree, tree.Statements[statement].Value)
}

// formatModifier returns a modifier's value as the game shows it, and
// whether it is a gain or a loss. A modifier with no format is its number.
func formatModifier(ws *workspace.Session, mods *index.Index, key string, number float64) (string, Tone) {
	winner, ok := mods.FindKept(ws.Schema, lang.Reference{Database: ws.Schema.ModifierDatabase(), Name: key})
	if !ok {
		return describeNumber(number), ""
	}

	tree, statement, err := ws.FindStatement(mods, winner.Site)
	if err != nil {
		return describeNumber(number), ""
	}

	read := func(field string) string {
		value, _ := tree.FindChildValue(statement, field)

		return value
	}

	decimals, unit, sign := defaultDecimals, "", ""
	if written, err := strconv.Atoi(read(formatDecimals)); err == nil {
		decimals = written
	}

	shown := number
	if read(formatPercent) == lang.Yes {
		shown, unit = number*100, "%"
	}

	if read(formatAlreadyPercent) == lang.Yes {
		unit = "%"
	}

	if number > 0 && read(formatNoSign) != lang.Yes {
		sign = "+"
	}

	suffix, _, _ := ws.LookupText(mods, read(formatSuffix))
	if strings.ContainsAny(suffix, "[#@$") {
		suffix = ""
	}

	text := sign + roundNumber(shown, decimals) + unit + suffix
	tone := ToneGain
	if (number < 0) != (read(formatColor) == colorBad) {
		tone = ToneLoss
	}

	if number == 0 || read(formatColor) == colorNeutral {
		tone = ""
	}

	return text, tone
}

// describeNumber returns a number as the game writes one, with two decimals
// at most: 4,500 or 0.25.
func describeNumber(number float64) string {
	return roundNumber(number, defaultDecimals)
}

// roundNumber returns a number with at most the given decimals and a comma
// between each three digits of its whole part. A number that those decimals
// would round to 0 keeps every decimal.
func roundNumber(number float64, decimals int) string {
	text := strconv.FormatFloat(number, 'f', decimals, 64)
	if rounded, _ := strconv.ParseFloat(text, 64); rounded == 0 && number != 0 {
		text = strconv.FormatFloat(number, 'f', -1, 64)
	}

	if strings.Contains(text, ".") {
		text = strings.TrimRight(strings.TrimRight(text, "0"), ".")
	}

	return groupDigits(text)
}

// countOf returns a count with its noun, as "9 building lines" or "1 group".
func countOf(count int, noun string) string {
	if count != 1 {
		noun += "s"
	}

	return describeNumber(float64(count)) + " " + noun
}

// groupDigits returns a written number with a comma between each three
// digits of its whole part, as 4,500.
func groupDigits(text string) string {
	whole, decimals, _ := strings.Cut(text, ".")
	sign := ""
	if strings.HasPrefix(whole, "-") || strings.HasPrefix(whole, "+") {
		sign, whole = whole[:1], whole[1:]
	}

	for position := len(whole) - 3; position > 0; position -= 3 {
		whole = whole[:position] + "," + whole[position:]
	}

	if decimals != "" {
		return sign + whole + "." + decimals
	}

	return sign + whole
}

// describeRange returns several amounts as one number where they agree, else
// as a range: "60–465". A share is a signed percentage: "+25%", "+10–30%".
// It returns "" for no amounts.
func describeRange(numbers []float64, isShare bool) string {
	if len(numbers) == 0 {
		return ""
	}

	scale, unit, sign := 1.0, "", ""
	if isShare {
		scale, unit, sign = 100, "%", "+"
	}

	low, high := slices.Min(numbers), slices.Max(numbers)
	lowText, highText := describeNumber(low*scale), describeNumber(high*scale)
	switch {
	case low == high && low <= 0:
		return lowText + unit
	case low == high:
		return sign + lowText + unit
	case high < 0:
		return lowText + unit + " to " + highText + unit
	case low < 0:
		return lowText + "–+" + highText + unit
	}

	return sign + lowText + "–" + highText + unit
}

// The days of a month and of a year, as the games count them.
const (
	monthDays = 30
	yearDays  = 365
)

// describeDays returns a time the games write in days as whole years where it
// makes them, else whole months, else days: "2 years", "1 month", "45 days".
func describeDays(days float64) string {
	count, unit := days, "day"
	switch whole := int(days); {
	case days == float64(whole) && whole > 0 && whole%yearDays == 0:
		count, unit = days/yearDays, "year"
	case days == float64(whole) && whole > 0 && whole%monthDays == 0:
		count, unit = days/monthDays, "month"
	}

	if count != 1 {
		unit += "s"
	}

	return describeNumber(count) + " " + unit
}
