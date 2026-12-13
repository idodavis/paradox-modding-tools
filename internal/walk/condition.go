package walk

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/schema"
)

// condition.go says in words what the game says in its own way: script as conditions, the texts a
// key shows by condition, a definition's title, a number, a modifier and a date.

// A Workspace is what the words ask of the open workspace, which walk does not keep: a
// localization's text, in the workspace's language and else in English, and the copy of a
// definition the game keeps among the workspace's mods.
type Workspace interface {
	// LookupLocalization returns the text of a localization key, and false where none is read.
	LookupLocalization(key string) (string, bool)

	// LookupWinner returns the statement of the copy of a definition the game keeps, by its
	// database and key, and false where none is kept or its file cannot be read.
	LookupWinner(database, key string) (*jomini.Tree, int32, bool)
}

// A Condition is one thing that must hold, in words: a statement of a block of triggers, with the
// statements of its block under it, or a data call a GUI file writes as one. Its parts are kept
// apart, so that a sentence can press each.
type Condition struct {
	// Prefix is the word said before the rest: "not" for a condition that must be false, and
	// "with", "without" or "with none of" for definitions that grant what is checked.
	// FillConditions sets it.
	Prefix string `json:"prefix,omitempty"`

	// Subject is what the condition is about, said first: what a key that leads to a scope names,
	// as Buda for location:buda, or what exists must name. It is "" for none.
	Subject string `json:"subject,omitempty"`

	// Text is the key and its operator in words, as "has trait" or "opinion more than".
	Text string `json:"text,omitempty"`

	// Value is the value as written, and "" for a block, a yes or a no, and a value that became the
	// subject. Scope is whether it names a scope, as root.faith and scope:actor do.
	Value string `json:"value,omitempty"`
	Scope bool   `json:"scope,omitempty"`

	// References are the definitions the value names, none where it names a scope.
	References []Reference `json:"references,omitempty"`

	// Negated is whether the condition itself must be false. Refused is whether what it checks
	// must be false, counting its own negation and each block around it that negates;
	// FillConditions sets it.
	Negated bool `json:"negated,omitempty"`
	Refused bool `json:"refused,omitempty"`

	// KeywordClass is how a block holds the conditions under it: logical joins them, conditional
	// checks them only where it holds, and list checks them on each item of a list. It is "" for a
	// condition with no block.
	KeywordClass schema.KeywordClass `json:"keywordClass,omitempty"`

	// Line is the line the condition is written on, from 1, and 0 for one no line writes.
	Line int `json:"line,omitempty"`

	Conditions []Condition `json:"conditions,omitempty"`

	// DataCall is what a data call's condition asks about: the data call with the value it asks
	// emptied. It is nil for a condition of script.
	DataCall *jomini.DataCall `json:"-"`
}

// FillConditions sets the words around each condition and the conditions under it, from what each
// says and the blocks around it. Conditions put together from others are filled again as a whole.
func FillConditions(conditions []Condition) {
	fillConditions(conditions, false)
}

// fillConditions fills the conditions of one block, given whether the blocks around them make
// what they check refused.
func fillConditions(conditions []Condition, refused bool) {
	for position := range conditions {
		condition := &conditions[position]
		condition.Refused = refused != condition.Negated
		condition.Prefix = condition.describePrefix()
		fillConditions(condition.Conditions, condition.Refused)
	}
}

func (c *Condition) describePrefix() string {
	switch {
	case c.isHaving() && !c.Refused:
		return "with"
	case c.isHaving() && len(c.References) > 1:
		return "with none of"
	case c.isHaving():
		return "without"
	case c.Negated && c.KeywordClass == "":
		return "not"
	}

	return ""
}

// isHaving reports whether the condition is the definitions that grant what is checked, as the
// traditions that grant a culture parameter, with no words of their own.
func (c *Condition) isHaving() bool {
	return c.Text == "" && len(c.References) > 0 && c.KeywordClass == ""
}

// DescribeGate returns the words for what holds a thing back until filled conditions hold, from
// the first: "only with", "only without" or "only with none of" for definitions that grant what is
// checked, else "only if", or "only if not" where it must be false.
func DescribeGate(conditions []Condition) string {
	switch {
	case len(conditions) > 0 && conditions[0].isHaving():
		return "only " + conditions[0].Prefix
	case len(conditions) > 0 && conditions[0].Refused:
		return "only if not"
	}

	return "only if"
}

// DescribeTrigger returns the conditions a definition holds under, as DescribeLimit finds them,
// under "must be true" and "must be false". A heading with none under it is left out.
func DescribeTrigger(gameSchema *schema.Schema, workspace Workspace, document *Document, statement int32) []Condition {
	var required, refused []Condition
	for _, condition := range DescribeLimit(gameSchema, workspace, document, statement) {
		if condition.Negated && condition.KeywordClass == "" {
			condition.Negated = false
			refused = append(refused, condition)

			continue
		}

		required = append(required, condition)
	}

	headings := []Condition{
		{Text: "must be true", KeywordClass: schema.KeywordClassLogical, Conditions: required},
		{Text: "must be false", KeywordClass: schema.KeywordClassLogical, Negated: true, Conditions: refused},
	}
	headings = slices.DeleteFunc(headings, func(heading Condition) bool { return len(heading.Conditions) == 0 })
	FillConditions(headings)

	return headings
}

// DescribeLimit returns the conditions a block runs what it holds under: those of its limit, else
// those of its trigger. It returns nil for a block with neither.
func DescribeLimit(gameSchema *schema.Schema, workspace Workspace, document *Document, block int32) []Condition {
	limit, ok := document.Tree.FindChild(block, schema.LimitKey)
	if !ok {
		limit, ok = document.Tree.FindChild(block, schema.TriggerKey)
	}

	if !ok {
		return nil
	}

	return DescribeConditions(gameSchema, workspace, document, limit)
}

// DescribeConditions returns the statements of a block of triggers in words, filled.
func DescribeConditions(gameSchema *schema.Schema, workspace Workspace, document *Document, block int32) []Condition {
	var conditions []Condition
	for child := range document.Tree.Children(block) {
		conditions = append(conditions, describeCondition(gameSchema, workspace, document, child))
	}

	FillConditions(conditions)

	return conditions
}

// tooltipKeys are the triggers that show a text of their own in place of the conditions they hold,
// as the three games' triggers.log list them.
var tooltipKeys = []string{"custom_tooltip", "custom_description"}

// describeCondition returns one statement of a block of triggers in words: its block as the
// conditions under it, or as the arguments of a call, then its key and value.
func describeCondition(gameSchema *schema.Schema, workspace Workspace, document *Document, statement int32) Condition {
	tree, context := document.Tree, &document.Contexts[statement]
	current := tree.Statements[statement]
	key := tree.Unquoted(current.Key)
	condition := Condition{Line: findLine(tree, statement)}
	if slices.Contains(tooltipKeys, key) {
		return describeTooltip(gameSchema, workspace, tree, statement, condition)
	}

	// a list's key is said by the keyword it starts with, as any_vassal by any_*
	var keyword schema.Keyword
	switch {
	case context.Iterates:
		keyword, _ = schema.MatchListIterator(key)
	case context.Keyword != nil:
		keyword = *context.Keyword
	}

	switch {
	case current.IsBlock() && context.Category == CategoryCall:
		condition.Value = describeArguments(tree, statement)
	case current.IsBlock():
		condition.KeywordClass = keyword.KeywordClass
		condition.Conditions = DescribeConditions(gameSchema, workspace, document, statement)
	}

	return describeKey(gameSchema, workspace, document, statement, keyword, condition)
}

// scriptOperator is an operator as script writes it.
type scriptOperator string

// operatorPhrases are the operators in the words of a condition, which are PMT's. An equals sign
// says nothing after a key that leads to no scope.
var operatorPhrases = map[scriptOperator]string{
	"=": "is", "==": "is", "!=": "is not", ">": "more than", ">=": "at least", "<": "less than", "<=": "at most",
	"?=": "is, if it exists",
}

// describeKey returns a condition with its statement's key and value in words, given the keyword
// the key is. A block around one condition folds into it: NOT = { is_adult = yes } is one negated
// condition, and an event target around one becomes its subject.
func describeKey(
	gameSchema *schema.Schema, workspace Workspace, document *Document, statement int32, keyword schema.Keyword,
	condition Condition,
) Condition {
	// existsKey is the trigger whose value is what must exist.
	const existsKey = "exists"

	tree, context := document.Tree, &document.Contexts[statement]
	current := tree.Statements[statement]
	key, value := tree.Unquoted(current.Key), tree.Unquoted(current.Value)
	phrase := operatorPhrases[scriptOperator(tree.TextAt(current.Operator))]
	isEventTarget := context.Category == CategoryEventTarget || context.Category == CategoryParameter
	switch {
	case keyword.Phrase != "":
		named := strings.TrimPrefix(key, strings.TrimSuffix(keyword.Key, "*"))
		condition.Text = strings.Replace(keyword.Phrase, "%s", schema.ToPhrase(named), 1)
		condition.Negated = keyword.Negates
		condition = foldNegation(condition)

	case isEventTarget && len(condition.Conditions) == 1 && condition.Conditions[0].Subject == "":
		subject := describeSubject(gameSchema, workspace, context, current.Key, key)
		condition = condition.Conditions[0]
		condition.Subject, condition.Text = subject, strings.TrimPrefix(condition.Text, schema.ToPhrase(key)+" ")

	case isEventTarget:
		condition.Subject, condition.Value = describeSubject(gameSchema, workspace, context, current.Key, key), value
		if !current.IsBlock() {
			condition.Text = phrase
		}

	case key == existsKey:
		condition.Subject, condition.Text = value, existsKey

	default:
		condition.Text = schema.ToPhrase(key)
		if phrase != operatorPhrases["="] {
			condition.Text += " " + phrase
		}

		condition.Negated = value == schema.No
		if value != "" && !schema.IsBoolean(value) {
			condition.Value = value
		}
	}

	if condition.Value == value && value != "" {
		condition.Scope = namesScope(context, current.Value)
		if !condition.Scope {
			condition.References = findSpanReferences(context, current.Value)
		}
	}

	return condition
}

// foldNegation returns a condition whose keyword negates the one condition under it as that
// condition negated, and any other condition as it is.
func foldNegation(condition Condition) Condition {
	if !condition.Negated || len(condition.Conditions) != 1 {
		return condition
	}

	folded := condition.Conditions[0]
	folded.Negated = !folded.Negated

	return folded
}

// describeTooltip returns a custom tooltip as the text the game shows for it, else as its key in
// words with the localization key it names.
func describeTooltip(gameSchema *schema.Schema, workspace Workspace, tree *jomini.Tree, statement int32, condition Condition) Condition {
	current := tree.Statements[statement]
	textKey := tree.Unquoted(current.Value)
	if current.IsBlock() {
		textKey, _ = tree.FindChildValue(statement, schema.TextKey)
	}

	if text, ok := workspace.LookupLocalization(textKey); ok {
		condition.Text = DescribeText(gameSchema, workspace, text, nil)

		return condition
	}

	condition.Text, condition.Value = schema.ToPhrase(tree.Unquoted(current.Key)), textKey

	return condition
}

// describeArguments returns the arguments a call of a scripted trigger gives, as written:
// "CHARACTER = prev".
func describeArguments(tree *jomini.Tree, statement int32) string {
	var arguments []string
	for child := range tree.Children(statement) {
		argument := tree.Statements[child]
		arguments = append(arguments, tree.TextAt(argument.Key)+" = "+tree.TextAt(argument.Value))
	}

	return strings.Join(arguments, ", ")
}

// describeSubject returns what a key that leads to a scope is about: the title of the definition it
// names, as Buda for location:buda, else a key with a colon as written, as scope:actor, else the
// key in words.
func describeSubject(gameSchema *schema.Schema, workspace Workspace, context *Context, span jomini.Span, key string) string {
	for _, reference := range findSpanReferences(context, span) {
		if _, _, ok := workspace.LookupWinner(reference.Database, reference.Key); !ok {
			continue
		}

		if title := DescribeDefinitionText(gameSchema, workspace, reference.Database, reference.Key, schema.TitleKey); title != "" {
			return title
		}
	}

	if strings.Contains(key, ":") {
		return key
	}

	return schema.ToPhrase(key)
}

// namesScope reports whether a statement's value names a scope: an event target, as root.faith, or
// a saved scope, as scope:actor or the x of save_scope_as = x.
func namesScope(context *Context, span jomini.Span) bool {
	isSaved := context.Defines && context.Copy != nil && context.Copy.Database == schema.SavedScopes &&
		span.Contains(context.Copy.Span.Start)

	return context.ValueCategory == CategoryEventTarget || isSaved ||
		slices.ContainsFunc(context.References, func(reference Reference) bool {
			return reference.Database == schema.SavedScopes && span.Contains(reference.Span.Start)
		})
}

// findSpanReferences returns the references a statement makes inside a span of it, but to
// localization keys, which name no definition.
func findSpanReferences(context *Context, span jomini.Span) []Reference {
	var references []Reference
	for _, reference := range context.References {
		if span.Contains(reference.Span.Start) && reference.Database != schema.Localization {
			references = append(references, reference)
		}
	}

	return references
}

// weightChangers are the blocks inside a weighted branch that change its weight while the game
// runs: the weight keywords of keywords that hold conditions.
var weightChangers = []string{"modifier", "opinion_modifier", "compare_modifier", "compatibility_modifier"}

// DescribeBlock returns in words what a block runs what it holds under: a branch, as if, with its
// conditions; a weighted branch, "weight 10 in random_list", with ± where a block inside changes
// the weight while the game runs, and when it counts; a list, "for every_vassal", and where it
// looks; an event target, "for father"; and an event's option, "option “Accept” chosen". It returns
// nil for any other block.
func DescribeBlock(gameSchema *schema.Schema, workspace Workspace, document *Document, block int32) []Condition {
	// The key of an event's option, and the key of the option's text.
	const (
		optionKey  = "option"
		optionName = "name"
	)

	tree, context := document.Tree, &document.Contexts[block]
	current := tree.Statements[block]
	key := tree.Unquoted(current.Key)
	limit := DescribeLimit(gameSchema, workspace, document, block)
	isWeighted := context.Keyword != nil && context.Keyword.Weighted || context.Field != nil && context.Field.Weighted

	var conditions []Condition
	limitPhrase := ""
	switch {
	case isWeighted:
		weight := key
		for child := range tree.Children(block) {
			if slices.Contains(weightChangers, tree.TextAt(tree.Statements[child].Key)) {
				weight = key + "±"
			}
		}

		list := tree.Unquoted(tree.Statements[current.Parent].Key)
		conditions, limitPhrase = []Condition{{Text: "weight", Value: weight + " in " + list}}, "when"

	case context.Keyword != nil && context.Keyword.KeywordClass == schema.KeywordClassConditional:
		conditions = []Condition{{Text: schema.ToPhrase(key), KeywordClass: schema.KeywordClassConditional, Conditions: limit}}

	case context.Iterates:
		conditions, limitPhrase = []Condition{{Text: "for", Value: key}}, "where"

	case context.Category == CategoryEventTarget:
		conditions = []Condition{{Text: "for", Value: key}}

	case key == optionKey && document.Contexts[current.Parent].Defines:
		conditions = []Condition{{Text: "option chosen"}}
		if name, ok := FindTextKey(tree, block, optionName); ok {
			if text, ok := workspace.LookupLocalization(tree.Unquoted(tree.Statements[name].Value)); ok {
				conditions[0].Text = fmt.Sprintf("option “%s” chosen", DescribeText(gameSchema, workspace, text, nil))
			}
		}
	}

	if limitPhrase != "" && len(limit) > 0 {
		conditions = append(conditions, Condition{Text: limitPhrase, KeywordClass: schema.KeywordClassConditional, Conditions: limit})
	}

	FillConditions(conditions)

	return conditions
}

// delayUnits are the keys a block writes a delay in, as days = 3 or days = { 10 30 }, as the three
// games' effects.log write them.
var delayUnits = []string{"days", "weeks", "months", "years"}

// DescribeDelay returns the delay a block writes for what it fires, in its own block or in a delay
// block: "1 day", "10–30 days". It returns "" for none.
func DescribeDelay(tree *jomini.Tree, block int32) string {
	holders := []int32{block}
	if delay, ok := tree.FindChild(block, "delay"); ok {
		holders = append(holders, delay)
	}

	for _, holder := range holders {
		for child := range tree.Children(holder) {
			current := tree.Statements[child]
			unit := tree.TextAt(current.Key)
			if !slices.Contains(delayUnits, unit) {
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
			if text == "1" {
				unit = strings.TrimSuffix(unit, "s")
			}

			return text + " " + unit
		}
	}

	return ""
}

// A Variant is one text a key can show: its localization key, where it is written, and the
// conditions it shows under, none for a text that always shows.
type Variant struct {
	Key  string      `json:"key"`
	Line int         `json:"line"`
	When []Condition `json:"when,omitempty"`
}

// A VariantGroup is one piece of what a key shows: one text, or a block that picks one of the
// texts inside it.
type VariantGroup struct {
	// Description is how the block picks, in the game's words, and Conjunction the word said
	// between its texts. Both are "" for one text.
	Description string `json:"description,omitempty"`
	Conjunction string `json:"conjunction,omitempty"`

	Variants []Variant `json:"variants"`
}

// A textPick is a keyword of a block that picks one of the texts inside it, with the word said
// between those texts.
type textPick struct{ Key, Conjunction string }

// textPicks are the keywords whose rows in keywords pick a text.
var textPicks = []textPick{{Key: "first_valid", Conjunction: "or else"}, {Key: "random_valid", Conjunction: "or"}}

// ListVariants returns what a key of a definition shows, in the order the game writes it: the text
// its value names, each text of its block under the conditions it shows under, and each block that
// picks one of its texts. A block may hold another, as CK3 writes an option's
// name = { text = { first_valid = { … } } }.
func ListVariants(gameSchema *schema.Schema, workspace Workspace, document *Document, statement int32) []VariantGroup {
	// triggeredText is a text shown where its trigger holds.
	const triggeredText = "triggered_desc"

	tree := document.Tree
	if !tree.Statements[statement].IsBlock() {
		return []VariantGroup{{Variants: []Variant{makeVariant(tree, statement, nil)}}}
	}

	var groups []VariantGroup
	for child := range tree.Children(statement) {
		key := tree.TextAt(tree.Statements[child].Key)
		isText := key == schema.DescriptionKey || key == schema.TextKey
		pick := slices.IndexFunc(textPicks, func(picking textPick) bool { return picking.Key == key })
		switch {
		case pick >= 0:
			variantGroup := VariantGroup{Conjunction: textPicks[pick].Conjunction}
			if keyword := document.Contexts[child].Keyword; keyword != nil {
				variantGroup.Description = keyword.Description
			}

			for _, inner := range ListVariants(gameSchema, workspace, document, child) {
				variantGroup.Variants = append(variantGroup.Variants, inner.Variants...)
			}

			groups = append(groups, variantGroup)

		case tree.Statements[child].IsBlock() && (isText || key == triggeredText):
			when := DescribeLimit(gameSchema, workspace, document, child)
			groups = append(groups, holdUnder(ListVariants(gameSchema, workspace, document, child), when)...)

		case isText:
			variant := makeVariant(tree, child, DescribeLimit(gameSchema, workspace, document, statement))
			groups = append(groups, VariantGroup{Variants: []Variant{variant}})
		}
	}

	return groups
}

func makeVariant(tree *jomini.Tree, statement int32, when []Condition) Variant {
	return Variant{Key: tree.Unquoted(tree.Statements[statement].Value), Line: findLine(tree, statement), When: when}
}

// holdUnder returns groups whose texts with no conditions of their own show under the given ones,
// those of the block around them.
func holdUnder(groups []VariantGroup, when []Condition) []VariantGroup {
	for _, group := range groups {
		for position := range group.Variants {
			if group.Variants[position].When == nil {
				group.Variants[position].When = when
			}
		}
	}

	return groups
}

// DescribeDefinitionText returns a definition's title or description as the one line a player
// reads, as textKey says, TitleKey or DescriptionKey: the text of the localization key its block
// writes for it, else of the first key the game builds from its key. It returns "" where there is
// none, and where the text is nothing but what the running game fills in.
func DescribeDefinitionText(gameSchema *schema.Schema, workspace Workspace, database, key, textKey string) string {
	line := DescribeText(gameSchema, workspace, lookupDefinitionText(gameSchema, workspace, database, key, textKey), nil)
	written := line
	for {
		before, rest, opens := strings.Cut(written, "[")
		_, after, closes := strings.Cut(rest, "]")
		if !opens || !closes {
			break
		}

		written = before + after
	}

	if strings.Trim(written, standInMark+" ") == "" {
		return ""
	}

	return line
}

// lookupDefinitionText returns the text of a definition's title or description as written, as
// DescribeDefinitionText finds it, and "" where there is none.
func lookupDefinitionText(gameSchema *schema.Schema, workspace Workspace, database, key, textKey string) string {
	if tree, statement, ok := workspace.LookupWinner(database, key); ok {
		if written, ok := FindTextKey(tree, statement, textKey); ok {
			if text, ok := workspace.LookupLocalization(tree.Unquoted(tree.Statements[written].Value)); ok {
				return text
			}
		}
	}

	dialect, _ := schema.LookupDialect(gameSchema.Game)
	for _, builtKey := range dialect.ListTextKeys(database, key, textKey) {
		if text, ok := workspace.LookupLocalization(builtKey); ok {
			return text
		}
	}

	return ""
}

// A NumberStyle is how the game shows a number. A number of no style of its own is shown with
// PlainDecimals.
type NumberStyle struct {
	// Decimals is the most decimals shown. A number they would round to 0 keeps every decimal.
	Decimals int

	// Percent is whether the number is a share, shown times 100 with a %.
	Percent bool

	// Signed is whether a number above 0 shows a +.
	Signed bool

	// Suffix is the text shown after the number, as % after one the game writes in percent.
	Suffix string
}

// PlainDecimals is the most decimals PMT shows of a number the game gives no style.
const PlainDecimals = 2

// DescribeNumber returns a number as the game shows it in a style, with a comma between each three
// digits of its whole part: 4,500, 0.25 or +25%.
func DescribeNumber(number float64, style NumberStyle) string {
	if style.Percent {
		number, style.Suffix = number*100, "%"+style.Suffix
	}

	text := strconv.FormatFloat(number, 'f', style.Decimals, 64)
	if rounded, _ := strconv.ParseFloat(text, 64); rounded == 0 && number != 0 {
		text = strconv.FormatFloat(number, 'f', -1, 64)
	}

	if strings.Contains(text, ".") {
		text = strings.TrimRight(strings.TrimRight(text, "0"), ".")
	}

	sign := ""
	if style.Signed && number > 0 {
		sign = "+"
	}

	if strings.HasPrefix(text, "-") {
		sign, text = "-", text[1:]
	}

	whole, decimals, hasDecimals := strings.Cut(text, ".")
	for position := len(whole) - 3; position > 0; position -= 3 {
		whole = whole[:position] + "," + whole[position:]
	}

	if hasDecimals {
		whole += "." + decimals
	}

	return sign + whole + style.Suffix
}

// ParseNumberStyle returns the style a data call's suffix asks, as 2% in [GetValue|2%]: a digit is
// the decimals, % a % after the number, and = a + before one above 0.
func ParseNumberStyle(suffix string) NumberStyle {
	style := NumberStyle{Signed: strings.Contains(suffix, "=")}
	if position := strings.IndexAny(suffix, "0123456789"); position >= 0 {
		style.Decimals = int(suffix[position] - '0')
	}

	if strings.Contains(suffix, "%") {
		style.Suffix = "%"
	}

	return style
}

// A Tone is whether a value is good or bad for whoever has it. The zero Tone is neither.
type Tone string

// The tones.
const (
	ToneGain Tone = "gain"
	ToneLoss Tone = "loss"
)

// DescribeModifier returns a modifier's value as the game shows it, by the format the game writes
// for the modifier's key, and whether the value is a gain or a loss. A modifier of no format is
// shown with PlainDecimals and no tone.
func DescribeModifier(gameSchema *schema.Schema, workspace Workspace, key string, number float64) (string, Tone) {
	// The keys of a modifier's format, as CK3's common/modifier_definition_formats and Vic3's and
	// EU5's common/modifier_type_definitions write them.
	const (
		decimalsKey       = "decimals"
		percentKey        = "percent"
		alreadyPercentKey = "already_percent"
		noSignKey         = "no_difference_sign"
		suffixKey         = "suffix"
		colorKey          = "color"
	)

	tree, statement, ok := workspace.LookupWinner(gameSchema.ModifierDatabase(), key)
	if !ok {
		return DescribeNumber(number, NumberStyle{Decimals: PlainDecimals}), ""
	}

	findValue := func(formatKey string) string {
		value, _ := tree.FindChildValue(statement, formatKey)

		return value
	}

	style := NumberStyle{Decimals: PlainDecimals, Percent: findValue(percentKey) == schema.Yes, Signed: findValue(noSignKey) != schema.Yes}
	if decimals, err := strconv.Atoi(findValue(decimalsKey)); err == nil {
		style.Decimals = decimals
	}

	if findValue(alreadyPercentKey) == schema.Yes {
		style.Suffix = "%"
	}

	// a suffix that holds markup is a text no number reads well beside
	if suffix, _ := workspace.LookupLocalization(findValue(suffixKey)); !strings.ContainsAny(suffix, "[#@$") {
		style.Suffix += suffix
	}

	color := findValue(colorKey)
	tone := ToneGain
	if (number < 0) != (color == "bad") {
		tone = ToneLoss
	}

	if number == 0 || color == "neutral" {
		tone = ""
	}

	return DescribeNumber(number, style), tone
}

// DescribeModifierTitle returns a modifier's name as the one line a player reads: the text its
// format's prefix key names, without that key's ending, else its title as DescribeDefinitionText
// finds it. It returns "" where no text names the modifier.
func DescribeModifierTitle(gameSchema *schema.Schema, workspace Workspace, key string) string {
	database := gameSchema.ModifierDatabase()
	if tree, statement, ok := workspace.LookupWinner(database, key); ok {
		prefix, _ := tree.FindChildValue(statement, schema.ModifierPrefix)
		text, _ := workspace.LookupLocalization(strings.TrimSuffix(prefix, schema.ModifierPrefixEnding))
		if title := DescribeText(gameSchema, workspace, text, nil); title != "" {
			return title
		}
	}

	return DescribeDefinitionText(gameSchema, workspace, database, key, schema.TitleKey)
}

// DescribeDays returns a time the game writes in days as whole years where it makes them, else
// whole months, else days, as the games count months of 30 days and years of 365: "2 years",
// "1 month", "45 days".
func DescribeDays(days float64) string {
	const (
		monthDays = 30
		yearDays  = 365
	)

	count, unit := days, "day"
	switch whole := int(days); {
	case days == float64(whole) && whole > 0 && whole%yearDays == 0:
		count, unit = days/yearDays, "year"
	case days == float64(whole) && whole > 0 && whole%monthDays == 0:
		count, unit = days/monthDays, "month"
	}

	if count != 1 {
		unit = schema.ToPlural(unit)
	}

	return DescribeNumber(count, NumberStyle{Decimals: PlainDecimals}) + " " + unit
}

// A Calendar is how a mod counts years and names months, for a date said in words. The zero
// Calendar is the game's own.
type Calendar struct {
	Eras []Era `json:"eras"`

	// Months are twelve names, January's first, or none for the game's own.
	Months []string `json:"months,omitempty"`
}

// An Era is a name a mod's calendar gives the years from one year on, as AD.
type Era struct {
	Name string `json:"name"`
	Year int    `json:"year"`
}

// DescribeDate returns a date in words, as the game says one in the workspace's language and in a
// mod's calendar: "15 September, 1066 AD". A month the calendar does not name is the game's, as
// CW_DATE_September names it. The latest era that has begun follows the year, and a day not
// written is left out.
func DescribeDate(gameSchema *schema.Schema, workspace Workspace, date jomini.GameDate, calendar Calendar) string {
	// dateText is how the three games say a date, DATE_FORMATTING_LONG in each one's English
	// localization, for a workspace whose language has no such text.
	const (
		dateKey     = "DATE_FORMATTING_LONG"
		dateText    = "$DAY$ $MONTH$, $YEAR$"
		monthPrefix = "CW_DATE_"
	)

	values := map[string]string{"DAY": "", "MONTH": "", "YEAR": strconv.Itoa(date.Year)}
	if date.Day > 0 {
		values["DAY"] = strconv.Itoa(date.Day)
	}

	if date.Month >= 1 && date.Month <= 12 {
		month := time.Month(date.Month).String()
		if text, ok := workspace.LookupLocalization(monthPrefix + month); ok {
			month = text
		}

		if len(calendar.Months) == 12 {
			month = calendar.Months[date.Month-1]
		}

		values["MONTH"] = month
	}

	text, ok := workspace.LookupLocalization(dateKey)
	if !ok {
		text = dateText
	}

	eraName, start := "", math.MinInt
	for _, era := range calendar.Eras {
		if era.Year <= date.Year && era.Year > start {
			eraName, start = era.Name, era.Year
		}
	}

	return strings.TrimSpace(DescribeText(gameSchema, workspace, text, values) + " " + eraName)
}

// romans are the Roman numerals of a number's tens and of its ones, up to 59.
var romans = [2][]string{
	{"", "X", "XX", "XXX", "XL", "L"},
	{"", "I", "II", "III", "IV", "V", "VI", "VII", "VIII", "IX"},
}

// ToRoman returns a number as a Roman numeral, as IV for 4, the way the games number a level. A
// number below 1 or past 59 is written in digits.
func ToRoman(number int) string {
	if number <= 0 || number >= 60 {
		return strconv.Itoa(number)
	}

	return romans[0][number/10] + romans[1][number%10]
}

// findLine returns the line a statement starts on, from 1.
func findLine(tree *jomini.Tree, statement int32) int {
	return tree.Lines.ToTextPosition(tree.Statements[statement].Span.Start).Line + 1
}
