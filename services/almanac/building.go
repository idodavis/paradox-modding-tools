// building.go draws a building: its line of levels as a table, its production
// methods with what the picked ones come to, and around it the goods it
// consumes and produces and the technology that unlocks it.

package almanac

import (
	"cmp"
	"slices"
	"strings"

	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/lang"
	"paradox-modding-tools/services/workspace"
)

// Line is a building's line of levels as a table, with its production
// methods.
type Line struct {
	// Levels are the columns, first to last.
	Levels []LineLevel `json:"levels"`

	// Bands are the rows of what the levels give, under a title each, as
	// Costs, Produces or This Holding.
	Bands []LineBand `json:"bands"`

	// Groups are the production method groups, none where the building has
	// no methods. Totals is what the picked methods come to, nil where the
	// game names no groups.
	Groups []MethodGroup `json:"groups"`
	Totals *Totals       `json:"totals,omitempty"`

	// Employing is set where a production method employs anyone, as only
	// Vic3's do: an EU5 building employs by itself, a CK3 one has no methods.
	Employing bool `json:"employing"`
}

// LineLevel is one level of a line.
type LineLevel struct {
	Level  Node `json:"level"`
	Number int  `json:"number"`

	// Unlock is the first technology that unlocks the level, nil for none.
	Unlock *Node `json:"unlock,omitempty"`
}

// LineBand is the rows of a line's table that stand under one title.
type LineBand struct {
	Title string    `json:"title"`
	Rows  []LineRow `json:"rows"`
}

// LineRow is one fact of a line across its levels.
type LineRow struct {
	// Subject is the good or pop type the fact is about, nil for a cost and
	// a modifier. Label is the fact in the game's words, "" for a need.
	Subject *Node  `json:"subject,omitempty"`
	Label   string `json:"label"`
	Tone    Tone   `json:"tone,omitempty"`

	// When holds the conditions the fact holds under, nil for none.
	When []Condition `json:"when,omitempty"`

	// Cells holds one text where every level says the same, else one for
	// each level, "" where a level does not say the fact.
	Cells []string `json:"cells"`

	// needs link to what the CK3 needs that give the fact ask for, nil where
	// the fact does not come from a need.
	needs []index.Link
}

// MethodGroup is a production method group of a building.
type MethodGroup struct {
	// Group is the group, the zero node for the methods a building names in
	// no group, as EU5's buildings do.
	Group   Node     `json:"group"`
	Methods []Method `json:"methods"`

	// Picked is the id of the method the group runs.
	Picked string `json:"picked"`
}

// Method is a production method of a group.
type Method struct {
	Method Node `json:"method"`

	// Unlocks is whatever unlocks the method, and Access the goods its
	// building must reach. Late is set where the filter's era comes before
	// the unlock's.
	Unlocks []Node `json:"unlocks"`
	Access  []Node `json:"access"`
	Late    bool   `json:"late,omitempty"`

	// Consumes, Produces and Employs are its goods and its pop types, with
	// how much. Gives is what else its modifiers write.
	Consumes []Amount `json:"consumes"`
	Produces []Amount `json:"produces"`
	Employs  []Amount `json:"employs"`
	Gives    []Fact   `json:"gives"`
}

// Amount is a good or a pop type with how much of it.
type Amount struct {
	Good Node `json:"good"`

	// Text is how much, "" where the game writes no number.
	Text string `json:"text"`

	// Unscaled is set for an amount Vic3 writes under unscaled, which is for
	// the building whatever its level.
	Unscaled bool `json:"unscaled,omitempty"`

	// number is the amount, and isShare is set where it is a share of what
	// is produced, as a boost of 5%.
	number  float64
	isShare bool

	// when holds the conditions every need of the good shares, nil for none.
	when []Condition
}

// Totals is what the picked production methods of a building come to.
type Totals struct {
	Consumes []Total `json:"consumes"`
	Produces []Total `json:"produces"`
	Employs  []Total `json:"employs"`

	// Employed is how many pops they employ in all, in words, with how many
	// the first method of each group employs where that differs: "employs
	// 5,500 in all, against 5,000 with the first methods".
	Employed string `json:"employed"`
}

// Total is one good or pop type with how much the picked methods come to.
type Total struct {
	Good Node   `json:"good"`
	Text string `json:"text"`

	// Before is how much the first method of each group comes to, "" where
	// that is the same. New is set where the first methods have none of it.
	Before string `json:"before"`
	New    bool   `json:"new,omitempty"`

	// picked and first are the sums over the picked methods and over the
	// first method of each group. isFirst is set where a first method has
	// the good at all.
	picked, first float64
	isFirst       bool
}

// unscaledKey is the block of a Vic3 production method whose amounts are for
// the building whatever its level
// (common/production_methods/production_methods.md:13-27).
const unscaledKey = "unscaled"

// The titles of a line's bands that no key of the game names.
const (
	bandCosts    = "Costs"
	bandProduces = "Produces"
	bandBoosts   = "Boosts"
	bandConsumes = "Consumes"
	bandNeeds    = "Needs"
	bandEmploys  = "Employs"
	bandGives    = "Gives"
)

// pickLinks returns a definition's links of one relation in which it is the
// source, or the target.
func pickLinks(ws *workspace.Session, mods *index.Index, definition index.Site, relation index.Relation, isSource bool) []index.Link {
	return slices.DeleteFunc(mods.ListLinks(ws.Schema, definition, relation), func(link index.Link) bool {
		return (link.Source == definition) != isSource
	})
}

// listLevels returns the line a building's level is in, first to last.
// Anything that is no level is a line of itself.
func listLevels(ws *workspace.Session, mods *index.Index, level index.Site) []index.Site {
	first := level
	for seen := map[index.Site]bool{}; !seen[first]; {
		seen[first] = true
		if before := pickLinks(ws, mods, first, index.RelationLevel, false); len(before) > 0 {
			first = before[0].Source
		}
	}

	levels := []index.Site{first}
	for {
		after := pickLinks(ws, mods, levels[len(levels)-1], index.RelationLevel, true)
		if len(after) == 0 || slices.Contains(levels, after[0].Target) {
			return levels
		}

		levels = append(levels, after[0].Target)
	}
}

// buildBuilding returns the canvas of a building: its line, with the goods
// it consumes on the left, what unlocks it further left, and the goods it
// produces on the right. The goods are those of one level: the filter's, else
// the subject's. A production method opens the building that runs it, with
// that method picked. A building of one level that runs production methods
// says its costs in its head, not its table.
func buildBuilding(ws *workspace.Session, mods *index.Index, subject index.Site, filter Filter) Canvas {
	if ws.Schema.LookupType(mods.ToReference(subject).Database) == lang.TypeProductionMethod {
		filter.Picked = append(slices.Clone(filter.Picked), mods.ToReference(subject).ToID())
		subject = listRunners(ws, mods, subject)[0]
	}

	levels := listLevels(ws, mods, subject)
	r := startReach(ws, mods, levels[0], filter)
	r.canvas.Eras = listEras(ws, mods)
	position := max(slices.Index(levels, findLevel(ws, mods, subject, filter)), 0)
	drawn := levels[position : position+1]

	line := buildLine(ws, mods, levels, drawn[0], filter, r.canvas.Eras)
	root := &r.canvas.Nodes[0]
	root.Line, root.Summary = line, describeLine(ws, mods, levels, line)
	if len(levels) == 1 && len(line.Groups) > 0 {
		root.Facts = listCosts(ws, mods, levels[0])
		line.Bands = slices.DeleteFunc(line.Bands, func(band LineBand) bool { return band.Title == bandCosts })
	}

	root.Painting = findPainting(ws, mods, levels[0])
	consumes, produces := listFlows(ws, mods, drawn, line)
	consumed := Column{Title: bandConsumes, Summary: countGoods(consumes)}
	if slices.ContainsFunc(consumes, func(flow Amount) bool { return flow.Good.Summary != "" }) {
		consumed = Column{Title: bandNeeds, Summary: countGoods(consumes) + ", by what meeting them gives"}
	}

	produced := Column{Title: bandProduces, Summary: countGoods(produces)}
	if len(produces) > 0 && !slices.ContainsFunc(produces, func(flow Amount) bool { return !flow.isShare }) {
		produced.Title = bandBoosts
	}

	r.drawFlows(consumes, -1, index.RelationConsumes, consumed)
	r.drawFlows(produces, 1, index.RelationProduces, produced)
	unlocks := pickLinks(ws, mods, drawn[0], index.RelationUnlock, false)
	for _, link := range unlocks {
		node := makeUnlock(ws, mods, link.Source, root.Title, r.canvas.Eras)
		node.Parent, node.Distance = r.canvas.Root, -2
		r.put(node, link.Source)
		r.join(r.canvas.Root, node.ID, -1, Edge{Relation: index.RelationUnlock})
	}

	if len(unlocks) > 0 {
		words := describeKind(ws, mods, mods.ToReference(unlocks[0].Source).Database, len(unlocks) > 1)
		r.canvas.Columns = append(r.canvas.Columns, Column{
			Distance: -2, Title: "Unlocked by", Summary: describeNumber(float64(len(unlocks))) + " " + words,
		})
	}

	r.canvas.Total = len(r.canvas.Nodes)
	if !hasDatedMethod(line, r.canvas.Eras) {
		r.canvas.Eras = nil
	}

	return r.canvas
}

// hasDatedMethod reports whether a technology of an era after the first
// unlocks one of a line's production methods. Only then does the filter's
// era change the building's canvas.
func hasDatedMethod(line *Line, eras []Node) bool {
	return slices.ContainsFunc(line.Groups, func(group MethodGroup) bool {
		return slices.ContainsFunc(group.Methods, func(method Method) bool {
			return slices.ContainsFunc(method.Unlocks, func(unlock Node) bool {
				return slices.IndexFunc(eras, func(era Node) bool { return era.ID == unlock.Era }) > 0
			})
		})
	})
}

// findLevel returns the level the filter names, else the subject itself.
func findLevel(ws *workspace.Session, mods *index.Index, subject index.Site, filter Filter) index.Site {
	if level, err := findSubject(ws, mods, filter.Level); err == nil {
		return level
	}

	return subject
}

// countGoods returns how many goods a side holds, in words, as "6 goods". A
// side of categories alone counts categories.
func countGoods(flows []Amount) string {
	isGood := func(flow Amount) bool { return flow.Good.Type != lang.TypeGoodCategory }
	if len(flows) == 0 || slices.ContainsFunc(flows, isGood) {
		return countOf(len(flows), "good")
	}

	if len(flows) == 1 {
		return "1 category of goods"
	}

	return describeNumber(float64(len(flows))) + " categories of goods"
}

// drawFlows draws the goods a building consumes or produces as pills on one
// side, under the given column. A side with no goods has no column.
func (r *reach) drawFlows(flows []Amount, direction int, relation index.Relation, column Column) {
	for _, flow := range flows {
		good := flow.Good
		good.Parent, good.Distance = r.canvas.Root, direction
		if _, drawn := r.positions[good.ID]; !drawn {
			r.put(good, noSite)
		}

		r.join(r.canvas.Root, good.ID, direction, Edge{Relation: relation, Amount: flow.Text, When: flow.when})
	}

	if column.Distance = direction; len(flows) > 0 {
		r.canvas.Columns = append(r.canvas.Columns, column)
	}
}

// flow is the numbers a building's line writes of one good on one side. The
// conditions of a good's CK3 needs stand each under the need's heading.
type flow struct {
	good        Node
	numbers     []float64
	isShare     bool
	isProduced  bool
	when        []Condition
	isImported  bool
	isRepeating bool
}

// listFlows returns the goods the given levels consume and produce, each
// once with how much: what the picked production methods come to, else a
// range over the levels. A good produced under a condition is left out. A
// good a need asks for says what meeting the need gives.
func listFlows(ws *workspace.Session, mods *index.Index, levels []index.Site, line *Line) (consumes, produces []Amount) {
	if line.Totals != nil {
		return listTotalFlows(line.Totals)
	}

	gives := listGives(ws, mods, levels[0])
	for _, written := range readFlows(ws, mods, levels, line) {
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
			written.good.Summary = describeNeed(describeNeedHead(ws, mods, written.good.Title, text, written.isRepeating), given)
		}

		text = describeNeedAmount(ws, mods, text, written.isImported)
		*side = append(*side, Amount{Good: written.good, Text: text, isShare: written.isShare, when: written.when})
	}

	return consumes, produces
}

// readFlows returns each good the given levels consume or produce, once a
// side, with every number written of it: by the picked production methods,
// by each level's needs, and by what each level produces under no condition.
func readFlows(ws *workspace.Session, mods *index.Index, levels []index.Site, line *Line) []flow {
	var flows []flow
	add := func(addition flow, number float64) {
		position := slices.IndexFunc(flows, func(other flow) bool {
			return other.good.ID == addition.good.ID && other.isProduced == addition.isProduced
		})
		if position < 0 {
			position, flows = len(flows), append(flows, addition)
		}

		current := &flows[position]
		current.numbers, current.isImported = append(current.numbers, number), current.isImported && addition.isImported
		current.isRepeating = current.isRepeating || addition.isRepeating
		for _, need := range addition.when {
			isSame := func(other Condition) bool {
				return slices.EqualFunc(other.Conditions, need.Conditions, isSameCondition)
			}
			if !slices.ContainsFunc(current.when, isSame) {
				current.when = append(current.when, need)
			}
		}
	}

	for _, group := range line.Groups {
		for _, method := range group.Methods {
			if method.Method.ID != group.Picked {
				continue
			}

			for _, consumed := range method.Consumes {
				add(flow{good: consumed.Good}, consumed.number)
			}

			for _, produced := range method.Produces {
				add(flow{good: produced.Good, isProduced: true}, produced.number)
			}
		}
	}

	for _, level := range levels {
		for _, need := range listNeeds(ws, mods, level) {
			addition := flow{good: need.good, isImported: need.isImported, isRepeating: need.times != ""}
			if len(need.when) > 0 {
				head := describeNeedHead(ws, mods, need.good.Title, describeNumber(need.amount), addition.isRepeating)
				addition.when = []Condition{{Text: head, Class: lang.KeywordClassConditional, Conditions: need.when}}
			}

			add(addition, need.amount)
		}

		for _, link := range mods.ListLinks(ws.Schema, level, index.RelationProduces, index.RelationBoost) {
			number, isNumber := readAmount(ws, mods, link)
			if link.Source == level && isNumber && len(listLinkConditions(ws, mods, link)) == 0 {
				add(flow{good: makeNode(ws, mods, link.Target), isShare: link.Share, isProduced: true}, number)
			}
		}
	}

	return flows
}

func listTotalFlows(totals *Totals) (consumes, produces []Amount) {
	for _, total := range totals.Consumes {
		consumes = append(consumes, Amount{Good: total.Good, Text: total.Text})
	}

	for _, total := range totals.Produces {
		produces = append(produces, Amount{Good: total.Good, Text: total.Text})
	}

	return consumes, produces
}

// describeNeed returns what meeting a need gives, under the game's head for
// it: "For every 10 Alcohol: Courtier and Guest Opinion +1 and 2 more".
func describeNeed(head string, given []Fact) string {
	summary := strings.TrimSpace(head + ": " + given[0].Label + " " + given[0].Text)
	if len(given) > 1 {
		summary += " and " + describeNumber(float64(len(given)-1)) + " more"
	}

	return summary
}

// describeLine returns the quiet line of a building's head: its group, how
// many levels and production methods it has, and where it can stand.
func describeLine(ws *workspace.Session, mods *index.Index, levels []index.Site, line *Line) string {
	var parts []string
	title := ws.LookupTitle(mods, levels[0])
	if groups := listGroups(ws, mods, levels[0]); len(groups) > 0 && groups[0].Title != title {
		parts = append(parts, groups[0].Title)
	}

	if len(levels) > 1 {
		parts = append(parts, countOf(len(levels), "level"))
	}

	methods := 0
	for _, group := range line.Groups {
		methods += len(group.Methods)
	}

	if methods > 0 {
		parts = append(parts, countOf(methods, "production method"))
	}

	if ranks := listRanks(ws, mods, levels[0]); len(ranks) > 0 {
		parts = append(parts, "built in a "+lang.JoinList(ranks, "or"))
	}

	if count := describeLevels(ws, mods, levels[0]); count != "" {
		parts = append(parts, count)
	}

	return strings.Join(parts, " · ")
}

// buildLine returns a line as a table: a column for each level, a row for
// each fact and the conditions it holds under, and the production methods of
// the one level that runs them here: EU5's levels each have their own. A CK3
// line's needs come first. In a band, the rows that hold always come before
// those under a condition.
func buildLine(ws *workspace.Session, mods *index.Index, levels []index.Site, runner index.Site, filter Filter, eras []Node) *Line {
	line := &Line{}
	if rows := listNeedRows(ws, mods, levels); len(rows) > 0 {
		line.Bands = []LineBand{{Title: bandNeeds, Rows: rows}}
	}

	for position, level := range levels {
		column := LineLevel{Level: makeNode(ws, mods, level), Number: position + 1}
		if unlocks := pickLinks(ws, mods, level, index.RelationUnlock, false); len(unlocks) > 0 {
			unlock := makeUnlock(ws, mods, unlocks[0].Source, column.Level.Title, eras)
			column.Unlock = &unlock
		}

		line.Levels = append(line.Levels, column)
		for _, written := range listLevelFacts(ws, mods, level) {
			row := findRow(line, written, len(levels))
			row.Cells[position] = joinCell(row.Cells[position], written.fact.Text)
		}
	}

	for band := range line.Bands {
		rows := line.Bands[band].Rows
		for position, row := range rows {
			rows[position].When = slices.Concat(describeGiver(ws, mods, row.needs), row.When)
			if len(slices.Compact(slices.Clone(row.Cells))) == 1 {
				rows[position].Cells = row.Cells[:1]
			}
		}

		slices.SortStableFunc(rows, func(first, second LineRow) int {
			return cmp.Compare(min(len(first.When), 1), min(len(second.When), 1))
		})
	}

	line.Groups = listMethodGroups(ws, mods, runner, filter, eras)
	line.Employing = slices.ContainsFunc(line.Groups, func(group MethodGroup) bool {
		return slices.ContainsFunc(group.Methods, func(method Method) bool { return len(method.Employs) > 0 })
	})
	if len(line.Groups) > 0 && line.Groups[0].Group.ID != "" {
		line.Totals = sumMethods(line.Groups)
	}

	return line
}

func joinCell(cell, text string) string {
	return strings.TrimPrefix(cell+" and "+text, " and ")
}

// makeUnlock returns the node of a technology that unlocks a building, with
// its era. A technology called the same as what it unlocks is said by its
// era.
func makeUnlock(ws *workspace.Session, mods *index.Index, technology index.Site, unlocked string, eras []Node) Node {
	unlock := makeNode(ws, mods, technology)
	unlock.Era = findEra(ws, mods, technology)
	era := slices.IndexFunc(eras, func(node Node) bool { return node.ID == unlock.Era })
	if era >= 0 && unlock.Title == unlocked {
		unlock.Title = eras[era].Title
	}

	return unlock
}

// levelFact is one thing a level says of itself: the band it stands under,
// the good or pop type it is about, the fact, and the links to what a CK3
// need asks for where meeting it gives the fact.
type levelFact struct {
	band    string
	subject *Node
	fact    Fact
	needs   []index.Link
}

// findRow returns the row of a line's table that a level's fact belongs to,
// made on its first fact, with a cell for each level. What two CK3 needs give
// shares a row only where both ask for one good.
func findRow(line *Line, written levelFact, levels int) *LineRow {
	band := slices.IndexFunc(line.Bands, func(other LineBand) bool { return other.Title == written.band })
	if band < 0 {
		band, line.Bands = len(line.Bands), append(line.Bands, LineBand{Title: written.band})
	}

	subject := ""
	if written.subject != nil {
		subject = written.subject.ID
	}

	rows := line.Bands[band].Rows
	position := slices.IndexFunc(rows, func(row LineRow) bool {
		isSubject := row.Subject == nil && subject == "" || row.Subject != nil && row.Subject.ID == subject
		isAsked := len(row.needs) == 0 || len(written.needs) == 0 || row.needs[0].Target == written.needs[0].Target

		return row.Label == written.fact.Label && isSubject && isAsked && slices.EqualFunc(row.When, written.fact.When, isSameCondition)
	})
	if position < 0 {
		position = len(rows)
		row := LineRow{
			Subject: written.subject, Label: written.fact.Label, Tone: written.fact.Tone, When: written.fact.When,
			Cells: make([]string, levels),
		}
		line.Bands[band].Rows = append(line.Bands[band].Rows, row)
	}

	row := &line.Bands[band].Rows[position]
	row.needs = append(row.needs, written.needs...)

	return row
}

// listLevelFacts returns what one level says: what it produces, consumes and
// employs, what it costs, then what its modifiers give, each with the
// conditions it holds under. A row says nothing its band says, but for
// production a met CK3 need gives, which says "gives" and holds under the
// need's own conditions too. A CK3 need is the Needs band's, and a modifier a
// met need gives is said by the need's node, so neither is here.
func listLevelFacts(ws *workspace.Session, mods *index.Index, level index.Site) []levelFact {
	var facts []levelFact
	bands := map[index.Relation]string{
		index.RelationProduces: bandProduces, index.RelationBoost: bandBoosts, index.RelationGives: bandProduces,
		index.RelationConsumes: bandConsumes, index.RelationEmployment: bandEmploys,
	}
	for _, link := range mods.ListLinks(ws.Schema, level) {
		band, ok := bands[link.Relation]
		isNeed := link.Relation == index.RelationConsumes && link.AmountKey != ""
		if !ok || link.Source != level || isNeed {
			continue
		}

		subject := makeNode(ws, mods, link.Target)
		fact := Fact{When: listLinkConditions(ws, mods, link)}
		if number, isNumber := readAmount(ws, mods, link); isNumber {
			fact.Text = describeRange([]float64{number}, link.Share)
		}

		written := levelFact{band: band, subject: &subject, fact: fact}
		if link.Relation == index.RelationGives {
			written.fact.Label = relationWords[link.Relation]
			written.needs = listConsumed(ws, mods, link)
			for _, need := range written.needs {
				written.fact.When = slices.Concat(listLinkConditions(ws, mods, need), written.fact.When)
			}
		}

		facts = append(facts, written)
	}

	for _, cost := range listCosts(ws, mods, level) {
		facts = append(facts, levelFact{band: bandCosts, fact: cost})
	}

	for _, given := range listGives(ws, mods, level) {
		if given.Need == "" {
			facts = append(facts, levelFact{band: cmp.Or(given.Where, bandGives), fact: given})
		}
	}

	return facts
}

// The keys of a CK3 need that are no condition: how many times it can be
// met, and whether only imports meet it, as the game's
// BUILDING_NEED_IMPORTS_ONLY says (common/buildings/_buildings.info:502-524).
// A need that writes no times is met once: the game heads it "Supplied with",
// not "For every".
const (
	timesKey    = "can_be_filled_multiple_times"
	importsKey  = "skip_internal_fulfillment"
	importsText = "BUILDING_NEED_IMPORTS_ONLY"
	timesLabel  = "Times each need can be met"
	once        = "1"
)

// listNeedRows returns the Needs band of a CK3 line. A need's row whose
// levels all agree is left out, since the need's node on the canvas shows it,
// unless a cell holds times. It returns nil for a line with no needs.
func listNeedRows(ws *workspace.Session, mods *index.Index, levels []index.Site) []LineRow {
	times := LineRow{Label: timesLabel, Cells: make([]string, len(levels))}
	var rows []LineRow
	showsTimes := map[int]bool{}
	for position, level := range levels {
		needs := listNeeds(ws, mods, level)
		isAgreed := !slices.ContainsFunc(needs, func(need tradeGoodNeed) bool { return need.times != needs[0].times })
		if isAgreed && len(needs) > 0 {
			times.Cells[position] = cmp.Or(needs[0].times, once)
		}

		for _, need := range needs {
			row := slices.IndexFunc(rows, func(row LineRow) bool {
				return row.Subject.ID == need.good.ID && slices.EqualFunc(row.When, need.when, isSameCondition)
			})
			if row < 0 {
				row, rows = len(rows), append(rows, LineRow{Subject: &need.good, When: need.when, Cells: make([]string, len(levels))})
			}

			isTimed := !isAgreed && need.times != ""
			cell := describeNeedAmount(ws, mods, describeNumber(need.amount), need.isImported)
			if isTimed {
				cell += ", " + need.times + " times"
			}

			rows[row].Cells[position] = joinCell(rows[row].Cells[position], cell)
			showsTimes[row] = showsTimes[row] || isTimed
		}
	}

	var band []LineRow
	if slices.ContainsFunc(times.Cells, func(cell string) bool { return cell != "" && cell != once }) {
		band = append(band, times)
	}

	for position, row := range rows {
		if showsTimes[position] || len(slices.Compact(slices.Clone(row.Cells))) > 1 {
			band = append(band, row)
		}
	}

	return band
}

// tradeGoodNeed is one need a CK3 building's level writes. How many times it
// can be met is "" where the need does not say.
type tradeGoodNeed struct {
	good       Node
	amount     float64
	times      string
	isImported bool
	when       []Condition
}

// listNeeds returns the needs a CK3 building's level writes, in the order
// written. A need whose amount is no number is left out.
func listNeeds(ws *workspace.Session, mods *index.Index, level index.Site) []tradeGoodNeed {
	var needs []tradeGoodNeed
	for _, link := range pickLinks(ws, mods, level, index.RelationConsumes, true) {
		amount, isNumber := readAmount(ws, mods, link)
		if link.AmountKey == "" || !isNumber {
			continue
		}

		times, isImported := describeNeedTerms(ws, mods, link)
		needs = append(needs, tradeGoodNeed{
			good: makeNode(ws, mods, link.Target), amount: amount, times: times, isImported: isImported,
			when: listLinkConditions(ws, mods, link),
		})
	}

	return needs
}

// The game's texts that head what meeting a CK3 need gives, for a need met
// once and for one that can be met again and again
// (localization/english/buildings_l_english.yml:7, 9).
const (
	needHead          = "BUILDING_TRADE_GOOD_NEED"
	repeatingNeedHead = "BUILDING_TRADE_GOOD_REPEATING_NEED"
)

// describeNeedHead returns the game's head of what meeting a CK3 need gives,
// as "For every 10 Alcohol".
func describeNeedHead(ws *workspace.Session, mods *index.Index, good, amount string, isRepeating bool) string {
	key := needHead
	if isRepeating {
		key = repeatingNeedHead
	}

	values := map[string]string{"AMOUNT": amount, "TRADE_GOOD": good}

	return strings.TrimSuffix(ws.FillText(mods, key, values), ":")
}

// describeGiver returns the condition that a CK3 need be met, as the need's
// head with its amount a range over the given needs. It returns nil for none.
func describeGiver(ws *workspace.Session, mods *index.Index, needs []index.Link) []Condition {
	if len(needs) == 0 {
		return nil
	}

	var numbers []float64
	isRepeating := false
	for _, link := range needs {
		if number, ok := readAmount(ws, mods, link); ok {
			numbers = append(numbers, number)
		}

		times, _ := describeNeedTerms(ws, mods, link)
		isRepeating = isRepeating || times != ""
	}

	head := describeNeedHead(ws, mods, ws.LookupTitle(mods, needs[0].Target), describeRange(numbers, false), isRepeating)

	return []Condition{{Text: head, Class: lang.KeywordClassConditional}}
}

// describeNeedTerms returns how many times a CK3 need can be met, in words,
// "" where it does not say, and whether only imports meet it.
func describeNeedTerms(ws *workspace.Session, mods *index.Index, link index.Link) (string, bool) {
	tree, statement, err := ws.FindStatement(mods, link.Use)
	if err != nil {
		return "", false
	}

	need := tree.Statements[statement].Parent
	imports, _ := tree.FindChildValue(need, importsKey)
	child, hasTimes := tree.FindChild(need, timesKey)
	if number, isNumber := resolveNumber(ws, mods, tree, tree.Statements[child].Value); hasTimes && isNumber {
		return describeNumber(number), imports == lang.Yes
	}

	return "", imports == lang.Yes
}

// describeNeedAmount returns an amount of a CK3 need in words, ending in the
// game's "(imports only)" where only imports meet it.
func describeNeedAmount(ws *workspace.Session, mods *index.Index, amount string, isImported bool) string {
	if !isImported {
		return amount
	}

	text, _, _ := ws.LookupText(mods, importsText)

	return amount + " " + ws.FlattenText(mods, text)
}

// listMethodGroups returns a building's production method groups. The
// methods EU5's buildings name in no group are one group with no name. A
// group runs its picked method, else its first.
func listMethodGroups(ws *workspace.Session, mods *index.Index, building index.Site, filter Filter, eras []Node) []MethodGroup {
	var groups []MethodGroup
	var loose MethodGroup
	for _, part := range pickLinks(ws, mods, building, index.RelationPart, false) {
		switch ws.Schema.LookupType(mods.ToReference(part.Source).Database) {
		case lang.TypeProductionMethod:
			loose.Methods = append(loose.Methods, makeMethod(ws, mods, part.Source, filter, eras))

		case lang.TypeProductionMethodGroup:
			group := MethodGroup{Group: makeNode(ws, mods, part.Source)}
			for _, held := range pickLinks(ws, mods, part.Source, index.RelationPart, false) {
				group.Methods = append(group.Methods, makeMethod(ws, mods, held.Source, filter, eras))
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

// makeMethod returns a production method with its goods, its pop types, what
// else it gives and what unlocks it.
func makeMethod(ws *workspace.Session, mods *index.Index, definition index.Site, filter Filter, eras []Node) Method {
	method := Method{
		Method: makeNode(ws, mods, definition), Gives: listGives(ws, mods, definition),
		Unlocks: []Node{}, Access: []Node{}, Consumes: []Amount{}, Produces: []Amount{}, Employs: []Amount{},
	}
	limit := slices.IndexFunc(eras, func(era Node) bool { return era.ID == filter.Era })
	for _, link := range mods.ListLinks(ws.Schema, definition) {
		number, isNumber := readAmount(ws, mods, link)
		flow := Amount{Good: makeNode(ws, mods, link.Target), number: number, Unscaled: isUnscaled(ws, mods, link)}
		if isNumber {
			flow.Text = describeNumber(number)
		}

		switch {
		case link.Relation == index.RelationUnlock && link.Target == definition:
			unlock := makeNode(ws, mods, link.Source)
			unlock.Era = findEra(ws, mods, link.Source)
			method.Unlocks = append(method.Unlocks, unlock)
			era := slices.IndexFunc(eras, func(other Node) bool { return other.ID == unlock.Era })
			method.Late = method.Late || limit >= 0 && era > limit

		case link.Source != definition:
		case link.Relation == index.RelationAccess:
			method.Access = append(method.Access, flow.Good)
		case link.Relation == index.RelationConsumes:
			method.Consumes = append(method.Consumes, flow)
		case link.Relation == index.RelationProduces:
			method.Produces = append(method.Produces, flow)
		case link.Relation == index.RelationEmployment:
			method.Employs = append(method.Employs, flow)
		}
	}

	return method
}

// isUnscaled reports whether a link's amount is written under a Vic3
// production method's unscaled block.
func isUnscaled(ws *workspace.Session, mods *index.Index, link index.Link) bool {
	tree, statement, err := ws.FindStatement(mods, link.Use)
	if err != nil {
		return false
	}

	return tree.Text(tree.Statements[tree.Statements[statement].Parent].Key) == unscaledKey
}

// sumMethods returns what the picked production methods come to for each
// good and pop type, beside what the first method of each group comes to
// where that differs, and how many they employ in all.
func sumMethods(groups []MethodGroup) *Totals {
	totals := &Totals{}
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

	for _, side := range [][]Total{totals.Consumes, totals.Produces, totals.Employs} {
		for position, total := range side {
			side[position].Text = describeNumber(total.picked)
			switch {
			case !total.isFirst:
				side[position].New = true
			case total.first != total.picked:
				side[position].Before = describeNumber(total.first)
			}
		}
	}

	totals.Employed = "employs " + describeNumber(picked) + " in all"
	if first != picked {
		totals.Employed += ", against " + describeNumber(first) + " with the first methods"
	}

	return totals
}

// addTotals adds one method's amounts to the totals of a side: to what the
// picked methods come to, and to what the first method of each group does.
func addTotals(totals []Total, flows []Amount, isPicked, isFirst bool) []Total {
	for _, flow := range flows {
		if !isPicked && !isFirst {
			continue
		}

		position := slices.IndexFunc(totals, func(total Total) bool { return total.Good.ID == flow.Good.ID })
		if position < 0 {
			position, totals = len(totals), append(totals, Total{Good: flow.Good})
		}

		if isPicked {
			totals[position].picked += flow.number
		}

		if isFirst {
			totals[position].first, totals[position].isFirst = totals[position].first+flow.number, true
		}
	}

	return totals
}
