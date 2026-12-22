package document

import (
	"cmp"
	"slices"
	"strings"

	"paradox-modding-tools/internal/schema"
)

// The keys of a hover card's facts, which the schema's HoverCardFacts lists in their order.
const (
	FactGivenTo   = "given-to"
	FactNeeded    = "needed"
	FactScopes    = "scopes"
	FactTakes     = "takes"
	FactReturns   = "returns"
	FactLeadsTo   = "leads-to"
	FactBlock     = "block"
	FactDate      = "date"
	FactNumber    = "number"
	FactWeight    = "weight"
	FactImage     = "image"
	FactMipLevels = "mip-levels"
	FactActsOn    = "acts-on"
)

// ListFieldFacts returns the facts of what the schema says of a key: the scopes the dumps say it
// is supported in, and whether its block must write it. A key with a plain value says what it
// takes. A key with a block says what its block holds, and an effect, a trigger or an event target
// of the dumps what it leads to.
func ListFieldFacts(gameSchema *schema.Schema, field *schema.Field, isBlock bool) []schema.Label {
	facts := AddFact(gameSchema, nil, FactScopes, field.Scopes...)
	if field.Required {
		facts = AddFact(gameSchema, facts, FactNeeded)
	}

	if !isBlock {
		return AddFact(gameSchema, facts, FactTakes, DescribeTaken(gameSchema, field))
	}

	if _, isListed := gameSchema.FindList(field); isListed {
		facts = AddFact(gameSchema, facts, FactLeadsTo, field.OutputScopes...)
	}

	return AddFact(gameSchema, facts, FactBlock, gameSchema.BlockLabels[field.Value])
}

// DescribeTaken returns what a key takes where it is written with a plain value, in words: what
// its value is, a script value's key beside a number among script, and each word of its own. A
// key that takes none of those takes a scope of the scope types it leads to. It is "" where no
// source says.
func DescribeTaken(gameSchema *schema.Schema, field *schema.Field) string {
	value := field.TakenValue()
	taken := []string{gameSchema.ValueLabels[value]}
	if named, ok := gameSchema.Databases[value]; ok && named.HasFiles() {
		taken = append(taken, named.SingularLabel)
	}

	if _, isListed := gameSchema.FindList(field); isListed && value == schema.ValueNumber {
		taken = append(taken, gameSchema.FindScriptValues().SingularLabel)
	}

	taken = slices.DeleteFunc(append(taken, field.Choices...), func(word string) bool { return word == "" })
	if len(taken) == 0 {
		taken = field.OutputScopes
	}

	return strings.Join(taken, ", ")
}

// AddFact returns the facts with the fact of a key in place of the one they have of that key, in
// the order the schema's HoverCardFacts lists them. The fact says the words given, which stand in
// the braces of its own sentence where that has some, and its own sentence where none is given. A
// fact with nothing to say is not added.
func AddFact(gameSchema *schema.Schema, facts []schema.Label, factKey string, words ...string) []schema.Label {
	findPosition := func(fact schema.Label) int {
		return slices.IndexFunc(gameSchema.HoverCardFacts, func(listed schema.Label) bool {
			return listed.Key == fact.Key
		})
	}

	position := findPosition(schema.Label{Key: factKey})
	if position < 0 {
		return facts
	}

	fact := gameSchema.HoverCardFacts[position]
	words = slices.DeleteFunc(slices.Clone(words), func(word string) bool { return word == "" })
	hasBraces := strings.Contains(fact.Sentence, "{")
	switch {
	case len(words) == 0 && hasBraces:
		return facts
	case hasBraces:
		fact.Sentence = JoinSentence(FillSentence(fact.Sentence, words...))
	case len(words) > 0:
		fact.Sentence = strings.Join(words, ", ")
	}

	if fact.Sentence == "" {
		return facts
	}

	facts = slices.DeleteFunc(slices.Clone(facts), func(other schema.Label) bool {
		return other.Key == factKey
	})
	facts = append(facts, fact)
	slices.SortFunc(facts, func(first, second schema.Label) int {
		return cmp.Compare(findPosition(first), findPosition(second))
	})

	return facts
}
