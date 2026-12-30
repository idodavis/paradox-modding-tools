package almanac

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strings"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/engine/loc"
	"paradox-modding-tools/services/workspace"
)

// Detail holds everything the Almanac detail pane shows about one definition node.
type Detail struct {
	Node       Node            `json:"node"`
	Language   string          `json:"language"`
	Script     string          `json:"script"`
	ScriptLine int             `json:"scriptLine"`
	About      []Fact          `json:"about"`
	Gives      []Fact          `json:"gives"`
	Texts      []TextField     `json:"texts"`
	Options    []TextField     `json:"options"`
	FiredBy    []Wire          `json:"firedBy"`
	Relations  []Wire          `json:"relations"`
	Modified   []ModifierGroup `json:"modified"`
	Related    map[string]Node `json:"related"`
	GameRules  []GameRule      `json:"gameRules"`
	Copy       *Node           `json:"copy,omitempty"`
}

// TextField is one top-level localization key or event option block written on a definition.
type TextField struct {
	Key        string       `json:"key"`
	Line       int          `json:"line"`
	Conditions []Condition  `json:"conditions,omitempty"`
	Choices    []TextChoice `json:"choices,omitempty"`
}

// TextChoice is one direct localization variant or selector block (such as first_valid) inside a
// TextField.
type TextChoice struct {
	Description string        `json:"description,omitempty"`
	Conjunction string        `json:"conjunction,omitempty"`
	Variants    []TextVariant `json:"variants"`
}

// TextVariant is one localized text variant a key can show, with any trigger conditions gating it.
type TextVariant struct {
	Key          string         `json:"key"`
	Text         string         `json:"text"`
	Segments     []loc.Segment  `json:"segments"`
	Missing      bool           `json:"missing,omitempty"`
	Conditions   []Condition    `json:"conditions,omitempty"`
	Line         int            `json:"line"`
	Localization workspace.Site `json:"localization"`
}

// ModifierGroup groups modifiers applying directly to a node or through one of its parent groups.
type ModifierGroup struct {
	Title     string     `json:"title"`
	Modifiers []Modifier `json:"modifiers"`
}

// Modifier describes one modifier key affecting a node and the definitions that set it.
type Modifier struct {
	Label       string `json:"label"`
	Least       Fact   `json:"least"`
	Most        Fact   `json:"most"`
	Definitions []Wire `json:"definitions"`
}

// GameRule is one game_rules definition checked by a definition's triggers, with its options.
type GameRule struct {
	ID      string           `json:"id"`
	Options []GameRuleOption `json:"options"`
}

// GameRuleOption is one selectable option of a GameRule.
type GameRuleOption struct {
	Key         string `json:"key"`
	Text        string `json:"text"`
	Description string `json:"description"`
	Default     bool   `json:"default,omitempty"`
}

type factRow struct {
	Game     string
	Database string
	Costs    []string
	Facts    []string
	Tiers    []string
	MaxKey   string
}

const (
	relationChecks   index.RelationKind = "checks"
	relationNames    index.RelationKind = "names"
	relationModifies index.RelationKind = "modifies"

	districtEnding = "_district"
	ruleTrigger    = "has_game_rule"
	ruleCategories = "categories"
	ruleDefault    = "default"
	settingPrefix  = "setting_"
	settingEnding  = "_desc"
	triggeredText  = "triggered_desc"
)

var (
	modifierOwners = map[string][]string{
		game.Vic3: {dbBuildings, "building_groups", dbGoods, "pop_types"},
		game.CK3:  {"holdings", dbDistricts, dbTradeGoodTypes, dbTradeGoodCategories},
		game.EU5:  {"building_types", dbGoods, "pop_types"},
	}

	factRows = []factRow{
		{
			Game:     game.CK3,
			Database: dbBuildings,
			Costs:    []string{"cost_gold", "cost_prestige", "construction_time"},
		},
		{Game: game.CK3, Database: dbDomicileBuildings, Costs: []string{"construction_time"}},
		{
			Game:     game.CK3,
			Database: dbDistricts,
			Facts:    []string{"can_be_replaced", "rebuild_cost", "governments", "provinces"},
		},
		{
			Game:     game.CK3,
			Database: dbTradeGoodTypes,
			Costs:    []string{"base_price"},
			Facts:    []string{"origin", "is_basic"},
		},
		{
			Game:     game.CK3,
			Database: dbTradeGoodCategories,
			Facts:    []string{"milestone_interval", "trade_route_length_mult"},
		},
		{
			Game:     game.Vic3,
			Database: dbBuildings,
			Costs:    []string{"required_construction"},
			Facts: []string{
				"expandable", "city_type", "ownership_type", "buildable", "has_max_level",
			},
		},
		{
			Game:     game.Vic3,
			Database: dbGoods,
			Costs:    []string{"cost"},
			Facts: []string{
				"prestige_factor", "traded_quantity", "convoy_cost_multiplier",
				"obsession_chance", "consumption_tax_cost", "local", "tradeable", "fixed_price",
			},
		},
		{
			Game:     game.Vic3,
			Database: "eras",
			Facts:    []string{"technology_cost", "start_date", "end_date"},
		},
		{
			Game:     game.EU5,
			Database: "building_types",
			Costs:    []string{"build_time"},
			Facts: []string{
				"is_foreign", "construction_demand", "custom_tags",
				"need_good_relation", "always_add_demands",
			},
			Tiers:  []string{"rural_settlement", "town", "city", "megalopolis"},
			MaxKey: "max_levels",
		},
		{
			Game:     game.EU5,
			Database: dbGoods,
			Costs:    []string{"default_market_price"},
			Facts: []string{
				"demand_add", "transport_cost", "demand_multiply",
				"custom_tags", "food", "base_production",
			},
		},
	}

	costLabels = map[string]string{
		"cost_gold":             "Gold",
		"cost_prestige":         "Prestige",
		"construction_time":     "Build time",
		"required_construction": "Construction",
		"build_time":            "Build time",
		"base_price":            "Base price",
		"default_market_price":  "Base price",
		"cost":                  "Base price",
	}
	buildTimes = []string{"construction_time", "build_time"}
	gatherings = map[string]struct{ Key, Default string }{
		game.EU5: {Key: "method", Default: "farming"},
	}
	foundPlaces = map[string]struct{ Places, List string }{
		game.CK3:  {Places: "counties", List: "counties"},
		game.Vic3: {Places: "state regions"},
		game.EU5:  {Places: "locations"},
	}
	textPicks = map[string]string{"first_valid": "or else", "random_valid": "or"}
)

// BuildDetail returns the full detail of the definition named by id ("database:key").
func (s *Service) BuildDetail(id string) (Detail, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return Detail{}, err
	}

	definition, err := findSubject(ws, id)
	if err != nil {
		return Detail{}, err
	}

	detail := Detail{
		Node:      makeNode(ws, definition),
		Language:  ws.Languages()[0],
		Related:   make(map[string]Node),
		About:     listAbout(ws, definition),
		Gives:     listGives(ws, definition),
		Texts:     []TextField{},
		Options:   []TextField{},
		FiredBy:   []Wire{},
		Relations: []Wire{},
		Modified:  []ModifierGroup{},
		GameRules: []GameRule{},
	}
	describeNode(ws, &detail.Node, definition)
	detail.Node.Painting = findPainting(ws, definition)
	detail.Node.Summary = describeHead(ws, definition)
	if detail.Node.Kind == lang.KindBuilding {
		detail.Node.Building = buildBuildingTable(
			ws, []index.Site{definition}, definition, Filter{}, nil,
		)
	}

	if document, statement, ok := walkStatement(ws, definition); ok {
		span := document.Tree.Statements[statement].Span
		detail.Script = document.Tree.Text(span)
		detail.ScriptLine = document.Tree.Lines.ToPosition(span.Start).Line + 1
		detail.Texts, detail.Options = listTextFields(
			ws, document, statement, detail.Node.Kind,
		)
		detail.GameRules = listGameRules(ws, document, statement)
	}

	hasDescription := slices.ContainsFunc(detail.Texts, func(field TextField) bool {
		return field.Key == lang.DescriptionKey
	})
	if built, ok := describeBuiltDescription(ws, definition); ok && !hasDescription {
		detail.Texts = append(detail.Texts, built)
	}

	detail.addFirings(ws, definition)
	detail.addRelations(ws, definition)
	detail.addModifiers(ws, definition)

	winner, _ := ws.Index.FindKeptLocal(
		ws.Schema, ws.Index.ToReference(definition), definition.File,
	)
	if len(winner.Beaten) > 0 {
		hidden := winner.Beaten[len(winner.Beaten)-1]
		detail.Copy = &Node{
			ID:       detail.Node.ID,
			Database: detail.Node.Database,
			Key:      detail.Node.Key,
			Title:    detail.Node.Title,
			Origin:   ws.Index.File(hidden).Origin,
			Site:     workspace.ToSite(ws, ws.Index, hidden),
		}
	}

	return detail, nil
}

func describeHead(ws *workspace.Workspace, definition index.Site) string {
	head := ws.Schema.DescribeDefinition(ws.Index.ToReference(definition).Database, false)
	head = strings.ToUpper(head[:1]) + head[1:]
	groups := listGroups(ws, definition)
	if len(groups) > 0 {
		head += " in " + groups[0].Title
	}

	era := findEra(ws, definition)
	firstLevel := listBuildingLevels(ws, definition)[0]
	unlocks := pickRelations(ws, firstLevel, index.RelationUnlock, false)
	if era == "" && len(unlocks) > 0 {
		era = findEra(ws, unlocks[0].Source)
	}

	eras := listEras(ws)
	position := slices.IndexFunc(eras, func(node Node) bool { return node.ID == era })
	if position >= 0 && (len(groups) == 0 || groups[0].Title != eras[position].Title) {
		head += " · " + eras[position].Title
	}

	return head
}

func (d *Detail) addFirings(ws *workspace.Workspace, definition index.Site) {
	seen := make(map[index.Site]bool)
	add := func(wires []Wire, fire index.Fire, other index.Site) []Wire {
		lineKey := index.Site{
			File:       fire.Reference.File,
			Occurrence: ws.Index.Occurrence(fire.Reference).Line,
		}
		if seen[lineKey] {
			return wires
		}

		seen[lineKey] = true
		node := makeNode(ws, other)
		d.Related[node.ID] = node
		wire := makeWire(
			ws,
			ws.Index.ToReference(fire.Source).ToID(),
			ws.Index.ToReference(fire.Target).ToID(),
			fire.Reference,
		)
		for _, effect := range fire.Via {
			wire.Via = append(wire.Via, ws.Index.ToReference(effect).Name)
		}

		return append(wires, wire)
	}

	acting := ws.Index.ListActing(ws.Schema, ws.Index.ToReference(definition), definition.File)
	for _, written := range acting {
		for _, fire := range ws.Index.ListFires(ws.Schema, written, true) {
			d.Node.Fires = add(d.Node.Fires, fire, fire.Target)
		}
	}

	seen = make(map[index.Site]bool)
	for _, fire := range ws.Index.ListFiredBy(ws.Schema, definition, true) {
		d.FiredBy = add(d.FiredBy, fire, fire.Source)
	}
}

func (d *Detail) addRelations(ws *workspace.Workspace, definition index.Site) {
	id := d.Node.ID
	isGood := d.Node.Kind == lang.KindGood || d.Node.Kind == lang.KindGoodCategory
	put := func(wire Wire, other index.Site) {
		node := makeNode(ws, other)
		if node.Kind == lang.KindProductionMethodGroup {
			node.Summary = listHolders(ws, other)
		}

		d.Related[node.ID] = node
		exists := slices.ContainsFunc(d.Relations, func(existing Wire) bool {
			return existing.From == wire.From &&
				existing.To == wire.To &&
				existing.Relation == wire.Relation &&
				existing.Title == wire.Title
		})
		if !exists {
			d.Relations = append(d.Relations, wire)
		}
	}

	if isGood {
		flow := &canvasFlow{
			ws:        ws,
			sites:     make(map[string]index.Site),
			positions: make(map[string]int),
		}
		producers, consumers := flow.listBuildingFlows(definition)
		for _, member := range slices.Concat(producers, consumers) {
			node := flow.describeBuildingFlow(member, 1)
			wire := Wire{
				From:     node.ID,
				To:       id,
				Relation: member.relation,
				Via:      strings.Fields(member.via),
				Site:     workspace.ToSite(ws, ws.Index, member.reference),
			}
			if len(node.Facts) > 0 {
				wire.Amount = node.Facts[0].Text
			}

			put(wire, member.building)
		}
	}

	for _, rel := range ws.Index.ListRelations(ws.Schema, definition) {
		isGoodFlow := rel.Target == definition &&
			(slices.Contains(producerRelations, rel.Kind) || rel.Kind == index.RelationConsumes)
		if isGood && isGoodFlow {
			continue
		}

		wire := Wire{
			From:     ws.Index.ToReference(rel.Source).ToID(),
			To:       ws.Index.ToReference(rel.Target).ToID(),
			Relation: rel.Kind,
			Share:    rel.Share,
			Site:     workspace.ToSite(ws, ws.Index, rel.Reference),
		}
		if number, ok := readAmount(ws, rel); ok {
			wire.Amount = describeRange([]float64{number}, rel.Share)
		}

		if rel.Count > 0 {
			wire.Amount = lang.DescribeCount(rel.Count)
		}

		other := rel.Target
		if rel.Target == definition {
			other = rel.Source
		}

		put(wire, other)
	}

	d.addMentions(ws, definition, put)
}

func listHolders(ws *workspace.Workspace, group index.Site) string {
	var titles []string
	for _, rel := range pickRelations(ws, group, index.RelationPart, true) {
		titles = append(titles, ws.LookupTitle(rel.Target))
	}

	return lang.JoinList(titles, "and")
}

func (d *Detail) addMentions(
	ws *workspace.Workspace, definition index.Site, put func(Wire, index.Site),
) {
	reference := ws.Index.ToReference(definition)
	drawn := ws.Game.AlmanacKinds
	said := map[string]bool{lang.LocalizationDatabase: true}
	for _, fire := range d.FiredBy {
		said[fire.From] = true
		for _, effect := range fire.Via {
			said[effect] = true
		}
	}

	for _, rel := range d.Relations {
		for _, end := range []string{rel.From, rel.To} {
			said[lang.ParseID(end).Database] = true
		}
	}

	refs := ws.Index.ListReferencesTo(ws.Schema, reference.Database, reference.Name)
	for _, refSite := range refs {
		holder, nested := ws.Index.FindDefinition(refSite)
		if !nested || ws.Index.Occurrence(refSite).Relation != 0 || holder == definition {
			continue
		}

		named := ws.Index.ToReference(holder)
		if !said[named.Database] && !said[named.ToID()] && !said[named.Name] {
			put(Wire{
				From:     named.ToID(),
				To:       d.Node.ID,
				Relation: relationChecks,
				Site:     workspace.ToSite(ws, ws.Index, refSite),
			}, holder)
		}
	}

	if !slices.Contains(ws.Schema.FireDatabases, reference.Database) {
		return
	}

	for _, refSite := range ws.Index.ListReferences(definition) {
		named := ws.Index.ToReference(refSite)
		winner, kept := ws.Index.FindKept(ws.Schema, named)
		if kept && slices.Contains(drawn, ws.Schema.LookupKind(named.Database)) {
			put(Wire{
				From:     d.Node.ID,
				To:       named.ToID(),
				Relation: relationNames,
				Site:     workspace.ToSite(ws, ws.Index, refSite),
			}, winner.Site)
		}
	}
}

func (d *Detail) addModifiers(ws *workspace.Workspace, definition index.Site) {
	if d.Node.Kind == lang.KindProductionMethod || d.Node.Kind == lang.KindProductionMethodGroup {
		return
	}

	keys := make(map[string]bool)
	for _, database := range modifierOwners[ws.Game.ID] {
		for _, site := range ws.Index.ListDefinitions(database) {
			keys[ws.Index.ToReference(site).Name] = true
		}
	}

	groups, owners := listModifierOwners(ws, definition, keys)
	if len(groups) == 0 {
		return
	}

	modifiersDB := ws.Schema.ModifierDatabase()
	cuts := make(map[string]string)
	for _, site := range ws.Index.ListDefinitions(modifiersDB) {
		key := ws.Index.ToReference(site).Name
		if _, ok := owners[findModifierOwner(key, keys)]; ok {
			cuts[key] = cutModifierOwners(key, keys)
		}
	}

	sortedKeys := slices.SortedFunc(maps.Keys(cuts), func(first, second string) int {
		return cmp.Or(strings.Compare(cuts[first], cuts[second]), strings.Compare(first, second))
	})
	for _, key := range sortedKeys {
		if modifier, ok := d.describeModifier(ws, modifiersDB, key); ok {
			group := &groups[owners[findModifierOwner(key, keys)]]
			group.Modifiers = append(group.Modifiers, modifier)
		}
	}

	for _, group := range groups {
		if len(group.Modifiers) > 0 {
			d.Modified = append(d.Modified, group)
		}
	}
}

func listModifierOwners(
	ws *workspace.Workspace, definition index.Site, keys map[string]bool,
) ([]ModifierGroup, map[string]int) {
	var groups []ModifierGroup
	owners := make(map[string]int)
	add := func(key, title string) {
		position := slices.IndexFunc(groups, func(group ModifierGroup) bool {
			return group.Title == title
		})
		if position < 0 {
			position = len(groups)
			groups = append(groups, ModifierGroup{Title: title})
		}

		owners[key] = position
	}

	if own := ws.Index.ToReference(definition).Name; keys[own] {
		add(own, "On "+cmp.Or(ws.LookupTitle(definition), own))
	}

	holders := []index.Site{definition}
	for range 2 {
		var above []index.Site
		for _, holder := range holders {
			for _, rel := range ws.Index.ListRelations(ws.Schema, holder, index.RelationPart) {
				if rel.Source != holder {
					continue
				}

				above = append(above, rel.Target)
				key := ws.Index.ToReference(rel.Target).Name
				title := "Through " + cmp.Or(ws.LookupTitle(rel.Target), key)
				if _, known := owners[key]; keys[key] && !known {
					add(key, title)
				}

				if holding, cut := strings.CutSuffix(key, districtEnding); cut && keys[holding] {
					add(holding, title)
				}
			}
		}

		holders = above
	}

	return groups, owners
}

func cutModifierOwners(key string, keys map[string]bool) string {
	for owner := findModifierOwner(key, keys); owner != ""; owner = findModifierOwner(key, keys) {
		key = strings.Trim(strings.Replace("_"+key+"_", "_"+owner+"_", "_", 1), "_")
	}

	return key
}

func (d *Detail) describeModifier(
	ws *workspace.Workspace, database, key string,
) (Modifier, bool) {
	type setter struct {
		wire   Wire
		number float64
	}

	var setters []setter
	for _, refSite := range ws.Index.ListReferencesTo(ws.Schema, database, key) {
		holder, nested := ws.Index.FindDefinition(refSite)
		if !nested || ws.Index.Occurrence(refSite).Relation != 0 {
			continue
		}

		wire := Wire{
			From:     ws.Index.ToReference(holder).ToID(),
			To:       d.Node.ID,
			Relation: relationModifies,
			Site:     workspace.ToSite(ws, ws.Index, refSite),
		}
		number := 0.0
		if tree, statement, err := ws.FindStatement(refSite); err == nil {
			if value, ok := resolveNumber(ws, tree, tree.Statements[statement].Value); ok {
				number = value
				wire.Amount, wire.Tone = formatModifier(ws, key, value)
			}
		}

		node := makeNode(ws, holder)
		d.Related[node.ID] = node
		setters = append(setters, setter{wire: wire, number: number})
	}

	if len(setters) == 0 {
		return Modifier{}, false
	}

	slices.SortStableFunc(setters, func(first, second setter) int {
		return cmp.Compare(math.Abs(second.number), math.Abs(first.number))
	})

	modifier := Modifier{Label: cmp.Or(ws.LookupModifierTitle(key), key)}
	for _, item := range setters {
		exists := slices.ContainsFunc(modifier.Definitions, func(wire Wire) bool {
			return wire.From == item.wire.From
		})
		if !exists {
			modifier.Definitions = append(modifier.Definitions, item.wire)
		}
	}

	amounts := slices.DeleteFunc(setters, func(item setter) bool { return item.wire.Amount == "" })
	if len(amounts) > 0 {
		compareNumbers := func(first, second setter) int {
			return cmp.Compare(first.number, second.number)
		}
		least := slices.MinFunc(amounts, compareNumbers)
		most := slices.MaxFunc(amounts, compareNumbers)
		modifier.Least = Fact{Text: least.wire.Amount, Tone: least.wire.Tone}
		modifier.Most = Fact{Text: most.wire.Amount, Tone: most.wire.Tone}
	}

	return modifier, true
}

func findModifierOwner(key string, keys map[string]bool) string {
	owner, place := "", 0
	padded := "_" + key + "_"
	for name := range keys {
		position := strings.Index(padded, "_"+name+"_")
		if position >= 0 && (len(name) > len(owner) || (len(name) == len(owner) && position < place)) {
			owner, place = name, position
		}
	}

	return owner
}

func listAbout(ws *workspace.Workspace, definition index.Site) []Fact {
	about := []Fact{}
	sites := []index.Site{definition}
	for _, group := range listGroups(ws, definition) {
		if site, err := findSubject(ws, group.ID); err == nil {
			sites = append(sites, site)
		}
	}

	if levels := listBuildingLevels(ws, definition); len(levels) > 1 {
		about = append(about, Fact{
			Label: "building levels",
			Text:  lang.DescribeCount(len(levels)),
		})
	}

	for _, site := range sites {
		if found := describeFound(ws, site); found != "" {
			about = append(about, Fact{
				Label: "found in",
				Text:  strings.TrimPrefix(found, "Found in "),
			})
		}
	}

	if ws.Schema.LookupKind(ws.Index.ToReference(definition).Database) != lang.KindBuilding {
		about = append(about, listCosts(ws, definition)...)
	}

	return append(about, listPlainFacts(ws, definition)...)
}

func listCosts(ws *workspace.Workspace, definition index.Site) []Fact {
	row, tree, statement, ok := findFactRow(ws, definition)
	if !ok {
		return nil
	}

	var costs []Fact
	for _, key := range row.Costs {
		child, written := tree.FindChild(statement, key)
		if !written {
			continue
		}

		number, isNumber := resolveNumber(ws, tree, tree.Statements[child].Value)
		if !isNumber {
			continue
		}

		cost := Fact{Label: costLabels[key], Text: lang.DescribeNumber(number)}
		if slices.Contains(buildTimes, key) {
			cost.Text = lang.DescribeDays(number)
		}

		costs = append(costs, cost)
	}

	return costs
}

func listSettlementTiers(ws *workspace.Workspace, definition index.Site) []string {
	row, tree, statement, ok := findFactRow(ws, definition)
	if !ok {
		return nil
	}

	var tiers []string
	for _, key := range row.Tiers {
		child, written := tree.FindChild(statement, key)
		if !written || tree.Unquoted(tree.Statements[child].Value) != lang.Yes {
			continue
		}

		locText, _, _ := ws.LookupLocalization(key)
		tiers = append(tiers, cmp.Or(ws.PlainText(locText), toWords(key)))
	}

	return tiers
}

func describeMaxLevels(ws *workspace.Workspace, definition index.Site) string {
	row, tree, statement, ok := findFactRow(ws, definition)
	if !ok || row.MaxKey == "" {
		return ""
	}

	child, written := tree.FindChild(statement, row.MaxKey)
	if !written {
		return ""
	}

	number, isNumber := resolveNumber(ws, tree, tree.Statements[child].Value)
	switch {
	case !isNumber:
		return ""

	case number == 1:
		return "1 building level"
	}

	return "up to " + lang.Plural(int(number), "building level", "building levels")
}

func listPlainFacts(ws *workspace.Workspace, definition index.Site) []Fact {
	row, tree, statement, ok := findFactRow(ws, definition)
	if !ok {
		return nil
	}

	var out []Fact
	for _, key := range row.Facts {
		child, written := tree.FindChild(statement, key)
		if !written || tree.Statements[child].IsBlock() {
			continue
		}

		words := toWords(key)
		value := tree.Unquoted(tree.Statements[child].Value)
		fact := Fact{Label: strings.ToUpper(words[:1]) + words[1:], Text: value}
		number, isNumber := resolveNumber(ws, tree, tree.Statements[child].Value)
		locText, _, hasText := ws.LookupLocalization(value)
		switch {
		case isNumber:
			fact.Text = lang.DescribeNumber(number)

		case slices.Contains(lang.Bools, value):
			fact.Label, fact.Text = key+" = "+value, ""

		case hasText:
			fact.Text = ws.PlainText(locText)
		}

		out = append(out, fact)
	}

	return out
}

func findFactRow(
	ws *workspace.Workspace, definition index.Site,
) (factRow, *jomini.Tree, int32, bool) {
	database := ws.Index.ToReference(definition).Database
	position := slices.IndexFunc(factRows, func(row factRow) bool {
		return row.Game == ws.Game.ID && row.Database == database
	})
	tree, statement, err := ws.FindStatement(definition)
	if position < 0 || err != nil {
		return factRow{}, nil, 0, false
	}

	return factRows[position], tree, statement, true
}

func describeFound(ws *workspace.Workspace, definition index.Site) string {
	places := foundPlaces[ws.Game.ID]
	count := 0
	for _, rel := range pickRelations(ws, definition, index.RelationResource, true) {
		count += rel.Count
		tree, statement, err := ws.FindStatement(rel.Target)
		if listStmt, ok := tree.FindChild(statement, places.List); err == nil && ok && rel.Count == 0 {
			count += int(tree.Statements[listStmt].Last - listStmt - 1)
		}
	}

	if count == 0 {
		return ""
	}

	found := "Found in " + lang.DescribeCount(count) + " " + places.Places
	row := gatherings[ws.Game.ID]
	if tree, statement, err := ws.FindStatement(definition); err == nil && row.Key != "" {
		method, _ := tree.FindChildValue(statement, row.Key)
		method = cmp.Or(method, row.Default)
		locText, _, _ := ws.LookupLocalization(method)
		words := cmp.Or(ws.PlainText(locText), toWords(method))
		found += " · " + strings.ToUpper(words[:1]) + words[1:]
	}

	return found
}

func listTextFields(
	ws *workspace.Workspace,
	document lang.Document,
	statement int32,
	nodeKind string,
) (texts, options []TextField) {
	tree := document.Tree
	texts, options = []TextField{}, []TextField{}
	for child := range tree.Children(statement) {
		current := tree.Statements[child]
		key := tree.Text(current.Key)
		field := TextField{
			Key:  key,
			Line: tree.Lines.ToPosition(current.Span.Start).Line + 1,
		}
		isLoc := slices.ContainsFunc(document.Records[child].References, func(ref lang.Reference) bool {
			return ref.Database == lang.LocalizationDatabase
		})
		switch {
		case key == optionKey:
			field.Conditions = describeLimit(ws, document, child)
			if nameStmt, ok := tree.FindChild(child, optionName); ok {
				field.Choices = listTextChoices(ws, document, nameStmt)
			}

			options = append(options, field)

		case nodeKind != "" && key != lang.TitleKey && key != lang.DescriptionKey:

		case isLoc || (current.IsBlock() &&
			(key == lang.DescriptionKey || key == lang.TitleKey || key == optionName)):
			field.Choices = listTextChoices(ws, document, child)
			if len(field.Choices) > 0 {
				texts = append(texts, field)
			}
		}
	}

	return texts, options
}

func listTextChoices(
	ws *workspace.Workspace, document lang.Document, statement int32,
) []TextChoice {
	tree := document.Tree
	if !tree.Statements[statement].IsBlock() {
		variant, ok := makeTextVariant(ws, document, statement, nil)
		if !ok {
			return nil
		}

		return []TextChoice{{Variants: []TextVariant{variant}}}
	}

	var choices []TextChoice
	for child := range tree.Children(statement) {
		key := tree.Text(tree.Statements[child].Key)
		isOwn := key == lang.DescriptionKey || key == lang.LabelKey
		switch {
		case textPicks[key] != "":
			choices = append(choices, pickTextChoice(ws, document, child, key))

		case tree.Statements[child].IsBlock() && (isOwn || key == triggeredText):
			conditions := describeLimit(ws, document, child)
			for _, choice := range listTextChoices(ws, document, child) {
				choices = append(choices, holdUnder(choice, conditions))
			}

		case isOwn:
			variant, ok := makeTextVariant(
				ws, document, child, describeLimit(ws, document, statement),
			)
			if ok {
				choices = append(choices, TextChoice{Variants: []TextVariant{variant}})
			}
		}
	}

	return choices
}

func pickTextChoice(
	ws *workspace.Workspace, document lang.Document, block int32, key string,
) TextChoice {
	choice := TextChoice{Conjunction: textPicks[key]}
	if construct := document.Records[block].Construct; construct != nil {
		choice.Description = construct.Description
	}

	for _, inner := range listTextChoices(ws, document, block) {
		choice.Variants = append(choice.Variants, inner.Variants...)
	}

	return choice
}

func holdUnder(choice TextChoice, conditions []Condition) TextChoice {
	for position := range choice.Variants {
		if choice.Variants[position].Conditions == nil {
			choice.Variants[position].Conditions = conditions
		}
	}

	return choice
}

func makeTextVariant(
	ws *workspace.Workspace,
	document lang.Document,
	statement int32,
	conditions []Condition,
) (TextVariant, bool) {
	tree := document.Tree
	current := tree.Statements[statement]
	variant, ok := lookupTextVariant(ws, tree.Unquoted(current.Value))
	variant.Conditions = conditions
	variant.Line = tree.Lines.ToPosition(current.Span.Start).Line + 1
	if !ok {
		variant.Missing = current.ValueClass.IsIdentifier()
	}

	return variant, !ok || len(variant.Segments) > 0
}

func trimBreaks(segments []loc.Segment) []loc.Segment {
	isBlank := func(segment loc.Segment) bool {
		return segment.Markup == loc.MarkupBreak ||
			(segment.Markup == loc.MarkupText && strings.TrimSpace(segment.Text) == "")
	}
	for len(segments) > 0 && isBlank(segments[0]) {
		segments = segments[1:]
	}

	for len(segments) > 0 && isBlank(segments[len(segments)-1]) {
		segments = segments[:len(segments)-1]
	}

	return segments
}

func lookupTextVariant(ws *workspace.Workspace, key string) (TextVariant, bool) {
	variant := TextVariant{Key: key}
	text, winner, ok := ws.LookupLocalization(key)
	if !ok {
		return variant, false
	}

	variant.Text = ws.PlainText(text)
	variant.Segments = trimBreaks(ws.ExpandSegments(text))
	for position, segment := range variant.Segments {
		variant.Segments[position].Meaning = ws.ExplainDataCall(segment.DataCall)
	}

	variant.Localization = workspace.ToSite(ws, ws.Index, winner.Site)
	variant.Missing = ws.Index.Language(winner.Site) != ws.Languages()[0]

	return variant, true
}

func describeBuiltDescription(
	ws *workspace.Workspace, definition index.Site,
) (TextField, bool) {
	for _, named := range []index.Site{definition, listBuildingLevels(ws, definition)[0]} {
		key, ok := ws.FindBuiltKey(ws.Index.ToReference(named), lang.DescriptionKey)
		if !ok {
			continue
		}

		if variant, found := lookupTextVariant(ws, key); found {
			return TextField{
				Key:     lang.DescriptionKey,
				Choices: []TextChoice{{Variants: []TextVariant{variant}}},
			}, true
		}
	}

	return TextField{}, false
}

func listGameRules(
	ws *workspace.Workspace, document lang.Document, statement int32,
) []GameRule {
	rules := []GameRule{}
	tree := document.Tree
	for position := statement + 1; position < tree.Statements[statement].Last; position++ {
		if tree.Text(tree.Statements[position].Key) != ruleTrigger {
			continue
		}

		for _, reference := range document.Records[position].References {
			winner, kept := ws.Index.FindKept(ws.Schema, reference)
			if !kept {
				continue
			}

			holder, nested := ws.Index.FindDefinition(winner.Site)
			holderKey := ws.Index.ToReference(holder).Name
			already := slices.ContainsFunc(rules, func(rule GameRule) bool {
				return rule.ID == holderKey
			})
			if !nested || already {
				continue
			}

			rules = append(rules, makeGameRule(ws, holder))
		}
	}

	return rules
}

func makeGameRule(ws *workspace.Workspace, definition index.Site) GameRule {
	rule := GameRule{
		ID:      ws.Index.ToReference(definition).Name,
		Options: []GameRuleOption{},
	}
	tree, statement, err := ws.FindStatement(definition)
	if err != nil {
		return rule
	}

	defaultOpt, _ := tree.FindChildValue(statement, ruleDefault)
	for child := range tree.Children(statement) {
		key := tree.Text(tree.Statements[child].Key)
		if !tree.Statements[child].IsBlock() || key == ruleCategories {
			continue
		}

		locText, _, _ := ws.LookupLocalization(settingPrefix + key)
		descText, _, _ := ws.LookupLocalization(settingPrefix + key + settingEnding)
		rule.Options = append(rule.Options, GameRuleOption{
			Key:         key,
			Text:        ws.PlainText(locText),
			Description: ws.PlainText(descText),
			Default:     key == defaultOpt || (defaultOpt == "" && len(rule.Options) == 0),
		})
	}

	return rule
}
