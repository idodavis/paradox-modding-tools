package document

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/schema"
)

// A block is what the walk knows inside one pair of braces.
type block struct {
	// field is the field the block is written for, whose own keys it may hold.
	field *schema.Field

	// shape is the block's shape, schema.ValueTriggers or one of the values beside it, and "" where
	// nothing tells. source is the source that says so, and "" where the block is only taken to
	// have the shape of the script around it.
	shape, source string

	// scope is the scope script acts on in the block, root the one script started in and previous
	// the one before the last change.
	scope, root, previous scope

	// inScript says script has started at this block or above it.
	inScript bool

	// hasUnknownKeys says the block may hold keys no source tells of: what is given to the
	// scripted definition a parameter names, in $EFFECT$ = { }, and what a list a mod makes takes
	// beside its script, as order_by in ordered_rival = { }.
	hasUnknownKeys bool
}

func (b block) holdsScript() bool {
	return b.shape == schema.ValueTriggers || b.shape == schema.ValueEffects || b.shape == schema.ValueNumber
}

// isDeclared reports whether the dumps, a doc file or PMT's facts say what the block holds. A
// check that reads a key as script finds nothing in a block counting told of, or none did.
func (b block) isDeclared() bool {
	return b.source != "" && b.source != schema.SourceVanilla
}

// findOwn returns the field of a key that the block's own field holds, and nil where it holds
// none. In a switch's block a key that is none of the block's own is a case.
func (b block) findOwn(key string) *schema.Field {
	if b.field == nil {
		return nil
	}

	return cmp.Or(b.field.Fields[key], b.field.Fields[schema.CaseKey])
}

// resolveShape returns the shape of the block of a statement, and the source that says so, by what
// the statement's key takes and the block it is written in: what the field says; else, among
// script, what the script around it holds, which no source says. Where a number is worked out no
// effect runs, and the block of a listed effect or trigger that takes script, as if and
// every_vassal, and of a switch's case, works the number out too. A key that takes a plain value
// and has fields of its own is written both ways, as trigger_event is, and its block holds those
// fields.
func (b block) resolveShape(field *schema.Field, isListed bool) (shape, source string) {
	value := ""
	if field != nil {
		value = field.Value
	}

	switch value {
	case schema.ValueTriggers, schema.ValueEffects:
		if b.shape == schema.ValueNumber && (value == schema.ValueEffects || isListed && field.Phrase == "") {
			return schema.ValueNumber, field.Source
		}

		return value, field.Source
	case schema.ValueModifiers, schema.ValueFields, schema.ValueNumber:
		return value, field.Source
	}

	if value != "" && len(field.Fields) > 0 {
		return schema.ValueFields, field.Source
	}

	if b.holdsScript() {
		return b.shape, ""
	}

	return "", ""
}

// The causes a key is not known by.
const (
	causeUnknownKey   = "unknown-key"
	causeUnknownBlock = "unknown-block"
)

// lookupKey returns the field of a statement's key, by what the block it is written in holds, and
// the block the statement's own braces open. The field is nil where no source says what the key
// takes.
//
// A block of a field's own keys holds those, and a key written as a chain that is none of them.
// Among script a key is one of the block's own field, else a chain, else a trigger or an effect
// the dumps list. In a block nothing tells of, a key is one of the block's own field or not known.
// A chain's block, and a block written alone in a list, hold what the block around them holds.
func (w *walk) lookupKey(statement int32, in block) (*schema.Field, block) {
	current := w.tree.Statements[statement]
	key := w.tree.TextAt(current.Key)
	field, isListed, own := (*schema.Field)(nil), false, in.findOwn(key)

	// Among script, a key of the block's own whose block holds script too is the event target of
	// its name where it is one: culture leads to the culture in culture = { }, whatever counting
	// or a doc file's example made of the key.
	isTarget := own != nil && in.holdsScript() && (own.Value == schema.ValueTriggers || own.Value == schema.ValueEffects)
	switch isOwn := in.shape == schema.ValueFields || in.shape == schema.ValueModifiers; {
	case current.Key.IsEmpty():
		return nil, in
	case current.KeyClass.IsNumberKey():
		field = in.findOwn(jomini.NumberKey)
		w.findWrongDateKey(current)
	case in.shape == schema.ValueModifiers && !current.IsBlock():
		field = cmp.Or(w.modifiers[key], own)
	case isOwn && (own != nil || current.KeyClass == jomini.TokenIdentifier):
		field = own
		w.findUnknownKey(current, field, in)
	case isOwn || (own == nil || isTarget) && w.isChain(current, key):
		inside, field := w.followChain(in, current.Key)
		if inside.scope.scopeType == schema.NumberScopeType || jomini.IsComparison(w.tree.TextAt(current.Operator)) {
			inside.shape = schema.ValueNumber
		}

		inside.hasUnknownKeys = current.KeyClass == jomini.TokenParameter

		return field, inside
	case !in.holdsScript():
		field = own
	default:
		field, isListed = w.lookupScript(statement, in)
	}

	return field, w.resolveBlock(current, field, isListed, in)
}

// resolveBlock returns the block the braces of a statement open, given the field of its key: what
// it holds, and the scope there. A block whose key says nothing of it holds what the script around
// it holds, but for that of a key no source knows: one compared works a number out, and one a
// definition makes, as a scripted effect's, holds the parameters it is given, unless the key runs
// through a list. Its scope is the one it is written in unless its key leads to another: a listed
// key to the scope the dumps declare, and a key of the block's own to the scope counted for it, but
// where its block works a number out, which no key changes the scope for. Where a list a mod makes
// leads is not known.
func (w *walk) resolveBlock(current jomini.Statement, field *schema.Field, isListed bool, in block) block {
	inside := in
	inside.field, inside.hasUnknownKeys = field, false
	inside.shape, inside.source = in.resolveShape(field, isListed)
	madeList := ""
	if field == nil {
		madeList = w.findMadeList(current, field, in)
	}

	// Such a key runs through a list, as every_princely_state does.
	isOfList := madeList != "" &&
		len(w.schema.Databases[schema.ScriptedLists].ListStarKeyMatches(madeList, w.tree.TextAt(current.Key))) > 0
	switch {
	case field == nil && jomini.IsComparison(w.tree.TextAt(current.Operator)):
		inside.shape = schema.ValueNumber
	case isOfList:
		inside.source, inside.hasUnknownKeys = in.source, true
	case madeList != "":
		inside.shape = schema.ValueFields
	case in.shape == schema.ValueNumber && inside.shape == schema.ValueNumber && !hasOwnKeys(field, isListed):
		// What works a number out goes on in the block, as an else does at any depth.
		inside.field = in.field
	}

	switch {
	case isListed && inside.holdsScript() && len(field.OutputScopes) > 0:
		inside.previous, inside.scope = in.scope, leadTarget(field)
	case !isListed && in.inScript && field != nil && field.Value != schema.ValueNumber && len(field.OutputScopes) == 1:
		inside.previous, inside.scope = in.scope, scope{scopeType: field.OutputScopes[0]}
	case isOfList:
		inside.previous, inside.scope = in.scope, scope{cause: causeUnknownKey}
	case field == nil || field.Source == schema.SourceVanilla:
		// The dumps say nothing of the scope inside a block they do not list, as a parameter's
		// block is.
		inside.scope.isDeclared = false
	}

	return inside
}

// hasOwnKeys reports whether a field's block holds keys of its own beside the script it holds. Of a
// key the dumps list those are the ones a source declares, as type in every_relation, and not its
// limit, which is script.
func hasOwnKeys(field *schema.Field, isListed bool) bool {
	isOwn := func(own *schema.Field) bool {
		return !isListed || own.Source != schema.SourceVanilla && own.Value != schema.ValueTriggers
	}

	return field != nil && slices.ContainsFunc(slices.Collect(maps.Values(field.Fields)), isOwn)
}

// isChain reports whether a key written among script is a chain that leads to a scope: one that is
// no plain word, as scope:actor and liege.primary_title are, or an event target with a block that
// is no effect and no trigger. A plain word given a plain value leads nowhere, and may be a key of
// its block's own as type is in any_country_with_special_status_of_type, so it is looked up among
// script and never judged by its scope.
func (w *walk) isChain(current jomini.Statement, key string) bool {
	if current.KeyClass != jomini.TokenIdentifier {
		return true
	}

	isListed := findListed(w.effects, key) != nil || findListed(w.triggers, key) != nil

	return current.IsBlock() && !isListed && w.eventTargets[strings.ToLower(key)] != nil
}

// lookupScript returns the field of a key written among script, and whether the dumps list it.
// Where a number is worked out, a key of a script value's block or of the block's own field comes
// first, the own one where the other does not say what the key takes, and no trigger is written: a
// key named as one is the block's own, as goods is in market_possible_goods_trade_surplus. Then a
// trigger or an effect, the one the block holds first. Then a key of the block's own field, which
// stands before a trigger written among effects and before one the scope does not support, as
// category does in every_trait_in_category, and last an event target, which a plain statement
// compares. A block of effects that a choice is weighed in, as random's, changes its weight by a
// script value's keys. One of what the block holds is judged by the scope it is written in and by
// what stands before it, unless the block's own field holds the key too. A key that every block of
// triggers or of effects may hold is the block's own where no other source says it is.
func (w *walk) lookupScript(statement int32, in block) (field *schema.Field, isListed bool) {
	// weightKey is the key that changes a weight, which a block holds where it has one.
	const weightKey = "modifier"

	current := w.tree.Statements[statement]
	key := w.tree.TextAt(current.Key)
	own := in.findOwn(key)
	if shared := w.sharedFields[in.shape][key]; shared != nil && (own == nil || own.Source == schema.SourceVanilla) {
		own = shared
	}

	if in.shape == schema.ValueNumber {
		number := w.scriptValues.Fields[key]
		if number != nil && number.Value != "" || own == nil {
			own = number
		}

		if own != nil {
			return own, false
		}
	}

	held, other := findListed(w.effects, key), findListed(w.triggers, key)
	switch in.shape {
	case schema.ValueTriggers:
		held, other = other, held
	case schema.ValueNumber:
		other = nil
	}

	isOwn := own != nil && (held == nil || !fitsScope(held, in.scope))
	switch {
	case isOwn:
		return own, false
	case held == nil && other == nil && in.shape == schema.ValueEffects && in.findOwn(weightKey) != nil:
		return cmp.Or(w.scriptValues.Fields[key], w.eventTargets[strings.ToLower(key)]), false
	case held == nil && other == nil:
		return w.eventTargets[strings.ToLower(key)], false
	}

	if held != nil {
		w.findElseWithoutIf(statement, key)
	}

	if held != nil && own == nil && in.isDeclared() {
		w.findWrongScope(current.Key, held, in.scope)
	}

	return cmp.Or(held, other), true
}

// categorizeKey returns what the key of a statement written in a block is, by the field the walk
// took for it. isCall says the key is a scripted effect or trigger that no field takes. A key the
// walk took no field for has none, and so has one that is neither a plain word nor a chain. A key
// written among script whose own block holds script is a keyword, as if, limit and every_vassal.
// Any other effect or trigger the dumps list is one, and the rest are fields.
func (w *walk) categorizeKey(statement int32, field *schema.Field, in block, isCall bool) Category {
	current := w.tree.Statements[statement]
	switch {
	case isCall:
		return CategoryScriptedDefinition
	case current.KeyClass == jomini.TokenChain:
		return w.categorizeChain(current.KeyClass, current.Key)
	case field == nil || current.KeyClass != jomini.TokenIdentifier:
		return 0
	case field == w.eventTargets[strings.ToLower(w.tree.TextAt(current.Key))]:
		return CategoryEventTarget
	case in.holdsScript() && (field.Value == schema.ValueTriggers || field.Value == schema.ValueEffects):
		return CategoryKeyword
	}

	list, _ := w.schema.FindList(field)
	switch {
	case list != nil && list.Key == schema.Effects:
		return CategoryEffect
	case list != nil && list.Key == schema.Triggers:
		return CategoryTrigger
	}

	return CategoryField
}

// findListed returns what the dumps list under a key written in any casing, as NOt, which the
// games' own files write for NOT, and nil where they list none.
func findListed(list map[string]*schema.Field, key string) *schema.Field {
	if listed := list[key]; listed != nil {
		return listed
	}

	return cmp.Or(list[strings.ToLower(key)], list[strings.ToUpper(key)])
}

// findKeyDatabase returns the key of the database a statement's key, or its value written alone,
// names a definition of, and the key that reference is given to. It returns "" where it names
// none. A value alone, and a plain key that is no field of its block's own, written in a block
// whose keys are the definitions of one database, names one of that database, as brave does in
// random_traits_list. Any other key names what findMadeList says.
func (w *walk) findKeyDatabase(current jomini.Statement, field *schema.Field, in block) (database, fieldKey string) {
	isName := current.KeyClass == jomini.TokenIdentifier && (field == nil || field.Made)
	if in.field != nil && in.field.Keys != "" && (isName || current.IsValueAlone() && w.namesDefinition(current, in.field.Keys)) {
		return in.field.Keys, in.field.Key
	}

	return w.findMadeList(current, field, in), ""
}

// findMadeList returns the key of the list a statement's key is one of where a definition makes
// the key, and "" where none does: a key the dumps do not list, written where a source says the
// block holds triggers, effects or modifiers, and every modifier, since a file of the game defines
// those the dumps list too. The key names the list's definition, as effects and my_effect: several
// databases' star keys may fit one key, so which database's definition makes it takes every
// definition to tell. Among triggers, a key no source knows that is compared or given a number is a
// script value's. Where a number is worked out it is looked for among the effects, in whose place a
// scripted modifier is named.
func (w *walk) findMadeList(current jomini.Statement, field *schema.Field, in block) string {
	if current.KeyClass != jomini.TokenIdentifier || in.source == "" {
		return ""
	}

	key := w.tree.TextAt(current.Key)
	list, listed := "", (*schema.Field)(nil)
	switch {
	case in.shape == schema.ValueTriggers:
		list, listed = schema.Triggers, findListed(w.triggers, key)
	case in.shape == schema.ValueEffects || in.shape == schema.ValueNumber:
		list, listed = schema.Effects, findListed(w.effects, key)
	case in.shape == schema.ValueModifiers && !current.IsBlock():
		list, listed = schema.Modifiers, w.modifiers[key]
	}

	if field != listed || listed != nil && !listed.Made && list != schema.Modifiers {
		return ""
	}

	isNumber := jomini.IsComparison(w.tree.TextAt(current.Operator)) || current.ValueClass == jomini.TokenNumber
	if field == nil && in.shape == schema.ValueTriggers && isNumber {
		return w.scriptValues.Key
	}

	return list
}

// findCause returns the id of why a record's field or scope is not known, the field's first, and
// "" where both are known or the statement stands outside script. at is the block the record's
// scope is of. A block that holds no key is a list, which nothing needs to tell of, and so is a
// block that definitions are written in, as colors is in a file of named colors.
func (w *walk) findCause(statement int32, record Record, at block) string {
	current := w.tree.Statements[statement]
	isUntold := current.IsBlock() && at.shape == "" && record.Field != nil && record.Field.Value == ""
	isUnknown := current.KeyClass == jomini.TokenIdentifier && record.Field == nil && record.Reference == nil
	switch {
	case isUnknown && !w.holdsDefinition(statement):
		return causeUnknownKey
	case isUntold && !w.holdsDefinition(statement) &&
		slices.ContainsFunc(slices.Collect(w.tree.Children(statement)), w.hasKey):
		return causeUnknownBlock
	case at.inScript && at.scope.scopeType == "":
		return at.scope.cause
	}

	return ""
}

func (w *walk) hasKey(statement int32) bool {
	return !w.tree.Statements[statement].Key.IsEmpty()
}

// holdsDefinition reports whether a definition is written in a statement's block, at any depth.
func (w *walk) holdsDefinition(statement int32) bool {
	for position := statement + 1; len(w.defined) > 0 && position < w.tree.Statements[statement].Last; position++ {
		if _, ok := w.defined[position]; ok {
			return true
		}
	}

	return false
}

// listKeys returns the keys written straight in a statement's block.
func (w *walk) listKeys(statement int32) []string {
	var keys []string
	for child := range w.tree.Children(statement) {
		if w.hasKey(child) {
			keys = append(keys, w.tree.Unquoted(w.tree.Statements[child].Key))
		}
	}

	return keys
}

// addReference adds the occurrence of a reference to a definition of a database, written at a
// span, and returns it. fieldKey is the key the reference is given to.
func (w *walk) addReference(database string, span jomini.Span, fieldKey string) *Occurrence {
	return w.addOccurrence(w.makeReference(database, span, fieldKey))
}

func (w *walk) makeReference(database string, span jomini.Span, fieldKey string) Occurrence {
	return Occurrence{
		Database: database, Key: w.text[span.Start:span.End], Role: RoleRefers,
		Site: w.makeSite(span), Holder: w.holder, Field: fieldKey, Own: w.isOwn, Optional: w.isOptional, Date: w.date,
	}
}

// findElseWithoutIf adds a finding for an else or an else_if that no if and no else_if stands
// right before in its block. What is written before the word, as trigger_ in trigger_else, stands
// before the if too.
func (w *walk) findElseWithoutIf(statement int32, key string) {
	const (
		ifKey     = "if"
		elseIfKey = "else_if"
		elseKey   = "else"
	)

	before, isElse := strings.CutSuffix(key, elseIfKey)
	if !isElse {
		before, isElse = strings.CutSuffix(key, elseKey)
	}

	if !isElse || cmp.Or(w.effects[before+ifKey], w.triggers[before+ifKey]) == nil {
		return
	}

	// The statement before this one is the last statement of the block before it, or the block
	// both are written in.
	current := w.tree.Statements[statement]
	previous := statement - 1
	for previous > current.Parent && w.tree.Statements[previous].Parent != current.Parent {
		previous = w.tree.Statements[previous].Parent
	}

	previousKey := w.tree.TextAt(w.tree.Statements[previous].Key)
	if previous > current.Parent && (previousKey == before+ifKey || previousKey == before+elseIfKey) {
		return
	}

	w.find("else-without-if", current.Key, key, before+ifKey, before+elseIfKey)
}

// findUnknownKey adds a finding for a plain key that the field of its block does not hold. It
// finds one only where a doc file or PMT's facts declare every key the field holds, so that no file
// of the game writes another. An example of the dumps shows some of the keys alone: that of
// change_variable writes operation where script writes add.
func (w *walk) findUnknownKey(current jomini.Statement, field *schema.Field, in block) {
	if field != nil || in.field == nil || len(in.field.Fields) == 0 {
		return
	}

	for _, own := range in.field.Fields {
		if own.Source == schema.SourceVanilla || own.Source == schema.SourceDumps {
			return
		}
	}

	w.find("unknown-key", current.Key, w.tree.TextAt(current.Key), in.field.Key)
}

// findMissingKeys adds a finding for each key a statement's block must write, as a doc file says,
// and does not. Its fix adds the key as the block's last statement.
func (w *walk) findMissingKeys(statement int32, field *schema.Field) {
	required, ok := w.required[field]
	if !ok {
		required = field.ListRequired()
		w.required[field] = required
	}

	for _, key := range required {
		if _, isWritten := w.tree.FindChild(statement, key); isWritten {
			continue
		}

		finding := w.find("missing-key", w.tree.Statements[statement].Key, field.Key, key)
		finding.Key = key
		request := jomini.EditRequest{Act: jomini.AddLast, Statement: statement, Lines: []string{key + " = "}}
		if edits, err := w.tree.Edit(request); err == nil && len(edits.Edits) == 1 {
			finding.Edit = &edits.Edits[0]
		}
	}
}
