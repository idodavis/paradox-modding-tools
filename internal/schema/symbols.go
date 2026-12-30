package schema

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strings"

	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/lang"
)

const (
	originNone    = "none"
	originInstall = "install"
	originDigest  = "digest"
	originShipped = "shipped"
	dumpIterates  = "Iterate through"
)

var (
	dumpSource = facts.Source{Kind: facts.SourceDumps, Certainty: facts.CertaintyCertain}

	sharedSymbolWords = []string{
		"switch",
		"assert_if",
		"assert_read",
		"debug_log",
		"save_temporary_scope_value_as",
		"save_temporary_opinion_value_as",
	}

	exampleTokenRegexp     = regexp.MustCompile(`[{}]|[<>!=?]=|<[^<>\n]*>|\[[^\[\]\n]*\]|[=<>]|[^\s{}=<>\[\]]+`)
	exampleCommentRegexp   = regexp.MustCompile(`#[^\n]*`)
	exampleOperators       = []string{"=", "==", "!=", "<", ">", "<=", ">=", "?="}
	exampleLineRegexp      = regexp.MustCompile(`^\s*\S+\s*=\s*\{`)
	describedLineRegexp    = regexp.MustCompile(`\}\s+-\s+\S`)
	comparisonTraitsRegexp = regexp.MustCompile(`^<, <=, =, (?:!=, )?>, >=( valid date)?$`)
	classTraitsRegexp      = regexp.MustCompile(`^class (C\w+) key$`)
	targetTraitsRegexp     = regexp.MustCompile(`^(\w+) (?:scope|target)(?: \w+ scope)?$`)
	tagTraitsRegexp        = regexp.MustCompile(`^\w+ (?:tag|id)/(\w+) scope$`)
	enumTraitsRegexp       = regexp.MustCompile(`^(?:Valid [\w ]+: )?(.+, .+)$`)
)

func (b *builder) buildDumps(
	gameID string, dumpDirs []string, digest *Dumps, installPath, version string,
) (*Dumps, error) {
	dumps, err := ReadDumps(dumpDirs)
	if err != nil {
		return nil, err
	}

	state := lang.SourceState{Origin: originNone, WrittenAt: dumps.WrittenAt, Folders: dumps.Folders}
	if !dumps.WrittenAt.IsZero() {
		state.Origin = originInstall
		state.Stale = dumps.OldestAt.Before(game.ReadInstallUpdatedAt(installPath))
		if !state.Stale {
			dumps.Version = version
		}
	}

	if digest != nil && (state.Origin == originNone || state.Stale) {
		dumps, state = digest, lang.SourceState{Origin: originDigest}
	}

	backup, hasBackup := LoadShipped(gameID)
	isFilled := hasBackup && dumps.resolveMissing(backup)
	if isFilled && state.Origin == originNone {
		state.Origin = originShipped
		dumps.Version = backup.Version
	}

	state.Version = dumps.Version
	state.Current = (state.Origin == originInstall && !state.Stale) ||
		(state.Version != "" && game.IsInstalled(state.Version, version))
	b.Dumps = state
	b.Customs, b.DataTypes = dumps.Customs, dumps.DataTypes

	b.buildDumpTypes(dumps)
	b.buildDumpSymbols(dumps.Symbols)
	b.mergeConstructDescriptions()
	b.buildFamilies()

	for _, db := range b.Databases {
		db.Keys = slices.Sorted(maps.Keys(db.Symbols))
	}

	if state.Origin != originInstall || state.Stale {
		return nil, nil
	}

	return dumps, nil
}

func (b *builder) buildDumpTypes(dumps *Dumps) {
	types := b.Databases[lang.ScopeTypesDatabase]
	for key, scope := range dumps.Scopes {
		types.Symbols[key] = &lang.Symbol{
			Database: types.Name,
			Key:      key,
			Kind:     lang.SymbolScopeType,
			Runs:     scope.Triggers || scope.Effects,
			Source:   dumpSource,
		}
	}

	modsDB := b.Databases[lang.ModifiersDatabase]
	for key := range dumps.Modifiers {
		modsDB.Symbols[key] = &lang.Symbol{
			Database: lang.ModifiersDatabase,
			Key:      key,
			Kind:     lang.SymbolModifier,
			Source:   dumpSource,
		}
	}

	actions := b.Databases[b.OnActions]
	if actions == nil {
		return
	}

	if actions.Symbols == nil {
		actions.Symbols = make(map[string]*lang.Symbol)
	}

	for key, action := range dumps.OnActions {
		actions.Symbols[key] = &lang.Symbol{
			Database:  actions.Name,
			Key:       key,
			Kind:      lang.SymbolOnAction,
			Target:    action.Scope,
			Hardcoded: action.Hardcoded,
			Source:    dumpSource,
		}
	}
}

func (b *builder) buildDumpSymbols(dumps []DumpSymbol) {
	for _, dump := range dumps {
		idx := slices.IndexFunc(dumpSections, func(sec dumpSection) bool {
			return sec.declared == dump.Declared
		})
		if idx < 0 {
			continue
		}

		sec := dumpSections[idx]
		key := dump.Name
		if dump.Declared == declaredEventTarget && dump.Prefixed {
			key += ":"
		}

		owner := b.Databases[sec.database]
		existing := owner.Symbols[key]
		fromFacts := existing != nil && existing.Source.Kind == facts.SourceFacts
		isRepeat := existing != nil && (!fromFacts || existing.Path != "")
		if existing == nil {
			existing = &lang.Symbol{
				Database: owner.Name,
				Key:      key,
				Kind:     sec.kind,
				Path:     dump.Path,
				Line:     dump.Line,
				Source:   dumpSource,
			}
			owner.Symbols[key] = existing
		} else if existing.Path == "" {
			existing.Path, existing.Line = dump.Path, dump.Line
		}

		b.populateDumpSymbol(existing, dump, fromFacts, isRepeat)
		if traitField, ok := b.resolveTraits(dump.Traits); ok {
			ensureSymbolField(existing, dumpSource).Merge(traitField)
		}

		b.resolveTitleValue(existing, dump)
	}

	for _, key := range sharedSymbolWords {
		eff := b.LookupSymbol(lang.EffectsDatabase, key)
		trg := b.LookupSymbol(lang.TriggersDatabase, key)
		if eff == nil || trg == nil {
			continue
		}

		shared := uniteSymbolFields(eff, trg)
		eff.Field, trg.Field = shared, shared
	}
}

func (b *builder) populateDumpSymbol(
	sym *lang.Symbol, dump DumpSymbol, fromFacts, isRepeat bool,
) {
	prose, example := splitExample(dump.Description)
	switch {
	case fromFacts:
		parsed, argKey := b.parseArguments(dump.Name, prose, example)
		sym.ArgumentKey = cmp.Or(sym.ArgumentKey, argKey)
		if parsed != nil {
			ensureSymbolField(sym, sym.Source).Merge(parsed)
		}

	case !isRepeat:
		sym.Field, sym.ArgumentKey = b.parseArguments(dump.Name, prose, example)
	}

	switch {
	case !isRepeat && fromFacts && len(sym.Scopes) > 0:

	case !isRepeat:
		sym.Scopes = slices.Clone(dump.Scopes)

	case len(dump.Scopes) == 0 || len(sym.Scopes) == 0:
		sym.Scopes = nil

	default:
		sym.Scopes = slices.Compact(slices.Sorted(slices.Values(slices.Concat(sym.Scopes, dump.Scopes))))
	}

	if !fromFacts || sym.Target == "" {
		sym.Target = cmp.Or(sym.Target, dump.Target)
	}

	desc, _, _ := strings.Cut(strings.TrimSpace(prose), "\n")
	desc = strings.TrimSpace(desc)
	sym.Description = cmp.Or(sym.Description, desc)
	sym.Example = cmp.Or(sym.Example, example)
	if dump.Declared == declaredEventTarget {
		sym.Wild = sym.Wild || dump.Wild
		sym.Prefixed = sym.Prefixed || dump.Prefixed
	}

	sym.Iterates = sym.Iterates || (strings.HasPrefix(desc, dumpIterates) && sym.Target == "")
}

func (b *builder) mergeConstructDescriptions() {
	for _, construct := range b.Constructs {
		if construct.Description != "" {
			continue
		}

		lower := strings.ToLower(construct.Key)
		for _, dbName := range lang.SymbolDatabases {
			if sym := b.LookupSymbol(dbName, lower); sym != nil && sym.Description != "" {
				construct.Description = sym.Description
				construct.Example = cmp.Or(construct.Example, sym.Example)

				break
			}
		}
	}
}

func splitExample(description string) (string, string) {
	lines := strings.Split(description, "\n")
	cut := slices.IndexFunc(lines, func(line string) bool {
		return exampleLineRegexp.MatchString(line) && !describedLineRegexp.MatchString(line)
	})
	if cut < 0 {
		return description, ""
	}

	return strings.Join(lines[:cut], "\n"), indentExample(lines[cut:])
}

func indentExample(lines []string) string {
	blocks := countBlocks(lines)
	var laid []string
	depth := 0
	for pos, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			laid = append(laid, "")

			continue
		}

		code, opened := trimComment(line), blocks[pos]
		leading := len(code) - len(strings.TrimLeft(code, "}"))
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

func countBlocks(lines []string) []int {
	blocks := make([]int, len(lines))
	var open []int
	for pos, line := range lines {
		code := trimComment(line)
		blocks[pos] = strings.Count(code, "{") - strings.Count(code, "}")
		for range max(0, blocks[pos]) {
			open = append(open, pos)
		}

		open = open[:max(0, len(open)+min(0, blocks[pos]))]
	}

	for _, pos := range open {
		if !strings.HasSuffix(trimComment(lines[pos]), "{") {
			blocks[pos]--
		}
	}

	return blocks
}

func trimComment(line string) string {
	code, _, _ := strings.Cut(line, "#")

	return strings.TrimSpace(code)
}

func (b *builder) parseArguments(title, prose, example string) (*lang.Field, string) {
	arguments, first := &lang.Field{Source: dumpSource}, ""
	prose = exampleCommentRegexp.ReplaceAllString(prose, "")
	example = exampleCommentRegexp.ReplaceAllString(example, "")
	lines := strings.Split(prose, "\n")

	for pos, line := range lines {
		tokens := exampleTokenRegexp.FindAllString(line, -1)
		opens := len(tokens) == 2 && pos+1 < len(lines) &&
			strings.HasPrefix(strings.TrimSpace(lines[pos+1]), "{")
		if len(tokens) > 1 && tokens[0] != title &&
			jomini.Classify(tokens[0]).IsIdentifier() && tokens[1] == "=" && !opens {
			b.parseExampleStatement(tokens, 0, arguments, false)
		}
	}

	tokens := exampleTokenRegexp.FindAllString(prose+"\n"+example, -1)
	for pos := 0; pos+2 < len(tokens); pos++ {
		if tokens[pos] == title && tokens[pos+1] == "=" && tokens[pos+2] == "{" {
			start := pos + 3
			if first == "" && start+1 < len(tokens) &&
				jomini.Classify(tokens[start]).IsIdentifier() &&
				slices.Contains(exampleOperators, tokens[start+1]) {
				first = tokens[start]
			}

			pos = b.parseExampleBlock(tokens, start, arguments) - 1
		}
	}

	if len(arguments.Fields) == 0 && arguments.Shape == "" {
		return nil, ""
	}

	return arguments, first
}

func (b *builder) parseExampleStatement(
	tokens []string, cursor int, field *lang.Field, optional bool,
) int {
	if cursor+1 >= len(tokens) || !slices.Contains(exampleOperators, tokens[cursor+1]) {
		return cursor + 1
	}

	hasValue := cursor+2 < len(tokens) && tokens[cursor+2] != "}"
	next := cursor + 2
	for part := range strings.SplitSeq(tokens[cursor], "/") {
		argument := &lang.Field{Source: dumpSource}
		if jomini.Classify(part).IsIdentifier() {
			argument = field.BuildChild(part, dumpSource)
		}

		if optional && argument.Required == "" {
			argument.Required = lang.RequirementOptional
		}

		if hasValue {
			next = b.parseExampleValue(tokens, cursor+2, argument)
		}
	}

	return next
}

func (b *builder) parseExampleValue(tokens []string, cursor int, argument *lang.Field) int {
	value := tokens[cursor]
	term := strings.TrimSuffix(strings.TrimPrefix(value, "<"), ">")
	docField := b.docTypes[lang.ToPhrase(term)]
	switch {
	case value == "{":
		return b.parseExampleBlock(tokens, cursor+1, argument)

	case strings.ContainsAny(value[:1], "<[") && strings.Contains(value, "|"):
		b.applyEnumWords(argument, strings.Split(strings.Trim(value, "<>[]"), "|"), dumpSource)

	case docField != nil && len(term) > 1:
		b.applyDocType(argument, term, dumpSource)

	case value[0] == '<':
		if resolved, ok := b.resolvePlaceholder(term); ok {
			argument.Merge(resolved)
		}
	}

	return cursor + 1
}

func (b *builder) parseExampleBlock(tokens []string, cursor int, field *lang.Field) int {
	for cursor < len(tokens) && tokens[cursor] != "}" {
		token := tokens[cursor]
		switch {
		case token == "{":
			cursor = b.parseExampleBlock(tokens, cursor+1, &lang.Field{Source: dumpSource})

		case (token[0] == '<' || token[0] == '[') && strings.Contains(token, "="):
			inner := exampleTokenRegexp.FindAllString(token[1:len(token)-1], -1)
			b.parseExampleStatement(inner, 0, field, true)
			cursor++

		case token[0] == '<':
			if shape, ok := findPlaceholderShape(token[1:]); ok && field.Shape == "" {
				field.Shape = shape
			}

			cursor++

		default:
			cursor = b.parseExampleStatement(tokens, cursor, field, false)
		}
	}

	return cursor + 1
}

func findPlaceholderShape(placeholder string) (lang.Shape, bool) {
	raw := strings.TrimSuffix(placeholder, ">")
	raw = raw[strings.LastIndex(raw, "_")+1:]
	if !strings.HasSuffix(raw, "s") {
		raw += "s"
	}

	shape := lang.Shape(raw)
	switch shape {
	case lang.ShapeFields, lang.ShapeTriggers, lang.ShapeEffects, lang.ShapeModifiers,
		lang.ShapeSteps, lang.ShapeWeight, lang.ShapeChoice, lang.ShapeWidgets:
		return shape, true
	default:
		return "", false
	}
}

func (b *builder) resolvePlaceholder(term string) (*lang.Field, bool) {
	words := strings.Fields(lang.ToPhrase(term))
	if len(words) == 0 {
		return nil, false
	}

	last, stem := words[len(words)-1], strings.Join(words[:len(words)-1], " ")
	if last == "key" || last == "name" {
		database, ok := b.ResolveTypeDatabase(stem)
		if !ok {
			return nil, false
		}

		return &lang.Field{
			Source:    dumpSource,
			ValueKind: lang.ValueReference,
			Database:  database,
		}, true
	}

	if last != "scope" && last != "target" {
		stem = strings.Join(words, " ")
	}

	scope := strings.ReplaceAll(stem, " ", "_")
	if !b.IsScope(scope) {
		return nil, false
	}

	database, _ := b.ResolveTypeDatabase(scope)

	return &lang.Field{
		Source:    dumpSource,
		ValueKind: lang.ValueScope,
		Scopes:    []string{scope},
		Database:  database,
	}, true
}

func (b *builder) resolveTraits(traits string) (*lang.Field, bool) {
	comparison := comparisonTraitsRegexp.FindStringSubmatch(traits)
	class := classTraitsRegexp.FindStringSubmatch(traits)
	target := targetTraitsRegexp.FindStringSubmatch(traits)
	tag := tagTraitsRegexp.FindStringSubmatch(traits)
	list := enumTraitsRegexp.FindStringSubmatch(traits)

	switch {
	case comparison != nil && comparison[1] != "":
		return &lang.Field{Source: dumpSource, ValueKind: lang.ValueDate}, true

	case comparison != nil:
		return &lang.Field{
			Source:            dumpSource,
			ValueKind:         lang.ValueNumber,
			TakesScriptValues: true,
		}, true

	case traits == "yes/no":
		return &lang.Field{Source: dumpSource, ValueKind: lang.ValueBool}, true

	case class != nil:
		stem := strings.TrimPrefix(class[1], "C")
		database, ok := b.ResolveTypeDatabase(stem)
		if !ok {
			return nil, false
		}

		return &lang.Field{
			Source:    dumpSource,
			ValueKind: lang.ValueReference,
			Database:  database,
		}, true

	case target != nil:
		return &lang.Field{
			Source:    dumpSource,
			ValueKind: lang.ValueScope,
			Scopes:    []string{target[1]},
		}, true

	case tag != nil:
		database, _ := b.ResolveTypeDatabase(tag[1])

		return &lang.Field{
			Source:    dumpSource,
			ValueKind: lang.ValueScope,
			Scopes:    []string{tag[1]},
			Database:  database,
		}, true

	case list != nil:
		words := splitList(list[1])
		words[len(words)-1] = strings.TrimPrefix(words[len(words)-1], "and ")

		return &lang.Field{
			Source:    dumpSource,
			ValueKind: lang.ValueEnum,
			Enum:      words,
		}, true
	}

	return nil, false
}

func ensureSymbolField(sym *lang.Symbol, src facts.Source) *lang.Field {
	if sym.Field == nil {
		sym.Field = &lang.Field{Source: src}
	}

	return sym.Field
}

func (b *builder) resolveTitleValue(sym *lang.Symbol, dump DumpSymbol) {
	hasKeys := sym.Field != nil && len(sym.Field.Fields) > 0
	cleaned := exampleCommentRegexp.ReplaceAllString(dump.Description, "")
	for line := range strings.SplitSeq(cleaned, "\n") {
		tokens := exampleTokenRegexp.FindAllString(line, -1)
		if len(tokens) < 3 || tokens[0] != dump.Name ||
			!slices.Contains(exampleOperators, tokens[1]) || tokens[2] == "{" {
			continue
		}

		val := &lang.Field{Source: dumpSource}
		b.parseExampleValue(tokens, 2, val)
		if hasKeys && val.Shape != "" {
			valDB := val.Shape.ValuesDatabase()
			val.Shape, val.ValueKind, val.Database = "", "", ""
			if valDB != "" {
				val.ValueKind = lang.ValueReference
				val.Database = valDB
			}
		}

		if !val.HasValue() {
			continue
		}

		ensureSymbolField(sym, dumpSource).Merge(val)

		return
	}
}

func (b *builder) buildFamilies() {
	families := make(map[string][]*lang.Field)
	for _, dbName := range lang.SymbolDatabases {
		db := b.Databases[dbName]
		for _, name := range slices.Sorted(maps.Keys(db.Symbols)) {
			listSym, base, isList := b.MatchListWord(name)
			if !isList {
				continue
			}

			sym := db.Symbols[name]
			if listSym.Field != nil {
				ensureSymbolField(sym, dumpSource).Merge(listSym.Field)
			}

			if sym.Field != nil {
				families[base] = append(families[base], sym.Field)
			}
		}
	}

	for _, members := range families {
		if len(members) < 2 {
			continue
		}

		// They share one map, so what is counted in one holds for all.
		united := uniteFields(members)
		for _, member := range members {
			member.Fields = united.Fields
		}
	}
}

func (b *builder) buildUnions() {
	effects := b.Databases[lang.EffectsDatabase].Symbols
	triggers := b.Databases[lang.TriggersDatabase].Symbols
	for key, eff := range effects {
		trg := triggers[key]
		if trg == nil || slices.Contains(sharedSymbolWords, key) {
			continue
		}

		union := uniteSymbolFields(eff, trg)
		eff.Union, trg.Union = union, union
	}
}

func uniteSymbolFields(eff, trg *lang.Symbol) *lang.Field {
	var fields []*lang.Field
	if eff.Field != nil {
		fields = append(fields, eff.Field)
	}

	if trg.Field != nil {
		fields = append(fields, trg.Field)
	}

	united := uniteFields(fields)
	keepSharedShapes(united, fields)

	return united
}

func uniteFields(fields []*lang.Field) *lang.Field {
	united := &lang.Field{}
	members := make(map[string][]*lang.Field)
	for _, field := range fields {
		if field == nil {
			continue
		}

		shallow := *field
		shallow.Fields = nil
		united.Merge(&shallow)
		for key, child := range field.Fields {
			members[key] = append(members[key], child)
		}
	}

	for key, children := range members {
		if united.Fields == nil {
			united.Fields = make(map[string]*lang.Field, len(members))
		}

		united.Fields[key] = uniteFields(children)
	}

	return united
}

func keepSharedShapes(united *lang.Field, fields []*lang.Field) {
	takesBoth := united.Shape.TakesDatabase(lang.EffectsDatabase, false) &&
		united.Shape.TakesDatabase(lang.TriggersDatabase, false)
	if slices.ContainsFunc(fields, func(field *lang.Field) bool {
		return field.Shape != united.Shape && (field.Shape != "" || !takesBoth)
	}) {
		united.Shape = ""
	}

	for key, child := range united.Fields {
		var children []*lang.Field
		for _, field := range fields {
			if field.Fields[key] != nil {
				children = append(children, field.Fields[key])
			}
		}

		keepSharedShapes(child, children)
	}
}
