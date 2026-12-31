package lang

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/files"
)

const modifierBoolKey = "boolean"

var (
	scriptCallers = []string{CallEffect, CallTrigger, CallValue}
	guiCallers    = []string{GUIBlockCalls, GUITemplateCalls, GUITagCalls}
)

type declarer struct {
	schema   *Schema
	copies   []ScriptedCopy
	widgets  []string
	declared []*Symbol
	bodyLast int32
}

// SetDeclared updates the workspace's mod-declared scripted symbols, modifier types, event
// namespaces and active bookmark setup folders. It returns the declarations that came, went or take
// other arguments, since a file that calls one of them has other references now.
func (s *Schema) SetDeclared(
	mounts *game.Mounts, changed []game.File, unread map[string]bool, setups []string,
	parse func(path string) (*jomini.Tree, error),
) []Reference {
	declaring := slices.DeleteFunc(slices.Clone(changed), func(file game.File) bool {
		return (file.Format != game.FormatScript && file.Format != game.FormatGUI) || !s.Declares(file)
	})
	declarers := s.listDeclarers(declaring, parse)
	next := &modDeclared{byFile: make(map[string]*declarer), unread: unread, setups: setups}

	previous := s.loadDeclared()
	stale := previous == nil || !maps.Equal(unread, previous.unread)
	if previous != nil {
		next.byFile = maps.Clone(previous.byFile)
		next.callees = previous.callees
	}

	for _, file := range changed {
		stale = stale || (next.byFile[file.FoldedPath] != nil && len(next.byFile[file.FoldedPath].copies) > 0)
		delete(next.byFile, file.FoldedPath)
	}

	for pos, decl := range declarers {
		if decl != nil {
			file := declaring[pos]
			order := locateFileOrder(mounts, file, int32(pos))
			decl.place(file, order, file.Origin != game.OriginVanilla)
			next.byFile[file.FoldedPath] = decl
			stale = stale || len(decl.copies) > 0
		}
	}

	stale = next.moveCopies(mounts) || stale
	if stale {
		next.callees = s.resolveModded(next)
	}

	next.winners = maps.Clone(next.callees)
	if next.winners == nil {
		next.winners = make(map[string]*Symbol)
	}

	for foldedPath, decl := range next.byFile {
		if unread[foldedPath] {
			continue
		}

		for _, sym := range decl.declared {
			next.winners[sym.Database+":"+sym.Key] = sym
		}
	}

	if s.mods == nil {
		s.mods = new(atomic.Pointer[modDeclared])
	}

	s.mods.Store(next)
	if previous == nil {
		previous = &modDeclared{}
	}

	return s.listRedeclared(previous.winners, next.winners)
}

func (s *Schema) listRedeclared(before, after map[string]*Symbol) []Reference {
	modded := maps.Clone(after)
	maps.Copy(modded, before)

	var redeclared []Reference
	for key := range modded {
		database, name, _ := strings.Cut(key, ":")
		was, is := s.LookupScripted(before, database, name), s.LookupScripted(after, database, name)
		if !hasSameArguments(was, is) {
			redeclared = append(redeclared, Reference{Database: database, Name: name})
		}
	}

	return redeclared
}

func hasSameArguments(first, second *Symbol) bool {
	if first == nil || second == nil {
		return first == second
	}

	return maps.Equal(first.Saves, second.Saves) && reflect.DeepEqual(first.Field, second.Field)
}

// Fork returns a copy of s in which SetDeclared changes nothing of s. All else is shared.
func (s *Schema) Fork() *Schema {
	fork := *s
	fork.mods = new(atomic.Pointer[modDeclared])
	fork.mods.Store(s.loadDeclared())

	return &fork
}

func (s *Schema) loadDeclared() *modDeclared {
	if s.mods == nil {
		return nil
	}

	return s.mods.Load()
}

// moveCopies gives the copies of the files that stand elsewhere in mounts, as after a new load
// order, their new places, drops the files that mounts no longer has, and reports whether there
// are any of either.
func (m *modDeclared) moveCopies(mounts *game.Mounts) bool {
	hasMoved := false
	for foldedPath, decl := range m.byFile {
		pos, ok := mounts.FindFile(foldedPath)
		if !ok {
			delete(m.byFile, foldedPath)
			hasMoved = true
		}

		if !ok || len(decl.copies) == 0 {
			continue
		}

		order := locateFileOrder(mounts, mounts.Files[pos], pos)
		if old := decl.copies[0].Order; old.Root == order.Root && old.Position == order.Position {
			continue
		}

		// The copies of the one before may be read meanwhile.
		moved := *decl
		moved.copies = slices.Clone(decl.copies)
		moved.place(mounts.Files[pos], order, decl.copies[0].FromMod)
		m.byFile[foldedPath] = &moved
		hasMoved = true
	}

	return hasMoved
}

// ListSetups returns the setup folders named by the winning bookmarks in listing, sorted and
// deduplicated.
func (s *Schema) ListSetups(
	mounts *game.Mounts, listing []game.File, parse func(path string) (*jomini.Tree, error),
) []string {
	gameRow := s.GameRow()
	if gameRow.BookmarkFolder == "" {
		return nil
	}

	var winnerRule WinnerRule
	if names, _ := RankDatabases(s.Databases, gameRow.BookmarkFolder, true); len(names) > 0 {
		winnerRule = s.Databases[names[0]].WinnerRule
	}

	var bookmarks []game.File
	for _, file := range listing {
		if strings.HasPrefix(file.StageRelativePath(), gameRow.BookmarkFolder+"/") {
			bookmarks = append(bookmarks, file)
		}
	}

	slices.SortStableFunc(bookmarks, func(a, b game.File) int {
		return winnerRule.CompareOrder(
			locateFileOrder(mounts, a, 0),
			locateFileOrder(mounts, b, 0),
		)
	})

	modes := make(map[string][]string)
	folders := make(map[string][]string)
	for _, bookmark := range bookmarks {
		tree, err := parse(bookmark.Path)
		if err != nil {
			continue
		}

		for child := range tree.Children(0) {
			mode, name := SplitEntryMode(tree.Unquoted(tree.Statements[child].Key), s.EntryModes)
			folder, _ := tree.FindChildValue(child, gameRow.SetupKey)
			modes[name] = append(modes[name], mode)
			folders[name] = append(folders[name], folder)
		}
	}

	var setups []string
	for name := range modes {
		winner, ok := winnerRule.FindWinner(modes[name], make([]int, len(modes[name])))
		if ok && folders[name][winner.Copy] != "" {
			setups = append(setups, folders[name][winner.Copy])
		}
	}

	slices.Sort(setups)

	return slices.Compact(setups)
}

func (s *Schema) resolveModded(mods *modDeclared) map[string]*Symbol {
	groups := make(map[string][]ScriptedCopy)
	for key, copies := range s.ScriptedCopies {
		if slices.ContainsFunc(copies, func(sc ScriptedCopy) bool { return mods.unread[sc.FoldedPath] }) {
			groups[key] = nil
		}
	}

	for _, foldedPath := range slices.Sorted(maps.Keys(mods.byFile)) {
		if mods.unread[foldedPath] {
			continue
		}

		for _, sc := range mods.byFile[foldedPath].copies {
			if sc.Symbol.Kind != SymbolModifier && s.FindSymbol(sc.Copy.Name) != nil {
				continue
			}

			cloned := *sc.Symbol
			cloned.Saves = maps.Clone(cloned.Saves)
			cloned.Field = cloned.Field.Clone()
			sc.Symbol = &cloned
			key := s.toScriptedKey(sc.Copy)
			groups[key] = append(groups[key], sc)
		}
	}

	winners := make(map[string]*Symbol, len(groups))
	var modded []ScriptedCopy
	for key, group := range groups {
		for _, sc := range s.ScriptedCopies[key] {
			if !mods.unread[sc.FoldedPath] {
				group = append(group, sc)
			}
		}

		winner, ok := s.findScriptedWinner(group)
		winners[key] = winner.Symbol
		if ok && winner.FromMod {
			modded = append(modded, winner)
		}
	}

	s.TypeParameters(modded)
	s.ResolveRelays(modded, winners)

	return winners
}

func (s *Schema) findScriptedWinner(copies []ScriptedCopy) (ScriptedCopy, bool) {
	if len(copies) == 0 {
		return ScriptedCopy{}, false
	}

	var rule WinnerRule
	if db := s.Databases[copies[0].Copy.Database]; db != nil {
		rule = db.WinnerRule
	}

	ordered := slices.SortedStableFunc(slices.Values(copies), func(a, b ScriptedCopy) int {
		return rule.CompareOrder(a.Order, b.Order)
	})
	modes := make([]string, len(ordered))
	priorities := make([]int, len(ordered))
	for i, sc := range ordered {
		modes[i], priorities[i] = sc.Copy.Mode, sc.Copy.Priority
	}

	winner, ok := rule.FindWinner(modes, priorities)
	if !ok {
		return ScriptedCopy{}, false
	}

	return ordered[winner.Copy], true
}

func locateFileOrder(mounts *game.Mounts, file game.File, fallback int32) CopyOrder {
	order := CopyOrder{RelativePath: file.StageRelativePath(), Position: fallback}
	if mounts == nil {
		return order
	}

	if filePos, ok := mounts.FindFile(file.Path); ok {
		order.Root = mounts.RootIndex(filePos)
		order.Position = filePos
	}

	return order
}

func (s *Schema) toScriptedKey(definition Copy) string {
	name := definition.Name
	if db := s.Databases[definition.Database]; db != nil && db.IsCaseless() {
		name = strings.ToLower(name)
	}

	return definition.Database + ":" + name
}

// LookupScripted returns the winning symbol for key in database, consulting winners before the
// base schema.
func (s *Schema) LookupScripted(winners map[string]*Symbol, database, key string) *Symbol {
	owner := s.Databases[database]
	if owner == nil {
		return nil
	}

	if owner.IsCaseless() {
		key = strings.ToLower(key)
	}

	if winner, isModded := winners[database+":"+key]; isModded {
		return winner
	}

	return owner.Symbols[key]
}

func (s *Schema) lookupCall(winners map[string]*Symbol, caller, key string) *Symbol {
	for _, database := range s.Callees[caller] {
		if callee := s.LookupScripted(winners, database, key); callee != nil {
			return callee
		}
	}

	return nil
}

func (s *Schema) findScripted(
	winners map[string]*Symbol, key string, format game.Format,
) (*Symbol, string, bool) {
	callers := scriptCallers
	if format == game.FormatGUI {
		callers = guiCallers
	}

	for _, caller := range callers {
		if callee := s.lookupCall(winners, caller, key); callee != nil {
			return callee, caller, true
		}
	}

	return nil, "", false
}

func (d *declarer) place(file game.File, order CopyOrder, fromMod bool) {
	for i := range d.copies {
		d.copies[i].FoldedPath = file.FoldedPath
		d.copies[i].Order = order
		d.copies[i].Order.Statement = d.copies[i].Copy.Statement
		d.copies[i].FromMod = fromMod
	}
}

// Declares reports whether file belongs to a database that declares callable symbols, modifier
// types or event namespaces.
func (s *Schema) Declares(file game.File) bool {
	if file.Format == game.FormatGUI {
		return true
	}

	for _, db := range s.FindDatabases(file) {
		if len(db.Callers) > 0 || db.Facts.Kind == KindModifier || db.Facts.Kind == KindEvent {
			return true
		}
	}

	return false
}

func (s *Schema) listDeclarers(
	declaring []game.File, parse func(path string) (*jomini.Tree, error),
) []*declarer {
	declarers := make([]*declarer, len(declaring))
	records := make([][]Record, files.Workers)
	EachParsed(declaring, parse, func(worker, idx int, tree *jomini.Tree) {
		declarers[idx] = &declarer{schema: s}
		records[worker] = s.WalkDeclarations(tree, declaring[idx], records[worker])
		declarers[idx].record(tree, records[worker])
		records[worker] = ClearRecords(records[worker])
	})

	return declarers
}

// EachParsed parses listing concurrently across files.Workers goroutines and invokes visit for
// each parsed file, returning all parse errors encountered.
func EachParsed[T any](
	listing []game.File, parse func(path string) (T, error),
	visit func(worker, idx int, parsed T),
) []error {
	failures := make([]error, len(listing))
	var next atomic.Int64
	var group sync.WaitGroup
	for worker := range files.Workers {
		group.Go(func() {
			for idx := int(next.Add(1) - 1); idx < len(listing); idx = int(next.Add(1) - 1) {
				parsed, err := parse(listing[idx].Path)
				if err != nil {
					failures[idx] = err

					continue
				}

				visit(worker, idx, parsed)
			}
		})
	}

	group.Wait()

	return slices.DeleteFunc(failures, func(err error) bool { return err == nil })
}

// TypeParameters infers parameter value types on copies from how their bodies use each $PARAM$.
func (s *Schema) TypeParameters(copies []ScriptedCopy) {
	for _, sc := range copies {
		s.typeSymbolParameters(sc.Symbol, sc.typings)
	}
}

func (s *Schema) typeSymbolParameters(scripted *Symbol, typings []typing) {
	if scripted == nil || scripted.Field == nil {
		return
	}

	for _, t := range typings {
		arg := scripted.Field.Child(t.Parameter)
		inferred := s.findTypingField(t)
		if arg != nil && isBetterParameterType(inferred, arg) {
			applyParameterType(arg, inferred)
		}
	}
}

func (s *Schema) findTypingField(t typing) *Spec {
	if t.Field == nil {
		database, _ := s.LookupPrefix(t.Prefix)
		if database == "" {
			return nil
		}

		return &Spec{
			Source:    facts.Certain,
			ValueKind: ValueReference,
			Database:  database,
		}
	}

	if !t.Field.HasValue() {
		return nil
	}

	copied := t.Field.Clone()
	if !copied.NamesDatabase() {
		copied.Source = facts.Source{Kind: facts.SourceCounted, Certainty: facts.CertaintyPossible}
	}

	return copied
}

func isBetterParameterType(incoming, current *Spec) bool {
	if incoming == nil || !incoming.HasValue() {
		return false
	}

	return !current.HasValue() || (incoming.NamesDatabase() && !current.NamesDatabase())
}

func applyParameterType(dst, src *Spec) {
	dst.ValueKind = src.ValueKind
	dst.Database = src.Database
	dst.Scopes = slices.Clone(src.Scopes)
	dst.Enum = slices.Clone(src.Enum)
	if len(src.MoreValues) > 0 {
		dst.MoreValues = make([]ValueSpec, len(src.MoreValues))
		for i, alt := range src.MoreValues {
			alt.Scopes = slices.Clone(alt.Scopes)
			alt.Enum = slices.Clone(alt.Enum)
			dst.MoreValues[i] = alt
		}
	} else {
		dst.MoreValues = nil
	}

	dst.TakesScriptValues = src.TakesScriptValues
	dst.Source = src.Source
}

// ResolveRelays propagates parameter types and saved-scope outputs across scripted definitions
// that forward parameters to one another.
func (s *Schema) ResolveRelays(copies []ScriptedCopy, winners map[string]*Symbol) {
	for hasNew := true; hasNew; {
		hasNew = false
		for _, sc := range copies {
			for _, rel := range sc.relays {
				if callee, _, ok := s.findScripted(winners, rel.Callee, game.FormatScript); ok {
					hasNew = passRelay(sc.Symbol, callee, rel) || hasNew
				}
			}
		}
	}
}

func passRelay(scripted, callee *Symbol, rel relay) bool {
	if scripted == nil || callee == nil {
		return false
	}

	hasNew := false
	if targetDB, ok := callee.Saves[rel.Argument]; ok {
		if _, exists := scripted.Saves[rel.Parameter]; !exists {
			if scripted.Saves == nil {
				scripted.Saves = make(map[string]string)
			}

			scripted.Saves[rel.Parameter] = targetDB
			hasNew = true
		}
	}

	param := scripted.Field.Child(rel.Parameter)
	arg := callee.Field.Child(rel.Argument)
	if param != nil && arg != nil && isBetterParameterType(arg, param) {
		applyParameterType(param, arg)
		hasNew = true
	}

	return hasNew
}

// DeclareFiles extracts all vanilla scripted definitions, modifier types, event namespaces and GUI
// widget types into s and returns the winning copies.
func (s *Schema) DeclareFiles(
	declaring []game.File, parse func(path string) (*jomini.Tree, error),
) []ScriptedCopy {
	s.ScriptedCopies = make(map[string][]ScriptedCopy)
	for name, db := range s.Databases {
		if len(db.Callers) > 0 || name == s.ModifierTypes || name == EventNamespacesDatabase {
			db.Symbols = make(map[string]*Symbol)
		}
	}

	for pos, decl := range s.listDeclarers(declaring, parse) {
		if decl == nil {
			continue
		}

		order := CopyOrder{RelativePath: declaring[pos].StageRelativePath(), Position: int32(pos)}
		decl.place(declaring[pos], order, false)
		for _, sc := range decl.copies {
			key := s.toScriptedKey(sc.Copy)
			s.ScriptedCopies[key] = append(s.ScriptedCopies[key], sc)
		}

		for _, sym := range decl.declared {
			if db := s.Databases[sym.Database]; db != nil {
				if db.Symbols == nil {
					db.Symbols = make(map[string]*Symbol)
				}

				db.Symbols[sym.Key] = sym
			}
		}

		s.DeclareWidgets(decl.widgets)
	}

	var winners []ScriptedCopy
	for key, copies := range s.ScriptedCopies {
		winner, ok := s.findScriptedWinner(copies)
		if !ok {
			continue
		}

		db := s.Databases[winner.Copy.Database]
		if db.Symbols == nil {
			db.Symbols = make(map[string]*Symbol)
		}

		db.Symbols[strings.TrimPrefix(key, db.Name+":")] = winner.Symbol
		winners = append(winners, winner)
	}

	return winners
}

// DeclareWidgets registers built-in or declared GUI widget type names on GUITypesDatabase.
func (s *Schema) DeclareWidgets(widgets []string) {
	types := s.Databases[GUITypesDatabase]
	if types == nil {
		return
	}

	if types.Symbols == nil {
		types.Symbols = make(map[string]*Symbol)
	}

	for _, widget := range widgets {
		if _, exists := types.Symbols[widget]; !exists {
			types.Symbols[widget] = &Symbol{Key: widget, Kind: SymbolScripted}
		}
	}
}

// record keeps what the records of a file declare. Each word it keeps is cloned, since one cut from
// the file's text holds all of it.
func (d *declarer) record(tree *jomini.Tree, records []Record) {
	for pos := range records {
		stmt, rec := int32(pos), &records[pos]
		if d.bodyLast <= stmt {
			d.bodyLast = 0
		}

		if d.bodyLast > 0 {
			body := &d.copies[len(d.copies)-1]
			body.typings = append(body.typings, listTypings(tree, stmt, rec)...)

			continue
		}

		if rec.Defines && rec.Category == CategoryDefinition {
			d.declare(*rec.Definition, tree, stmt)
		}

		if rec.Parent != nil && slices.Contains(rec.Parent.Namespaces, stmt) {
			ns := strings.Clone(tree.Unquoted(tree.Statements[stmt].Value))
			d.declared = append(d.declared, &Symbol{Database: EventNamespacesDatabase, Key: ns})
		}
	}
}

func listTypings(tree *jomini.Tree, stmt int32, rec *Record) []typing {
	current := tree.Statements[stmt]
	var typings []typing
	for _, span := range []jomini.Span{tree.UnquotedSpan(current.Key), tree.UnquotedSpan(current.Value)} {
		for _, step := range jomini.Steps(tree.Text(span), span.Start) {
			if step.Prefix.IsEmpty() {
				continue
			}

			if param, isWhole := findWholeParameter(tree.Text(step.Name)); isWhole {
				prefix := strings.Clone(tree.Text(step.Prefix))
				typings = append(typings, typing{Parameter: strings.Clone(param), Prefix: prefix})
			}
		}
	}

	param, isWhole := findWholeParameter(tree.Unquoted(current.Value))
	if isWhole && rec.Field != nil && rec.Category != CategoryEventTarget &&
		(rec.Parent == nil || rec.Parent.Callee == nil) {
		typings = append(typings, typing{Parameter: strings.Clone(param), Field: rec.Field})
	}

	return typings
}

func findWholeParameter(text string) (string, bool) {
	params := jomini.Parameters(text, 0)
	if len(params) == 0 || params[0].Span != (jomini.Span{End: len(text)}) {
		return "", false
	}

	nameSpan := params[0].Name

	return text[nameSpan.Start:nameSpan.End], true
}

func (d *declarer) declare(definition Copy, tree *jomini.Tree, stmt int32) {
	db := d.schema.Databases[definition.Database]
	if db == nil {
		return
	}

	definition.Name, definition.Mode = strings.Clone(definition.Name), strings.Clone(definition.Mode)
	if db.Facts.Kind == KindModifier {
		valField := &Spec{Source: facts.Certain, ValueKind: ValueNumber, TakesScriptValues: true}
		if val, _ := tree.FindChildValue(stmt, modifierBoolKey); val == Yes {
			valField = &Spec{Source: facts.Certain, ValueKind: ValueBool}
		}

		d.copies = append(d.copies, ScriptedCopy{
			Copy: definition,
			Symbol: &Symbol{
				Database: db.Name,
				Key:      definition.Name,
				Kind:     SymbolModifier,
				Field:    valField,
				Source:   facts.Certain,
			},
		})
	}

	base := tree.Unquoted(tree.Statements[stmt].Tag)
	if base != "" && slices.Contains(db.Callers, GUITagCalls) {
		d.widgets = append(d.widgets, strings.Clone(base))
	}

	if definition.Local || len(db.Callers) == 0 {
		return
	}

	if slices.Contains(db.Callers, GUITagCalls) {
		d.widgets = append(d.widgets, definition.Name)
	}

	sc := ScriptedCopy{Copy: definition}
	sc.Symbol, sc.relays = d.schema.makeScripted(db, definition.Name, tree, stmt)
	d.copies = append(d.copies, sc)
	if db.Parameters {
		d.bodyLast = tree.Statements[stmt].Last
	}
}

func (s *Schema) makeScripted(
	db *Database, key string, tree *jomini.Tree, stmt int32,
) (*Symbol, []relay) {
	sym := &Symbol{Database: db.Name, Key: key, Kind: SymbolScripted, Source: facts.Certain}
	if child, ok := tree.FindChild(stmt, GUIContextKey); ok && slices.Contains(db.Callers, GUITagCalls) {
		span := tree.UnquotedSpan(tree.Statements[child].Value)
		dataCall, isCall := jomini.ParseBracketed(strings.Clone(tree.Text(span)), span.Start)
		if isCall {
			sym.DataContext = &dataCall
		}
	}

	if !db.Parameters {
		return sym, nil
	}

	sym.Field = ListParameters(tree, stmt)
	saves, relays := s.listParameterSaves(tree, stmt)
	sym.Saves = saves

	return sym, relays
}

// ListParameters collects all $PARAM$ and $PARAM|default$ occurrences inside stmt's block as a
// parameter Field map.
func ListParameters(tree *jomini.Tree, stmt int32) *Spec {
	params := &Spec{Source: facts.Certain}
	undefaulted := make(map[string]bool)
	hasDefault := make(map[string]bool)
	for _, param := range tree.ListParameters(stmt) {
		name := tree.Text(param.Name)
		arg := params.BuildChild(name, facts.Certain)
		arg.SeenCount++
		if param.Span.End == param.Name.End+1 {
			undefaulted[name] = true
			arg.Default = ""
			arg.Required = RequirementAlways
		} else if !undefaulted[name] && !hasDefault[name] {
			hasDefault[name] = true
			arg.Default = strings.Clone(tree.Text(param.Default))
			arg.Required = RequirementOptional
		}
	}

	return params
}

func (s *Schema) listParameterSaves(tree *jomini.Tree, stmt int32) (map[string]string, []relay) {
	saves := make(map[string]string)
	var relays []relay
	for pos := stmt + 1; pos < tree.Statements[stmt].Last; pos++ {
		current := tree.Statements[pos]
		param, isWhole := findWholeParameter(tree.Unquoted(current.Value))
		if !isWhole || current.Key.IsEmpty() {
			continue
		}

		key := tree.Unquoted(current.Key)
		holder := tree.Unquoted(tree.Statements[current.Parent].Key)
		if targetDB, _ := s.findSavedDatabase(holder, key); targetDB != "" {
			saves[strings.Clone(param)] = targetDB
		} else if current.Parent != stmt {
			relays = append(relays, relay{
				Callee:    strings.Clone(holder),
				Argument:  strings.Clone(key),
				Parameter: strings.Clone(param),
			})
		}
	}

	return saves, relays
}

// findSavedDatabase returns the database key saves a name into, or "", and whether key is an
// argument of holder.
func (s *Schema) findSavedDatabase(holder, key string) (string, bool) {
	if db, ok := s.findSaveField(key).DefinedDatabase(); ok {
		return db, false
	}

	if db, ok := s.findSaveField(holder).Child(key).DefinedDatabase(); ok {
		return db, true
	}

	return "", false
}

func (s *Schema) findSaveField(key string) *Spec {
	if sym := s.LookupSymbol(EffectsDatabase, key); sym != nil {
		return sym.Field
	}

	if step := s.LookupStep(key); step != nil {
		return step.Field
	}

	return nil
}

func (w *walker) judgeScriptedCalls() {
	var ownDefs map[string]int32
	paramsByStmt := make(map[int32]*Spec)
	listParams := func(stmt int32) *Spec {
		if paramsByStmt[stmt] == nil {
			paramsByStmt[stmt] = ListParameters(w.tree, stmt)
		}

		return paramsByStmt[stmt]
	}

	for pos := range w.records {
		stmt, rec := int32(pos), &w.records[pos]
		if rec.Callee == nil || rec.Callee.Field == nil || (stmt == 0 && rec.Definition == nil) {
			continue
		}

		calleeDB := w.schema.Databases[rec.Callee.Database]
		if calleeDB == nil || !calleeDB.Parameters {
			continue
		}

		if ownDefs == nil {
			ownDefs = w.listOwnDefinitions()
		}

		current := w.tree.Statements[stmt]
		calleeName := w.tree.Unquoted(current.Key)
		paramField := rec.Callee.Field
		if ownStmt, ok := ownDefs[Reference{Database: rec.Callee.Database, Name: calleeName}.ToID()]; ok {
			paramField = listParams(ownStmt)
		}

		enclosing := &Spec{}
		if rec.Definition != nil {
			enclosing = listParams(rec.Definition.Statement)
		}

		w.verifyCallArguments(stmt, current, calleeName, paramField, enclosing, rec.Callee.Source)
	}
}

func (w *walker) verifyCallArguments(
	stmt int32, current jomini.Statement, calleeName string,
	paramField, enclosing *Spec, src facts.Source,
) {
	given := make(map[string]bool)
	for child := range w.tree.Children(stmt) {
		keySpan := w.tree.Statements[child].Key
		keyText := w.tree.Unquoted(keySpan)
		given[keyText] = true
		if paramField.Child(keyText) == nil && !keySpan.IsEmpty() {
			w.recordParameterDiagnostic(keySpan, keyText, calleeName, "Unknown", src)
		}
	}

	for _, param := range slices.Sorted(maps.Keys(paramField.Fields)) {
		_, isOuter := enclosing.Fields[param]
		arg := paramField.Fields[param]
		hasDefault := arg.Required != RequirementAlways
		if !given[param] && !isOuter && !hasDefault {
			w.recordParameterDiagnostic(current.Key, param, calleeName, "Missing", src)
		}
	}
}

func (w *walker) listOwnDefinitions() map[string]int32 {
	defs := make(map[string]int32)
	for pos := range w.records {
		if rec := &w.records[pos]; rec.Defines {
			id := rec.Definition.ToReference().ToID()
			if _, exists := defs[id]; !exists {
				defs[id] = rec.Definition.Statement
			}
		}
	}

	return defs
}

func (w *walker) recordParameterDiagnostic(
	span jomini.Span, parameter, callee, why string, src facts.Source,
) {
	diag := jomini.MakeDiagnostic(CheckParameterMismatch, span, src, why, parameter, callee)
	diag.Facts = DescribeReference(Reference{Name: parameter})
	diag.Facts["why"] = why
	diag.Facts["callee"] = callee
	w.diagnostics = append(w.diagnostics, diag)
}
