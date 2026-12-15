package schema

import (
	"iter"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
)

// The dump files are what a game writes of its own documentation when its console runs script_docs
// and dump_data_types. Each is read a line at a time into the definitions of one database.

// definitionFiles holds the database each dump file of effects, triggers and event targets fills.
var definitionFiles = map[string]string{
	"effects.log":       Effects,
	"triggers.log":      Triggers,
	"event_targets.log": EventTargets,
}

// parseDumps gives the schema the databases the dump files declare. The files are read in the
// order of their names, so the same files give the same schema. An effect or a trigger that goes
// through a list, as every_in_list does, leads to every scope type: the dumps give it no
// "Supported Targets", since a list's members are of any.
func parseDumps(gameSchema *Schema, dumps map[string][]byte) {
	// iterateOpening is how the dumps open the sentence of each effect and trigger that goes
	// through a list of things, one at a time.
	const iterateOpening = "Iterate through"

	for _, name := range slices.Sorted(maps.Keys(dumps)) {
		text, file := string(dumps[name]), path.Base(name)
		switch {
		case definitionFiles[file] != "":
			parseDefinitions(gameSchema.buildDatabase(definitionFiles[file]), text)
		case file == "modifiers.log":
			parseModifiers(gameSchema.buildDatabase(Modifiers), text)
		case file == "on_actions.log":
			parseStartScopes(gameSchema.buildDatabase(OnActions), text, "Expected Scope")
		case file == "custom_localization.log":
			parseStartScopes(gameSchema.buildDatabase(CustomLocalization), text, "Scope")
		case file == "event_scopes.log":
			parseScopeTypes(gameSchema.buildDatabase(ScopeTypes), text)
		case strings.HasPrefix(file, "data_types"):
			parseDataTypes(gameSchema.buildDatabase(DataTypes), text)
		}
	}

	scopeTypes := slices.Sorted(maps.Keys(gameSchema.Databases[ScopeTypes].Definitions))
	for _, key := range []string{Effects, Triggers} {
		for _, definition := range gameSchema.Databases[key].Definitions {
			if len(definition.OutputScopes) == 0 && strings.HasPrefix(definition.Description, iterateOpening) {
				definition.OutputScopes = scopeTypes
			}
		}
	}
}

// scopeLine is a line of an entry that lists scope types, as "Supported Scopes: character,
// landed_title" does.
var scopeLine = regexp.MustCompile(`^\*{0,2}(Supported Scopes|Supported Targets|Input Scopes|Output Scopes)\*{0,2}:\s*(.*)$`)

// parseDefinitions reads the entries of effects.log, triggers.log or event_targets.log into a
// database's definitions. An event target that takes a key after a colon, which its entry writes
// as "Requires Data: yes", is kept under its key and the colon, apart from the same word written
// alone. A key listed twice is one definition: it is written in the scope types of both entries,
// or in any where either lists none.
func parseDefinitions(database *Database, text string) {
	for head, body := range parseSections(text, true) {
		// A wild card stands for any chain and is no key script writes.
		if head == "Event Targets Saved from Code:" || slices.Contains(body, "Wild Card: yes") {
			continue
		}

		// An entry's first line is text even where it is not UTF-8: Crusader Kings III writes a
		// dash in create_divergent_culture's as Windows-1252.
		head = files.DecodeText([]byte(head)).Text

		// A key with no sentence on its line ends in " - ", and the line's trailing space is gone,
		// as in "every_activity_type - ".
		key, first, isDescribed := strings.Cut(head, " - ")
		if !isDescribed {
			key, _ = strings.CutSuffix(head, " -")
		}

		key = strings.TrimSpace(key)
		var scopes, outputScopes []string
		value, lines := "", []string{first}
		for _, line := range body {
			scope := scopeLine.FindStringSubmatch(line)
			switch trimmed := strings.TrimSpace(line); {
			case trimmed == "Requires Data: yes":
				key, value = key+":", ValueKey
			case trimmed == "Global Link: yes": // left out of the description
			case strings.HasPrefix(trimmed, "Traits:"):
				value = parseTraits(strings.TrimPrefix(trimmed, "Traits:"))
			case scope == nil:
				lines = append(lines, line)
			case scope[1] == "Supported Scopes" || scope[1] == "Input Scopes":
				scopes = splitScopes(scope[2])
			default:
				outputScopes = splitScopes(scope[2])
			}
		}

		_, isListed := database.Definitions[key]
		definition := buildField(&database.Definitions, key, SourceDumps)
		if isListed {
			if len(scopes) == 0 || len(definition.Scopes) == 0 {
				definition.Scopes = nil
			} else {
				definition.Scopes = slices.Compact(slices.Sorted(slices.Values(slices.Concat(definition.Scopes, scopes))))
			}

			continue
		}

		definition.Scopes, definition.OutputScopes = scopes, outputScopes
		definition.Description = strings.TrimSpace(strings.Join(lines, "\n"))
		definition.resolveValue(value, SourceDumps)
		parseExample(definition, definition.Description)
	}
}

// An entry of a dump file starts after a line of ten or more dashes, or at a Markdown heading that
// names it.
var (
	dashesLine      = regexp.MustCompile(`^-{10,}$`)
	markdownHeading = regexp.MustCompile(`^#{2,3} +(\S+)$`)
)

// parseSections yields each entry of a dump file: its first line and the lines after it. Where the
// file starts with a title of its own, the lines before the first entry are passed over.
//
// A line after the first that is not UTF-8 is left out. Victoria 3 writes whatever its memory held
// where a scripted list has no description, as under "## every_country_in_asia", and every such
// line found is not UTF-8. One that happens to be UTF-8 reads as a sentence and stays.
func parseSections(text string, hasTitle bool) iter.Seq2[string, []string] {
	return func(yield func(string, []string) bool) {
		head, body, isOpen := "", []string(nil), !hasTitle
		for line := range strings.Lines(text) {
			line = strings.TrimRight(line, " \t\r\n")
			heading := markdownHeading.FindStringSubmatch(line)
			switch {
			case dashesLine.MatchString(line) || heading != nil:
				if head != "" && !yield(head, body) {
					return
				}

				head, body, isOpen = "", nil, true
				if heading != nil {
					head = heading[1]
				}

			case !isOpen:

			case head == "":
				head = strings.TrimSpace(line)

			case !utf8.ValidString(line):

			default:
				body = append(body, line)
			}
		}

		if head != "" {
			yield(head, body)
		}
	}
}

// parseTraits returns what a "Traits:" line says a trigger is given, and "" where it says only a
// scope type, which the entry's "Supported Targets" lists too.
func parseTraits(text string) string {
	switch text = strings.TrimSpace(text); {
	case text == ValueBoolean:
		return ValueBoolean
	case strings.HasSuffix(text, "valid date"):
		return ValueDate
	case strings.HasPrefix(text, "<"):
		return ValueNumber
	case strings.HasSuffix(text, "Database key"):
		return ValueKey
	}

	return ""
}

// parseExample reads the examples an entry writes of its key with a block, as "add_opinion = {
// modifier = X target = Z }", into what the block holds. The entry of a list's effect writes the
// keys that narrow the list under the key of its trigger, as every_trait_in_category's does in
// "any_trait_in_category = { category = fame/health/etc }".
func parseExample(definition *Field, text string) {
	keys := regexp.QuoteMeta(strings.TrimSuffix(definition.Key, ":"))
	if list := listEffect.FindStringSubmatch(definition.Key); list != nil {
		keys += "|any_" + list[1]
	}

	opening := regexp.MustCompile(`\b(?:` + keys + `)\s*=\s*\{`)
	for _, start := range opening.FindAllStringIndex(text, -1) {
		tree := jomini.Parse(text[start[0]:])
		if len(tree.Statements) > 1 {
			takeExample(definition, tree, 1)
		}
	}
}

// listEffect is the key of an effect that runs through a list, as random_vassal.
var listEffect = regexp.MustCompile(`^(?:every|ordered|random)_(\w+)$`)

// What an example writes in a block that holds script, as "every_vassal = { limit = { <triggers> }
// <effects> }", "random = { chance = X effects... }" and "... triggers ..." do. exampleField is a
// key the block may leave out, with what it takes, as <count=num/all> and <desc = string>.
var (
	exampleEffects  = regexp.MustCompile(`<[a-z ]*effects?>|\.\.\. ?effects|effects ?\.\.\.`)
	exampleTriggers = regexp.MustCompile(`<[a-z ]*triggers?>|\.\.\. ?triggers|some triggers`)
	exampleField    = regexp.MustCompile(`<(\w+) ?= ?([\w/]+)>`)
)

// takeExample gives a field what one block of an example holds: script where the example writes
// so, and the keys it gives a value as the field's own, each with what its own block holds in
// turn. Where it writes keys and no script, the block holds only them. A key written as several
// between slashes, as days/months/years, is each. An entry may write its key twice, once with a
// filter alone, as "any_vassal = { vassal_stance = parochial }": the script of the other stands.
func takeExample(field *Field, tree *jomini.Tree, block int32) {
	// Script written in a block inside this one is that block's, so written leaves those out.
	written, last := "", tree.Statements[block].Block.Start
	for child := range tree.Children(block) {
		statement := tree.Statements[child]
		keys := tree.TextAt(statement.Key)
		if statement.IsBlock() {
			written += tree.Text[last:statement.Block.Start]
			last = statement.Block.End
		}

		if tree.TextAt(statement.Operator) != "=" || !jomini.Classify(strings.ReplaceAll(keys, "/", "")).IsIdentifier() {
			continue
		}

		for key := range strings.SplitSeq(keys, "/") {
			own := buildField(&field.Fields, key, SourceDumps)
			if statement.IsBlock() {
				takeExample(own, tree, child)
			}
		}
	}

	written += tree.Text[last:tree.Statements[block].Block.End]
	for _, stated := range exampleField.FindAllStringSubmatch(written, -1) {
		takeExampleValue(buildField(&field.Fields, stated[1], SourceDumps), stated[2])
	}

	holds := ValueFields
	switch {
	case exampleEffects.MatchString(written):
		holds = ValueEffects
	case exampleTriggers.MatchString(written):
		holds = ValueTriggers
	case len(field.Fields) == 0:
		return
	}

	if field.Value == ValueFields {
		field.Value = ""
	}

	field.resolveValue(holds, SourceDumps)
}

// takeExampleValue gives a field what an example says it takes: yes/no, or a number with the words
// that may stand in its place, as num/all. Any other text, as string or x, only stands for a value
// and says nothing.
func takeExampleValue(field *Field, text string) {
	// numberTerms are what the dumps write for a number.
	numberTerms := []string{"num", "fixed_point"}

	terms := strings.Split(text, "/")
	isNumber := func(term string) bool { return slices.Contains(numberTerms, term) }
	switch {
	case text == ValueBoolean:
		field.resolveValue(ValueBoolean, SourceDumps)
	case field.Value == "" && slices.ContainsFunc(terms, isNumber):
		field.resolveValue(ValueNumber, SourceDumps)
		for _, term := range terms {
			if !isNumber(term) {
				field.Choices = append(field.Choices, term)
			}
		}
	}
}

// noScopes are the words the dumps write where an entry has no scope type: none in every game's
// effects.log and triggers.log, none/any in Europa Universalis V's, all in custom_localization.log.
var noScopes = []string{"none", "all", "none/any"}

// splitScopes returns the scope types a line lists between commas, without the words the dumps
// write for no scope type. It returns nil for a line that lists none.
func splitScopes(text string) []string {
	var scopes []string
	for _, scope := range splitList(text) {
		if !slices.Contains(noScopes, scope) {
			scopes = append(scopes, scope)
		}
	}

	return scopes
}

// splitList returns what a text lists between commas, trimmed, without empty pieces.
func splitList(text string) []string {
	var listed []string
	for piece := range strings.SplitSeq(text, ",") {
		if piece = strings.TrimSpace(piece); piece != "" {
			listed = append(listed, piece)
		}
	}

	return listed
}

// keyLine is a line that is only a key and a colon, which opens an entry in several dump files.
var keyLine = regexp.MustCompile(`^([A-Za-z0-9_$]+):$`)

// modifierLine is a line of modifiers.log that lists one modifier with its categories, as "Tag:
// stress_gain_mult, Categories: character" does.
var modifierLine = regexp.MustCompile(`^Tag:\s*([^,\s]+)`)

// parseModifiers reads modifiers.log, which writes a modifier's key after "Tag:" or alone before a
// colon.
func parseModifiers(database *Database, text string) {
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, " \t\r\n")
		if modifier := modifierLine.FindStringSubmatch(line); modifier != nil {
			buildField(&database.Definitions, modifier[1], SourceDumps)
		} else if keyLine.MatchString(line) {
			buildField(&database.Definitions, strings.TrimSuffix(line, ":"), SourceDumps)
		}
	}
}

// parseStartScopes reads on_actions.log or custom_localization.log: each definition, and the scope
// type script starts in there, which the entry writes after the given heading.
func parseStartScopes(database *Database, text, heading string) {
	for head, body := range parseSections(text, true) {
		if key, ok := strings.CutSuffix(head, ":"); ok {
			buildField(&database.Definitions, key, SourceDumps).OutputScopes = splitScopes(parsePairs(body)[heading])
		}
	}
}

// pairLine is a line of an entry written "Key: value".
var pairLine = regexp.MustCompile(`^\s*([A-Za-z ]+?):\s*(.*)$`)

// parsePairs returns the "Key: value" lines of an entry, by key.
func parsePairs(body []string) map[string]string {
	pairs := map[string]string{}
	for _, line := range body {
		if pair := pairLine.FindStringSubmatch(line); pair != nil {
			pairs[pair[1]] = strings.TrimSpace(pair[2])
		}
	}

	return pairs
}

// parseScopeTypes reads event_scopes.log: each scope type, described by the lines that say whether
// triggers are checked and effects run in it.
func parseScopeTypes(database *Database, text string) {
	var scopeType *Field
	for line := range strings.Lines(text) {
		switch line = strings.TrimSpace(line); {
		case keyLine.MatchString(line):
			scopeType = buildField(&database.Definitions, strings.TrimSuffix(line, ":"), SourceDumps)
		case scopeType != nil && line != "":
			scopeType.Description = strings.TrimSpace(scopeType.Description + "\n" + line)
		}
	}
}

// dataFunctionLine is the first line of a data function's entry: its key and, in parentheses, its
// arguments, as "Character.GetName( Arg0 )".
var dataFunctionLine = regexp.MustCompile(`^(\S+?)\s*(?:\(\s*(.*?)\s*\))?$`)

// selfDataFunctions return the object they are called on. The dumps give their return type as
// [unregistered], so the data type they belong to is taken.
var selfDataFunctions = []string{"Self", "AccessSelf"}

// parseDataTypes reads one of the data types files into the data types, each a definition whose
// fields are its data functions. A data function belongs to the data type written before its dot,
// or to the global one, and leads to the data type it returns. Of one listed twice, the first
// entry is kept.
func parseDataTypes(database *Database, text string) {
	for head, body := range parseSections(text, false) {
		declared := dataFunctionLine.FindStringSubmatch(head)
		if declared == nil {
			continue
		}

		pairs := parsePairs(body)
		definitionType := pairs["Definition type"]
		owner, key := GlobalDataType, declared[1]
		if !strings.HasPrefix(definitionType, "Global ") {
			owner, key, _ = strings.Cut(declared[1], ".")
		}

		dataType := buildField(&database.Definitions, owner, SourceDumps)
		if _, isListed := dataType.Fields[key]; definitionType == "Type" || key == "" || isListed {
			continue
		}

		returns := pairs["Return type"]
		if slices.Contains(selfDataFunctions, key) && owner != GlobalDataType {
			returns = owner
		}

		function := buildField(&dataType.Fields, key, SourceDumps)
		function.Description, function.OutputScopes = pairs["Description"], []string{returns}
	}
}
