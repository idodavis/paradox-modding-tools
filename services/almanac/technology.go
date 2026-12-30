package almanac

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/services/workspace"
)

// SubjectTree summarizes one technology, innovation or advance tree for the open game.
type SubjectTree struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Painting string `json:"painting,omitempty"`
	Count    int    `json:"count"`
	First    string `json:"first"`
}

// Audience is one selectable audience filter row for EU5 age advances.
type Audience struct {
	ID    string `json:"id"`
	Group string `json:"group"`
	Title string `json:"title"`
	Count int    `json:"count"`
}

type audienceGroup struct {
	ID        string
	Title     string
	Databases []string
}

const (
	potentialKey       = "potential"
	scriptedTriggersDB = "scripted_triggers"
	looseHeading       = "For every country"
	inTreeOfKey        = "in_tree_of"
	maxTriggerDepth    = 3
)

var (
	rootedTrees = []string{game.EU5}
	joinedTrees = []string{game.CK3}

	eraYears  = map[string]string{game.CK3: "year"}
	eraTitles = map[string]string{game.Vic3: "Era %d"}

	audienceGroups = []audienceGroup{
		{ID: "countries", Title: "Countries", Databases: []string{"countries", "setup_countries"}},
		{ID: "cultures", Title: "Cultures", Databases: []string{"cultures", "culture_groups", "languages"}},
		{ID: "religions", Title: "Religions", Databases: []string{"religions", "religion_groups"}},
	}
	otherAudience = audienceGroup{ID: "other", Title: "Other conditions"}

	potentialParents = map[string]map[string]string{
		"countries":       {"culture_definition": "cultures", "religion_definition": "religions"},
		"setup_countries": {"culture_definition": "cultures", "religion_definition": "religions"},
		"cultures":        {"language": "languages", "culture_groups": "culture_groups"},
		"religions":       {"group": "religion_groups"},
	}

	advanceLimits = []struct {
		Key     string
		Words   map[string]string
		Heading string
	}{
		{
			Key: "for",
			Words: map[string]string{
				"adm": "Administrative specialization",
				"dip": "Diplomatic specialization",
				"mil": "Military specialization",
			},
		},
		{Key: "government", Heading: "For one government"},
		{Key: "country_type", Heading: "For one country type"},
	}
)

func listEras(ws *workspace.Workspace) []Node {
	var eras []Node
	for dbName, database := range ws.Schema.Databases {
		if database.Facts.Kind != lang.KindEra {
			continue
		}

		for position, winner := range ws.Index.ListKept(ws.Schema, dbName) {
			era := makeNode(ws, winner.Site)
			if tree, statement, err := ws.FindStatement(winner.Site); err == nil {
				era.Year, _ = tree.FindChildValue(statement, eraYears[ws.Game.ID])
			}

			if pattern := eraTitles[ws.Game.ID]; pattern != "" {
				era.Title = fmt.Sprintf(pattern, position+1)
			}

			era.Painting = ws.FindPainting(winner.Site)
			eras = append(eras, era)
		}
	}

	return eras
}

func findEra(ws *workspace.Workspace, subject index.Site) string {
	if eras := pickRelations(ws, subject, index.RelationEra, true); len(eras) > 0 {
		return ws.Index.ToReference(eras[0].Target).ToID()
	}

	return ""
}

func buildSubjectTree(ws *workspace.Workspace, subject index.Site, filter Filter) Canvas {
	database := ws.Index.ToReference(subject).Database
	isJoined := slices.Contains(joinedTrees, ws.Game.ID)
	isRooted := slices.Contains(rootedTrees, ws.Game.ID)
	flow := &canvasFlow{
		ws:        ws,
		filter:    filter,
		sites:     make(map[string]index.Site),
		positions: make(map[string]int),
		walked:    make(map[string]bool),
	}
	flow.canvas.Root = ws.Index.ToReference(subject).ToID()
	flow.canvas.Eras = listEras(ws)

	ownTree := findTreeGroup(ws, subject)
	drawn := listAudienceIDs(ws, filter.Potential)
	audiences := make(map[string]int)
	var subjectAudience string
	if isRooted {
		subjectAudience, _ = findAudience(ws, subject)
	}

	var members []Node
	for _, winner := range ws.Index.ListKept(ws.Schema, database) {
		var audience, limit string
		if isRooted {
			audience, limit = findAudience(ws, winner.Site)
		}

		group := findTreeGroup(ws, winner.Site)
		flow.countSubjectTree(group, winner.Site, audience == "")
		if group.ID != ownTree.ID && !isJoined {
			continue
		}

		node := flow.describeTreeNode(winner.Site, group.ID)
		if isRooted {
			node.Audience = audience
			node.Limit = limit
			node.Root = findTreeRoot(ws, winner.Site)
		}

		audiences[audience]++
		if audience == "" || audience == subjectAudience || slices.Contains(drawn, audience) {
			flow.put(node, winner.Site)
		}

		members = append(members, node)
	}

	flow.addRequired(members)
	flow.connectRequired()
	if isRooted {
		flow.placeLooseAdvances()
	}

	flow.canvas.Audiences = listAudiences(ws, audiences)
	flow.canvas.Requires = len(pickRelations(ws, subject, index.RelationRequires, true))
	flow.canvas.Leads = len(pickRelations(ws, subject, index.RelationRequires, false))
	flow.canvas.Total = len(members)
	if isJoined {
		flow.canvas.Unlocks = countUnlocks(ws, flow.canvas.Nodes)
	}

	flow.settleEras()

	return flow.canvas
}

func (f *canvasFlow) settleEras() {
	for position, era := range f.canvas.Eras {
		f.canvas.Eras[position].Count = len(slices.DeleteFunc(
			slices.Clone(f.canvas.Nodes),
			func(node Node) bool { return node.Era != era.ID },
		))
	}

	place := func(subjectTree SubjectTree) int {
		position := slices.IndexFunc(f.canvas.Eras, func(era Node) bool {
			return era.ID == subjectTree.ID
		})

		return cmp.Or(position+1, len(f.canvas.Eras)+1)
	}
	slices.SortStableFunc(f.canvas.SubjectTrees, func(first, second SubjectTree) int {
		return place(first) - place(second)
	})
}

func findTreeGroup(ws *workspace.Workspace, subject index.Site) Node {
	group, _, _ := findGroup(ws, subject)

	return group
}

func (f *canvasFlow) countSubjectTree(
	group Node, subject index.Site, isShared bool,
) {
	position := slices.IndexFunc(f.canvas.SubjectTrees, func(subjectTree SubjectTree) bool {
		return subjectTree.ID == group.ID
	})
	isFirst := position < 0
	if isFirst {
		position = len(f.canvas.SubjectTrees)
		f.canvas.SubjectTrees = append(f.canvas.SubjectTrees, SubjectTree{
			ID:    group.ID,
			Title: group.Title,
		})
	}

	subjectTree := &f.canvas.SubjectTrees[position]
	subjectTree.Count++
	if isFirst || (isShared && !f.walked[subjectTree.ID]) {
		subjectTree.First = f.ws.Index.ToReference(subject).ToID()
		f.walked[subjectTree.ID] = isShared
		subjectTree.Painting = cmp.Or(group.Painting, f.ws.FindPainting(subject))
	}
}

func (f *canvasFlow) describeTreeNode(subject index.Site, group string) Node {
	node := makeNode(f.ws, subject)
	node.Group, node.Era = group, findEra(f.ws, subject)

	var parts []string
	for _, given := range listGives(f.ws, subject) {
		parts = append(parts, strings.TrimSpace(given.Label+" "+given.Text))
	}

	counts := make(map[string]int)
	var order []string
	for _, rel := range pickRelations(f.ws, subject, index.RelationUnlock, true) {
		unlocked := makeNode(f.ws, rel.Target)
		node.Unlocks = append(node.Unlocks, unlocked)
		if counts[unlocked.Database]++; counts[unlocked.Database] == 1 {
			order = append(order, unlocked.Database)
		}
	}

	for position, database := range order {
		count := counts[database]
		noun := f.ws.Schema.DescribeDefinition(database, count > 1)
		order[position] = lang.DescribeCount(count) + " " + noun
	}

	if len(order) > 0 {
		parts = append(parts, "Unlocks "+strings.Join(order, ", "))
	}

	node.Summary = strings.Join(parts, " · ")

	return node
}

func findTreeRoot(ws *workspace.Workspace, subject index.Site) string {
	root := subject
	for seen := make(map[index.Site]bool); !seen[root]; {
		seen[root] = true
		root = findAbove(ws, root)
	}

	if root == subject {
		return ""
	}

	return ws.Index.ToReference(root).ToID()
}

func findAbove(ws *workspace.Workspace, subject index.Site) index.Site {
	if required := pickRelations(ws, subject, index.RelationRequires, true); len(required) > 0 {
		return required[0].Target
	}

	tree, statement, err := ws.FindStatement(subject)
	if err != nil {
		return subject
	}

	key, joins := tree.FindChildValue(statement, inTreeOfKey)
	if !joins {
		return subject
	}

	joined, err := findSubject(ws, ws.Index.ToReference(subject).Database+":"+key)
	if err != nil {
		return subject
	}

	return joined
}

func (f *canvasFlow) addRequired(members []Node) {
	for position := 0; position < len(f.canvas.Nodes); position++ {
		site := f.sites[f.canvas.Nodes[position].ID]
		for _, rel := range pickRelations(f.ws, site, index.RelationRequires, true) {
			id := f.ws.Index.ToReference(rel.Target).ToID()
			member := slices.IndexFunc(members, func(node Node) bool { return node.ID == id })
			if _, drawn := f.positions[id]; !drawn && member >= 0 {
				f.put(members[member], rel.Target)
			}
		}
	}
}

func (f *canvasFlow) connectRequired() {
	for _, node := range f.canvas.Nodes {
		for _, rel := range pickRelations(f.ws, f.sites[node.ID], index.RelationRequires, true) {
			required := f.ws.Index.ToReference(rel.Target).ToID()
			if _, drawn := f.positions[required]; drawn {
				f.canvas.Wires = append(f.canvas.Wires, Wire{
					From:     required,
					To:       node.ID,
					Relation: index.RelationRequires,
				})
			}
		}

		if position, drawn := f.positions[node.Root]; drawn {
			root := &f.canvas.Nodes[position]
			root.Count = max(root.Count, 1) + 1
		}
	}
}

func (f *canvasFlow) placeLooseAdvances() {
	rooted := make(map[string]bool)
	for _, wire := range f.canvas.Wires {
		rooted[wire.From], rooted[wire.To] = true, true
	}

	for _, node := range f.canvas.Nodes {
		if _, drawn := f.positions[node.Root]; drawn {
			rooted[node.ID], rooted[node.Root] = true, true
		}
	}

	counts := make(map[string]int)
	ranks := make(map[string]int)
	var headings []string
	for position := range f.canvas.Nodes {
		node := &f.canvas.Nodes[position]
		if rooted[node.ID] {
			continue
		}

		heading, rank := findLooseHeading(f.ws, f.sites[node.ID])
		if counts[heading]++; counts[heading] == 1 {
			headings = append(headings, heading)
			ranks[heading] = rank
		}

		node.Parent = blockPrefix + heading
	}

	slices.SortStableFunc(headings, func(first, second string) int {
		return ranks[first] - ranks[second]
	})
	for _, heading := range headings {
		f.put(Node{
			ID:    blockPrefix + heading,
			Role:  RoleBlock,
			Title: heading,
			Count: counts[heading],
		}, noSite)
	}
}

func findLooseHeading(ws *workspace.Workspace, advance index.Site) (string, int) {
	tree, statement, err := ws.FindStatement(advance)
	if err != nil {
		return looseHeading, len(advanceLimits)
	}

	for position, row := range advanceLimits {
		if value, written := tree.FindChildValue(statement, row.Key); written {
			return cmp.Or(row.Heading, row.Words[value], toWords(value)), position
		}
	}

	return looseHeading, len(advanceLimits)
}

func countUnlocks(ws *workspace.Workspace, nodes []Node) []Node {
	var unlocks []Node
	for _, node := range nodes {
		var counted []string
		for _, unlocked := range node.Unlocks {
			position := slices.IndexFunc(unlocks, func(node Node) bool {
				return node.ID == unlocked.Database
			})
			if position < 0 {
				words := ws.Schema.DescribeDefinition(unlocked.Database, true)
				position = len(unlocks)
				unlocks = append(unlocks, Node{
					ID:    unlocked.Database,
					Title: strings.ToUpper(words[:1]) + words[1:],
				})
			}

			if !slices.Contains(counted, unlocked.Database) {
				counted = append(counted, unlocked.Database)
				unlocks[position].Count++
			}
		}
	}

	return unlocks
}

func findAudience(ws *workspace.Workspace, advance index.Site) (audience, limit string) {
	document, statement, ok := walkStatement(ws, advance)
	if !ok {
		return "", ""
	}

	var limits []string
	for _, row := range advanceLimits {
		value, written := document.Tree.FindChildValue(statement, row.Key)
		if written {
			locText, _, _ := ws.LookupLocalization(value)
			limits = append(limits, cmp.Or(row.Words[value], ws.PlainText(locText), toWords(value)))
		}
	}

	potential, written := document.Tree.FindChild(statement, potentialKey)
	if !written {
		return "", strings.Join(limits, ", ")
	}

	named := listNamedReferences(ws, document, potential, 0)
	for _, group := range audienceGroups {
		for _, reference := range named {
			if slices.Contains(group.Databases, reference.Database) {
				return reference.ToID(), strings.Join(limits, ", ")
			}
		}
	}

	return otherAudience.ID, strings.Join(limits, ", ")
}

func listNamedReferences(
	ws *workspace.Workspace, document lang.Document, block int32, depth int,
) []lang.Reference {
	var named []lang.Reference
	tree := document.Tree
	for statement := block + 1; statement < tree.Statements[block].Last; statement++ {
		record := &document.Records[statement]
		isNegated := tree.Unquoted(tree.Statements[statement].Value) == lang.No
		for above := statement; above != block && !isNegated; above = tree.Statements[above].Parent {
			construct := document.Records[above].Construct
			isNegated = construct != nil && construct.Negates
		}

		for _, reference := range record.References {
			winner, kept := ws.Index.FindKept(ws.Schema, reference)
			switch {
			case isNegated || !kept:

			case reference.Database != scriptedTriggersDB:
				named = append(named, reference)

			case depth < maxTriggerDepth:
				if called, triggerStmt, ok := walkStatement(ws, winner.Site); ok {
					named = append(
						named, listNamedReferences(ws, called, triggerStmt, depth+1)...,
					)
				}
			}
		}
	}

	return named
}

func listAudienceIDs(ws *workspace.Workspace, picked string) []string {
	if picked == "" {
		return nil
	}

	ids := []string{picked}
	for position := 0; position < len(ids); position++ {
		definition, err := findSubject(ws, ids[position])
		if err != nil {
			continue
		}

		sites := []index.Site{definition}
		if named := lang.ParseID(ids[position]); named.Database == "countries" {
			if setupSite, setupErr := findSubject(ws, "setup_countries:"+named.Name); setupErr == nil {
				sites = append(sites, setupSite)
			}
		}

		for _, site := range sites {
			tree, statement, findErr := ws.FindStatement(site)
			if findErr != nil {
				continue
			}

			siteDB := ws.Index.ToReference(site).Database
			for fieldKey, targetDB := range potentialParents[siteDB] {
				for child := range tree.Children(statement) {
					if tree.Text(tree.Statements[child].Key) != fieldKey {
						continue
					}

					values := []string{tree.Unquoted(tree.Statements[child].Value)}
					for held := range tree.Children(child) {
						values = append(values, tree.Unquoted(tree.Statements[held].Value))
					}

					for _, value := range values {
						nextID := targetDB + ":" + value
						if value != "" && !slices.Contains(ids, nextID) {
							ids = append(ids, nextID)
						}
					}
				}
			}
		}
	}

	return ids
}

func listAudiences(ws *workspace.Workspace, counts map[string]int) []Audience {
	var rows []Audience
	allGroups := append(slices.Clone(audienceGroups), otherAudience)
	for _, group := range allGroups {
		var entries []Audience
		total := counts[group.ID]
		for id, count := range counts {
			if !slices.Contains(group.Databases, lang.ParseID(id).Database) {
				continue
			}

			definition, err := findSubject(ws, id)
			if err != nil {
				continue
			}

			total += count
			entries = append(entries, Audience{
				ID:    id,
				Group: group.ID,
				Title: ws.LookupTitle(definition),
				Count: count,
			})
		}

		if total == 0 {
			continue
		}

		slices.SortFunc(entries, func(first, second Audience) int {
			return strings.Compare(first.Title, second.Title)
		})
		rows = append(rows, Audience{
			ID:    group.ID,
			Group: group.ID,
			Title: group.Title,
			Count: total,
		})
		rows = append(rows, entries...)
	}

	return rows
}
