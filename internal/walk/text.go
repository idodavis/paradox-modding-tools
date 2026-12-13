package walk

import (
	"hash/fnv"
	"slices"
	"strings"

	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/schema"
)

// text.go says what a data call shows, in words, as a sample and as a condition, and so a
// localization's text as the one line a player reads, which is mostly its data calls said.

// DescribeDataCallStep returns a step of a data call in words, without the Get or Access it starts
// with or the endings that only turn a tooltip or an icon on or off, and with its quoted arguments
// after it: "relation lover" for GetRelation('lover'). A step whose arguments are keys reads as the
// last of them: "daughter son" for Custom('GetDaughterSon').
func DescribeDataCallStep(step jomini.DataCallStep) string {
	var quoted []string
	for _, argument := range step.Arguments {
		if argument.Quoted && argument.Text != "" {
			quoted = append(quoted, argument.Text)
		}
	}

	if _, hasRow := schema.LookupArgumentDatabases(step.Text); hasRow && len(quoted) > 0 {
		return schema.ToPhrase(schema.TrimGetter(quoted[len(quoted)-1]))
	}

	return strings.Join(slices.Concat([]string{schema.ToPhrase(schema.TrimGetter(schema.TrimEndings(step.Text)))}, quoted), " ")
}

// A DataCallOutput is what a data call writes into a text.
type DataCallOutput string

// The outputs of a data call.
const (
	OutputNumber DataCallOutput = "number"
	OutputDate   DataCallOutput = "date"
	OutputText   DataCallOutput = "text"
)

// numberTypes are the data types a data function returns that it writes as a number, as the three
// games' data_types dumps name them.
var numberTypes = []string{
	"int8", "int16", "int32", "int64", "uint8", "uint16", "uint32", "uint64", "CFixedPoint", "float", "double",
}

// SampleDataCall returns a sample of what a data call writes into a text, for a picture of what
// only the running game fills in, and what the data call writes: a number, in the style its suffix
// asks; a date, said as the game says one; or words, whose sample is "" and left to the picture,
// since how many it shows depends on where. The data call's text picks the sample, so one data
// call always shows the same. A data function writes a date where it returns a CString and its key
// ends in Date or DateString: no data call returns the dumps' Date type.
func SampleDataCall(
	gameSchema *schema.Schema, workspace Workspace, dataCall jomini.DataCall, baseType string,
) (string, DataCallOutput) {
	hash := fnv.New32a()
	for _, step := range dataCall.Steps {
		hash.Write([]byte(step.Text)) // a hash's Write never returns an error
		for _, argument := range step.Arguments {
			hash.Write([]byte(argument.Text))
		}
	}

	seed := hash.Sum32()
	expanded, _ := gameSchema.ResolveMacro(dataCall, baseType)
	steps := gameSchema.ResolveDataCall(expanded, baseType)
	var function schema.DataFunction
	if len(steps) > 0 && steps[len(steps)-1].Function != nil {
		function = *steps[len(steps)-1].Function
	}

	isDate := strings.HasSuffix(function.Key, "Date") || strings.HasSuffix(function.Key, "DateString")
	switch {
	case slices.Contains(numberTypes, function.Returns):
		return DescribeNumber(1+float64(seed%9900)/100, ParseNumberStyle(dataCall.Suffix)), OutputNumber

	case function.Returns == "CString" && isDate:
		date := jomini.GameDate{Year: 1000 + int(seed%900), Month: 1 + int(seed%12), Day: 1 + int(seed%28)}

		return DescribeDate(gameSchema, workspace, date, Calendar{}), OutputDate
	}

	return "", OutputText
}

// The data type of the GUI's own variables, and its data functions, each of which takes the
// variable's key first: Exists holds while the variable is set, HasValue while it is set to the
// value, and NotExistOrHasValue while it is unset or set to the value.
const (
	variableSystem       = "VariableSystem"
	variableExists       = "Exists"
	variableHasValue     = "HasValue"
	variableUnsetOrValue = "NotExistOrHasValue"
)

// ToCondition returns a data call read as a condition, as a GUI file writes visible = "[…]". And,
// Or, Not and Nor join the conditions they are given and are said as the keywords of their keys
// are. Any other data call is a fact, whose Value is the value it asks, the last of its last
// step's quoted arguments but a GUI variable's key, and whose DataCall is what it asks about: the
// data call with that value emptied. A data binding is written out first, and a variable unset or
// set to a value is the two facts it joins.
func ToCondition(gameSchema *schema.Schema, dataCall jomini.DataCall, baseType string) Condition {
	condition := toCondition(gameSchema, dataCall, baseType)
	conditions := []Condition{condition}
	FillConditions(conditions)

	return conditions[0]
}

func toCondition(gameSchema *schema.Schema, dataCall jomini.DataCall, baseType string) Condition {
	dataCall, _ = gameSchema.ResolveMacro(dataCall, baseType)
	if len(dataCall.Steps) == 0 {
		return Condition{}
	}

	dataCall = expandVariableQuery(dataCall)
	keyword, isJoin := schema.FindJoinKeyword(dataCall.Steps[0])
	if len(dataCall.Steps) > 1 || !isJoin {
		return makeFact(gameSchema, dataCall, baseType)
	}

	condition := Condition{Text: keyword.Phrase, Negated: keyword.Negates, KeywordClass: schema.KeywordClassLogical}
	for _, argument := range dataCall.Steps[0].Arguments {
		if argument.DataCall != nil {
			condition.Conditions = append(condition.Conditions, toCondition(gameSchema, *argument.DataCall, baseType))
		}
	}

	return foldNegation(condition)
}

// expandVariableQuery returns NotExistOrHasValue('x', 'v') as the data calls it stands for,
// Or(Not(Exists('x')), HasValue('x', 'v')) on the same variables, and any other data call as it
// is.
func expandVariableQuery(dataCall jomini.DataCall) jomini.DataCall {
	last := len(dataCall.Steps) - 1
	quoted := slices.DeleteFunc(slices.Clone(dataCall.Steps[last].Arguments), func(argument jomini.DataCallArgument) bool {
		return !argument.Quoted
	})
	if last < 1 || dataCall.Steps[last].Text != variableUnsetOrValue || len(quoted) != 2 {
		return dataCall
	}

	variables := dataCall.Steps[:last]
	exists := jomini.DataCall{Steps: slices.Concat(variables, []jomini.DataCallStep{{Text: variableExists, Arguments: quoted[:1]}})}
	hasValue := jomini.DataCall{Steps: slices.Concat(variables, []jomini.DataCallStep{{Text: variableHasValue, Arguments: quoted}})}
	unset := jomini.DataCall{Steps: []jomini.DataCallStep{{Text: "Not", Arguments: []jomini.DataCallArgument{{DataCall: &exists}}}}}

	return jomini.DataCall{Steps: []jomini.DataCallStep{{
		Text: "Or", Arguments: []jomini.DataCallArgument{{DataCall: &unset}, {DataCall: &hasValue}},
	}}}
}

// makeFact returns a data call that joins no conditions as the fact it asks, as ToCondition says
// one, with what it asks about and the value in words.
func makeFact(gameSchema *schema.Schema, dataCall jomini.DataCall, baseType string) Condition {
	last := len(dataCall.Steps) - 1
	firstAsked := 0
	before := gameSchema.ResolveDataCall(jomini.DataCall{Steps: dataCall.Steps[:last]}, baseType)
	if len(before) > 0 && before[len(before)-1].DataType == variableSystem {
		firstAsked = 1
	}

	asked := -1
	for position, argument := range dataCall.Steps[last].Arguments {
		if argument.Quoted && position >= firstAsked {
			asked = position
		}
	}

	condition := Condition{DataCall: &dataCall}
	if asked >= 0 {
		emptied := dataCall
		emptied.Steps = slices.Clone(dataCall.Steps)
		emptied.Steps[last].Arguments = slices.Clone(dataCall.Steps[last].Arguments)
		emptied.Steps[last].Arguments[asked].Text = ""
		condition.DataCall, condition.Value = &emptied, dataCall.Steps[last].Arguments[asked].Text
	}

	var subject []string
	for _, step := range condition.DataCall.Steps[:last] {
		subject = append(subject, DescribeDataCallStep(step))
	}

	condition.Subject = strings.Join(subject, " › ")
	condition.Text = DescribeDataCallStep(condition.DataCall.Steps[last])

	return condition
}

// maxTextDepth is how deep one text may name another, by a key or by a data call, before the rest
// is a stand-in.
const maxTextDepth = 8

// ExpandText returns the segments of a localization's text as a player sees them: each key it nests
// replaced by the segments of that key's text, a non-breaking space as a plain one, and the data
// calls and keys inside a format's name left out, since none of them shows. A key with no
// localization, or nested past maxTextDepth, stays a key. A nested text's spans count from its own
// start.
func ExpandText(workspace Workspace, text string) []loc.Segment {
	return expandText(workspace, text, 0, nil)
}

// expandText expands a text named at a depth, with the given values in place of its own keys.
func expandText(workspace Workspace, text string, depth int, values map[string]string) []loc.Segment {
	// spaceDataCall is the data call that writes a non-breaking space: Vic3's
	// pop_types_l_english.yml:18 writes it where line 34 writes a plain space.
	const spaceDataCall = "Nbsp"

	var expanded []loc.Segment
	formatEnd := 0
	for _, segment := range loc.ParseSegments(text, 0) {
		if segment.Span.Start < formatEnd {
			continue
		}

		nested, isNested := "", false
		value, hasValue := values[segment.Text]
		if segment.SegmentClass == loc.SegmentKey && !hasValue && depth < maxTextDepth {
			nested, isNested = workspace.LookupLocalization(segment.Text)
		}

		switch {
		case segment.SegmentClass == loc.SegmentFormat:
			formatEnd = segment.Span.End
		case segment.SegmentClass == loc.SegmentKey && hasValue:
			segment = loc.Segment{SegmentClass: loc.SegmentPlain, Text: value}
		case isNested:
			expanded = append(expanded, expandText(workspace, nested, depth+1, nil)...)

			continue
		case segment.SegmentClass == loc.SegmentDataCall && segment.Text == spaceDataCall:
			segment = loc.Segment{SegmentClass: loc.SegmentPlain, Text: " "}
		}

		expanded = append(expanded, segment)
	}

	return expanded
}

// DescribeText returns a localization's text as the one line a player reads. Each key it nests is
// filled in, by the given values first, a line break is a space, and formats and icons are left
// out. A data call is what it shows, where PMT can tell: the title of the definition it reaches,
// or the texts its customizable localization can show, joined by "or". What only the running game
// fills in has a stand-in: its words between brackets, as the games' files write a data call, as
// in "A New [dynasty name] Dynasty".
func DescribeText(gameSchema *schema.Schema, workspace Workspace, text string, values map[string]string) string {
	return strings.Join(strings.Fields(describeText(gameSchema, workspace, text, 0, nil, values)), " ")
}

// describeText says a text named at a depth, inside the customizable localizations being said.
func describeText(
	gameSchema *schema.Schema, workspace Workspace, text string, depth int, customs []string, values map[string]string,
) string {
	if depth > maxTextDepth {
		return makeStandIn("")
	}

	var line strings.Builder
	for _, segment := range expandText(workspace, text, depth, values) {
		switch segment.SegmentClass {
		case loc.SegmentPlain:
			line.WriteString(segment.Text)

		case loc.SegmentLineBreak:
			line.WriteByte(' ')

		case loc.SegmentKey:
			line.WriteString(makeStandIn(schema.ToPhrase(segment.Text)))

		case loc.SegmentDataCall:
			shown, isShown := "", false
			if segment.DataCall != nil {
				shown, isShown = describeDataCall(gameSchema, workspace, *segment.DataCall, depth, customs)
			}

			if !isShown {
				shown = makeStandIn(shown)
			}

			line.WriteString(shown)
		}
	}

	return line.String()
}

// DescribeDataCall returns what a data call puts in a text, in words: what DescribeText shows of
// it where PMT can tell, else its steps in words. A data function made of two gendered parts says
// them with a slash, as "her/his". A data call asked of a definition a quoted argument names says
// that definition's title, else the argument in words, and one asked of a saved scope says the
// scope: "actor's faith adjective" for actor.GetFaith.GetAdjective. Any other says its last step.
// It returns "" for a data call that shows an icon.
func DescribeDataCall(gameSchema *schema.Schema, workspace Workspace, dataCall jomini.DataCall) string {
	shown, _ := describeDataCall(gameSchema, workspace, dataCall, 0, nil)

	return strings.TrimSpace(shown)
}

// describeDataCall returns what a data call puts in a text named at a depth, and whether it is what
// the game shows, which it is not where only the running game can tell.
func describeDataCall(
	gameSchema *schema.Schema, workspace Workspace, dataCall jomini.DataCall, depth int, customs []string,
) (string, bool) {
	if len(dataCall.Steps) == 0 {
		return "", false
	}

	if shown, ok := describeShown(gameSchema, workspace, dataCall, depth, customs); ok {
		return shown, true
	}

	return describeSteps(gameSchema, workspace, dataCall, depth), false
}

// textFunctions are the data functions that show a text of what they reach, each with that text's
// localization key, with %s for the key their argument writes. "" is the title of the definition
// the data call reached.
var textFunctions = map[schema.DataFunctionKey]string{
	"GetName": "",
	// CK3's [GetScheme('murder').GetTypeName]
	"GetTypeName": "",
	// EU5's [Localize('game_concept_royal_marriages')]
	"Localize": "%s",
	// EU5's [ShowSpecialStatusNamePlural('elector')] shows elector_plural
	"ShowSpecialStatusNamePlural": "%s_plural",
}

// A shownArgument is a data function that shows one of its two arguments as written, under a
// tooltip the other names.
type shownArgument struct {
	// Games are the games the row holds for, every game if none.
	Games []game.ID

	Function schema.DataFunctionKey
	Position int
}

// shownArguments are those functions, a game's own rows first. CK3 and Vic3 write Glossary's two
// arguments in opposite orders, and EU5 writes none.
var shownArguments = []shownArgument{
	// CK3's [Glossary('Genghis Khan', 'GENGHIS_KHAN_GLOSS')]
	{Games: []game.ID{game.CK3}, Function: "Glossary"},
	// Vic3's [Glossary('glossary_decembrists', 'Decembrists')]
	{Games: []game.ID{game.Vic3}, Function: "Glossary", Position: 1},
	// Vic3's [Concept('concept_state', '$concept_states|q$')]
	{Function: "Concept", Position: 1},
}

// describeShown returns what a data call shows in a line of text, where PMT can tell: "" for an
// icon, the argument a Concept or a Glossary shows, the text of the key it writes, the title of the
// concept or the definition it reaches, the texts its customizable localization can show, or the
// texts of the localization keys it is given, joined by "or", as CK3's AddLocalizationIf shows its
// key's text where its condition holds. It reports false for any other data call.
func describeShown(
	gameSchema *schema.Schema, workspace Workspace, dataCall jomini.DataCall, depth int, customs []string,
) (string, bool) {
	// iconEnding ends the key of a data function that shows an icon, as GetTextIcon.
	const iconEnding = "Icon"

	dialect, _ := schema.LookupDialect(gameSchema.Game)
	last := dataCall.Steps[len(dataCall.Steps)-1]
	function := schema.DataFunctionKey(schema.TrimEndings(last.Text))
	textKey, hasTextKey := textFunctions[function]
	_, isShow := schema.ParseShownType(string(function))
	shown := slices.IndexFunc(shownArguments, func(argumentRow shownArgument) bool {
		return argumentRow.Function == function && dialect.Matches(argumentRow.Games) && len(last.Arguments) == 2
	})
	switch {
	case shown >= 0:
		return describeText(gameSchema, workspace, last.Arguments[shownArguments[shown].Position].Text, depth+1, customs, nil), true

	case strings.HasSuffix(string(function), iconEnding):
		return "", true

	case textKey != "" && len(last.Arguments) == 1 && last.Arguments[0].Quoted:
		text, ok := workspace.LookupLocalization(strings.Replace(textKey, "%s", last.Arguments[0].Text, 1))

		return describeText(gameSchema, workspace, text, depth+1, customs, nil), ok
	}

	references := ListDataCallReferences(gameSchema, dataCall, "")
	if len(dataCall.Steps) == 1 && len(last.Arguments) == 0 {
		references = append(references, Reference{Database: gameSchema.Concepts, Key: last.Text})
	}

	for _, reference := range references {
		tree, statement, ok := workspace.LookupWinner(reference.Database, reference.Key)
		switch {
		case !ok:
		case reference.Database == schema.CustomLocalization:
			return describeCustom(gameSchema, workspace, reference.Key, tree, statement, depth, customs)
		case reference.Database == gameSchema.Concepts || isShow || hasTextKey && textKey == "":
			text := lookupDefinitionText(gameSchema, workspace, reference.Database, reference.Key, schema.TitleKey)

			return describeText(gameSchema, workspace, text, depth+1, customs, nil), true
		}
	}

	var texts []string
	for _, argument := range last.Arguments {
		if text, ok := workspace.LookupLocalization(argument.Text); argument.Quoted && ok {
			texts = append(texts, strings.TrimSpace(describeText(gameSchema, workspace, text, depth+1, customs, nil)))
		}
	}

	return schema.JoinList(texts, "or"), len(texts) > 0
}

// describeCustom returns the texts a customizable localization can show, each once, joined by "or",
// as "daughter or son". Past the third, the rest are "another": one of CK3's can show 300. It
// reports false for one already being said, as CK3's MyCharacterIntroductionNoComma says itself
// for a spouse or a parent.
func describeCustom(
	gameSchema *schema.Schema, workspace Workspace, key string, tree *jomini.Tree, statement int32, depth int,
	customs []string,
) (string, bool) {
	const (
		maxTexts     = 3
		textKeyField = "localization_key"
		otherText    = "another"
	)

	if slices.Contains(customs, key) {
		return "", false
	}

	customs = slices.Concat(customs, []string{key})

	var texts []string
	for child := range tree.Children(statement) {
		if len(texts) == maxTexts+1 {
			texts[maxTexts] = otherText

			break
		}

		textKey, _ := tree.FindChildValue(child, textKeyField)
		text, ok := workspace.LookupLocalization(textKey)
		if tree.TextAt(tree.Statements[child].Key) != schema.TextKey || !ok {
			continue
		}

		line := strings.TrimSpace(describeText(gameSchema, workspace, text, depth+1, customs, nil))
		if line != "" && !slices.Contains(texts, line) {
			texts = append(texts, line)
		}
	}

	return schema.JoinList(texts, "or"), true
}

// describeSteps returns a data call in words where PMT cannot tell what it shows, as
// DescribeDataCall says it.
func describeSteps(gameSchema *schema.Schema, workspace Workspace, dataCall jomini.DataCall, depth int) string {
	parts := strings.Fields(DescribeDataCallStep(dataCall.Steps[len(dataCall.Steps)-1]))
	gendered := 0
	for gendered < len(parts) && schema.IsGendered(parts[gendered]) {
		gendered++
	}

	if gendered >= 2 {
		return strings.Join(parts[:gendered], "/")
	}

	owner, position := findOwner(gameSchema, workspace, dataCall, depth)
	if owner == "" {
		return strings.Join(parts, " ")
	}

	var steps []string
	for _, step := range dataCall.Steps[position+1:] {
		steps = append(steps, DescribeDataCallStep(step))
	}

	if len(steps) == 0 {
		return owner
	}

	return owner + "'s " + strings.Join(steps, " ")
}

// findOwner returns what a data call is asked of, in words, and the step that names it: the title
// of the definition its first quoted argument names, else that argument in words, else its first
// step where that is a saved scope, which the games write in lower case. It returns "" where the
// data call names nothing.
func findOwner(gameSchema *schema.Schema, workspace Workspace, dataCall jomini.DataCall, depth int) (string, int) {
	for position, step := range dataCall.Steps {
		quoted := slices.IndexFunc(step.Arguments, func(argument jomini.DataCallArgument) bool { return argument.Quoted })
		if quoted < 0 {
			continue
		}

		argument := step.Arguments[quoted].Text
		for _, reference := range ListDataCallReferences(gameSchema, dataCall, "") {
			if _, _, ok := workspace.LookupWinner(reference.Database, reference.Key); !ok || reference.Key != argument {
				continue
			}

			text := lookupDefinitionText(gameSchema, workspace, reference.Database, reference.Key, schema.TitleKey)
			if title := strings.TrimSpace(describeText(gameSchema, workspace, text, depth+1, nil, nil)); title != "" {
				return title, position
			}
		}

		return schema.ToPhrase(argument), position
	}

	if scope := dataCall.Steps[0].Text; len(dataCall.Steps) > 1 && scope == strings.ToLower(scope) {
		return schema.ToPhrase(scope), 0
	}

	return "", 0
}

// standInMark stands in a line of text for what only the running game fills in where no words say
// it.
const standInMark = "…"

// makeStandIn returns what stands in a line of text for what only the running game fills in: the
// text that says it, between brackets as the games' files write a data call, else standInMark.
func makeStandIn(text string) string {
	if text == "" {
		return standInMark
	}

	return "[" + text + "]"
}
