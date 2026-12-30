package lang

import (
	"cmp"
	"slices"
	"strings"

	"paradox-modding-tools/internal/engine/jomini"
)

// ChainStep is one step of a dotted scope chain, such as father in root.father.
type ChainStep struct {
	Symbol *Symbol
	Scope  string
}

// SymbolDatabases lists the dump symbol databases in lookup precedence order.
var SymbolDatabases = []string{EffectsDatabase, TriggersDatabase, EventTargetsDatabase}

// EffectTriggerDatabases lists the databases of effects and triggers.
var EffectTriggerDatabases = []string{EffectsDatabase, TriggersDatabase}

// NoScope lists the words console dumps write when a symbol has no scope restriction.
var NoScope = []string{"none", "all", "any", "none/any"}

// LookupSymbol returns a database's symbol for key, exact first and then lower-cased.
func (s *Schema) LookupSymbol(database, key string) *Symbol {
	owner := s.Databases[database]
	if owner == nil {
		return nil
	}

	if sym := owner.Symbols[key]; sym != nil {
		return sym
	}

	if lower := strings.ToLower(key); lower != key {
		return owner.Symbols[lower]
	}

	return nil
}

// ListKeys returns the sorted symbol keys of database.
func (s *Schema) ListKeys(database string) []string {
	owner := s.Databases[database]
	if owner == nil {
		return nil
	}

	return owner.Keys
}

// FindSymbol returns the first effect, trigger or event target matching key.
func (s *Schema) FindSymbol(key string) *Symbol {
	for _, database := range SymbolDatabases {
		if sym := s.LookupSymbol(database, key); sym != nil {
			return sym
		}
	}

	return nil
}

// DeclaresModifier reports whether the game's modifier dump lists key.
func (s *Schema) DeclaresModifier(key string) bool {
	owner := s.Databases[ModifiersDatabase]

	return owner != nil && owner.Symbols[key] != nil
}

// ModifierDatabase returns the database defining modifier types or formats in s.
func (s *Schema) ModifierDatabase() string {
	return cmp.Or(s.ModifierTypes, "modifier_definition_formats")
}

// FindKeyCall parses a parenthesized function call such as squared_distance(root) and resolves its
// symbol.
func (s *Schema) FindKeyCall(key string, start int) (jomini.CallStep, *Symbol, bool) {
	step, ok := jomini.ParseParenthesized(key, start)
	if !ok {
		return jomini.CallStep{}, nil, false
	}

	sym := cmp.Or(s.FindSymbol(step.Text), s.LookupEventTarget(step.Text, true))

	return step, sym, sym != nil
}

func (s *Schema) findStatementCall(tree *jomini.Tree, stmt int32) (jomini.CallStep, *Symbol, bool) {
	span := tree.UnquotedSpan(tree.Statements[stmt].Key)

	return s.FindKeyCall(tree.Text(span), span.Start)
}

// FindCallee returns the symbol name invoked by stmt's key, stripping any parenthesized argument.
func (s *Schema) FindCallee(tree *jomini.Tree, stmt int32) string {
	if step, _, ok := s.findStatementCall(tree, stmt); ok {
		return step.Text
	}

	return tree.Unquoted(tree.Statements[stmt].Key)
}

func (sym *Symbol) findStar(key string) (start, end int, fits bool) {
	prefix, suffix, ok := strings.Cut(sym.Key, "*")
	if !ok {
		return 0, 0, false
	}

	start, end = len(prefix), len(key)-len(suffix)

	return start, end, end > start && !strings.Contains(key[start:end], ".") &&
		strings.HasPrefix(key, prefix) && strings.HasSuffix(key, suffix)
}

// FindStarKeys returns the star keys in database that key fits, such as has_relation_* for
// has_relation_rival.
func (s *Schema) FindStarKeys(database, key string) []*Symbol {
	owner := s.Databases[database]
	key = strings.ToLower(key)
	if owner == nil || !strings.Contains(key, "_") {
		return nil
	}

	if sym := owner.Symbols[key]; sym != nil {
		return sym.StarKeys
	}

	var best []*Symbol
	shortest := len(key)
	for _, starKey := range owner.StarKeys {
		start, end, fits := starKey.findStar(key)
		switch {
		case !fits:

		case end-start < shortest:
			best, shortest = []*Symbol{starKey}, end-start

		case end-start == shortest && len(best) > 0 && starKey.Key == best[0].Key:
			best = append(best, starKey)
		}
	}

	return best
}

// LookupEventTarget returns the event target symbol for key, with or without a trailing colon.
func (s *Schema) LookupEventTarget(key string, prefixed bool) *Symbol {
	if prefixed {
		key += ":"
	}

	return s.LookupSymbol(EventTargetsDatabase, key)
}

// FindEventTarget returns the leading event target of a key or value chain such as root.father or
// scope:target.
func (s *Schema) FindEventTarget(text string) *Symbol {
	head := jomini.FirstStep(text, 0)
	if !head.Prefix.IsEmpty() {
		prefix := text[head.Prefix.Start:head.Prefix.End]
		if sym := s.LookupEventTarget(prefix, true); sym != nil {
			return sym
		}

		if sym := s.LookupEventTarget(prefix, false); sym != nil && sym.Wild {
			return sym
		}

		return nil
	}

	sym := s.LookupEventTarget(text[head.Span.Start:head.Span.End], false)
	if sym == nil || sym.Wild {
		return nil
	}

	return sym
}

// IsEventTarget reports whether text begins with a known event target.
func (s *Schema) IsEventTarget(text string) bool {
	return s.FindEventTarget(text) != nil
}

func (s *Schema) isChain(text string) bool {
	return s.IsEventTarget(text) && !slices.ContainsFunc(jomini.Steps(text, 0), func(step jomini.Step) bool {
		return s.FindEventTarget(text[step.Span.Start:step.Span.End]) == nil
	})
}

// LookupPrefix returns the database referenced after an event-target colon prefix such as scope:
// or culture:, returning false when prefix is no colon event target.
func (s *Schema) LookupPrefix(prefix string) (string, bool) {
	sym := s.LookupEventTarget(prefix, true)
	if sym == nil {
		return "", false
	}

	dbs := sym.Field.AllDatabases()
	if len(dbs) == 0 {
		return "", true
	}

	return dbs[0], true
}

// ResolveChain follows a dotted chain of event targets from holder's scope and returns each step
// with the scope type reached after it.
func (s *Schema) ResolveChain(text string, holder *Record, savedScopes []SavedScope) []ChainStep {
	steps := jomini.Steps(text, 0)
	chain := make([]ChainStep, len(steps))
	scope, isKnown := "", true
	if holder != nil {
		scope = holder.Scope
	}

	for pos, step := range steps {
		label := strings.ToLower(text[step.Span.Start:step.Span.End])
		prefix := strings.ToLower(text[step.Prefix.Start:step.Prefix.End])
		sym := s.LookupEventTarget(cmp.Or(prefix, label), prefix != "")
		chain[pos].Symbol = sym
		if !isKnown {
			continue
		}

		scope = s.stepChainScope(step, text, label, prefix, scope, sym, holder, savedScopes)
		chain[pos].Scope = scope
		isKnown = scope != ""
	}

	return chain
}

func (s *Schema) stepChainScope(
	step jomini.Step, text, label, prefix, scope string,
	sym *Symbol, holder *Record, savedScopes []SavedScope,
) string {
	switch {
	case label == EventTargetRoot && holder != nil:
		return holder.Root

	case label == EventTargetThis:
		return scope

	case label == EventTargetPrevious:
		if holder != nil && len(holder.Previous) > 0 {
			return holder.Previous[0]
		}

		return ""

	case prefix == "scope":
		return FindSavedScopeType(savedScopes, text[step.Name.Start:step.Name.End])

	case prefix != "":
		return sym.ResolveTarget("")

	default:
		return sym.ResolveTarget(scope)
	}
}

// FindSavedScopeType returns the scope type of the scope saved under key, or "" where its saves
// disagree.
func FindSavedScopeType(savedScopes []SavedScope, key string) string {
	scope, isSaved := "", false
	for _, saved := range savedScopes {
		if saved.Key != key {
			continue
		}

		if isSaved && saved.Scope != scope {
			return ""
		}

		scope, isSaved = saved.Scope, true
	}

	return scope
}

// ResolveTarget returns the output scope type sym transitions to from scope, or "" if disallowed
// or unknown.
func (sym *Symbol) ResolveTarget(scope string) string {
	if sym == nil || sym.Wild || (scope != "" && len(sym.Scopes) > 0 && !slices.Contains(sym.Scopes, scope)) {
		return ""
	}

	return sym.Target
}

// IsScope reports whether scope names a runnable scope type in s.
func (s *Schema) IsScope(scope string) bool {
	sym := s.LookupSymbol(ScopeTypesDatabase, scope)

	return sym != nil && sym.Runs && !slices.Contains(NoScope, scope)
}

// LookupConstruct looks up a language construct or formula step valid inside parent's block.
func (s *Schema) LookupConstruct(parent *Record, key string, block bool) *Symbol {
	if branch := lookupWeightedBranch(parent, key, block); branch != nil {
		return branch
	}

	if branch := lookupCase(parent, key, block); branch != nil {
		return branch
	}

	for _, sym := range s.Constructs {
		if len(sym.Key) != len(key) || !strings.EqualFold(sym.Key, key) {
			continue
		}

		if constructFits(sym, parent, block) {
			return sym
		}
	}

	if step := s.LookupStep(key); step != nil && parent.takesShape(step.Shapes) {
		return step
	}

	return nil
}

// LookupStep returns the step of a formula or a weight that key is, or nil.
func (s *Schema) LookupStep(key string) *Symbol {
	for _, step := range s.FormulaSteps {
		if len(step.Key) == len(key) && strings.EqualFold(step.Key, key) {
			return step
		}
	}

	return nil
}

func lookupWeightedBranch(parent *Record, key string, block bool) *Symbol {
	if parent == nil || !block || !jomini.Classify(key).IsNumberKey() {
		return nil
	}

	var holderField *Spec
	switch {
	case parent.Construct != nil && parent.Construct.Field != nil:
		holderField = parent.Construct.Field

	case parent.Symbol != nil && parent.Symbol.Field != nil:
		holderField = parent.Symbol.Field

	default:
		holderField = parent.Field
	}

	numField := holderField.Child(jomini.NumberKey)
	if numField == nil || !numField.Weighted {
		return nil
	}

	return &Symbol{
		Key:    key,
		Kind:   SymbolControlFlow,
		Field:  numField,
		Source: numField.Source,
	}
}

// lookupCase returns the case of a switch that key is, whose block runs in the scope around it.
func lookupCase(parent *Record, key string, block bool) *Symbol {
	if parent == nil || parent.Construct == nil || !block || parent.Construct.Field.Child(key) != nil {
		return nil
	}

	field := parent.Construct.Field.Child(AnyKey)
	if field == nil || field.Shape != ShapeAround {
		return nil
	}

	return &Symbol{Key: AnyKey, Kind: SymbolControlFlow, Field: field, Source: field.Source}
}

func constructFits(sym *Symbol, parent *Record, block bool) bool {
	shape := findRecordShape(parent)
	if sym.Field != nil && sym.Field.ValueKind == ValueBlock && !sym.Field.TakesSingleValue() && !block {
		return false
	}

	if len(sym.Shapes) == 0 {
		return true
	}

	if shape == ShapeUnknown || shape == ShapeArguments {
		return !sym.Plain
	}

	if shape == ShapeEffectArguments {
		return slices.Contains(sym.Shapes, ShapeEffects)
	}

	if shape == ShapeTriggerArguments {
		return slices.Contains(sym.Shapes, ShapeTriggers)
	}

	if shape == ShapeSetup {
		return slices.Contains(sym.Shapes, ShapeEffects)
	}

	if shape.IsFormula() {
		return slices.ContainsFunc(sym.Shapes, Shape.IsFormula)
	}

	return slices.Contains(sym.Shapes, shape)
}

// takesShape reports whether r's block has one of shapes, or may have it where its field takes both
// a formula and a weight.
func (r *Record) takesShape(shapes []Shape) bool {
	shape := findRecordShape(r)

	return slices.Contains(shapes, shape) ||
		(shape.IsFormula() && r.Field != nil && slices.ContainsFunc(r.Field.MoreShapes, func(other Shape) bool {
			return slices.Contains(shapes, other)
		}))
}

// TakesSingleValue reports whether f accepts a single non-block value.
func (f *Spec) TakesSingleValue() bool {
	return f != nil &&
		((f.ValueKind != "" && f.ValueKind != ValueUnknown && f.ValueKind != ValueBlock) ||
			len(f.MoreValues) > 0)
}

// ListConstructs returns all constructs and formula steps valid inside holder's block.
func (s *Schema) ListConstructs(holder *Record) []*Symbol {
	var list []*Symbol
	shape := findRecordShape(holder)
	for _, sym := range s.Constructs {
		if len(sym.Shapes) == 0 || shape == ShapeUnknown || holder.takesShape(sym.Shapes) ||
			(shape == ShapeSetup && slices.Contains(sym.Shapes, ShapeEffects)) {
			list = append(list, sym)
		}
	}

	for _, sym := range s.FormulaSteps {
		if holder.takesShape(sym.Shapes) {
			list = append(list, sym)
		}
	}

	return list
}

// MatchIterator returns the row of s.Iterators whose prefix key has, and what follows the prefix in
// key.
func (s *Schema) MatchIterator(key string) (*Symbol, string, bool) {
	lower := strings.ToLower(key)
	for _, sym := range s.Iterators {
		prefix, ok := strings.CutSuffix(sym.Key, "*")
		if ok && strings.HasPrefix(lower, prefix) && len(lower) > len(prefix) {
			return sym, key[len(prefix):], true
		}
	}

	return nil, "", false
}

// IsIterator reports whether sym iterates over a list of scopes (such as every_vassal or
// any_vassal).
func (s *Schema) IsIterator(sym *Symbol) bool {
	if sym == nil {
		return false
	}

	if sym.Kind == SymbolIterator || sym.Iterates {
		return true
	}

	// The dumps say what an iterator leads to. random_list leads nowhere, and only has the prefix.
	_, _, matched := s.MatchIterator(sym.Key)

	return matched && sym.Target != "" && slices.Contains(EffectTriggerDatabases, sym.Database)
}
