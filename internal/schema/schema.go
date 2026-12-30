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
// Build returns an error if a facts table fails to decode, a dump file's timestamp or a doc file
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

	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/lang"
)

//go:generate go run ./gen ck3 vic3 eu5

const plainNameFolder = "common"

var fireDatabaseKinds = []string{
	lang.KindEvent,
	lang.KindOnAction,
	lang.KindDecision,
	lang.KindMessage,
}

type builder struct {
	*lang.Schema
	overlay  lang.OverlayDefaults
	docTypes map[string]*lang.Field
}

// Build returns the schema of one game version from its facts, dumps, doc files and vanilla files.
// When install dumps are missing or older than the install, digest dumps are used if given and
// missing sections fall back to the shipped backup. Build also returns the install's own dumps
// when current, or nil otherwise.
func Build(
	gameID string, dumpDirs []string, digest *Dumps, installPath, version string,
	listing []files.File, parse func(path string) (*jomini.Tree, error),
) (*lang.Schema, *Dumps, error) {
	listing = slices.DeleteFunc(slices.Clone(listing), func(file files.File) bool {
		return strings.HasPrefix(file.RelativePath, game.DLCFolder+"/")
	})

	b, dbRules, keyRows, symRows, err := newBuilder(gameID, version)
	if err != nil {
		return nil, nil, err
	}

	folders := listScriptFolders(listing)
	b.buildDatabases(dbRules, keyRows, folders)
	b.Setups = b.ListSetups(listing, parse)
	b.buildFactsSymbols(symRows)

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

func newBuilder(
	gameID, version string,
) (*builder, []lang.DatabaseRule, []lang.KeyRow, []lang.SymbolRow, error) {
	overlayRows, err := facts.Rows[lang.OverlayDefaults](gameID, "overlay")
	if err != nil {
		return nil, nil, nil, nil, err
	}

	modes, err := facts.Rows[lang.EntryMode](gameID, "modes")
	if err != nil {
		return nil, nil, nil, nil, err
	}

	docTypeRows, err := facts.Rows[lang.DocFileTypeRow](gameID, "doc_types")
	if err != nil {
		return nil, nil, nil, nil, err
	}

	dbRules, err := facts.Rows[lang.DatabaseRule](gameID, "databases")
	if err != nil {
		return nil, nil, nil, nil, err
	}

	keyRows, err := facts.Rows[lang.KeyRow](gameID, "keys")
	if err != nil {
		return nil, nil, nil, nil, err
	}

	locRows, err := facts.Rows[lang.LocalizationRule](gameID, "localization")
	if err != nil {
		return nil, nil, nil, nil, err
	}

	s := &lang.Schema{
		Game:            gameID,
		Version:         version,
		EntryModes:      modes,
		Databases:       make(map[string]*lang.Database),
		Callees:         make(map[string][]string),
		TypeDatabases:   make(map[string]string),
		InlineDatabases: make(map[string]string),
		UnlistedCalls:   make(map[string]bool),
		FunctionRules:   make(map[string][]lang.Field),
		FiringFields:    make(map[string][]string),
		KeyPatterns:     make(map[string]lang.KeyPattern),
	}
	var overlay lang.OverlayDefaults
	if len(overlayRows) > 0 {
		overlay = overlayRows[len(overlayRows)-1]
	}

	if len(locRows) > 0 {
		s.Localization = locRows[len(locRows)-1]
	}

	docTypes := make(map[string]*lang.Field, len(docTypeRows))
	for _, row := range docTypeRows {
		if row.Name != "" && row.Value.Field != nil {
			docTypes[lang.ToPhrase(row.Name)] = row.Value.Field
		}
	}

	symRows, err := loadExtraFacts(s, gameID)
	if err != nil {
		return nil, nil, nil, nil, err
	}

	return &builder{Schema: s, overlay: overlay, docTypes: docTypes}, dbRules, keyRows, symRows, nil
}

func loadExtraFacts(s *lang.Schema, gameID string) ([]lang.SymbolRow, error) {
	fnRows, err := facts.Rows[lang.FunctionRow](gameID, "functions")
	if err != nil {
		return nil, err
	}

	for _, row := range fnRows {
		if row.Name == "" {
			continue
		}

		args := make([]lang.Field, len(row.Args))
		for i, arg := range row.Args {
			if arg.Field != nil {
				args[i] = *arg.Field.Clone()
			}
		}

		s.FunctionRules[row.Name] = args
	}

	keyPatterns, err := facts.Rows[lang.KeyPattern](gameID, "patterns")
	if err != nil {
		return nil, err
	}

	for _, kp := range keyPatterns {
		if kp.Name != "" {
			s.KeyPatterns[kp.Name] = kp
		}
	}

	nullRows, err := facts.Rows[lang.EmptyValueRow](gameID, "nulls")
	if err != nil {
		return nil, err
	}

	for _, row := range nullRows {
		if row.Value != "" && !slices.Contains(s.EmptyValues, row.Value) {
			s.EmptyValues = append(s.EmptyValues, row.Value)
		}
	}

	symRows, err := facts.Rows[lang.SymbolRow](gameID, "symbols")
	if err != nil {
		return nil, err
	}

	if s.Pictures, err = facts.Rows[lang.PictureRow](gameID, "pictures"); err != nil {
		return nil, err
	}

	// A row of one database comes before the shared rows that hold for any.
	slices.SortStableFunc(s.Pictures, func(a, b lang.PictureRow) int {
		return cmp.Compare(min(len(b.Database), 1), min(len(a.Database), 1))
	})

	if s.IconDatabases, err = facts.Rows[lang.IconDatabaseRow](gameID, "icon_databases"); err != nil {
		return nil, err
	}

	firingRows, err := facts.Rows[lang.FiringFieldRow](gameID, "firing_fields")
	if err != nil {
		return nil, err
	}

	for _, row := range firingRows {
		if row.Database != "" && row.KeyPath != "" {
			s.FiringFields[row.Database] = append(s.FiringFields[row.Database], row.KeyPath)
		}
	}

	if s.Relations, err = facts.Rows[lang.RelationRow](gameID, "relations"); err != nil {
		return nil, err
	}

	return symRows, nil
}

func cleanFolder(raw string) string {
	cleaned := path.Clean(strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/")))
	if cleaned == "." || cleaned == "/" {
		return ""
	}

	return strings.Trim(cleaned, "/")
}

func listScriptFolders(listing []files.File) []string {
	seen := make(map[string]bool)
	for _, file := range listing {
		rel := file.StageRelativePath()
		if files.Classify(rel) == files.FormatScript {
			if dir := cleanFolder(path.Dir(rel)); dir != "" {
				seen[dir] = true
			}
		}
	}

	return slices.Sorted(maps.Keys(seen))
}

func (b *builder) buildDatabases(
	rules []lang.DatabaseRule, keyRows []lang.KeyRow, folders []string,
) {
	var shared lang.RoleFields
	for _, rule := range rules {
		if rule.Name == "*" {
			shared = rule.Roles

			continue
		}

		if rule.Name == "" {
			continue
		}

		applySharedRoles(&rule.Roles, shared)
		b.Databases[rule.Name] = &lang.Database{
			Name:  rule.Name,
			Rule:  rule,
			Field: &lang.Field{},
		}
	}

	for _, builtin := range []string{
		lang.GUITypesDatabase,
		lang.GUITemplatesDatabase,
		lang.GUIBlocksDatabase,
		lang.TextFormattingDatabase,
		lang.TextIconDatabase,
		lang.EventNamespacesDatabase,
	} {
		if b.Databases[builtin] == nil {
			b.Databases[builtin] = &lang.Database{
				Name:  builtin,
				Rule:  lang.DatabaseRule{Name: builtin},
				Field: &lang.Field{},
			}
		}
	}

	b.discoverFolders(folders, shared)
	b.applyDefaultRules()
	b.applyKeyRows(keyRows)
	b.wireCallablesAndRoles()
}

func applySharedRoles(dst *lang.RoleFields, shared lang.RoleFields) {
	if len(dst.Title) == 0 {
		dst.Title = slices.Clone(shared.Title)
	}

	if len(dst.Description) == 0 {
		dst.Description = slices.Clone(shared.Description)
	}

	if len(dst.Icon) == 0 {
		dst.Icon = slices.Clone(shared.Icon)
	}
}

func (b *builder) discoverFolders(folders []string, shared lang.RoleFields) {
	baseCounts := make(map[string]int, len(folders))
	for _, folder := range folders {
		baseCounts[path.Base(folder)]++
	}

	attach := func(name, folder string) bool {
		db := b.Databases[name]
		if db != nil && len(db.Rule.Sources) == 0 && !db.Rule.Dynamic && db.Rule.Dump == "" {
			db.Rule.Sources = []lang.DatabaseSource{{Files: []string{folder}}}

			return true
		}

		return false
	}

	var unowned []string
	for _, folder := range folders {
		first, second := folderDatabaseName(folder, baseCounts)
		if attach(first, folder) || (second != "" && attach(second, folder)) {
			continue
		}

		owned := false
		for _, db := range b.Databases {
			if slices.ContainsFunc(db.Rule.Sources, func(src lang.DatabaseSource) bool {
				isNested := strings.HasPrefix(src.Inside, "*/") || strings.HasPrefix(src.Inside, "**/")

				return src.Before == "" && !isNested && lang.MatchSourcePaths(src.Files, folder, true) >= 0
			}) {
				owned = true

				break
			}
		}

		if !owned {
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
			Name: first,
			Rule: lang.DatabaseRule{
				Name:    first,
				Sources: []lang.DatabaseSource{{Files: []string{folder}}},
				Roles:   shared,
			},
			Field: &lang.Field{},
		}
	}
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
	modesFolder := cleanFolder(b.overlay.ModesFolder)
	defaultKeep := cmp.Or(b.overlay.Keep, lang.PolicyLast)
	modesKeep := cmp.Or(b.overlay.ModesKeep, defaultKeep)

	for _, db := range b.Databases {
		ov := db.Rule.Override
		topUnderModes := modesFolder != "" && slices.ContainsFunc(db.Rule.Sources, func(src lang.DatabaseSource) bool {
			return src.Inside == "" && src.Before == "" && src.Key != lang.SourceKeyNone &&
				slices.ContainsFunc(src.Files, func(p string) bool {
					clean := cleanFolder(p)

					return clean == modesFolder || strings.HasPrefix(clean, modesFolder+"/")
				})
		})

		modes := b.resolveDatabaseModes(db.Rule.Modes, topUnderModes)
		keep := ov.Keep
		nested := slices.ContainsFunc(db.Rule.Sources, func(src lang.DatabaseSource) bool {
			return src.Inside != "" && src.Inside != "**"
		})
		if keep == "" {
			switch {
			case slices.ContainsFunc(db.Rule.Sources, func(src lang.DatabaseSource) bool { return len(src.Sets) > 0 }):
				keep = lang.PolicyAll
			case len(modes) > 0:
				keep = modesKeep
			case !nested:
				keep = defaultKeep
			}
		}

		db.WinnerRule = lang.WinnerRule{
			Keep:        keep,
			Above:       slices.Clone(ov.Above),
			Modes:       modes,
			ModesKnown:  db.Rule.Modes != "" || topUnderModes,
			PriorityKey: ov.Priority,
			Joined:      slices.Clone(ov.Joined),
			Once:        slices.Clone(ov.Once),
			AnyCase:     ov.AnyCase,
			Source:      db.Rule.Source,
		}
	}

	for _, db := range b.Databases {
		if db.WinnerRule.Keep == "" {
			db.WinnerRule.Keep = cmp.Or(b.findEnclosingKeep(db), defaultKeep)
		}
	}
}

func (b *builder) resolveDatabaseModes(setting string, topUnderModes bool) []lang.EntryMode {
	switch setting {
	case "all":
		return slices.Clone(b.EntryModes)

	case "replace":
		list := slices.Clone(b.EntryModes)
		for i := range list {
			// INJECT acts as REPLACE here; the modes that create or try still add.
			list[i].Adds = list[i].Adds && (list[i].Creates() || list[i].Optional())
		}

		return list

	case "replace_only":
		return slices.DeleteFunc(slices.Clone(b.EntryModes), func(mode lang.EntryMode) bool { return mode.Adds })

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
	for _, src := range child.Rule.Sources {
		if src.Inside == "" || src.Inside == "**" {
			continue
		}

		for _, raw := range src.Files {
			matches, top := lang.RankDatabases(b.Databases, raw, true)
			if top > 0 && matches[0] != child.Name {
				if keep := b.Databases[matches[0]].WinnerRule.Keep; keep != "" {
					return keep
				}
			}
		}
	}

	return ""
}

func (b *builder) applyKeyRows(keyRows []lang.KeyRow) {
	for _, row := range keyRows {
		if row.Name == "" {
			continue
		}

		parts := strings.Split(row.Name, ".")
		db := b.Databases[parts[0]]
		if db == nil {
			continue
		}

		if db.Field == nil {
			db.Field = &lang.Field{}
		}

		target := db.Field
		for _, part := range parts[1:] {
			target = target.BuildChild(part, row.Source)
		}

		target.Merge(row.ToField())
	}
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
		"script_values":      {callers: []string{lang.CallTrigger, lang.CallValue}, shape: lang.ShapeSteps},
		"scripted_modifiers": {callers: []string{lang.CallValue}, params: true, shape: lang.ShapeSteps},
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
				db.Field = &lang.Field{}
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
		if db.Rule.Kind != "" {
			byKind[db.Rule.Kind] = append(byKind[db.Rule.Kind], name)
		}

		for _, target := range db.Rule.Aliases {
			if named := b.Databases[target]; named != nil {
				named.AliasedBy = append(named.AliasedBy, name)
			}
		}

		for _, src := range db.Rule.Sources {
			if src.Before != "" && name != lang.GUITypesDatabase && name != lang.GUITemplatesDatabase {
				b.InlineDatabases[src.Before] = name
			}

			if src.Inside != "" && src.Inside != "**" {
				b.linkNestedDatabase(db, src)
			}
		}

		if len(db.Callers) > 0 && db.Field != nil {
			switch db.Field.Shape {
			case lang.ShapeEffects:
				if b.Effects == "" || name < b.Effects {
					b.Effects = name
				}
			case lang.ShapeSteps:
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
		db.Field = &lang.Field{}
	}

	defSrc := cmp.Or(db.Rule.Source, facts.Source{Kind: facts.SourceFacts, Certainty: facts.CertaintyCertain})
	if key := db.Rule.Roles.Subgroup; key != "" {
		db.Field.BuildChild(key, defSrc).IsSubgroup = true
	}

	if key := db.Rule.Override.Priority; key != "" {
		db.Field.BuildChild(key, defSrc).IsPriority = true
	}

	if key := db.Rule.Roles.Scope; key != "" {
		db.Field.BuildChild(key, defSrc).IsStartScope = true
	}
}

func (b *builder) linkNestedDatabase(child *lang.Database, src lang.DatabaseSource) {
	for _, raw := range src.Files {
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
	hasSetup := slices.ContainsFunc(db.Rule.Sources, func(src lang.DatabaseSource) bool {
		return len(src.Sets) > 0
	})
	if hasSetup || db.Rule.Dynamic {
		return
	}

	topLevel := !strings.ContainsAny(name, "/.") && !slices.ContainsFunc(
		db.Rule.Sources,
		func(src lang.DatabaseSource) bool { return src.Inside != "" && src.Inside != "**" },
	)
	phrase := lang.DescribeDefinition(name, false)
	owner := name
	if earlier, exists := b.TypeDatabases[phrase]; exists && !topLevel {
		owner = earlier
	}

	b.TypeDatabases[phrase] = owner
	if db.Rule.Placeholder != "" {
		b.TypeDatabases[lang.ToPhrase(db.Rule.Placeholder)] = name
	}
}

func (b *builder) buildFactsSymbols(rows []lang.SymbolRow) {
	for _, dbName := range lang.DumpDatabases {
		if b.Databases[dbName] == nil {
			b.Databases[dbName] = &lang.Database{
				Name:    dbName,
				Rule:    lang.DatabaseRule{Name: dbName},
				Field:   &lang.Field{},
				Symbols: make(map[string]*lang.Symbol),
			}
		} else if b.Databases[dbName].Symbols == nil {
			b.Databases[dbName].Symbols = make(map[string]*lang.Symbol)
		}
	}

	for _, row := range rows {
		if row.Name == "" {
			continue
		}

		sym := makeSymbolFromRow(row)
		switch row.Kind {
		case lang.SymbolConstruct:
			b.Constructs = upsertSymbolSlice(b.Constructs, sym)

		case lang.SymbolStep:
			b.StepSymbols = upsertSymbolSlice(b.StepSymbols, sym)

		case lang.SymbolListWord:
			if strings.Contains(row.Name, "%s") {
				b.ListWords = upsertSymbolSlice(b.ListWords, sym)
			} else {
				b.storeConcreteFactsSymbol(row, sym)
			}

		case lang.SymbolEffect, lang.SymbolTrigger, lang.SymbolEventTarget:
			if !strings.Contains(row.Name, "%s") {
				b.storeConcreteFactsSymbol(row, sym)
			}
		}
	}
}

func makeSymbolFromRow(row lang.SymbolRow) *lang.Symbol {
	var desc string
	for _, p := range row.Prose {
		if p.Text != "" {
			desc = strings.TrimSpace(desc + " " + p.Text)
		}
	}

	field := row.Value.Field
	if field != nil {
		field = field.Clone()
	}

	target := ""
	if len(row.OutputScopes) == 1 {
		target = row.OutputScopes[0]
	}

	return &lang.Symbol{
		Key:         row.Name,
		Kind:        row.Kind,
		Scopes:      slices.Clone(row.InputScopes),
		Target:      target,
		Field:       field,
		Description: desc,
		Shapes:      slices.Clone(row.Shapes),
		After:       slices.Clone(row.After),
		Phrase:      row.Phrase,
		Negates:     row.Negates,
		Preview:     row.Preview,
		Temporary:   row.Temporary,
		Global:      row.Global,
		Plain:       row.Plain,
		Source:      row.Source,
	}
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

func (b *builder) storeConcreteFactsSymbol(row lang.SymbolRow, sym *lang.Symbol) {
	if row.Kind == lang.SymbolEventTarget {
		stored := *sym
		stored.Database = lang.EventTargetsDatabase
		if row.Colon.Field != nil || strings.HasSuffix(row.Name, ":") {
			stored.Key = strings.TrimSuffix(row.Name, ":") + ":"
			stored.Prefixed = true
			if row.Colon.Field != nil {
				stored.Field = row.Colon.Field.Clone()
			}
		}

		b.Databases[lang.EventTargetsDatabase].Symbols[stored.Key] = &stored

		return
	}

	iterates := row.Kind == lang.SymbolListWord && sym.Target == ""
	if row.Kind == lang.SymbolEffect || slices.Contains(row.Shapes, lang.ShapeEffects) {
		eff := *sym
		eff.Database = lang.EffectsDatabase
		eff.Kind = lang.SymbolEffect
		eff.Iterates = iterates
		b.Databases[lang.EffectsDatabase].Symbols[eff.Key] = &eff
	}

	if row.Kind == lang.SymbolTrigger || slices.Contains(row.Shapes, lang.ShapeTriggers) {
		trg := *sym
		trg.Database = lang.TriggersDatabase
		trg.Kind = lang.SymbolTrigger
		trg.Iterates = iterates
		if eff := b.Databases[lang.EffectsDatabase].Symbols[trg.Key]; eff != nil && eff.Field != nil && trg.Field != nil {
			trg.Field = eff.Field
		}

		b.Databases[lang.TriggersDatabase].Symbols[trg.Key] = &trg
	}
}
