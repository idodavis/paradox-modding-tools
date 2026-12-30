package almanac

import (
	"cmp"
	"maps"
	"path"
	"slices"
	"strings"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/match"
	"paradox-modding-tools/services/workspace"
)

// BrowserTab describes one subject tab in the Almanac browser for the open game.
type BrowserTab struct {
	Kinds      []string `json:"kinds"`
	Label      string   `json:"label"`
	Canvas     string   `json:"canvas"`
	Picture    string   `json:"picture,omitempty"`
	Silhouette bool     `json:"silhouette,omitempty"`
}

// BrowserSection is one collapsible heading inside an Almanac browser tab, with subheadings and
// subject nodes.
type BrowserSection struct {
	Group    Node             `json:"group"`
	Sections []BrowserSection `json:"sections"`
	Key      string           `json:"key"`
	Subjects []Node           `json:"subjects"`
	Holds    bool             `json:"holds,omitempty"`
	Origins  []string         `json:"origins"`

	sites []index.Site
}

type headingReader func(ws *workspace.Workspace, definition index.Site) []Node

type browserTabSpec struct {
	Games    []string
	Kinds    []string
	Label    string
	Headings []headingReader
	Alone    string
	Loose    string
	Order    headingReader
}

type browserMark struct {
	Game     string
	Database string
	Key      string
	Value    string
	Lists    bool
}

type writtenGroup struct {
	Game      string
	Database  string
	Key       string
	Default   string
	Titles    map[string]string
	MarkKey   string
	MarkValue string
	Unmarked  string
}

const (
	searchShown = 500
	groupDepth  = 2

	aloneCategoryHeading = "In a category of their own"
	noCategoryHeading    = "In no category"
	buildingsTabLabel    = "Buildings"

	dbBuildings           = "buildings"
	dbGoods               = "goods"
	dbDistricts           = "districts"
	dbDomicileBuildings   = "domiciles_buildings"
	dbInnovations         = "innovations"
	dbTechnologies        = "technologies"
	dbTradeGoodCategories = "trade_good_categories"
	dbTradeGoodTypes      = "trade_good_types"
)

var browserTabs = []browserTabSpec{
	{
		Games:    []string{game.CK3},
		Kinds:    []string{lang.KindGood, lang.KindGoodCategory},
		Label:    "Trade Goods",
		Headings: []headingReader{readGroups},
		Alone:    aloneCategoryHeading,
		Loose:    "Wider categories",
	},
	{
		Games:    []string{game.Vic3, game.EU5},
		Kinds:    []string{lang.KindGood},
		Label:    "Goods",
		Headings: []headingReader{readGroups},
		Alone:    aloneCategoryHeading,
		Loose:    noCategoryHeading,
	},
	{
		Games:    []string{game.CK3},
		Kinds:    []string{lang.KindBuilding},
		Label:    buildingsTabLabel,
		Headings: []headingReader{readGroups},
		Alone:    "In a district of their own",
		Loose:    "In no district",
	},
	{
		Games:    []string{game.Vic3},
		Kinds:    []string{lang.KindBuilding},
		Label:    buildingsTabLabel,
		Headings: []headingReader{readGroups},
		Alone:    "In a building group of their own",
		Loose:    "In no building group",
	},
	{
		Games:    []string{game.EU5},
		Kinds:    []string{lang.KindBuilding},
		Label:    buildingsTabLabel,
		Headings: []headingReader{readGroups},
		Alone:    aloneCategoryHeading,
		Loose:    noCategoryHeading,
	},
	{
		Games:    []string{game.CK3},
		Kinds:    []string{lang.KindTechnology},
		Label:    "Innovations",
		Headings: []headingReader{readGroups},
		Alone:    "In a group of their own",
		Loose:    "In no group",
		Order:    readEra,
	},
	{
		Games:    []string{game.Vic3},
		Kinds:    []string{lang.KindTechnology},
		Label:    "Technologies",
		Headings: []headingReader{readGroups},
		Alone:    aloneCategoryHeading,
		Loose:    noCategoryHeading,
		Order:    readEra,
	},
	{
		Games:    []string{game.EU5},
		Kinds:    []string{lang.KindTechnology},
		Label:    "Advances",
		Headings: []headingReader{readGroups},
		Alone:    "In an age of their own",
		Loose:    "In no age",
	},
	{
		Kinds:    []string{lang.KindEvent},
		Label:    "Events",
		Headings: []headingReader{readFolder, readNamespace},
		Alone:    "In a folder of their own",
		Loose:    "In no folder",
	},
}

var browserKinds = []string{
	lang.KindGood,
	lang.KindGoodCategory,
	lang.KindBuilding,
	lang.KindTechnology,
	lang.KindEvent,
}

var groupKinds = map[string]string{
	lang.KindBuilding:         lang.KindBuildingGroup,
	lang.KindProductionMethod: lang.KindProductionMethodGroup,
	lang.KindBuildingGroup:    lang.KindBuildingGroup,
	lang.KindGood:             lang.KindGoodCategory,
}

var browserMarks = []browserMark{
	{Game: game.CK3, Database: dbTradeGoodCategories, Key: "need", Lists: true},
	{Game: game.CK3, Database: dbBuildings, Key: "is_graphical_background"},
	{Game: game.Vic3, Database: dbBuildings, Key: "building_group", Value: "bg_monuments_hidden"},
}

var writtenGroups = []writtenGroup{
	{
		Game:     game.Vic3,
		Database: dbGoods,
		Titles: map[string]string{
			"staple":     "STAPLE_FILTER_NAME",
			"industrial": "INDUSTRIAL_FILTER_NAME",
			"luxury":     "LUXURY_FILTER_NAME",
			"military":   "MILITARY_FILTER_NAME",
		},
	},
	{
		Game:     game.CK3,
		Database: dbDistricts,
		Key:      "type",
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
		Database:  dbInnovations,
		Key:       "group",
		MarkKey:   "flag",
		MarkValue: "global_regular",
		Unmarked:  "culture_group_regional",
	},
}

func listGroups(ws *workspace.Workspace, definition index.Site) []Node {
	var groups []Node
	for seen := make(map[index.Site]bool); !seen[definition]; {
		seen[definition] = true
		group, site, ok := findGroup(ws, definition)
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

func findGroup(ws *workspace.Workspace, definition index.Site) (Node, index.Site, bool) {
	reference := ws.Index.ToReference(definition)
	if group, ok := findWrittenGroup(ws, definition); ok {
		return group, noSite, true
	}

	nodeKind := ws.Schema.LookupKind(reference.Database)
	if groupKinds[nodeKind] == "" && nodeKind != lang.KindTechnology {
		return Node{}, noSite, false
	}

	var found []index.Site
	rels := ws.Index.ListRelations(ws.Schema, definition, index.RelationPart, index.RelationEra)
	for _, rel := range rels {
		targetKind := ws.Schema.LookupKind(ws.Index.ToReference(rel.Target).Database)
		isGroup := rel.Kind == index.RelationPart && targetKind == groupKinds[nodeKind] && targetKind != ""
		isEra := rel.Kind == index.RelationEra && nodeKind == lang.KindTechnology
		if rel.Source == definition && (isGroup || isEra) {
			found = append(found, rel.Target)
		}
	}

	if len(found) > 0 {
		listed := max(slices.IndexFunc(found, func(group index.Site) bool {
			return isListed(ws, group)
		}), 0)
		group := makeNode(ws, found[listed])
		group.Painting = ws.FindPainting(found[listed])

		return group, found[listed], true
	}

	if levels := listBuildingLevels(ws, definition); levels[0] != definition {
		return findGroup(ws, levels[0])
	}

	return Node{}, noSite, false
}

func isListed(ws *workspace.Workspace, definition index.Site) bool {
	database := ws.Index.ToReference(definition).Database
	position := slices.IndexFunc(browserMarks, func(row browserMark) bool {
		return row.Game == ws.Game.ID && row.Database == database
	})
	if position < 0 {
		return true
	}

	value := ""
	if tree, statement, err := ws.FindStatement(definition); err == nil {
		value, _ = tree.FindChildValue(statement, browserMarks[position].Key)
	}

	return (value == cmp.Or(browserMarks[position].Value, lang.Yes)) == browserMarks[position].Lists
}

// lookupWrittenGroup returns how a definition of database writes its group, or false when its group
// is a definition of its own.
func lookupWrittenGroup(ws *workspace.Workspace, database string) (writtenGroup, bool) {
	subgroup := ""
	if slices.Contains(browserKinds, ws.Schema.LookupKind(database)) {
		db := ws.Schema.Databases[database]
		if _, isRelation := db.Facts.Relations.Lookup(db.Facts.Subgroup); !isRelation {
			subgroup = db.Facts.Subgroup
		}
	}

	for _, row := range writtenGroups {
		if row.Game == ws.Game.ID && row.Database == database {
			row.Key = cmp.Or(row.Key, subgroup)

			return row, true
		}
	}

	return writtenGroup{Key: subgroup}, subgroup != ""
}

func findWrittenGroup(ws *workspace.Workspace, definition index.Site) (Node, bool) {
	reference := ws.Index.ToReference(definition)
	row, ok := lookupWrittenGroup(ws, reference.Database)
	tree, statement, err := ws.FindStatement(definition)
	if !ok || err != nil {
		return Node{}, false
	}

	value, _ := tree.FindChildValue(statement, row.Key)
	value = cmp.Or(value, row.Default)
	isMarked := row.MarkKey == ""
	for child := range tree.Children(statement) {
		written := tree.Statements[child]
		if tree.Text(written.Key) == row.MarkKey && tree.Unquoted(written.Value) == row.MarkValue {
			isMarked = true
		}
	}

	if !isMarked {
		value = row.Unmarked
	}

	if value == "" {
		return Node{}, false
	}

	locText, _, _ := ws.LookupLocalization(cmp.Or(row.Titles[value], value))
	title := cmp.Or(ws.PlainText(locText), toWords(value))
	group := makeHeading("group", reference.Database+"="+value, title)
	group.Database, group.Key = reference.Database, value

	return group, true
}

// ListBrowserTabs returns the Almanac browser tabs available for the open workspace's game.
func (s *Service) ListBrowserTabs() []BrowserTab {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return []BrowserTab{}
	}

	tabs := []BrowserTab{}
	for _, spec := range browserTabs {
		if len(spec.Games) > 0 && !slices.Contains(spec.Games, ws.Game.ID) {
			continue
		}

		sites := listBrowserSites(ws, spec.Kinds)
		if len(sites) == 0 {
			continue
		}

		tab := BrowserTab{
			Kinds:  spec.Kinds,
			Label:  spec.Label,
			Canvas: findCanvas(ws.Schema, ws.Index.ToReference(sites[0]).Database),
		}
		for _, site := range sites {
			if tab.Picture, tab.Silhouette = ws.FindPicture(site); tab.Picture != "" {
				break
			}
		}

		tabs = append(tabs, tab)
	}

	return tabs
}

func isProduced(ws *workspace.Workspace, definition index.Site) bool {
	rels := ws.Index.ListRelations(ws.Schema, definition, producerRelations...)

	return slices.ContainsFunc(rels, func(rel index.Relation) bool {
		return rel.Target == definition
	})
}

func listBrowserSites(ws *workspace.Workspace, kinds []string) []index.Site {
	drawn := append(slices.Clone(ws.Game.AlmanacKinds), lang.KindEvent)

	var sites []index.Site
	for _, dbName := range slices.Sorted(maps.Keys(ws.Schema.Databases)) {
		nodeKind := ws.Schema.LookupKind(dbName)
		if !slices.Contains(kinds, nodeKind) || !slices.Contains(drawn, nodeKind) {
			continue
		}

		for _, winner := range ws.Index.ListKept(ws.Schema, dbName) {
			isFirst := nodeKind != lang.KindBuilding ||
				len(pickRelations(ws, winner.Site, index.RelationLevel, false)) == 0
			if isFirst && (isListed(ws, winner.Site) || isProduced(ws, winner.Site)) {
				sites = append(sites, winner.Site)
			}
		}
	}

	return sites
}

// ListBrowser returns the heading hierarchy and visible subjects for the browser tab matching
// kinds.
func (s *Service) ListBrowser(
	kinds []string, search, subject string, open []string,
) []BrowserSection {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return []BrowserSection{}
	}

	spec := findTabSpec(ws, kinds)
	sites, paths := readHeadingPaths(ws, spec, orderSites(ws, spec, listBrowserSites(ws, kinds)))
	titles := make(map[string]int)
	for _, site := range sites {
		titles[ws.LookupTitle(site)]++
	}

	if search != "" {
		sites = rankSites(ws, sites, search, searchShown)
	}

	held := noSite
	if site, err := findSubject(ws, subject); err == nil {
		held = listBuildingLevels(ws, site)[0]
	}

	var root BrowserSection
	for _, site := range sites {
		placeSite(&root, paths[site], site, held)
	}

	otherTitle := "Other " + strings.ToLower(spec.Label)
	finishSection(ws, &root, spec.Alone, otherTitle, func(section *BrowserSection) {
		if search != "" || section.Holds || slices.Contains(open, section.Key) {
			section.Subjects = makeSubjects(ws, section.sites, titles)
		}
	})

	return root.Sections
}

func orderSites(
	ws *workspace.Workspace, spec browserTabSpec, sites []index.Site,
) []index.Site {
	if spec.Order == nil {
		return sites
	}

	headings := make(map[index.Site]Node)
	for _, site := range sites {
		if ordered := spec.Order(ws, site); len(ordered) > 0 {
			headings[site] = ordered[0]
		}
	}

	slices.SortStableFunc(sites, func(first, second index.Site) int {
		return compareHeadings(headings[first], headings[second])
	})

	return sites
}

func findTabSpec(ws *workspace.Workspace, kinds []string) browserTabSpec {
	for _, spec := range browserTabs {
		gameFits := len(spec.Games) == 0 || slices.Contains(spec.Games, ws.Game.ID)
		if slices.Equal(spec.Kinds, kinds) && gameFits {
			return spec
		}
	}

	return browserTabSpec{Kinds: kinds}
}

func readHeadingPaths(
	ws *workspace.Workspace, spec browserTabSpec, sites []index.Site,
) ([]index.Site, map[index.Site][]Node) {
	paths := make(map[index.Site][]Node, len(sites))
	isHeading := make(map[string]bool)
	for _, site := range sites {
		var headings []Node
		for _, read := range spec.Headings {
			headings = append(headings, read(ws, site)...)
		}

		paths[site] = headings
		for _, heading := range headings {
			isHeading[heading.ID] = true
		}
	}

	loose := makeHeading("group", spec.Loose, spec.Loose)
	var placed, unplaced []index.Site
	for _, site := range sites {
		switch {
		case isHeading[ws.Index.ToReference(site).ToID()]:

		case len(paths[site]) == 0:
			paths[site] = []Node{loose}
			unplaced = append(unplaced, site)

		default:
			placed = append(placed, site)
		}
	}

	listed := slices.Concat(placed, unplaced)
	counts := make(map[string]int)
	for _, site := range listed {
		key := ""
		for _, heading := range paths[site] {
			key += ">" + heading.ID
			counts[key]++
		}
	}

	for _, site := range listed {
		key := ""
		for depth, heading := range paths[site] {
			if key += ">" + heading.ID; counts[key] == 1 {
				paths[site] = paths[site][:depth]

				break
			}
		}
	}

	return listed, paths
}

func readGroups(ws *workspace.Workspace, definition index.Site) []Node {
	groups := listGroups(ws, definition)
	slices.Reverse(groups)

	return groups[:min(len(groups), groupDepth)]
}

func readEra(ws *workspace.Workspace, definition index.Site) []Node {
	era, eras := findEra(ws, definition), listEras(ws)
	position := slices.IndexFunc(eras, func(node Node) bool { return node.ID == era })
	if position < 0 {
		return nil
	}

	return eras[position : position+1]
}

func readFolder(ws *workspace.Workspace, definition index.Site) []Node {
	folder := path.Dir(ws.Index.File(definition).StageRelativePath())
	db := ws.Schema.Databases[ws.Index.ToReference(definition).Database]
	declared := lang.DatabaseFolder(db)
	_, below, _ := strings.Cut(folder+"/", declared+"/")
	if below == "" || declared == "" {
		return []Node{makeHeading("folder", folder, path.Base(folder))}
	}

	var headings []Node
	for part := range strings.SplitSeq(strings.TrimSuffix(below, "/"), "/") {
		declared += "/" + part
		headings = append(headings, makeHeading("folder", declared, part))
	}

	return headings
}

func readNamespace(ws *workspace.Workspace, definition index.Site) []Node {
	namespace, _, _ := strings.Cut(ws.Index.ToReference(definition).Name, ".")
	folder := path.Dir(ws.Index.File(definition).StageRelativePath())

	return []Node{makeHeading("namespace", folder+"/"+namespace, namespace)}
}

func makeHeading(what, key, title string) Node {
	return Node{ID: what + ":" + key, Title: title, What: what}
}

func placeSite(
	section *BrowserSection, headings []Node, definition, held index.Site,
) {
	section.Holds = section.Holds || definition == held
	if len(headings) == 0 {
		section.sites = append(section.sites, definition)

		return
	}

	position := slices.IndexFunc(section.Sections, func(other BrowserSection) bool {
		return other.Group.ID == headings[0].ID
	})
	if position < 0 {
		position = len(section.Sections)
		section.Sections = append(section.Sections, makeSection(section, headings[0]))
	}

	placeSite(&section.Sections[position], headings[1:], definition, held)
}

func makeSection(parent *BrowserSection, group Node) BrowserSection {
	return BrowserSection{Group: group, Key: parent.Key + ">" + group.ID}
}

func finishSection(
	ws *workspace.Workspace,
	section *BrowserSection,
	title, other string,
	fill func(*BrowserSection),
) (string, bool) {
	slices.SortStableFunc(section.Sections, func(first, second BrowserSection) int {
		return compareHeadings(first.Group, second.Group)
	})
	if len(section.sites) > 0 && (len(section.Sections) > 0 || section.Group.ID == "") {
		bucket := makeSection(section, makeHeading("other", section.Group.ID, title))
		bucket.sites = section.sites
		innerHolds := slices.ContainsFunc(section.Sections, func(inner BrowserSection) bool {
			return inner.Holds
		})
		bucket.Holds = section.Holds && !innerHolds
		section.Sections = append(section.Sections, bucket)
		section.sites = nil
	}

	picture, silhouette := "", false
	for position := range section.Sections {
		found, tinted := finishSection(ws, &section.Sections[position], other, other, fill)
		if picture == "" {
			picture, silhouette = found, tinted
		}
	}

	for _, site := range section.sites {
		if picture != "" {
			break
		}

		picture, silhouette = ws.FindPicture(site)
	}

	describeSection(ws, section)
	if section.Group.Picture == "" && section.Group.Painting == "" {
		section.Group.Picture, section.Group.Silhouette = picture, silhouette
	}

	fill(section)

	return picture, silhouette
}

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

func describeSection(ws *workspace.Workspace, section *BrowserSection) {
	origins := make(map[string]bool)
	section.Group.Count = len(section.sites)
	for _, site := range section.sites {
		winner, _ := ws.Index.FindKeptLocal(ws.Schema, ws.Index.ToReference(site), site.File)
		written := listNodeOrigins(ws.Index, winner, site)
		origins[written[len(written)-1]] = true
	}

	for _, inner := range section.Sections {
		section.Group.Count += inner.Group.Count
		for _, origin := range inner.Origins {
			origins[origin] = true
		}
	}

	section.Origins = []string{}
	for _, mod := range ws.Order {
		if origins[mod.ID] {
			section.Origins = append(section.Origins, mod.ID)
		}
	}
}

func makeSubjects(
	ws *workspace.Workspace, sites []index.Site, titles map[string]int,
) []Node {
	subjects := make([]Node, 0, len(sites))
	for _, site := range sites {
		subject := makeNode(ws, site)
		if titles[subject.Title] > 1 && subject.Title != "" {
			subject.Summary = subject.Key
		}

		subjects = append(subjects, subject)
	}

	return subjects
}

func rankSites(
	ws *workspace.Workspace, sites []index.Site, search string, limit int,
) []index.Site {
	titles := make(map[index.Site]string, len(sites))
	keys := make(map[index.Site]string, len(sites))
	for _, site := range sites {
		keys[site] = ws.Index.ToReference(site).Name
		titles[site] = ws.LookupTitle(site)
	}

	var buf [2]string
	hits := match.List(
		match.ParseSearch(search),
		slices.Values(sites),
		func(site index.Site) []string {
			buf[0], buf[1] = cmp.Or(titles[site], keys[site]), keys[site]

			return buf[:]
		},
		func(first, second index.Site) int {
			return cmp.Or(
				strings.Compare(titles[first], titles[second]),
				strings.Compare(keys[first], keys[second]),
			)
		},
		limit,
	)

	ranked := make([]index.Site, len(hits))
	for position, hit := range hits {
		ranked[position] = hit.Choice
	}

	return ranked
}

// ListOwnSubjects returns every Almanac subject defined or modified by a mod in the open workspace.
func (s *Service) ListOwnSubjects() []Node {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return []Node{}
	}

	subjects := []Node{}
	for _, site := range listBrowserSites(ws, browserKinds) {
		winner, _ := ws.Index.FindKept(ws.Schema, ws.Index.ToReference(site))
		origins := listNodeOrigins(ws.Index, winner, site)
		if len(origins) > 1 || origins[0] != game.OriginVanilla {
			subjects = append(subjects, makeNode(ws, site))
		}
	}

	return subjects
}

// FindSubjects returns up to limit Almanac subjects whose key or localized title matches search.
func (s *Service) FindSubjects(search string, limit int) []Node {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return []Node{}
	}

	kinds := append(slices.Clone(browserKinds), lang.KindProductionMethod)
	sites := listBrowserSites(ws, kinds)
	for _, database := range slices.Concat(ws.Schema.FireDatabases, []string{ws.Schema.Effects}) {
		if ws.Schema.LookupKind(database) == lang.KindEvent {
			continue
		}

		for _, winner := range ws.Index.ListKept(ws.Schema, database) {
			sites = append(sites, winner.Site)
		}
	}

	ranked := rankSites(ws, sites, search, limit)
	subjects := make([]Node, len(ranked))
	for position, site := range ranked {
		subjects[position] = makeNode(ws, site)
	}

	return subjects
}
