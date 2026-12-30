package almanac

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/services/workspace"
)

// Condition represents one trigger statement or compound condition block rendered in plain words.
type Condition struct {
	Subject    string         `json:"subject,omitempty"`
	Text       string         `json:"text,omitempty"`
	Value      string         `json:"value,omitempty"`
	Scope      bool           `json:"scope,omitempty"`
	Title      string         `json:"title,omitempty"`
	Nodes      []Node         `json:"nodes,omitempty"`
	Negated    bool           `json:"negated,omitempty"`
	Class      ConditionClass `json:"class,omitempty"`
	Line       int            `json:"line"`
	Conditions []Condition    `json:"conditions,omitempty"`
}

// ConditionClass names what a condition's block does with the conditions under it: one of the
// constants below, else the symbol kind of its construct. It is "" for a condition with no block.
type ConditionClass string

// ConditionClass constants.
const (
	ClassLogical     ConditionClass = "logical"
	ClassConditional ConditionClass = "conditional"
	ClassList        ConditionClass = "list"
)

// FiringBlock describes one enclosing control, weight, list, scope or option block around a firing.
type FiringBlock struct {
	Key        string      `json:"key"`
	Kind       string      `json:"kind"`
	Weight     string      `json:"weight,omitempty"`
	Line       int         `json:"line"`
	Conditions []Condition `json:"conditions,omitempty"`
}

const (
	blockBranch = "branch"
	blockWeight = "weight"
	blockList   = "list"
	blockScope  = "scope"
	blockOption = "option"
	blockOther  = "block"

	limitKey        = "limit"
	existsKey       = "exists"
	optionKey       = "option"
	optionName      = "name"
	delayKey        = "delay"
	negatingPrefix  = "not_"
	parameterEnding = ".parameter"
)

var (
	operatorWords = map[string]string{
		"=":  "is",
		"==": "is",
		"!=": "is not",
		">":  "more than",
		">=": "at least",
		"<":  "less than",
		"<=": "at most",
		"?=": "is, if it exists",
	}

	tooltipKeys = []string{"custom_tooltip", "custom_description"}
	delayUnits  = map[string]string{
		"days":   "day",
		"weeks":  "week",
		"months": "month",
		"years":  "year",
	}
	weightChangers = []string{
		"modifier",
		"opinion_modifier",
		"compare_modifier",
		"compatibility_modifier",
	}
)

func walkStatement(ws *workspace.Workspace, site index.Site) (lang.Document, int32, bool) {
	_, statement, err := ws.FindStatement(site)
	if err != nil {
		return lang.Document{}, 0, false
	}

	document, err := ws.WalkDocument(ws.Index.File(site).Path)

	return document, statement, err == nil && int(statement) < len(document.Records)
}

func describeTrigger(ws *workspace.Workspace, definition index.Site) []Condition {
	document, statement, ok := walkStatement(ws, definition)
	if !ok {
		return nil
	}

	conditions := describeLimit(ws, document, statement)
	isNegated := func(cond Condition) bool { return cond.Negated && cond.Class == "" }
	required := slices.DeleteFunc(slices.Clone(conditions), isNegated)
	refused := slices.DeleteFunc(conditions, func(cond Condition) bool { return !isNegated(cond) })
	for position := range refused {
		refused[position].Negated = false
	}

	groups := []Condition{
		{Text: "must be true", Class: ClassLogical, Conditions: required},
		{Text: "must be false", Class: ClassLogical, Negated: true, Conditions: refused},
	}

	return slices.DeleteFunc(groups, func(group Condition) bool {
		return len(group.Conditions) == 0
	})
}

func describeLimit(
	ws *workspace.Workspace, document lang.Document, block int32,
) []Condition {
	limit, found := document.Tree.FindChild(block, limitKey)
	if !found {
		limit, found = document.Tree.FindChild(block, lang.TriggerKey)
	}

	if !found {
		return nil
	}

	return describeConditions(ws, document, limit)
}

func describeConditions(
	ws *workspace.Workspace, document lang.Document, block int32,
) []Condition {
	var conditions []Condition
	for child := range document.Tree.Children(block) {
		conditions = append(conditions, describeCondition(ws, document, child))
	}

	return conditions
}

func describeCondition(
	ws *workspace.Workspace, document lang.Document, statement int32,
) Condition {
	tree, record := document.Tree, &document.Records[statement]
	current := tree.Statements[statement]
	key, value := tree.Unquoted(current.Key), tree.Unquoted(current.Value)
	condition := Condition{
		Line:  tree.Lines.ToPosition(current.Span.Start).Line + 1,
		Class: findConditionClass(record, current),
	}
	if slices.Contains(tooltipKeys, key) {
		return describeTooltip(ws, tree, statement, condition)
	}

	switch {
	case current.IsBlock() && record.Callee != nil:
		condition.Title = describeArguments(tree, statement)

	case current.IsBlock():
		condition.Conditions = describeConditions(ws, document, statement)
	}

	operator := operatorWords[tree.Text(current.Op)]
	isEventTarget := record.Category == lang.CategoryEventTarget ||
		record.Category == lang.CategoryParameter
	construct := record.Construct
	switch {
	case construct != nil && construct.Phrase != "":
		condition.Text = strings.Replace(
			construct.Phrase, "%s", toWords(strings.TrimPrefix(key, "any_")), 1,
		)
		condition.Negated = construct.Negates
		if construct.Negates && len(condition.Conditions) == 1 {
			condition = condition.Conditions[0]
			condition.Negated = !condition.Negated
		}

	case isEventTarget && len(condition.Conditions) == 1 && condition.Conditions[0].Subject == "":
		condition = condition.Conditions[0]
		condition.Subject = describeSubject(ws, record, current.Key, key)
		condition.Text = strings.TrimPrefix(condition.Text, toWords(key)+" ")

	case isEventTarget:
		condition.Subject = describeSubject(ws, record, current.Key, key)
		condition.Value = value
		if !current.IsBlock() {
			condition.Text = operator
		}

	case key == existsKey:
		condition.Subject, condition.Text = value, "exists"

	default:
		condition.Text = toWords(key)
		if operator != operatorWords["="] {
			condition.Text += " " + operator
		}

		condition.Negated = value == lang.No
		if !slices.Contains(lang.Bools, value) {
			condition.Value = value
		}
	}

	if condition.Value == value && value != "" {
		condition.Scope, condition.Nodes = describeValue(ws, record, current.Value)
	}

	return condition
}

func describeArguments(tree *jomini.Tree, callStmt int32) string {
	var arguments []string
	for child := range tree.Children(callStmt) {
		argument := tree.Statements[child]
		arguments = append(arguments, tree.Text(argument.Key)+" = "+tree.Text(argument.Value))
	}

	return strings.Join(arguments, ", ")
}

func findConditionClass(record *lang.Record, statement jomini.Statement) ConditionClass {
	switch {
	case !statement.IsBlock():
		return ""

	case record.Construct != nil:
		switch record.Construct.Kind {
		case lang.SymbolLogic:
			return ClassLogical
		case lang.SymbolConditional:
			return ClassConditional
		}

		return ConditionClass(record.Construct.Kind)

	case record.Iterates:
		return ClassList
	}

	return ""
}

func describeValue(
	ws *workspace.Workspace, record *lang.Record, span jomini.Span,
) (bool, []Node) {
	if namesScope(record, span) {
		return true, nil
	}

	if site, ok := findValueSite(ws, record, span); ok {
		return false, []Node{makeNode(ws, site)}
	}

	return false, nil
}

func namesScope(record *lang.Record, span jomini.Span) bool {
	if record.ValueGroup == lang.CategoryEventTarget {
		return true
	}

	if record.Defines && record.Definition.Span == span &&
		record.Definition.Database == lang.SavedScopesDatabase {
		return true
	}

	return slices.ContainsFunc(record.References, func(reference lang.Reference) bool {
		return reference.Database == lang.SavedScopesDatabase &&
			span.Contains(reference.Span.Start)
	})
}

func describeTooltip(
	ws *workspace.Workspace, tree *jomini.Tree, statement int32, condition Condition,
) Condition {
	current := tree.Statements[statement]
	textKey := tree.Unquoted(current.Value)
	if current.IsBlock() {
		textKey, _ = tree.FindChildValue(statement, lang.LabelKey)
	}

	if text, _, ok := ws.LookupLocalization(textKey); ok {
		condition.Text = ws.PlainText(text)

		return condition
	}

	condition.Text, condition.Value = toWords(tree.Unquoted(current.Key)), textKey

	return condition
}

func findValueSite(
	ws *workspace.Workspace, record *lang.Record, span jomini.Span,
) (index.Site, bool) {
	for _, reference := range record.References {
		winner, ok := ws.Index.FindKept(ws.Schema, reference)
		if ok && span.Contains(reference.Span.Start) &&
			reference.Database != lang.LocalizationDatabase {
			return winner.Site, true
		}
	}

	return index.Site{}, false
}

func describeSubject(
	ws *workspace.Workspace, record *lang.Record, span jomini.Span, key string,
) string {
	if site, ok := findValueSite(ws, record, span); ok {
		if title := ws.LookupTitle(site); title != "" {
			return title
		}
	}

	if strings.Contains(key, ":") {
		return key
	}

	return toWords(key)
}

func toWords(key string) string {
	return strings.ReplaceAll(key, "_", " ")
}

func makeWire(ws *workspace.Workspace, from, to string, refSite index.Site) Wire {
	wire := Wire{From: from, To: to, Site: workspace.ToSite(ws, ws.Index, refSite)}
	document, statement, ok := walkStatement(ws, refSite)
	if !ok {
		return wire
	}

	tree := document.Tree
	firing := statement
	for range max(int(ws.Index.Occurrence(refSite).Firing), 1) - 1 {
		firing = tree.Statements[firing].Parent
	}

	wire.Effect = tree.Unquoted(tree.Statements[firing].Key)
	if titleKey, found := tree.FindChildValue(firing, lang.TitleKey); found {
		text, _, _ := ws.LookupLocalization(titleKey)
		wire.Title = ws.PlainText(text)
	}

	isAboveFiring, isList := false, false
	for block := statement; block != 0 && !document.Records[block].Defines; block = tree.Statements[block].Parent {
		isAboveFiring = isAboveFiring || block == firing
		if isAboveFiring && wire.Delay == "" {
			wire.Delay = describeDelay(tree, block)
		}

		weighted := isWeighted(&document.Records[block])
		isEnclosing := !isList && (weighted || (isAboveFiring && block != firing))
		if isEnclosing {
			wire.Blocks = append(wire.Blocks, describeFiringBlock(ws, document, block))
		}

		isList = isEnclosing && weighted
	}

	slices.Reverse(wire.Blocks)

	return wire
}

func isWeighted(record *lang.Record) bool {
	if record.Field != nil && record.Field.Weighted {
		return true
	}

	return record.Construct != nil && record.Construct.Field != nil &&
		record.Construct.Field.Weighted
}

func describeFiringBlock(
	ws *workspace.Workspace, document lang.Document, block int32,
) FiringBlock {
	tree, record := document.Tree, &document.Records[block]
	current := tree.Statements[block]
	key := tree.Unquoted(current.Key)
	limit := describeLimit(ws, document, block)
	enclosing := FiringBlock{
		Key:  key,
		Kind: blockOther,
		Line: tree.Lines.ToPosition(current.Span.Start).Line + 1,
	}
	switch {
	case isWeighted(record):
		parentKey := tree.Unquoted(tree.Statements[current.Parent].Key)
		enclosing.Kind, enclosing.Key, enclosing.Weight = blockWeight, parentKey, key
		for child := range tree.Children(block) {
			if slices.Contains(weightChangers, tree.Text(tree.Statements[child].Key)) {
				enclosing.Weight = key + "±"
			}
		}

		enclosing.Conditions = []Condition{{
			Text:  "weight",
			Value: enclosing.Weight + " in " + enclosing.Key,
		}}
		if len(limit) > 0 {
			enclosing.Conditions = append(enclosing.Conditions, Condition{
				Text:       "when",
				Class:      ClassConditional,
				Conditions: limit,
			})
		}

	case record.Construct != nil && (record.Construct.Kind == lang.SymbolConditional ||
		record.Construct.Field.Child(limitKey) != nil):
		enclosing.Kind = blockBranch
		enclosing.Conditions = []Condition{{
			Text:       toWords(key),
			Class:      ClassConditional,
			Conditions: limit,
		}}

	case record.Iterates:
		enclosing.Kind = blockList
		enclosing.Conditions = []Condition{{Text: "for", Value: key}}
		if len(limit) > 0 {
			enclosing.Conditions = append(enclosing.Conditions, Condition{
				Text:       "where",
				Class:      ClassConditional,
				Conditions: limit,
			})
		}

	case record.Category == lang.CategoryEventTarget:
		enclosing.Kind = blockScope
		enclosing.Conditions = []Condition{{Text: "for", Value: key}}

	case key == optionKey && document.Records[current.Parent].Defines:
		enclosing.Kind = blockOption
		enclosing.Conditions = []Condition{{Text: "option chosen"}}
		if nameStmt, ok := lang.FindTextKey(tree, block, optionName); ok {
			locKey := tree.Unquoted(tree.Statements[nameStmt].Value)
			text, _, _ := ws.LookupLocalization(locKey)
			enclosing.Conditions[0].Text = fmt.Sprintf("option “%s” chosen", ws.PlainText(text))
		}
	}

	return enclosing
}

func describeDelay(tree *jomini.Tree, block int32) string {
	holders := []int32{block}
	if delay, ok := tree.FindChild(block, delayKey); ok {
		holders = append(holders, delay)
	}

	for _, holder := range holders {
		for child := range tree.Children(holder) {
			current := tree.Statements[child]
			unit, ok := delayUnits[tree.Text(current.Key)]
			if !ok {
				continue
			}

			bounds := []string{tree.Unquoted(current.Value)}
			if current.IsBlock() {
				bounds = nil
				for bound := range tree.Children(child) {
					bounds = append(bounds, tree.Unquoted(tree.Statements[bound].Value))
				}
			}

			text := strings.Join(bounds, "–")
			number, err := strconv.ParseFloat(text, 64)
			switch {
			case err != nil:
				return text + " " + unit + "s"

			case unit == "day":
				return lang.DescribeDays(number)
			}

			return lang.DescribeAmount(number, unit)
		}
	}

	return ""
}

func listRelationConditions(ws *workspace.Workspace, rel index.Relation) []Condition {
	tree, statement, err := ws.FindStatement(rel.Reference)
	if err != nil {
		return nil
	}

	block := tree.Statements[statement].Parent
	if rel.Reference.File == rel.Source.File &&
		block == ws.Index.Occurrence(rel.Source).Statement {
		return nil
	}

	related := map[int32]bool{statement: true}
	if rel.AmountKey != "" {
		amount, _ := tree.FindChild(block, rel.AmountKey)
		related[amount] = true
	}

	return listBlockConditions(ws, tree, block, related, readReferences(ws.Index, rel.Source))
}

func readReferences(modIndex *index.Index, definition index.Site) map[int32]lang.Reference {
	references := make(map[int32]lang.Reference)
	for _, site := range modIndex.ListReferences(definition) {
		references[modIndex.Occurrence(site).Statement] = modIndex.ToReference(site)
	}

	return references
}

func listBlockConditions(
	ws *workspace.Workspace,
	tree *jomini.Tree,
	block int32,
	related map[int32]bool,
	references map[int32]lang.Reference,
) []Condition {
	var conditions []Condition
	for child := range tree.Children(block) {
		key := tree.Text(tree.Statements[child].Key)
		_, isModifier := readModifier(ws, tree, child, Fact{})
		if tree.Statements[child].IsBlock() || related[child] || isModifier ||
			key == timesKey || key == importsKey {
			continue
		}

		conditions = append(
			conditions,
			describeBlockCondition(ws, tree, child, references[child]),
		)
	}

	return conditions
}

func describeBlockCondition(
	ws *workspace.Workspace,
	tree *jomini.Tree,
	statement int32,
	reference lang.Reference,
) Condition {
	current := tree.Statements[statement]
	key, value := tree.Text(current.Key), tree.Unquoted(current.Value)
	condition := Condition{
		Negated: strings.HasPrefix(key, negatingPrefix),
		Line:    tree.Lines.ToPosition(current.Span.Start).Line + 1,
	}
	if !slices.Contains(lang.Bools, value) {
		condition.Value = value
	}

	definition, hasDefinition := findNamedDefinition(ws, reference)
	locText, _, _ := ws.LookupLocalization(value)
	granters := listGranters(ws, value)
	switch {
	case len(granters) > 0:
		condition.Nodes = granters

	case hasDefinition:
		condition.Nodes = []Node{makeNode(ws, definition)}

	case locText != "":
		condition.Title = ws.PlainText(locText)

	default:
		condition.Text = toWords(strings.TrimPrefix(key, negatingPrefix))
		condition.Title = toWords(condition.Value)
	}

	return condition
}

func findNamedDefinition(
	ws *workspace.Workspace, reference lang.Reference,
) (index.Site, bool) {
	if reference.Database == "" ||
		reference.Database == lang.LocalizationDatabase ||
		reference.Database == ws.Schema.ModifierDatabase() {
		return index.Site{}, false
	}

	winner, ok := ws.Index.FindKept(ws.Schema, reference)

	return winner.Site, ok
}

func listGranters(ws *workspace.Workspace, parameter string) []Node {
	var granters []Node
	for _, database := range ws.Index.ListDatabases(parameter) {
		if !strings.HasSuffix(database, parameterEnding) {
			continue
		}

		ref := lang.Reference{Database: database, Name: parameter}
		for _, granted := range ws.Index.ResolveLocal(ws.Schema, ref, -1) {
			holder, ok := ws.Index.FindDefinition(granted)
			if !ok {
				continue
			}

			node := makeNode(ws, holder)
			node.Title = cmp.Or(node.Title, toWords(node.Key))
			if !slices.ContainsFunc(granters, func(other Node) bool { return other.ID == node.ID }) {
				granters = append(granters, node)
			}
		}
	}

	return granters
}

func isSameCondition(first, second Condition) bool {
	return first.Text == second.Text && first.Value == second.Value &&
		first.Negated == second.Negated
}
