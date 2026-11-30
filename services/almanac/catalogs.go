// catalogs.go lists what the browser offers: each game's tabs, a tab's rows
// under the headings its levels read, what the mods define, and what an agent
// finds by name. It also finds the group a definition is listed under.

package almanac

import (
	"cmp"
	"maps"
	"path"
	"slices"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/lang"
	"paradox-modding-tools/services/workspace"
)

// Catalog is one tab of the browser: the definitions of some types that the
// page lists together.
type Catalog struct {
	// Types are the types of its definitions, and Label the game's word for
	// them. Canvas is what they are drawn as, as a subject's Canvas says, so a
	// subject shows its tab.
	Types  []lang.Type `json:"types"`
	Label  string      `json:"label"`
	Canvas string      `json:"canvas"`

	// Picture is the picture of its first row that has one, "" for none.
	// Silhouette is set where the game tints it.
	Picture    string `json:"picture,omitempty"`
	Silhouette bool   `json:"silhouette,omitempty"`
}

// CatalogSection is a heading of a tab with the headings and rows under it.
// Its group's Count is how many rows stand under it.
type CatalogSection struct {
	Group    Node             `json:"group"`
	Sections []CatalogSection `json:"sections"`

	// Key is the ids of the headings down to this one. One heading, as an
	// era, can stand under several others, so a heading is opened by its key.
	Key string `json:"key"`

	// Rows are its own rows, nil where it is neither open nor the subject's.
	// Holds is set where the subject's row stands under it.
	Rows  []Node `json:"rows"`
	Holds bool   `json:"holds,omitempty"`

	// Origins are the mods whose rows stand under it, in load order, none
	// where every row is the game's own.
	Origins []string `json:"origins"`

	// sites are the definitions of its own rows.
	sites []index.Site
}

// headingReader reads a definition's headings, widest first, none where it
// has none.
type headingReader func(ws *workspace.Session, mods *index.Index, definition index.Site) []Node

// tab is one tab of a game's browser. Levels read a row's headings. Alone
// titles the rows whose heading holds them alone, and Loose the rows no level
// places.
type tab struct {
	Games        []string
	Types        []lang.Type
	Label        string
	Levels       []headingReader
	Alone, Loose string

	// Order reads what the rows run by before the game's order, as a
	// technology's era. It is nil for the game's order alone.
	Order headingReader
}

// tabs are each game's tabs, in the order the browser offers them. A game
// that defines none of a tab's types has no such tab.
var tabs = []tab{
	{
		Games: []string{game.CK3}, Types: []lang.Type{lang.TypeGood, lang.TypeGoodCategory}, Label: "Trade Goods",
		Levels: []headingReader{readGroups}, Alone: "In a category of their own", Loose: "Wider categories",
	},
	{
		Games: []string{game.Vic3, game.EU5}, Types: []lang.Type{lang.TypeGood}, Label: "Goods",
		Levels: []headingReader{readGroups}, Alone: "In a category of their own", Loose: "In no category",
	},
	{
		Games: []string{game.CK3}, Types: []lang.Type{lang.TypeBuilding}, Label: "Buildings",
		Levels: []headingReader{readGroups}, Alone: "In a district of their own", Loose: "In no district",
	},
	{
		Games: []string{game.Vic3}, Types: []lang.Type{lang.TypeBuilding}, Label: "Buildings",
		Levels: []headingReader{readGroups}, Alone: "In a building group of their own", Loose: "In no building group",
	},
	{
		Games: []string{game.EU5}, Types: []lang.Type{lang.TypeBuilding}, Label: "Buildings",
		Levels: []headingReader{readGroups}, Alone: "In a category of their own", Loose: "In no category",
	},
	{
		Games: []string{game.CK3}, Types: []lang.Type{lang.TypeTechnology}, Label: "Innovations",
		Levels: []headingReader{readGroups}, Alone: "In a group of their own", Loose: "In no group", Order: readEra,
	},
	{
		Games: []string{game.Vic3}, Types: []lang.Type{lang.TypeTechnology}, Label: "Technologies",
		Levels: []headingReader{readGroups}, Alone: "In a category of their own", Loose: "In no category",
		Order: readEra,
	},
	{
		Games: []string{game.EU5}, Types: []lang.Type{lang.TypeTechnology}, Label: "Advances",
		Levels: []headingReader{readGroups}, Alone: "In an age of their own", Loose: "In no age",
	},
	{
		Types: []lang.Type{lang.TypeEvent}, Label: "Events",
		Levels: []headingReader{readFolder, readNamespace}, Alone: "In a folder of their own", Loose: "In no folder",
	},
}

// catalogTypes are the types the tabs list, for what the mods define and
// what an agent finds by name.
var catalogTypes = []lang.Type{
	lang.TypeGood, lang.TypeGoodCategory, lang.TypeBuilding, lang.TypeTechnology, lang.TypeEvent,
}

// groupTypes holds the type of the group each type of definition is in.
var groupTypes = map[lang.Type]lang.Type{
	lang.TypeBuilding:         lang.TypeBuildingGroup,
	lang.TypeProductionMethod: lang.TypeProductionMethodGroup,
	lang.TypeBuildingGroup:    lang.TypeBuildingGroup,
	lang.TypeGood:             lang.TypeGoodCategory,
}

// mark is a statement, key = value, that decides which definitions of one
// game's database are listed: those that write it where Lists is set, else
// those that do not. A Value of "" stands for yes.
type mark struct {
	Game, Database, Key, Value string
	Lists                      bool
}

// marks are the statements that decide what is listed. A CK3 trade good is
// listed under the one category that writes need = yes
// (_trade_good_categories.info:14-17). A CK3 building that writes
// is_graphical_background = yes only draws a holding's walls
// (common/buildings/99_background_graphics_buildings.txt:1), and a Vic3
// building of bg_monuments_hidden only a wonder on the map, a group the
// outliner hides (common/building_groups/00_building_groups.txt:761-764).
var marks = []mark{
	{Game: game.CK3, Database: "trade/trade_good_categories", Key: "need", Lists: true},
	{Game: game.CK3, Database: "buildings", Key: "is_graphical_background"},
	{Game: game.Vic3, Database: "buildings", Key: "building_group", Value: "bg_monuments_hidden"},
}

// writtenGroup is where one game's database writes a definition's group as a
// plain value, which no definition has.
type writtenGroup struct {
	Game     string
	Database string

	// Key holds the value, as category = staple. Default is the value the
	// game takes where the key is left out, "" where it takes none.
	Key     string
	Default string

	// Titles holds the localization key of each value's name. It is nil
	// where the game names a value by the value itself.
	Titles map[string]string

	// MarkKey and MarkValue are a statement a definition must write to be
	// listed under its value. One that does not is listed under Unmarked.
	// They are "" where every definition is listed under its value.
	MarkKey   string
	MarkValue string
	Unmarked  string
}

// writtenGroups are the groups each game writes as a plain value.
var writtenGroups = []writtenGroup{
	// category = military (common/goods/00_goods.txt:12). The market's
	// filter has the names.
	{Game: game.Vic3, Database: "goods", Key: "category", Titles: map[string]string{
		"staple": "STAPLE_FILTER_NAME", "industrial": "INDUSTRIAL_FILTER_NAME",
		"luxury": "LUXURY_FILTER_NAME", "military": "MILITARY_FILTER_NAME",
	}},
	// category = produced (in_game/common/goods/02_produced_goods.txt:2),
	// named by a text of the same key.
	{Game: game.EU5, Database: "goods", Key: "category"},
	// type is the slot a district takes, regular where it is left out
	// (common/districts/_districts.info:27-31).
	{Game: game.CK3, Database: "districts", Key: "type", Default: "regular", Titles: map[string]string{
		"regular": "game_concept_standard_districts", "special": "game_concept_special_districts",
		"resource": "game_concept_resource_districts", "holding": "game_concept_holding_districts",
		"duchy_capital": "game_concept_duchy_districts", "great_district": "game_concept_great_districts",
		"trade_post": "game_concept_trade_post_districts", "entrepot": "game_concept_entrepot_districts",
	}},
	// Every domicile type is one of the domiciles
	// (dlc/ep3/dlc_ep3_game_concepts_l_english.yml:36).
	{Game: game.CK3, Database: "domiciles/types", Default: "domiciles", Titles: map[string]string{
		"domiciles": "game_concept_domiciles",
	}},
	// A technology's tree: CK3 writes group = culture_group_military, and
	// flag = global_regular on an innovation every culture can have. Vic3
	// writes category = production.
	{
		Game: game.CK3, Database: "culture/innovations", Key: "group",
		MarkKey: "flag", MarkValue: "global_regular", Unmarked: "culture_group_regional",
	},
	{Game: game.Vic3, Database: "technology/technologies", Key: "category"},
}

// listGroups returns the group a definition is listed under and each wider
// group above it, nearest first. A group that leads back ends the list.
func listGroups(ws *workspace.Session, mods *index.Index, definition index.Site) []Node {
	var groups []Node
	for seen := map[index.Site]bool{}; !seen[definition]; {
		seen[definition] = true
		group, site, ok := findGroup(ws, mods, definition)
		if !ok {
			break
		}

		groups = append(groups, group)
		if site == noSite {
			break
		}

		definition = site
	}

	return groups
}

// findGroup returns the group a definition is listed under, with the group's
// own definition, or noSite for a group written as a plain value. A
// technology in no group is listed under its era, and a later level under
// its first level's group. A definition of a type that groupTypes leaves out
// is in no group but one it writes as a value. It returns false for a
// definition in no group.
func findGroup(ws *workspace.Session, mods *index.Index, definition index.Site) (Node, index.Site, bool) {
	reference := mods.ToReference(definition)
	if group, ok := findWrittenGroup(ws, mods, definition); ok {
		return group, noSite, true
	}

	nodeType := ws.Schema.LookupType(reference.Database)
	if groupTypes[nodeType] == "" && nodeType != lang.TypeTechnology {
		return Node{}, noSite, false
	}

	var found []index.Site
	for _, link := range mods.ListLinks(ws.Schema, definition, index.RelationPart, index.RelationEra) {
		target := ws.Schema.LookupType(mods.ToReference(link.Target).Database)
		isGroup := link.Relation == index.RelationPart && target == groupTypes[nodeType] && target != ""
		isEra := link.Relation == index.RelationEra && nodeType == lang.TypeTechnology
		if link.Source == definition && (isGroup || isEra) {
			found = append(found, link.Target)
		}
	}

	if len(found) > 0 {
		listed := max(slices.IndexFunc(found, func(group index.Site) bool { return isListed(ws, mods, group) }), 0)
		group := makeNode(ws, mods, found[listed])
		group.Painting = ws.FindPainting(mods, found[listed])

		return group, found[listed], true
	}

	if levels := listLevels(ws, mods, definition); levels[0] != definition {
		return findGroup(ws, mods, levels[0])
	}

	return Node{}, noSite, false
}

// isListed reports whether the game lists a definition, as its database's
// mark says. A definition of a database with no mark is listed.
func isListed(ws *workspace.Session, mods *index.Index, definition index.Site) bool {
	database := mods.ToReference(definition).Database
	position := slices.IndexFunc(marks, func(row mark) bool { return row.Game == ws.Game.ID && row.Database == database })
	if position < 0 {
		return true
	}

	value := ""
	if tree, statement, err := ws.FindStatement(mods, definition); err == nil {
		value, _ = tree.FindChildValue(statement, marks[position].Key)
	}

	return (value == cmp.Or(marks[position].Value, lang.Yes)) == marks[position].Lists
}

// findWrittenGroup returns the group a definition writes as a plain value,
// named by the game's text for it. It returns false where it writes none and
// the game takes no default.
func findWrittenGroup(ws *workspace.Session, mods *index.Index, definition index.Site) (Node, bool) {
	reference := mods.ToReference(definition)
	position := slices.IndexFunc(writtenGroups, func(row writtenGroup) bool {
		return row.Game == ws.Game.ID && row.Database == reference.Database
	})
	if position < 0 {
		return Node{}, false
	}

	tree, statement, err := ws.FindStatement(mods, definition)
	if err != nil {
		return Node{}, false
	}

	row := writtenGroups[position]
	value, _ := tree.FindChildValue(statement, row.Key)
	value = cmp.Or(value, row.Default)
	isMarked := row.MarkKey == ""
	for child := range tree.Children(statement) {
		written := tree.Statements[child]
		isMarked = isMarked || tree.Text(written.Key) == row.MarkKey && tree.Unquoted(written.Value) == row.MarkValue
	}

	if !isMarked {
		value = row.Unmarked
	}

	if value == "" {
		return Node{}, false
	}

	text, _, _ := ws.LookupText(mods, cmp.Or(row.Titles[value], value))
	group := makeHeading("group", reference.Database+"="+value, cmp.Or(ws.FlattenText(mods, text), toWords(value)))
	group.Database, group.Name = reference.Database, value

	return group, true
}

// ListCatalogs returns the open game's tabs, in the order the browser offers
// them. It returns none if no workspace is open.
func (s *Service) ListCatalogs() []Catalog {
	ws, err := s.Workspace.Session()
	if err != nil {
		return []Catalog{}
	}

	mods := ws.Mods.Load()
	catalogs := []Catalog{}
	for _, row := range tabs {
		if !lang.LookupDialect(ws.Game.ID).Matches(row.Games) {
			continue
		}

		rows := listRows(ws, mods, row.Types)
		if len(rows) == 0 {
			continue
		}

		catalog := Catalog{Types: row.Types, Label: row.Label, Canvas: findCanvas(ws.Schema, mods.ToReference(rows[0]).Database)}
		for _, definition := range rows {
			if catalog.Picture, catalog.Silhouette = ws.FindPicture(mods, definition); catalog.Picture != "" {
				break
			}
		}

		catalogs = append(catalogs, catalog)
	}

	return catalogs
}

func isProduced(ws *workspace.Session, mods *index.Index, definition index.Site) bool {
	return slices.ContainsFunc(mods.ListLinks(ws.Schema, definition, producerRelations...), func(link index.Link) bool {
		return link.Target == definition
	})
}

// listRows returns the definitions of the given types that Almanac lists, in
// file order: those the game lists, as its marks say, or that a building
// produces. A building's line is listed once, by its first level.
func listRows(ws *workspace.Session, mods *index.Index, types []lang.Type) []index.Site {
	drawn := append(slices.Clone(lang.LookupDialect(ws.Game.ID).AlmanacTypes), lang.TypeEvent)

	var rows []index.Site
	for _, name := range slices.Sorted(maps.Keys(ws.Schema.Databases)) {
		nodeType := ws.Schema.LookupType(name)
		if !slices.Contains(types, nodeType) || !slices.Contains(drawn, nodeType) {
			continue
		}

		for _, winner := range mods.ListKept(ws.Schema, name) {
			isFirst := nodeType != lang.TypeBuilding || len(pickLinks(ws, mods, winner.Site, index.RelationLevel, false)) == 0
			if isFirst && (isListed(ws, mods, winner.Site) || isProduced(ws, mods, winner.Site)) {
				rows = append(rows, winner.Site)
			}
		}
	}

	return rows
}

// searchShown is how many rows an answer to a query lists at most.
const searchShown = 500

// ListCatalog returns a tab's headings, each with how many rows stand under
// it and the mods that write them. Rows are made for the headings whose keys
// open holds and for those the subject's row stands under. With a query every
// heading is open and holds only the best matches of the rows' names and
// titles. It returns none if no workspace is open.
func (s *Service) ListCatalog(types []lang.Type, query, subject string, open []string) []CatalogSection {
	ws, err := s.Workspace.Session()
	if err != nil {
		return []CatalogSection{}
	}

	mods := ws.Mods.Load()
	row := findTab(ws, types)
	rows, paths := readPaths(ws, mods, row, orderRows(ws, mods, row, listRows(ws, mods, types)))
	titles := map[string]int{}
	for _, definition := range rows {
		titles[ws.LookupTitle(mods, definition)]++
	}

	if query != "" {
		rows = rankRows(ws, mods, rows, query)
		rows = rows[:min(len(rows), searchShown)]
	}

	held := noSite
	if site, err := findSubject(ws, mods, subject); err == nil {
		held = listLevels(ws, mods, site)[0]
	}

	var root CatalogSection
	for _, definition := range rows {
		placeRow(&root, paths[definition], definition, held)
	}

	finishSection(ws, mods, &root, row.Alone, "Other "+strings.ToLower(row.Label), func(section *CatalogSection) {
		if query != "" || section.Holds || slices.Contains(open, section.Key) {
			section.Rows = makeRows(ws, mods, section.sites, titles)
		}
	})

	return root.Sections
}

// orderRows returns a tab's rows run by what its Order reads, the game's
// order within each. A row its Order reads nothing of comes last.
func orderRows(ws *workspace.Session, mods *index.Index, row tab, rows []index.Site) []index.Site {
	if row.Order == nil {
		return rows
	}

	headings := map[index.Site]Node{}
	for _, definition := range rows {
		if order := row.Order(ws, mods, definition); len(order) > 0 {
			headings[definition] = order[0]
		}
	}

	slices.SortStableFunc(rows, func(first, second index.Site) int {
		return compareHeadings(headings[first], headings[second])
	})

	return rows
}

// findTab returns the open game's tab of the given types, and the zero tab
// for none.
func findTab(ws *workspace.Session, types []lang.Type) tab {
	for _, row := range tabs {
		if slices.Equal(row.Types, types) && lang.LookupDialect(ws.Game.ID).Matches(row.Games) {
			return row
		}
	}

	return tab{Types: types}
}

// readPaths reads each row's headings through its tab's levels, the widest
// first, and puts a row the levels place nowhere
// under the tab's loose heading. A heading that holds a single row of the
// tab is left out, so the row stands under the heading above it. It returns
// the rows that are no heading of another, those the levels place first,
// with each row's headings.
func readPaths(ws *workspace.Session, mods *index.Index, row tab, rows []index.Site) ([]index.Site, map[index.Site][]Node) {
	paths, isHeading := map[index.Site][]Node{}, map[string]bool{}
	for _, definition := range rows {
		var headings []Node
		for _, level := range row.Levels {
			headings = append(headings, level(ws, mods, definition)...)
		}

		paths[definition] = headings
		for _, heading := range headings {
			isHeading[heading.ID] = true
		}
	}

	loose := makeHeading("group", row.Loose, row.Loose)
	var placed, unplaced []index.Site
	for _, definition := range rows {
		switch {
		case isHeading[mods.ToReference(definition).ToID()]:
		case len(paths[definition]) == 0:
			paths[definition] = []Node{loose}
			unplaced = append(unplaced, definition)
		default:
			placed = append(placed, definition)
		}
	}

	listed, counts := slices.Concat(placed, unplaced), map[string]int{}
	for _, definition := range listed {
		key := ""
		for _, heading := range paths[definition] {
			key += ">" + heading.ID
			counts[key]++
		}
	}

	for _, definition := range listed {
		key := ""
		for depth, heading := range paths[definition] {
			if key += ">" + heading.ID; counts[key] == 1 {
				paths[definition] = paths[definition][:depth]

				break
			}
		}
	}

	return listed, paths
}

// groupDepth is how many of a definition's groups the browser lists it under.
const groupDepth = 2

// readGroups reads the groups the game lists a definition under, the widest
// first, as deep as the browser lists them.
func readGroups(ws *workspace.Session, mods *index.Index, definition index.Site) []Node {
	groups := listGroups(ws, mods, definition)
	slices.Reverse(groups)

	return groups[:min(len(groups), groupDepth)]
}

// readEra reads a technology's era, as the game orders and names its eras.
func readEra(ws *workspace.Session, mods *index.Index, definition index.Site) []Node {
	era, eras := findEra(ws, mods, definition), listEras(ws, mods)
	position := slices.IndexFunc(eras, func(node Node) bool { return node.ID == era })
	if position < 0 {
		return nil
	}

	return eras[position : position+1]
}

// readFolder reads the folders of a definition's file below the folder its
// database is declared in, the widest first, each titled by its name: a CK3
// event in events/activities/feast_activity is under activities, then
// feast_activity. A file in the declared folder itself is under that folder.
func readFolder(ws *workspace.Session, mods *index.Index, definition index.Site) []Node {
	folder := path.Dir(mods.File(definition).Rel)
	declared := ws.Schema.Databases[mods.ToReference(definition).Database].Declaration.Folder
	_, below, _ := strings.Cut(folder+"/", declared+"/")
	if below == "" {
		return []Node{makeHeading("folder", folder, path.Base(folder))}
	}

	var headings []Node
	for name := range strings.SplitSeq(strings.TrimSuffix(below, "/"), "/") {
		declared += "/" + name
		headings = append(headings, makeHeading("folder", declared, name))
	}

	return headings
}

// readNamespace reads an event's namespace in its folder: the part of its
// name before the dot.
func readNamespace(_ *workspace.Session, mods *index.Index, definition index.Site) []Node {
	namespace, _, _ := strings.Cut(mods.ToReference(definition).Name, ".")

	return []Node{makeHeading("namespace", path.Dir(mods.File(definition).Rel)+"/"+namespace, namespace)}
}

// makeHeading returns a heading no definition has, as an event's folder.
func makeHeading(what, key, title string) Node {
	return Node{ID: what + ":" + key, Title: title, What: what}
}

// placeRow puts a row under its headings, the widest first, making each
// heading's section on its first row and marking those that hold the
// subject's row.
func placeRow(section *CatalogSection, headings []Node, definition, held index.Site) {
	section.Holds = section.Holds || definition == held
	if len(headings) == 0 {
		section.sites = append(section.sites, definition)

		return
	}

	position := slices.IndexFunc(section.Sections, func(other CatalogSection) bool { return other.Group.ID == headings[0].ID })
	if position < 0 {
		position = len(section.Sections)
		section.Sections = append(section.Sections, makeSection(section, headings[0]))
	}

	placeRow(&section.Sections[position], headings[1:], definition, held)
}

// makeSection returns the section of a heading under another, keyed by the
// ids of the headings down to it.
func makeSection(parent *CatalogSection, group Node) CatalogSection {
	return CatalogSection{Group: group, Key: parent.Key + ">" + group.ID}
}

// finishSection finishes a heading and those under it in one walk: it orders
// its headings as compareHeadings says and finishes each the same way. Its
// own rows beside headings, and at the top, where the page lists headings
// only, stand under one more, titled as given; the headings under it title
// theirs other. A heading with no picture or painting of its own shows the
// picture of its first row that has one. It is described and fill makes its
// rows. It returns that picture and whether the game tints it, "" for none.
func finishSection(
	ws *workspace.Session, mods *index.Index, section *CatalogSection, title, other string, fill func(*CatalogSection),
) (string, bool) {
	slices.SortStableFunc(section.Sections, func(first, second CatalogSection) int {
		return compareHeadings(first.Group, second.Group)
	})
	if len(section.sites) > 0 && (len(section.Sections) > 0 || section.Group.ID == "") {
		bucket := makeSection(section, makeHeading("other", section.Group.ID, title))
		bucket.sites = section.sites
		bucket.Holds = section.Holds && !slices.ContainsFunc(section.Sections, func(inner CatalogSection) bool { return inner.Holds })
		section.Sections, section.sites = append(section.Sections, bucket), nil
	}

	picture, silhouette := "", false
	for position := range section.Sections {
		found, tinted := finishSection(ws, mods, &section.Sections[position], other, other, fill)
		if picture == "" {
			picture, silhouette = found, tinted
		}
	}

	for _, definition := range section.sites {
		if picture != "" {
			break
		}

		picture, silhouette = ws.FindPicture(mods, definition)
	}

	describeSection(ws, mods, section)
	if section.Group.Picture == "" && section.Group.Painting == "" {
		section.Group.Picture, section.Group.Silhouette = picture, silhouette
	}

	fill(section)

	return picture, silhouette
}

// compareHeadings orders headings as the game defines them, and after them
// those no definition has, in the order they come.
func compareHeadings(first, second Node) int {
	one, other := first.Site.Place.Path, second.Site.Place.Path
	switch {
	case one == other:
		return cmp.Compare(first.Site.Line, second.Site.Line)
	case one == "" || other == "":
		return strings.Compare(other, one)
	}

	return strings.Compare(one, other)
}

// describeSection counts the rows under a heading and gathers the mods that
// write them, in load order.
func describeSection(ws *workspace.Session, mods *index.Index, section *CatalogSection) {
	origins := map[string]bool{}
	section.Group.Count = len(section.sites)
	for _, definition := range section.sites {
		winner, _ := mods.FindKeptLocal(ws.Schema, mods.ToReference(definition), definition.File)
		written := listOrigins(mods, winner, definition)
		origins[written[len(written)-1]] = true
	}

	for _, inner := range section.Sections {
		section.Group.Count += inner.Group.Count
		for _, origin := range inner.Origins {
			origins[origin] = true
		}
	}

	section.Origins = []string{}
	for _, mod := range *ws.Order.Load() {
		if origins[mod.ID] {
			section.Origins = append(section.Origins, mod.ID)
		}
	}
}

// makeRows makes the nodes of a heading's own rows. A row whose title another
// row of the tab shares shows its key.
func makeRows(ws *workspace.Session, mods *index.Index, sites []index.Site, titles map[string]int) []Node {
	rows := make([]Node, 0, len(sites))
	for _, definition := range sites {
		row := makeNode(ws, mods, definition)
		if titles[row.Title] > 1 && row.Title != "" {
			row.Summary = row.Name
		}

		rows = append(rows, row)
	}

	return rows
}

// letterRank is the rank files.ClassifyMatch gives a name that holds a
// query's letters in order but not the query itself.
const letterRank = 3

// rankRows returns the rows whose name or title matches a query, by the
// better of the two, the best match first. Where a row holds the query
// itself, rows that only hold its letters in order are left out: a prefix
// such as building_ gives most names the letters of a short query.
func rankRows(ws *workspace.Session, mods *index.Index, rows []index.Site, query string) []index.Site {
	type match struct {
		site        index.Site
		rank        int
		title, name string
	}

	query = strings.ToLower(query)
	var matches []match
	for _, definition := range rows {
		name := mods.ToReference(definition).Name
		title := ws.LookupTitle(mods, definition)
		rank := files.ClassifyMatch(strings.ToLower(name), query)
		if titleRank := files.ClassifyMatch(strings.ToLower(title), query); titleRank >= 0 && (rank < 0 || titleRank < rank) {
			rank = titleRank
		}

		if rank >= 0 {
			matches = append(matches, match{definition, rank, title, name})
		}
	}

	slices.SortStableFunc(matches, func(first, second match) int {
		return cmp.Or(cmp.Compare(first.rank, second.rank), strings.Compare(first.title, second.title),
			strings.Compare(first.name, second.name))
	})

	ranked := make([]index.Site, 0, len(matches))
	for _, found := range matches {
		if found.rank == letterRank && matches[0].rank < letterRank {
			break
		}

		ranked = append(ranked, found.site)
	}

	return ranked
}

// ListOwnSubjects returns the events and the definitions Almanac draws that a
// mod of the workspace defines. It returns none if no workspace is open.
func (s *Service) ListOwnSubjects() []Node {
	ws, err := s.Workspace.Session()
	if err != nil {
		return []Node{}
	}

	mods := ws.Mods.Load()
	subjects := []Node{}
	for _, definition := range listRows(ws, mods, catalogTypes) {
		winner, _ := mods.FindKept(ws.Schema, mods.ToReference(definition))
		origins := listOrigins(mods, winner, definition)
		if len(origins) > 1 || origins[0] != files.OriginVanilla {
			subjects = append(subjects, makeNode(ws, mods, definition))
		}
	}

	return subjects
}

// FindSubjects returns the definitions Almanac draws whose name or title
// holds a query, the best match first, up to a limit. It returns none if no
// workspace is open.
func (s *Service) FindSubjects(query string, limit int) []Node {
	ws, err := s.Workspace.Session()
	if err != nil {
		return []Node{}
	}

	mods := ws.Mods.Load()
	rows := listRows(ws, mods, append(slices.Clone(catalogTypes), lang.TypeProductionMethod))
	for _, database := range slices.Concat(ws.Schema.FireDatabases, []string{ws.Schema.Effects}) {
		if ws.Schema.LookupType(database) == lang.TypeEvent {
			continue
		}

		for _, winner := range mods.ListKept(ws.Schema, database) {
			rows = append(rows, winner.Site)
		}
	}

	subjects := []Node{}
	for _, definition := range rankRows(ws, mods, rows, query) {
		if len(subjects) < limit {
			subjects = append(subjects, makeNode(ws, mods, definition))
		}
	}

	return subjects
}
