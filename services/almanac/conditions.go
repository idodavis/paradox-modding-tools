// conditions.go says script in words: a block of triggers as conditions, a
// firing with its delay, its title and the blocks it is written inside, and
// what a CK3 building's block of modifiers holds under.

package almanac

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/lang"
	"paradox-modding-tools/services/lsp"
	"paradox-modding-tools/services/workspace"
)

// Condition is one statement of a block of triggers in words, with the
// statements of its own block under it.
type Condition struct {
	// Subject is what the condition is about, said first: a key that leads
	// to a scope, or the value of a key such as exists. It is "" otherwise.
	Subject string `json:"subject,omitempty"`

	// Text is the key and its operator in words, such as "has trait".
	Text string `json:"text,omitempty"`

	// Value is the value as written. It is "" for a block, a yes or a no,
	// and a value that became the subject.
	Value string `json:"value,omitempty"`

	// Scope is set where the value names a scope: a link, as root.faith, or
	// a saved scope, as scope:actor.
	Scope bool `json:"scope,omitempty"`

	// Title is the value in the game's words where it names no definition,
	// as "Is a Tribal-type Government" for government_is_tribal, or the
	// arguments a call of a scripted trigger passes. It is "" for none.
	Title string `json:"title,omitempty"`

	// Nodes are the definitions the value names, with their pictures, as the
	// traditions that grant a culture parameter. Nil for none.
	Nodes []Node `json:"nodes,omitempty"`

	// Negated is set where the condition must be false.
	Negated bool `json:"negated,omitempty"`

	// Class is the class of the keyword that opens the block, which says how
	// the block holds the conditions under it: logical joins them (any of),
	// conditional checks them only when it holds (if, a need's heading), and
	// list checks them on each of a list (any vassal). It is "" for a
	// condition that opens no block.
	Class lang.KeywordClass `json:"class,omitempty"`

	// Line counts from one. It is 0 for a heading the answer adds.
	Line int `json:"line"`

	// Conditions are the statements of its block, in the order written.
	Conditions []Condition `json:"conditions,omitempty"`
}

// Step is one block a firing is written inside.
type Step struct {
	// Key is the block's key as written, such as if or scope:child.dynasty.
	// A weighted branch has the key of the list it is in.
	Key string `json:"key"`

	// Block is what sort of block the firing sits in: branch, weight, list,
	// scope, option or block.
	Block string `json:"block"`

	// Weight is a weighted branch's number, as written, with ± where a
	// block inside the branch changes it.
	Weight string `json:"weight,omitempty"`

	// Line counts from one.
	Line int `json:"line"`

	// Conditions is the step in words: the sort of block, then the
	// conditions it runs on. A plain block has none.
	Conditions []Condition `json:"conditions,omitempty"`
}

// The sorts of block a firing can be written in.
const (
	blockBranch = "branch"
	blockWeight = "weight"
	blockList   = "list"
	blockScope  = "scope"
	blockOption = "option"
	blockOther  = "block"
)

// operatorWords says each comparison in a condition's words. An equals sign
// says nothing after a key that is no scope.
var operatorWords = map[string]string{
	"=": "is", "==": "is", "!=": "is not", ">": "more than", ">=": "at least", "<": "less than", "<=": "at most",
	"?=": "is, if it exists",
}

// tooltipKeys are the triggers that show a text of their own in place of the
// conditions inside them.
var tooltipKeys = []string{"custom_tooltip", "custom_description"}

// existsKey is the trigger whose value is what must exist.
const existsKey = "exists"

// optionKey is the key of an event's option, and optionName the key of the
// option's text.
const (
	optionKey  = "option"
	optionName = "name"
)

// delayUnits are the keys a block writes a delay with, each with its word.
var delayUnits = map[string]string{"days": "day", "weeks": "week", "months": "month", "years": "year"}

// delayKey is the block an effect may write its delay inside.
const delayKey = "delay"

// weightChangers are the blocks inside a weighted branch that change its
// weight while the game runs.
var weightChangers = []string{"modifier", "opinion_modifier", "compare_modifier", "compatibility_modifier"}

// walkStatement returns the walked document of a site's file and the
// statement that writes the site. It returns false where the file changed
// since the scan or cannot be walked.
func walkStatement(ws *workspace.Session, mods *index.Index, site index.Site) (lang.Document, int32, bool) {
	_, statement, err := ws.FindStatement(mods, site)
	if err != nil {
		return lang.Document{}, 0, false
	}

	document, err := ws.WalkDocument(mods.File(site).Path)

	return document, statement, err == nil && int(statement) < len(document.Contexts)
}

// describeTrigger returns a definition's limit, else its trigger, in words,
// listed under "must be true" and "must be false", a group with none left
// out. It returns nil for a definition with neither block.
func describeTrigger(ws *workspace.Session, mods *index.Index, definition index.Site) []Condition {
	document, statement, ok := walkStatement(ws, mods, definition)
	if !ok {
		return nil
	}

	conditions := describeLimit(ws, mods, document, statement)
	isNegated := func(condition Condition) bool { return condition.Negated && condition.Class == "" }
	required := slices.DeleteFunc(slices.Clone(conditions), isNegated)
	refused := slices.DeleteFunc(conditions, func(condition Condition) bool { return !isNegated(condition) })
	for position := range refused {
		refused[position].Negated = false
	}

	groups := []Condition{
		{Text: "must be true", Class: lang.KeywordClassLogical, Conditions: required},
		{Text: "must be false", Class: lang.KeywordClassLogical, Negated: true, Conditions: refused},
	}

	return slices.DeleteFunc(groups, func(group Condition) bool { return len(group.Conditions) == 0 })
}

// describeLimit returns the conditions a block runs on, in words: those of
// its limit, else of its trigger. It returns nil for a block with neither.
func describeLimit(ws *workspace.Session, mods *index.Index, document lang.Document, block int32) []Condition {
	limit, found := document.Tree.FindChild(block, lang.LimitKey)
	if !found {
		limit, found = document.Tree.FindChild(block, lang.TriggerKey)
	}

	if !found {
		return nil
	}

	return describeConditions(ws, mods, document, limit)
}

// describeConditions returns the statements of a block of triggers in words.
func describeConditions(ws *workspace.Session, mods *index.Index, document lang.Document, block int32) []Condition {
	var conditions []Condition
	for child := range document.Tree.Children(block) {
		conditions = append(conditions, describeCondition(ws, mods, document, child))
	}

	return conditions
}

// describeCondition returns one statement of a block of triggers in words.
// A block that wraps one condition folds into it: NOT = { is_adult = yes }
// is one negated condition, and a scope becomes its subject.
func describeCondition(ws *workspace.Session, mods *index.Index, document lang.Document, statement int32) Condition {
	tree, context := document.Tree, &document.Contexts[statement]
	current := tree.Statements[statement]
	key, value := tree.Unquoted(current.Key), tree.Unquoted(current.Value)
	condition := Condition{Line: tree.Lines.ToPosition(current.Span.Start).Line + 1, Class: findClass(context, current)}
	if slices.Contains(tooltipKeys, key) {
		return describeTooltip(ws, mods, tree, statement, condition)
	}

	switch {
	case current.IsBlock() && context.Category == lang.CategoryCall:
		condition.Title = describeArguments(tree, statement)

	case current.IsBlock():
		condition.Conditions = describeConditions(ws, mods, document, statement)
	}

	operator := operatorWords[tree.Text(current.Op)]
	isLink := context.Category == lang.CategoryLink || context.Category == lang.CategoryParameter
	switch keyword := context.Keyword; {
	case keyword != nil && keyword.Phrase != "":
		condition.Text = strings.Replace(keyword.Phrase, "%s", toWords(strings.TrimPrefix(key, "any_")), 1)
		condition.Negated = keyword.Negates
		if keyword.Negates && len(condition.Conditions) == 1 {
			condition = condition.Conditions[0]
			condition.Negated = !condition.Negated
		}

	case isLink && len(condition.Conditions) == 1 && condition.Conditions[0].Subject == "":
		condition = condition.Conditions[0]
		condition.Subject = describeSubject(ws, mods, context, current.Key, key)
		condition.Text = strings.TrimPrefix(condition.Text, toWords(key)+" ")

	case isLink:
		condition.Subject, condition.Value = describeSubject(ws, mods, context, current.Key, key), value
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
		condition.Scope, condition.Nodes = describeValue(ws, mods, context, current.Value)
	}

	return condition
}

// describeArguments returns the arguments a call of a scripted trigger
// passes, as written: "CHARACTER = prev".
func describeArguments(tree *jomini.Tree, call int32) string {
	var arguments []string
	for child := range tree.Children(call) {
		argument := tree.Statements[child]
		arguments = append(arguments, tree.Text(argument.Key)+" = "+tree.Text(argument.Value))
	}

	return strings.Join(arguments, ", ")
}

// findClass returns the class of the block a statement opens: its keyword's,
// or list for a trigger that checks each of a list, as any_vassal. It is ""
// for a statement that opens no block.
func findClass(context *lang.Context, statement jomini.Statement) lang.KeywordClass {
	switch {
	case !statement.IsBlock():
		return ""
	case context.Keyword != nil:
		return context.Keyword.Class
	case context.Iterates:
		return lang.KeywordClassList
	}

	return ""
}

// describeValue returns whether a statement's value names a scope, and else
// the definition it names, as a node.
func describeValue(ws *workspace.Session, mods *index.Index, context *lang.Context, span jomini.Span) (bool, []Node) {
	if namesScope(context, span) {
		return true, nil
	}

	if site, ok := findValueSite(ws, mods, context, span); ok {
		return false, []Node{makeNode(ws, mods, site)}
	}

	return false, nil
}

// namesScope reports whether a statement's value names a scope: a link, as
// root.faith, or a saved scope, as scope:actor or the x of save_scope_as = x.
func namesScope(context *lang.Context, span jomini.Span) bool {
	if context.ValueGroup == lang.CategoryLink {
		return true
	}

	if context.Defines && context.Definition.Span == span && context.Definition.Database == lang.SavedScopes {
		return true
	}

	return slices.ContainsFunc(context.References, func(reference lang.Reference) bool {
		return reference.Database == lang.SavedScopes && span.Contains(reference.Span.Start)
	})
}

// describeTooltip returns a custom tooltip as the text the game shows for
// it, else as the trigger in words with its key.
func describeTooltip(ws *workspace.Session, mods *index.Index, tree *jomini.Tree, statement int32, condition Condition) Condition {
	current := tree.Statements[statement]
	textKey := tree.Unquoted(current.Value)
	if current.IsBlock() {
		textKey, _ = tree.FindChildValue(statement, lang.LabelKey)
	}

	if text, _, ok := ws.LookupText(mods, textKey); ok {
		condition.Text = ws.FlattenText(mods, text)

		return condition
	}

	condition.Text, condition.Value = toWords(tree.Unquoted(current.Key)), textKey

	return condition
}

// findValueSite returns the definition a statement's key or value names, as
// France for title:k_france. A localization key is none.
func findValueSite(ws *workspace.Session, mods *index.Index, context *lang.Context, span jomini.Span) (index.Site, bool) {
	for _, reference := range context.References {
		winner, ok := mods.FindKept(ws.Schema, reference)
		if ok && span.Contains(reference.Span.Start) && reference.Database != lang.Localization {
			return winner.Site, true
		}
	}

	return index.Site{}, false
}

// describeSubject returns the scope a condition is about, in words: the title
// of what it names, as Buda for location:buda, a saved scope as written, as
// scope:actor, and any other link in words, as government type.
func describeSubject(ws *workspace.Session, mods *index.Index, context *lang.Context, span jomini.Span, key string) string {
	if site, ok := findValueSite(ws, mods, context, span); ok {
		if title := ws.LookupTitle(mods, site); title != "" {
			return title
		}
	}

	if strings.Contains(key, ":") {
		return key
	}

	return toWords(key)
}

// toWords returns a key in words: its underscores as spaces.
func toWords(key string) string {
	return strings.ReplaceAll(key, "_", " ")
}

// makeEdge returns the edge of one firing: the key that writes it, its
// delay, its title and the blocks around it, outermost first. The list a
// weighted branch is in is no block of its own. If the file cannot be
// walked, the edge has only its ends and its place.
func makeEdge(ws *workspace.Session, mods *index.Index, from, to string, use index.Site) Edge {
	edge := Edge{From: from, To: to, Site: lsp.MakeSite(ws, mods, use)}
	document, statement, ok := walkStatement(ws, mods, use)
	if !ok {
		return edge
	}

	tree := document.Tree
	firing := statement
	for range max(int(mods.Occurrence(use).Firing), 1) - 1 {
		firing = tree.Statements[firing].Parent
	}

	edge.Effect = tree.Unquoted(tree.Statements[firing].Key)
	if titleKey, found := tree.FindChildValue(firing, lang.TitleKey); found {
		text, _, _ := ws.LookupText(mods, titleKey)
		edge.Title = ws.FlattenText(mods, text)
	}

	isReached, isList := false, false
	for block := statement; block != 0 && !document.Contexts[block].Defines; block = tree.Statements[block].Parent {
		isReached = isReached || block == firing
		if isReached && edge.Delay == "" {
			edge.Delay = describeDelay(tree, block)
		}

		weighted := isWeighted(&document.Contexts[block])
		isStep := !isList && (weighted || isReached && block != firing)
		if isStep {
			edge.Steps = append(edge.Steps, describeStep(ws, mods, document, block))
		}

		isList = isStep && weighted
	}

	slices.Reverse(edge.Steps)

	return edge
}

// isWeighted reports whether a statement is a weighted branch: its key is a
// number that is its chance among its siblings.
func isWeighted(context *lang.Context) bool {
	return context.Keyword != nil && context.Keyword.Weighted || context.Field != nil && context.Field.Weighted
}

// describeStep returns one block around a firing in words: a branch, a
// weight, a list, a scope or an option. Any other block says nothing.
func describeStep(ws *workspace.Session, mods *index.Index, document lang.Document, block int32) Step {
	tree, context := document.Tree, &document.Contexts[block]
	current := tree.Statements[block]
	key := tree.Unquoted(current.Key)
	limit := describeLimit(ws, mods, document, block)
	step := Step{Key: key, Block: blockOther, Line: tree.Lines.ToPosition(current.Span.Start).Line + 1}
	switch {
	case isWeighted(context):
		step.Block, step.Key, step.Weight = blockWeight, tree.Unquoted(tree.Statements[current.Parent].Key), key
		for child := range tree.Children(block) {
			if slices.Contains(weightChangers, tree.Text(tree.Statements[child].Key)) {
				step.Weight = key + "±"
			}
		}

		step.Conditions = []Condition{{Text: "weight", Value: step.Weight + " in " + step.Key}}
		if len(limit) > 0 {
			step.Conditions = append(step.Conditions, Condition{Text: "when", Class: lang.KeywordClassConditional, Conditions: limit})
		}

	case context.Keyword != nil && context.Keyword.Class == lang.KeywordClassConditional:
		step.Block = blockBranch
		step.Conditions = []Condition{{Text: toWords(key), Class: lang.KeywordClassConditional, Conditions: limit}}

	case context.Iterates:
		step.Block, step.Conditions = blockList, []Condition{{Text: "for", Value: key}}
		if len(limit) > 0 {
			step.Conditions = append(step.Conditions, Condition{Text: "where", Class: lang.KeywordClassConditional, Conditions: limit})
		}

	case context.Category == lang.CategoryLink:
		step.Block, step.Conditions = blockScope, []Condition{{Text: "for", Value: key}}

	case key == optionKey && document.Contexts[current.Parent].Defines:
		step.Block, step.Conditions = blockOption, []Condition{{Text: "option chosen"}}
		if name, ok := lang.FindTextKey(tree, block, optionName); ok {
			text, _, _ := ws.LookupText(mods, tree.Unquoted(tree.Statements[name].Value))
			step.Conditions[0].Text = fmt.Sprintf("option “%s” chosen", ws.FlattenText(mods, text))
		}
	}

	return step
}

// describeDelay returns the delay a block writes, as "1 day" or "10–30
// days", "" for none.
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
			if text != "1" {
				unit += "s"
			}

			return text + " " + unit
		}
	}

	return ""
}

// listLinkConditions returns the conditions of the block a link is written
// in. It returns nil where it holds always, and for a link written at the
// top of its definition.
func listLinkConditions(ws *workspace.Session, mods *index.Index, link index.Link) []Condition {
	tree, statement, err := ws.FindStatement(mods, link.Use)
	if err != nil {
		return nil
	}

	block := tree.Statements[statement].Parent
	if link.Use.File == link.Source.File && block == mods.Occurrence(link.Source).Statement {
		return nil
	}

	linked := map[int32]bool{statement: true}
	if link.AmountKey != "" {
		amount, _ := tree.FindChild(block, link.AmountKey)
		linked[amount] = true
	}

	return listBlockConditions(ws, mods, tree, block, linked, readReferences(mods, link.Source))
}

func readReferences(mods *index.Index, definition index.Site) map[int32]lang.Reference {
	references := map[int32]lang.Reference{}
	for _, site := range mods.ListReferences(definition) {
		references[mods.Occurrence(site).Statement] = mods.ToReference(site)
	}

	return references
}

// listBlockConditions returns what a CK3 building's block of modifiers, or
// one of its needs, holds under: a condition for each statement that is no
// block, no link, no modifier and none of a need's terms. A block of
// modifiers alone holds always and gives nil.
func listBlockConditions(
	ws *workspace.Session, mods *index.Index, tree *jomini.Tree, block int32, linked map[int32]bool,
	references map[int32]lang.Reference,
) []Condition {
	var conditions []Condition
	for child := range tree.Children(block) {
		key := tree.Text(tree.Statements[child].Key)
		_, isModifier := readModifier(ws, mods, tree, child, Fact{})
		if tree.Statements[child].IsBlock() || linked[child] || isModifier || key == timesKey || key == importsKey {
			continue
		}

		conditions = append(conditions, describeBlockCondition(ws, mods, tree, child, references[child]))
	}

	return conditions
}

// negatingPrefix starts the key of a condition that must not hold, as
// not_parameter.
const negatingPrefix = "not_"

// describeBlockCondition returns one statement of what a block holds under,
// given what the statement refers to. A statement that names nothing and has
// no text is its key and value in words, as "province size 2".
func describeBlockCondition(
	ws *workspace.Session, mods *index.Index, tree *jomini.Tree, statement int32, reference lang.Reference,
) Condition {
	current := tree.Statements[statement]
	key, value := tree.Text(current.Key), tree.Unquoted(current.Value)
	condition := Condition{Negated: strings.HasPrefix(key, negatingPrefix), Line: tree.Lines.ToPosition(current.Span.Start).Line + 1}
	if !slices.Contains(lang.Bools, value) {
		condition.Value = value
	}

	definition, hasDefinition := findNamed(ws, mods, reference)
	text, _, _ := ws.LookupText(mods, value)
	switch granters := listGranters(ws, mods, value); {
	case len(granters) > 0:
		condition.Nodes = granters
	case hasDefinition:
		condition.Nodes = []Node{makeNode(ws, mods, definition)}
	case text != "":
		condition.Title = ws.FlattenText(mods, text)
	default:
		condition.Text, condition.Title = toWords(strings.TrimPrefix(key, negatingPrefix)), toWords(condition.Value)
	}

	return condition
}

// findNamed returns the definition a reference names. A localization key is
// none, and so is a modifier, which a value spelled like one refers to.
func findNamed(ws *workspace.Session, mods *index.Index, reference lang.Reference) (index.Site, bool) {
	if reference.Database == "" || reference.Database == lang.Localization || reference.Database == ws.Schema.ModifierDatabase() {
		return index.Site{}, false
	}

	winner, ok := mods.FindKept(ws.Schema, reference)

	return winner.Site, ok
}

// parameterEnding ends the database of the parameters a CK3 tradition,
// doctrine or heritage switches on.
const parameterEnding = ".parameter"

// listGranters returns the definitions that switch a parameter on, as the
// traditions that grant a culture parameter, each once. One with no title is
// titled by its key in words.
func listGranters(ws *workspace.Session, mods *index.Index, parameter string) []Node {
	var granters []Node
	for _, database := range mods.ListDatabases(parameter) {
		if !strings.HasSuffix(database, parameterEnding) {
			continue
		}

		for _, granted := range mods.Resolve(lang.Reference{Database: database, Name: parameter}) {
			holder, ok := mods.FindDefinition(granted)
			if !ok {
				continue
			}

			node := makeNode(ws, mods, holder)
			node.Title = cmp.Or(node.Title, toWords(node.Name))
			if !slices.ContainsFunc(granters, func(other Node) bool { return other.ID == node.ID }) {
				granters = append(granters, node)
			}
		}
	}

	return granters
}

func isSameCondition(first, second Condition) bool {
	return first.Text == second.Text && first.Value == second.Value && first.Negated == second.Negated
}
