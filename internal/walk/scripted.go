package walk

import (
	"maps"
	"slices"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/schema"
)

// scripted.go reads what files define for other files to call, and which copy of each the game
// keeps: scripted definitions with the summary their calls read, modifier types, event namespaces
// and widget types, and the starts EU5's bookmarks name.

// A fileCopy is a scripted copy with its file's position in the mounts, which orders it among the
// copies of its key.
type fileCopy struct {
	file int32
	schema.ScriptedCopy
}

// A parameterFact is what one place in a scripted definition's body says a parameter takes.
type parameterFact struct {
	Parameter string

	// Prefix is the event target whose colon the parameter is written after, as scope in
	// scope:$TARGET$, and "" for a parameter written as a field's value, whose Field it is.
	Prefix string
	Field  *schema.Field
}

// DefineVanilla puts what the game's own files define into the schema, in place of what was
// there. Each called database's definitions become the copies the game keeps, and the modifier
// types, the event namespaces and the widget types the files define are added. A file the game
// does not read, as one that another file at its path replaces, gives nothing. The mounts are
// the game's alone. Parse must be safe to call from several goroutines at once.
func DefineVanilla(gameSchema *schema.Schema, mounts *files.Mounts, parse func(path string) (*jomini.Tree, error)) {
	for _, database := range gameSchema.Databases {
		if len(database.Declaration.Callers) > 0 || database.Name == gameSchema.ModifierTypes ||
			database.Name == schema.EventNamespaces {
			database.Definitions = map[string]*schema.Definition{}
		}
	}

	gameSchema.VanillaDefinitions = DefineFiles(gameSchema, mounts.Files, parse)
	copies := map[string][]fileCopy{}
	for _, defined := range gameSchema.VanillaDefinitions {
		file, isLoaded := findLoaded(mounts, defined.File)
		if !isLoaded {
			continue
		}

		for _, definition := range defined.Definitions {
			gameSchema.Databases[definition.Database].Definitions[definition.Key] = definition
		}

		gameSchema.DeclareWidgets(defined.Widgets)
		for _, scripted := range defined.Copies {
			key := gameSchema.ToWinnerKey(scripted.Copy.Database, scripted.Copy.Key)
			copies[key] = append(copies[key], fileCopy{file: file, ScriptedCopy: scripted})
		}
	}

	var winners []schema.ScriptedCopy
	for key := range copies {
		winner, ok := resolveScripted(gameSchema, mounts, copies[key])
		if !ok {
			continue
		}

		database := gameSchema.Databases[winner.Copy.Database]
		database.Definitions[strings.TrimPrefix(key, database.Name+":")] = winner.Definition
		winners = append(winners, winner.ScriptedCopy)
	}

	resolveArguments(gameSchema, winners, nil)
}

// ResolveWinners returns the definitions a workspace's calls find where its mods change the
// game's, by database and key as LookupScripted takes them: the copy the game keeps of each key a
// mod's script file defines, or of a key the game defines in a file it does not read, and nil
// where it keeps none. The mods' modifier types and event namespaces are added as they are. A
// file the game does not read defines nothing, and a mod's copy never replaces an effect, a
// trigger or an event target the dumps declare. The mods are what DefineFiles gives for the mods'
// files, and the mounts are the workspace's.
func ResolveWinners(
	gameSchema *schema.Schema, mounts *files.Mounts, mods []schema.FileDefinitions,
) map[string]*schema.Definition {
	copies, changed := map[string][]fileCopy{}, map[string]bool{}
	for _, defined := range gameSchema.VanillaDefinitions {
		file, isLoaded := findLoaded(mounts, defined.File)
		for _, scripted := range defined.Copies {
			key := gameSchema.ToWinnerKey(scripted.Copy.Database, scripted.Copy.Key)
			if !isLoaded {
				changed[key] = true
				continue
			}

			copies[key] = append(copies[key], fileCopy{file: file, ScriptedCopy: scripted})
		}
	}

	winners := map[string]*schema.Definition{}
	for _, defined := range mods {
		file, isLoaded := findLoaded(mounts, defined.File)
		if !isLoaded || defined.File.Format != files.FormatScript {
			continue
		}

		for _, definition := range defined.Definitions {
			winners[gameSchema.ToWinnerKey(definition.Database, definition.Key)] = definition
		}

		for _, scripted := range defined.Copies {
			if _, isDumps := gameSchema.FindDefinition(scripted.Copy.Key); isDumps {
				continue
			}

			key := gameSchema.ToWinnerKey(scripted.Copy.Database, scripted.Copy.Key)
			changed[key] = true
			copies[key] = append(copies[key], fileCopy{file: file, ScriptedCopy: scripted})
		}
	}

	var modded []schema.ScriptedCopy
	for key := range changed {
		winner, ok := resolveScripted(gameSchema, mounts, copies[key])
		if ok && mounts.Files[winner.file].Origin != files.OriginVanilla {
			// resolveArguments adds to the winner's summary, and the mod's file definitions keep
			// the summary as the file defines it
			winner.Definition = cloneSummary(winner.Definition)
			modded = append(modded, winner.ScriptedCopy)
		}

		winners[key] = winner.Definition
	}

	resolveArguments(gameSchema, modded, winners)

	return winners
}

// DefineFiles returns what each of the files defines for other files to call, in the order given,
// leaving out a file that defines nothing. A file that cannot be read defines nothing. The files
// are parsed on several goroutines at once, so parse must be safe to call from several.
func DefineFiles(
	gameSchema *schema.Schema, list []files.File, parse func(path string) (*jomini.Tree, error),
) []schema.FileDefinitions {
	list = slices.DeleteFunc(slices.Clone(list), func(file files.File) bool { return !defines(gameSchema, file) })
	defined := make([]schema.FileDefinitions, len(list))
	contexts := make([][]Context, files.Workers)
	files.Each(len(list), func(worker, position int) {
		// a file that cannot be read defines nothing, as the game reads nothing of it
		if tree, err := parse(list[position].Path); err == nil {
			defined[position], contexts[worker] = DefineFile(gameSchema, tree, list[position], contexts[worker])
		}
	})

	return slices.DeleteFunc(defined, func(file schema.FileDefinitions) bool {
		return len(file.Copies)+len(file.Definitions)+len(file.Widgets) == 0
	})
}

// DefineFile returns what one parsed file defines for other files to call. Each scripted
// definition's parameters take what its body says they take. The contexts reuse the given slice
// as Walk's do.
func DefineFile(
	gameSchema *schema.Schema, tree *jomini.Tree, file files.File, contexts []Context,
) (schema.FileDefinitions, []Context) {
	contexts = walkDeclarations(gameSchema, tree, file, nil, contexts)
	defined := schema.FileDefinitions{File: file}
	for _, statement := range contexts[0].Namespaces {
		namespace := tree.Unquoted(tree.Statements[statement].Value)
		defined.Definitions = append(defined.Definitions, &schema.Definition{Database: schema.EventNamespaces, Key: namespace})
	}

	for statement := int32(0); statement < int32(len(contexts)); statement++ {
		context := &contexts[statement]
		if !context.Defines || context.Category != CategoryDefinition {
			continue
		}

		scripted := defineCopy(gameSchema, &defined, tree, statement, *context.Copy)
		if scripted == nil {
			continue
		}

		// a body defines nothing for other files: it says what the parameters take
		resolveParameters(gameSchema, scripted, tree, statement, contexts)
		statement = tree.Statements[statement].Last - 1
	}

	return defined, contexts
}

// defines reports whether a file may define something other files call by key: a GUI file, or a
// script file of a called database, of the modifier types or of the events, which declare
// namespaces.
func defines(gameSchema *schema.Schema, file files.File) bool {
	if file.Format == files.FormatGUI {
		return true
	}

	database, ok := gameSchema.FindDatabase(file)
	if !ok || file.Format != files.FormatScript {
		return false
	}

	databaseType := database.Declaration.DatabaseType

	return len(database.Declaration.Callers) > 0 || databaseType == schema.TypeModifier || databaseType == schema.TypeEvent
}

// defineCopy adds what one statement defines where other files can call it: a modifier type with
// what a modifier of its key takes, a widget type with the type it is built on, and a scripted
// definition with its summary. It returns the definition whose body says what its parameters
// take, and nil for none.
func defineCopy(
	gameSchema *schema.Schema, defined *schema.FileDefinitions, tree *jomini.Tree, statement int32, copied schema.Copy,
) *schema.Definition {
	// a modifier type writes boolean = yes where its modifier takes yes or no, not a number
	const booleanKey = "boolean"

	database := gameSchema.Databases[copied.Database]
	if database == nil {
		return nil
	}

	declaration := database.Declaration
	if declaration.DatabaseType == schema.TypeModifier {
		expected := schema.Expected{ValueType: schema.ValueTypeNumber, Values: true}
		if value, _ := tree.FindChildValue(statement, booleanKey); value == schema.Yes {
			expected = schema.Expected{ValueType: schema.ValueTypeBoolean}
		}

		defined.Definitions = append(defined.Definitions, &schema.Definition{
			Database: database.Name, Key: copied.Key,
			Field: &schema.Field{Facts: schema.Facts{
				Value: schema.Fact[schema.Expected]{Value: expected, Source: schema.SourceDefinitions},
			}},
		})
	}

	isWidgetType := slices.Contains(declaration.Callers, schema.GUIWidgetTypeCalls)
	if base := tree.Unquoted(tree.Statements[statement].Tag); base != "" && isWidgetType {
		defined.Widgets = append(defined.Widgets, base)
	}

	if copied.Local || len(declaration.Callers) == 0 {
		return nil
	}

	if isWidgetType {
		defined.Widgets = append(defined.Widgets, copied.Key)
	}

	scripted := schema.ScriptedCopy{Copy: copied}
	scripted.Definition, scripted.Arguments = makeScripted(database, copied.Key, tree, statement)
	defined.Copies = append(defined.Copies, scripted)
	if !declaration.Parameters {
		return nil
	}

	return scripted.Definition
}

// resolveScripted returns the copy the game keeps among the copies of one key, each in a file it
// reads. It returns false where it keeps none.
func resolveScripted(gameSchema *schema.Schema, mounts *files.Mounts, copies []fileCopy) (fileCopy, bool) {
	if len(copies) == 0 {
		return fileCopy{}, false
	}

	winnerRule := gameSchema.Databases[copies[0].Copy.Database].WinnerRule
	ordered, winner, ok := schema.ResolveWinner(mounts, winnerRule, copies, func(copied fileCopy) (int32, schema.Copy) {
		return copied.file, copied.Copy
	})
	if !ok {
		return fileCopy{}, false
	}

	return ordered[winner.Position], true
}

// resolveArguments gives each parameter that a scripted definition passes on as an argument of
// another call what that argument takes, and the key the callee saves it under: where my_effect
// writes other_effect = { TARGET = $WHO$ }, its WHO takes what TARGET takes. It repeats until a
// pass learns nothing new, since a callee may learn from its own callees.
func resolveArguments(gameSchema *schema.Schema, copies []schema.ScriptedCopy, winners map[string]*schema.Definition) {
	for hasNew := true; hasNew; {
		hasNew = false
		for _, scripted := range copies {
			for _, argument := range scripted.Arguments {
				if callee, _, ok := gameSchema.FindScripted(winners, argument.Callee, files.FormatScript); ok {
					hasNew = takeArgument(scripted.Definition, callee, argument) || hasNew
				}
			}
		}
	}
}

// resolveParameters gives each parameter of the scripted definition a statement makes what the
// places its body writes the parameter say it takes, as the body's contexts have them walked. A
// place that names a database wins over one that does not, and otherwise the first place wins.
func resolveParameters(
	gameSchema *schema.Schema, scripted *schema.Definition, tree *jomini.Tree, statement int32, contexts []Context,
) {
	for position := statement + 1; position < tree.Statements[statement].Last; position++ {
		for _, fact := range listParameterFacts(tree, position, &contexts[position]) {
			parameter, expected := scripted.Field.FindChild(fact.Parameter), findParameterFact(gameSchema, fact)
			if parameter != nil && isBetterFact(expected, parameter.Value) {
				parameter.Value = expected
			}
		}
	}
}

// findParameterFact returns what one place a parameter is written says it takes. After an event
// target's colon it is a key of the event target's database. As a field's value it is what the
// field takes, firm only where that is a database's key: a number or a choice fits the field but
// need not fit every call.
func findParameterFact(gameSchema *schema.Schema, fact parameterFact) schema.Fact[schema.Expected] {
	if fact.Field == nil {
		database, _ := gameSchema.LookupPrefixDatabase(fact.Prefix)
		if database == "" {
			return schema.Fact[schema.Expected]{}
		}

		return schema.Fact[schema.Expected]{
			Value: schema.Expected{ValueType: schema.ValueTypeReference, Database: database}, Source: schema.SourceDefinitions,
		}
	}

	expected := fact.Field.Value
	if expected.IsStated() && !expected.Value.NamesDatabase() {
		expected.Source = schema.SourceGuess
	}

	return expected
}

// ListSetups returns the start setup folders that the bookmarks the game reads name, sorted and
// each once. Of several copies of one bookmark, REPLACE: ones among them, only the copy the game
// keeps names a start. A file that cannot be read names none. The game's mounts give the game's
// starts, and a workspace's the workspace's.
func ListSetups(dialect *schema.Dialect, mounts *files.Mounts, parse func(path string) (*jomini.Tree, error)) []string {
	if dialect.BookmarkFolder == "" {
		return nil
	}

	// A bookmark is one copy of a bookmark, with its file's position in the mounts and the folder
	// it names.
	type bookmark struct {
		file   int32
		copied schema.Copy
		folder string
	}

	copies := map[string][]bookmark{}
	for _, file := range mounts.ListLoaded(dialect.BookmarkFolder+"/", files.FormatScript) {
		tree, err := parse(file.Path)
		if err != nil {
			// a file that cannot be read names no start, as the game reads nothing of it
			continue
		}

		position, _ := mounts.FindFile(file.Path)
		for statement := range tree.Children(0) {
			entryMode, key := dialect.SplitEntryMode(tree.Unquoted(tree.Statements[statement].Key))
			folder, _ := tree.FindChildValue(statement, dialect.SetupKey)
			copied := schema.Copy{Key: key, Statement: statement, EntryMode: entryMode}
			copies[key] = append(copies[key], bookmark{file: position, copied: copied, folder: folder})
		}
	}

	declaration, _ := dialect.FindDeclaration(dialect.BookmarkFolder)
	declaration.Folder = dialect.BookmarkFolder
	winnerRule := dialect.ResolveWinnerRule(declaration, schema.ToDatabase(dialect.BookmarkFolder))

	var setups []string
	for _, bookmarks := range copies {
		ordered, winner, ok := schema.ResolveWinner(mounts, winnerRule, bookmarks, func(copied bookmark) (int32, schema.Copy) {
			return copied.file, copied.copied
		})
		if ok && ordered[winner.Position].folder != "" {
			setups = append(setups, ordered[winner.Position].folder)
		}
	}

	slices.Sort(setups)

	return slices.Compact(setups)
}

// ListParameters returns the parameters a scripted definition's block writes, as $TARGET$, each as
// a field its calls may give. A parameter has a default only where every use of it writes one, as
// $SIZE|10$, and then it is the first.
func ListParameters(tree *jomini.Tree, statement int32) *schema.Field {
	parameters := &schema.Field{}
	noDefault := map[string]bool{}
	for position := statement + 1; position < tree.Statements[statement].Last; position++ {
		current := tree.Statements[position]
		for _, span := range []jomini.Span{current.Key, current.Tag, current.Value} {
			for _, parameter := range jomini.ListParameters(tree.TextAt(span), span.Start) {
				key := tree.TextAt(parameter.Key)
				argument := parameters.BuildChild(key, schema.SourceDefinitions)
				argument.Vanilla.Count++

				// A closing $ right after the key writes no default. A bar writes one, even an
				// empty one.
				switch {
				case parameter.Span.End == parameter.Key.End+1:
					noDefault[key] = true
					argument.Default = schema.Fact[string]{}

				case !noDefault[key] && !argument.Default.IsStated():
					argument.Default = schema.Fact[string]{Value: tree.TextAt(parameter.Default), Source: schema.SourceVanilla}
				}
			}
		}
	}

	return parameters
}

// makeScripted returns the summary of the scripted definition a statement makes, which its calls
// read in place of its body: a widget type with the data call its block writes as its
// datacontext, or, where the database takes parameters, a definition with its parameters and the
// keys it saves. It also returns the parameters the body gives as arguments of other calls.
func makeScripted(
	database *schema.Database, key string, tree *jomini.Tree, statement int32,
) (*schema.Definition, []schema.ParameterArgument) {
	scripted := &schema.Definition{Database: database.Name, Key: key}
	child, ok := tree.FindChild(statement, schema.GUIContextKey)
	if ok && slices.Contains(database.Declaration.Callers, schema.GUIWidgetTypeCalls) {
		if dataCall, isDataCall := tree.ParseBracketed(tree.Statements[child].Value); isDataCall {
			scripted.BaseDataCall = &dataCall
		}
	}

	if !database.Declaration.Parameters {
		return scripted, nil
	}

	var arguments []schema.ParameterArgument
	scripted.Field = ListParameters(tree, statement)
	scripted.Saves, arguments = listSaves(tree, statement)

	return scripted, arguments
}

// listSaves returns each parameter a scripted definition's body saves a key under, as
// save_scope_as = $KEY$ does, with the database of the key, and each parameter it gives as an
// argument of another call.
func listSaves(tree *jomini.Tree, statement int32) (map[string]string, []schema.ParameterArgument) {
	saves := map[string]string{}
	var arguments []schema.ParameterArgument
	for position := statement + 1; position < tree.Statements[statement].Last; position++ {
		current := tree.Statements[position]
		parameter, isWhole := findParameter(tree.Unquoted(current.Value))
		if !isWhole || current.Key.IsEmpty() {
			continue
		}

		key, holder := tree.Unquoted(current.Key), tree.Unquoted(tree.Statements[current.Parent].Key)
		database, _, isSaved := findSaved(savingKeys, holder, key)
		switch {
		case isSaved:
			saves[parameter] = database
		case current.Parent != statement:
			arguments = append(arguments, schema.ParameterArgument{Callee: holder, Argument: key, Parameter: parameter})
		}
	}

	return saves, arguments
}

// findParameter returns the key of the parameter a text is, as TARGET for $TARGET$. It returns
// false unless the whole text is one parameter.
func findParameter(text string) (string, bool) {
	parameters := jomini.ListParameters(text, 0)
	if len(parameters) == 0 || parameters[0].Span != (jomini.Span{End: len(text)}) {
		return "", false
	}

	return text[parameters[0].Key.Start:parameters[0].Key.End], true
}

// listParameterFacts returns the places in one statement of a scripted definition's body that say
// what a parameter takes: a parameter written whole after an event target's colon, or as a field's
// value. A key that is an event target says nothing, and an argument of another call says nothing
// here: what it takes is passed on as a ParameterArgument.
func listParameterFacts(tree *jomini.Tree, statement int32, context *Context) []parameterFact {
	current := tree.Statements[statement]
	var facts []parameterFact
	for _, span := range []jomini.Span{tree.UnquotedSpan(current.Key), tree.UnquotedSpan(current.Value)} {
		for _, step := range jomini.SplitChain(tree.TextAt(span), span.Start) {
			if parameter, isWhole := findParameter(tree.TextAt(step.Key)); isWhole && !step.Prefix.IsEmpty() {
				facts = append(facts, parameterFact{Parameter: parameter, Prefix: tree.TextAt(step.Prefix)})
			}
		}
	}

	parameter, isWhole := findParameter(tree.Unquoted(current.Value))
	if isWhole && context.Field != nil && context.Category != CategoryEventTarget && context.Parent.Callee == nil {
		facts = append(facts, parameterFact{Parameter: parameter, Field: context.Field})
	}

	return facts
}

// takeArgument gives a parameter what the argument it is passed on as takes, and the key the
// callee saves that argument under, where these are new or better. It reports whether it gave
// anything.
func takeArgument(scripted, callee *schema.Definition, argument schema.ParameterArgument) bool {
	hasNew := false
	if database, ok := callee.Saves[argument.Argument]; ok && scripted.Saves[argument.Parameter] == "" {
		scripted.Saves[argument.Parameter] = database
		hasNew = true
	}

	parameter, given := scripted.Field.FindChild(argument.Parameter), callee.Field.FindChild(argument.Argument)
	if parameter != nil && given != nil && isBetterFact(given.Value, parameter.Value) {
		parameter.Value = given.Value
		hasNew = true
	}

	return hasNew
}

// cloneSummary returns a copy of a scripted definition whose saves and parameters can change
// without changing the original.
func cloneSummary(scripted *schema.Definition) *schema.Definition {
	clone := *scripted
	clone.Saves = make(map[string]string, len(scripted.Saves))
	maps.Copy(clone.Saves, scripted.Saves)
	if scripted.Field != nil {
		clone.Field = &schema.Field{Children: make(map[string]*schema.Field, len(scripted.Field.Children))}
		for key, parameter := range scripted.Field.Children {
			copied := *parameter
			clone.Field.Children[key] = &copied
		}
	}

	return &clone
}

// findLoaded returns a file's position in the mounts, and whether the game reads it.
func findLoaded(mounts *files.Mounts, file files.File) (int32, bool) {
	position, ok := mounts.FindFile(file.Path)

	return position, ok && mounts.IsLoaded(position)
}

// isBetterFact reports whether a new fact should replace what a parameter is known to take: it
// takes nothing known yet, or only the new fact names a database.
func isBetterFact(fact, current schema.Fact[schema.Expected]) bool {
	if !fact.IsStated() {
		return false
	}

	return !current.IsStated() || fact.Value.NamesDatabase() && !current.Value.NamesDatabase()
}
