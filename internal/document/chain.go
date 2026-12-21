package document

import (
	"slices"
	"strings"

	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/schema"
)

// A scope is the scope script acts on at one place.
type scope struct {
	// scopeType is the scope type, and "" where it is not known. cause is then the id of why.
	scopeType, cause string

	// isDeclared says the dumps or the definition's own line gave the scope type: no count did,
	// and it is no saved scope's.
	isDeclared bool
}

// The causes a scope is not known by.
const (
	causeUnknownStart   = "unknown-start"
	causeSavedElsewhere = "saved-elsewhere"
	causeSavedUnknown   = "saved-unknown"
	causeSeveralTargets = "several-targets"

	// causePreviousInPrevious is of a prev written after another, in one chain or in its block.
	causePreviousInPrevious = "prev-in-prev"
)

// SavedStep is the prefix of a saved scope in a chain, as in scope:actor.
const SavedStep = "scope:"

// followChain returns the block the braces of a chain open, in the scope the chain leads to from
// the block it is written in, as scope:actor.liege does, and the field of its last step where
// that is an event target. Where a source says the block holds script, it judges each event target
// by the scope it is written in. What a prev means after another, in the chain or in its block,
// differs between the games and is not known.
func (w *walk) followChain(in block, chain jomini.Span) (block, *schema.Field) {
	// The other steps every game reads in a chain, which lead to a scope the walk keeps.
	const (
		rootStep     = "root"
		previousStep = "prev"
		currentStep  = "this"
	)

	inside, target := in, (*schema.Field)(nil)
	inside.previous = in.scope
	previous := in.previous
	for _, step := range jomini.SplitChain(w.text[chain.Start:chain.End], chain.Start) {
		key := ToStepKey(w.text, step)
		target = w.eventTargets[key]
		switch key {
		case rootStep:
			inside.scope = in.root
		case previousStep:
			inside.scope = previous
			previous = scope{cause: causePreviousInPrevious}
			inside.previous = previous
		case currentStep:
		case SavedStep:
			inside.scope = w.lookupSavedScope(w.tree.TextAt(step.Key))
		default:
			if in.isDeclared() {
				w.findWrongScope(step.Span, target, inside.scope)
			}

			inside.scope = leadTarget(target)
		}
	}

	return inside, target
}

// ToStepKey returns the key the event targets hold a step of a chain under: its word in lower
// case, and its prefix with the colon where it has one, as scope: for scope:actor. The text is the
// file's, which the step's spans are of.
func ToStepKey(text string, step jomini.ChainStep) string {
	if !step.Prefix.IsEmpty() {
		return strings.ToLower(text[step.Prefix.Start:step.Prefix.End]) + ":"
	}

	head := step.Span
	if !step.Argument.IsEmpty() {
		head.End = step.Argument.Start - 1
	}

	return strings.ToLower(text[head.Start:head.End])
}

// categorizeChain returns that a word written as a chain is a link where its first step is an
// event target, as scope:actor.liege's is, and none for any other, as a file's name with its dot.
func (w *walk) categorizeChain(tokenClass jomini.TokenClass, chain jomini.Span) Category {
	if tokenClass != jomini.TokenChain || chain.IsEmpty() {
		return 0
	}

	first := jomini.ParseChainStep(w.text[chain.Start:chain.End], chain.Start)
	if w.eventTargets[ToStepKey(w.text, first)] == nil {
		return 0
	}

	return CategoryLink
}

// addChainReferences adds a reference for each name a chain writes after a prefix whose names
// one database defines, as k_france in title:k_france, and returns the last. It returns nil for
// a text that is no chain and for a chain that writes none.
func (w *walk) addChainReferences(tokenClass jomini.TokenClass, chain jomini.Span) *Occurrence {
	if tokenClass != jomini.TokenChain {
		return nil
	}

	var reference *Occurrence
	for target, name := range w.schema.ListPrefixedNames(w.text[chain.Start:chain.End], chain.Start) {
		if database, ok := w.schema.Databases[target.Value]; ok && database.HasFiles() {
			reference = w.addReference(target.Value, name, target.Key)
		}
	}

	return reference
}

// leadTarget returns the scope an event target, or a trigger or an effect, leads to: its one
// scope type, as the dumps declare it.
func leadTarget(target *schema.Field) scope {
	switch {
	case target == nil || len(target.OutputScopes) == 0:
		return scope{cause: causeUnknownKey}
	case len(target.OutputScopes) > 1:
		return scope{cause: causeSeveralTargets}
	}

	return scope{scopeType: target.OutputScopes[0], isDeclared: true}
}

// lookupSavedScope returns the scope saved under a key in the definition the walk is in, the one
// saved for the evaluation alone first. One the definition does not save is the scope counted for
// it there, and not known where no count tells.
func (w *walk) lookupSavedScope(key string) scope {
	for _, scopes := range []map[string]scope{w.temporaryScopes, w.savedScopes, w.saving, w.countedScopes} {
		if saved, ok := scopes[key]; ok {
			return saved
		}
	}

	return scope{cause: causeSavedElsewhere}
}

// countSavedScopes returns, by its key, each scope a definition is in under scope:<key> = { },
// with the one scope type every trigger and effect written in those blocks is supported in. A key
// whose blocks tell no one scope type is left out. It is what the walk knows of a scope the
// definition does not save, as scope:actor in an interaction.
func (w *walk) countSavedScopes(statement int32) map[string]scope {
	filtered := map[string][]string{}
	for position := statement + 1; position < w.tree.Statements[statement].Last; position++ {
		current := w.tree.Statements[position]
		if current.KeyClass != jomini.TokenChain || !current.IsBlock() {
			continue
		}

		chain := w.tree.TextAt(current.Key)
		isSaved := len(chain) > len(SavedStep) && strings.EqualFold(chain[:len(SavedStep)], SavedStep)
		if key := chain[min(len(SavedStep), len(chain)):]; isSaved && !strings.Contains(key, ".") {
			filtered[key] = w.schema.FilterScopes(filtered[key], w.tree, position)
		}
	}

	counted := map[string]scope{}
	for key, scopeTypes := range filtered {
		if len(scopeTypes) == 1 {
			counted[key] = scope{scopeType: scopeTypes[0]}
		}
	}

	return counted
}

// saveScope keeps the scope a statement saves under a key among the scopes saved before it. A key
// saved in two scope types, or in one that is not known, is saved as not known.
func saveScope(scopes map[string]scope, key string, saved scope) {
	saved.isDeclared = false
	if before, ok := scopes[key]; saved.scopeType == "" || ok && before.scopeType != saved.scopeType {
		saved = scope{cause: causeSavedUnknown}
	}

	scopes[key] = saved
}

// findWrongScope adds a finding for an effect, a trigger or an event target written in a scope it
// is not supported in.
func (w *walk) findWrongScope(span jomini.Span, listed *schema.Field, at scope) {
	if !fitsScope(listed, at) {
		w.find("wrong-scope", span, strings.TrimSuffix(listed.Key, ":"), strings.Join(listed.Scopes, ", "), at.scopeType)
	}
}

// fitsScope reports whether a key may be written in a scope. It may not only where the dumps say
// both the scope types the key is supported in and the scope.
func fitsScope(listed *schema.Field, at scope) bool {
	return listed == nil || !at.isDeclared || len(listed.Scopes) == 0 || slices.Contains(listed.Scopes, at.scopeType)
}
