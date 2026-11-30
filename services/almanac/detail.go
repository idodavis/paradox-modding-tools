// detail.go answers what the page shows about one node: the facts under its
// name, what it gives, its texts and options, its firings and links, the
// modifiers that apply to it, the game rules it reads and the copy it hides.

package almanac

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strings"

	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/lang"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/services/lsp"
	"paradox-modding-tools/services/workspace"
)

// Detail is what the page shows about one node.
type Detail struct {
	// Node is the node, with its trigger and its firings.
	Node Node `json:"node"`

	// Language is the workspace's language, else the base language.
	Language string `json:"language"`

	// Script is the definition as written, and ScriptLine the line it
	// starts on, counted from one.
	Script     string `json:"script"`
	ScriptLine int    `json:"scriptLine"`

	// About are the plain facts of the node: its levels, where it is found,
	// what it costs. An event has none.
	About []Fact `json:"about"`

	// Gives is what the node's modifiers give. An event has none.
	Gives []Fact `json:"gives"`

	// Sections are the keys at the top of the definition that show a text,
	// and Options its option blocks. A good, a building and a technology
	// keep only their title and description.
	Sections []Section `json:"sections"`
	Options  []Section `json:"options"`

	FiredBy []Edge `json:"firedBy"`

	// Links are the links from and to the node, with who names it and what
	// its own script names. A good's are joined by building line.
	Links []Edge `json:"links"`

	// Modified is the modifiers that apply to the node, by where they apply:
	// on the node itself first, then through each group it is part of,
	// nearest first.
	Modified []ModifierGroup `json:"modified"`

	// Linked holds the node at the other end of each firing, link and
	// modifier's source, by id.
	Linked map[string]Node `json:"linked"`

	// Rules are the game rules the definition reads.
	Rules []Rule `json:"rules"`

	// Copy is the copy of its name the definition hides, nil for none.
	Copy *Node `json:"copy,omitempty"`
}

// Section is one key at the top of a definition that shows a text, or one of
// its options.
type Section struct {
	Key string `json:"key"`

	// Line counts from one.
	Line int `json:"line"`

	// When is a block's own limit, else its trigger, in words.
	When []Condition `json:"when,omitempty"`

	// Parts are the pieces of what the key shows, in the order the game
	// writes them.
	Parts []Part `json:"parts,omitempty"`
}

// Part is one piece of what a key shows: a text, or a block that picks one of
// the texts inside it.
type Part struct {
	// Rule is how the block picks one of its texts, in the game's words, and
	// Conjunction the word written between them. Both are "" for one text.
	Rule        string `json:"rule,omitempty"`
	Conjunction string `json:"conjunction,omitempty"`

	Texts []Version `json:"texts"`
}

// Version is one text a key can show, with the trigger that decides it.
type Version struct {
	// Key is the text's localization key.
	Key  string `json:"key"`
	Text string `json:"text"`

	// Segments are the pieces of the text, nested keys filled in.
	Segments []loc.Segment `json:"segments"`

	// Missing is set where the detail's language has no message for the key.
	Missing bool `json:"missing,omitempty"`

	// When is the text's trigger in words, nil for a text that always shows.
	When []Condition `json:"when,omitempty"`

	// Line counts from one.
	Line int `json:"line"`

	// Message is where the key's text is written. It is the zero Site for a
	// key with no message.
	Message lsp.Site `json:"message"`
}

// ModifierGroup is the modifiers that apply to a node through one owner of
// their keys: the node itself, or a group it is part of.
type ModifierGroup struct {
	// Title says where they apply, as "On Glassworks" or "Through Light
	// Industries".
	Title     string     `json:"title"`
	Modifiers []Modifier `json:"modifiers"`
}

// Modifier is one modifier that applies to a node, with what sets it.
type Modifier struct {
	// Name is the modifier in the game's words.
	Name string `json:"name"`

	// Least and Most are the lowest and the highest amount it is set to,
	// each in the tone its source gives it. They are the zero Fact for a
	// modifier that is only switched on.
	Least Fact `json:"least"`
	Most  Fact `json:"most"`

	// Sources are the definitions that set it, the strongest first, each
	// with what it sets it to.
	Sources []Edge `json:"sources"`
}

// Rule is one game rule a definition reads, with its settings.
type Rule struct {
	// ID is the rule's name.
	ID      string       `json:"id"`
	Options []RuleOption `json:"options"`
}

// RuleOption is one setting of a game rule.
type RuleOption struct {
	Key string `json:"key"`

	// Text and Description are the setting's localized name and description,
	// "" where it has none.
	Text        string `json:"text"`
	Description string `json:"description"`

	Default bool `json:"default,omitempty"`
}

// The relations of a detail's links that no link row reads: a definition
// whose script names the node, what an event's script names, and a definition
// that sets a modifier built on the node's name.
const (
	relationChecks   index.Relation = "checks"
	relationNames    index.Relation = "names"
	relationModifies index.Relation = "modifies"
)

// modifierOwners holds the databases on whose names each game builds
// modifier keys, as Vic3's building_rye_farm_throughput_add. No CK3
// building, EU5 building category or production method has one.
var modifierOwners = map[string][]string{
	game.Vic3: {"buildings", "building_groups", "goods", "pop_types"},
	game.CK3:  {"holdings", "districts", "trade/trade_good_types", "trade/trade_good_categories"},
	game.EU5:  {"building_types", "goods", "pop_types"},
}

// districtEnding ends the name CK3 gives a holding's district: the holding
// castle_holding has the district castle_holding_district.
const districtEnding = "_district"

// factRow is the plain facts one database's definitions write at their top.
type factRow struct {
	Game     string
	Database string

	// Costs are the keys of what a definition costs, and Facts its other
	// facts.
	Costs, Facts []string

	// Ranks are the keys of the location ranks a building may be built in, in
	// the game's order, as EU5's city = yes. Levels is the key of the most
	// levels it may have, as EU5's max_levels = 2.
	Ranks  []string
	Levels string
}

// factRows are the facts of each game's goods, buildings, eras and groups,
// from each database's own .info, .md or readme.
var factRows = []factRow{
	{Game: game.CK3, Database: "buildings", Costs: []string{"cost_gold", "cost_prestige", "construction_time"}},
	{Game: game.CK3, Database: "domiciles/buildings", Costs: []string{"construction_time"}},
	{Game: game.CK3, Database: "districts", Facts: []string{"can_be_replaced", "rebuild_cost", "governments", "provinces"}},
	{Game: game.CK3, Database: "trade/trade_good_types", Costs: []string{"base_price"}, Facts: []string{"origin", "is_basic"}},
	{Game: game.CK3, Database: "trade/trade_good_categories", Facts: []string{"milestone_interval", "trade_route_length_mult"}},
	{
		Game: game.Vic3, Database: "buildings", Costs: []string{"required_construction"},
		Facts: []string{"expandable", "city_type", "ownership_type", "buildable", "has_max_level"},
	},
	{Game: game.Vic3, Database: "goods", Costs: []string{"cost"}, Facts: []string{
		"prestige_factor", "traded_quantity", "convoy_cost_multiplier", "obsession_chance", "consumption_tax_cost",
		"local", "tradeable", "fixed_price",
	}},
	{Game: game.Vic3, Database: "technology/eras", Facts: []string{"technology_cost", "start_date", "end_date"}},
	{
		Game: game.EU5, Database: "building_types", Costs: []string{"build_time"},
		Facts:  []string{"is_foreign", "construction_demand", "custom_tags", "need_good_relation", "always_add_demands"},
		Ranks:  []string{"rural_settlement", "town", "city", "megalopolis"},
		Levels: "max_levels",
	},
	{Game: game.EU5, Database: "goods", Costs: []string{"default_market_price"}, Facts: []string{
		"demand_add", "transport_cost", "demand_multiply", "custom_tags", "food", "base_production",
	}},
}

// costLabels holds what the page calls each cost key. buildTimes are the cost
// keys the games write in days.
var (
	costLabels = map[string]string{
		"cost_gold": "Gold", "cost_prestige": "Prestige", "construction_time": "Build time",
		"required_construction": "Construction", "build_time": "Build time", "base_price": "Base price",
		"default_market_price": "Base price", "cost": "Base price",
	}
	buildTimes = []string{"construction_time", "build_time"}
)

// gatherings holds the key that says how a raw good is gathered, and its
// default: EU5 writes method = mining, and a good with no method is farmed.
var gatherings = map[string]struct{ Key, Default string }{game.EU5: {Key: "method", Default: "farming"}}

// foundPlaces holds what each game calls the places a good is found in, and
// the key that lists them, as CK3's counties = { c_onega_BJA … }.
var foundPlaces = map[string]struct{ Places, List string }{
	game.CK3:  {Places: "counties", List: "counties"},
	game.Vic3: {Places: "state regions"},
	game.EU5:  {Places: "locations"},
}

// The keys of a game rule and of the trigger that reads one. A setting's
// texts are setting_<key> and setting_<key>_desc.
const (
	ruleTrigger    = "has_game_rule"
	ruleCategories = "categories"
	ruleDefault    = "default"
	settingPrefix  = "setting_"
	settingEnding  = "_desc"
)

// BuildDetail returns the detail of a node. It returns an error if no
// workspace is open or the game keeps no definition of the node.
func (s *Service) BuildDetail(id string) (Detail, error) {
	ws, err := s.Workspace.Session()
	if err != nil {
		return Detail{}, err
	}

	mods := ws.Mods.Load()
	definition, err := findSubject(ws, mods, id)
	if err != nil {
		return Detail{}, err
	}

	detail := Detail{
		Node: makeNode(ws, mods, definition), Language: ws.Languages()[0], Linked: map[string]Node{},
		About: listAbout(ws, mods, definition), Gives: listGives(ws, mods, definition),
		Sections: []Section{}, Options: []Section{}, FiredBy: []Edge{}, Links: []Edge{}, Modified: []ModifierGroup{},
		Rules: []Rule{},
	}
	describeNode(ws, mods, &detail.Node, definition)
	detail.Node.Painting, detail.Node.Summary = findPainting(ws, mods, definition), describeHead(ws, mods, definition)
	if detail.Node.Type == lang.TypeBuilding {
		detail.Node.Line = buildLine(ws, mods, []index.Site{definition}, definition, Filter{}, nil)
	}

	if document, statement, ok := walkStatement(ws, mods, definition); ok {
		span := document.Tree.Statements[statement].Span
		detail.Script, detail.ScriptLine = document.Tree.Text(span), document.Tree.Lines.ToPosition(span.Start).Line+1
		detail.Sections, detail.Options = listSections(ws, mods, document, statement, detail.Node.Type)
		detail.Rules = listRules(ws, mods, document, statement)
	}

	isDescribed := slices.ContainsFunc(detail.Sections, func(section Section) bool { return section.Key == lang.DescriptionKey })
	if built, ok := describeBuilt(ws, mods, definition); ok && !isDescribed {
		detail.Sections = append(detail.Sections, built)
	}

	detail.addFirings(ws, mods, definition)
	detail.addLinks(ws, mods, definition)
	detail.addModifiers(ws, mods, definition)
	winner, _ := mods.FindKeptLocal(ws.Schema, mods.ToReference(definition), definition.File)
	if len(winner.Beaten) > 0 {
		hidden := winner.Beaten[len(winner.Beaten)-1]
		detail.Copy = &Node{
			ID: detail.Node.ID, Database: detail.Node.Database, Name: detail.Node.Name, Title: detail.Node.Title,
			Origin: mods.File(hidden).Origin, Site: lsp.MakeSite(ws, mods, hidden),
		}
	}

	return detail, nil
}

// describeHead returns the line under a detail's title, as "Building in
// Forestry District · High Medieval". The era is its own, else that of the
// technology that unlocks it.
func describeHead(ws *workspace.Session, mods *index.Index, definition index.Site) string {
	head := describeKind(ws, mods, mods.ToReference(definition).Database, false)
	head = strings.ToUpper(head[:1]) + head[1:]
	groups := listGroups(ws, mods, definition)
	if len(groups) > 0 {
		head += " in " + groups[0].Title
	}

	era := findEra(ws, mods, definition)
	unlocks := pickLinks(ws, mods, listLevels(ws, mods, definition)[0], index.RelationUnlock, false)
	if era == "" && len(unlocks) > 0 {
		era = findEra(ws, mods, unlocks[0].Source)
	}

	eras := listEras(ws, mods)
	position := slices.IndexFunc(eras, func(node Node) bool { return node.ID == era })
	if position >= 0 && (len(groups) == 0 || groups[0].Title != eras[position].Title) {
		head += " · " + eras[position].Title
	}

	return head
}

// addFirings adds what the node fires and what fires it, each through the
// scripted effects between. Two firings at one line are one.
func (d *Detail) addFirings(ws *workspace.Session, mods *index.Index, definition index.Site) {
	seen := map[index.Site]bool{}
	add := func(edges []Edge, fire index.Fire, other index.Site) []Edge {
		line := index.Site{File: fire.Use.File, Occurrence: mods.Occurrence(fire.Use).Line}
		if seen[line] {
			return edges
		}

		seen[line] = true
		node := makeNode(ws, mods, other)
		d.Linked[node.ID] = node
		edge := makeEdge(ws, mods, mods.ToReference(fire.Source).ToID(), mods.ToReference(fire.Target).ToID(), fire.Use)
		for _, effect := range fire.Via {
			edge.Via = append(edge.Via, mods.ToReference(effect).Name)
		}

		return append(edges, edge)
	}

	for _, written := range mods.ListActing(ws.Schema, mods.ToReference(definition), definition.File) {
		for _, fire := range mods.ListFires(ws.Schema, written, true) {
			d.Node.Fires = add(d.Node.Fires, fire, fire.Target)
		}
	}

	seen = map[index.Site]bool{}
	for _, fire := range mods.ListFiredBy(ws.Schema, definition, true) {
		d.FiredBy = add(d.FiredBy, fire, fire.Source)
	}
}

// addLinks adds the node's links with their amounts in words, then who names
// it. A good's links are joined by building line, the amount a range over the
// line.
func (d *Detail) addLinks(ws *workspace.Session, mods *index.Index, definition index.Site) {
	id := d.Node.ID
	isGood := d.Node.Type == lang.TypeGood || d.Node.Type == lang.TypeGoodCategory
	put := func(edge Edge, other index.Site) {
		node := makeNode(ws, mods, other)
		if node.Type == lang.TypeProductionMethodGroup {
			node.Summary = listHolders(ws, mods, other)
		}

		d.Linked[node.ID] = node
		position := slices.IndexFunc(d.Links, func(link Edge) bool {
			return link.From == edge.From && link.To == edge.To && link.Relation == edge.Relation && link.Title == edge.Title
		})
		if position < 0 {
			d.Links = append(d.Links, edge)
		}
	}

	if isGood {
		r := &reach{ws: ws, mods: mods, sites: map[string]index.Site{}, positions: map[string]int{}}
		producers, consumers := r.listTies(definition)
		for _, member := range slices.Concat(producers, consumers) {
			node := r.describeTie(member, 1)
			edge := Edge{From: node.ID, To: id, Relation: member.relation, Via: strings.Fields(member.via), Site: lsp.MakeSite(ws, mods, member.use)}
			if len(node.Facts) > 0 {
				edge.Amount = node.Facts[0].Text
			}

			put(edge, member.line)
		}
	}

	for _, link := range mods.ListLinks(ws.Schema, definition) {
		isTie := link.Target == definition && (slices.Contains(producerRelations, link.Relation) || link.Relation == index.RelationConsumes)
		if isGood && isTie {
			continue
		}

		edge := Edge{
			From: mods.ToReference(link.Source).ToID(), To: mods.ToReference(link.Target).ToID(), Relation: link.Relation,
			Share: link.Share, Site: lsp.MakeSite(ws, mods, link.Use),
		}
		if number, ok := readAmount(ws, mods, link); ok {
			edge.Amount = describeRange([]float64{number}, link.Share)
		}

		if link.Count > 0 {
			edge.Amount = describeNumber(float64(link.Count))
		}

		other := link.Target
		if link.Target == definition {
			other = link.Source
		}

		put(edge, other)
	}

	d.addMentions(ws, mods, definition, put)
}

// listHolders returns the titles of the buildings a production method group
// is part of, which tell apart Vic3's groups of one title: eleven are titled
// Train Automation, one for each plantation.
func listHolders(ws *workspace.Session, mods *index.Index, group index.Site) string {
	var titles []string
	for _, link := range pickLinks(ws, mods, group, index.RelationPart, true) {
		titles = append(titles, ws.LookupTitle(mods, link.Target))
	}

	return lang.JoinList(titles, "and")
}

// addMentions adds each definition whose script names the node, and for a
// definition that fires each good, building and technology it names. It
// leaves out texts, what fires the node, and every database the node has a
// link with already: a building's higher levels name its first level's goods.
func (d *Detail) addMentions(ws *workspace.Session, mods *index.Index, definition index.Site, put func(Edge, index.Site)) {
	reference := mods.ToReference(definition)
	drawn := lang.LookupDialect(ws.Game.ID).AlmanacTypes
	said := map[string]bool{lang.Localization: true}
	for _, fire := range d.FiredBy {
		said[fire.From] = true
		for _, effect := range fire.Via {
			said[effect] = true
		}
	}

	for _, link := range d.Links {
		for _, end := range []string{link.From, link.To} {
			database, _, _ := strings.Cut(end, ":")
			said[database] = true
		}
	}

	for _, use := range mods.ListUses(reference.Database, reference.Name) {
		holder, nested := mods.FindDefinition(use)
		if !nested || mods.Occurrence(use).Link != 0 || holder == definition {
			continue
		}

		named := mods.ToReference(holder)
		if !said[named.Database] && !said[named.ToID()] && !said[named.Name] {
			put(Edge{From: named.ToID(), To: d.Node.ID, Relation: relationChecks, Site: lsp.MakeSite(ws, mods, use)}, holder)
		}
	}

	if !slices.Contains(ws.Schema.FireDatabases, reference.Database) {
		return
	}

	for _, use := range mods.ListReferences(definition) {
		named := mods.ToReference(use)
		winner, kept := mods.FindKept(ws.Schema, named)
		if kept && slices.Contains(drawn, ws.Schema.LookupType(named.Database)) {
			put(Edge{From: d.Node.ID, To: named.ToID(), Relation: relationNames, Site: lsp.MakeSite(ws, mods, use)}, winner.Site)
		}
	}
}

// addModifiers adds the modifiers that apply to the node, each with the
// definitions that set it. In a group they stand by their keys with the names
// cut out, so like effects sit together. A modifier that is a link, as a
// production method's goods_input_grain_add, is left out, and a method takes
// none.
func (d *Detail) addModifiers(ws *workspace.Session, mods *index.Index, definition index.Site) {
	if d.Node.Type == lang.TypeProductionMethod || d.Node.Type == lang.TypeProductionMethodGroup {
		return
	}

	names := map[string]bool{}
	for _, database := range modifierOwners[ws.Game.ID] {
		for _, site := range mods.ListDefinitions(database) {
			names[mods.ToReference(site).Name] = true
		}
	}

	groups, owners := listOwners(ws, mods, definition, names)
	if len(groups) == 0 {
		return
	}

	modifiers := ws.Schema.ModifierDatabase()
	cuts := map[string]string{}
	for _, site := range mods.ListDefinitions(modifiers) {
		key := mods.ToReference(site).Name
		if _, ok := owners[findOwner(key, names)]; ok {
			cuts[key] = cutOwners(key, names)
		}
	}

	keys := slices.SortedFunc(maps.Keys(cuts), func(first, second string) int {
		return cmp.Or(strings.Compare(cuts[first], cuts[second]), strings.Compare(first, second))
	})
	for _, key := range keys {
		if modifier, ok := d.describeModifier(ws, mods, modifiers, key); ok {
			group := &groups[owners[findOwner(key, names)]]
			group.Modifiers = append(group.Modifiers, modifier)
		}
	}

	for _, group := range groups {
		if len(group.Modifiers) > 0 {
			d.Modified = append(d.Modified, group)
		}
	}
}

// listOwners returns the groups a node's modifiers stand under: on the node,
// where modifier keys are built on its name, then through each group it is
// part of, two steps up, nearest first. With them it returns the position of
// the group each name's keys stand under. A CK3 district brings the holding
// it is named after.
func listOwners(ws *workspace.Session, mods *index.Index, definition index.Site, names map[string]bool) ([]ModifierGroup, map[string]int) {
	var groups []ModifierGroup
	owners := map[string]int{}
	add := func(name, title string) {
		position := slices.IndexFunc(groups, func(group ModifierGroup) bool { return group.Title == title })
		if position < 0 {
			position, groups = len(groups), append(groups, ModifierGroup{Title: title})
		}

		owners[name] = position
	}

	if own := mods.ToReference(definition).Name; names[own] {
		add(own, "On "+cmp.Or(ws.LookupTitle(mods, definition), own))
	}

	holders := []index.Site{definition}
	for range 2 {
		var above []index.Site
		for _, holder := range holders {
			for _, link := range mods.ListLinks(ws.Schema, holder, index.RelationPart) {
				if link.Source != holder {
					continue
				}

				above = append(above, link.Target)
				name := mods.ToReference(link.Target).Name
				title := "Through " + cmp.Or(ws.LookupTitle(mods, link.Target), name)
				if _, known := owners[name]; names[name] && !known {
					add(name, title)
				}

				if holding, cut := strings.CutSuffix(name, districtEnding); cut && names[holding] {
					add(holding, title)
				}
			}
		}

		holders = above
	}

	return groups, owners
}

// cutOwners returns a modifier key without the names it is built on, as
// building_group_mortality_mult for
// building_group_bg_light_industry_laborers_mortality_mult.
func cutOwners(key string, names map[string]bool) string {
	for owner := findOwner(key, names); owner != ""; owner = findOwner(key, names) {
		key = strings.Trim(strings.Replace("_"+key+"_", "_"+owner+"_", "_", 1), "_")
	}

	return key
}

// describeModifier returns a modifier of a database with the definitions
// that set it, the strongest first, each once, and the lowest and highest
// amounts they set it to. It returns false for a modifier nothing sets.
func (d *Detail) describeModifier(ws *workspace.Session, mods *index.Index, database, key string) (Modifier, bool) {
	type source struct {
		edge   Edge
		number float64
	}

	var sources []source
	for _, use := range mods.ListUses(database, key) {
		holder, nested := mods.FindDefinition(use)
		if !nested || mods.Occurrence(use).Link != 0 {
			continue
		}

		edge, number := Edge{
			From: mods.ToReference(holder).ToID(), To: d.Node.ID, Relation: relationModifies,
			Site: lsp.MakeSite(ws, mods, use),
		}, 0.0
		if tree, statement, err := ws.FindStatement(mods, use); err == nil {
			if value, ok := resolveNumber(ws, mods, tree, tree.Statements[statement].Value); ok {
				number = value
				edge.Amount, edge.Tone = formatModifier(ws, mods, key, value)
			}
		}

		node := makeNode(ws, mods, holder)
		d.Linked[node.ID] = node
		sources = append(sources, source{edge: edge, number: number})
	}

	if len(sources) == 0 {
		return Modifier{}, false
	}

	slices.SortStableFunc(sources, func(first, second source) int {
		return cmp.Compare(math.Abs(second.number), math.Abs(first.number))
	})

	modifier := Modifier{Name: cmp.Or(ws.LookupModifierTitle(mods, key), key)}
	for _, setter := range sources {
		if !slices.ContainsFunc(modifier.Sources, func(edge Edge) bool { return edge.From == setter.edge.From }) {
			modifier.Sources = append(modifier.Sources, setter.edge)
		}
	}

	amounts := slices.DeleteFunc(sources, func(setter source) bool { return setter.edge.Amount == "" })
	if len(amounts) > 0 {
		compareNumbers := func(first, second source) int { return cmp.Compare(first.number, second.number) }
		least, most := slices.MinFunc(amounts, compareNumbers), slices.MaxFunc(amounts, compareNumbers)
		modifier.Least = Fact{Text: least.edge.Amount, Tone: least.edge.Tone}
		modifier.Most = Fact{Text: most.edge.Amount, Tone: most.edge.Tone}
	}

	return modifier, true
}

// findOwner returns the longest of the given names a modifier key holds as
// whole words, and of two as long the one it holds first, as bg_logging in
// building_group_bg_logging_machinists_mortality_mult. It returns "" if the
// key holds none.
func findOwner(key string, names map[string]bool) string {
	owner, place := "", 0
	for name := range names {
		position := strings.Index("_"+key+"_", "_"+name+"_")
		if position >= 0 && (len(name) > len(owner) || len(name) == len(owner) && position < place) {
			owner, place = name, position
		}
	}

	return owner
}

// listAbout returns the facts under a node's name: how many levels its line
// has, where it and each group above it is found, what it costs, and the
// plain facts its database writes. A building's costs are in its table.
func listAbout(ws *workspace.Session, mods *index.Index, definition index.Site) []Fact {
	about := []Fact{}
	sites := []index.Site{definition}
	for _, group := range listGroups(ws, mods, definition) {
		if site, err := findSubject(ws, mods, group.ID); err == nil {
			sites = append(sites, site)
		}
	}

	if levels := listLevels(ws, mods, definition); len(levels) > 1 {
		about = append(about, Fact{Label: "levels", Text: describeNumber(float64(len(levels)))})
	}

	for _, site := range sites {
		if found := describeFound(ws, mods, site); found != "" {
			about = append(about, Fact{Label: "found in", Text: strings.TrimPrefix(found, "Found in ")})
		}
	}

	if ws.Schema.LookupType(mods.ToReference(definition).Database) != lang.TypeBuilding {
		about = append(about, listCosts(ws, mods, definition)...)
	}

	return append(about, listFacts(ws, mods, definition)...)
}

// listCosts returns what a definition costs. A time in days is said in
// years, months or days.
func listCosts(ws *workspace.Session, mods *index.Index, definition index.Site) []Fact {
	row, tree, statement, ok := findFactRow(ws, mods, definition)
	if !ok {
		return nil
	}

	var costs []Fact
	for _, key := range row.Costs {
		child, written := tree.FindChild(statement, key)
		number, isNumber := resolveNumber(ws, mods, tree, tree.Statements[child].Value)
		if !written || !isNumber {
			continue
		}

		cost := Fact{Label: costLabels[key], Text: describeNumber(number)}
		if slices.Contains(buildTimes, key) {
			cost.Text = describeDays(number)
		}

		costs = append(costs, cost)
	}

	return costs
}

// listRanks returns the names of the location ranks a building may be built
// in, as "Town" for EU5's town = yes. A building that writes none says
// nothing, since EU5's readme gives no default.
func listRanks(ws *workspace.Session, mods *index.Index, definition index.Site) []string {
	row, tree, statement, ok := findFactRow(ws, mods, definition)
	if !ok {
		return nil
	}

	var ranks []string
	for _, key := range row.Ranks {
		child, written := tree.FindChild(statement, key)
		if !written || tree.Unquoted(tree.Statements[child].Value) != lang.Yes {
			continue
		}

		title, _, _ := ws.LookupText(mods, key)
		ranks = append(ranks, cmp.Or(ws.FlattenText(mods, title), toWords(key)))
	}

	return ranks
}

// describeLevels returns the most levels a building may have, as "up to 2
// levels". It returns "" where the game writes no number: EU5's
// guild_max_level grows with the location's development, population and rank.
func describeLevels(ws *workspace.Session, mods *index.Index, definition index.Site) string {
	row, tree, statement, ok := findFactRow(ws, mods, definition)
	if !ok || row.Levels == "" {
		return ""
	}

	child, written := tree.FindChild(statement, row.Levels)
	number, isNumber := resolveNumber(ws, mods, tree, tree.Statements[child].Value)
	switch {
	case !written || !isNumber:
		return ""
	case number == 1:
		return "1 level"
	}

	return "up to " + countOf(int(number), "level")
}

// listFacts returns the plain facts a definition writes at its top: each key
// in words with its value. A key whose value is a block is no fact. One set
// to yes or no is the statement as written, as is_basic = yes, with no text:
// its key in words reads as no sentence.
func listFacts(ws *workspace.Session, mods *index.Index, definition index.Site) []Fact {
	row, tree, statement, ok := findFactRow(ws, mods, definition)
	if !ok {
		return nil
	}

	var facts []Fact
	for _, key := range row.Facts {
		child, written := tree.FindChild(statement, key)
		if !written || tree.Statements[child].IsBlock() {
			continue
		}

		words := toWords(key)
		value := tree.Unquoted(tree.Statements[child].Value)
		fact := Fact{Label: strings.ToUpper(words[:1]) + words[1:], Text: value}
		number, isNumber := resolveNumber(ws, mods, tree, tree.Statements[child].Value)
		switch title, _, isText := ws.LookupText(mods, value); {
		case isNumber:
			fact.Text = describeNumber(number)
		case slices.Contains(lang.Bools, value):
			fact.Label, fact.Text = key+" = "+value, ""
		case isText:
			fact.Text = ws.FlattenText(mods, title)
		}

		facts = append(facts, fact)
	}

	return facts
}

// findFactRow returns the row of a definition's database with the
// definition's statement. It returns false for a database with no row and
// for a file that changed since the scan.
func findFactRow(ws *workspace.Session, mods *index.Index, definition index.Site) (factRow, *jomini.Tree, int32, bool) {
	database := mods.ToReference(definition).Database
	position := slices.IndexFunc(factRows, func(row factRow) bool {
		return row.Game == ws.Game.ID && row.Database == database
	})
	tree, statement, err := ws.FindStatement(mods, definition)
	if position < 0 || err != nil {
		return factRow{}, nil, 0, false
	}

	return factRows[position], tree, statement, true
}

// describeFound returns where a good is found and how it is gathered, as
// "Found in 2,523 locations · Logging". It returns "" for one found nowhere.
func describeFound(ws *workspace.Session, mods *index.Index, definition index.Site) string {
	places := foundPlaces[ws.Game.ID]
	count := 0
	for _, link := range pickLinks(ws, mods, definition, index.RelationResource, true) {
		count += link.Count
		tree, statement, err := ws.FindStatement(mods, link.Target)
		if list, ok := tree.FindChild(statement, places.List); err == nil && ok && link.Count == 0 {
			count += int(tree.Statements[list].Last - list - 1)
		}
	}

	if count == 0 {
		return ""
	}

	found := "Found in " + describeNumber(float64(count)) + " " + places.Places
	row := gatherings[ws.Game.ID]
	if tree, statement, err := ws.FindStatement(mods, definition); err == nil && row.Key != "" {
		method, _ := tree.FindChildValue(statement, row.Key)
		method = cmp.Or(method, row.Default)
		text, _, _ := ws.LookupText(mods, method)
		words := cmp.Or(ws.FlattenText(mods, text), toWords(method))
		found += " · " + strings.ToUpper(words[:1]) + words[1:]
	}

	return found
}

// listSections returns the texts a definition shows, each with its
// condition, and its option blocks apart. A good, a building and a
// technology keep only their title and description.
func listSections(ws *workspace.Session, mods *index.Index, document lang.Document, statement int32, nodeType lang.Type) (sections, options []Section) {
	tree := document.Tree
	sections, options = []Section{}, []Section{}
	for child := range tree.Children(statement) {
		current := tree.Statements[child]
		key := tree.Text(current.Key)
		section := Section{Key: key, Line: tree.Lines.ToPosition(current.Span.Start).Line + 1}
		isText := slices.ContainsFunc(document.Contexts[child].References, func(reference lang.Reference) bool {
			return reference.Database == lang.Localization
		})
		switch {
		case key == optionKey:
			section.When = describeLimit(ws, mods, document, child)
			if name, ok := tree.FindChild(child, optionName); ok {
				section.Parts = listParts(ws, mods, document, name)
			}

			options = append(options, section)

		case nodeType != "" && key != lang.TitleKey && key != lang.DescriptionKey:
		case isText || current.IsBlock() && (key == lang.DescriptionKey || key == lang.TitleKey || key == optionName):
			section.Parts = listParts(ws, mods, document, child)
			if len(section.Parts) > 0 {
				sections = append(sections, section)
			}
		}
	}

	return sections, options
}

// textPicks are the blocks of a description that pick one of the texts
// inside them, each with the word written between its texts, and
// triggeredText a description's text shown when its trigger holds.
var textPicks = map[string]string{"first_valid": "or else", "random_valid": "or"}

const triggeredText = "triggered_desc"

// listParts returns what one key shows, piece by piece in the order written:
// the text it names, each text of its block under the condition it shows
// under, and each block that picks one of its texts. A block may hold
// another, as CK3 writes an option's
//
//	name = { text = { first_valid = { ... } } }
func listParts(ws *workspace.Session, mods *index.Index, document lang.Document, statement int32) []Part {
	tree := document.Tree
	if !tree.Statements[statement].IsBlock() {
		version, ok := makeVersion(ws, mods, document, statement, nil)
		if !ok {
			return nil
		}

		return []Part{{Texts: []Version{version}}}
	}

	var parts []Part
	for child := range tree.Children(statement) {
		key := tree.Text(tree.Statements[child].Key)
		isOwn := key == lang.DescriptionKey || key == lang.LabelKey
		switch {
		case textPicks[key] != "":
			parts = append(parts, pickText(ws, mods, document, child, key))

		case tree.Statements[child].IsBlock() && (isOwn || key == triggeredText):
			when := describeLimit(ws, mods, document, child)
			for _, part := range listParts(ws, mods, document, child) {
				parts = append(parts, holdUnder(part, when))
			}

		case isOwn:
			version, ok := makeVersion(ws, mods, document, child, describeLimit(ws, mods, document, statement))
			if ok {
				parts = append(parts, Part{Texts: []Version{version}})
			}
		}
	}

	return parts
}

// pickText returns a block that picks one of its texts as one piece, with
// the game's words for how it picks and every text inside it.
func pickText(ws *workspace.Session, mods *index.Index, document lang.Document, block int32, key string) Part {
	part := Part{Conjunction: textPicks[key]}
	if keyword := document.Contexts[block].Keyword; keyword != nil {
		part.Rule = keyword.Blurb
	}

	for _, inner := range listParts(ws, mods, document, block) {
		part.Texts = append(part.Texts, inner.Texts...)
	}

	return part
}

// holdUnder returns a piece with each of its texts that has no condition of
// its own under the given one, the block's around it.
func holdUnder(part Part, when []Condition) Part {
	for position := range part.Texts {
		if part.Texts[position].When == nil {
			part.Texts[position].When = when
		}
	}

	return part
}

// makeVersion returns the text a statement's value names, under the given
// condition. It is marked missing where the language has no message for it.
// It returns false for a message that shows nothing, as EU5's empty_text.
func makeVersion(ws *workspace.Session, mods *index.Index, document lang.Document, statement int32, when []Condition) (Version, bool) {
	tree := document.Tree
	current := tree.Statements[statement]
	version, ok := lookupVersion(ws, mods, tree.Unquoted(current.Value))
	version.When, version.Line = when, tree.Lines.ToPosition(current.Span.Start).Line+1
	if !ok {
		version.Missing = current.ValueClass.IsIdentifier()
	}

	return version, !ok || len(version.Segments) > 0
}

// trimBreaks returns a text's segments without the line breaks and blank
// pieces at its start and end, which set it apart from the texts the game
// writes before and after it in one description.
func trimBreaks(segments []loc.Segment) []loc.Segment {
	isBlank := func(segment loc.Segment) bool {
		return segment.Markup == loc.MarkupBreak || segment.Markup == loc.MarkupText && strings.TrimSpace(segment.Text) == ""
	}
	for len(segments) > 0 && isBlank(segments[0]) {
		segments = segments[1:]
	}

	for len(segments) > 0 && isBlank(segments[len(segments)-1]) {
		segments = segments[:len(segments)-1]
	}

	return segments
}

// lookupVersion returns the text of a localization key with where it is
// written. It returns false, with the key alone, for a key with no message.
func lookupVersion(ws *workspace.Session, mods *index.Index, key string) (Version, bool) {
	version := Version{Key: key}
	text, winner, ok := ws.LookupText(mods, key)
	if !ok {
		return version, false
	}

	version.Text, version.Segments = ws.FlattenText(mods, text), trimBreaks(ws.ExpandText(mods, text))
	for position, segment := range version.Segments {
		version.Segments[position].Meaning = ws.ExplainCall(mods, segment.Call)
	}

	version.Message = lsp.MakeSite(ws, mods, winner.Site)
	version.Missing = mods.Language(winner.Site) != ws.Languages()[0]

	return version, true
}

// describeBuilt returns the description the game builds from a definition's
// name, or its first level's. It returns false where the game has no such
// text.
func describeBuilt(ws *workspace.Session, mods *index.Index, definition index.Site) (Section, bool) {
	for _, named := range []index.Site{definition, listLevels(ws, mods, definition)[0]} {
		key, ok := ws.FindBuiltKey(mods, mods.ToReference(named), lang.DescriptionKey)
		if !ok {
			continue
		}

		if version, found := lookupVersion(ws, mods, key); found {
			return Section{Key: lang.DescriptionKey, Parts: []Part{{Texts: []Version{version}}}}, true
		}
	}

	return Section{}, false
}

// listRules returns the game rules a definition reads, each once with its
// settings.
func listRules(ws *workspace.Session, mods *index.Index, document lang.Document, statement int32) []Rule {
	rules := []Rule{}
	tree := document.Tree
	for position := statement + 1; position < tree.Statements[statement].Last; position++ {
		if tree.Text(tree.Statements[position].Key) != ruleTrigger {
			continue
		}

		for _, reference := range document.Contexts[position].References {
			winner, kept := mods.FindKept(ws.Schema, reference)
			if !kept {
				continue
			}

			holder, nested := mods.FindDefinition(winner.Site)
			if !nested || slices.ContainsFunc(rules, func(rule Rule) bool { return rule.ID == mods.ToReference(holder).Name }) {
				continue
			}

			rules = append(rules, makeRule(ws, mods, holder))
		}
	}

	return rules
}

// makeRule returns a game rule with its settings and their texts.
func makeRule(ws *workspace.Session, mods *index.Index, definition index.Site) Rule {
	rule := Rule{ID: mods.ToReference(definition).Name, Options: []RuleOption{}}
	tree, statement, err := ws.FindStatement(mods, definition)
	if err != nil {
		return rule
	}

	chosen, _ := tree.FindChildValue(statement, ruleDefault)
	for child := range tree.Children(statement) {
		key := tree.Text(tree.Statements[child].Key)
		if !tree.Statements[child].IsBlock() || key == ruleCategories {
			continue
		}

		text, _, _ := ws.LookupText(mods, settingPrefix+key)
		description, _, _ := ws.LookupText(mods, settingPrefix+key+settingEnding)
		rule.Options = append(rule.Options, RuleOption{
			Key: key, Text: ws.FlattenText(mods, text), Description: ws.FlattenText(mods, description),
			Default: key == chosen || chosen == "" && len(rule.Options) == 0,
		})
	}

	return rule
}
