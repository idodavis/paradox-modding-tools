package schema

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"paradox-modding-tools/internal/jomini"
)

func TestScopes_lookupScope(t *testing.T) {
	scopes := Scopes{Scope: "county", Root: "character", Previous: []string{"province", "title"}}

	tests := []struct {
		scopes    Scopes
		key       string
		want      string
		wantFound bool
	}{
		{scopes: scopes, key: EventTargetRoot, want: "character", wantFound: true},
		{scopes: scopes, key: EventTargetThis, want: "county", wantFound: true},
		{scopes: scopes, key: EventTargetPrevious, want: "province", wantFound: true},
		{scopes: Scopes{}, key: EventTargetPrevious, wantFound: true},
		{scopes: scopes, key: "father"},
	}

	for _, test := range tests {
		got, found := test.scopes.lookupScope(test.key)
		if got != test.want || found != test.wantFound {
			t.Errorf("%+v.lookupScope(%q) = %q, %v, want %q, %v", test.scopes, test.key, got, found, test.want,
				test.wantFound)
		}
	}
}

func TestSchema_ResolveChain(t *testing.T) {
	schema := makeChainSchema()
	targets := schema.Databases[DumpEventTargets].Definitions
	root, father, culture, cultureKey := targets["root"], targets["father"], targets["culture"], targets["culture:"]
	savedScope, wild, vassals := targets["scope:"], targets["wild_target"], targets["num_vassals"]

	tests := []struct {
		text   string
		base   int
		scopes Scopes
		want   []ChainStep
	}{
		{
			text: "root.father.culture", scopes: Scopes{Root: "character"},
			want: []ChainStep{
				{ChainStep: makeChainStep(0, 4), Definition: root, Scope: "character"},
				{ChainStep: makeChainStep(5, 11), Definition: father, Scope: "character"},
				{ChainStep: makeChainStep(12, 19), Definition: culture, Scope: "culture"},
			},
		},
		{
			text: "father.culture",
			want: []ChainStep{
				{ChainStep: makeChainStep(0, 6), Definition: father, Scope: "character", Cause: CauseChainScope},
				{ChainStep: makeChainStep(7, 14), Definition: culture, Scope: "culture"},
			},
		},
		{
			text: "root.father",
			want: []ChainStep{
				{ChainStep: makeChainStep(0, 4), Definition: root},
				{ChainStep: makeChainStep(5, 11), Definition: father, Cause: CauseChainScope},
			},
		},
		{
			text: "unknown.father", scopes: Scopes{Scope: "character"},
			want: []ChainStep{
				{ChainStep: makeChainStep(0, 7)},
				{ChainStep: makeChainStep(8, 14), Definition: father, Cause: CauseChainStep},
			},
		},
		{
			text: "culture.father", scopes: Scopes{Scope: "character"},
			want: []ChainStep{
				{ChainStep: makeChainStep(0, 7), Definition: culture, Scope: "culture"},
				{ChainStep: makeChainStep(8, 14), Definition: father},
			},
		},
		{
			text: "scope:x.father", scopes: Scopes{Saved: []SavedScope{{Key: "x", ScopeType: "character"}, {Key: "x"}}},
			want: []ChainStep{
				{ChainStep: makePrefixedStep(0, 5, 7), Definition: savedScope, Cause: CauseSavedScopeType},
				{ChainStep: makeChainStep(8, 14), Definition: father, Cause: CauseChainStep},
			},
		},
		{
			text: "scope:y.scope:z", scopes: Scopes{Saved: []SavedScope{{Key: "y", ScopeType: "character"}}},
			want: []ChainStep{
				{ChainStep: makePrefixedStep(0, 5, 7), Definition: savedScope, Scope: "character"},
				{ChainStep: makePrefixedStep(8, 13, 15), Definition: savedScope, Cause: CauseSavedScopeMissing},
			},
		},
		{
			text: "culture:norse.wild_target", scopes: Scopes{Scope: "province"},
			want: []ChainStep{
				{ChainStep: makePrefixedStep(0, 7, 13), Definition: cultureKey, Scope: "culture", Cause: CausePrefixScope},
				{ChainStep: makeChainStep(14, 25), Definition: wild, Cause: CauseScopeUnnamed},
			},
		},
		{
			text: "num_vassals", base: 10, scopes: Scopes{Scope: "character"},
			want: []ChainStep{{ChainStep: makeChainStep(10, 21), Definition: vassals, Cause: CauseNoScopeType}},
		},
	}

	for _, test := range tests {
		got := schema.ResolveChain(test.text, test.base, test.scopes)
		if diff := cmp.Diff(test.want, got); diff != "" {
			t.Errorf("ResolveChain(%q, %d, %+v) differs (-want +got):\n%s", test.text, test.base, test.scopes, diff)
		}
	}
}

func TestDefinition_ResolveTarget(t *testing.T) {
	father := &Definition{Key: "father", Scopes: []string{"character"}, Target: "character"}

	tests := []struct {
		definition *Definition
		scope      string
		want       string
		wantCause  UnknownCause
	}{
		{definition: father, scope: "character", want: "character"},
		{definition: father, scope: "", want: "character"},
		{definition: father, scope: "culture"},
		{definition: nil, scope: "character"},
		{definition: &Definition{Key: "any", Wild: true, Target: "character"}, wantCause: CauseScopeUnnamed},
		{definition: &Definition{Key: "num_vassals"}, scope: "character", wantCause: CauseNoScopeType},
	}

	for _, test := range tests {
		got, cause := test.definition.ResolveTarget(test.scope)
		if got != test.want || cause != test.wantCause {
			t.Errorf("%+v.ResolveTarget(%q) = %q, %q, want %q, %q",
				test.definition, test.scope, got, cause, test.want, test.wantCause)
		}
	}
}

func TestSchema_LookupPrefixDatabase(t *testing.T) {
	schema := makeChainSchema()

	tests := []struct {
		prefix    string
		want      string
		wantCause UnknownCause
	}{
		{prefix: "culture", want: "culture/cultures"},
		{prefix: "title", wantCause: CausePrefixDatabase},
		{prefix: "father"},
	}

	for _, test := range tests {
		got, cause := schema.LookupPrefixDatabase(test.prefix)
		if got != test.want || cause != test.wantCause {
			t.Errorf("LookupPrefixDatabase(%q) = %q, %q, want %q, %q", test.prefix, got, cause, test.want,
				test.wantCause)
		}
	}
}

func TestSchema_IsEventTarget(t *testing.T) {
	schema := makeChainSchema()

	tests := []struct {
		text string
		want bool
	}{
		{text: "father", want: true},
		{text: "root.father", want: true},
		{text: "culture:norse", want: true},
		{text: "wild_target:x", want: true},
		{text: "wild_target", want: false},
		{text: "brave", want: false},
		{text: "father:x", want: false},
	}

	for _, test := range tests {
		if got := schema.IsEventTarget(test.text); got != test.want {
			t.Errorf("IsEventTarget(%q) = %v, want %v", test.text, got, test.want)
		}
	}
}

func TestSchema_LookupPrefixed(t *testing.T) {
	schema := makeChainSchema()

	tests := []struct {
		prefix string
		want   string
	}{
		{prefix: "culture", want: "culture:"},
		{prefix: "father"},
	}

	for _, test := range tests {
		definition, ok := schema.LookupPrefixed(test.prefix)
		if got := describeFound(definition, ok); got != test.want {
			t.Errorf("LookupPrefixed(%q) = %q, want %q", test.prefix, got, test.want)
		}
	}
}

func TestSchema_IsScope(t *testing.T) {
	schema := makeChainSchema()

	tests := []struct {
		scopeType string
		want      bool
	}{
		{scopeType: "character", want: true},
		{scopeType: "value", want: false},
		{scopeType: "none", want: false},
		{scopeType: "province", want: false},
	}

	for _, test := range tests {
		if got := schema.IsScope(test.scopeType); got != test.want {
			t.Errorf("IsScope(%q) = %v, want %v", test.scopeType, got, test.want)
		}
	}
}

func TestIsNoScope(t *testing.T) {
	tests := []struct {
		scopeType string
		want      bool
	}{
		{scopeType: "none", want: true},
		{scopeType: "none/any", want: true},
		{scopeType: "all", want: true},
		{scopeType: "character", want: false},
	}

	for _, test := range tests {
		if got := IsNoScope(test.scopeType); got != test.want {
			t.Errorf("IsNoScope(%q) = %v, want %v", test.scopeType, got, test.want)
		}
	}
}

func makeChainStep(start, end int) jomini.ChainStep {
	return jomini.ChainStep{Span: jomini.Span{Start: start, End: end}}
}

// makePrefixedStep returns a step written with a colon, as scope:x, given where its prefix ends.
func makePrefixedStep(start, prefixEnd, end int) jomini.ChainStep {
	return jomini.ChainStep{
		Span:   jomini.Span{Start: start, End: end},
		Prefix: jomini.Span{Start: start, End: prefixEnd},
		Key:    jomini.Span{Start: prefixEnd + 1, End: end},
	}
}
