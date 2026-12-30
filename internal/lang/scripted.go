package lang

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
)

const (
	modSequence     = 1 << 30
	modifierBoolKey = "boolean"
)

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
// namespaces and active bookmark setup folders.
func (s *Schema) SetDeclared(
	changed []files.File, unread map[string]bool, setups []string,
	parse func(path string) (*jomini.Tree, error),
) {
	declaring := slices.DeleteFunc(slices.Clone(changed), func(file files.File) bool {
		return (file.Format != files.FormatScript && file.Format != files.FormatGUI) || !s.Declares(file)
	})
	declarers := s.listDeclarers(declaring, parse)
	next := &modDeclared{byFile: make(map[string]*declarer), unread: unread, setups: setups}

	previous := s.mods.Load()
	stale := previous == nil || !maps.Equal(unread, previous.unread)
	if previous != nil {
		next.byFile = maps.Clone(previous.byFile)
		next.sequence = previous.sequence
		next.callees = previous.callees
	}

	for _, file := range changed {
		stale = stale || (next.byFile[file.FoldedPath] != nil && len(next.byFile[file.FoldedPath].copies) > 0)
		delete(next.byFile, file.FoldedPath)
	}

	for pos, decl := range declarers {
		if decl != nil {
			next.sequence++
			decl.place(declaring[pos], modSequence+next.sequence)
			next.byFile[declaring[pos].FoldedPath] = decl
			stale = stale || len(decl.copies) > 0
		}
	}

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

	s.mods.Store(next)
}

// ListSetups returns the setup folders named by the winning bookmarks in listing, sorted and
// deduplicated.
func (s *Schema) ListSetups(
	listing []files.File, parse func(path string) (*jomini.Tree, error),
) []string {
	gameRow := s.GameRow()
	if gameRow.BookmarkFolder == "" {
		return nil
	}

	var winnerRule WinnerRule
	if names, _ := RankDatabases(s.Databases, gameRow.BookmarkFolder, true); len(names) > 0 {
		winnerRule = s.Databases[names[0]].WinnerRule
	}

	bookmarks := slices.DeleteFunc(slices.Clone(listing), func(file files.File) bool {
		return !strings.HasPrefix(file.StageRelativePath(), gameRow.BookmarkFolder+"/")
	})
	slices.SortStableFunc(bookmarks, func(a, b files.File) int {
		return files.CompareLoadOrder(a.StageRelativePath(), b.StageRelativePath())
	})

	modes := make(map[string][]string)
	folders := make(map[string][]string)
	for _, file := range bookmarks {
		tree, err := parse(file.Path)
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
			if s.FindSymbol(sc.Copy.Name) != nil {
				continue
			}

			cloned := *sc.Symbol
			cloned.Saves = maps.Clone(cloned.Saves)
			cloned.Field = cloneParameters(cloned.Field)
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
		if ok && winner.Sequence >= modSequence {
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
		return compareScriptedCopies(a, b, rule)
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

func compareScriptedCopies(first, second ScriptedCopy, rule WinnerRule) int {
	if !rule.ByLoadOrder() {
		if order := files.CompareLoadOrder(first.RelativePath, second.RelativePath); order != 0 {
			return order
		}
	}

	return cmp.Or(
		cmp.Compare(first.Sequence, second.Sequence),
		cmp.Compare(first.Copy.Statement, second.Copy.Statement),
	)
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
	winners map[string]*Symbol, key string, format files.Format,
) (*Symbol, string, bool) {
	callers := scriptCallers
	if format == files.FormatGUI {
		callers = guiCallers
	}

	for _, caller := range callers {
		if callee := s.lookupCall(winners, caller, key); callee != nil {
			return callee, caller, true
		}
	}

	return nil, "", false
}

func (d *declarer) place(file files.File, sequence int) {
	rel := file.StageRelativePath()
	for i := range d.copies {
		d.copies[i].FoldedPath = file.FoldedPath
		d.copies[i].RelativePath = rel
		d.copies[i].Sequence = sequence
	}
}

// Declares reports whether file belongs to a database that declares callable symbols, modifier
// types or event namespaces.
func (s *Schema) Declares(file files.File) bool {
	if file.Format == files.FormatGUI {
		return true
	}

	for _, db := range s.FindDatabases(file) {
		if len(db.Callers) > 0 || db.Rule.Kind == KindModifier || db.Rule.Kind == KindEvent {
			return true
		}
	}

	return false
}

func (s *Schema) listDeclarers(
	declaring []files.File, parse func(path string) (*jomini.Tree, error),
) []*declarer {
	declarers := make([]*declarer, len(declaring))
	records := make([][]Record, files.Workers)
	EachParsed(declaring, parse, func(worker, idx int, tree *jomini.Tree) {
		declarers[idx] = &declarer{schema: s}
		records[worker] = s.WalkDeclarations(tree, declaring[idx], records[worker])
		declarers[idx].record(tree, records[worker])
	})

	return declarers
}

// EachParsed parses listing concurrently across files.Workers goroutines and invokes visit for
// each parsed file, returning all parse errors encountered.
func EachParsed[T any](
	listing []files.File, parse func(path string) (T, error),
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

func cloneParameters(params *Field) *Field {
	if params == nil {
		return nil
	}

	clone := &Field{Source: params.Source, Fields: make(map[string]*Field, len(params.Fields))}
	for key, arg := range params.Fields {
		clone.Fields[key] = arg.Clone()
	}

	return clone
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

func (s *Schema) findTypingField(t typing) *Field {
	defSource := facts.Source{Kind: facts.SourceFacts, Certainty: facts.CertaintyCertain}
	if t.Field == nil {
		database, _ := s.LookupPrefix(t.Prefix)
		if database == "" {
			return nil
		}

		return &Field{
			Source:    defSource,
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

func isBetterParameterType(incoming, current *Field) bool {
	if incoming == nil || !incoming.HasValue() {
		return false
	}

	return !current.HasValue() || (incoming.NamesDatabase() && !current.NamesDatabase())
}

func applyParameterType(dst, src *Field) {
	dst.ValueKind = src.ValueKind
	dst.Database = src.Database
	dst.AlsoDatabases = slices.Clone(src.AlsoDatabases)
	dst.Scopes = slices.Clone(src.Scopes)
	dst.Enum = slices.Clone(src.Enum)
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
				if callee, _, ok := s.findScripted(winners, rel.Callee, files.FormatScript); ok {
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
	declaring []files.File, parse func(path string) (*jomini.Tree, error),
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

		decl.place(declaring[pos], pos)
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
			ns := tree.Unquoted(tree.Statements[stmt].Value)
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
				typings = append(typings, typing{Parameter: param, Prefix: tree.Text(step.Prefix)})
			}
		}
	}

	param, isWhole := findWholeParameter(tree.Unquoted(current.Value))
	if isWhole && rec.Field != nil && rec.Category != CategoryEventTarget &&
		(rec.Parent == nil || rec.Parent.Callee == nil) {
		typings = append(typings, typing{Parameter: param, Field: rec.Field})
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

	defSrc := facts.Source{Kind: facts.SourceFacts, Certainty: facts.CertaintyCertain}
	if db.Rule.Kind == KindModifier {
		valField := &Field{Source: defSrc, ValueKind: ValueNumber, TakesScriptValues: true}
		if val, _ := tree.FindChildValue(stmt, modifierBoolKey); val == Yes {
			valField = &Field{Source: defSrc, ValueKind: ValueBool}
		}

		d.declared = append(d.declared, &Symbol{
			Database: db.Name,
			Key:      definition.Name,
			Kind:     SymbolModifier,
			Field:    valField,
			Source:   defSrc,
		})
	}

	base := tree.Unquoted(tree.Statements[stmt].Tag)
	if base != "" && slices.Contains(db.Callers, GUITagCalls) {
		d.widgets = append(d.widgets, base)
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
	defSrc := facts.Source{Kind: facts.SourceFacts, Certainty: facts.CertaintyCertain}
	sym := &Symbol{Database: db.Name, Key: key, Kind: SymbolScripted, Source: defSrc}
	if child, ok := tree.FindChild(stmt, GUIContextKey); ok && slices.Contains(db.Callers, GUITagCalls) {
		if dataCall, isCall := tree.ParseBracketed(tree.Statements[child].Value); isCall {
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
func ListParameters(tree *jomini.Tree, stmt int32) *Field {
	defSrc := facts.Source{Kind: facts.SourceFacts, Certainty: facts.CertaintyCertain}
	params := &Field{Source: defSrc}
	undefaulted := make(map[string]bool)
	hasDefault := make(map[string]bool)
	for pos := stmt + 1; pos < tree.Statements[stmt].Last; pos++ {
		current := tree.Statements[pos]
		for _, span := range []jomini.Span{current.Key, current.Tag, current.Value} {
			for _, param := range jomini.Parameters(tree.Text(span), span.Start) {
				name := tree.Text(param.Name)
				arg := params.BuildChild(name, defSrc)
				arg.SeenCount++
				if param.Span.End == param.Name.End+1 {
					undefaulted[name] = true
					arg.Default = ""
					arg.Required = RequirementAlways
				} else if !undefaulted[name] && !hasDefault[name] {
					hasDefault[name] = true
					arg.Default = tree.Text(param.Default)
					arg.Required = RequirementOptional
				}
			}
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
			saves[param] = targetDB
		} else if current.Parent != stmt {
			relays = append(relays, relay{Callee: holder, Argument: key, Parameter: param})
		}
	}

	return saves, relays
}

// findSavedDatabase returns the database key saves a name into, or "", and whether key is an
// argument of holder.
func (s *Schema) findSavedDatabase(holder, key string) (string, bool) {
	if field := s.findSaveField(key); field != nil && field.Defines {
		return field.Database, false
	}

	if argument := s.findSaveField(holder).Child(key); argument != nil && argument.Defines {
		return argument.Database, true
	}

	return "", false
}

func (s *Schema) findSaveField(key string) *Field {
	if sym := s.LookupSymbol(EffectsDatabase, key); sym != nil {
		return sym.Field
	}

	for _, step := range s.StepSymbols {
		if strings.EqualFold(step.Key, key) {
			return step.Field
		}
	}

	return nil
}

func (w *walker) judgeScriptedCalls() {
	var ownDefs map[string]int32
	paramsByStmt := make(map[int32]*Field)
	listParams := func(stmt int32) *Field {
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

		enclosing := &Field{}
		if rec.Definition != nil {
			enclosing = listParams(rec.Definition.Statement)
		}

		w.verifyCallArguments(stmt, current, calleeName, paramField, enclosing, rec.Callee.Source)
	}
}

func (w *walker) verifyCallArguments(
	stmt int32, current jomini.Statement, calleeName string,
	paramField, enclosing *Field, src facts.Source,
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
			id := Reference{Database: rec.Definition.Database, Name: rec.Definition.Name}.ToID()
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
