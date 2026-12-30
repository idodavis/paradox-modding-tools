// Package almanac is the service of the Almanac page.
//
// It gives the frontend the default canvas filter ([Service.Defaults]), the node-and-wire canvas
// around a game definition ([Service.BuildCanvas]), the full detail of one definition
// ([Service.BuildDetail]), the browser tabs and hierarchical sections for the open game
// ([Service.ListBrowserTabs], [Service.ListBrowser]), the subjects modified or added by workspace
// mods ([Service.ListOwnSubjects]), and a ranked search across Almanac subjects
// ([Service.FindSubjects]).
//
// The service keeps no mutable state between calls and writes nothing to disk; every answer reads
// the open workspace snapshot. With no workspace open, [Service.BuildCanvas] and
// [Service.BuildDetail] return an error while list calls return empty slices.
package almanac

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/lang"
	"paradox-modding-tools/services/editor"
	"paradox-modding-tools/services/workspace"
)

// Service answers Almanac canvas, detail and browser queries over the open workspace.
type Service struct {
	Workspace *workspace.Service
}

// Node is one definition drawn on an Almanac canvas or listed in the browser, or a synthetic fold,
// group or loop marker standing for several definitions.
type Node struct {
	ID       string `json:"id"`
	Database string `json:"database"`
	Key      string `json:"key"`
	Kind     string `json:"kind,omitempty"`
	Canvas   string `json:"canvas,omitempty"`

	// What is the singular phrase for the definition's database, such as "scripted effect".
	What string `json:"what"`

	Family     string `json:"family,omitempty"`
	Title      string `json:"title"`
	Display    string `json:"display,omitempty"`
	Picture    string `json:"picture,omitempty"`
	Silhouette bool   `json:"silhouette,omitempty"`
	Painting   string `json:"painting,omitempty"`
	Group      string `json:"group,omitempty"`
	Era        string `json:"era,omitempty"`
	Year       string `json:"year,omitempty"`
	Summary    string `json:"summary,omitempty"`
	Facts      []Fact `json:"facts,omitempty"`

	Trigger   []Condition `json:"trigger,omitempty"`
	Comment   string      `json:"comment,omitempty"`
	Hardcoded bool        `json:"hardcoded,omitempty"`

	Origin     string      `json:"origin"`
	CopyOrigin string      `json:"copyOrigin,omitempty"`
	Site       editor.Site `json:"site"`

	Distance int    `json:"distance"`
	Parent   string `json:"parent"`
	Count    int    `json:"count"`
	Deep     bool   `json:"deep"`
	Looped   bool   `json:"looped,omitempty"`

	Fires    []Wire         `json:"fires,omitempty"`
	Members  []Node         `json:"members,omitempty"`
	Unlocks  []Node         `json:"unlocks,omitempty"`
	Root     string         `json:"root,omitempty"`
	Audience string         `json:"audience,omitempty"`
	Limit    string         `json:"limit,omitempty"`
	Building *BuildingTable `json:"building,omitempty"`
}

// Wire is one directed firing or relation drawn between two nodes on a canvas or in a detail.
type Wire struct {
	From       string             `json:"from"`
	To         string             `json:"to"`
	Delay      string             `json:"delay,omitempty"`
	Blocks     []FiringBlock      `json:"blocks,omitempty"`
	Effect     string             `json:"effect,omitempty"`
	Title      string             `json:"title,omitempty"`
	Via        []string           `json:"via,omitempty"`
	Relation   index.RelationKind `json:"relation,omitempty"`
	Amount     string             `json:"amount,omitempty"`
	Share      bool               `json:"share,omitempty"`
	Tone       Tone               `json:"tone,omitempty"`
	Conditions []Condition        `json:"conditions,omitempty"`
	Site       editor.Site        `json:"site"`
}

// Filter controls which databases, origins, depth, fan-out, era, audience and production methods a
// canvas draws.
type Filter struct {
	Databases     []string          `json:"databases" jsonschema:"the databases of the nodes an event's canvas draws, by the part of a node's id before its colon, such as events"`
	Origins       []string          `json:"origins" jsonschema:"the mods drawn, by id, and vanilla for the game's own files; none draws every origin"`
	Depth         int               `json:"depth" jsonschema:"how many steps from the subject an event's canvas draws"`
	Limit         int               `json:"limit" jsonschema:"the most nodes an event's canvas draws"`
	Fanout        int               `json:"fanout" jsonschema:"the firings of one node drawn before the rest fold; 0 folds none"`
	Expand        []string          `json:"expand" jsonschema:"the ids of the folds and groups opened, and of the nodes the depth stopped at that are opened"`
	Follow        bool              `json:"follow" jsonschema:"whether a scripted effect is walked into for the events it fires"`
	Labels        map[string]string `json:"labels,omitempty" jsonschema:"what each database's nodes are called, for the page"`
	Era           string            `json:"era,omitempty" jsonschema:"an era or age's id: only what is available by it, unlocked by a technology of it or an earlier one"`
	Potential     string            `json:"potential,omitempty" jsonschema:"EU5 only: which of an age's advances to draw beside those of every country: the id of one country, culture or religion; empty draws the subject's own"`
	Picked        []string          `json:"picked,omitempty" jsonschema:"ids of production methods: each one's group of a building runs it; a group none names runs its first"`
	BuildingLevel string            `json:"buildingLevel,omitempty" jsonschema:"the id of one level of a building's line: its goods and unlocks alone are drawn; empty draws the subject's own"`
}

// Column is the heading over nodes at one horizontal distance on a good or building canvas.
type Column struct {
	Distance int    `json:"distance"`
	Title    string `json:"title"`
	Summary  string `json:"summary,omitempty"`
}

// Canvas holds the nodes, wires and metadata drawn around a subject.
type Canvas struct {
	Root         string        `json:"root"`
	Nodes        []Node        `json:"nodes"`
	Wires        []Wire        `json:"wires"`
	Truncated    bool          `json:"truncated"`
	Total        int           `json:"total"`
	Columns      []Column      `json:"columns,omitempty"`
	Eras         []Node        `json:"eras,omitempty"`
	SubjectTrees []SubjectTree `json:"subjectTrees,omitempty"`
	Audiences    []Audience    `json:"audiences,omitempty"`
	Unlocks      []Node        `json:"unlocks,omitempty"`
	Requires     int           `json:"requires,omitempty"`
	Leads        int           `json:"leads,omitempty"`
}

const (
	displayWindow   = "window"
	displayHidden   = "hidden"
	displayMessage  = "message"
	displayOnAction = "on_action"
	displayDecision = "decision"
	displayEffect   = "effect"
	hiddenKey       = "hidden"
	conceptPrefix   = "concept_"

	defaultDepth  = 3
	defaultLimit  = 200
	defaultFanout = 6
)

var families = []struct {
	Family string
	Words  []string
}{
	{"event", []string{"event"}},
	{"on_action", []string{"on action", "message"}},
	{"effect", []string{"scripted effect"}},
	{"trigger", []string{"scripted trigger", "script value"}},
	{"decision", []string{
		"decision", "interaction", "diplomatic", "decree", "button",
		"generic action", "peace treaty", "mission", "expedition",
	}},
	{"text", []string{
		"localization", "animation", "graphic", "illustration", "flag definition",
		"map color", "country name", "portrait", "character template",
	}},
	{"place", []string{"region", "location", "district", "county", "state trait"}},
	{"economy", []string{
		"building", "goods", "good", "production method", "company",
		"pop need", "industry", "employment", "harvest",
	}},
	{"technology", []string{
		"technology", "advance", "innovation", "era", "age",
		"men at arms", "unit", "accolade",
	}},
	{"politics", []string{
		"law", "amendment", "government", "policy", "parliament", "political",
		"interest group", "power bloc", "privilege", "institution", "culture",
		"struggle", "contract", "religious", "god", "pop", "trait", "subject",
		"country", "language", "estate",
	}},
	{"story", []string{
		"journal", "objective", "story", "achievement", "disaster", "situation",
		"tutorial", "ai strategy", "modifier", "disease", "death",
	}},
}

// Defaults returns the initial canvas filter for the open workspace, or a zero Filter when none is
// open.
func (s *Service) Defaults() Filter {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return Filter{}
	}

	filter := Filter{
		Databases: slices.Concat(ws.Schema.FireDatabases, []string{ws.Schema.Effects}),
		Origins:   []string{files.OriginVanilla},
		Depth:     defaultDepth,
		Limit:     defaultLimit,
		Fanout:    defaultFanout,
		Follow:    true,
		Expand:    []string{},
		Labels:    make(map[string]string),
	}
	for _, mod := range ws.Order {
		filter.Origins = append(filter.Origins, mod.ID)
	}

	for _, database := range filter.Databases {
		filter.Labels[database] = describeDatabaseKind(ws, database, true)
	}

	return filter
}

// BuildCanvas builds the Almanac canvas around subject under filter.
func (s *Service) BuildCanvas(subject string, filter Filter) (Canvas, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return Canvas{}, err
	}

	definition, err := findSubject(ws, subject)
	if err != nil {
		return Canvas{}, err
	}

	database := ws.Index.ToReference(definition).Database
	builders := map[string]func(*workspace.Workspace, index.Site, Filter) Canvas{
		"event":    walkFirings,
		"good":     buildGood,
		"building": buildBuilding,
		"tree":     buildSubjectTree,
	}
	build, ok := builders[findCanvas(ws.Schema, database)]
	if !ok {
		noun := describeDatabaseKind(ws, database, false)

		return Canvas{}, fmt.Errorf("nothing is drawn for a %s such as %s", noun, subject)
	}

	return build(ws, definition, filter), nil
}

func findCanvas(schema *lang.Schema, database string) string {
	nodeKind := schema.LookupKind(database)
	switch {
	case slices.Contains(schema.FireDatabases, database) || database == schema.Effects:
		return "event"

	case nodeKind == lang.KindGood || nodeKind == lang.KindGoodCategory:
		return "good"

	case nodeKind == lang.KindBuilding || nodeKind == lang.KindProductionMethod:
		return "building"

	case nodeKind == lang.KindTechnology:
		return "tree"
	}

	return ""
}

func findSubject(ws *workspace.Workspace, id string) (index.Site, error) {
	database, key, _ := strings.Cut(id, ":")
	reference := lang.Reference{Database: database, Name: key}
	if winner, ok := ws.Index.FindKept(ws.Schema, reference); ok {
		return winner.Site, nil
	}

	caseless := ws.Index.ToCaseless(database, key)
	for _, local := range ws.Index.ListDefinitions(database) {
		if ws.Index.ToReference(local).Name != caseless {
			continue
		}

		if winner, ok := ws.Index.FindKeptLocal(ws.Schema, reference, local.File); ok {
			return winner.Site, nil
		}
	}

	return index.Site{}, fmt.Errorf("the game keeps no definition %q", id)
}

func findFamily(what string) string {
	padded := " " + what + " "
	for _, row := range families {
		matches := slices.ContainsFunc(row.Words, func(words string) bool {
			return strings.Contains(padded, " "+words+" ")
		})
		if matches {
			return row.Family
		}
	}

	return ""
}

func describeDatabaseKind(ws *workspace.Workspace, database string, plural bool) string {
	stem := strings.ReplaceAll(lang.DescribeDefinition(database, false), " ", "_")
	for _, concept := range []string{stem, strings.TrimSuffix(stem, "_type")} {
		for _, spelling := range []string{concept, conceptPrefix + concept} {
			reference := lang.Reference{Database: ws.Schema.Concepts, Name: spelling}
			textKey, hasText := ws.FindBuiltKey(reference, lang.TitleKey)
			if _, isConcept := ws.Index.FindKept(ws.Schema, reference); !isConcept || !hasText {
				continue
			}

			one := strings.ToLower(ws.FillText(textKey, nil))
			if !plural {
				return one
			}

			if many := ws.FillText(textKey+"s", nil); many != "" {
				return strings.ToLower(many)
			}

			return lang.DescribeDefinition(strings.ReplaceAll(one, " ", "_"), true)
		}
	}

	return lang.DescribeDefinition(database, plural)
}

func makeNode(ws *workspace.Workspace, definition index.Site) Node {
	reference := ws.Index.ToReference(definition)
	winner, _ := ws.Index.FindKeptLocal(ws.Schema, reference, definition.File)
	origins := listNodeOrigins(ws.Index, winner, definition)
	what := describeDatabaseKind(ws, reference.Database, false)
	node := Node{
		ID:       reference.ToID(),
		Database: reference.Database,
		Key:      reference.Name,
		Kind:     ws.Schema.LookupKind(reference.Database),
		What:     what,
		Family:   findFamily(what),
		Canvas:   findCanvas(ws.Schema, reference.Database),
		Title:    ws.LookupTitle(definition),
		Display:  findDisplay(ws.Schema, reference.Database),
		Origin:   origins[len(origins)-1],
		Site:     editor.ToSite(ws, ws.Index, definition),
	}
	node.Picture, node.Silhouette = ws.FindPicture(definition)
	if sym := ws.Schema.LookupSymbol(reference.Database, reference.Name); sym != nil {
		node.Hardcoded = sym.Hardcoded
	}

	if len(winner.Beaten) > 0 {
		node.CopyOrigin = ws.Index.File(winner.Beaten[len(winner.Beaten)-1]).Origin
	}

	return node
}

func findPainting(ws *workspace.Workspace, definition index.Site) string {
	group, _, _ := findGroup(ws, definition)

	return cmp.Or(ws.FindPainting(definition), group.Painting)
}

func describeNode(ws *workspace.Workspace, node *Node, definition index.Site) {
	tree, statement, err := ws.FindStatement(definition)
	if err != nil {
		node.Picture, node.Display = "", ""

		return
	}

	node.Comment = tree.FindComment(statement)
	hidden, _ := tree.FindChildValue(statement, hiddenKey)
	if hidden == lang.Yes && node.Display == displayWindow {
		node.Display = displayHidden
	}

	node.Trigger = describeTrigger(ws, definition)
}

func findDisplay(schema *lang.Schema, database string) string {
	nodeKind := schema.LookupKind(database)
	switch {
	case database == schema.Events:
		return displayWindow

	case database == schema.Messages:
		return displayMessage

	case database == schema.Effects:
		return displayEffect

	case nodeKind == lang.KindOnAction:
		return displayOnAction

	case nodeKind == lang.KindDecision:
		return displayDecision
	}

	return ""
}

func listNodeOrigins(
	modIndex *index.Index, winner index.Winner, definition index.Site,
) []string {
	var origins []string
	for _, written := range slices.Concat(winner.Merged, []index.Site{definition}) {
		if origin := modIndex.File(written).Origin; !slices.Contains(origins, origin) {
			origins = append(origins, origin)
		}
	}

	return origins
}

func isDrawn(ws *workspace.Workspace, filter Filter, definition index.Site) bool {
	if len(filter.Origins) == 0 {
		return true
	}

	winner, _ := ws.Index.FindKeptLocal(
		ws.Schema, ws.Index.ToReference(definition), definition.File,
	)

	return slices.ContainsFunc(listNodeOrigins(ws.Index, winner, definition), func(origin string) bool {
		return slices.Contains(filter.Origins, origin)
	})
}
