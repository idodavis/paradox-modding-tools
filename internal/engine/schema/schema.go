// Package schema builds the model of one game version's script language, a lang.Schema, from
// PMT's YAML facts, the game's console dumps, its doc files and a count of its vanilla files.
//
// Each unowned script folder becomes a database named for its folder (plain base names under
// common and parent-qualified names when clashing elsewhere). Field schemas merge facts, dumps,
// doc files and vanilla counts so higher-ranked sources win while lower-ranked sources fill
// missing details.
//
// # Robustness
//
// Build returns an error if a facts file fails to load, a dump file's timestamp or a doc file
// cannot be read, or no script file in the listing can be parsed. Unreadable dump files are
// treated as missing and filled from the shipped backup. Unparseable script files are skipped
// during counting, and data files named like docs are ignored when script lines outnumber prose.
package schema

import (
	"cmp"
	"maps"
	"path"
	"slices"
	"strings"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/files"
)

//go:generate go run ./gen ck3 vic3 eu5

const (
	plainNameFolder = "common"
	kwElseIf        = "else_if"
	kwTriggerIf     = "trigger_if"
	kwTriggerElseIf = "trigger_else_if"
	phraseNotAllOf  = "not all of"
)

var fireDatabaseKinds = []string{
	lang.KindEvent,
	lang.KindOnAction,
	lang.KindDecision,
	lang.KindMessage,
}

var emptyValues = []string{"none", "0", "empty"}

var inlineScriptDatabases = map[string]string{
	"scripted_trigger": "scripted_triggers",
	"scripted_effect":  "scripted_effects",
}

// Script grammar tables that are identical in every game.
var (
	afterGrammar = map[string][]string{
		"else":          {"if", kwElseIf},
		kwElseIf:        {"if", kwElseIf},
		"trigger_else":  {kwTriggerIf, kwTriggerElseIf},
		kwTriggerElseIf: {kwTriggerIf, kwTriggerElseIf},
	}

	negatesGrammar = map[string]bool{
		"NOT":       true,
		"NOR":       true,
		"NAND":      true,
		"all_false": true,
		"any_false": true,
	}

	previewGrammar = map[string]bool{
		"show_as_tooltip": true,
	}

	phraseGrammar = map[string]string{
		"AND":           "all of",
		"OR":            "any of",
		"NOT":           phraseNotAllOf,
		"NOR":           "none of",
		"NAND":          phraseNotAllOf,
		"all_false":     "none of",
		"any_false":     phraseNotAllOf,
		"calc_true_if":  "at least the amount of",
		"limit":         "when",
		kwTriggerIf:     "if",
		kwTriggerElseIf: "else if",
		"trigger_else":  "else",
		"any_*":         "any %s where",
	}
)

type builder struct {
	*lang.Schema
	loadOrder facts.LoadOrder
	blocks    map[string]facts.Block
	enums     map[string][]string
}

// Build returns the schema of one game version from its facts, dumps, doc files and vanilla files.
// When install dumps are missing or older than the install, digest dumps are used if given and
// missing sections fall back to the shipped backup. Build also returns the install's own dumps
// when current, or nil otherwise.
func Build(
	gameID string, dumpDirs []string, digest *Dumps, installPath, version string,
	listing []game.File, parse func(path string) (*jomini.Tree, error),
) (*lang.Schema, *Dumps, error) {
	listing = slices.DeleteFunc(slices.Clone(listing), func(file game.File) bool {
		return strings.HasPrefix(file.RelativePath, game.DLCFolder+"/")
	})

	b, loaded, err := newBuilder(gameID, version)
	if err != nil {
		return nil, nil, err
	}

	folders := listScriptFolders(listing)
	b.buildDatabases(loaded.Databases, loaded.Script.WidgetProperties, folders)
	b.Setups = b.ListSetups(nil, listing, parse)
	b.buildFactsSymbols(loaded.Script)

	own, err := b.buildDumps(gameID, dumpDirs, digest, installPath, version)
	if err != nil {
		return nil, nil, err
	}

	if err := b.buildDocs(installPath, listing); err != nil {
		return nil, nil, err
	}

	b.buildUnions()
	if err := b.countVanilla(listing, parse); err != nil {
		return nil, nil, err
	}

	b.buildUnions()
	b.fillDocDescriptions()
	b.CloneStrings()

	return b.Schema, own, nil
}

func newBuilder(gameID, version string) (*builder, *facts.GameFacts, error) {
	loaded, err := facts.LoadGame(gameID)
	if err != nil {
		return nil, nil, err
	}

	blocks := make(map[string]facts.Block, len(loaded.Types.Blocks))
	for _, blk := range loaded.Types.Blocks {
		blocks[blk.Name] = blk.Item
	}

	enums := make(map[string][]string, len(loaded.Types.Enums))
	for _, enum := range loaded.Types.Enums {
		enums[enum.Name] = enum.Item
	}

	entryModes := make([]facts.EntryMode, len(loaded.LoadOrder.EntryModes))
	for i, row := range loaded.LoadOrder.EntryModes {
		entryModes[i] = row.Item
	}

	s := &lang.Schema{
		Game:            gameID,
		Version:         version,
		EntryModes:      entryModes,
		EmptyValues:     slices.Clone(emptyValues),
		Databases:       make(map[string]*lang.Database),
		Callees:         make(map[string][]string),
		TypeDatabases:   make(map[string]string),
		InlineDatabases: maps.Clone(inlineScriptDatabases),
		UnlistedCalls:   make(map[string]bool),
		FunctionRules:   make(map[string][]lang.Spec, len(loaded.Script.DataFunctions)),
		Localization:    loaded.LoadOrder.Localization,
		CoatColors:      slices.Clone(enums["coat_color"]),
	}

	for _, fn := range loaded.Script.DataFunctions {
		s.FunctionRules[fn.Name] = buildFunctionArgs(fn.Item, blocks, enums)
	}

	b := &builder{
		Schema:    s,
		loadOrder: loaded.LoadOrder.LoadOrder,
		blocks:    blocks,
		enums:     enums,
	}

	return b, loaded, nil
}

func buildFunctionArgs(
	entry facts.DataFunction, blocks map[string]facts.Block, enums map[string][]string,
) []lang.Spec {
	if len(entry.Accepts) == 0 {
		return nil
	}

	args := make([]lang.Spec, len(entry.Accepts))
	for i, item := range entry.Accepts {
		args[i] = *lang.FromFactsType(item, entry.Source, blocks, enums)
	}

	return args
}

func listScriptFolders(listing []game.File) []string {
	seen := make(map[string]bool)
	for _, file := range listing {
		rel := file.StageRelativePath()
		if game.Classify(rel) == game.FormatScript {
			if dir := files.CleanRelative(path.Dir(rel)); dir != "" {
				seen[dir] = true
			}
		}
	}

	return slices.Sorted(maps.Keys(seen))
}

func (b *builder) buildDatabases(
	entries facts.Ordered[facts.Database],
	widgetProps facts.Ordered[facts.Entry],
	folders []string,
) {
	setupKey := b.GameRow().SetupKey
	for _, entry := range entries {
		db := entry.Item
		if entry.Name == "*" {
			b.DefaultTitles = slices.Clone(db.TitleKey)
			b.DefaultDescriptions = slices.Clone(db.DescriptionKey)
			b.DefaultPictures = slices.Clone(db.Picture)

			continue
		}

		if len(db.Relations) > 0 {
			b.RelationDatabases = append(b.RelationDatabases, entry.Name)
		}

		field := &lang.Spec{}
		if db.Accepts.Set || len(db.Fields) > 0 {
			built := lang.FromFactsType(db.Accepts, db.Source, b.blocks, b.enums)
			lang.ApplyFactsFields(built, db.Fields, db.Source, b.blocks, b.enums, nil, false)
			field.Merge(built)
		}

		picked := ""
		if setupKey != "" && slices.Contains(db.Files, "setup/**") &&
			(db.Key.Kind == facts.KeyNone || db.Key.Kind == facts.KeyFrom) {
			picked = setupKey
		}

		b.Databases[entry.Name] = &lang.Database{
			Name:   entry.Name,
			Facts:  db,
			Files:  slices.Clone(db.Files),
			Picked: picked,
			Field:  field,
		}
	}

	for _, builtin := range []string{
		lang.GUITypesDatabase,
		lang.GUITemplatesDatabase,
		lang.GUIBlocksDatabase,
		lang.GUIWindowsDatabase,
		lang.TextFormattingDatabase,
		lang.TextIconDatabase,
		lang.EventNamespacesDatabase,
	} {
		if b.Databases[builtin] == nil {
			b.Databases[builtin] = &lang.Database{Name: builtin, Field: &lang.Spec{}}
		}
	}

	for _, dyn := range lang.DynamicDatabases {
		if b.Databases[dyn] == nil {
			b.Databases[dyn] = &lang.Database{Name: dyn, Field: &lang.Spec{}}
		}
	}

	b.applyWidgetProperties(widgetProps)
	b.discoverFolders(folders)
	b.applyDefaultRules()
	b.wireCallablesAndRoles()
}

func (b *builder) applyWidgetProperties(props facts.Ordered[facts.Entry]) {
	guiTypes := b.Databases[lang.GUITypesDatabase]
	if guiTypes == nil {
		return
	}

	if guiTypes.Field == nil {
		guiTypes.Field = &lang.Spec{}
	}

	for _, prop := range props {
		field := lang.FromFactsType(prop.Item.Accepts, prop.Item.Source, b.blocks, b.enums)
		field.Description = prop.Item.Description
		guiTypes.Field.BuildChild(prop.Name, prop.Item.Source).Merge(field)
	}
}

func (b *builder) discoverFolders(folders []string) {
	baseCounts := make(map[string]int, len(folders))
	for _, folder := range folders {
		baseCounts[path.Base(folder)]++
	}

	attach := func(name, folder string) bool {
		db := b.Databases[name]
		if db == nil || len(db.Files) > 0 || db.IsDynamic() || slices.Contains(lang.DumpDatabases, name) {
			return false
		}

		db.Files = []string{folder}

		return true
	}

	var unowned []string
	for _, folder := range folders {
		first, second := folderDatabaseName(folder, baseCounts)
		if attach(first, folder) || (second != "" && attach(second, folder)) {
			continue
		}

		if !b.isFolderClaimed(folder, first, second) {
			unowned = append(unowned, folder)
		}
	}

	for _, folder := range unowned {
		first, second := folderDatabaseName(folder, baseCounts)
		if b.Databases[first] != nil && second != "" {
			first = second
		}

		if b.Databases[first] != nil {
			continue
		}

		b.Databases[first] = &lang.Database{
			Name:  first,
			Files: []string{folder},
			Field: &lang.Spec{},
		}
	}
}

func (b *builder) isFolderClaimed(folder, first, second string) bool {
	for _, db := range b.Databases {
		if lang.MatchSourcePaths(db.Files, folder, true) < 0 {
			continue
		}

		isOwnName := db.Name == first || (second != "" && db.Name == second)
		isSingleFile := slices.ContainsFunc(db.Files, func(p string) bool {
			return path.Ext(p) != "" && !strings.Contains(p, "*")
		})
		leavesTopKeys := db.IsWrapped() || (db.Facts.Key.Kind == facts.KeyField && !isSingleFile)
		if isOwnName || !leavesTopKeys {
			return true
		}
	}

	return false
}

func folderDatabaseName(folder string, baseCounts map[string]int) (string, string) {
	base, parent := path.Base(folder), path.Dir(folder)
	if parent == "." || parent == "" {
		return base, ""
	}

	qualified := path.Base(parent) + "_" + base
	if baseCounts[base] > 1 && parent != plainNameFolder {
		return qualified, ""
	}

	return base, qualified
}

func (b *builder) applyDefaultRules() {
	modesFolder := files.CleanRelative(b.loadOrder.EntryModesIn)
	defaultKeep := lang.Policy(b.loadOrder.Keep)
	if defaultKeep == "" {
		defaultKeep = lang.PolicyLast
	}

	modesKeep := defaultKeep
	if modesFolder != "" {
		modesKeep = lang.PolicyFirst
	}

	for _, db := range b.Databases {
		// Where an entry says keep, what a mode does is known only from its own entry_modes.
		topUnderModes := modesFolder != "" && db.Facts.Keep.Policy == "" && !db.IsWrapped() && !db.IsKeyless() &&
			slices.ContainsFunc(db.Files, func(p string) bool {
				return lang.IsUnderFolder(files.CleanRelative(p), modesFolder)
			})

		modes := b.resolveDatabaseModes(string(db.Facts.EntryModes), topUnderModes)
		keep := lang.Policy(db.Facts.Keep.Policy)
		if keep == "" {
			switch {
			case db.IsDynamic(), db.HasSets():
				keep = lang.PolicyAll
			case len(modes) > 0:
				keep = modesKeep
			case !db.IsWrapped():
				keep = defaultKeep
			}
		}

		db.WinnerRule = lang.WinnerRule{
			Keep:        keep,
			JoinsFields: len(db.Facts.JoinedFields) > 0,
			Modes:       modes,
			ModesKnown:  db.Facts.EntryModes != "" || topUnderModes,
		}
	}

	for _, db := range b.Databases {
		if db.WinnerRule.Keep == "" {
			db.WinnerRule.Keep = cmp.Or(b.findEnclosingKeep(db), defaultKeep)
		}
	}
}

func (b *builder) resolveDatabaseModes(setting string, topUnderModes bool) []facts.EntryMode {
	switch setting {
	case "all":
		return slices.Clone(b.EntryModes)

	case "replace":
		list := slices.Clone(b.EntryModes)
		for i := range list {
			// INJECT acts as REPLACE here; the modes that create or try still add.
			if !list[i].Replaces() && !list[i].Creates() && !list[i].Optional() {
				list[i].Does = "replace"
			}
		}

		return list

	case "replace only":
		return slices.DeleteFunc(slices.Clone(b.EntryModes), func(mode facts.EntryMode) bool { return !mode.Replaces() })

	case "none":
		return nil

	default:
		if topUnderModes {
			return slices.Clone(b.EntryModes)
		}

		return nil
	}
}

func (b *builder) findEnclosingKeep(child *lang.Database) lang.Policy {
	if !child.IsWrapped() {
		return ""
	}

	for _, raw := range child.Files {
		matches, top := lang.RankDatabases(b.Databases, raw, true)
		if top > 0 && matches[0] != child.Name {
			if keep := b.Databases[matches[0]].WinnerRule.Keep; keep != "" {
				return keep
			}
		}
	}

	return ""
}

func (b *builder) wireCallablesAndRoles() {
	callableConfigs := map[string]struct {
		callers []string
		params  bool
		shape   lang.Shape
	}{
		"scripted_effects": {callers: []string{lang.CallEffect}, params: true, shape: lang.ShapeEffects},
		"scripted_triggers": {
			callers: []string{lang.CallTrigger, lang.CallValue}, params: true, shape: lang.ShapeTriggers,
		},
		"scripted_rules":     {shape: lang.ShapeTriggers},
		"script_values":      {callers: []string{lang.CallTrigger, lang.CallValue}, shape: lang.ShapeFormula},
		"scripted_modifiers": {callers: []string{lang.CallValue, lang.CallModifier}, params: true, shape: lang.ShapeFormula},
		lang.GUITypesDatabase: {
			callers: []string{lang.GUITagCalls},
			shape:   lang.ShapeWidgets,
		},
		lang.GUITemplatesDatabase: {
			callers: []string{lang.GUITemplateCalls},
			shape:   lang.ShapeWidgets,
		},
		lang.GUIBlocksDatabase: {callers: []string{lang.GUIBlockCalls}},
	}

	for name, cfg := range callableConfigs {
		if db := b.Databases[name]; db != nil {
			db.Callers = cfg.callers
			db.Parameters = cfg.params
			if db.Field == nil {
				db.Field = &lang.Spec{}
			}

			if db.Field.Shape == "" && cfg.shape != "" {
				db.Field.Shape = cfg.shape
			}

			for _, caller := range cfg.callers {
				b.Callees[caller] = append(b.Callees[caller], name)
			}

			if len(cfg.callers) > 0 && !slices.Contains(b.CallableDatabases, name) {
				b.CallableDatabases = append(b.CallableDatabases, name)
			}
		}
	}

	slices.Sort(b.CallableDatabases)
	for _, caller := range slices.Sorted(maps.Keys(b.Callees)) {
		slices.Sort(b.Callees[caller])
	}

	b.assignDatabaseRoles()
}

func (b *builder) assignDatabaseRoles() {
	byKind := make(map[string][]string)
	for _, name := range slices.Sorted(maps.Keys(b.Databases)) {
		db := b.Databases[name]
		b.applyDatabaseFieldRoles(db)
		if kind := string(db.Facts.Kind); kind != "" {
			byKind[kind] = append(byKind[kind], name)
		}

		if target := db.Facts.SecondKeysOf; target != "" {
			if named := b.Databases[target]; named != nil {
				named.AliasedBy = append(named.AliasedBy, name)
			}
		}

		if db.IsWrapped() {
			b.linkNestedDatabase(db)
		}

		if len(db.Callers) > 0 && db.Field != nil {
			switch db.Field.Shape {
			case lang.ShapeEffects:
				if b.Effects == "" || name < b.Effects {
					b.Effects = name
				}
			case lang.ShapeFormula:
				if b.Values == "" || name < b.Values {
					b.Values = name
				}
			}
		}

		b.registerTypePhrase(name, db)
	}

	findOnly := func(kind string) string {
		if len(byKind[kind]) == 1 {
			return byKind[kind][0]
		}

		return ""
	}

	b.Events = findOnly(lang.KindEvent)
	b.Messages = findOnly(lang.KindMessage)
	b.Lists = findOnly(lang.KindList)
	b.Concepts = findOnly(lang.KindConcept)
	b.ModifierTypes = findOnly(lang.KindModifier)
	b.OnActions = cmp.Or(findOnly(lang.KindOnAction), lang.OnActionsDatabase)

	for _, kind := range fireDatabaseKinds {
		b.FireDatabases = append(b.FireDatabases, byKind[kind]...)
	}

	slices.Sort(b.FireDatabases)
}

func (b *builder) applyDatabaseFieldRoles(db *lang.Database) {
	if db.Field == nil {
		db.Field = &lang.Spec{}
	}

	if key := db.Facts.Subgroup; key != "" {
		db.Field.BuildChild(key, facts.Observed).IsSubgroup = true
	}

	if key := db.Facts.Keep.Priority; key != "" {
		db.Field.BuildChild(key, facts.Observed).IsPriority = true
	}

	if key := db.Facts.StartScope; key != "" {
		db.Field.BuildChild(key, facts.Observed).IsStartScope = true
	}
}

func (b *builder) linkNestedDatabase(child *lang.Database) {
	for _, raw := range child.Files {
		matches, top := lang.RankDatabases(b.Databases, raw, true)
		if top > 0 && matches[0] != child.Name {
			parent := b.Databases[matches[0]]
			if !slices.Contains(parent.Nested, child.Name) {
				parent.Nested = append(parent.Nested, child.Name)
			}
		}
	}
}

func (b *builder) registerTypePhrase(name string, db *lang.Database) {
	if db.HasSets() || db.IsDynamic() {
		return
	}

	topLevel := !strings.ContainsAny(name, "/.") && !db.IsWrapped()
	phrase := lang.DescribeDefinition(name, false)
	owner := name
	if earlier, exists := b.TypeDatabases[phrase]; exists && !topLevel {
		owner = earlier
	}

	b.TypeDatabases[phrase] = owner
	if db.Facts.DumpWord != "" {
		b.TypeDatabases[lang.ToPhrase(db.Facts.DumpWord)] = name
	}
}

func (b *builder) buildFactsSymbols(script facts.ScriptFile) {
	for _, dbName := range lang.DumpDatabases {
		if b.Databases[dbName] == nil {
			b.Databases[dbName] = &lang.Database{
				Name:    dbName,
				Field:   &lang.Spec{},
				Symbols: make(map[string]*lang.Symbol),
			}
		} else if b.Databases[dbName].Symbols == nil {
			b.Databases[dbName].Symbols = make(map[string]*lang.Symbol)
		}
	}

	b.addConstructEntries(script.Conditionals, lang.SymbolConditional, false)
	b.addConstructEntries(script.LogicalOperators, lang.SymbolLogic, false)
	b.addConstructEntries(script.ControlFlow, lang.SymbolControlFlow, true)
	b.addIteratorEntries(script.Iterators)
	b.addScriptEntries(script.Effects, lang.EffectsDatabase, lang.SymbolEffect, lang.ShapeEffects)
	b.addScriptEntries(script.Triggers, lang.TriggersDatabase, lang.SymbolTrigger, lang.ShapeTriggers)
	b.addEventTargetEntries(script.EventTargets)
	b.addSpecialBlockSymbols()
}

func (b *builder) addConstructEntries(
	entries facts.Ordered[facts.Entry], kind lang.SymbolKind, isControlFlow bool,
) {
	for _, item := range entries {
		entry := item.Item
		shapes := lang.ExtractBlockShapes(entry.Accepts)
		if item.Name == "limit" {
			shapes = nil
		}

		field := lang.FromFactsType(entry.Accepts, entry.Source, b.blocks, b.enums)
		lang.ApplyFactsFields(field, entry.Fields, entry.Source, b.blocks, b.enums, nil, isControlFlow)
		if holdsOnlyOwnFields(entry.Fields) {
			field.Shape = ""
			field.MoreShapes = nil
		}

		sym := &lang.Symbol{
			Key:         item.Name,
			Kind:        kind,
			Shapes:      shapes,
			After:       slices.Clone(afterGrammar[item.Name]),
			Phrase:      phraseGrammar[item.Name],
			Negates:     negatesGrammar[item.Name],
			Preview:     previewGrammar[item.Name],
			Description: entry.Description,
			Field:       field,
			Source:      entry.Source,
		}
		b.Constructs = upsertSymbolSlice(b.Constructs, sym)
	}
}

func holdsOnlyOwnFields(fields facts.FieldMap) bool {
	return slices.ContainsFunc(fields, func(item facts.Named[facts.Type]) bool {
		return item.Name == "any number" || item.Name == "*"
	})
}

func (b *builder) addIteratorEntries(entries facts.Ordered[facts.Iterator]) {
	for _, item := range entries {
		entry := item.Item
		shapes := lang.ExtractBlockShapes(entry.Accepts)
		field := lang.FromFactsType(entry.Accepts, entry.Source, b.blocks, b.enums)
		lang.ApplyFactsFields(field, entry.Fields, entry.Source, b.blocks, b.enums, nil, false)

		if strings.Contains(item.Name, "*") {
			sym := &lang.Symbol{
				Key:         item.Name,
				Kind:        lang.SymbolIterator,
				Shapes:      shapes,
				Phrase:      phraseGrammar[item.Name],
				Description: entry.Description,
				Field:       field,
				Source:      entry.Source,
			}
			b.Iterators = upsertSymbolSlice(b.Iterators, sym)

			continue
		}

		iterates := entry.LeadsTo == ""
		base := lang.Symbol{
			Key:         item.Name,
			Shapes:      shapes,
			Scopes:      slices.Clone(entry.Scopes),
			Target:      entry.LeadsTo,
			Description: entry.Description,
			Field:       field,
			Iterates:    iterates,
			Source:      entry.Source,
		}
		if slices.Contains(shapes, lang.ShapeEffects) {
			eff := base
			eff.Database = lang.EffectsDatabase
			eff.Kind = lang.SymbolEffect
			b.Databases[lang.EffectsDatabase].Symbols[eff.Key] = &eff
		}

		if slices.Contains(shapes, lang.ShapeTriggers) {
			trg := base
			trg.Database = lang.TriggersDatabase
			trg.Kind = lang.SymbolTrigger
			b.Databases[lang.TriggersDatabase].Symbols[trg.Key] = &trg
		}
	}
}

func (b *builder) addScriptEntries(
	entries facts.Ordered[facts.Entry], database string, kind lang.SymbolKind, shape lang.Shape,
) {
	symbols := b.Databases[database].Symbols
	for _, item := range entries {
		entry := item.Item
		field := lang.FromFactsType(entry.Accepts, entry.Source, b.blocks, b.enums)
		lang.ApplyFactsFields(field, entry.Fields, entry.Source, b.blocks, b.enums, nil, false)
		sym := &lang.Symbol{
			Database:    database,
			Key:         item.Name,
			Kind:        kind,
			Shapes:      []lang.Shape{shape},
			Description: entry.Description,
			Field:       field,
			Source:      entry.Source,
		}
		if database == lang.TriggersDatabase {
			b.shareEffectTriggerSymbol(sym, shape)
		}

		symbols[sym.Key] = sym
	}
}

func (b *builder) shareEffectTriggerSymbol(sym *lang.Symbol, shape lang.Shape) {
	eff := b.Databases[lang.EffectsDatabase].Symbols[sym.Key]
	if eff == nil {
		return
	}

	if !slices.Contains(eff.Shapes, shape) {
		eff.Shapes = append(eff.Shapes, shape)
	}

	sym.Shapes = slices.Clone(eff.Shapes)
	if eff.Field != nil && sym.Field != nil {
		sym.Field = eff.Field
	}
}

func (b *builder) addEventTargetEntries(entries facts.Ordered[facts.Entry]) {
	symbols := b.Databases[lang.EventTargetsDatabase].Symbols
	for _, item := range entries {
		entry := item.Item
		sym := &lang.Symbol{
			Database:    lang.EventTargetsDatabase,
			Key:         item.Name,
			Kind:        lang.SymbolEventTarget,
			Description: entry.Description,
			Source:      entry.Source,
		}
		if entry.Accepts.Set {
			sym.Key = item.Name + ":"
			sym.Prefixed = true
			sym.Field = lang.FromFactsType(entry.Accepts, entry.Source, b.blocks, b.enums)
		}

		symbols[sym.Key] = sym
	}
}

func (b *builder) addSpecialBlockSymbols() {
	if blk, ok := b.blocks["formula block"]; ok {
		b.addFormulaBlockFields(blk)
	}

	if blk, ok := b.blocks["weight block"]; ok {
		b.addWeightBlockFields(blk)
	}

	if blk, ok := b.blocks["text block"]; ok {
		b.addTextBlockFields(blk)
	}
}

func (b *builder) addFormulaBlockFields(blk facts.Block) {
	for _, item := range blk.Fields {
		if b.attachFormulaShapeToScriptSymbol(item.Name) {
			continue
		}

		src := b.blockFieldSource(item.Item, blk.Source)
		field := lang.FromFactsType(item.Item, src, b.blocks, b.enums)
		sym := &lang.Symbol{
			Key:    item.Name,
			Kind:   lang.SymbolFormulaStep,
			Shapes: []lang.Shape{lang.ShapeFormula},
			Field:  field,
			Plain:  isPlainBlockKey(item.Name),
			Source: src,
		}
		b.FormulaSteps = upsertSymbolSlice(b.FormulaSteps, sym)
	}
}

func (b *builder) attachFormulaShapeToScriptSymbol(name string) bool {
	matched := false
	for _, construct := range b.Constructs {
		if strings.EqualFold(construct.Key, name) {
			if !slices.Contains(construct.Shapes, lang.ShapeFormula) {
				construct.Shapes = append(construct.Shapes, lang.ShapeFormula)
			}

			matched = true
		}
	}

	for _, dbName := range lang.EffectTriggerDatabases {
		if sym := b.Databases[dbName].Symbols[name]; sym != nil {
			if !slices.Contains(sym.Shapes, lang.ShapeFormula) {
				sym.Shapes = append(sym.Shapes, lang.ShapeFormula)
			}

			matched = true
		}
	}

	return matched
}

func (b *builder) addWeightBlockFields(blk facts.Block) {
	for _, item := range blk.Fields {
		if pos := slices.IndexFunc(b.FormulaSteps, func(sym *lang.Symbol) bool {
			return strings.EqualFold(sym.Key, item.Name)
		}); pos >= 0 {
			if !slices.Contains(b.FormulaSteps[pos].Shapes, lang.ShapeWeight) {
				b.FormulaSteps[pos].Shapes = append(b.FormulaSteps[pos].Shapes, lang.ShapeWeight)
			}

			continue
		}

		src := b.blockFieldSource(item.Item, blk.Source)
		field := lang.FromFactsType(item.Item, src, b.blocks, b.enums)
		sym := &lang.Symbol{
			Key:    item.Name,
			Kind:   lang.SymbolFormulaStep,
			Shapes: []lang.Shape{lang.ShapeWeight},
			Field:  field,
			Plain:  isPlainBlockKey(item.Name),
			Source: src,
		}
		b.FormulaSteps = upsertSymbolSlice(b.FormulaSteps, sym)
	}
}

func (b *builder) addTextBlockFields(blk facts.Block) {
	for _, item := range blk.Fields {
		src := b.blockFieldSource(item.Item, blk.Source)
		field := lang.FromFactsType(item.Item, src, b.blocks, b.enums)
		sym := &lang.Symbol{
			Key:    item.Name,
			Kind:   lang.SymbolControlFlow,
			Shapes: []lang.Shape{lang.ShapeChoice},
			Field:  field,
			Plain:  isPlainBlockKey(item.Name),
			Source: src,
		}
		b.Constructs = upsertSymbolSlice(b.Constructs, sym)
	}
}

func (b *builder) blockFieldSource(t facts.Type, fallback facts.Source) facts.Source {
	if t.IsBlank() {
		return facts.Observed
	}

	if len(t.Terms) == 1 && t.Terms[0].Kind == facts.TermNamed {
		if refBlk, ok := b.blocks[t.Terms[0].Name]; ok && refBlk.Source.Kind != 0 {
			return refBlk.Source
		}
	}

	return fallback
}

func isPlainBlockKey(name string) bool {
	return name == "desc" || name == "format" || name == "trigger" ||
		name == "modifier" || strings.HasSuffix(name, "_modifier")
}

func upsertSymbolSlice(list []*lang.Symbol, next *lang.Symbol) []*lang.Symbol {
	for i, existing := range list {
		if strings.EqualFold(existing.Key, next.Key) {
			list[i] = next

			return list
		}
	}

	return append(list, next)
}
