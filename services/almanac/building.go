package almanac

import (
	"cmp"
	"slices"
	"strings"

	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/services/workspace"
)

// BuildingTable presents a building's levels as columns, its modifier/flow bands as rows, and its
// production method groups.
type BuildingTable struct {
	Levels    []BuildingLevel `json:"levels"`
	Bands     []BuildingBand  `json:"bands"`
	Groups    []MethodGroup   `json:"groups"`
	Totals    *MethodTotals   `json:"totals,omitempty"`
	Employing bool            `json:"employing"`
}

// BuildingLevel is one column in a building's table of levels.
type BuildingLevel struct {
	Building Node  `json:"building"`
	Number   int   `json:"number"`
	Unlock   *Node `json:"unlock,omitempty"`
}

// BuildingBand is one titled group of rows in a building's table.
type BuildingBand struct {
	Heading string        `json:"heading"`
	Rows    []BuildingRow `json:"rows"`
}

// BuildingRow is one row across the levels of a building's table.
type BuildingRow struct {
	Subject    *Node       `json:"subject,omitempty"`
	Label      string      `json:"label"`
	Tone       Tone        `json:"tone,omitempty"`
	Conditions []Condition `json:"conditions,omitempty"`
	Cells      []string    `json:"cells"`

	needs []index.Relation
}

// MethodGroup is one production method group of a building, with the active method picked.
type MethodGroup struct {
	Group   Node     `json:"group"`
	Methods []Method `json:"methods"`
	Picked  string   `json:"picked"`
}

// Method is one production method inside a MethodGroup.
type Method struct {
	Method   Node         `json:"method"`
	Unlocks  []Node       `json:"unlocks"`
	Access   []Node       `json:"access"`
	Late     bool         `json:"late,omitempty"`
	Consumes []GoodAmount `json:"consumes"`
	Produces []GoodAmount `json:"produces"`
	Employs  []GoodAmount `json:"employs"`
	Gives    []Fact       `json:"gives"`
}

// GoodAmount pairs a good or pop type node with a formatted quantity.
type GoodAmount struct {
	Good     Node   `json:"good"`
	Text     string `json:"text"`
	Unscaled bool   `json:"unscaled,omitempty"`

	number     float64
	isShare    bool
	conditions []Condition
}

// MethodTotals sums the consumed, produced and employed amounts of a building's picked production
// methods against each group's default first method.
type MethodTotals struct {
	Consumes []MethodTotal `json:"consumes"`
	Produces []MethodTotal `json:"produces"`
	Employs  []MethodTotal `json:"employs"`
	Employed string        `json:"employed"`
}

// MethodTotal is one good or pop type total across picked production methods.
type MethodTotal struct {
	Good   Node   `json:"good"`
	Text   string `json:"text"`
	Before string `json:"before"`
	New    bool   `json:"new,omitempty"`

	picked  float64
	first   float64
	isFirst bool
}

type goodFlow struct {
	good        Node
	numbers     []float64
	isShare     bool
	isProduced  bool
	conditions  []Condition
	isImported  bool
	isRepeating bool
}

type levelFact struct {
	band    string
	subject *Node
	fact    Fact
	needs   []index.Relation
}

type goodNeed struct {
	good       Node
	amount     float64
	times      string
	isImported bool
	conditions []Condition
}

const (
	unscaledKey       = "unscaled"
	bandCosts         = "Costs"
	bandProduces      = "Produces"
	bandBoosts        = "Boosts"
	bandConsumes      = "Consumes"
	bandNeeds         = "Needs"
	bandEmploys       = "Employs"
	bandGives         = "Gives"
	timesKey          = "can_be_filled_multiple_times"
	importsKey        = "skip_internal_fulfillment"
	importsText       = "BUILDING_NEED_IMPORTS_ONLY"
	timesLabel        = "Times each need can be met"
	onceCount         = "1"
	needHead          = "BUILDING_TRADE_GOOD_NEED"
	repeatingNeedHead = "BUILDING_TRADE_GOOD_REPEATING_NEED"
)

func pickRelations(
	ws *workspace.Workspace,
	definition index.Site,
	kind index.RelationKind,
	isSource bool,
) []index.Relation {
	return slices.DeleteFunc(
		ws.Index.ListRelations(ws.Schema, definition, kind),
		func(rel index.Relation) bool {
			return (rel.Source == definition) != isSource
		},
	)
}

func listBuildingLevels(ws *workspace.Workspace, start index.Site) []index.Site {
	first := start
	for seen := make(map[index.Site]bool); !seen[first]; {
		seen[first] = true
		if before := pickRelations(ws, first, index.RelationLevel, false); len(before) > 0 {
			first = before[0].Source
		}
	}

	levels := []index.Site{first}
	for {
		after := pickRelations(ws, levels[len(levels)-1], index.RelationLevel, true)
		if len(after) == 0 || slices.Contains(levels, after[0].Target) {
			return levels
		}

		levels = append(levels, after[0].Target)
	}
}

func buildBuilding(ws *workspace.Workspace, subject index.Site, filter Filter) Canvas {
	if ws.Schema.LookupKind(ws.Index.ToReference(subject).Database) == lang.KindProductionMethod {
		filter.Picked = append(slices.Clone(filter.Picked), ws.Index.ToReference(subject).ToID())
		subject = listRunners(ws, subject)[0]
	}

	levels := listBuildingLevels(ws, subject)
	walk := startFlow(ws, levels[0], filter)
	walk.canvas.Eras = listEras(ws)
	position := max(slices.Index(levels, findPickedLevel(ws, subject, filter)), 0)
	drawn := levels[position : position+1]

	table := buildBuildingTable(ws, levels, drawn[0], filter, walk.canvas.Eras)
	root := &walk.canvas.Nodes[0]
	root.Building, root.Summary = table, describeBuildingSummary(ws, levels, table)
	if len(levels) == 1 && len(table.Groups) > 0 {
		root.Facts = listCosts(ws, levels[0])
		table.Bands = slices.DeleteFunc(table.Bands, func(band BuildingBand) bool {
			return band.Heading == bandCosts
		})
	}

	root.Painting = findPainting(ws, levels[0])
	consumes, produces := listBuildingFlows(ws, drawn, table)
	consumed := Column{Title: bandConsumes, Summary: countGoods(consumes)}
	if slices.ContainsFunc(consumes, func(flow GoodAmount) bool { return flow.Good.Summary != "" }) {
		consumed = Column{
			Title:   bandNeeds,
			Summary: countGoods(consumes) + ", by what meeting them gives",
		}
	}

	produced := Column{Title: bandProduces, Summary: countGoods(produces)}
	onlyShares := len(produces) > 0 && !slices.ContainsFunc(produces, func(flow GoodAmount) bool {
		return !flow.isShare
	})
	if onlyShares {
		produced.Title = bandBoosts
	}

	walk.drawFlows(consumes, -1, index.RelationConsumes, consumed)
	walk.drawFlows(produces, 1, index.RelationProduces, produced)

	unlocks := pickRelations(ws, drawn[0], index.RelationUnlock, false)
	for _, rel := range unlocks {
		node := makeUnlock(ws, rel.Source, root.Title, walk.canvas.Eras)
		node.Parent, node.Distance = walk.canvas.Root, -2
		walk.put(node, rel.Source)
		walk.join(walk.canvas.Root, node.ID, -1, Wire{Relation: index.RelationUnlock})
	}

	if len(unlocks) > 0 {
		db := ws.Index.ToReference(unlocks[0].Source).Database
		words := ws.Schema.DescribeDefinition(db, len(unlocks) > 1)
		walk.canvas.Columns = append(walk.canvas.Columns, Column{
			Distance: -2,
			Title:    "Unlocked by",
			Summary:  lang.DescribeCount(len(unlocks)) + " " + words,
		})
	}

	walk.canvas.Total = len(walk.canvas.Nodes)
	if !hasDatedMethod(table, walk.canvas.Eras) {
		walk.canvas.Eras = nil
	}

	return walk.canvas
}

func hasDatedMethod(table *BuildingTable, eras []Node) bool {
	return slices.ContainsFunc(table.Groups, func(group MethodGroup) bool {
		return slices.ContainsFunc(group.Methods, func(method Method) bool {
			return slices.ContainsFunc(method.Unlocks, func(unlock Node) bool {
				return slices.IndexFunc(eras, func(era Node) bool { return era.ID == unlock.Era }) > 0
			})
		})
	})
}

func findPickedLevel(ws *workspace.Workspace, subject index.Site, filter Filter) index.Site {
	if picked, err := findSubject(ws, filter.BuildingLevel); err == nil {
		return picked
	}

	return subject
}

func countGoods(flows []GoodAmount) string {
	isGood := func(flow GoodAmount) bool { return flow.Good.Kind != lang.KindGoodCategory }
	if len(flows) == 0 || slices.ContainsFunc(flows, isGood) {
		return lang.Plural(len(flows), "good", "goods")
	}

	return lang.Plural(len(flows), "category of goods", "categories of goods")
}

func (f *canvasFlow) drawFlows(
	flows []GoodAmount, direction int, kind index.RelationKind, column Column,
) {
	for _, flow := range flows {
		good := flow.Good
		good.Parent, good.Distance = f.canvas.Root, direction
		if _, drawn := f.positions[good.ID]; !drawn {
			f.put(good, noSite)
		}

		f.join(f.canvas.Root, good.ID, direction, Wire{
			Relation:   kind,
			Amount:     flow.Text,
			Conditions: flow.conditions,
		})
	}

	if column.Distance = direction; len(flows) > 0 {
		f.canvas.Columns = append(f.canvas.Columns, column)
	}
}

func listBuildingFlows(
	ws *workspace.Workspace, levels []index.Site, table *BuildingTable,
) (consumes, produces []GoodAmount) {
	if table.Totals != nil {
		return listTotalFlows(table.Totals)
	}

	gives := listGives(ws, levels[0])
	for _, written := range readBuildingFlows(ws, levels, table) {
		side := &consumes
		if written.isProduced {
			side = &produces
		}

		text := describeRange(written.numbers, written.isShare)
		var given []Fact
		for _, need := range gives {
			if need.Need == written.good.ID {
				given = append(given, need.Facts...)
			}
		}

		if len(given) > 0 {
			head := describeNeedHead(ws, written.good.Title, text, written.isRepeating)
			written.good.Summary = describeNeed(head, given)
		}

		text = describeNeedAmount(ws, text, written.isImported)
		*side = append(*side, GoodAmount{
			Good:       written.good,
			Text:       text,
			isShare:    written.isShare,
			conditions: written.conditions,
		})
	}

	return consumes, produces
}

func readBuildingFlows(
	ws *workspace.Workspace, levels []index.Site, table *BuildingTable,
) []goodFlow {
	var flows []goodFlow
	add := func(addition goodFlow, number float64) {
		position := slices.IndexFunc(flows, func(other goodFlow) bool {
			return other.good.ID == addition.good.ID && other.isProduced == addition.isProduced
		})
		if position < 0 {
			position, flows = len(flows), append(flows, addition)
		}

		current := &flows[position]
		current.numbers = append(current.numbers, number)
		current.isImported = current.isImported && addition.isImported
		current.isRepeating = current.isRepeating || addition.isRepeating
		for _, cond := range addition.conditions {
			isSame := func(other Condition) bool {
				return slices.EqualFunc(other.Conditions, cond.Conditions, isSameCondition)
			}
			if !slices.ContainsFunc(current.conditions, isSame) {
				current.conditions = append(current.conditions, cond)
			}
		}
	}

	addPickedMethodFlows(table, add)
	for _, levelSite := range levels {
		for _, need := range listNeeds(ws, levelSite) {
			addition := goodFlow{
				good:        need.good,
				isImported:  need.isImported,
				isRepeating: need.times != "",
			}
			if len(need.conditions) > 0 {
				head := describeNeedHead(
					ws, need.good.Title, lang.DescribeNumber(need.amount), addition.isRepeating,
				)
				addition.conditions = []Condition{{
					Text:       head,
					Class:      ClassConditional,
					Conditions: need.conditions,
				}}
			}

			add(addition, need.amount)
		}

		rels := ws.Index.ListRelations(
			ws.Schema, levelSite, index.RelationProduces, index.RelationBoost,
		)
		for _, rel := range rels {
			number, isNumber := readAmount(ws, rel)
			if rel.Source == levelSite && isNumber && len(listRelationConditions(ws, rel)) == 0 {
				add(goodFlow{
					good:       makeNode(ws, rel.Target),
					isShare:    rel.Share,
					isProduced: true,
				}, number)
			}
		}
	}

	return flows
}

func addPickedMethodFlows(table *BuildingTable, add func(goodFlow, float64)) {
	for _, group := range table.Groups {
		for _, method := range group.Methods {
			if method.Method.ID != group.Picked {
				continue
			}

			for _, consumed := range method.Consumes {
				add(goodFlow{good: consumed.Good}, consumed.number)
			}

			for _, produced := range method.Produces {
				add(goodFlow{good: produced.Good, isProduced: true}, produced.number)
			}
		}
	}
}

func listTotalFlows(totals *MethodTotals) (consumes, produces []GoodAmount) {
	for _, total := range totals.Consumes {
		consumes = append(consumes, GoodAmount{Good: total.Good, Text: total.Text})
	}

	for _, total := range totals.Produces {
		produces = append(produces, GoodAmount{Good: total.Good, Text: total.Text})
	}

	return consumes, produces
}

func describeNeed(head string, given []Fact) string {
	summary := strings.TrimSpace(head + ": " + given[0].Label + " " + given[0].Text)
	if len(given) > 1 {
		summary += " and " + lang.DescribeCount(len(given)-1) + " more"
	}

	return summary
}

func describeBuildingSummary(
	ws *workspace.Workspace, levels []index.Site, table *BuildingTable,
) string {
	var parts []string
	title := ws.LookupTitle(levels[0])
	if groups := listGroups(ws, levels[0]); len(groups) > 0 && groups[0].Title != title {
		parts = append(parts, groups[0].Title)
	}

	if len(levels) > 1 {
		parts = append(parts, lang.Plural(len(levels), "building level", "building levels"))
	}

	methods := 0
	for _, group := range table.Groups {
		methods += len(group.Methods)
	}

	if methods > 0 {
		parts = append(parts, lang.Plural(methods, "production method", "production methods"))
	}

	if tiers := listSettlementTiers(ws, levels[0]); len(tiers) > 0 {
		parts = append(parts, "built in a "+lang.JoinList(tiers, "or"))
	}

	if count := describeMaxLevels(ws, levels[0]); count != "" {
		parts = append(parts, count)
	}

	return strings.Join(parts, " · ")
}

func buildBuildingTable(
	ws *workspace.Workspace,
	levels []index.Site,
	runner index.Site,
	filter Filter,
	eras []Node,
) *BuildingTable {
	table := &BuildingTable{}
	if rows := listNeedRows(ws, levels); len(rows) > 0 {
		table.Bands = []BuildingBand{{Heading: bandNeeds, Rows: rows}}
	}

	for position, levelSite := range levels {
		column := BuildingLevel{Building: makeNode(ws, levelSite), Number: position + 1}
		if unlocks := pickRelations(ws, levelSite, index.RelationUnlock, false); len(unlocks) > 0 {
			unlock := makeUnlock(ws, unlocks[0].Source, column.Building.Title, eras)
			column.Unlock = &unlock
		}

		table.Levels = append(table.Levels, column)
		for _, written := range listLevelFacts(ws, levelSite) {
			row := findBuildingRow(table, written, len(levels))
			row.Cells[position] = joinCell(row.Cells[position], written.fact.Text)
		}
	}

	for bandIdx := range table.Bands {
		rows := table.Bands[bandIdx].Rows
		for position, row := range rows {
			rows[position].Conditions = slices.Concat(describeGiver(ws, row.needs), row.Conditions)
			if len(slices.Compact(slices.Clone(row.Cells))) == 1 {
				rows[position].Cells = row.Cells[:1]
			}
		}

		slices.SortStableFunc(rows, func(first, second BuildingRow) int {
			return cmp.Compare(min(len(first.Conditions), 1), min(len(second.Conditions), 1))
		})
	}

	table.Groups = listMethodGroups(ws, runner, filter, eras)
	table.Employing = slices.ContainsFunc(table.Groups, func(group MethodGroup) bool {
		return slices.ContainsFunc(group.Methods, func(method Method) bool {
			return len(method.Employs) > 0
		})
	})
	if len(table.Groups) > 0 && table.Groups[0].Group.ID != "" {
		table.Totals = sumMethods(table.Groups)
	}

	return table
}

func joinCell(cell, text string) string {
	return strings.TrimPrefix(cell+" and "+text, " and ")
}

func makeUnlock(
	ws *workspace.Workspace, unlocker index.Site, unlocked string, eras []Node,
) Node {
	unlock := makeNode(ws, unlocker)
	unlock.Era = findEra(ws, unlocker)
	eraIdx := slices.IndexFunc(eras, func(node Node) bool { return node.ID == unlock.Era })
	if eraIdx >= 0 && unlock.Title == unlocked {
		unlock.Title = eras[eraIdx].Title
	}

	return unlock
}

func findBuildingRow(table *BuildingTable, written levelFact, levelCount int) *BuildingRow {
	bandIdx := slices.IndexFunc(table.Bands, func(other BuildingBand) bool {
		return other.Heading == written.band
	})
	if bandIdx < 0 {
		bandIdx = len(table.Bands)
		table.Bands = append(table.Bands, BuildingBand{Heading: written.band})
	}

	subjectID := ""
	if written.subject != nil {
		subjectID = written.subject.ID
	}

	rows := table.Bands[bandIdx].Rows
	position := slices.IndexFunc(rows, func(row BuildingRow) bool {
		isSubject := (row.Subject == nil && subjectID == "") ||
			(row.Subject != nil && row.Subject.ID == subjectID)
		isAsked := len(row.needs) == 0 || len(written.needs) == 0 ||
			row.needs[0].Target == written.needs[0].Target

		return row.Label == written.fact.Label && isSubject && isAsked &&
			slices.EqualFunc(row.Conditions, written.fact.Conditions, isSameCondition)
	})
	if position < 0 {
		position = len(rows)
		table.Bands[bandIdx].Rows = append(table.Bands[bandIdx].Rows, BuildingRow{
			Subject:    written.subject,
			Label:      written.fact.Label,
			Tone:       written.fact.Tone,
			Conditions: written.fact.Conditions,
			Cells:      make([]string, levelCount),
		})
	}

	row := &table.Bands[bandIdx].Rows[position]
	row.needs = append(row.needs, written.needs...)

	return row
}

func listLevelFacts(ws *workspace.Workspace, levelSite index.Site) []levelFact {
	var out []levelFact
	bands := map[index.RelationKind]string{
		index.RelationProduces:   bandProduces,
		index.RelationBoost:      bandBoosts,
		index.RelationGives:      bandProduces,
		index.RelationConsumes:   bandConsumes,
		index.RelationEmployment: bandEmploys,
	}
	for _, rel := range ws.Index.ListRelations(ws.Schema, levelSite) {
		band, ok := bands[rel.Kind]
		isNeed := rel.Kind == index.RelationConsumes && rel.AmountKey != ""
		if !ok || rel.Source != levelSite || isNeed {
			continue
		}

		subject := makeNode(ws, rel.Target)
		fact := Fact{Conditions: listRelationConditions(ws, rel)}
		if number, isNumber := readAmount(ws, rel); isNumber {
			fact.Text = describeRange([]float64{number}, rel.Share)
		}

		written := levelFact{band: band, subject: &subject, fact: fact}
		if rel.Kind == index.RelationGives {
			written.fact.Label = relationWords[rel.Kind]
			written.needs = listConsumed(ws, rel)
			for _, need := range written.needs {
				written.fact.Conditions = slices.Concat(
					listRelationConditions(ws, need),
					written.fact.Conditions,
				)
			}
		}

		out = append(out, written)
	}

	for _, cost := range listCosts(ws, levelSite) {
		out = append(out, levelFact{band: bandCosts, fact: cost})
	}

	for _, given := range listGives(ws, levelSite) {
		if given.Need == "" {
			out = append(out, levelFact{band: cmp.Or(given.Where, bandGives), fact: given})
		}
	}

	return out
}

func listNeedRows(ws *workspace.Workspace, levels []index.Site) []BuildingRow {
	times := BuildingRow{Label: timesLabel, Cells: make([]string, len(levels))}
	var rows []BuildingRow
	showsTimes := make(map[int]bool)
	for position, levelSite := range levels {
		needs := listNeeds(ws, levelSite)
		isAgreed := !slices.ContainsFunc(needs, func(need goodNeed) bool {
			return need.times != needs[0].times
		})
		if isAgreed && len(needs) > 0 {
			times.Cells[position] = cmp.Or(needs[0].times, onceCount)
		}

		for _, need := range needs {
			rowIdx := slices.IndexFunc(rows, func(row BuildingRow) bool {
				return row.Subject.ID == need.good.ID &&
					slices.EqualFunc(row.Conditions, need.conditions, isSameCondition)
			})
			if rowIdx < 0 {
				rowIdx = len(rows)
				good := need.good
				rows = append(rows, BuildingRow{
					Subject:    &good,
					Conditions: need.conditions,
					Cells:      make([]string, len(levels)),
				})
			}

			isTimed := !isAgreed && need.times != ""
			cell := describeNeedAmount(ws, lang.DescribeNumber(need.amount), need.isImported)
			if isTimed {
				cell += ", " + need.times + " times"
			}

			rows[rowIdx].Cells[position] = joinCell(rows[rowIdx].Cells[position], cell)
			showsTimes[rowIdx] = showsTimes[rowIdx] || isTimed
		}
	}

	var band []BuildingRow
	hasMultiple := slices.ContainsFunc(times.Cells, func(cell string) bool {
		return cell != "" && cell != onceCount
	})
	if hasMultiple {
		band = append(band, times)
	}

	for position, row := range rows {
		if showsTimes[position] || len(slices.Compact(slices.Clone(row.Cells))) > 1 {
			band = append(band, row)
		}
	}

	return band
}

func listNeeds(ws *workspace.Workspace, levelSite index.Site) []goodNeed {
	var needs []goodNeed
	for _, rel := range pickRelations(ws, levelSite, index.RelationConsumes, true) {
		amount, isNumber := readAmount(ws, rel)
		if rel.AmountKey == "" || !isNumber {
			continue
		}

		times, isImported := describeNeedTerms(ws, rel)
		needs = append(needs, goodNeed{
			good:       makeNode(ws, rel.Target),
			amount:     amount,
			times:      times,
			isImported: isImported,
			conditions: listRelationConditions(ws, rel),
		})
	}

	return needs
}

func describeNeedHead(
	ws *workspace.Workspace, good, amount string, isRepeating bool,
) string {
	key := needHead
	if isRepeating {
		key = repeatingNeedHead
	}

	values := map[string]string{"AMOUNT": amount, "TRADE_GOOD": good}

	return strings.TrimSuffix(ws.FillText(key, values), ":")
}

func describeGiver(ws *workspace.Workspace, needs []index.Relation) []Condition {
	if len(needs) == 0 {
		return nil
	}

	var numbers []float64
	isRepeating := false
	for _, rel := range needs {
		if number, ok := readAmount(ws, rel); ok {
			numbers = append(numbers, number)
		}

		times, _ := describeNeedTerms(ws, rel)
		isRepeating = isRepeating || times != ""
	}

	head := describeNeedHead(
		ws,
		ws.LookupTitle(needs[0].Target),
		describeRange(numbers, false),
		isRepeating,
	)

	return []Condition{{Text: head, Class: ClassConditional}}
}

func describeNeedTerms(ws *workspace.Workspace, rel index.Relation) (string, bool) {
	tree, statement, err := ws.FindStatement(rel.Reference)
	if err != nil {
		return "", false
	}

	need := tree.Statements[statement].Parent
	imports, _ := tree.FindChildValue(need, importsKey)
	child, hasTimes := tree.FindChild(need, timesKey)
	if hasTimes {
		if number, isNumber := resolveNumber(ws, tree, tree.Statements[child].Value); isNumber {
			return lang.DescribeNumber(number), imports == lang.Yes
		}
	}

	return "", imports == lang.Yes
}

func describeNeedAmount(ws *workspace.Workspace, amount string, isImported bool) string {
	if !isImported {
		return amount
	}

	text, _, _ := ws.LookupLocalization(importsText)

	return amount + " " + ws.PlainText(text)
}

func listMethodGroups(
	ws *workspace.Workspace, building index.Site, filter Filter, eras []Node,
) []MethodGroup {
	var groups []MethodGroup
	var loose MethodGroup
	for _, part := range pickRelations(ws, building, index.RelationPart, false) {
		switch ws.Schema.LookupKind(ws.Index.ToReference(part.Source).Database) {
		case lang.KindProductionMethod:
			loose.Methods = append(loose.Methods, makeMethod(ws, part.Source, filter, eras))

		case lang.KindProductionMethodGroup:
			group := MethodGroup{Group: makeNode(ws, part.Source)}
			for _, held := range pickRelations(ws, part.Source, index.RelationPart, false) {
				group.Methods = append(group.Methods, makeMethod(ws, held.Source, filter, eras))
			}

			groups = append(groups, group)
		}
	}

	if len(loose.Methods) > 0 {
		groups = append([]MethodGroup{loose}, groups...)
	}

	for position, group := range groups {
		for _, method := range group.Methods {
			if groups[position].Picked == "" || slices.Contains(filter.Picked, method.Method.ID) {
				groups[position].Picked = method.Method.ID
			}
		}

		if len(group.Methods) > 0 && !slices.Contains(filter.Picked, groups[position].Picked) {
			groups[position].Picked = group.Methods[0].Method.ID
		}
	}

	return groups
}

func makeMethod(
	ws *workspace.Workspace, definition index.Site, filter Filter, eras []Node,
) Method {
	method := Method{
		Method:   makeNode(ws, definition),
		Gives:    listGives(ws, definition),
		Unlocks:  []Node{},
		Access:   []Node{},
		Consumes: []GoodAmount{},
		Produces: []GoodAmount{},
		Employs:  []GoodAmount{},
	}
	limit := slices.IndexFunc(eras, func(era Node) bool { return era.ID == filter.Era })
	for _, rel := range ws.Index.ListRelations(ws.Schema, definition) {
		number, isNumber := readAmount(ws, rel)
		flow := GoodAmount{
			Good:     makeNode(ws, rel.Target),
			number:   number,
			Unscaled: isUnscaled(ws, rel),
		}
		if isNumber {
			flow.Text = lang.DescribeNumber(number)
		}

		switch {
		case rel.Kind == index.RelationUnlock && rel.Target == definition:
			unlock := makeNode(ws, rel.Source)
			unlock.Era = findEra(ws, rel.Source)
			method.Unlocks = append(method.Unlocks, unlock)
			eraIdx := slices.IndexFunc(eras, func(other Node) bool { return other.ID == unlock.Era })
			method.Late = method.Late || (limit >= 0 && eraIdx > limit)

		case rel.Source != definition:

		case rel.Kind == index.RelationAccess:
			method.Access = append(method.Access, flow.Good)

		case rel.Kind == index.RelationConsumes:
			method.Consumes = append(method.Consumes, flow)

		case rel.Kind == index.RelationProduces:
			method.Produces = append(method.Produces, flow)

		case rel.Kind == index.RelationEmployment:
			method.Employs = append(method.Employs, flow)
		}
	}

	return method
}

func isUnscaled(ws *workspace.Workspace, rel index.Relation) bool {
	tree, statement, err := ws.FindStatement(rel.Reference)
	if err != nil {
		return false
	}

	return tree.Text(tree.Statements[tree.Statements[statement].Parent].Key) == unscaledKey
}

func sumMethods(groups []MethodGroup) *MethodTotals {
	totals := &MethodTotals{}
	picked, first := 0.0, 0.0
	for _, group := range groups {
		for position, method := range group.Methods {
			isPicked, isFirst := method.Method.ID == group.Picked, position == 0
			totals.Consumes = addTotals(totals.Consumes, method.Consumes, isPicked, isFirst)
			totals.Produces = addTotals(totals.Produces, method.Produces, isPicked, isFirst)
			totals.Employs = addTotals(totals.Employs, method.Employs, isPicked, isFirst)
			for _, employs := range method.Employs {
				if isPicked {
					picked += employs.number
				}

				if isFirst {
					first += employs.number
				}
			}
		}
	}

	for _, side := range [][]MethodTotal{totals.Consumes, totals.Produces, totals.Employs} {
		for position, total := range side {
			side[position].Text = lang.DescribeNumber(total.picked)
			switch {
			case !total.isFirst:
				side[position].New = true

			case total.first != total.picked:
				side[position].Before = lang.DescribeNumber(total.first)
			}
		}
	}

	totals.Employed = "employs " + lang.DescribeNumber(picked) + " in all"
	if first != picked {
		totals.Employed += ", against " + lang.DescribeNumber(first) + " with the first methods"
	}

	return totals
}

func addTotals(
	totals []MethodTotal, flows []GoodAmount, isPicked, isFirst bool,
) []MethodTotal {
	for _, flow := range flows {
		if !isPicked && !isFirst {
			continue
		}

		position := slices.IndexFunc(totals, func(total MethodTotal) bool {
			return total.Good.ID == flow.Good.ID
		})
		if position < 0 {
			position, totals = len(totals), append(totals, MethodTotal{Good: flow.Good})
		}

		if isPicked {
			totals[position].picked += flow.number
		}

		if isFirst {
			totals[position].first += flow.number
			totals[position].isFirst = true
		}
	}

	return totals
}
