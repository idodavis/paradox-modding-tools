package editor

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/lang"
	"paradox-modding-tools/services/workspace"
)

// Completion is one item offered by the editor's completion list.
type Completion struct {
	Label       string        `json:"label"`
	Insert      string        `json:"insert"`
	Category    lang.Category `json:"category"`
	Detail      string        `json:"detail,omitempty"`
	Description string        `json:"description,omitempty"`
	Rank        int           `json:"rank"`
	Snippet     bool          `json:"snippet"`
	Image       string        `json:"image,omitempty"`
}

// CompletionList holds the completions fitting at a cursor position.
type CompletionList struct {
	Completions []Completion `json:"completions"`

	// Cut reports whether a limit truncated localization keys so typing must ask again.
	Cut bool `json:"cut"`
}

var symbolDatabases = []string{lang.EffectsDatabase, lang.TriggersDatabase}

// Complete returns the completions fitting at 1-based line and UTF-16 column in filePath.
func (s *Service) Complete(filePath string, line, column int) (CompletionList, error) {
	ws, document, err := s.loadDocument(filePath)
	if err != nil {
		return CompletionList{}, err
	}

	if document.Records == nil {
		return CompletionList{Completions: []Completion{}}, nil
	}

	tree := document.Tree
	place := ws.Locate(filePath)
	offset := jomini.ToOffset(tree.Src, tree.Lines, line, column)

	var list CompletionList
	statement, listed, ok := findValue(tree, offset)
	if ok {
		current := tree.Statements[statement]
		typed := ""
		if !current.Value.IsEmpty() && offset >= current.Value.Start {
			typed = tree.Src[current.Value.Start:offset]
		}

		record := &document.Records[statement]
		list.Completions, list.Cut = listValues(ws, place.Position, tree, record, typed, offset)
		targets := listChainSteps(ws.Schema, record, strings.TrimPrefix(typed, `"`))
		list.Completions = append(list.Completions, targets...)
	}

	holder := tree.FindStatement(offset)
	for holder > 0 && (offset <= tree.Statements[holder].Block.Start || offset >= tree.Statements[holder].Block.End) {
		holder = tree.Statements[holder].Parent
	}

	if (!ok || listed) && holder > 0 && document.Records[holder].Shape != "" {
		keys := listKeys(ws.Index, place.Position, ws.Schema, &document.Records[holder])
		list.Completions = slices.Concat(keys, list.Completions)
	}

	list.Completions = dropRepeats(list.Completions)

	return list, nil
}

func findValue(tree *jomini.Tree, offset int) (int32, bool, bool) {
	prefix := strings.TrimRight(tree.Src[:offset], " \t")
	if prefix == "" {
		return 0, false, false
	}

	statement := tree.FindStatement(len(prefix) - 1)
	current := tree.Statements[statement]
	if current.IsListed() && current.Parent != 0 {
		return statement, true, offset >= current.Value.Start && offset <= current.Value.End
	}

	if current.IsBlock() || current.Op.IsEmpty() || offset < current.Op.End {
		return 0, false, false
	}

	pastLine := strings.Contains(tree.Src[current.Op.End:offset], "\n")
	pastValue := !current.Value.IsEmpty() && offset > current.Value.End

	return statement, false, !pastLine && !pastValue
}

func listValues(
	ws *workspace.Workspace,
	file int32,
	tree *jomini.Tree,
	record *lang.Record,
	typed string,
	offset int,
) ([]Completion, bool) {
	field := findValueField(record)
	quoted := strings.HasPrefix(typed, `"`)
	typed = strings.TrimPrefix(typed, `"`)
	start := offset - len(typed)
	makeConstant := func(value string) Completion {
		insert := value
		if !quoted && strings.Contains(value, " ") {
			insert = `"` + value + `"`
		}

		return Completion{Label: value, Insert: insert, Category: lang.CategoryConstant}
	}

	var words []string
	switch {
	case record.Callee != nil && record.Callee.Field != nil && len(record.Callee.Field.Enum) > 0:
		words = record.Callee.Field.Enum

	case field != nil && field.ValueKind == lang.ValueBool:
		words = lang.Bools

	case field != nil && len(field.Enum) > 0:
		words = field.Enum
	}

	values := make([]Completion, 0, len(words))
	for _, word := range words {
		values = append(values, makeConstant(word))
	}

	cut := false
	for _, reference := range listTyped(record, field, start, offset) {
		head := typed[:reference.Span.Start-start]
		names, namesCut := listNames(ws, file, reference, tree.Text(reference.Span))
		cut = cut || namesCut
		for _, completion := range names {
			completion.Label = head + completion.Label
			completion.Insert = completion.Label
			values = append(values, completion)
		}
	}

	if field != nil && field.ValueKind == lang.ValueScope && len(field.Scopes) > 0 {
		fitsScope := func(scope string) bool { return slices.Contains(field.Scopes, scope) }
		values = append(values, listPrefixes(ws.Schema, fitsScope)...)
		values = append(values, listScopeTargets(record, fitsScope, func(string) int { return 0 })...)
	}

	return values, cut
}

func findValueField(record *lang.Record) *lang.Field {
	if record.Category == lang.CategoryEventTarget {
		var scopes []string
		if record.Scope != "" {
			scopes = []string{record.Scope}
		}

		return &lang.Field{ValueKind: lang.ValueScope, Scopes: scopes}
	}

	return record.Field
}

func listChainSteps(schema *lang.Schema, record *lang.Record, typed string) []Completion {
	unranked := func(string) int { return 0 }

	var targets []Completion
	if strings.HasPrefix(typed, "scope:") {
		targets = listScopeTargets(record, func(string) bool { return true }, unranked)
	}

	position := strings.LastIndex(typed, ".")
	if position < 0 || record.Parent == nil {
		return targets
	}

	chain := schema.ResolveChain(typed[:position], record.Parent, record.SavedScopes)
	if len(chain) == 0 || slices.ContainsFunc(chain, func(step lang.ChainStep) bool { return step.Symbol == nil }) {
		return targets
	}

	scope := chain[len(chain)-1].Scope

	return append(targets, listEventTargets(schema, scope, typed[:position+1], unranked)...)
}

func listEventTargets(
	schema *lang.Schema,
	scope, head string,
	rank func(key string) int,
) []Completion {
	var targets []Completion
	for _, key := range schema.ListKeys(lang.EventTargetsDatabase) {
		sym := schema.LookupSymbol(lang.EventTargetsDatabase, key)
		if sym != nil && !sym.Prefixed && sym.ResolveTarget(scope) != "" {
			targets = append(targets, Completion{
				Label:       head + key,
				Insert:      head + key,
				Category:    lang.CategoryEventTarget,
				Detail:      findLexiconDatabase(lang.EventTargetsDatabase).ID,
				Description: sym.Description,
				Rank:        rank(key),
			})
		}
	}

	return targets
}

func listTyped(record *lang.Record, field *lang.Field, start, offset int) []lang.Reference {
	references := slices.DeleteFunc(slices.Clone(record.References), func(reference lang.Reference) bool {
		return reference.Span.Start < start || reference.Span.Start > offset ||
			reference.Database == lang.SavedScopesDatabase ||
			slices.Contains(lang.DumpDatabases, reference.Database)
	})
	namesDB := field != nil &&
		(field.ValueKind == lang.ValueReference || field.ValueKind == lang.ValueScope) &&
		field.Database != ""
	if start == offset && len(references) == 0 && namesDB {
		references = []lang.Reference{{
			Database: field.Database,
			Span:     jomini.Span{Start: offset, End: offset},
		}}
	}

	return references
}

func listNames(
	ws *workspace.Workspace,
	file int32,
	reference lang.Reference,
	text string,
) ([]Completion, bool) {
	const keyLimit = 200

	prefix, suffix := "", ""
	if position := strings.LastIndex(reference.Name, text); text != "" && position >= 0 {
		prefix, suffix = reference.Name[:position], reference.Name[position+len(text):]
	}

	var names []Completion
	offer := func(name, image string) {
		hasAffix := len(name) >= len(prefix)+len(suffix) &&
			strings.EqualFold(name[:len(prefix)], prefix) &&
			strings.EqualFold(name[len(name)-len(suffix):], suffix)
		if hasAffix {
			names = append(names, Completion{
				Label:    name[len(prefix) : len(name)-len(suffix)],
				Category: lang.CategoryReference,
				Detail:   lang.DescribeDefinition(reference.Database, false),
				Image:    image,
			})
		}
	}

	cut := false
	switch reference.Database {
	case lang.FilesDatabase:
		folder := reference.Name[:strings.LastIndex(reference.Name, "/")+1]
		for _, image := range ws.Index.ListLoaded(folder, files.FormatImage) {
			offer(image.StageRelativePath(), image.Path)
		}

	case lang.LocalizationDatabase:
		var keys []string
		keys, cut = ws.Index.ListKeys(ws.Languages(), reference.Name, keyLimit)
		for _, key := range keys {
			offer(key, "")
		}

	default:
		for _, definition := range listDefinitions(ws.Index, file, reference.Database) {
			offer(definition.Label, "")
		}
	}

	return names, cut
}

func listDefinitions(modIndex *index.Index, file int32, database string) []Completion {
	var completions []Completion
	for _, site := range modIndex.ListDefinitions(database) {
		sees := site.File == file || !modIndex.Occurrence(site).Local
		if key := modIndex.ToReference(site).Name; modIndex.IsLoaded(site.File) && sees {
			completions = append(completions, Completion{
				Label:    key,
				Insert:   key,
				Category: lang.CategoryReference,
				Detail:   lang.DescribeDefinition(database, false),
			})
		}
	}

	return completions
}

func listPrefixes(schema *lang.Schema, fits func(scope string) bool) []Completion {
	var prefixes []Completion
	for _, key := range schema.ListKeys(lang.EventTargetsDatabase) {
		sym := schema.LookupSymbol(lang.EventTargetsDatabase, key)
		if sym != nil && sym.Prefixed && fits(sym.Target) {
			prefixes = append(prefixes, Completion{
				Label:       key,
				Insert:      key,
				Category:    lang.CategoryEventTarget,
				Description: sym.Description,
			})
		}
	}

	return prefixes
}

func listScopeTargets(
	record *lang.Record,
	fits func(scope string) bool,
	rank func(string) int,
) []Completion {
	holder := record.Parent
	if record.Defines || holder == nil {
		holder = record
	}

	var targets []Completion
	offer := func(target, scope, description string) {
		if scope != "" && fits(scope) {
			targets = append(targets, Completion{
				Label:       target,
				Insert:      target,
				Category:    lang.CategoryEventTarget,
				Description: description,
				Rank:        rank(target),
			})
		}
	}

	offer(lang.EventTargetThis, holder.Scope, "the scope this line runs in")
	offer(lang.EventTargetRoot, holder.Root, "the scope the definition starts in")
	previous := ""
	if len(holder.Previous) > 0 {
		previous = holder.Previous[0]
	}

	offer(lang.EventTargetPrevious, previous, "the scope before this one")

	offered := map[string]bool{}
	for _, savedScope := range slices.Backward(record.SavedScopes) {
		if !offered[savedScope.Key] {
			offered[savedScope.Key] = true
			offer("scope:"+savedScope.Key, savedScope.Scope, "saved earlier in the definition")
		}
	}

	return targets
}

func dropRepeats(completions []Completion) []Completion {
	listed := map[string]bool{}
	kept := []Completion{}
	for _, completion := range completions {
		if !listed[completion.Label] {
			listed[completion.Label] = true
			kept = append(kept, completion)
		}
	}

	return kept
}

func listKeys(
	modIndex *index.Index,
	file int32,
	schema *lang.Schema,
	holder *lang.Record,
) []Completion {
	fields := listFields(modIndex, file, holder)
	floor := findTopRank(fields) + 1
	rank := func(database, key string) int {
		count := modIndex.CountReferencesTo(database, key)
		if child := holder.Field.Child(key); child != nil {
			count = max(count, child.SeenCount)
		}

		return floor + count
	}

	symbols := slices.Concat(
		listDumpSymbols(schema, holder, rank),
		listScriptedCalls(modIndex, file, schema, holder, rank),
	)
	if holder.TakesEventTargets() {
		symbols = append(symbols, listKeyEventTargets(schema, holder, rank)...)
	}

	keywords := listKeywords(schema, holder, findTopRank(symbols)+1)

	return slices.Concat(keywords, symbols, fields)
}

func listFields(modIndex *index.Index, file int32, holder *lang.Record) []Completion {
	if holder.Field == nil {
		return nil
	}

	var fields []Completion
	for _, key := range listDeclared(holder.Field) {
		field := holder.Field.Fields[key]
		fields = append(fields, makeKey(Completion{
			Label:       key,
			Category:    lang.CategoryField,
			Detail:      string(field.ValueKind),
			Description: field.Description,
			Rank:        field.SeenCount,
		}, isBlockField(field)))
	}

	if database := holder.Field.KeysDatabase; database != "" {
		block := isBlockField(holder.Field.Child(lang.AnyKey))
		for _, name := range listDefinitions(modIndex, file, database) {
			fields = append(fields, makeKey(name, block))
		}
	}

	return fields
}

func listDeclared(field *lang.Field) []string {
	if field == nil {
		return nil
	}

	return slices.DeleteFunc(slices.Sorted(maps.Keys(field.Fields)), func(key string) bool {
		return strings.HasPrefix(key, "<")
	})
}

func findTopRank(completions []Completion) int {
	top := 0
	for _, completion := range completions {
		top = max(top, completion.Rank)
	}

	return top
}

func listDumpSymbols(
	schema *lang.Schema,
	holder *lang.Record,
	rank func(database, key string) int,
) []Completion {
	var completions []Completion
	for _, database := range symbolDatabases {
		if !holder.TakesDatabase(database) {
			continue
		}

		for _, key := range schema.ListKeys(database) {
			sym := schema.LookupSymbol(database, key)
			if sym == nil {
				continue
			}

			completions = append(completions, makeKey(Completion{
				Label:       key,
				Category:    lang.CategorySymbol,
				Detail:      findLexiconDatabase(database).ID,
				Description: sym.Description,
				Rank:        rank(database, key),
			}, isBlockSymbol(sym)))
		}
	}

	return completions
}

func listScriptedCalls(
	modIndex *index.Index,
	file int32,
	schema *lang.Schema,
	holder *lang.Record,
	rank func(database, key string) int,
) []Completion {
	caller := holder.FindCaller()
	databases := schema.Callees[caller]
	if caller == lang.AnyCall {
		databases = slices.DeleteFunc(slices.Clone(schema.CallableDatabases), func(database string) bool {
			owner := schema.Databases[database]
			dumpDB := callableDumpDatabase(owner)

			return dumpDB == "" || !holder.TakesDatabase(dumpDB)
		})
	}

	var completions []Completion
	for _, database := range databases {
		for _, scripted := range listDefinitions(modIndex, file, database) {
			scripted.Category = lang.CategoryDataCall
			scripted.Rank = rank(database, scripted.Label)
			completions = append(completions, makeKey(scripted, false))
		}
	}

	return completions
}

func callableDumpDatabase(database *lang.Database) string {
	if database == nil {
		return ""
	}

	if slices.Contains(database.Callers, lang.CallEffect) {
		return lang.EffectsDatabase
	}

	if slices.Contains(database.Callers, lang.CallTrigger) {
		return lang.TriggersDatabase
	}

	return ""
}

func listKeyEventTargets(
	schema *lang.Schema,
	holder *lang.Record,
	rank func(database, key string) int,
) []Completion {
	rankTarget := func(key string) int { return rank(lang.EventTargetsDatabase, key) }
	targets := slices.Concat(
		listEventTargets(schema, holder.Scope, "", rankTarget),
		listScopeTargets(holder, func(string) bool { return true }, rankTarget),
	)
	for position := range targets {
		targets[position] = makeKey(targets[position], true)
	}

	return targets
}

func listKeywords(schema *lang.Schema, holder *lang.Record, floor int) []Completion {
	shape := cmp.Or(holder.Shape, lang.ShapeUnknown)
	fitting := slices.DeleteFunc(schema.ListConstructs(shape), func(sym *lang.Symbol) bool {
		return schema.FindSymbol(sym.Key) != nil && findTaken(schema, holder, sym.Key) == nil
	})

	var groups []string
	for _, sym := range fitting {
		group := sym.ConstructClass()
		if !slices.Contains(groups, group) {
			groups = append(groups, group)
		}
	}

	slices.SortStableFunc(fitting, func(first, second *lang.Symbol) int {
		return cmp.Compare(slices.Index(groups, first.ConstructClass()), slices.Index(groups, second.ConstructClass()))
	})

	keywords := make([]Completion, len(fitting))
	for position, sym := range fitting {
		taken := findTaken(schema, holder, sym.Key)
		child := holder.Field.Child(sym.Key)
		block := isConstructBlock(sym) || isBlockField(child) || (taken != nil && isBlockSymbol(taken))
		keywords[position] = makeKey(Completion{
			Label:       sym.Key,
			Category:    lang.CategoryKeyword,
			Detail:      sym.ConstructClass(),
			Description: sym.Description,
			Rank:        floor + len(fitting) - 1 - position,
		}, block)
	}

	return keywords
}

func isConstructBlock(sym *lang.Symbol) bool {
	if sym == nil || sym.Kind == lang.SymbolStep {
		return false
	}

	return isBlockField(sym.Field)
}

func findTaken(schema *lang.Schema, holder *lang.Record, key string) *lang.Symbol {
	for _, database := range symbolDatabases {
		if sym := schema.LookupSymbol(database, key); sym != nil && holder.TakesDatabase(database) {
			return sym
		}
	}

	return nil
}

func isBlockShape(shape lang.Shape) bool {
	return shape != "" && shape != lang.ShapeSteps && shape != lang.ShapeUnknown
}

func isBlockField(field *lang.Field) bool {
	if field == nil {
		return false
	}

	hasStatedShape := field.Source.Kind != 0 && field.Source.Kind <= facts.SourceDocs && isBlockShape(field.Shape)

	return field.ValueKind == lang.ValueBlock ||
		len(field.Fields) > 0 ||
		hasStatedShape ||
		(field.BlockCount > 0 && field.BlockCount == field.SeenCount)
}

func isBlockSymbol(sym *lang.Symbol) bool {
	if sym == nil {
		return false
	}

	if sym.Field != nil && sym.Field.HasValue() && sym.Field.ValueKind != lang.ValueBlock {
		return false
	}

	return sym.Target != "" || sym.Iterates || isBlockField(sym.Field)
}

func makeKey(completion Completion, block bool) Completion {
	completion.Insert = completion.Label + " = "
	if block {
		completion.Insert = completion.Label + " = {\n\t$0\n}"
		completion.Snippet = true
	}

	return completion
}
