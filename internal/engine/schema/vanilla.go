package schema

import (
	"cmp"
	"errors"
	"iter"
	"maps"
	"slices"
	"strings"
	"sync"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/engine/loc"
	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/files"
)

const shapeAmbiguous lang.Shape = "ambiguous"

const dumpLiteral = "flag"

var (
	countedSource = facts.Source{Kind: facts.SourceCounted, Certainty: facts.CertaintyPossible}
	demotedSource = facts.Source{Kind: facts.SourceDemoted, Certainty: facts.CertaintyUnknown}

	countedValueTests = []lang.ValueKind{
		lang.ValueBool,
		lang.ValueNumber,
		lang.ValueDate,
		lang.ValueDataCall,
		lang.ValueScope,
		lang.ValueString,
	}

	literalValueKinds = []lang.ValueKind{
		lang.ValueBool,
		lang.ValueNumber,
		lang.ValueDate,
	}
)

type counter struct {
	builder     *builder
	records     []lang.Record
	holders     []holder
	colorSuffix string
	isGUI       bool
	begun       int // the statements of the files before this one, and one
	fields      map[*lang.Spec]*lang.Spec
	values      map[*lang.Spec]map[string]bool
	tallies     map[*lang.Spec]*fieldTally
	arguments   map[*lang.Symbol]*lang.Spec
	definitions map[string]*lang.Spec
	defined     map[string]map[string]bool
	owners      map[string][]string // the databases that define each name, once all is merged
	locKeys     map[string]bool
	unlisted    map[string]bool
	prefixed    map[string]map[string]bool
	prefixCount map[string]*int // how often each prefix is written
}

type holder struct {
	field    *lang.Spec
	isShaped bool
	block    int // a number of its own, or 0 where its keys are not counted
}

type fieldTally struct {
	colors    int
	blocks    int // the blocks that write it, and for a database its definitions
	lastBlock int // the last of them, since one may write a key twice
	shapes    map[lang.Shape]int
	steps     map[lang.Shape]int // those that only a formula, or only a weight, takes
	proof     shapeProof
}

type shapeProof struct {
	shapes []lang.Shape
	isSet  bool
}

func (b *builder) countVanilla(
	listing []game.File, parse func(path string) (*jomini.Tree, error),
) error {
	localizing := slices.DeleteFunc(slices.Clone(listing), func(file game.File) bool {
		return file.Format != game.FormatLocalization
	})
	listing = slices.DeleteFunc(slices.Clone(listing), func(file game.File) bool {
		return !file.Format.IsScript()
	})

	declaring := slices.DeleteFunc(slices.Clone(listing), func(file game.File) bool {
		return !b.Declares(file)
	})
	b.ResolveRelays(b.DeclareFiles(declaring, parse), nil)

	counters := make([]*counter, files.Workers)
	for worker := range counters {
		counters[worker] = &counter{
			builder:     b,
			begun:       1,
			fields:      make(map[*lang.Spec]*lang.Spec),
			values:      make(map[*lang.Spec]map[string]bool),
			tallies:     make(map[*lang.Spec]*fieldTally),
			arguments:   make(map[*lang.Symbol]*lang.Spec),
			definitions: make(map[string]*lang.Spec),
			defined:     make(map[string]map[string]bool),
			locKeys:     make(map[string]bool),
			unlisted:    make(map[string]bool),
			prefixed:    make(map[string]map[string]bool),
			prefixCount: make(map[string]*int),
		}
	}

	lang.EachParsed(localizing, func(filePath string) (*loc.File, error) {
		text, err := files.ReadText(filePath)
		if err != nil {
			return nil, err
		}

		return loc.Parse(text.Text, filePath), nil
	}, func(worker, _ int, file *loc.File) {
		for _, entry := range file.Entries {
			addText(counters[worker].locKeys, entry.Key)
			counters[worker].countUnlisted(entry.Segments, "")
		}
	})

	failures := lang.EachParsed(listing, parse, func(worker, idx int, tree *jomini.Tree) {
		c, file := counters[worker], listing[idx]
		c.isGUI = file.Format == game.FormatGUI
		if c.isGUI {
			c.colorSuffix = "color"
		} else {
			c.colorSuffix = ""
		}

		c.countFile(tree, file)
	})

	for _, other := range counters[1:] {
		counters[0].mergeFrom(other)
	}

	counters[0].finalizeCounts()

	winners := b.DeclareFiles(declaring, parse)
	b.TypeParameters(winners)
	b.ResolveRelays(winners, nil)

	if len(failures) == len(listing) && len(failures) > 0 {
		return errors.Join(failures...)
	}

	return nil
}

func (c *counter) countFile(tree *jomini.Tree, file game.File) {
	c.records, _ = c.builder.Walk(tree, file, c.records)
	c.holders = slices.Grow(c.holders[:0], len(c.records))[:len(c.records)]
	c.holders[0] = holder{}

	for pos := range c.records {
		stmt, rec := int32(pos), &c.records[pos]
		if stmt > 0 || rec.Definition != nil || c.isKeylessFrame(rec) {
			c.countStatement(tree, stmt, rec)
		}
	}

	c.begun += len(c.records)
	c.records = lang.ClearRecords(c.records)
}

func (c *counter) countStatement(tree *jomini.Tree, stmt int32, rec *lang.Record) {
	current := tree.Statements[stmt]
	var parent holder
	if stmt > 0 && !isAroundArgument(rec) {
		parent = c.holders[current.Parent]
	}

	c.countDefinition(rec)
	c.countPrefixes(tree, current)
	if val := tree.Unquoted(current.Value); c.isGUI && strings.Contains(val, "[") {
		c.countUnlisted(loc.Segments(val, 0), rec.DataContext)
	}

	if parent.isShaped {
		c.countShape(parent.field, tree, stmt, rec)
	}

	var next holder
	block := current.IsBlock()
	field := c.countField(parent, tree, stmt, rec)
	if valField := c.findValueField(parent, field, current, rec); valField != nil {
		addText(mirrorSet(c.values, valField), tree.Text(current.Value))
	}

	switch {
	case field != nil && (!block || !c.isColor(tree, stmt, tree.Text(current.Key))):
		next = holder{field: field, block: c.begun + int(stmt)}

	case holdsAround(rec):
		c.holders[stmt] = parent

		return

	case rec.Defines && rec.Category == lang.CategoryDefinition && rec.Definition.Mode == "":
		next = holder{field: mirror(c.definitions, rec.Database), block: c.begun + int(stmt)}
		mirror(c.tallies, next.field).blocks++

	case (rec.Defines && rec.Category == lang.CategoryDefinition) || c.isKeylessFrame(rec):
		next.field = mirror(c.definitions, rec.Database)

	case rec.Category.IsSymbol() && block && rec.Symbol != nil:
		next.field = mirror(c.arguments, rec.Symbol)
		block = false

	case rec.Category.IsConstruct() && block && rec.Field != nil:
		next.field = mirror(c.fields, rec.Field)
		block = false
	}

	next.isShaped = next.field != nil && block
	c.holders[stmt] = next
}

func holdsAround(rec *lang.Record) bool {
	return rec != nil && rec.Construct != nil && rec.Construct.Field != nil &&
		rec.Construct.Field.Shape == lang.ShapeAround
}

// isAroundArgument reports whether rec is an argument of a construct such as custom_description,
// whose block otherwise holds what the block around it does.
func isAroundArgument(rec *lang.Record) bool {
	return holdsAround(rec.Parent) && rec.Parent.Construct.Field.Child(rec.Label) != nil
}

func (c *counter) countDefinition(rec *lang.Record) {
	if !rec.Defines || (rec.Category != lang.CategoryDefinition && !rec.Definition.Alias) {
		return
	}

	addText(mirrorSet(c.defined, rec.Definition.Database), rec.Definition.Name)
}

// addText adds a copy of text to set. A text the set has is not written again: Go's map would then
// hold the new one, and with it the whole file it is cut from.
func addText(set map[string]bool, text string) {
	if !set[text] {
		set[strings.Clone(text)] = true
	}
}

func (c *counter) countPrefixes(tree *jomini.Tree, current jomini.Statement) {
	for _, span := range []jomini.Span{tree.UnquotedSpan(current.Key), tree.UnquotedSpan(current.Value)} {
		if !strings.Contains(tree.Text(span), ":") {
			continue
		}

		for _, step := range jomini.Steps(tree.Text(span), span.Start) {
			prefix := tree.Text(step.Prefix)
			if step.Prefix.IsEmpty() || !c.builder.isVotedPrefix(prefix) {
				continue
			}

			if c.prefixed[prefix] == nil {
				prefix = strings.Clone(prefix)
			}

			addText(mirrorSet(c.prefixed, prefix), tree.Text(step.Name))
			*mirror(c.prefixCount, prefix)++
		}
	}
}

func (b *builder) isVotedPrefix(prefix string) bool {
	database, exists := b.LookupPrefix(prefix)

	return exists && database == "" && b.LookupEventTarget(prefix, true).Target != dumpLiteral
}

func addCounts[K comparable](total, added map[K]int) map[K]int {
	if len(added) > 0 && total == nil {
		total = make(map[K]int, len(added))
	}

	for key, count := range added {
		total[key] += count
	}

	return total
}

func (c *counter) countUnlisted(segments []loc.Segment, dataContext string) {
	for _, seg := range segments {
		if seg.DataCall == nil {
			continue
		}

		if step, before, ok := c.builder.FindUnlisted(*seg.DataCall, dataContext); ok {
			c.unlisted[before+"."+seg.DataCall.Steps[step].Text] = true
		}
	}
}

func (c *counter) countShape(field *lang.Spec, tree *jomini.Tree, stmt int32, rec *lang.Record) {
	if tree.Statements[stmt].Key.IsEmpty() {
		return
	}

	key := c.builder.FindCallee(tree, stmt)
	if rec.Category == lang.CategoryScripted {
		if called := c.resolveProof(key); called.isSet {
			if len(called.shapes) > 0 {
				mirror(c.tallies, field).proof.narrow(called.shapes)
			}

			return
		}
	}

	if shape := c.resolveKeyShape(key, rec); shape != "" {
		counts := mirror(c.tallies, field)
		counts.shapes = addCounts(counts.shapes, map[lang.Shape]int{shape: 1})
		if shape == lang.ShapeFormula {
			if step := c.builder.LookupStep(key); step != nil && len(step.Shapes) == 1 {
				counts.steps = addCounts(counts.steps, map[lang.Shape]int{step.Shapes[0]: 1})
			}
		}
	}
}

func (c *counter) resolveProof(key string) shapeProof {
	var called shapeProof
	for _, dbName := range c.builder.CallableDatabases {
		if c.builder.LookupScripted(nil, dbName, key) != nil && c.builder.Databases[dbName] != nil {
			called.narrow(provesShapes(c.builder.Databases[dbName]))
		}
	}

	return called
}

func provesShapes(db *lang.Database) []lang.Shape {
	var shapes []lang.Shape
	for _, caller := range db.Callers {
		switch caller {
		case lang.CallEffect:
			shapes = append(shapes, lang.ShapeEffects)
		case lang.CallTrigger:
			shapes = append(shapes, lang.ShapeTriggers)
		case lang.CallValue:
			shapes = append(shapes, lang.ShapeFormula)
		}
	}

	return shapes
}

func (p *shapeProof) narrow(shapes []lang.Shape) {
	if !p.isSet {
		p.shapes, p.isSet = slices.Clone(shapes), true

		return
	}

	p.shapes = slices.DeleteFunc(p.shapes, func(shape lang.Shape) bool {
		return !slices.Contains(shapes, shape)
	})
}

func (c *counter) resolveKeyShape(key string, rec *lang.Record) lang.Shape {
	if shape, ok := c.resolveConstructShape(strings.ToLower(key)); ok {
		return shape
	}

	switch {
	case rec.Category.IsConstruct() || rec.Category == lang.CategoryParameter:
		return ""
	case rec.Category.IsSymbol() && rec.Symbol != nil:
		return c.resolveSymbolShape(key, rec.Symbol)
	case !c.isUnexplainedKey(key, rec):
		return ""
	case !c.builder.DeclaresModifier(key):
		return lang.ShapeFields
	case c.builder.FindSymbol(key) != nil:
		return shapeAmbiguous
	default:
		return lang.ShapeModifiers
	}
}

func (c *counter) resolveConstructShape(key string) (lang.Shape, bool) {
	isKey := func(sym *lang.Symbol) bool { return strings.EqualFold(sym.Key, key) }
	symbols, pos := c.builder.Constructs, slices.IndexFunc(c.builder.Constructs, isKey)
	if pos < 0 {
		symbols, pos = c.builder.FormulaSteps, slices.IndexFunc(c.builder.FormulaSteps, isKey)
	}

	if pos < 0 || symbols[pos].Plain {
		return "", pos >= 0
	}

	shapes := slices.DeleteFunc(slices.Clone(symbols[pos].Shapes), lang.Shape.IsFormula)
	switch {
	case len(shapes) == 1:
		return shapes[0], true

	case len(shapes) == 0 && len(symbols[pos].Shapes) > 0:
		return lang.ShapeFormula, true

	case len(shapes) == 0:
		if found := c.builder.FindSymbol(key); found != nil {
			return c.resolveSymbolShape(key, found), true
		}
	}

	return "", true
}

func (c *counter) resolveSymbolShape(key string, sym *lang.Symbol) lang.Shape {
	if _, _, isIterator := c.builder.MatchIterator(key); isIterator {
		return ""
	}

	effects := c.builder.Databases[lang.EffectsDatabase].Symbols
	triggers := c.builder.Databases[lang.TriggersDatabase].Symbols
	switch {
	case sym.Database == lang.EventTargetsDatabase || (effects[sym.Key] != nil && triggers[sym.Key] != nil):
		return ""
	case c.builder.DeclaresModifier(key) || (effects[key] == nil && triggers[key] == nil):
		return shapeAmbiguous
	case sym.Database == lang.TriggersDatabase:
		return lang.ShapeTriggers
	default:
		return lang.ShapeEffects
	}
}

func (c *counter) isUnexplainedKey(key string, rec *lang.Record) bool {
	switch rec.Category {
	case lang.CategoryNone, lang.CategoryField, lang.CategoryArgument, lang.CategoryModifier,
		lang.CategoryReference:
		return true

	case lang.CategoryScripted:
		_, _, isIterator := c.builder.MatchIterator(key)

		return rec.Field == nil && (!isIterator || c.builder.Lists == "")
	}

	return false
}

func (c *counter) countField(
	parent holder, tree *jomini.Tree, stmt int32, rec *lang.Record,
) *lang.Spec {
	current := tree.Statements[stmt]
	key := tree.Unquoted(current.Key)
	if parent.field == nil || current.Key.IsEmpty() || isOwnDefinition(rec) || !c.isUnexplainedKey(key, rec) {
		return nil
	}

	rawKey := key
	if current.KeyClass.IsNumberKey() {
		key = jomini.NumberKey
	}

	field := parent.field.BuildChild(key, countedSource)
	field.SeenCount++
	if counts := mirror(c.tallies, field); parent.block > 0 && counts.lastBlock != parent.block {
		counts.blocks, counts.lastBlock = counts.blocks+1, parent.block
	}

	if current.IsBlock() {
		field.BlockCount++
		if c.isColor(tree, stmt, rawKey) {
			mirror(c.tallies, field).colors++
		}
	}

	return field
}

func isOwnDefinition(rec *lang.Record) bool {
	return rec.Defines && !rec.Definition.Alias
}

func (c *counter) isColor(tree *jomini.Tree, stmt int32, key string) bool {
	_, ok := jomini.ToColor(tree, stmt)

	return ok && (!tree.Statements[stmt].Tag.IsEmpty() ||
		(c.colorSuffix != "" && strings.HasSuffix(key, c.colorSuffix)))
}

func (c *counter) findValueField(
	parent holder, field *lang.Spec, current jomini.Statement, rec *lang.Record,
) *lang.Spec {
	switch {
	case current.IsBlock() || current.Value.IsEmpty() || isOwnDefinition(rec):
		return nil
	case field != nil:
		return field
	case rec.Category.IsSymbol() && rec.Symbol != nil:
		return mirror(c.arguments, rec.Symbol)
	case current.IsListed():
		return parent.field
	default:
		return nil
	}
}

func mirror[K comparable, V any](values map[K]*V, key K) *V {
	if values[key] == nil {
		values[key] = new(V)
	}

	return values[key]
}

func mirrorSet[K comparable](sets map[K]map[string]bool, key K) map[string]bool {
	if sets[key] == nil {
		sets[key] = make(map[string]bool)
	}

	return sets[key]
}

func (c *counter) lookupTally(field *lang.Spec) fieldTally {
	if counts := c.tallies[field]; counts != nil {
		return *counts
	}

	return fieldTally{}
}

func (c *counter) isKeylessFrame(rec *lang.Record) bool {
	db := c.builder.Databases[rec.Database]

	return db != nil && rec.Field == db.Field && rec.Definition == nil
}

func (c *counter) mergeFrom(other *counter) {
	for field, counted := range other.fields {
		c.mergeCountedField(mirror(c.fields, field), counted, other)
	}

	for sym, counted := range other.arguments {
		c.mergeCountedField(mirror(c.arguments, sym), counted, other)
	}

	for dbName, counted := range other.definitions {
		c.mergeCountedField(mirror(c.definitions, dbName), counted, other)
	}

	for dbName, labels := range other.defined {
		maps.Copy(mirrorSet(c.defined, dbName), labels)
	}

	maps.Copy(c.locKeys, other.locKeys)
	maps.Copy(c.unlisted, other.unlisted)
	for prefix, labels := range other.prefixed {
		maps.Copy(mirrorSet(c.prefixed, prefix), labels)
		*mirror(c.prefixCount, prefix) += *other.prefixCount[prefix]
	}
}

func (c *counter) mergeCountedField(dst, counted *lang.Spec, other *counter) {
	dst.SeenCount += counted.SeenCount
	dst.BlockCount += counted.BlockCount
	if vals := other.values[counted]; len(vals) > 0 {
		maps.Copy(mirrorSet(c.values, dst), vals)
	}

	mirror(c.tallies, dst).add(mirror(other.tallies, counted))
	for key, child := range counted.Fields {
		c.mergeCountedField(dst.BuildChild(key, countedSource), child, other)
	}
}

func (t *fieldTally) add(counted *fieldTally) {
	t.colors += counted.colors
	t.blocks += counted.blocks
	t.shapes = addCounts(t.shapes, counted.shapes)
	t.steps = addCounts(t.steps, counted.steps)
	if counted.proof.isSet {
		t.proof.narrow(counted.proof.shapes)
	}
}

func (c *counter) finalizeCounts() {
	for field, counted := range c.fields {
		c.mergeCountedField(field, counted, c)
	}

	for sym, counted := range c.arguments {
		c.mergeCountedField(ensureSymbolField(sym, countedSource), counted, c)
	}

	for _, dbName := range slices.Sorted(maps.Keys(c.defined)) {
		c.ensureDatabase(dbName)
	}

	for dbName, counted := range c.definitions {
		c.ensureDatabase(dbName)
		c.mergeCountedField(c.builder.Databases[dbName].Field, counted, c)
	}

	c.owners = make(map[string][]string)
	for dbName, names := range c.defined {
		for name := range names {
			c.owners[name] = append(c.owners[name], dbName)
		}
	}

	// It writes nothing but the databases' text key patterns, which nothing below reads.
	var patterns sync.WaitGroup
	patterns.Go(c.discoverKeyPatterns)
	defer patterns.Wait()

	c.resolveStarKeys()
	c.builder.walkFields(c.resolveCountedField)
	for field, vals := range c.values {
		if field.Database != "" {
			continue // one odd value must not hide every missing definition
		}

		field.OpenRef = field.OpenRef || !c.matchesAll(field, vals)
	}

	for _, prefix := range slices.Sorted(maps.Keys(c.prefixed)) {
		c.resolvePrefix(prefix, c.prefixed[prefix])
	}

	for _, db := range c.builder.Databases {
		c.demoteRequired(db.Field, c.lookupTally(db.Field).blocks, facts.Ordered[facts.Type](db.Facts.Fields))
	}

	c.builder.UnlistedCalls = c.unlisted
}

func (c *counter) ensureDatabase(name string) {
	if c.builder.Databases[name] != nil {
		return
	}

	c.builder.Databases[name] = &lang.Database{
		Name:       name,
		Field:      &lang.Spec{Source: countedSource},
		WinnerRule: lang.WinnerRule{Keep: cmp.Or(lang.Policy(c.builder.loadOrder.Keep), lang.PolicyLast)},
	}
}

func (c *counter) resolveStarKeys() {
	type starGroupKey struct{ dump, starKey, database string }
	members := make(map[starGroupKey][]*lang.Symbol)
	for _, dump := range lang.SymbolDatabases {
		owner := c.builder.Databases[dump]
		for _, symKey := range owner.Keys {
			for starKey, label := range splitStarKey(symKey) {
				for _, dbName := range c.owners[label] {
					gk := starGroupKey{dump: dump, starKey: starKey, database: dbName}
					members[gk] = append(members[gk], owner.Symbols[symKey])
				}
			}
		}
	}

	for gk, syms := range members {
		definitions := c.lookupTally(c.builder.Databases[gk.database].Field).blocks
		if len(syms) < 2 || len(syms) != definitions {
			continue
		}

		starSym := *syms[0]
		starSym.Key = gk.starKey
		starSym.StarDatabases = []string{gk.database}
		starSym.StarKeys = nil
		owner := c.builder.Databases[gk.dump]
		owner.StarKeys = append(owner.StarKeys, &starSym)
		for _, sym := range syms {
			sym.StarKeys = append(sym.StarKeys, &starSym)
		}
	}

	order := func(a, b *lang.Symbol) int {
		return cmp.Or(strings.Compare(a.Key, b.Key), strings.Compare(a.StarDatabases[0], b.StarDatabases[0]))
	}

	for _, dump := range lang.SymbolDatabases {
		owner := c.builder.Databases[dump]
		slices.SortFunc(owner.StarKeys, order)
		for _, sym := range owner.Symbols {
			slices.SortFunc(sym.StarKeys, order)
		}
	}
}

func splitStarKey(symKey string) iter.Seq2[string, string] {
	return func(yield func(string, string) bool) {
		parts := strings.Split(symKey, "_")
		for first := range parts {
			for last := first + 1; last <= len(parts); last++ {
				star := slices.Concat(parts[:first], []string{"*"}, parts[last:])
				if len(star) > 1 && !yield(strings.Join(star, "_"), strings.Join(parts[first:last], "_")) {
					return
				}
			}
		}
	}
}

func (b *builder) walkFields(visit func(field *lang.Spec, isArgument bool)) {
	each := func(root *lang.Spec, isArgument bool) {
		if root == nil {
			return
		}

		visit(root, isArgument)
		lang.WalkSpec(root, func(_ string, child *lang.Spec) { visit(child, isArgument) })
	}

	for _, db := range b.Databases {
		each(db.Field, false)
	}

	visited := make(map[*lang.Spec]bool)
	for _, dump := range lang.SymbolDatabases {
		for _, sym := range b.Databases[dump].Symbols {
			if sym.Field != nil && !visited[sym.Field] {
				visited[sym.Field] = true
				each(sym.Field, true)
			}
		}
	}
}

func (c *counter) resolveCountedField(field *lang.Spec, isArgument bool) {
	counts := c.lookupTally(field)
	vals := c.values[field]
	isDoc := field.Source.Kind == facts.SourceDocs
	isCountedShape := field.Shape == "" || isDoc
	if shape := resolveCountedShape(counts); shape != "" && field.Shape == "" {
		field.Shape = shape
		if field.Source.Kind == 0 {
			field.Source = countedSource
		}
	}

	// The game's files say whether a block is a formula or a weight. Where they do not, it is both.
	if isCountedShape && field.Shape.IsFormula() {
		field.MoreShapes = []lang.Shape{lang.ShapeFormula, lang.ShapeWeight}
		written := slices.Collect(maps.Keys(counts.steps))
		if len(written) == 1 && field.Source.CanAccuse() {
			field.Shape, field.MoreShapes = written[0], nil
		}
	}

	if isDoc && field.ValueKind == lang.ValueEnum {
		field.OpenRef = len(vals) == 0
		if !c.matchesAll(field, vals) {
			field.ValueKind, field.Enum = "", nil
		}
	}

	if !isArgument || (field.KeysDatabase != "" && field.Shape != "") {
		c.resolveKeysDatabase(field)
	}

	labels := c.listLabels(vals)
	isDocRef := isDoc && field.ValueKind == lang.ValueReference &&
		field.Database != lang.FilesDatabase && !hasAllValues(labels, c.defined[field.Database])
	isOpen := (field.ValueKind == lang.ValueReference && field.Database == "") ||
		field.ValueKind == lang.ValueBlock || field.ValueKind == lang.ValueString || isDocRef

	if field.ValueKind == lang.ValueScope && field.Database != "" &&
		field.Source.Kind != facts.SourceFacts && !hasAllValues(labels, c.defined[field.Database]) {
		field.Database = ""
		if isDoc {
			field.Source = demotedSource
		}
	}

	takesValue := (field.BlockCount == 0 || field.Shape.IsFormula()) && c.takesScriptValues(vals)
	if field.HasValue() && field.ValueKind == lang.ValueNumber && takesValue {
		field.TakesScriptValues = true
	}

	if field.HasValue() && !isOpen {
		return
	}

	c.inferFieldValue(field, counts, vals, labels, takesValue)
}

func (c *counter) inferFieldValue(
	field *lang.Spec, counts fieldTally, vals, labels map[string]bool, takesValue bool,
) {
	refDB, isNested, ok := c.resolveReferenceDatabase(labels)
	namesNumbers := ok && slices.ContainsFunc(slices.Collect(maps.Keys(labels)), func(label string) bool {
		return jomini.Classify(label) != jomini.ClassNumber
	})
	hasLiteral := ok && slices.ContainsFunc(slices.Collect(maps.Keys(vals)), func(val string) bool {
		isName := namesNumbers && jomini.Classify(val) == jomini.ClassNumber && c.defined[refDB][val]

		return c.isLiteralValue(val) && !isName
	})

	// A key another source declares keeps that source, and its counted value accuses nothing.
	infer := func(kind lang.ValueKind) {
		field.ValueKind = kind
		field.OpenRef = field.OpenRef || field.Source.Outranks(countedSource)
		field.Source.SetSource(countedSource)
	}

	isConcept := refDB == c.builder.Concepts
	isGUI := strings.HasPrefix(refDB, "gui_")
	if ok && !hasLiteral && !isGUI && (!field.HasValue() || field.ValueKind == lang.ValueReference || !isConcept) {
		infer(lang.ValueReference)
		field.Database = refDB
		field.Nested = isNested

		return
	}

	if field.HasValue() && field.Source.Outranks(countedSource) {
		return
	}

	if takesValue {
		infer(lang.ValueNumber)
		field.TakesScriptValues = true

		return
	}

	switch {
	case field.SeenCount == 0:

	case field.BlockCount == field.SeenCount && counts.colors == field.SeenCount:
		infer(lang.ValueColor)

	case field.BlockCount == field.SeenCount:
		infer(lang.ValueBlock)

	case field.BlockCount == 0 && len(vals) > 0:
		for _, kind := range countedValueTests {
			if c.matchesAll(&lang.Spec{ValueKind: kind}, vals) {
				infer(kind)

				return
			}
		}
	}
}

func (c *counter) matchesAll(field *lang.Spec, vals map[string]bool) bool {
	for val := range vals {
		if !c.builder.MatchValue(field, val) {
			return false
		}
	}

	return true
}

func resolveCountedShape(counts fieldTally) lang.Shape {
	_, hasFormula := counts.shapes[lang.ShapeFormula]
	var shapes []lang.Shape
	switch {
	case counts.proof.isSet:
		shapes = slices.Clone(counts.proof.shapes)
		if hasFormula {
			shapes = slices.DeleteFunc(shapes, func(s lang.Shape) bool { return s != lang.ShapeFormula })
		} else if len(shapes) > 1 {
			shapes = slices.DeleteFunc(shapes, func(s lang.Shape) bool { return s == lang.ShapeFormula })
		}

	case len(counts.shapes) > 0:
		shapes = slices.Sorted(maps.Keys(counts.shapes))
		if hasFormula {
			shapes = slices.DeleteFunc(shapes, func(s lang.Shape) bool {
				return s == lang.ShapeTriggers || s == lang.ShapeEffects
			})
		}

		if slices.Contains(shapes, shapeAmbiguous) {
			return lang.ShapeUnknown
		}

	default:
		return ""
	}

	if len(shapes) != 1 {
		return lang.ShapeUnknown
	}

	return shapes[0]
}

func (c *counter) resolveKeysDatabase(field *lang.Spec) {
	if field.Shape.TakesDatabase(lang.EffectsDatabase, false) ||
		field.Shape.TakesDatabase(lang.TriggersDatabase, false) {
		return
	}

	isStated := field.KeysDatabase != "" && !field.KeysInferred
	keys := make(map[string]bool)
	for key, child := range field.Fields {
		if key == lang.AnyKey || key == jomini.NumberKey {
			continue
		}

		isDefined := c.defined[field.KeysDatabase][key]
		child.Plain = isStated && !isDefined
		if child.Source.Kind == facts.SourceCounted && (!isStated || isDefined) {
			keys[key] = true
		}
	}

	dbName, isNested, ok := field.KeysDatabase, false, len(keys) > 0
	if !isStated {
		dbName, isNested, ok = c.resolveReferenceDatabase(c.listLabels(keys))
	}

	if !ok || isNested || dbName == c.builder.Concepts || dbName == lang.LocalizationDatabase ||
		strings.HasPrefix(dbName, "gui_") {
		return
	}

	merged := field.BuildChild(lang.AnyKey, countedSource)
	for key := range keys {
		c.mergeCountedField(merged, field.Fields[key], c)
		delete(field.Fields, key)
	}

	if !isStated {
		field.KeysDatabase = dbName
		field.KeysInferred = true
	}
}

func (c *counter) resolveReferenceDatabase(labels map[string]bool) (string, bool, bool) {
	if len(labels) == 0 {
		return "", false, false
	}

	// A database that defines them all is one that defines any of them.
	var matched []string
	for label := range labels {
		matched = slices.Clone(c.owners[label])
		break
	}

	matched = slices.DeleteFunc(matched, func(dbName string) bool {
		return !hasAllValues(labels, c.defined[dbName])
	})

	databases := slices.DeleteFunc(slices.Clone(matched), func(dbName string) bool {
		return dbName == c.builder.Concepts || c.isDuplicate(dbName, matched)
	})
	if len(databases) == 0 {
		databases = c.listDatabasesWith(labels, func(db *lang.Database) []string { return db.AliasedBy })
	}

	isNested := false
	if len(databases) == 0 {
		databases = c.listDatabasesWith(labels, func(db *lang.Database) []string { return db.Nested })
		isNested = len(databases) > 0
	}

	if len(databases) == 0 && slices.Contains(matched, c.builder.Concepts) {
		databases = append(databases, c.builder.Concepts)
	}

	if len(databases) == 0 && hasAllValues(labels, c.locKeys) {
		databases = append(databases, lang.LocalizationDatabase)
	}

	if len(databases) != 1 {
		return "", false, false
	}

	return databases[0], isNested, true
}

// listDatabasesWith returns the databases that define every label together with their members.
func (c *counter) listDatabasesWith(
	labels map[string]bool, listMembers func(db *lang.Database) []string,
) []string {
	var databases []string
	for dbName, db := range c.builder.Databases {
		members := listMembers(db)
		if len(members) == 0 {
			continue
		}

		sets := []map[string]bool{c.defined[dbName]}
		for _, member := range members {
			sets = append(sets, c.defined[member])
		}

		if hasAllValues(labels, sets...) {
			databases = append(databases, dbName)
		}
	}

	return databases
}

func (c *counter) listLabels(values map[string]bool) map[string]bool {
	labels := make(map[string]bool)
	for value := range values {
		label := strings.Trim(value, `"`)
		if jomini.Classify(label) != jomini.ClassParameter && !c.builder.IsEventTarget(label) &&
			!slices.Contains(c.builder.EmptyValues, label) {
			labels[label] = true
		}
	}

	return labels
}

func hasAllValues(values map[string]bool, sets ...map[string]bool) bool {
	for value := range values {
		if !slices.ContainsFunc(sets, func(set map[string]bool) bool { return set[value] }) {
			return false
		}
	}

	return true
}

// isDuplicate reports whether the keys of a database only repeat those of another match.
func (c *counter) isDuplicate(dbName string, others []string) bool {
	db := c.builder.Databases[dbName]
	if db == nil {
		return false
	}

	if db.Name == lang.CoatDatabase && len(others) > 1 {
		return true
	}

	for _, target := range db.Facts.Key.Databases {
		if slices.Contains(others, target) {
			return true
		}
	}

	return false
}

func (c *counter) takesScriptValues(values map[string]bool) bool {
	names := c.defined[c.builder.Values]
	hasValue := false
	for value := range values {
		text := strings.Trim(value, `"`)
		class := jomini.Classify(text)
		isSym := c.builder.FindSymbol(text) != nil
		_, _, isCall := c.builder.FindKeyCall(text, 0)
		switch {
		case names[text]:
			hasValue = true
		case class == jomini.ClassNumber || class == jomini.ClassParameter ||
			c.builder.IsEventTarget(text) || isSym || isCall:
		default:
			return false
		}
	}

	return hasValue
}

func (c *counter) isLiteralValue(value string) bool {
	return slices.ContainsFunc(literalValueKinds, func(kind lang.ValueKind) bool {
		return c.builder.MatchValue(&lang.Spec{ValueKind: kind}, value)
	})
}

func (c *counter) resolvePrefix(prefix string, labels map[string]bool) {
	names, dbName := c.listLabels(labels), c.builder.findScopeDatabase(prefix)
	ok := dbName != "" && hasAllValues(names, c.defined[dbName])
	isNested := false
	if !ok {
		dbName, isNested, ok = c.resolveReferenceDatabase(names)
	}

	target := c.builder.LookupEventTarget(prefix, true)
	if target == nil {
		return
	}

	argField := ensureSymbolField(target, countedSource)
	if target.Key == prefix+":" {
		argField.SeenCount += *c.prefixCount[prefix]
	}

	if ok && !argField.HasValue() {
		argField.ValueKind = lang.ValueReference
		argField.Database = dbName
		argField.Nested = isNested
		argField.Source = countedSource
	}
}

func (b *builder) findScopeDatabase(prefix string) string {
	target := b.LookupEventTarget(prefix, true)
	if target == nil || len(target.Scopes) > 0 || !b.IsScope(target.Target) {
		return ""
	}

	getters := b.DataTypes[lang.AnyScopeType].Functions
	for _, name := range slices.Sorted(maps.Keys(getters)) {
		dbName, ok := b.ResolveTypeDatabase(getters[name].Returns)
		if ok && lang.ToPhrase(lang.DropGetter(name)) == lang.ToPhrase(target.Target) {
			return dbName
		}
	}

	dbName, _ := b.ResolveTypeDatabase(target.Target)

	return dbName
}

// demoteRequired keeps a key of field required where stated says so, or where all of the field's
// blocks write it, five at least.
func (c *counter) demoteRequired(field *lang.Spec, blocks int, stated facts.Ordered[facts.Type]) {
	for key, child := range field.Fields {
		row, _ := stated.Lookup(key)
		isWritten := blocks >= 5 && c.lookupTally(child).blocks >= blocks
		if child.Required == lang.RequirementAlways && !row.Required && !isWritten {
			child.Required = lang.RequirementOptional
		}

		c.demoteRequired(child, child.BlockCount, nil)
	}
}

func (c *counter) discoverKeyPatterns() {
	databases := make(map[string][]string)
	for dbName, keys := range c.defined {
		db := c.builder.Databases[dbName]
		hasPatterns := db != nil && (len(db.Facts.TitleKey) > 0 || len(db.Facts.DescriptionKey) > 0)
		if hasPatterns || len(keys) < 5 {
			continue
		}

		for key := range keys {
			databases[key] = append(databases[key], dbName)
		}
	}

	for dbName, counts := range countKeyPatterns(c.locKeys, databases) {
		need := (len(c.defined[dbName])*9 + 9) / 10
		titles, descs := listKeyPatterns(counts, need)
		if len(titles) > 0 {
			titles = append(titles, c.builder.DefaultTitles...)
		}

		if len(descs) > 0 {
			descs = append(descs, c.builder.DefaultDescriptions...)
		}

		if db := c.builder.Databases[dbName]; db != nil {
			db.Facts.TitleKey = titles
			db.Facts.DescriptionKey = descs
		}
	}
}

// countKeyPatterns returns, for each database, how many localization keys each key pattern makes
// from its definition keys. The databases come by definition key.
func countKeyPatterns(
	locKeys map[string]bool, databases map[string][]string,
) map[string]map[string]int {
	counts := make(map[string]map[string]int)
	add := func(defKey, before, after string) {
		for _, dbName := range databases[defKey] {
			if counts[dbName] == nil {
				counts[dbName] = make(map[string]int)
			}

			counts[dbName][before+"*"+after]++
		}
	}

	for locKey := range locKeys {
		add(locKey, "", "")
		for cut := 1; cut < len(locKey); cut++ {
			add(locKey[:cut], "", locKey[cut:])
			if !strings.HasPrefix(locKey, locKey[cut:]) {
				add(locKey[cut:], locKey[:cut], "")
			}
		}
	}

	return counts
}

func listKeyPatterns(counts map[string]int, need int) (titles, descs []string) {
	for tmpl, count := range counts {
		switch {
		case count < need:

		case strings.Contains(strings.ToLower(tmpl), lang.DescriptionKey):
			descs = append(descs, tmpl)

		default:
			titles = append(titles, tmpl)
		}
	}

	// the longer keys are of buttons, plurals and tooltips
	order := func(a, b string) int {
		return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b))
	}
	slices.SortFunc(titles, order)
	slices.SortFunc(descs, order)

	return titles, descs
}
