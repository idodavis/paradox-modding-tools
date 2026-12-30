package almanac

import (
	"cmp"
	"slices"
	"strings"

	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/services/workspace"
)

const (
	foldPrefix       = "more:"
	foldBackPrefix   = "more-in:"
	loopPrefix       = "loop:"
	backMarkerPrefix = "back:"
	groupInPrefix    = "in:"
	groupOutPrefix   = "out:"
	blockPrefix      = "block:"

	maxSide    = 12
	maxMembers = 8
)

type canvasFlow struct {
	ws        *workspace.Workspace
	filter    Filter
	canvas    Canvas
	sites     map[string]index.Site
	positions map[string]int
	wires     map[string]bool
	walked    map[string]bool
	cut       int
	isDated   bool
}

type firingStep struct {
	end       index.Site
	reference index.Site
	via       []string
}

type flowNumber struct {
	relation index.RelationKind
	isShare  bool
	number   float64
	group    index.Site
}

type buildingFlow struct {
	building  index.Site
	reference index.Site
	relation  index.RelationKind
	amounts   []flowNumber
	levels    []int
	count     int
	via       string
	consumes  []index.Relation
}

var (
	noSite = index.Site{File: -1, Occurrence: -1}

	producerRelations = []index.RelationKind{
		index.RelationProduces,
		index.RelationBoost,
		index.RelationGives,
	}
	relationWords = map[index.RelationKind]string{
		index.RelationProduces: "produces",
		index.RelationBoost:    "boosts",
		index.RelationGives:    "gives",
		index.RelationConsumes: "consumes",
	}
)

func startFlow(
	ws *workspace.Workspace, subject index.Site, filter Filter,
) *canvasFlow {
	flow := &canvasFlow{
		ws:        ws,
		filter:    filter,
		sites:     make(map[string]index.Site),
		positions: make(map[string]int),
		wires:     make(map[string]bool),
	}
	flow.canvas.Root = flow.add(subject, "", 0)

	return flow
}

func walkFirings(
	ws *workspace.Workspace, subject index.Site, filter Filter,
) Canvas {
	flow := startFlow(ws, subject, filter)
	for _, isForward := range []bool{true, false} {
		flow.walked = make(map[string]bool)
		frontier := []string{flow.canvas.Root}
		for depth := 1; len(frontier) > 0; depth++ {
			var next []string
			for _, id := range frontier {
				next = append(next, flow.expand(id, depth, isForward)...)
			}

			frontier = next
		}
	}

	flow.canvas.Total = len(flow.canvas.Nodes) + flow.cut

	return flow.canvas
}

func (f *canvasFlow) add(definition index.Site, parent string, distance int) string {
	node := makeNode(f.ws, definition)
	if _, drawn := f.positions[node.ID]; drawn {
		return node.ID
	}

	describeNode(f.ws, &node, definition)
	node.Parent, node.Distance = parent, distance
	f.put(node, definition)

	return node.ID
}

func (f *canvasFlow) put(node Node, definition index.Site) {
	f.sites[node.ID], f.positions[node.ID] = definition, len(f.canvas.Nodes)
	f.canvas.Nodes = append(f.canvas.Nodes, node)
}

func (f *canvasFlow) expand(id string, depth int, isForward bool) []string {
	if f.walked[id] {
		return nil
	}

	f.walked[id] = true
	node, definition := &f.canvas.Nodes[f.positions[id]], f.sites[id]
	steps := f.listFiringSteps(
		definition, isForward, noSite, nil, map[index.Site]bool{definition: true},
	)
	if depth > f.filter.Depth && !slices.Contains(f.filter.Expand, id) {
		node.Deep = node.Deep || len(steps) > 0

		return nil
	}

	isLooped := !isForward && (node.Distance > 0 || node.Looped)
	fold, room := f.makeFold(id, depth, isForward, isLooped, len(steps))

	var next, folded []string
	for _, nextStep := range steps {
		end := f.ws.Index.ToReference(nextStep.end).ToID()
		position, isAlreadyDrawn := f.positions[end]
		isFull := f.filter.Limit > 0 && len(f.canvas.Nodes) >= f.filter.Limit
		switch {
		case isForward && end != id && f.isAbove(end, id):
			f.addMarker(id, end, depth, nextStep)

		case isAlreadyDrawn && !isForward && end != id && f.canvas.Nodes[position].Distance >= 0:
			next = append(next, end)

		case isAlreadyDrawn:
			f.connect(id, end, isForward, nextStep)

		case slices.Contains(folded, end):

		case room == 0 || isFull:
			folded = append(folded, end)
			endDB := f.ws.Index.ToReference(nextStep.end).Database
			fold.What = foldWhat(fold.What, len(folded), f.ws.Schema.DescribeDefinition(endDB, true))
			if room > 0 {
				f.cut, f.canvas.Truncated = f.cut+1, true
			}

		default:
			room--
			next = append(next, f.add(nextStep.end, id, fold.Distance))
			f.canvas.Nodes[f.positions[end]].Looped = isLooped
			f.connect(id, end, isForward, nextStep)
		}
	}

	if fold.Count = len(folded); fold.Count > 0 && room == 0 {
		f.put(fold, noSite)
	}

	return next
}

func (f *canvasFlow) makeFold(
	id string, depth int, isForward, isLooped bool, count int,
) (Node, int) {
	fold := Node{ID: foldPrefix + id, Role: RoleFold, Parent: id, Distance: depth}
	switch {
	case isLooped:
		fold.ID, fold.Role, fold.Distance = loopPrefix+id, RoleLoop, -depth

	case !isForward:
		fold.ID, fold.Distance = foldBackPrefix+id, -depth
	}

	isOpen := slices.Contains(f.filter.Expand, fold.ID)
	switch {
	case isLooped && !isOpen:
		return fold, 0

	case f.filter.Fanout > 0 && !isOpen:
		return fold, f.filter.Fanout
	}

	return fold, count
}

func foldWhat(what string, count int, plural string) string {
	if count == 1 || what == plural {
		return plural
	}

	return ""
}

func (f *canvasFlow) isAbove(above, id string) bool {
	for current := id; current != ""; current = f.canvas.Nodes[f.positions[current]].Parent {
		if current == above {
			return true
		}
	}

	return false
}

func (f *canvasFlow) addMarker(id, end string, depth int, nextStep firingStep) {
	marker := f.canvas.Nodes[f.positions[end]]
	marker.ID, marker.Parent, marker.Distance = backMarkerPrefix+id+":"+end, id, depth
	marker.Role, marker.Deep, marker.Looped = RoleMarker, false, false
	if _, drawn := f.positions[marker.ID]; !drawn {
		f.put(marker, f.sites[end])
	}

	f.connect(id, marker.ID, true, nextStep)
}

func (f *canvasFlow) connect(id, end string, isForward bool, nextStep firingStep) {
	from, to := id, end
	if !isForward {
		from, to = end, id
	}

	wire := Wire{From: from, To: to}
	if nextStep.reference != noSite {
		wire = makeWire(f.ws, from, to, nextStep.reference)
	}

	wire.Via = nextStep.via
	key := strings.Join(append([]string{from, to, wire.Delay}, wire.Via...), "\x00")
	if !f.wires[key] {
		f.wires[key] = true
		f.canvas.Wires = append(f.canvas.Wires, wire)
	}
}

func (f *canvasFlow) listFiringSteps(
	definition index.Site,
	isForward bool,
	first index.Site,
	passed []string,
	seen map[index.Site]bool,
) []firingStep {
	var steps []firingStep
	for _, nextStep := range f.listDirectSteps(definition, isForward) {
		if first != noSite {
			nextStep.reference = first
		}

		nextStep.via = slices.Concat(passed, nextStep.via)
		database := f.ws.Index.ToReference(nextStep.end).Database
		isChoice := slices.Contains(f.ws.Schema.FireDatabases, database) ||
			database == f.ws.Schema.Effects
		isShown := (slices.Contains(f.filter.Databases, database) || !isChoice) &&
			isDrawn(f.ws, f.filter, nextStep.end)
		switch {
		case isShown:
			steps = append(steps, nextStep)

		case !seen[nextStep.end]:
			seen[nextStep.end] = true
			through := slices.Concat(nextStep.via, []string{f.ws.Index.ToReference(nextStep.end).Name})
			steps = append(steps, f.listFiringSteps(
				nextStep.end, isForward, nextStep.reference, through, seen,
			)...)
		}
	}

	return steps
}

func (f *canvasFlow) listDirectSteps(definition index.Site, isForward bool) []firingStep {
	schema := f.ws.Schema
	drawsEffects := slices.Contains(f.filter.Databases, schema.Effects)

	var fires []index.Fire
	var steps []firingStep
	if isForward {
		acting := f.ws.Index.ListActing(schema, f.ws.Index.ToReference(definition), definition.File)
		for _, written := range acting {
			fires = append(fires, f.ws.Index.ListFires(schema, written, f.filter.Follow)...)
		}
	} else {
		fires = f.ws.Index.ListFiredBy(schema, definition, f.filter.Follow)
		steps = f.listCallers(definition)
	}

	for _, fire := range fires {
		nextStep := firingStep{end: fire.Target, reference: fire.Reference}
		if !isForward {
			nextStep.end = fire.Source
		}

		switch {
		case len(fire.Via) == 0:

		case !drawsEffects:
			for _, effect := range fire.Via {
				nextStep.via = append(nextStep.via, f.ws.Index.ToReference(effect).Name)
			}

		case isForward:
			nextStep = firingStep{end: fire.Via[0], reference: f.findCall(definition, fire.Via[0])}

		default:
			nextStep.end = fire.Via[len(fire.Via)-1]
		}

		steps = append(steps, nextStep)
	}

	return steps
}

func (f *canvasFlow) listCallers(effect index.Site) []firingStep {
	reference := f.ws.Index.ToReference(effect)
	if reference.Database != f.ws.Schema.Effects {
		return nil
	}

	var steps []firingStep
	for _, refSite := range f.ws.Index.ListReferencesTo(f.ws.Schema, reference.Database, reference.Name) {
		if caller, nested := f.ws.Index.FindDefinition(refSite); nested && caller != effect {
			steps = append(steps, firingStep{end: caller, reference: refSite})
		}
	}

	return steps
}

func (f *canvasFlow) findCall(caller, effect index.Site) index.Site {
	key := f.ws.Index.ToReference(effect).Name
	for _, refSite := range f.ws.Index.ListReferences(caller) {
		reference := f.ws.Index.ToReference(refSite)
		if reference.Name == key &&
			(reference.Database == f.ws.Schema.Effects || reference.Database == lang.AnyCall) {
			return refSite
		}
	}

	return noSite
}

func buildGood(ws *workspace.Workspace, subject index.Site, filter Filter) Canvas {
	flow := startFlow(ws, subject, filter)
	flow.canvas.Nodes[0].Summary = describeFound(ws, subject)
	flow.canvas.Eras = listEras(ws)
	for _, rel := range pickRelations(ws, subject, index.RelationPart, false) {
		flow.canvas.Nodes[0].Members = append(
			flow.canvas.Nodes[0].Members, makeNode(ws, rel.Source),
		)
	}

	producers, consumers := flow.listBuildingFlows(subject)
	produced := Column{Title: "Produced by", Summary: "No building produces it"}
	consumed := Column{Title: "Consumed by", Summary: "Nothing consumes it"}
	if len(producers) > 0 {
		produced.Summary = lang.Plural(len(producers), "building", "buildings")
	}

	if len(consumers) > 0 {
		consumed.Summary = lang.DescribeCount(len(consumers)) + " buildings and needs"
	}

	flow.drawSide(producers, -1, produced)
	flow.drawSide(consumers, 1, consumed)
	flow.canvas.Total = len(flow.canvas.Nodes)
	if !flow.isDated {
		flow.canvas.Eras = nil
	}

	return flow.canvas
}

func (f *canvasFlow) listBuildingFlows(
	subject index.Site,
) (producers, consumers []buildingFlow) {
	targets, vias := []index.Site{subject}, []string{""}
	for _, rel := range f.ws.Index.ListRelations(f.ws.Schema, subject, index.RelationPart) {
		if rel.Source == subject {
			targets = append(targets, rel.Target)
			vias = append(vias, f.ws.LookupTitle(rel.Target))
		} else {
			targets = append(targets, rel.Source)
			vias = append(vias, "")
		}
	}

	relations := append(slices.Clone(producerRelations), index.RelationConsumes)
	for position, target := range targets {
		for _, rel := range f.ws.Index.ListRelations(f.ws.Schema, target, relations...) {
			side := &consumers
			if rel.Kind != index.RelationConsumes {
				side = &producers
			}

			if rel.Target != target {
				continue
			}

			for _, runner := range listRunners(f.ws, rel.Source) {
				f.addBuildingFlow(side, runner, rel, vias[position])
			}
		}
	}

	slices.SortStableFunc(producers, func(first, second buildingFlow) int {
		firstRank := slices.Index(producerRelations, first.relation)
		secondRank := slices.Index(producerRelations, second.relation)

		return cmp.Or(
			firstRank-secondRank,
			cmp.Compare(second.largest(), first.largest()),
		)
	})
	slices.SortStableFunc(consumers, func(first, second buildingFlow) int {
		return cmp.Compare(second.largest(), first.largest())
	})

	return producers, consumers
}

func (b buildingFlow) largest() float64 {
	largest := 0.0
	for _, written := range b.amounts {
		largest = max(largest, written.number)
	}

	return largest
}

func (b buildingFlow) listNumbers(kind index.RelationKind, isShare bool) []float64 {
	var numbers, given []float64
	lowered := make(map[index.Site]float64)
	for _, written := range b.amounts {
		switch {
		case written.relation != kind || written.isShare != isShare:

		case written.number < 0 && written.group != noSite:
			numbers = append(numbers, written.number)
			lowered[written.group] = min(lowered[written.group], written.number)

		default:
			numbers = append(numbers, written.number)
			given = append(given, written.number)
		}
	}

	if len(given) == 0 || len(lowered) == 0 {
		return numbers
	}

	least := slices.Min(given)
	for _, number := range lowered {
		least += number
	}

	return []float64{least, slices.Max(given)}
}

func (f *canvasFlow) addBuildingFlow(
	side *[]buildingFlow, levelSite index.Site, rel index.Relation, via string,
) {
	levels := listBuildingLevels(f.ws, levelSite)
	firstLevel := levels[0]
	eras := f.canvas.Eras
	f.isDated = f.isDated || (len(eras) > 0 && !isAvailable(f.ws, firstLevel, eras[0].ID, eras))
	if !isDrawn(f.ws, f.filter, firstLevel) ||
		!isAvailable(f.ws, firstLevel, f.filter.Era, f.canvas.Eras) {
		return
	}

	position := slices.IndexFunc(*side, func(member buildingFlow) bool {
		return member.building == firstLevel
	})
	if position < 0 {
		position = len(*side)
		*side = append(*side, buildingFlow{
			building:  firstLevel,
			reference: rel.Reference,
			relation:  rel.Kind,
			count:     len(levels),
			via:       via,
		})
	}

	member := &(*side)[position]
	if slices.Index(producerRelations, rel.Kind) < slices.Index(producerRelations, member.relation) {
		member.relation = rel.Kind
	}

	if place := slices.Index(levels, levelSite) + 1; !slices.Contains(member.levels, place) {
		member.levels = append(member.levels, place)
	}

	if number, ok := readAmount(f.ws, rel); ok {
		member.amounts = append(member.amounts, flowNumber{
			relation: rel.Kind,
			isShare:  rel.Share,
			number:   number,
			group:    findMethodGroup(f.ws, rel.Source),
		})
	}

	if rel.Kind != index.RelationConsumes {
		member.consumes = append(member.consumes, listConsumed(f.ws, rel)...)
	}
}

func listRunners(ws *workspace.Workspace, writer index.Site) []index.Site {
	if ws.Schema.LookupKind(ws.Index.ToReference(writer).Database) != lang.KindProductionMethod {
		return []index.Site{writer}
	}

	var buildings []index.Site
	for _, rel := range pickRelations(ws, writer, index.RelationPart, true) {
		if ws.Schema.LookupKind(ws.Index.ToReference(rel.Target).Database) == lang.KindBuilding {
			buildings = append(buildings, rel.Target)

			continue
		}

		for _, held := range pickRelations(ws, rel.Target, index.RelationPart, true) {
			buildings = append(buildings, held.Target)
		}
	}

	if len(buildings) == 0 {
		return []index.Site{writer}
	}

	return buildings
}

func findMethodGroup(ws *workspace.Workspace, writer index.Site) index.Site {
	if ws.Schema.LookupKind(ws.Index.ToReference(writer).Database) != lang.KindProductionMethod {
		return noSite
	}

	for _, rel := range pickRelations(ws, writer, index.RelationPart, true) {
		if ws.Schema.LookupKind(ws.Index.ToReference(rel.Target).Database) != lang.KindBuilding {
			return rel.Target
		}
	}

	return noSite
}

func listConsumed(ws *workspace.Workspace, produced index.Relation) []index.Relation {
	writer := produced.Source
	isMethod := ws.Schema.LookupKind(ws.Index.ToReference(writer).Database) ==
		lang.KindProductionMethod
	tree, statement, err := ws.FindStatement(produced.Reference)
	if err != nil || (!isMethod && produced.Kind != index.RelationGives) {
		return nil
	}

	need := statement
	writerStmt := ws.Index.Occurrence(writer).Statement
	for need != 0 && tree.Statements[need].Parent != writerStmt {
		need = tree.Statements[need].Parent
	}

	var consumed []index.Relation
	for _, rel := range pickRelations(ws, writer, index.RelationConsumes, true) {
		isOwn := rel.Reference.File == produced.Reference.File
		relStmt := ws.Index.Occurrence(rel.Reference).Statement
		if isOwn && (isMethod || tree.Statements[relStmt].Parent == need) {
			consumed = append(consumed, rel)
		}
	}

	return consumed
}

func isAvailable(
	ws *workspace.Workspace, firstLevel index.Site, era string, eras []Node,
) bool {
	limit := slices.IndexFunc(eras, func(node Node) bool { return node.ID == era })
	if limit < 0 {
		return true
	}

	isUnlocked := false
	for _, rel := range pickRelations(ws, firstLevel, index.RelationUnlock, false) {
		isUnlocked = true
		unlocked := findEra(ws, rel.Source)
		if slices.IndexFunc(eras, func(node Node) bool { return node.ID == unlocked }) <= limit {
			return true
		}
	}

	return !isUnlocked
}

func (f *canvasFlow) drawSide(
	entries []buildingFlow, direction int, column Column,
) {
	column.Distance = direction
	if len(entries) <= maxSide {
		for _, member := range entries {
			f.drawMember(f.describeBuildingFlow(member, direction), member, direction)
		}

		f.canvas.Columns = append(f.canvas.Columns, column)

		return
	}

	var groups []Node
	var single []buildingFlow
	for _, member := range entries {
		group := f.findWidest(member.building)
		place := slices.IndexFunc(groups, func(other Node) bool { return other.ID == group.ID })
		if place < 0 {
			place = len(groups)
			groups = append(groups, group)
			single = append(single, member)
		}

		node := f.describeBuildingFlow(member, direction)
		groups[place].Members = append(groups[place].Members, node)
		if groups[place].Picture == "" {
			groups[place].Picture, groups[place].Silhouette = node.Picture, node.Silhouette
		}
	}

	column.Summary += " in " + lang.Plural(len(groups), "group", "groups")
	f.canvas.Columns = append(f.canvas.Columns, column)
	for position, group := range groups {
		if len(group.Members) == 1 {
			f.drawMember(group.Members[0], single[position], direction)

			continue
		}

		f.drawGroup(group, direction)
	}
}

func (f *canvasFlow) drawGroup(group Node, direction int) {
	root := f.canvas.Root
	prefix := groupOutPrefix
	if direction < 0 {
		prefix = groupInPrefix
	}

	group.ID = prefix + group.ID
	group.Role = RoleGroup
	group.Parent = root
	group.Distance = direction
	group.Count = len(group.Members)
	f.put(group, noSite)
	f.join(root, group.ID, direction, Wire{})
	if !slices.Contains(f.filter.Expand, group.ID) {
		return
	}

	shown := group.Members[:min(len(group.Members), maxMembers)]
	for _, member := range shown {
		member.Role, member.Parent, member.Distance = RoleMember, group.ID, direction*2
		f.put(member, noSite)
		f.join(group.ID, member.ID, direction, Wire{})
	}

	if rest := len(group.Members) - len(shown); rest > 0 {
		f.put(Node{
			ID:       foldPrefix + group.ID,
			Role:     RoleFold,
			Parent:   group.ID,
			Distance: direction * 2,
			Count:    rest,
		}, noSite)
	}

	f.canvas.Columns = append(f.canvas.Columns, Column{
		Distance: direction * 2,
		Title:    group.Title,
		Summary:  "opened",
	})
}

func (f *canvasFlow) drawMember(node Node, member buildingFlow, direction int) {
	root := f.canvas.Root
	if position, drawn := f.positions[node.ID]; drawn {
		f.canvas.Nodes[position].Facts = append(f.canvas.Nodes[position].Facts, node.Facts...)

		return
	}

	node.Parent, node.Distance = root, direction
	f.put(node, member.building)
	wire := Wire{
		Relation: member.relation,
		Site:     workspace.ToSite(f.ws, f.ws.Index, member.reference),
	}
	if len(node.Facts) > 0 {
		wire.Amount = node.Facts[0].Text
	}

	f.join(root, node.ID, direction, wire)
	f.drawConsumed(node.ID, member.consumes, direction)
}

func (f *canvasFlow) drawConsumed(
	producer string, consumed []index.Relation, direction int,
) {
	for position, rel := range consumed {
		isSame := func(other index.Relation) bool { return other.Target == rel.Target }
		if slices.ContainsFunc(consumed[:position], isSame) ||
			rel.Target == f.sites[f.canvas.Root] {
			continue
		}

		var numbers []float64
		for _, other := range consumed[position:] {
			if number, ok := readAmount(f.ws, other); ok && isSame(other) {
				numbers = append(numbers, number)
			}
		}

		good := makeNode(f.ws, rel.Target)
		good.Parent, good.Distance = producer, direction*2
		if _, drawn := f.positions[good.ID]; !drawn {
			f.put(good, rel.Target)
		}

		f.join(producer, good.ID, direction, Wire{
			Relation: index.RelationConsumes,
			Share:    rel.Share,
			Amount:   describeRange(numbers, rel.Share),
			Site:     workspace.ToSite(f.ws, f.ws.Index, rel.Reference),
		})
	}

	isHeaded := slices.ContainsFunc(f.canvas.Columns, func(column Column) bool {
		return column.Distance == direction*2
	})
	if len(consumed) > 0 && !isHeaded {
		f.canvas.Columns = append(f.canvas.Columns, Column{
			Distance: direction * 2,
			Title:    "What they consume",
		})
	}
}

func (f *canvasFlow) join(inner, outer string, direction int, wire Wire) {
	wire.From, wire.To = inner, outer
	if direction < 0 {
		wire.From, wire.To = outer, inner
	}

	f.canvas.Wires = append(f.canvas.Wires, wire)
}

func (f *canvasFlow) describeBuildingFlow(member buildingFlow, direction int) Node {
	node := makeNode(f.ws, member.building)
	relations := append(slices.Clone(producerRelations), index.RelationConsumes)
	for _, kind := range relations {
		for _, isShare := range []bool{false, true} {
			numbers := member.listNumbers(kind, isShare)
			fact := Fact{Text: describeRange(numbers, isShare), Label: relationWords[kind]}
			if kind == index.RelationGives {
				fact.Conditions = describeGiver(f.ws, member.consumes)
			}

			if len(numbers) > 0 {
				node.Facts = append(node.Facts, fact)
			}
		}
	}

	var parts []string
	if groups := listGroups(f.ws, member.building); len(groups) > 0 && direction < 0 {
		parts = append(parts, groups[0].Title)
	}

	slices.Sort(member.levels)
	first, last := member.levels[0], member.levels[len(member.levels)-1]
	switch {
	case direction < 0 && member.count > 1:
		parts = append(parts, lang.Plural(member.count, "building level", "building levels"))

	case direction < 0 || len(member.levels) == member.count:

	case first == last:
		parts = append(parts, "building level "+lang.ToRoman(first))

	default:
		parts = append(parts, "building levels "+lang.ToRoman(first)+" to "+lang.ToRoman(last))
	}

	if member.via != "" {
		parts = append(parts, "as "+member.via)
	}

	node.Summary = strings.Join(parts, " · ")

	return node
}

func (f *canvasFlow) findWidest(firstLevel index.Site) Node {
	if groups := listGroups(f.ws, firstLevel); len(groups) > 0 {
		return groups[len(groups)-1]
	}

	database := f.ws.Index.ToReference(firstLevel).Database
	words := f.ws.Schema.DescribeDefinition(database, true)

	return Node{
		ID:       database + ":",
		Database: database,
		Title:    strings.ToUpper(words[:1]) + words[1:],
	}
}
