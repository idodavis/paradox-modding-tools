package build

import (
	"cmp"
	"fmt"
	"iter"
	"maps"
	"slices"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/schema"
	"paradox-modding-tools/internal/walk"
)

// vanilla.go counts what the game's own files write and, from the counts, fills in what no dump and
// no doc file says.

// countVanilla walks every file the game ships and gives the schema what the counts show. The files
// that define scripted definitions are read first, so a key that calls one counts as a call, and
// again after the count, so that a parameter takes what its field takes once the count has said it.
// It returns an error only where no script file of the game could be read.
func countVanilla(gameSchema *schema.Schema, dialect *schema.Dialect, mounts *files.Mounts) error {
	walk.DefineVanilla(gameSchema, mounts, parseFile)

	var localizationFiles, scriptFiles []files.File
	for _, file := range mounts.Files {
		switch {
		case file.Format == files.FormatLocalization:
			localizationFiles = append(localizationFiles, file)
		case file.Format.IsScript():
			scriptFiles = append(scriptFiles, file)
		}
	}

	keywords, calledDatabases := dialect.ListKeywords(), schema.ListCalledDatabases()
	counters := make([]*counter, files.Workers)
	for worker := range counters {
		counters[worker] = &counter{
			gameSchema: gameSchema, keywords: keywords, calledDatabases: calledDatabases, fields: map[*schema.Field]*schema.Field{},
			counts: map[*schema.Field]*fieldCount{}, arguments: map[*schema.Definition]*schema.Field{},
			definitions: map[string]*schema.Field{}, defined: map[string]map[string]bool{},
			localizations: map[string]bool{}, unlistedDataCalls: map[string]bool{}, prefixed: map[string]map[string]int{},
		}
	}

	files.Each(len(localizationFiles), func(worker, position int) {
		counters[worker].countLocalizations(localizationFiles[position].Path)
	})

	failures := make([]error, len(scriptFiles))
	files.Each(len(scriptFiles), func(worker, position int) {
		failures[position] = counters[worker].countFile(scriptFiles[position])
	})

	for _, other := range counters[1:] {
		counters[0].add(other)
	}

	counters[0].resolveCounts(dialect)
	walk.DefineVanilla(gameSchema, mounts, parseFile)

	if len(scriptFiles) > 0 && !slices.Contains(failures, nil) {
		return fmt.Errorf("read no script file of the game: %w", failures[0])
	}

	return nil
}

// A counter is what one worker has counted. Each worker counts into fields of its own, which are
// added together once every file is walked.
type counter struct {
	gameSchema *schema.Schema

	// keywords are the game's and calledDatabases the databases a key may call, listed once.
	keywords        []schema.Keyword
	calledDatabases []string

	// contexts is the walk of the file being counted, and holders where the keys of each
	// statement's block are counted. Both are reused from file to file.
	contexts []walk.Context
	holders  []keyHolder

	// colorSuffix is how a key of the file being counted ends where its block of plain numbers is a
	// color, and "" where no key is read so. isGUI is whether the file is a GUI file.
	colorSuffix string
	isGUI       bool

	// fields holds, for a field of the schema, the worker's own copy it counts into, and counts
	// what decides what a field takes and the schema does not keep.
	fields map[*schema.Field]*schema.Field
	counts map[*schema.Field]*fieldCount

	// arguments holds, for an effect or a trigger, the field the keys of its block are counted
	// into.
	arguments map[*schema.Definition]*schema.Field

	// definitions holds, by database, the field the keys of its definitions are counted into, and
	// defined the keys each database's files define.
	definitions map[string]*schema.Field
	defined     map[string]map[string]bool

	// localizations holds the key of every localization, in any language.
	localizations map[string]bool

	// unlistedDataCalls holds the steps of data calls a text writes that no dump declares for their
	// data type, each as Type.step.
	unlistedDataCalls map[string]bool

	// prefixed counts, for each event target that takes a key after its colon, each key written
	// after it.
	prefixed map[string]map[string]int
}

// A keyHolder says where the keys written inside one statement are counted.
type keyHolder struct {
	// field is where the keys are counted, and nil where they are no fields.
	field *schema.Field

	// isShaped is whether the keys show what the block holds, as an effect among them shows it
	// holds effects.
	isShaped bool

	// keys holds the keys a definition has written so far, so that a key written twice counts
	// once. It is nil for a statement that is no definition of its own.
	keys map[string]bool
}

// A fieldCount holds the counts that only decide what a field takes, which the schema does not
// keep.
type fieldCount struct {
	// colors is how many of the field's blocks are colors, and definitions how many definitions
	// write the field.
	colors      int
	definitions int

	// shapes counts the keys of each shape of block in the field's blocks.
	shapes map[schema.Shape]int

	// proof is the shapes of block every scripted definition called in the field's blocks may be
	// called from.
	proof proof

	// eventTargets is how often the field's key is written as a bare event target, which the
	// field keeps only where its block turns out to hold fields.
	eventTargets int
}

// A proof is the shapes of block a set of scripted definitions may all be called from. isSet is
// false until the first is added; shapes is then empty where they share none.
type proof struct {
	shapes []schema.Shape
	isSet  bool
}

// shapeAmbiguous is the shape a key shows where it fits more than one shape of block, which shows
// nothing. No block has it.
const shapeAmbiguous schema.Shape = "ambiguous"

// countLocalizations counts the keys of one localization file and the steps of the data calls its
// texts write. A file that cannot be read counts nothing.
func (c *counter) countLocalizations(path string) {
	text, err := files.ReadText(path)
	if err != nil {
		return
	}

	_, localizations, _ := loc.Parse(text.Text, path)
	for _, localization := range localizations {
		// the clone keeps the key from holding the file's text in memory
		if !c.localizations[localization.Key] {
			c.localizations[strings.Clone(localization.Key)] = true
		}

		c.countUnlistedDataCalls(localization.Segments, "")
	}
}

// countFile walks one script file and counts each of its statements. The file's own statement is
// counted only where the file is one definition.
func (c *counter) countFile(file files.File) error {
	tree, err := parseFile(file.Path)
	if err != nil {
		return err
	}

	fileType, _ := schema.LookupFileType(file.PathBelowStage())
	c.colorSuffix, c.isGUI = fileType.ColorSuffix, file.Format == files.FormatGUI
	c.contexts, _ = walk.Walk(c.gameSchema, tree, file, nil, c.contexts)
	c.holders = slices.Grow(c.holders[:0], len(c.contexts))[:len(c.contexts)]
	c.holders[0] = keyHolder{}
	for position := range c.contexts {
		statement, context := int32(position), &c.contexts[position]
		if statement > 0 || context.Copy != nil {
			c.countStatement(tree, statement, context)
		}
	}

	return nil
}

// countStatement counts one statement and settles where the keys inside it are counted.
func (c *counter) countStatement(tree *jomini.Tree, statement int32, context *walk.Context) {
	current := tree.Statements[statement]

	// nothing is around the file's own statement
	var parent keyHolder
	if statement > 0 {
		parent = c.holders[current.Parent]
	}

	c.countDefinition(context)
	c.countPrefixes(tree, current)
	if value := tree.Unquoted(current.Value); c.isGUI && strings.Contains(value, "[") {
		c.countUnlistedDataCalls(loc.ParseSegments(value, 0), context.BaseType)
	}

	if parent.isShaped {
		c.countShape(parent.field, tree, statement, context)
	}

	var next keyHolder
	block := current.IsBlock()
	field := c.countField(parent, tree, statement, context)
	if valueField := c.findValueField(parent, field, current, context); valueField != nil {
		valueField.Vanilla.Values = addCounts(valueField.Vanilla.Values, map[string]int{tree.TextAt(current.Value): 1})
	}

	switch {
	// the numbers in a color's block are its parts, not values
	case field != nil && (!block || !c.isColor(tree, statement, tree.TextAt(current.Key))):
		next.field = field

	// the keys inside a keyword such as if are counted where the keys around it are
	case context.Keyword != nil && context.Keyword.Shape == schema.ShapeEnclosing:
		c.holders[statement] = parent

		return

	case context.Defines && context.Category == walk.CategoryDefinition && context.Copy.EntryMode == "":
		next = keyHolder{field: makeAt(c.definitions, context.Database), keys: map[string]bool{}}
		makeAt(c.counts, next.field).definitions++

	case context.Defines && context.Category == walk.CategoryDefinition, c.isFrame(context):
		next.field = makeAt(c.definitions, context.Database)

	// the keys in the block of an effect or a trigger are its arguments, and show nothing of what
	// the block holds
	case context.Category == walk.CategoryEffectOrTrigger && block:
		next.field = makeAt(c.arguments, context.Definition)
		block = false

	// the keys in the block of a keyword that has a field, as a random_list's branch, are counted
	// into that field
	case context.Category == walk.CategoryKeyword && block && context.Field != nil:
		next.field = makeAt(c.fields, context.Field)
		block = false
	}

	next.isShaped = next.field != nil && block
	c.holders[statement] = next
}

// countDefinition counts the key a statement defines in its database, and a second key a
// statement gives a definition, as a trait's group does.
func (c *counter) countDefinition(context *walk.Context) {
	if !context.Defines || context.Category != walk.CategoryDefinition && !context.Copy.Alias {
		return
	}

	makeSetAt(c.defined, context.Copy.Database)[context.Copy.Key] = true
}

// countPrefixes counts the keys a statement writes after an event target's colon, as norse in
// culture:norse, for the event targets whose database is not known yet.
func (c *counter) countPrefixes(tree *jomini.Tree, current jomini.Statement) {
	for _, span := range []jomini.Span{tree.UnquotedSpan(current.Key), tree.UnquotedSpan(current.Value)} {
		// most keys and values have no colon, and need no splitting
		if !strings.Contains(tree.TextAt(span), ":") {
			continue
		}

		for _, step := range jomini.SplitChain(tree.TextAt(span), span.Start) {
			prefix := tree.TextAt(step.Prefix)
			if !step.Prefix.IsEmpty() && c.countsPrefix(prefix) {
				c.prefixed[prefix] = addCounts(c.prefixed[prefix], map[string]int{tree.TextAt(step.Key): 1})
			}
		}
	}
}

// flagScopeType is the scope type the dumps give an event target whose key is a word that names
// nothing, as the_boss in flag:the_boss.
const flagScopeType = "flag"

// countsPrefix reports whether the keys written after an event target's colon are counted to find
// their database: the event target takes a key, no source says its database, and its key is more
// than a word.
func (c *counter) countsPrefix(prefix string) bool {
	_, cause := c.gameSchema.LookupPrefixDatabase(prefix)
	eventTarget, _ := c.gameSchema.LookupPrefixed(prefix)

	return cause == schema.CausePrefixDatabase && eventTarget.Target != flagScopeType
}

// addCounts adds each count of the second map to the first, made where it is nil, and returns the
// first.
func addCounts[K comparable](total, added map[K]int) map[K]int {
	if len(added) > 0 && total == nil {
		total = map[K]int{}
	}

	for key, count := range added {
		total[key] += count
	}

	return total
}

// countUnlistedDataCalls counts the steps of a text's data calls that no dump declares.
func (c *counter) countUnlistedDataCalls(segments []loc.Segment, baseType string) {
	for _, segment := range segments {
		if segment.DataCall == nil {
			continue
		}

		if step, before, ok := c.gameSchema.FindUnlisted(*segment.DataCall, baseType); ok {
			c.unlistedDataCalls[before+"."+segment.DataCall.Steps[step].Text] = true
		}
	}
}

// countShape counts one key as what it shows of the block around it: an effect shows effects, a
// trigger triggers, and a call of a scripted definition the blocks it may be called from.
func (c *counter) countShape(field *schema.Field, tree *jomini.Tree, statement int32, context *walk.Context) {
	if tree.Statements[statement].Key.IsEmpty() {
		return
	}

	key := walk.FindCallee(c.gameSchema, tree, statement)
	if context.Category == walk.CategoryCall {
		if called := c.resolveProof(key); called.isSet {
			if len(called.shapes) > 0 {
				makeAt(c.counts, field).proof.narrow(called.shapes)
			}

			return
		}
	}

	if shape := c.resolveKeyShape(key, context); shape != "" {
		fieldCount := makeAt(c.counts, field)
		fieldCount.shapes = addCounts(fieldCount.shapes, map[schema.Shape]int{shape: 1})
	}
}

// resolveProof returns the shapes of block a scripted key may be called from: those every
// database that defines it allows. It is not set where no database defines the key.
func (c *counter) resolveProof(key string) proof {
	var called proof
	for _, database := range c.calledDatabases {
		if _, ok := c.gameSchema.LookupScripted(nil, database, key); ok {
			called.narrow(c.gameSchema.Databases[database].Declaration.Proves())
		}
	}

	return called
}

// narrow keeps of the proof's shapes only those also given.
func (p *proof) narrow(shapes []schema.Shape) {
	if !p.isSet {
		p.shapes, p.isSet = slices.Clone(shapes), true

		return
	}

	p.shapes = slices.DeleteFunc(p.shapes, func(shape schema.Shape) bool { return !slices.Contains(shapes, shape) })
}

// resolveKeyShape returns what a key shows of the block it is written in, and "" where it shows
// nothing: an event target, a list's key, a parameter or a call. A key that can only be a field
// shows modifiers for a modifier's key, else fields; a key that is both a modifier's and an
// effect's or a trigger's is ambiguous.
func (c *counter) resolveKeyShape(key string, context *walk.Context) schema.Shape {
	if shape, ok := c.resolveKeywordShape(strings.ToLower(key)); ok {
		return shape
	}

	switch {
	case context.Category == walk.CategoryKeyword, context.Category == walk.CategoryParameter:
		return ""
	case context.Category == walk.CategoryEffectOrTrigger && context.Definition != nil:
		return c.resolveDefinitionShape(key, context.Definition)
	case !c.isUnexplained(key, context):
		return ""
	case !c.gameSchema.DeclaresModifier(key):
		return schema.ShapeFields
	}

	if _, isDumped := c.gameSchema.FindDefinition(key); isDumped {
		return shapeAmbiguous
	}

	return schema.ShapeModifiers
}

// resolveKeywordShape returns what a keyword, given in lower case, shows of its block: the one
// shape of block it is written in, or what its effect or trigger shows. A keyword with no class
// shows nothing, since its key is a common field too. It returns false where the key is no keyword
// that may be written in any block.
func (c *counter) resolveKeywordShape(key string) (schema.Shape, bool) {
	for _, keyword := range c.keywords {
		if keyword.Key != key || keyword.Parent != "" {
			continue
		}

		definition, isDumped := c.gameSchema.FindDefinition(key)
		switch {
		case keyword.KeywordClass == "":
		case len(keyword.Holders) == 1:
			return keyword.Holders[0], true
		case len(keyword.Holders) == 0 && isDumped:
			return c.resolveDefinitionShape(key, definition), true
		}

		return "", true
	}

	return "", false
}

// resolveDefinitionShape returns what an effect or a trigger shows of its block: triggers for a
// trigger, effects for an effect. A list's key, an event target or a key that is both shows
// nothing. A key that is also a modifier's, or written in a letter case the dumps do not use, is
// ambiguous.
func (c *counter) resolveDefinitionShape(key string, definition *schema.Definition) schema.Shape {
	if _, isList := schema.MatchListIterator(key); isList {
		return ""
	}

	effects, triggers := c.gameSchema.Databases[schema.DumpEffects].Definitions, c.gameSchema.Databases[schema.DumpTriggers].Definitions
	switch {
	case definition.Database == schema.DumpEventTargets, effects[definition.Key] != nil && triggers[definition.Key] != nil:
		return ""
	case c.gameSchema.DeclaresModifier(key), effects[key] == nil && triggers[key] == nil:
		return shapeAmbiguous
	case definition.Database == schema.DumpTriggers:
		return schema.ShapeTriggers
	}

	return schema.ShapeEffects
}

// isUnexplained reports whether a key can only be a field of the block around it: the walk found
// nothing else it could be, took it for a field, or took it for a call of a key nothing defines.
func (c *counter) isUnexplained(key string, context *walk.Context) bool {
	switch context.Category {
	case walk.CategoryNone, walk.CategoryField, walk.CategoryReference:
		return true

	case walk.CategoryCall:
		_, isList := schema.MatchListIterator(key)

		return context.Field == nil && (!isList || c.gameSchema.Lists == "")
	}

	return false
}

// countField counts a statement's key as a field of the block around it and returns that field,
// or nil where the key is no field there.
func (c *counter) countField(parent keyHolder, tree *jomini.Tree, statement int32, context *walk.Context) *schema.Field {
	current := tree.Statements[statement]
	key := tree.Unquoted(current.Key)

	// The walk reads a bare key given a plain value as an event target where nothing says what its
	// block holds. The count shows whether the block holds fields: EU5's define_pop = { type =
	// nobles culture = swedish } writes two such keys.
	isEventTarget := context.Category == walk.CategoryEventTarget && !current.IsBlock() && !strings.ContainsAny(key, ":.") &&
		cmp.Or(c.contexts[current.Parent].Shape, schema.ShapeUnknown) == schema.ShapeUnknown
	if parent.field == nil || current.Key.IsEmpty() || isOwnDefinition(context) || !isEventTarget && !c.isUnexplained(key, context) {
		return nil
	}

	writtenKey := key
	if current.KeyClass.IsNumberKey() {
		key = jomini.NumberKey
	}

	field := parent.field.BuildChild(key, schema.SourceNone)
	field.Vanilla.Count++
	if isEventTarget {
		makeAt(c.counts, field).eventTargets++
	}

	if parent.keys != nil && !parent.keys[key] {
		parent.keys[key] = true
		makeAt(c.counts, field).definitions++
	}

	if current.IsBlock() {
		field.Vanilla.Blocks++
		if c.isColor(tree, statement, writtenKey) {
			makeAt(c.counts, field).colors++
		}
	}

	return field
}

// isOwnDefinition reports whether a statement makes a definition. A key that only gives a
// definition a second key, as a trait's group does, does not.
func isOwnDefinition(context *walk.Context) bool {
	return context.Defines && !context.Copy.Alias
}

// isColor reports whether a block is a color. A block with a color tag, as rgb { 255 0 0 }, is
// one. A block of three or four plain numbers is one only under a key that ends as the file's
// type says a color's key does.
func (c *counter) isColor(tree *jomini.Tree, statement int32, key string) bool {
	_, ok := tree.ToColor(statement)

	return ok && (!tree.Statements[statement].Tag.IsEmpty() || c.colorSuffix != "" && strings.HasSuffix(key, c.colorSuffix))
}

// findValueField returns the field a statement's value is counted at: its key's field, the
// arguments of its effect or trigger, or for a value written alone in a block, that block's field.
// It returns nil for a block, a definition or a statement with no value.
func (c *counter) findValueField(parent keyHolder, field *schema.Field, current jomini.Statement, context *walk.Context) *schema.Field {
	switch {
	case current.IsBlock() || current.Value.IsEmpty() || isOwnDefinition(context):
		return nil
	case field != nil:
		return field
	case context.Category == walk.CategoryEffectOrTrigger && context.Definition != nil:
		return makeAt(c.arguments, context.Definition)
	case current.IsValueAlone():
		return parent.field
	}

	return nil
}

// isFrame reports whether a statement is the block of a definition with no key, in a database
// whose definitions have none. Its keys are fields of the database's definition.
func (c *counter) isFrame(context *walk.Context) bool {
	database := c.gameSchema.Databases[context.Database]

	return database != nil && context.Field == database.Field && context.Copy == nil
}

// makeAt returns what a map holds under a key, putting a new value there first where it has none.
func makeAt[K comparable, V any](values map[K]*V, key K) *V {
	if values[key] == nil {
		values[key] = new(V)
	}

	return values[key]
}

// makeSetAt returns the set a map holds under a key, putting an empty set there first where it has
// none.
func makeSetAt(sets map[string]map[string]bool, key string) map[string]bool {
	if sets[key] == nil {
		sets[key] = map[string]bool{}
	}

	return sets[key]
}

// lookupCount returns what the count kept for a field, the empty count where it kept nothing.
func (c *counter) lookupCount(field *schema.Field) fieldCount {
	if counted := c.counts[field]; counted != nil {
		return *counted
	}

	return fieldCount{}
}

// add adds everything another worker counted to what this one counted.
func (c *counter) add(other *counter) {
	for field, counted := range other.fields {
		c.addField(makeAt(c.fields, field), counted, other)
	}

	for definition, counted := range other.arguments {
		c.addField(makeAt(c.arguments, definition), counted, other)
	}

	for database, counted := range other.definitions {
		c.addField(makeAt(c.definitions, database), counted, other)
	}

	for database, keys := range other.defined {
		maps.Copy(makeSetAt(c.defined, database), keys)
	}

	maps.Copy(c.localizations, other.localizations)
	maps.Copy(c.unlistedDataCalls, other.unlistedDataCalls)
	for prefix, keys := range other.prefixed {
		c.prefixed[prefix] = addCounts(c.prefixed[prefix], keys)
	}
}

// addField adds what was counted at one field, and at every field inside it, to another field.
// The counts come from the given counter. A key no source declared is known from the game's files
// alone.
func (c *counter) addField(field, counted *schema.Field, other *counter) {
	addVanilla(&field.Vanilla, counted.Vanilla)
	makeAt(c.counts, field).add(makeAt(other.counts, counted))
	for key, child := range counted.Children {
		c.addField(field.BuildChild(key, schema.SourceVanilla), child, other)
	}
}

func addVanilla(vanilla *schema.Vanilla, counted schema.Vanilla) {
	vanilla.Count += counted.Count
	vanilla.Blocks += counted.Blocks
	vanilla.Values = addCounts(vanilla.Values, counted.Values)
}

func (f *fieldCount) add(counted *fieldCount) {
	f.colors += counted.colors
	f.definitions += counted.definitions
	f.eventTargets += counted.eventTargets
	f.shapes = addCounts(f.shapes, counted.shapes)
	if counted.proof.isSet {
		f.proof.narrow(counted.proof.shapes)
	}
}

// resolveCounts adds the count to the schema, makes a database for each the files define and the
// schema lacks, and then works out from the counts what each field, star key and event target
// takes.
func (c *counter) resolveCounts(dialect *schema.Dialect) {
	for field, counted := range c.fields {
		c.addField(field, counted, c)
	}

	for definition, counted := range c.arguments {
		c.addField(makeField(definition, schema.SourceVanilla), counted, c)
	}

	for _, database := range slices.Sorted(maps.Keys(c.defined)) {
		addDatabase(c.gameSchema, dialect, database, schema.Declaration{})
	}

	for database, counted := range c.definitions {
		addDatabase(c.gameSchema, dialect, database, schema.Declaration{})
		c.addField(c.gameSchema.Databases[database].Field, counted, c)
	}

	c.resolveStarKeys()
	c.walkFields()

	// in a fixed order, since two spellings of one event target may each set it
	for _, prefix := range slices.Sorted(maps.Keys(c.prefixed)) {
		c.resolvePrefix(prefix, c.prefixed[prefix])
	}

	for _, database := range c.gameSchema.Databases {
		c.demoteRequired(database.Field)
	}

	c.gameSchema.UnlistedDataCalls = c.unlistedDataCalls
}

// resolveStarKeys finds the star keys, as has_relation_*. A database makes one where the dumps list
// an effect, a trigger or an event target for each of its definitions, two at least, whose keys
// differ only by the definition's key.
func (c *counter) resolveStarKeys() {
	definingDatabases := map[string][]string{}
	for database, keys := range c.defined {
		for key := range keys {
			definingDatabases[key] = append(definingDatabases[key], database)
		}
	}

	// A starKeyID is one star key of one database of the dumps, filled by the keys of one database.
	type starKeyID struct{ dumpDatabase, starKey, database string }

	fitting := map[starKeyID][]*schema.Definition{}
	for _, dumpDatabase := range schema.ListDefinitionDatabases() {
		definitions := c.gameSchema.Databases[dumpDatabase].Definitions
		for _, key := range slices.Sorted(maps.Keys(definitions)) {
			for starKey, filling := range splitStarKey(key) {
				for _, database := range definingDatabases[filling] {
					id := starKeyID{dumpDatabase, starKey, database}
					fitting[id] = append(fitting[id], definitions[key])
				}
			}
		}
	}

	for id, definitions := range fitting {
		// a key defined twice, or with an entry mode, is not counted as a definition
		count := c.lookupCount(c.gameSchema.Databases[id.database].Field).definitions
		if len(definitions) < 2 || len(definitions) != count {
			continue
		}

		// the star key takes its scopes and its keys from the first definition
		starKey := *definitions[0]
		starKey.Key, starKey.StarDatabases, starKey.StarKeys = id.starKey, []string{id.database}, nil
		dumpDatabase := c.gameSchema.Databases[id.dumpDatabase]
		dumpDatabase.StarKeys = append(dumpDatabase.StarKeys, &starKey)
		for _, definition := range definitions {
			definition.StarKeys = append(definition.StarKeys, &starKey)
		}
	}

	byKey := func(first, second *schema.Definition) int {
		return cmp.Or(strings.Compare(first.Key, second.Key), strings.Compare(first.StarDatabases[0], second.StarDatabases[0]))
	}
	for _, dumpDatabase := range schema.ListDefinitionDatabases() {
		database := c.gameSchema.Databases[dumpDatabase]
		slices.SortFunc(database.StarKeys, byKey)
		for _, definition := range database.Definitions {
			slices.SortFunc(definition.StarKeys, byKey)
		}
	}
}

// splitStarKey yields every way to put a star in a key in place of one or more of its parts
// between underscores, each with the parts the star stands for. The whole key is never the star.
func splitStarKey(key string) iter.Seq2[string, string] {
	return func(yield func(string, string) bool) {
		pieces := strings.Split(key, "_")
		for first := range pieces {
			for last := first + 1; last <= len(pieces); last++ {
				starred := slices.Concat(pieces[:first], []string{"*"}, pieces[last:])
				if len(starred) > 1 && !yield(strings.Join(starred, "_"), strings.Join(pieces[first:last], "_")) {
					return
				}
			}
		}
	}
}

// walkFields works out from the counts what every field of the schema takes: the fields of each
// database's definitions, then the arguments of each effect, trigger and event target.
func (c *counter) walkFields() {
	resolve := func(root *schema.Field, isArgument bool) {
		c.resolveFacts(root, isArgument)
		schema.WalkField(root, func(_ string, field *schema.Field) { c.resolveFacts(field, isArgument) })
	}
	for _, database := range c.gameSchema.Databases {
		resolve(database.Field, false)
	}

	// an effect and a trigger of one key may share one field
	resolved := map[*schema.Field]bool{}
	for _, dumpDatabase := range schema.ListDefinitionDatabases() {
		for _, definition := range c.gameSchema.Databases[dumpDatabase].Definitions {
			if definition.Field != nil && !resolved[definition.Field] {
				resolved[definition.Field] = true
				resolve(definition.Field, true)
			}
		}
	}
}

// resolveFacts works out from the counts what one field's block holds, what its keys name and what
// it takes. What another source states is kept, but where a source says only that the value is
// some key, a block or a text: there the database the game's files show is taken.
func (c *counter) resolveFacts(field *schema.Field, isArgument bool) {
	if shape := resolveShapeFact(c.lookupCount(field)); shape != "" {
		field.Shape.Resolve(shape, schema.SourceVanilla)
		if field.Shape == (schema.Fact[schema.Shape]{Value: schema.ShapeUnknown, Source: schema.SourceVanilla}) {
			field.Cause = cmp.Or(field.Cause, schema.CauseSeveralShapes)
		}
	}

	// the block of an effect or a trigger holds its arguments and the effects or triggers it runs,
	// so its keys name no database unless a source says so
	if !isArgument || field.Keys.IsStated() && field.Shape.IsStated() {
		c.resolveKeys(field)
	}

	// a key only ever written as a bare event target is a field only in a block of fields whose
	// keys name nothing: in a block of script it stays an event target
	if field.Shape.Value != schema.ShapeFields || field.Children[schema.AnyKey] != nil {
		maps.DeleteFunc(field.Children, func(_ string, child *schema.Field) bool { return c.isEventTargetOnly(child) })
	}

	c.resolveValueFact(field)
}

// resolveShapeFact returns what the blocks of a field hold, as the keys counted in them show. Where
// some keys are math and others effects or triggers, the block works out a number. It returns the
// unknown shape where the keys disagree, and "" where they show nothing.
func resolveShapeFact(counted fieldCount) schema.Shape {
	_, hasValue := counted.shapes[schema.ShapeValue]
	var shapes []schema.Shape
	switch {
	case counted.proof.isSet:
		shapes = slices.Clone(counted.proof.shapes)
		if hasValue {
			shapes = slices.DeleteFunc(shapes, func(shape schema.Shape) bool { return shape != schema.ShapeValue })
		} else if len(shapes) > 1 {
			shapes = slices.DeleteFunc(shapes, func(shape schema.Shape) bool { return shape == schema.ShapeValue })
		}

	case len(counted.shapes) > 0:
		shapes = slices.Sorted(maps.Keys(counted.shapes))
		if hasValue {
			// a block that works out a number may hold triggers and effects too
			shapes = slices.DeleteFunc(shapes, func(shape schema.Shape) bool {
				return shape == schema.ShapeTriggers || shape == schema.ShapeEffects
			})
		}

		if slices.Contains(shapes, shapeAmbiguous) {
			return schema.ShapeUnknown
		}

	default:
		return ""
	}

	if len(shapes) != 1 {
		return schema.ShapeUnknown
	}

	return shapes[0]
}

// resolveKeys finds the database the keys of a field's block name, as the keys of a culture's
// opinions block name cultures, where every key only the game's files write there is a definition
// of one database. Those keys are then counted as one field that stands for any key. Where a
// source states the database, only the keys that database defines in the game's files are counted
// so, and every other key keeps its own field, marked plain.
func (c *counter) resolveKeys(field *schema.Field) {
	shapeRow, _ := schema.LookupShapeRow(field.Shape.Value)
	if slices.Contains(shapeRow.Takes, schema.DumpEffects) || slices.Contains(shapeRow.Takes, schema.DumpTriggers) {
		return
	}

	isStated := field.Keys.IsStated()
	keys := map[string]int{}
	for key, child := range field.Children {
		if key == schema.AnyKey || key == jomini.NumberKey {
			continue
		}

		isDefined := c.defined[field.Keys.Value][key]
		child.Plain = isStated && !isDefined
		if child.Source == schema.SourceVanilla && (!isStated || isDefined) && !c.isEventTargetOnly(child) {
			keys[key] = child.Vanilla.Count
		}
	}

	referenced := schema.Expected{Database: field.Keys.Value}
	if !isStated {
		var cause schema.UnknownCause
		referenced, cause = c.resolveReference(c.listKeys(keys))
		field.Cause = cmp.Or(field.Cause, cause)
	}

	// keys never name game concepts, localization keys, GUI definitions, whose keys are common
	// words such as value, or a database with others nested in it
	if len(keys) == 0 || referenced.Database == "" || referenced.Nested || referenced.Database == c.gameSchema.Concepts ||
		referenced.Database == schema.Localization || strings.HasPrefix(referenced.Database, schema.GUIDatabasePrefix) {
		return
	}

	merged := field.BuildChild(schema.AnyKey, schema.SourceVanilla)
	for key := range keys {
		c.addField(merged, field.Children[key], c)
		delete(field.Children, key)
	}

	field.Keys.Resolve(referenced.Database, schema.SourceVanilla)
}

// isEventTargetOnly reports whether every writing of a field's key that the count saw was a bare
// event target.
func (c *counter) isEventTargetOnly(field *schema.Field) bool {
	eventTargets := c.lookupCount(field).eventTargets

	return eventTargets > 0 && eventTargets == field.Vanilla.Count
}

// valueTypes are the types of value the counts can show a field takes, in the order they are
// tried.
var valueTypes = []schema.ValueType{
	schema.ValueTypeBoolean, schema.ValueTypeNumber, schema.ValueTypeDate, schema.ValueTypeDataCall,
	schema.ValueTypeEventTarget, schema.ValueTypeText,
}

// resolveValueFact works out from the counts what a field takes. What another source states is
// kept, but where it says only that the value is some key, a block or a text, or names a type of
// definition the game keeps in another database.
func (c *counter) resolveValueFact(field *schema.Field) {
	vanilla, expected, keys := field.Vanilla, field.Value.Value, c.listKeys(field.Vanilla.Values)

	// a doc file names the type of a value, as <production method>, but the game may keep such
	// definitions in another database, as EU5 does the unique production methods of its
	// buildings; the files settle where
	isDocType := expected.ValueType == schema.ValueTypeReference && field.Value.Source == schema.SourceDocFiles &&
		expected.Database != schema.File && !hasAll(keys, c.defined[expected.Database])
	isOpen := expected.ValueType == schema.ValueTypeReference && expected.Database == "" ||
		expected.ValueType == schema.ValueTypeBlock || expected.ValueType == schema.ValueTypeText || isDocType

	// a source that says the value may name a database is trusted only where that database
	// defines every key the game's files write there
	if expected.ValueType == schema.ValueTypeEventTarget && expected.Database != "" && !hasAll(keys, c.defined[expected.Database]) {
		field.Value.Source = schema.SourceVanilla
	}

	// a field given numbers and script values takes a script value, and so does a field a source
	// says takes a number where the game's files give it a script value
	takesValues := (vanilla.Blocks == 0 || field.Shape.Value == schema.ShapeValue) && c.takesValues(vanilla.Values)
	if field.Value.IsStated() && expected.ValueType == schema.ValueTypeNumber && takesValues {
		field.Value.Value.Values = true
	}

	if field.Value.IsStated() && !isOpen {
		return
	}

	if referenced, ok := c.resolveValueReference(field, keys); ok {
		field.Value = schema.Fact[schema.Expected]{Value: referenced, Source: schema.SourceVanilla}

		return
	}

	if takesValues {
		field.Value.Resolve(schema.Expected{ValueType: schema.ValueTypeNumber, Values: true}, schema.SourceVanilla)

		return
	}

	switch {
	// the arguments of an effect or a trigger have their values counted, but not how often they
	// are written
	case vanilla.Count == 0:

	case vanilla.Blocks == vanilla.Count && c.lookupCount(field).colors == vanilla.Count:
		field.Value.Resolve(schema.Expected{ValueType: schema.ValueTypeColor}, schema.SourceVanilla)

	case vanilla.Blocks == vanilla.Count:
		field.Value.Resolve(schema.Expected{ValueType: schema.ValueTypeBlock}, schema.SourceVanilla)

	case vanilla.Blocks == 0:
		for _, valueType := range valueTypes {
			fits := len(vanilla.Values) > 0
			for value := range vanilla.Values {
				fits = fits && c.gameSchema.MatchValue(schema.Expected{ValueType: valueType}, value)
			}

			if fits {
				field.Value.Resolve(schema.Expected{ValueType: valueType}, schema.SourceVanilla)

				return
			}
		}
	}
}

// resolveValueReference returns the database a field's values name, where the game's files show
// one: every key written there is its definition's, and no value is a plain yes, number or date.
// A number is a definition's key where the same field is also given keys that are no numbers, as
// a character's id is. The keys of game concepts and GUI definitions are common words, so a field
// a source says takes a block or a text is not taken to name one. Where several databases fit, the
// field keeps why.
func (c *counter) resolveValueReference(field *schema.Field, keys map[string]int) (schema.Expected, bool) {
	referenced, cause := c.resolveReference(keys)
	field.Cause = cmp.Or(field.Cause, cause)
	if referenced.Database == "" {
		return schema.Expected{}, false
	}

	namesNumbers := slices.ContainsFunc(slices.Collect(maps.Keys(keys)), func(key string) bool {
		return jomini.Classify(key) != jomini.TokenNumber
	})
	hasLiteral := slices.ContainsFunc(slices.Collect(maps.Keys(field.Vanilla.Values)), func(value string) bool {
		isKey := namesNumbers && jomini.Classify(value) == jomini.TokenNumber && c.defined[referenced.Database][value]

		return c.isLiteral(value) && !isKey
	})
	isConcept := referenced.Database == c.gameSchema.Concepts
	isGUI := strings.HasPrefix(referenced.Database, schema.GUIDatabasePrefix)
	expected := field.Value.Value
	isTaken := !field.Value.IsStated() || expected.ValueType == schema.ValueTypeReference || !isConcept

	return referenced, !hasLiteral && !isGUI && isTaken
}

// resolveReference returns what a set of keys, as listKeys gives them, all name: the one database
// that defines every one of them, or a database that defines them with the databases nested in
// it. The game concepts count only where no other database does, and the localizations only where
// not even they do. It returns the zero Expected where no database defines them all, and the cause
// with it where several do.
func (c *counter) resolveReference(keys map[string]int) (schema.Expected, schema.UnknownCause) {
	if len(keys) == 0 {
		return schema.Expected{}, ""
	}

	var fitting []string
	for database, defined := range c.defined {
		if hasAll(keys, defined) {
			fitting = append(fitting, database)
		}
	}

	databases := slices.DeleteFunc(slices.Clone(fitting), func(database string) bool {
		return database == c.gameSchema.Concepts || c.isNamedFor(database, fitting)
	})
	isNested := false
	if len(databases) == 0 {
		for name, database := range c.gameSchema.Databases {
			sets := []map[string]bool{c.defined[name]}
			for _, nested := range database.Nested {
				sets = append(sets, c.defined[nested])
			}

			if len(database.Nested) > 0 && hasAll(keys, sets...) {
				databases = append(databases, name)
			}
		}

		isNested = len(databases) > 0
	}

	if len(databases) == 0 && slices.Contains(fitting, c.gameSchema.Concepts) {
		databases = append(databases, c.gameSchema.Concepts)
	}

	if len(databases) == 0 && hasAll(keys, c.localizations) {
		databases = append(databases, schema.Localization)
	}

	switch len(databases) {
	case 0:
		return schema.Expected{}, ""
	case 1:
		return schema.Expected{ValueType: schema.ValueTypeReference, Database: databases[0], Nested: isNested}, ""
	}

	return schema.Expected{}, schema.CauseSeveralDatabases
}

// listKeys returns the keys among a set of written values, each with how often it is written. A
// quoted value counts as the key inside its quotes. A value with a parameter, and an event target,
// which names no definition, are left out.
func (c *counter) listKeys(values map[string]int) map[string]int {
	keys := map[string]int{}
	for value, count := range values {
		key := strings.Trim(value, `"`)
		if jomini.Classify(key) != jomini.TokenParameter && !c.gameSchema.IsEventTarget(key) {
			keys[key] += count
		}
	}

	return keys
}

// hasAll reports whether each value is in one of the sets.
func hasAll(values map[string]int, sets ...map[string]bool) bool {
	for value := range values {
		if !slices.ContainsFunc(sets, func(set map[string]bool) bool { return set[value] }) {
			return false
		}
	}

	return true
}

// isNamedFor reports whether a database's definitions only repeat the keys of another of the
// fitting ones, so the other is the one a value names: it sets one of them up, as history/titles
// does landed titles, or it is named after several and is not the only one.
func (c *counter) isNamedFor(name string, fitting []string) bool {
	database := c.gameSchema.Databases[name]

	return database != nil && (database.Declaration.Target != "" && slices.Contains(fitting, database.Declaration.Target) ||
		database.Declaration.Mirrors && len(fitting) > 1)
}

// takesValues reports whether the values the game's files give a field show it takes a number a
// script value may stand for: one value at least names a script value, and every other is a number,
// a parameter, an event target, or an effect or a trigger.
func (c *counter) takesValues(values map[string]int) bool {
	scriptValues := c.defined[c.gameSchema.Values]
	hasValue := false
	for value := range values {
		text := strings.Trim(value, `"`)
		tokenClass := jomini.Classify(text)
		_, isDumped := c.gameSchema.FindDefinition(text)
		_, _, isCall := c.gameSchema.FindKeyCall(text, 0)
		switch {
		case scriptValues[text]:
			hasValue = true
		case tokenClass == jomini.TokenNumber || tokenClass == jomini.TokenParameter || c.gameSchema.IsEventTarget(text) ||
			isDumped || isCall:
		default:
			return false
		}
	}

	return hasValue
}

// literalTypes are the types of value that name nothing.
var literalTypes = []schema.ValueType{schema.ValueTypeBoolean, schema.ValueTypeNumber, schema.ValueTypeDate}

// isLiteral reports whether a value is yes or no, a number or a date.
func (c *counter) isLiteral(value string) bool {
	return slices.ContainsFunc(literalTypes, func(valueType schema.ValueType) bool {
		return c.gameSchema.MatchValue(schema.Expected{ValueType: valueType}, value)
	})
}

// resolvePrefix finds the database of the keys written after one spelling of an event target's
// colon: the one that defines every such key the game's files write, trying first the database of
// the scope the event target leads to. The keys and their counts are kept on the event target only
// for the dumps' own spelling; another, as a GUI text's "Age:", is mostly a sentence.
func (c *counter) resolvePrefix(prefix string, keys map[string]int) {
	written, database := c.listKeys(keys), c.findScopeDatabase(prefix)
	expected, cause := schema.Expected{ValueType: schema.ValueTypeReference, Database: database}, schema.UnknownCause("")
	if database == "" || !hasAll(written, c.defined[database]) {
		expected, cause = c.resolveReference(written)
	}

	eventTarget, _ := c.gameSchema.LookupPrefixed(prefix)
	arguments := makeField(eventTarget, schema.SourceVanilla)
	if eventTarget.Key == prefix+":" {
		arguments.Vanilla = schema.Vanilla{Values: keys}
		for _, count := range keys {
			arguments.Vanilla.Count += count
		}
	}

	if expected.Database != "" {
		arguments.Value.Resolve(expected, schema.SourceVanilla)
	}

	arguments.Cause = cmp.Or(arguments.Cause, cause)
}

// findScopeDatabase returns the database of the keys written after an event target that may be
// written in any scope and leads to one, as title:x leads to a landed title. It returns "" for any
// other event target, and where no database fits.
func (c *counter) findScopeDatabase(prefix string) string {
	eventTarget, ok := c.gameSchema.LookupPrefixed(prefix)
	if !ok || len(eventTarget.Scopes) > 0 || !c.gameSchema.IsScope(eventTarget.Target) {
		return ""
	}

	functions := c.gameSchema.DataTypes[schema.ScopeDataType].Functions
	for _, key := range slices.Sorted(maps.Keys(functions)) {
		database, _ := c.gameSchema.ResolveTypeDatabase(functions[key].Returns)
		if database != "" && schema.ToPhrase(schema.TrimGetter(key)) == schema.ToPhrase(eventTarget.Target) {
			return database
		}
	}

	database, _ := c.gameSchema.ResolveTypeDatabase(eventTarget.Target)

	return database
}

// demoteRequired stops a key from being required of a mod where the game's own files leave it out:
// a key a source calls required stays required only where every definition the game ships in the
// database writes it.
func (c *counter) demoteRequired(root *schema.Field) {
	definitions := c.lookupCount(root).definitions
	for _, field := range root.Children {
		if field.Required.Value == schema.RequirementAlways && c.lookupCount(field).definitions != definitions {
			field.Required.Source = schema.SourceVanilla
		}
	}
}
