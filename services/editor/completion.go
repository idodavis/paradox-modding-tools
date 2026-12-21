package editor

import (
	"cmp"
	"slices"
	"strings"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loadorder"
	"paradox-modding-tools/internal/schema"
)

// A Completion is one thing the editor offers to write at a position.
type Completion struct {
	// Name is what is listed, and what is written where it is chosen.
	Name string `json:"name"`

	// Label is what it is, as trait or effect, and Sentence what the game's documentation says of
	// it. Each is "" where there is none.
	Label    string `json:"label,omitempty"`
	Sentence string `json:"sentence,omitempty"`

	// Rank orders the list, the lowest first: rankKeyword or one of the constants beside it.
	Rank int `json:"rank"`

	// IsKey is whether it is written as a statement's key, with an equals sign after it, and
	// TakesBlock whether the game writes that key with a block alone.
	IsKey      bool `json:"isKey,omitempty"`
	TakesBlock bool `json:"takesBlock,omitempty"`

	// Image is the path on disk of the image it names, and "" where it names none.
	Image string `json:"image,omitempty"`
}

// The ranks of a completion, the first listed first.
const (
	// rankKeyword is a keyword of script, and a word a key takes one of.
	rankKeyword = iota + 1

	// rankScript is an effect, a trigger, a definition that script calls, and a link.
	rankScript

	// rankName is a key of the block's own, and a definition's key.
	rankName
)

// A CompletionList is what the editor offers to write at one position, in the order it lists it.
type CompletionList struct {
	Completions []Completion `json:"completions"`

	// Range is the text a chosen completion is written over: the word being typed up to the
	// position, and of a chain its last step.
	Range jomini.Range `json:"range"`

	// IsTrimmed is whether the limit left completions out, so the editor asks again as typing
	// narrows the list.
	IsTrimmed bool `json:"isTrimmed"`
}

// A Signature is what the scripted definition takes whose call a position is in.
type Signature struct {
	// Name is the key the definition is called by, "" where the position is in no call, and
	// Parameters each parameter the definition's block uses.
	Name       string   `json:"name"`
	Parameters []string `json:"parameters"`

	// Active is the place in Parameters of the one the position is in, and -1 for none.
	Active int `json:"active"`
}

// A typedWord is the word being typed at a position of a file of script, up to the position.
type typedWord struct {
	// chain is the word whole, and step where its last step starts in the file: after its last dot,
	// and after the colon of a prefix.
	chain string
	step  int

	// key is the key of the statement the word is the value of, and empty where it is typed as a
	// key or alone.
	key jomini.Span
}

// ListCompletions returns what may be written at a line and a column of a file, both as an editor
// counts them, in the file's text as it is typed. At a key it is what the block around it holds,
// and at a value what its key takes. After a dot it is the links that run in the scope the chain
// so far leads to, and after a prefix's colon the names the prefix takes. The list holds what
// has the typed word in it, and nothing for a file that is no script and for a number.
func (s *Service) ListCompletions(path string, line, column int) (CompletionList, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return CompletionList{}, err
	}

	loadOrder := open.LoadOrder
	walked := loadOrder.FindDocument(path)
	if walked.Tree == nil {
		return CompletionList{}, nil
	}

	text, lines := walked.Text.Text, walked.SplitLines()
	offset := jomini.ToOffset(text, lines, line, column)
	typed := findTyped(loadOrder.Schema, text, offset)
	if jomini.Classify(typed.chain) == jomini.TokenNumber {
		return CompletionList{}, nil
	}

	around := walked.ListRecordsAt(line, column)
	var taken *schema.Field
	if !typed.key.IsEmpty() {
		at := jomini.ToRange(text, lines, typed.key)
		written := walked.ListRecordsAt(at.StartLine, at.StartColumn)
		if len(written) > 0 && written[len(written)-1].Key == text[typed.key.Start:typed.key.End] {
			around, taken = written, written[len(written)-1].Field
		}
	}

	list := CompletionList{Range: jomini.ToRange(text, lines, jomini.Span{Start: typed.step, End: offset})}
	lead := typed.chain[:len(typed.chain)-(offset-typed.step)]
	holder, hasHolder := findHolder(walked.Tree, around, offset)
	isFile := taken != nil && taken.TakenValue() == schema.ValueFile
	switch {
	case !typed.key.IsEmpty() && (isFile || strings.Contains(typed.chain, "/")):
		list.Completions = listFiles(loadOrder, typed.chain)
	case strings.HasSuffix(lead, ":"):
		list.Completions = listPrefixed(loadOrder, lead, around, path)
	case lead != "":
		list.Completions = listLinks(loadOrder.Schema, findLed(loadOrder.Schema, lead), typed.key.IsEmpty())
	case taken != nil:
		list.Completions = listValues(loadOrder, taken, around, path, text[typed.step:offset])
	case typed.key.IsEmpty() && hasHolder:
		list.Completions = listKeys(loadOrder, holder, path)
	}

	list.Completions, list.IsTrimmed = narrowCompletions(list.Completions, text[typed.step:offset])
	for position, completion := range list.Completions {
		if completion.Label == "" && completion.IsKey {
			list.Completions[position].Label = labelMade(loadOrder, completion.Name, holder.Holds, path)
		}
	}

	return list, nil
}

// narrowCompletions returns the completions that have the typed word in them, in the order the
// list shows them, each name once, and whether the limit left some out. What begins with the
// word stands before what only has it, so the limit keeps it. Then the order is by rank and name.
func narrowCompletions(completions []Completion, typed string) (narrowed []Completion, isTrimmed bool) {
	// limit is how many completions a list holds at most.
	const limit = 200

	word := strings.ToLower(typed)
	begins := func(completion Completion) int {
		if strings.HasPrefix(strings.ToLower(completion.Name), word) {
			return 0
		}

		return 1
	}
	completions = slices.DeleteFunc(completions, func(completion Completion) bool {
		return !strings.Contains(strings.ToLower(completion.Name), word)
	})
	slices.SortStableFunc(completions, func(completion, other Completion) int {
		return cmp.Or(
			cmp.Compare(begins(completion), begins(other)), cmp.Compare(completion.Rank, other.Rank),
			strings.Compare(completion.Name, other.Name),
		)
	})
	completions = slices.CompactFunc(completions, func(completion, other Completion) bool {
		return completion.Name == other.Name
	})
	if len(completions) > limit {
		return completions[:limit], true
	}

	return completions, false
}

// labelMade returns what a key that a definition makes for a list of the dumps is called, as
// scripted effect, and "" where no definition makes it.
func labelMade(loadOrder *loadorder.LoadOrder, key, listed, path string) string {
	definition, ok := loadOrder.Lookup(listed, key, path)
	if !ok {
		return ""
	}

	return loadOrder.Schema.Databases[definition.Database].SingularLabel
}

// DescribeSignature returns what the scripted definition takes whose call a line and a column of
// a file are in, both as an editor counts them, for the signature help: that of the innermost
// block there whose key calls a definition that uses parameters. Its Name is "" where there is
// none.
func (s *Service) DescribeSignature(path string, line, column int) (Signature, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return Signature{}, err
	}

	loadOrder := open.LoadOrder
	around := loadOrder.FindDocument(path).ListRecordsAt(line, column)
	for position, record := range slices.Backward(around) {
		called, ok := findCalled(loadOrder, record, path)
		if !ok {
			continue
		}

		signature := Signature{Name: record.Key, Parameters: listParameters(called), Active: -1}
		if position+1 < len(around) {
			signature.Active = slices.Index(signature.Parameters, around[position+1].Key)
		}

		return signature, nil
	}

	return Signature{}, nil
}

// findCalled returns the copy the game uses of the definition that the key of a block calls,
// given the block's record, and false where it calls none that uses parameters.
func findCalled(loadOrder *loadorder.LoadOrder, record document.Record, path string) (loadorder.Copy, bool) {
	if record.Reference == nil || record.Reference.Role != document.RoleRefers || record.Value != "" {
		return loadorder.Copy{}, false
	}

	definition, ok := loadOrder.Lookup(record.Reference.Database, record.Reference.Key, path)
	if !ok || len(definition.Copies) == 0 || len(definition.Copies[0].Parameters) == 0 {
		return loadorder.Copy{}, false
	}

	return definition.Copies[0], true
}

// listParameters returns the parameters the block of a definition's copy uses, each without its
// default.
func listParameters(defining loadorder.Copy) []string {
	parameters := make([]string, len(defining.Parameters))
	for position, parameter := range defining.Parameters {
		parameters[position], _, _ = strings.Cut(parameter, document.DefaultSeparator)
	}

	return parameters
}

// findTyped returns the word being typed at an offset of a text. A word ends at white space, a
// brace, a quote and an operator. It is typed as a value where an operator stands before it on
// its line. A chain begins with an event target: any other word with a dot is whole, as a path, a
// localization key and an event's key are.
func findTyped(gameSchema *schema.Schema, text string, offset int) typedWord {
	const (
		operators = "=<>!?"
		breaks    = " \t\r\n{}\"#" + operators
	)

	lineStart := strings.LastIndexByte(text[:offset], '\n') + 1
	start := strings.LastIndexAny(text[lineStart:offset], breaks) + 1 + lineStart
	typed := typedWord{chain: text[start:offset], step: start}
	first := document.ToStepKey(typed.chain, jomini.ParseChainStep(typed.chain, 0))
	step := strings.LastIndexAny(typed.chain, ".:")
	if step >= 0 && gameSchema.LookupEventTarget(first) != nil {
		typed.step = start + step + 1
	}

	before := strings.TrimRight(text[lineStart:start], " \t\"")
	key := strings.TrimRight(strings.TrimRight(before, operators), " \t")
	if len(key) < len(before) {
		typed.key = jomini.Span{Start: strings.LastIndexAny(key, breaks) + 1 + lineStart, End: lineStart + len(key)}
	}

	return typed
}

// findHolder returns the record of the innermost block an offset is inside the braces of, among
// the records of the statements around it, the outermost first, and false where it is in none.
func findHolder(tree *jomini.Tree, around []document.Record, offset int) (document.Record, bool) {
	for _, record := range slices.Backward(around) {
		statement, ok := tree.LookupStatementAt(record.Site.Range)
		if block := tree.Statements[statement].Block; ok && block.Start < offset && offset < block.End {
			return record, true
		}
	}

	return document.Record{}, false
}

// listKeys returns the keys a block may hold, given its record: the keys of its own field, the
// keys of the database its keys name, and among script the effects or the triggers that its scope
// supports, the definitions script calls there, the keys every such block may hold, and the links
// that run in its scope. Where a number is worked out it is a script value's keys and the
// effects that hold script, as if does.
func listKeys(loadOrder *loadorder.LoadOrder, holder document.Record, path string) []Completion {
	gameSchema := loadOrder.Schema
	words := gameSchema.HoverCardWords
	var list []Completion
	addFields := func(fields map[string]*schema.Field) {
		for key, field := range fields {
			if key != schema.CaseKey && key != jomini.NumberKey {
				list = append(list, makeKey(field, words[wordKey], rankName))
			}
		}
	}

	if holder.Field != nil {
		addFields(holder.Field.Fields)
		list = append(list, listNames(loadOrder, holder.Field.Keys, path)...)
	}

	if called, ok := findCalled(loadOrder, holder, path); ok {
		for _, parameter := range listParameters(called) {
			list = append(list, Completion{Name: parameter, Label: words[wordParameter], Rank: rankName, IsKey: true})
		}
	}

	listed := holder.Holds
	switch holder.Holds {
	case schema.ValueNumber:
		addFields(gameSchema.FindScriptValues().Fields)
		listed = schema.ValueEffects
	case schema.ValueModifiers:
		listed = schema.Modifiers
	}

	list = append(list, listScript(loadOrder, holder, listed, path)...)
	if holder.Holds == schema.ValueTriggers || holder.Holds == schema.ValueEffects {
		addFields(gameSchema.Databases[listed].Fields)
		list = append(list, listLinks(gameSchema, []string{holder.Scope}, true)...)
	}

	return list
}

// listScript returns the keys of a list of the dumps that a block may hold, given its record:
// those the list holds that the block's scope supports, and those the definitions of the load
// order make. Where a number is worked out, only the effects that hold script are written.
func listScript(loadOrder *loadorder.LoadOrder, holder document.Record, listed, path string) []Completion {
	gameSchema := loadOrder.Schema
	list, ok := gameSchema.Databases[listed]
	if !ok {
		return nil
	}

	var completions []Completion
	for _, key := range loadOrder.ListKeys(listed, path) {
		field := list.Definitions[key]
		isKeyword := field != nil && (field.Value == schema.ValueTriggers || field.Value == schema.ValueEffects)
		switch {
		case holder.Holds == schema.ValueNumber && !isKeyword:
		case field == nil:
			completions = append(completions, Completion{Name: key, Rank: rankScript, IsKey: true})
		case isKeyword && fitsScope(field, holder.Scope):
			completions = append(completions, makeKey(field, gameSchema.HoverCardWords[wordKeyword], rankKeyword))
		case fitsScope(field, holder.Scope):
			completions = append(completions, makeKey(field, list.SingularLabel, rankScript))
		}
	}

	return completions
}

// fitsScope reports whether a key of a list of the dumps is supported in a scope type. One that
// names no scope type is supported in each, and a scope that is not known supports each.
func fitsScope(field *schema.Field, scopeType string) bool {
	return scopeType == "" || len(field.Scopes) == 0 || slices.Contains(field.Scopes, scopeType)
}

// makeKey returns the completion of a key the schema has a field of, with what it is called.
// One whose value is a block alone takes a block.
func makeKey(field *schema.Field, label string, rank int) Completion {
	sentence := trimExamples(field.Description)
	takesBlock := field.PlainValue == "" && slices.Contains(
		[]string{schema.ValueTriggers, schema.ValueEffects, schema.ValueModifiers, schema.ValueFields}, field.Value,
	)

	return Completion{Name: field.Key, Label: label, Sentence: sentence, Rank: rank, IsKey: true, TakesBlock: takesBlock}
}

// listNames returns the keys that name a definition of a database for a file, and none for a key
// of no database that files define.
func listNames(loadOrder *loadorder.LoadOrder, database, path string) []Completion {
	named, ok := loadOrder.Schema.Databases[database]
	if !ok || !named.HasFiles() {
		return nil
	}

	var list []Completion
	for _, key := range loadOrder.ListKeys(database, path) {
		list = append(list, Completion{Name: key, Label: named.SingularLabel, Rank: rankName})
	}

	return list
}

// listValues returns what a key may be given as a plain value, given the records of the
// statements around it, the outermost first, and the text typed of the value: yes and no, the
// words of its own, the keys of the database it names, a script value's key where a listed key
// takes a number, the localization keys that begin with the typed text, and where it takes a
// scope, the event targets that lead to one it takes and the scopes its definition saves.
func listValues(
	loadOrder *loadorder.LoadOrder, taken *schema.Field, around []document.Record, path, typed string,
) []Completion {
	gameSchema := loadOrder.Schema
	value := taken.TakenValue()
	var list []Completion
	for _, choice := range taken.Choices {
		list = append(list, Completion{Name: choice, Rank: rankKeyword})
	}

	switch value {
	case schema.ValueBoolean:
		list = append(list, Completion{Name: "yes", Rank: rankKeyword}, Completion{Name: "no", Rank: rankKeyword})
	case schema.ValueLocalization:
		for _, key := range loadOrder.ListLocalizationKeys(typed) {
			list = append(list, Completion{Name: key, Label: gameSchema.ValueLabels[value], Rank: rankName})
		}
	case schema.ValueNumber:
		if _, isListed := gameSchema.FindList(taken); isListed {
			list = append(list, listNames(loadOrder, gameSchema.FindScriptValues().Key, path)...)
		}
	}

	names := listNames(loadOrder, value, path)
	if len(names) > 0 || len(taken.OutputScopes) == 0 {
		return append(list, names...)
	}

	eventTargets := gameSchema.Databases[schema.EventTargets]
	for key, target := range eventTargets.Definitions {
		if gameSchema.IsScope(taken, key) {
			list = append(list, makeLink(target, eventTargets.SingularLabel, false))
		}
	}

	for _, saved := range listSavedScopes(around[:1]) {
		saved.Name = document.SavedStep + saved.Name
		list = append(list, saved)
	}

	return list
}

// listPrefixed returns the names written after a prefix, given the chain up to its colon and the
// records of the statements around it, the outermost first: the scopes the definition saves
// after scope:, and else the keys of the database the prefix takes one of.
func listPrefixed(loadOrder *loadorder.LoadOrder, lead string, around []document.Record, path string) []Completion {
	prefix := strings.ToLower(lead[strings.LastIndex(lead, ".")+1:])
	if prefix == document.SavedStep {
		return listSavedScopes(around[:min(1, len(around))])
	}

	target := loadOrder.Schema.LookupEventTarget(prefix)
	if target == nil {
		return nil
	}

	return listNames(loadOrder, target.Value, path)
}

// listSavedScopes returns the scopes that the given records and what their blocks hold save, each
// by the key it is saved under.
func listSavedScopes(records []document.Record) []Completion {
	var list []Completion
	for _, record := range records {
		isSaved := record.Field != nil &&
			(record.Field.Value == schema.ValueSavedScope || record.Field.Value == schema.ValueTemporaryScope)
		if isSaved && record.Value != "" {
			list = append(list, Completion{Name: record.Value, Label: record.Field.Value, Rank: rankScript})
		}

		list = append(list, listSavedScopes(record.Records)...)
	}

	return list
}

// findLed returns the scope types the chain before a dot leads to, given the chain up to that
// dot: those its last step leads to, as the dumps declare them. It is nil where the step is no
// event target, and one unknown scope type where it leads to what the dumps do not declare, as
// root and a saved scope do.
func findLed(gameSchema *schema.Schema, lead string) []string {
	steps := jomini.SplitChain(strings.TrimSuffix(lead, "."), 0)
	target := gameSchema.LookupEventTarget(document.ToStepKey(lead, steps[len(steps)-1]))
	switch {
	case target == nil:
		return nil
	case len(target.OutputScopes) == 0:
		return []string{""}
	}

	return target.OutputScopes
}

// listLinks returns the event targets that run in one of the given scope types, and each where
// one of those is not known. isKey is whether a link is written as a statement's key.
func listLinks(gameSchema *schema.Schema, scopeTypes []string, isKey bool) []Completion {
	eventTargets := gameSchema.Databases[schema.EventTargets]
	var list []Completion
	for _, target := range eventTargets.Definitions {
		fits := func(scopeType string) bool { return fitsScope(target, scopeType) }
		if slices.ContainsFunc(scopeTypes, fits) {
			list = append(list, makeLink(target, eventTargets.SingularLabel, isKey))
		}
	}

	return list
}

// makeLink returns the completion of an event target. A prefix is written with its colon and
// leads on to its name, so it is no key.
func makeLink(target *schema.Field, label string, isKey bool) Completion {
	link := makeKey(target, label, rankScript)
	link.IsKey, link.TakesBlock = isKey && !strings.HasSuffix(target.Key, ":"), false

	return link
}

// listFiles returns the files the game reads whose paths, as script writes them, begin with a
// text, an image with its path on disk.
func listFiles(loadOrder *loadorder.LoadOrder, start string) []Completion {
	words := loadOrder.Schema.HoverCardWords
	var list []Completion
	for position, file := range loadOrder.Mounts.Files {
		if !strings.HasPrefix(file.RelativePath, start) || !loadOrder.Mounts.IsLoaded(int32(position)) {
			continue
		}

		completion := Completion{Name: file.RelativePath, Rank: rankName}
		if file.Format == files.FormatImage {
			completion.Label, completion.Image = words[wordImage], file.Path
		}

		list = append(list, completion)
	}

	return list
}
