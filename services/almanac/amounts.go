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

// Fact is one modifier, amount or plain-language fact a definition states about itself.
type Fact struct {
	Label      string      `json:"label"`
	Text       string      `json:"text"`
	Tone       Tone        `json:"tone,omitempty"`
	Where      string      `json:"where,omitempty"`
	Conditions []Condition `json:"conditions,omitempty"`
	Need       string      `json:"need,omitempty"`
	Facts      []Fact      `json:"facts,omitempty"`
}

// Tone indicates whether a numeric value is beneficial or harmful to its holder.
type Tone string

// Tone values.
const (
	ToneGain Tone = "gain"
	ToneLoss Tone = "loss"
)

const (
	modifierEnding       = "_modifier"
	aiPrefix             = "ai_"
	customKey            = "custom"
	formatPercent        = "percent"
	formatAlreadyPercent = "already_percent"
	formatDecimals       = "decimals"
	formatNoSign         = "no_difference_sign"
	formatSuffix         = "suffix"
	formatColor          = "color"
	colorBad             = "bad"
	colorNeutral         = "neutral"
	defaultDecimals      = 2
	monthDays            = 30
	yearDays             = 365
)

type modifierBlock struct {
	Games    []string
	Database string
	Key      string
	Where    string
}

var modifierBlocks = []modifierBlock{
	{Games: []string{game.CK3}, Database: dbInnovations, Key: "character_modifier", Where: "For the culture's characters"},
	{Games: []string{game.CK3}, Database: dbInnovations, Key: "county_modifier", Where: "In the culture's counties"},
	{Games: []string{game.CK3}, Database: dbInnovations, Key: "province_modifier", Where: "In the culture's provinces"},
	{Games: []string{game.CK3}, Database: dbInnovations, Key: "culture_modifier", Where: "For the culture"},
	{Games: []string{game.Vic3}, Database: "production_methods", Key: "country_modifiers", Where: "For the country"},
	{Games: []string{game.Vic3}, Database: "production_methods", Key: "state_modifiers", Where: "In the state"},
	{Games: []string{game.Vic3}, Database: dbTechnologies, Key: "modifier"},
	{Games: []string{game.EU5}, Database: "building_types", Key: "modifier", Where: "In the location"},
	{Games: []string{game.EU5}, Database: "building_types", Key: "raw_modifier", Where: "In the location"},
	{Games: []string{game.EU5}, Database: "building_types", Key: "capital_modifier", Where: "In the location, if it is the capital"},
	{Games: []string{game.EU5}, Database: "building_types", Key: "market_center_modifier", Where: "In the location, if it is a market center"},
	{Games: []string{game.EU5}, Database: "building_types", Key: "capital_country_modifier", Where: "For the country, if built in its capital"},
	{Games: []string{game.EU5}, Database: "advances"},
}

var ck3Places = []struct{ Key, Header string }{
	{"county_holder_character", "BUILDING_EFFECT_COUNTY_HOLDER_CHARACTER_HEADER"},
	{"duchy_capital_county", "BUILDING_EFFECT_DUCHY_CAPITAL_HEADER"},
	{"province", "BUILDING_EFFECT_PROVINCE_HEADER"},
	{"county", "BUILDING_EFFECT_COUNTY_HEADER"},
	{"market", "BUILDING_EFFECT_MARKET_HEADER"},
	{"character", "BUILDING_EFFECT_CHARACTER_HEADER"},
}

var ck3BuildingDatabases = []string{dbBuildings, dbDomicileBuildings}

func listGives(ws *workspace.Workspace, definition index.Site) []Fact {
	tree, statement, err := ws.FindStatement(definition)
	if err != nil {
		return nil
	}

	database := ws.Index.ToReference(definition).Database
	related := make(map[int32]bool)
	needs := make(map[int32]index.Relation)
	for _, rel := range ws.Index.ListRelations(ws.Schema, definition) {
		occ := ws.Index.Occurrence(rel.Reference)
		if rel.Reference.File != definition.File || rel.Source != definition {
			continue
		}

		related[occ.Statement] = true
		if rel.Kind == index.RelationConsumes && rel.AmountKey != "" {
			needStmt := tree.Statements[occ.Statement].Parent
			amountStmt, _ := tree.FindChild(needStmt, rel.AmountKey)
			related[amountStmt], needs[needStmt] = true, rel
		}
	}

	references := readReferences(ws.Index, definition)
	var out []Fact
	for child := range tree.Children(statement) {
		key := tree.Text(tree.Statements[child].Key)
		where, isBlock := findModifierPlace(ws, database, key)
		needRel, isNeed := needs[child]
		switch {
		case isBlock:
			fact := Fact{Where: where}
			if isCK3Building(ws, database) {
				fact.Conditions = listBlockConditions(ws, tree, child, related, references)
			}

			out = append(out, readModifiers(ws, tree, child, related, fact)...)

		case isNeed:
			out = append(out, readNeed(ws, tree, child, related, references, needRel))

		case key == customKey && database == dbInnovations:
			rawVal := tree.Unquoted(tree.Statements[child].Value)
			locText, _, _ := ws.LookupLocalization(rawVal)
			out = append(out, Fact{Label: cmp.Or(ws.PlainText(locText), rawVal)})
		}
	}

	if _, isLoose := findModifierPlace(ws, database, ""); isLoose {
		out = append(out, readModifiers(ws, tree, statement, related, Fact{})...)
	}

	return out
}

func readNeed(
	ws *workspace.Workspace,
	tree *jomini.Tree,
	statement int32,
	related map[int32]bool,
	references map[int32]lang.Reference,
	rel index.Relation,
) Fact {
	need := Fact{
		Label:      describeGiver(ws, []index.Relation{rel})[0].Text,
		Need:       ws.Index.ToReference(rel.Target).ToID(),
		Conditions: listBlockConditions(ws, tree, statement, related, references),
	}
	for holder := range tree.Children(statement) {
		for block := range tree.Children(holder) {
			blockKey := tree.Text(tree.Statements[block].Key)
			where, ok := findModifierPlace(ws, ck3BuildingDatabases[0], blockKey)
			if ok {
				fact := Fact{
					Where:      where,
					Conditions: listBlockConditions(ws, tree, block, related, references),
				}
				need.Facts = append(need.Facts, readModifiers(ws, tree, block, related, fact)...)
			}
		}
	}

	return need
}

func isCK3Building(ws *workspace.Workspace, database string) bool {
	return ws.Game.ID == game.CK3 && slices.Contains(ck3BuildingDatabases, database)
}

func findModifierPlace(ws *workspace.Workspace, database, key string) (string, bool) {
	for _, row := range modifierBlocks {
		if row.Database == database && row.Key == key && slices.Contains(row.Games, ws.Game.ID) {
			return row.Where, true
		}
	}

	if !isCK3Building(ws, database) ||
		!strings.HasSuffix(key, modifierEnding) ||
		strings.HasPrefix(key, aiPrefix) {
		return "", false
	}

	for _, place := range ck3Places {
		if !strings.HasPrefix(key, place.Key) {
			continue
		}

		locText, _, _ := ws.LookupLocalization(place.Header)

		return cmp.Or(strings.TrimSuffix(ws.PlainText(locText), ":"), toWords(key)), true
	}

	return toWords(key), true
}

func readModifiers(
	ws *workspace.Workspace,
	tree *jomini.Tree,
	block int32,
	related map[int32]bool,
	fact Fact,
) []Fact {
	var out []Fact
	for child := range tree.Children(block) {
		if modifier, ok := readModifier(ws, tree, child, fact); ok && !related[child] {
			out = append(out, modifier)
		}
	}

	return out
}

func readModifier(
	ws *workspace.Workspace, tree *jomini.Tree, statement int32, fact Fact,
) (Fact, bool) {
	current := tree.Statements[statement]
	key, value := tree.Text(current.Key), tree.Unquoted(current.Value)
	number, isNumber := resolveNumber(ws, tree, current.Value)
	title := ws.LookupModifierTitle(key)
	isModifier := title != "" || ws.Schema.DeclaresModifier(key)
	if current.IsBlock() || !isModifier || (!isNumber && !slices.Contains(lang.Bools, value)) {
		return Fact{}, false
	}

	fact.Label, fact.Text, fact.Tone = cmp.Or(title, key), "", ""
	switch {
	case isNumber:
		fact.Text, fact.Tone = formatModifier(ws, key, number)

	case value != lang.Yes:
		fact.Text = "No"
	}

	return fact, true
}

func resolveNumber(ws *workspace.Workspace, tree *jomini.Tree, value jomini.Span) (float64, bool) {
	if number, ok := tree.ResolveNumber(value); ok {
		return number, true
	}

	if value.IsEmpty() {
		return 0, false
	}

	return ws.ResolveScriptValue(tree.Unquoted(value))
}

func readAmount(ws *workspace.Workspace, rel index.Relation) (float64, bool) {
	tree, statement, err := ws.FindStatement(rel.Reference)
	if err != nil {
		return 0, false
	}

	if rel.AmountKey != "" {
		beside, ok := tree.FindChild(tree.Statements[statement].Parent, rel.AmountKey)
		if !ok {
			return 0, false
		}

		statement = beside
	}

	return resolveNumber(ws, tree, tree.Statements[statement].Value)
}

func formatModifier(ws *workspace.Workspace, key string, number float64) (string, Tone) {
	ref := lang.Reference{Database: ws.Schema.ModifierDatabase(), Name: key}
	winner, ok := ws.Index.FindKept(ws.Schema, ref)
	if !ok {
		return describeNumber(number), ""
	}

	tree, statement, err := ws.FindStatement(winner.Site)
	if err != nil {
		return describeNumber(number), ""
	}

	read := func(fieldKey string) string {
		value, _ := tree.FindChildValue(statement, fieldKey)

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

	suffix, _, _ := ws.LookupLocalization(read(formatSuffix))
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

func describeNumber(number float64) string {
	return roundNumber(number, defaultDecimals)
}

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

func countOf(count int, noun string) string {
	if count != 1 {
		noun += "s"
	}

	return describeNumber(float64(count)) + " " + noun
}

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

func describeDays(days float64) string {
	count, unit := days, "day"
	whole := int(days)
	switch {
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
