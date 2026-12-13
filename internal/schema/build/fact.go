package build

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strings"

	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/schema"
)

// fact.go makes a definition of each entry of the dumps, with the facts the entry states: the keys
// of an effect's or a trigger's block, read from its example and its sentences; what a trigger's
// Traits line says of its value; what the rows say where the dumps do not; and the keys an effect
// and a trigger of one key share.

// declareDumps puts what the dumps declare into the schema: a database of the effects, triggers,
// event targets, scope types and modifiers, the on_actions, the data types and the customizable
// localizations.
func declareDumps(gameSchema *schema.Schema, dialect *schema.Dialect, dumps *Dumps) {
	gameSchema.CustomLocalizations, gameSchema.DataTypes = dumps.CustomLocalizations, dumps.DataTypes
	for _, database := range schema.ListDumpDatabases() {
		gameSchema.Databases[database] = &schema.Database{
			Name: database, Field: &schema.Field{}, Definitions: map[string]*schema.Definition{},
		}
	}

	scopeTypes := gameSchema.Databases[schema.DumpScopeTypes]
	for key, scopeType := range dumps.ScopeTypes {
		scopeTypes.Definitions[key] = &schema.Definition{
			Database: scopeTypes.Name, Key: key, Runs: scopeType.Triggers || scopeType.Effects,
		}
	}

	modifiers := gameSchema.Databases[schema.DumpModifiers]
	for key := range dumps.Modifiers {
		modifiers.Definitions[key] = &schema.Definition{Database: modifiers.Name, Key: key}
	}

	// a game may have no database of on_actions
	if onActions := gameSchema.Databases[gameSchema.OnActions]; onActions != nil {
		onActions.Definitions = map[string]*schema.Definition{}
		for key, onAction := range dumps.OnActions {
			onActions.Definitions[key] = &schema.Definition{
				Database: onActions.Name, Key: key, Target: onAction.Scope, Hardcoded: onAction.Hardcoded,
			}
		}
	}

	declareDefinitions(gameSchema, dumps.Definitions)
	declarePrefixes(gameSchema)
	declareKeyDatabases(gameSchema, dialect)
	declareKeywordShapes(gameSchema, dialect)
	shareListKeys(gameSchema)
}

// sharedKeys are the keys the dumps list as both an effect and a trigger whose two entries differ
// only in what their block holds. Each pair shares one set of keys.
var sharedKeys = []string{
	"switch", "assert_if", "assert_read", "debug_log", "save_temporary_scope_value_as",
	"save_temporary_opinion_value_as",
}

// declareDefinitions makes a definition of each effect, trigger and event target the dumps list. A
// key listed twice in one database is one definition.
func declareDefinitions(gameSchema *schema.Schema, dumpDefinitions []DumpDefinition) {
	for _, dumpDefinition := range dumpDefinitions {
		// an event target written with a key after a colon is kept apart from the same word
		// written alone, under its key and a colon
		key := dumpDefinition.Key
		if dumpDefinition.Database == schema.DumpEventTargets && dumpDefinition.Prefixed {
			key += ":"
		}

		database := gameSchema.Databases[dumpDefinition.Database]
		definition, isListed := database.Definitions[key]
		if !isListed {
			definition = &schema.Definition{
				Database: database.Name, Key: key, Path: dumpDefinition.Path, Line: dumpDefinition.Line,
			}
			database.Definitions[key] = definition
		}

		takeDumped(gameSchema, definition, dumpDefinition, isListed)
		expected, isRead := resolveTraits(gameSchema, dumpDefinition.Traits)
		switch {
		case isRead:
			makeField(definition, schema.SourceDumps).Value.Resolve(expected, schema.SourceDumps)
		case dumpDefinition.Traits != "" && definition.Field != nil:
			definition.Field.Cause = cmp.Or(definition.Field.Cause, schema.CauseUnknownLine)
		}

		resolveValueLine(gameSchema, definition, dumpDefinition)
	}

	for _, key := range sharedKeys {
		effect, isEffect := gameSchema.LookupDefinition(schema.DumpEffects, key)
		trigger, isTrigger := gameSchema.LookupDefinition(schema.DumpTriggers, key)
		if isEffect && isTrigger {
			shared := joinBoth(effect, trigger)
			effect.Field, trigger.Field = shared, shared
		}
	}
}

// dumpIterates is how the dumps begin the sentence about an effect or a trigger that runs its block
// on each item of a list.
const dumpIterates = "Iterate through"

// takeDumped gives a definition what one entry of the dumps says of it. The keys its block takes
// come from the first entry only. A key listed twice gets the scopes of both entries, or none
// where either lists none. One that goes through a list and leads to no scope runs its block on
// each item.
func takeDumped(gameSchema *schema.Schema, definition *schema.Definition, dumpDefinition DumpDefinition, isListed bool) {
	sentences, example := splitExample(dumpDefinition.Text)
	switch {
	case !isListed:
		definition.Scopes = slices.Clone(dumpDefinition.Scopes)
		definition.Field, definition.ArgumentKey = parseArguments(gameSchema, dumpDefinition.Key, sentences, example)
	case len(dumpDefinition.Scopes) == 0 || len(definition.Scopes) == 0:
		definition.Scopes = nil
	default:
		joined := slices.Concat(definition.Scopes, dumpDefinition.Scopes)
		definition.Scopes = slices.Compact(slices.Sorted(slices.Values(joined)))
	}

	definition.Target = cmp.Or(definition.Target, dumpDefinition.Target)
	description, _, _ := strings.Cut(strings.TrimSpace(sentences), "\n")
	description = strings.TrimSpace(description)
	definition.Description = cmp.Or(definition.Description, description)
	definition.Example = cmp.Or(definition.Example, example)
	if dumpDefinition.Database == schema.DumpEventTargets {
		definition.Wild, definition.Prefixed = dumpDefinition.Wild, dumpDefinition.Prefixed
	}

	definition.Iterates = definition.Iterates || strings.HasPrefix(description, dumpIterates) && definition.Target == ""
}

// exampleToken is one piece of the example a dump writes: a brace, an operator, a word, or a group
// in <> or [].
var exampleToken = regexp.MustCompile(`[{}]|[<>!=?]=|<[^<>\n]*>|\[[^\[\]\n]*\]|[=<>]|[^\s{}=<>\[\]]+`)

// exampleComment is a comment inside such an example.
var exampleComment = regexp.MustCompile(`#[^\n]*`)

// exampleOperators are the operators a key in such an example may be written with.
var exampleOperators = []string{"=", "==", "!=", "<", ">", "<=", ">=", "?="}

// exampleLine is a line that opens a block, as key = { does. describedLine is such a block closed
// and described on the same line after a dash, which is a sentence and no example.
var (
	exampleLine   = regexp.MustCompile(`^\s*\S+\s*=\s*\{`)
	describedLine = regexp.MustCompile(`\}\s+-\s+\S`)
)

// splitExample splits an entry's text into its sentences and its example, which starts at the
// first line that opens a block.
func splitExample(text string) (sentences, example string) {
	lines := strings.Split(text, "\n")
	start := slices.IndexFunc(lines, func(line string) bool {
		return exampleLine.MatchString(line) && !describedLine.MatchString(line)
	})
	if start < 0 {
		return text, ""
	}

	return strings.Join(lines[:start], "\n"), indentExample(lines[start:])
}

// indentExample returns an example laid out by its braces, for the hover card. Each line starts a
// tab in for each block open at it, whatever indent the dump gave it, and a brace that closes a
// block at the end of a line of script gets a line of its own. The games write the block of every
// list flat and close it on its last line, as <effects> } under ordered_holy_site = {, and indent
// their other examples by tabs, by two spaces or not at all.
func indentExample(lines []string) string {
	blocks := countBlocks(lines)
	var laid []string
	depth := 0
	for position, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			laid = append(laid, "")

			continue
		}

		script, opened := trimComment(line), blocks[position]
		leading := len(script) - len(strings.TrimLeft(script, "}"))
		isClosing := opened < 0 && leading == 0 && strings.HasSuffix(line, "}")
		if isClosing {
			line, opened = strings.TrimSpace(strings.TrimSuffix(line, "}")), opened+1
		}

		laid = append(laid, strings.Repeat("\t", max(0, depth-leading))+line)
		depth = max(0, depth+opened)
		if isClosing {
			depth = max(0, depth-1)
			laid = append(laid, strings.Repeat("\t", depth)+"}")
		}
	}

	return strings.Join(laid, "\n")
}

// countBlocks returns, for each line of an example, how many more blocks it opens than it closes,
// fewer than none where it closes more.
//
// A brace that no later line closes opens a block only at the end of its line. One the line goes
// on after, as random_faith = { ... }. Random one ... does in create_character, is a slip of the
// game's and opens nothing: the lines after it are sentences. A block the game never closes stays
// open to the end, so a sentence after it is moved in too, as in seven triggers of Victoria 3.
func countBlocks(lines []string) []int {
	blocks := make([]int, len(lines))
	var open []int
	for position, line := range lines {
		script := trimComment(line)
		blocks[position] = strings.Count(script, "{") - strings.Count(script, "}")
		for range max(0, blocks[position]) {
			open = append(open, position)
		}

		open = open[:max(0, len(open)+min(0, blocks[position]))]
	}

	for _, position := range open {
		if !strings.HasSuffix(trimComment(lines[position]), "{") {
			blocks[position]--
		}
	}

	return blocks
}

// trimComment returns a line of an example without its comment and the white space around it.
func trimComment(line string) string {
	script, _, _ := strings.Cut(line, "#")

	return strings.TrimSpace(script)
}

// parseArguments reads the keys an effect's or a trigger's block takes from its example block and
// from the key = value lines of its sentences. It returns them as a field, nil where there are
// none, and the example's first key, which an argument in parentheses stands for.
func parseArguments(gameSchema *schema.Schema, key, sentences, example string) (*schema.Field, string) {
	arguments, first := &schema.Field{Source: schema.SourceDumps}, ""
	sentences, example = exampleComment.ReplaceAllString(sentences, ""), exampleComment.ReplaceAllString(example, "")
	lines := strings.Split(sentences, "\n")
	for position, line := range lines {
		tokens := exampleToken.FindAllString(line, -1)

		// a key alone whose block opens on the next line is a scope, as Victoria 3's
		// "power_bloc =" is
		opens := len(tokens) == 2 && position+1 < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[position+1]), "{")
		if len(tokens) > 1 && tokens[0] != key && jomini.Classify(tokens[0]).IsIdentifier() && tokens[1] == "=" && !opens {
			parseExampleStatement(gameSchema, tokens, 0, arguments, false)
		}
	}

	tokens := exampleToken.FindAllString(sentences+"\n"+example, -1)
	for position := 0; position+2 < len(tokens); position++ {
		if tokens[position] != key || tokens[position+1] != "=" || tokens[position+2] != "{" {
			continue
		}

		start := position + 3
		if first == "" && start+1 < len(tokens) && jomini.Classify(tokens[start]).IsIdentifier() &&
			slices.Contains(exampleOperators, tokens[start+1]) {
			first = tokens[start]
		}

		position = parseExampleBlock(gameSchema, tokens, start, arguments) - 1
	}

	if len(arguments.Children) == 0 && !arguments.Shape.IsStated() {
		return nil, ""
	}

	return arguments, first
}

// parseExampleStatement reads one key = value of an example and adds the key to the field. With
// isOptional the key may be left out. Keys joined by slashes each get the value. It returns the
// position after the statement.
func parseExampleStatement(gameSchema *schema.Schema, tokens []string, cursor int, field *schema.Field, isOptional bool) int {
	if cursor+1 >= len(tokens) || !slices.Contains(exampleOperators, tokens[cursor+1]) {
		return cursor + 1
	}

	// a key with no value, as create_character's "age =", is still declared
	hasValue := cursor+2 < len(tokens) && tokens[cursor+2] != "}"
	next := cursor + 2
	for key := range strings.SplitSeq(tokens[cursor], "/") {
		// a key that is no identifier still has its value read, and set aside
		argument := &schema.Field{}
		if jomini.Classify(key).IsIdentifier() {
			argument = field.BuildChild(key, schema.SourceDumps)
		}

		if isOptional {
			argument.Required.Resolve(schema.RequirementOptional, schema.SourceDumps)
		}

		if hasValue {
			next = parseExampleValue(gameSchema, tokens, cursor+2, argument)
		}
	}

	return next
}

// parseExampleValue reads the value an example writes for a key and gives the key what it says:
// a block, a list written a|b, a type such as <bool>, or what a placeholder such as <character>
// names. A plain sample value, as 10, and a placeholder PMT does not know say nothing. It returns
// the position after the value.
func parseExampleValue(gameSchema *schema.Schema, tokens []string, cursor int, argument *schema.Field) int {
	value := tokens[cursor]
	term := strings.TrimSuffix(strings.TrimPrefix(value, "<"), ">")
	_, isType := lookupDocType(term)
	expected, isPlaceholder := resolvePlaceholder(gameSchema, term)
	switch {
	case value == "{":
		return parseExampleBlock(gameSchema, tokens, cursor+1, argument)
	case strings.ContainsAny(value[:1], "<[") && strings.Contains(value, "|"):
		resolveChoices(argument, strings.Split(strings.Trim(value, "<>[]"), "|"), schema.SourceDumps)
	case isType && len(term) > 1:
		resolveDocType(argument, term, schema.SourceDumps)
	case value[0] == '<' && isPlaceholder:
		argument.Value.Resolve(expected, schema.SourceDumps)
	default:
		argument.Cause = cmp.Or(argument.Cause, schema.CauseUnknownLine)
	}

	return cursor + 1
}

// parseExampleBlock reads one block of an example and adds its keys to the field. A placeholder
// alone, as <triggers>, says what the block holds, and a statement in [ ] or < > may be left out.
// It returns the position after the block's closing brace.
func parseExampleBlock(gameSchema *schema.Schema, tokens []string, cursor int, field *schema.Field) int {
	for cursor < len(tokens) && tokens[cursor] != "}" {
		token := tokens[cursor]
		switch {
		case token == "{":
			cursor = parseExampleBlock(gameSchema, tokens, cursor+1, &schema.Field{})

		case (token[0] == '<' || token[0] == '[') && strings.Contains(token, "="):
			parseExampleStatement(gameSchema, exampleToken.FindAllString(token[1:len(token)-1], -1), 0, field, true)
			cursor++

		case token[0] == '<':
			if shape, ok := findPlaceholderShape(token[1:]); ok {
				field.Shape.Resolve(shape, schema.SourceDumps)
			}

			cursor++

		default:
			cursor = parseExampleStatement(gameSchema, tokens, cursor, field, false)
		}
	}

	return cursor + 1
}

// findPlaceholderShape returns what a block holds where an example writes a placeholder alone in
// it: <triggers> and <character_trigger> both say triggers. It returns false for a placeholder
// that names no shape of block.
func findPlaceholderShape(placeholder string) (schema.Shape, bool) {
	shape := schema.Shape(strings.TrimSuffix(placeholder, ">"))
	shape = shape[strings.LastIndex(string(shape), "_")+1:]
	if !strings.HasSuffix(string(shape), "s") {
		shape += "s"
	}

	_, ok := schema.LookupShapeRow(shape)

	return shape, ok
}

// resolvePlaceholder returns what a placeholder written as a value stands for. One whose last word
// is key or name, as <effect_localization_key>, stands for a key of the database its other words
// lead to; any other stands for an event target to a scope of the type it names, as <character>
// does.
func resolvePlaceholder(gameSchema *schema.Schema, term string) (schema.Expected, bool) {
	words := strings.Fields(schema.ToPhrase(term))
	if len(words) == 0 {
		return schema.Expected{}, false
	}

	last, stem := words[len(words)-1], strings.Join(words[:len(words)-1], " ")
	if last == "key" || last == "name" {
		database, _ := gameSchema.ResolveTypeDatabase(stem)

		return schema.Expected{ValueType: schema.ValueTypeReference, Database: database}, database != ""
	}

	if last != "scope" && last != "target" {
		stem = strings.Join(words, " ")
	}

	scope := strings.ReplaceAll(stem, " ", "_")
	if !gameSchema.IsScope(scope) {
		return schema.Expected{}, false
	}

	database, _ := gameSchema.ResolveTypeDatabase(scope)

	return schema.Expected{ValueType: schema.ValueTypeEventTarget, Scope: scope, Database: database}, true
}

// The forms of a trigger's Traits line: a comparison, with "valid date" for a date; a class of
// keys; a scope; a tag or an id with a scope; and a list of values.
var (
	comparisonTraits = regexp.MustCompile(`^<, <=, =, (?:!=, )?>, >=( valid date)?$`)
	classTraits      = regexp.MustCompile(`^class (C\w+) key$`)
	scopeTraits      = regexp.MustCompile(`^(\w+) (?:scope|target)(?: \w+ scope)?$`)
	tagTraits        = regexp.MustCompile(`^\w+ (?:tag|id)/(\w+) scope$`)
	choiceTraits     = regexp.MustCompile(`^(?:Valid [\w ]+: )?(.+, .+)$`)
)

// resolveTraits returns what a trigger's value must be, as its Traits line says. It returns false
// for a line PMT does not know, and for a class of keys no database of the game fits.
func resolveTraits(gameSchema *schema.Schema, traits string) (schema.Expected, bool) {
	comparison, dumpClass := comparisonTraits.FindStringSubmatch(traits), classTraits.FindStringSubmatch(traits)
	scope, tag := scopeTraits.FindStringSubmatch(traits), tagTraits.FindStringSubmatch(traits)
	choices := choiceTraits.FindStringSubmatch(traits)
	switch {
	case comparison != nil && comparison[1] != "":
		return schema.Expected{ValueType: schema.ValueTypeDate}, true

	case comparison != nil:
		return schema.Expected{ValueType: schema.ValueTypeNumber, Values: true}, true

	case traits == "yes/no":
		return schema.Expected{ValueType: schema.ValueTypeBoolean}, true

	case dumpClass != nil:
		database, ok := gameSchema.FindDatabaseByClass(dumpClass[1])
		if !ok {
			return schema.Expected{}, false
		}

		return schema.Expected{ValueType: schema.ValueTypeReference, Database: database.Name}, true

	case scope != nil:
		return schema.Expected{ValueType: schema.ValueTypeEventTarget, Scope: scope[1]}, true

	case tag != nil:
		database, _ := gameSchema.ResolveTypeDatabase(tag[1])

		return schema.Expected{ValueType: schema.ValueTypeEventTarget, Scope: tag[1], Database: database}, true

	case choices != nil:
		listed := splitList(choices[1])
		listed[len(listed)-1] = strings.TrimPrefix(listed[len(listed)-1], "and ")

		return schema.Expected{ValueType: schema.ValueTypeChoice, Choices: listed}, true
	}

	return schema.Expected{}, false
}

// makeField returns a definition's field, made with the given source where it has none.
func makeField(definition *schema.Definition, source schema.Source) *schema.Field {
	if definition.Field == nil {
		definition.Field = &schema.Field{Source: source}
	}

	return definition.Field
}

// resolveValueLine gives a definition what the value written right after its key in the dump says
// it takes, as add_trait = <trait_key> does. What a Traits line says comes first.
func resolveValueLine(gameSchema *schema.Schema, definition *schema.Definition, dumpDefinition DumpDefinition) {
	hasKeys := definition.Field != nil && len(definition.Field.Children) > 0
	for line := range strings.SplitSeq(exampleComment.ReplaceAllString(dumpDefinition.Text, ""), "\n") {
		tokens := exampleToken.FindAllString(line, -1)
		isValueLine := len(tokens) >= 3 && tokens[0] == dumpDefinition.Key &&
			slices.Contains(exampleOperators, tokens[1]) && tokens[2] != "{"
		if !isValueLine {
			continue
		}

		value := &schema.Field{}
		parseExampleValue(gameSchema, tokens, 2, value)

		// a definition with keys of its own holds its arguments in its block, so a placeholder's
		// shape gives only the database a plain value names
		if hasKeys && value.Shape.IsStated() {
			shapeRow, _ := schema.LookupShapeRow(value.Shape.Value)
			value.Shape, value.Value = schema.Fact[schema.Shape]{}, schema.Fact[schema.Expected]{}
			if shapeRow.Values != "" {
				expected := schema.Expected{ValueType: schema.ValueTypeReference, Database: shapeRow.Values}
				value.Value.Resolve(expected, schema.SourceDumps)
			}
		}

		if value.Value.IsStated() {
			makeField(definition, schema.SourceDumps).Take(value.Facts)

			return
		}
	}
}

// declarePrefixes gives each event target that takes a key after its colon the database of those
// keys, as scope: takes a saved scope. A database's declaration names the event targets that take
// its keys. An event target the dumps do not list is added.
func declarePrefixes(gameSchema *schema.Schema) {
	eventTargets := gameSchema.Databases[schema.DumpEventTargets]
	declare := func(prefix, database string) {
		eventTarget, ok := gameSchema.LookupPrefixed(prefix)
		if !ok {
			eventTarget = &schema.Definition{Database: eventTargets.Name, Key: prefix + ":", Prefixed: true}
			eventTargets.Definitions[eventTarget.Key] = eventTarget
		}

		expected := schema.Expected{ValueType: schema.ValueTypeReference, Database: database}
		makeField(eventTarget, schema.SourceRows).Value.Resolve(expected, schema.SourceRows)
	}

	for _, saved := range []string{schema.SavedScopes, schema.Variables, schema.LocalVariables, schema.GlobalVariables} {
		declare(saved, saved)
	}

	for _, database := range slices.Sorted(maps.Keys(gameSchema.Databases)) {
		for _, prefix := range gameSchema.Databases[database].Declaration.Prefixes {
			declare(prefix, database)
		}
	}
}

// A keyDatabase is an effect or a trigger, or a key in its block, that names a database where the
// dump's sentence says so and its example does not.
type keyDatabase struct {
	// Games are the games the row holds for, every game if none.
	Games []game.ID

	// KeyPath is the effect's or the trigger's key, or that key, a slash and a key in its block.
	KeyPath string

	// Keys is the database the keys of its block name, and ValueDatabase the one its value names.
	// Each is "" for none.
	Keys          string
	ValueDatabase string

	// Stem is the key the value stands for, with %s for the value, as %s_title, and "" where the
	// value is the key itself.
	Stem string
}

// keyDatabases are the effects, triggers and keys whose database the dumps' examples do not give,
// though their sentences do. Each row cites the sentence, or a file of the game where the dumps say
// nothing.
var keyDatabases = []keyDatabase{
	// the dumps: "stress impact of a trait", for each trait the character has
	{KeyPath: "stress_impact", Keys: "traits"},
	{KeyPath: "stress_and_fulfillment_impact", Keys: "traits"},
	{Games: []game.ID{game.CK3}, KeyPath: "create_character/random_traits_list", Keys: "traits"},
	{KeyPath: "custom_tooltip", ValueDatabase: schema.Localization},
	{KeyPath: "custom_tooltip/text", ValueDatabase: schema.Localization},
	{KeyPath: "custom_label", ValueDatabase: schema.Localization},
	{KeyPath: "custom_label/text", ValueDatabase: schema.Localization},
	// the game shows <key>_title for an activity log entry
	{KeyPath: "add_activity_log_entry/key", ValueDatabase: schema.Localization, Stem: "%s_title"},
	// the dump gives no example line for has_trait
	{Games: []game.ID{game.CK3}, KeyPath: "has_trait", ValueDatabase: "traits"},
	{KeyPath: schema.GameRuleTrigger, ValueDatabase: schema.GameRuleSettings},
	// EU5's triggers.log says "if a country is a specific historical tag or was it" and gives no
	// type, but the value is a country's tag, as in has_or_had_tag = BYZ
	// (common/advances/0_age_of_traditions.txt:190)
	{Games: []game.ID{game.EU5}, KeyPath: "has_or_had_tag", ValueDatabase: schema.SetupCountries},
}

// declareKeyDatabases applies the rows of keyDatabases that hold for the game. A row for a key the
// dumps do not list does nothing. A value's database is the dump's own fact, which a row only
// reads, so it accuses as the dumps do.
func declareKeyDatabases(gameSchema *schema.Schema, dialect *schema.Dialect) {
	for _, keyDatabase := range keyDatabases {
		if !dialect.Matches(keyDatabase.Games) {
			continue
		}

		key, childKey, hasChild := strings.Cut(keyDatabase.KeyPath, "/")
		for _, database := range schema.ListDefinitionDatabases() {
			definition, ok := gameSchema.LookupDefinition(database, key)
			if !ok {
				continue
			}

			field := makeField(definition, schema.SourceRows)
			if hasChild {
				field = field.BuildChild(childKey, schema.SourceRows)
			}

			if keyDatabase.Keys != "" {
				field.Keys.Resolve(keyDatabase.Keys, schema.SourceRows)
			}

			if keyDatabase.ValueDatabase != "" {
				expected := schema.Expected{
					ValueType: schema.ValueTypeReference, Database: keyDatabase.ValueDatabase, Stem: keyDatabase.Stem,
				}
				field.Value = schema.Fact[schema.Expected]{Value: expected, Source: schema.SourceDumps}
			}
		}
	}
}

// declareKeywordShapes gives an effect or a trigger the keys that keywords written inside its block
// add to it, as the numbered branches of a random_list.
func declareKeywordShapes(gameSchema *schema.Schema, dialect *schema.Dialect) {
	for _, keyword := range dialect.ListKeywords() {
		definition, ok := gameSchema.FindDefinition(keyword.Parent)
		if !ok || keyword.Shape == "" || keyword.Shape == schema.ShapeEnclosing {
			continue
		}

		argument := makeField(definition, schema.SourceDumps).BuildChild(keyword.Key, schema.SourceNone)
		argument.Shape.Resolve(keyword.Shape, schema.SourceRows)
	}
}

// shareListKeys gives the effects and triggers that go through one list, as any_vassal and
// every_vassal, the keys of all of them.
func shareListKeys(gameSchema *schema.Schema) {
	lists := map[string][]*schema.Field{}
	for _, database := range schema.ListDefinitionDatabases() {
		definitions := gameSchema.Databases[database].Definitions
		for _, key := range slices.Sorted(maps.Keys(definitions)) {
			iterator, ok := schema.MatchListIterator(key)
			if arguments := definitions[key].Field; ok && arguments != nil {
				list := strings.TrimPrefix(key, strings.TrimSuffix(iterator.Key, "*"))
				lists[list] = append(lists[list], arguments)
			}
		}
	}

	for _, fields := range lists {
		if len(fields) < 2 {
			continue
		}

		joined := joinFields(fields)
		for _, field := range fields {
			field.Children = joined.Children
		}
	}
}

// declareBoth gives each key that is both an effect and a trigger one more set of keys, those of
// both together, for a block that may hold either. The keys whose two share one set are left out.
func declareBoth(gameSchema *schema.Schema) {
	triggers := gameSchema.Databases[schema.DumpTriggers].Definitions
	for key, effect := range gameSchema.Databases[schema.DumpEffects].Definitions {
		trigger := triggers[key]
		if trigger == nil || slices.Contains(sharedKeys, key) {
			continue
		}

		both := joinBoth(effect, trigger)
		effect.Both, trigger.Both = both, both
	}
}

// joinBoth returns the keys of an effect and a trigger of one key as one field. A key keeps what
// its block holds only where the two agree, or where the block may hold effects and triggers
// alike.
func joinBoth(effect, trigger *schema.Definition) *schema.Field {
	fields := slices.DeleteFunc([]*schema.Field{effect.Field, trigger.Field}, func(field *schema.Field) bool {
		return field == nil
	})
	joined := joinFields(fields)
	keepSharedShapes(joined, fields)

	return joined
}

// joinFields returns one field that holds everything the given fields hold, the first to state a
// fact winning, with the keys of one name joined in turn.
func joinFields(fields []*schema.Field) *schema.Field {
	joined := &schema.Field{}
	children := map[string][]*schema.Field{}
	for _, field := range fields {
		if field.Source.Outranks(joined.Source) {
			joined.Source = field.Source
		}

		joined.Take(field.Facts)
		joined.Keys.Take(field.Keys)
		addVanilla(&joined.Vanilla, field.Vanilla)
		for key, child := range field.Children {
			children[key] = append(children[key], child)
		}
	}

	for key, sameKey := range children {
		if joined.Children == nil {
			joined.Children = map[string]*schema.Field{}
		}

		joined.Children[key] = joinFields(sameKey)
	}

	return joined
}

// keepSharedShapes takes back what a joined field's block holds unless every field it came from
// says the same, or the block may hold effects and triggers alike. It does the same for each key
// inside.
func keepSharedShapes(joined *schema.Field, fields []*schema.Field) {
	shapeRow, _ := schema.LookupShapeRow(joined.Shape.Value)
	takesBoth := slices.Contains(shapeRow.Takes, schema.DumpEffects) && slices.Contains(shapeRow.Takes, schema.DumpTriggers)
	if slices.ContainsFunc(fields, func(field *schema.Field) bool {
		return field.Shape.Value != joined.Shape.Value && (field.Shape.IsStated() || !takesBoth)
	}) {
		joined.Shape = schema.Fact[schema.Shape]{}
	}

	for key, child := range joined.Children {
		var sameKey []*schema.Field
		for _, field := range fields {
			if field.Children[key] != nil {
				sameKey = append(sameKey, field.Children[key])
			}
		}

		keepSharedShapes(child, sameKey)
	}
}
