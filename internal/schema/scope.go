package schema

import (
	"slices"
	"strings"

	"paradox-modding-tools/internal/jomini"
)

// scope.go holds the event targets the dumps declare and the scopes they lead to: a chain of event
// targets, as root.father.culture, followed from the scopes in reach at a statement.

// Scopes are the scope types in reach at one statement, which a chain's event targets lead back
// to.
type Scopes struct {
	// Scope is the scope type the statement runs in, and Root the one its definition starts in.
	// Each is "" where it is not known.
	Scope string
	Root  string

	// Previous are the scope types entered before Scope, the nearest first: where prev leads.
	Previous []string

	// Saved are the scopes saved before the statement, in the order saved.
	Saved []SavedScope
}

// lookupScope returns the scope type that root, this or prev leads to, and false for any other
// key.
func (s Scopes) lookupScope(key string) (string, bool) {
	switch {
	case key == EventTargetRoot:
		return s.Root, true
	case key == EventTargetThis:
		return s.Scope, true
	case key != EventTargetPrevious:
		return "", false
	case len(s.Previous) > 0:
		return s.Previous[0], true
	}

	return "", true
}

// lookupSaved returns the scope type of the scope last saved under a key, and "" with the cause
// where it is not known.
func (s Scopes) lookupSaved(key string) (string, UnknownCause) {
	for _, saved := range slices.Backward(s.Saved) {
		switch {
		case saved.Key != key:
		case saved.ScopeType == "":
			return "", CauseSavedScopeType
		default:
			return saved.ScopeType, ""
		}
	}

	return "", CauseSavedScopeMissing
}

// A SavedScope is one scope saved under a key, as save_scope_as = target saves the scope that
// scope:target reads.
type SavedScope struct {
	Key string `json:"key"`

	// ScopeType is "" where it is not known.
	ScopeType string `json:"scopeType"`
}

// A ChainStep is one step of a chain, followed to the scope it leads to.
type ChainStep struct {
	jomini.ChainStep

	// Definition is the event target the step names, and nil for one the dumps do not declare.
	Definition *Definition

	// Scope is the scope type the chain has reached after the step, and "" where it is not known.
	Scope string

	// Cause is why PMT does not check the step, and "" where it does.
	Cause UnknownCause
}

// ResolveChain follows a chain of event targets, as root.father.culture, written at a statement
// with the given scopes. It returns each step with the scope type reached after it: root leads to
// Root, this to Scope, prev to the first of Previous, scope:x to the type last saved under x, and
// any other event target to its target. Once a step leads to no known scope, no later step is
// followed. The base is where the chain starts in its file, and the steps' spans are the file's.
func (s *Schema) ResolveChain(text string, base int, scopes Scopes) []ChainStep {
	textAt := func(span jomini.Span) string {
		if span.IsEmpty() {
			return ""
		}

		return text[span.Start-base : span.End-base]
	}

	var chain []ChainStep
	scope, stop := scopes.Scope, UnknownCause("")
	for _, step := range jomini.SplitChain(text, base) {
		chainStep := ChainStep{ChainStep: step}
		key, prefix := strings.ToLower(textAt(step.Span)), strings.ToLower(textAt(step.Prefix))
		if prefix == "" {
			chainStep.Definition, _ = s.LookupEventTarget(key)
		} else {
			chainStep.Definition, _ = s.LookupPrefixed(prefix)
		}

		scopeType, isScopeKey := scopes.lookupScope(key)
		switch {
		case stop != "":
			chainStep.Cause = stop

		case isScopeKey:
			chainStep.Scope = scopeType

		case prefix == SavedScopes:
			chainStep.Scope, chainStep.Cause = scopes.lookupSaved(textAt(step.Key))

		case prefix != "":
			// A key after a colon names one definition, whatever scope the chain has reached.
			chainStep.Scope, chainStep.Cause = chainStep.Definition.ResolveTarget("")
			if chainStep.Cause == "" && chainStep.Definition.hasScopes() {
				chainStep.Cause = CausePrefixScope
			}

		default:
			chainStep.Scope, chainStep.Cause = chainStep.Definition.ResolveTarget(scope)
			if scope == "" && chainStep.Cause == "" && chainStep.Definition.hasScopes() {
				chainStep.Cause = CauseChainScope
			}
		}

		if stop == "" && chainStep.Scope == "" {
			stop = CauseChainStep
			if isScopeKey {
				stop = CauseChainScope
			}
		}

		scope = chainStep.Scope
		chain = append(chain, chainStep)
	}

	return chain
}

// ResolveTarget returns the scope type an event target leads to from a scope of the given type,
// and "" for a nil event target and one written where its scopes do not allow. An unknown scope,
// "", is taken as allowed. Where the event target is a wild card, or leads to no scope type, it
// returns the cause.
func (d *Definition) ResolveTarget(scope string) (string, UnknownCause) {
	switch {
	case d == nil, scope != "" && len(d.Scopes) > 0 && !slices.Contains(d.Scopes, scope):
		return "", ""
	case d.Wild:
		return "", CauseScopeUnnamed
	case d.Target == "":
		return "", CauseNoScopeType
	}

	return d.Target, ""
}

// hasScopes reports whether an event target lists the scope types it may be written in, which a
// chain checks it against. It is false for a nil event target.
func (d *Definition) hasScopes() bool {
	return d != nil && len(d.Scopes) > 0
}

// LookupPrefixDatabase returns the database of the keys written after an event target's colon, as
// the saved scopes for scope:x. It returns "" for a word that is no event target taking a key,
// and "" with the cause where the dumps do not say which database the key names.
func (s *Schema) LookupPrefixDatabase(prefix string) (string, UnknownCause) {
	eventTarget, ok := s.LookupPrefixed(prefix)
	if !ok {
		return "", ""
	}

	if eventTarget.Field == nil || !eventTarget.Field.Value.Value.NamesDatabase() {
		return "", CausePrefixDatabase
	}

	return eventTarget.Field.Value.Value.Database, ""
}

// NamesDatabase reports whether the value is the key of a definition: a reference, or an event
// target where a definition's key fits too.
func (e Expected) NamesDatabase() bool {
	return e.Database != "" && (e.ValueType == ValueTypeReference || e.ValueType == ValueTypeEventTarget)
}

// IsEventTarget reports whether a key or a value starts with an event target.
func (s *Schema) IsEventTarget(text string) bool {
	_, ok := s.FindEventTarget(text)

	return ok
}

// IsChain reports whether a text is a chain whose every step is an event target, as owner.ruler
// is and war.0051.start is not.
func (s *Schema) IsChain(text string) bool {
	for _, step := range jomini.SplitChain(text, 0) {
		if _, ok := s.FindEventTarget(text[step.Span.Start:step.Span.End]); !ok {
			return false
		}
	}

	return true
}

// FindEventTarget returns the event target a key or a value starts with, as root in root.father.
// One that takes a key after a colon, as scope:x, is found by the word before the colon. A wild
// card is an event target only when written with its colon.
func (s *Schema) FindEventTarget(text string) (*Definition, bool) {
	first := jomini.ParseChainStep(text, 0)
	if first.Prefix.IsEmpty() {
		eventTarget, ok := s.LookupEventTarget(text[first.Span.Start:first.Span.End])

		return eventTarget, ok && !eventTarget.Wild
	}

	prefix := text[first.Prefix.Start:first.Prefix.End]
	if eventTarget, ok := s.LookupPrefixed(prefix); ok {
		return eventTarget, true
	}

	eventTarget, ok := s.LookupEventTarget(prefix)

	return eventTarget, ok && eventTarget.Wild
}

// LookupEventTarget returns the event target the dumps declare for a key written alone, as father.
func (s *Schema) LookupEventTarget(key string) (*Definition, bool) {
	return s.LookupDefinition(DumpEventTargets, key)
}

// LookupPrefixed returns the event target the dumps declare for a word written before a colon and
// a key, as culture in culture:norse. The dumps list some event targets both ways, culture:norse
// and root.culture, each with its own scopes.
func (s *Schema) LookupPrefixed(prefix string) (*Definition, bool) {
	return s.LookupDefinition(DumpEventTargets, prefix+":")
}

// IsScope reports whether a word names a scope type that script runs in. What the dumps write for
// no scope, as none, names none.
func (s *Schema) IsScope(scopeType string) bool {
	definition, ok := s.LookupDefinition(DumpScopeTypes, scopeType)

	return ok && definition.Runs && !IsNoScope(scopeType)
}

// noScopeTypes are what the dumps write as a scope type where a definition has none: none in CK3's
// and Vic3's effects.log and triggers.log, none/any in EU5's. No dump of the three games writes
// all.
var noScopeTypes = []string{"none", "all", "none/any"}

// IsNoScope reports whether the dumps write a scope type to say that a definition has none.
func IsNoScope(scopeType string) bool {
	return slices.Contains(noScopeTypes, scopeType)
}
