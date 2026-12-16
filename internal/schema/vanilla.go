package schema

import (
	"cmp"
	"iter"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loc"
)

// Vanilla is the files of the game's own roots. They are read once: each script file parsed, the
// rows of each table file that is a database listed, the keys of the base language's localization
// listed and the images named. Counting then says of a key only what every writing of it agrees
// on, never what most do.

// A script is one script file of vanilla, parsed, with its path below its stage.
type script struct {
	tree         *jomini.Tree
	relativePath string

	// defined holds the database each statement that defines its key defines in, by the
	// statement. It is listed before the count, by the fields the game and PMT declare alone.
	defined map[int32]*Database
}

// vanilla is what one read of the game's own files holds for the counts.
type vanilla struct {
	scripts []script

	// definitions holds the keys the files of each database define, by the database's key. A
	// localization key of the base language is a definition of ValueLocalization. owners holds
	// the databases each key is a definition of: those that define it, but one that sets another's
	// definitions up, since what a value names is the definition and never its history or setup,
	// and the database each of them is taken as.
	definitions map[string]map[string]bool
	owners      map[string][]string

	// paths holds the path below a stage of each file the game has, and of each folder that
	// holds one.
	paths map[string]bool

	// untitled holds the databases with a definition that neither its title field nor its own
	// key names, by the database's key.
	untitled map[string]bool

	// images holds the extension of each image, by its folder below a stage and its name without
	// the extension, all in lower case.
	images map[string]map[string]string

	// widgetKeys holds each key the GUI files write, as a vanillaFile does.
	widgetKeys map[string]bool
}

// A vanillaFile is what the read takes from one file of vanilla.
type vanillaFile struct {
	// tree is the parse of a script file, whose definitions are listed once every folder has its
	// database. definitions holds the keys any other file defines, as vanilla's does.
	tree        *jomini.Tree
	definitions map[string][]string

	// called holds the data functions a GUI file or a text of the base language calls that the
	// dumps do not list, by data type.
	called map[*Field][]string

	// widgetKeys holds each key a GUI file writes, a lead and a type's base too, and typeKeys the
	// keys of the types it defines.
	widgetKeys map[string]bool
	typeKeys   []string
}

// readVanilla reads the game's own files, and gives the schema the database of each folder that
// holds script files and has none, and each data function a GUI file or a text of the base
// language calls that the dumps leave out of its data type. A file that cannot be read is passed
// over.
func readVanilla(gameSchema *Schema, list []files.File) *vanilla {
	readFiles := make([]vanillaFile, len(list))
	files.Each(len(list), func(_, position int) {
		readFiles[position] = readVanillaFile(gameSchema, list[position])
	})

	nameFolders(gameSchema, list)
	read := &vanilla{
		definitions: map[string]map[string]bool{}, owners: map[string][]string{}, untitled: map[string]bool{},
		images: map[string]map[string]string{}, paths: map[string]bool{}, widgetKeys: map[string]bool{},
	}
	declareWidgetKeys(gameSchema, read, readFiles)
	for position, file := range list {
		relativePath := file.PathBelowStage()
		for above := relativePath; above != "." && !read.paths[above]; above = path.Dir(above) {
			read.paths[above] = true
		}

		for dataType, functions := range readFiles[position].called {
			for _, function := range functions {
				buildField(&dataType.Fields, function, SourceVanilla)
			}
		}

		if file.Format == files.FormatImage {
			folder, name := path.Split(strings.ToLower(relativePath))
			folder, extension := strings.TrimSuffix(folder, "/"), path.Ext(name)
			if read.images[folder] == nil {
				read.images[folder] = map[string]string{}
			}

			read.images[folder][strings.TrimSuffix(name, extension)] = extension
		}

		if file.Format == files.FormatTable {
			read.defineTableRows(gameSchema, file)
		}

		for database, keys := range readFiles[position].definitions {
			for _, key := range keys {
				read.define(database, key)
			}
		}

		if tree := readFiles[position].tree; tree != nil && len(gameSchema.listFileDatabases(relativePath)) > 0 {
			read.scripts = append(read.scripts, script{tree: tree, relativePath: relativePath})
		}
	}

	return read
}

// readVanillaFile reads one file of vanilla. A file that is no script, no GUI and no localization
// of the base language, and one that cannot be read, gives nothing.
func readVanillaFile(gameSchema *Schema, file files.File) vanillaFile {
	language, _ := loc.FindSuffixLanguage(file.Path)
	isBase := file.Format == files.FormatLocalization && language == loc.BaseLanguage
	if file.Format != files.FormatScript && file.Format != files.FormatGUI && !isBase {
		return vanillaFile{}
	}

	text, err := files.ReadText(file.Path)
	if err != nil {
		return vanillaFile{}
	}

	if file.Format == files.FormatScript {
		return vanillaFile{tree: jomini.Parse(text.Text)}
	}

	read := vanillaFile{called: map[*Field][]string{}, definitions: map[string][]string{}}
	addDataCall := func(dataCall jomini.DataCall) {
		for dataType, step := range gameSchema.ListUnknownDataFunctions(dataCall) {
			read.called[dataType] = append(read.called[dataType], step.Text)
		}
	}

	if file.Format == files.FormatGUI {
		widgets := jomini.Parse(text.Text)
		read.listWidgetKeys(gameSchema, widgets)
		for statement, database := range gameSchema.ListDefinitions(widgets, file.PathBelowStage()) {
			key, _, _ := gameSchema.ReadKey(widgets, statement, database, file.PathBelowStage())
			read.definitions[database.Key] = append(read.definitions[database.Key], key)
		}

		for _, statement := range widgets.Statements {
			if dataCall, ok := widgets.ParseBracketed(statement.Value); ok {
				addDataCall(dataCall)
			}
		}

		return read
	}

	_, localizations, _ := loc.Parse(text.Text, file.Path)
	for _, localization := range localizations {
		read.definitions[ValueLocalization] = append(read.definitions[ValueLocalization], localization.Key)
		for _, segment := range localization.Segments {
			if segment.DataCall != nil {
				addDataCall(*segment.DataCall)
			}
		}
	}

	return read
}

// listWidgetKeys gives the read of a GUI file the keys it writes and the types it defines.
func (f *vanillaFile) listWidgetKeys(gameSchema *Schema, widgets *jomini.Tree) {
	f.widgetKeys = map[string]bool{}
	for position, statement := range widgets.Statements {
		if position == 0 {
			continue
		}

		found, isDefined := gameSchema.FindLead(widgets, int32(position))
		if isDefined {
			// The word before a type or a template is taken for a key, since a fact may be its.
			before, _ := widgets.FindLead(int32(position))
			f.widgetKeys[widgets.TextAt(widgets.Statements[before].Value)] = true
		}

		key := widgets.TextAt(statement.Key)
		switch {
		case key == "":
		case isDefined && found.Database == GUITypes:
			f.typeKeys = append(f.typeKeys, key)
			f.widgetKeys[widgets.TextAt(statement.Tag)] = true
		case !isDefined:
			f.widgetKeys[key] = true
		}
	}
}

// declareWidgetKeys gives the read each key the GUI files write, and the schema's GUI types a
// field for each of them that is the game's own, which is every one that no file defines as a
// type.
func declareWidgetKeys(gameSchema *Schema, read *vanilla, readFiles []vanillaFile) {
	defined := map[string]bool{}
	for _, file := range readFiles {
		for _, key := range file.typeKeys {
			defined[key] = true
		}

		maps.Copy(read.widgetKeys, file.widgetKeys)
	}

	for key := range read.widgetKeys {
		if key != "" && !defined[key] {
			buildField(&gameSchema.buildDatabase(GUITypes).Fields, key, SourceVanilla)
		}
	}
}

// nameFolders gives the schema the database of each folder that holds script files and has none
// of its own, keyed by the folder's name. Where two folders that are each a database's own have
// one name, or the name is another database's, the folder takes the folder above in front, as
// artifacts_types does. A folder directly in common keeps the plain name where no other database
// has it. A folder below one whose database holds its folders too gets none, and neither does a
// file that is itself a database, nor a file in no folder, as the game's credits are. A folder
// whose name is that of a list of the dumps, and one whose name is still another database's, are
// reported with the stale facts.
func nameFolders(gameSchema *Schema, list []files.File) {
	// plainFolder is the folder whose own folders keep their plain names.
	const plainFolder = "common"

	// folders holds the folders that are each a database's own, by their names.
	folders, judged := map[string][]string{}, map[string]bool{}
	for _, file := range list {
		relativePath := file.PathBelowStage()
		folder := path.Dir(relativePath)
		if file.Format != files.FormatScript || folder == "." || judged[folder] {
			continue
		}

		database, ok := gameSchema.FindOwnDatabase(relativePath)
		if ok && database.File != "" {
			continue
		}

		judged[folder] = true
		if !ok || database.Folder == folder {
			folders[path.Base(folder)] = append(folders[path.Base(folder)], folder)
		}
	}

	for _, name := range slices.Sorted(maps.Keys(folders)) {
		for _, folder := range folders[name] {
			if gameSchema.findFolderDatabase(folder) != nil {
				continue
			}

			key := name
			taken, isTaken := gameSchema.Databases[name]
			if isTaken || len(folders[name]) > 1 && path.Dir(folder) != plainFolder {
				key = path.Base(path.Dir(folder)) + "_" + name
			}

			if isTaken && !taken.HasFiles() {
				gameSchema.StaleFacts = append(gameSchema.StaleFacts,
					key+": its folder's name, "+name+", is the name of a list of the dumps")
			}

			if _, isShared := gameSchema.Databases[key]; isShared {
				gameSchema.StaleFacts = append(gameSchema.StaleFacts,
					key+": another database has the name of the folder "+folder)

				continue
			}

			gameSchema.buildDatabase(key).Folder = folder
		}
	}
}

// defineTableRows gives the read the key of each row of a table file that is a database. A table
// file that is none, and one that cannot be read, gives nothing.
func (v *vanilla) defineTableRows(gameSchema *Schema, file files.File) {
	database, ok := gameSchema.FindFileDatabase(file.PathBelowStage())
	if !ok {
		return
	}

	text, err := files.ReadText(file.Path)
	if err != nil {
		return
	}

	for _, tableRow := range files.ListTableRows(text.Text) {
		v.define(database.Key, tableRow.Key)
	}
}

func (v *vanilla) define(database, key string) {
	if v.definitions[database] == nil {
		v.definitions[database] = map[string]bool{}
	}

	v.definitions[database][key] = true
}

// defineScripts lists the definitions each script file writes, and gives the read each one's key,
// its owners and whether anything titles it. It runs once the game's and PMT's own fields are
// declared and before any is counted, since a block in a definition is told from a definition
// written inside it by those fields.
func (v *vanilla) defineScripts(gameSchema *Schema) {
	localized := v.definitions[ValueLocalization]
	for position, script := range v.scripts {
		defined := map[int32]*Database{}
		for statement, database := range gameSchema.ListDefinitions(script.tree, script.relativePath) {
			key, _, _ := gameSchema.ReadKey(script.tree, statement, database, script.relativePath)
			defined[statement] = database

			// A file whose top statements define nothing is its database's block, with no key.
			if key == "" {
				continue
			}

			v.define(database.Key, key)

			isTitled := localized[key]
			for _, field := range gameSchema.TitleFields {
				title, _ := script.tree.FindChildValue(statement, field)
				isTitled = isTitled || localized[title]
			}

			v.untitled[database.Key] = v.untitled[database.Key] || !isTitled
		}

		v.scripts[position].defined = defined
	}

	for _, key := range slices.Sorted(maps.Keys(v.definitions)) {
		database := gameSchema.Databases[key]
		if database != nil && database.SetsUp != "" {
			continue
		}

		for definition := range v.definitions[key] {
			v.owners[definition] = append(v.owners[definition], key)
			if database != nil && database.TakenAs != "" {
				v.owners[definition] = append(v.owners[definition], database.TakenAs)
			}
		}
	}
}

// countVanilla gives the schema what every writing in vanilla agrees on, where no other source has
// said it: the folder of a list the dumps declare, the star keys of each database and the keys its
// definitions make, what each field is given and what its block holds, the scope type script
// starts in, and the localization key and the texture that name every definition of a database.
// It lists the rows of PMT's facts that no longer hold.
func countVanilla(gameSchema, facts *Schema, read *vanilla) {
	if len(read.scripts) == 0 {
		return
	}

	read.defineScripts(gameSchema)
	declareLists(gameSchema, read)
	countStarKeys(gameSchema, read)
	declareMade(gameSchema, read)
	c := &counter{
		gameSchema: gameSchema, read: read, made: listMade(gameSchema, read), tallies: map[*Field]*tally{},
		required: map[*Field][]string{}, blocks: map[*Field][]writtenBlock{},
		effects: gameSchema.buildDatabase(Effects).Definitions, triggers: gameSchema.buildDatabase(Triggers).Definitions,
		eventTargets: gameSchema.buildDatabase(EventTargets).Definitions,
		modifiers:    gameSchema.buildDatabase(Modifiers).Definitions,
		scriptValues: gameSchema.FindScriptValues(), named: listNamedDatabases(gameSchema),
	}

	for _, script := range read.scripts {
		c.defined = script.defined
		for _, statement := range slices.Sorted(maps.Keys(script.defined)) {
			// Statement 0 is the file, whose block is all of it.
			if database := script.defined[statement]; statement == 0 || script.tree.Statements[statement].IsBlock() {
				c.countBlock(script.tree, statement, &database.Field, cmp.Or(database.Value, ValueFields))
			}
		}
	}

	c.resolveValues()
	c.countStarts()
	countTitles(gameSchema, read)
	countIcons(gameSchema, facts, read)
	widgetFields := gameSchema.buildDatabase(GUITypes).Fields
	isShared := c.listWrittenShared()
	isWritten := func(field *Field) bool {
		return c.tallies[field] != nil || isShared[field] || read.widgetKeys[field.Key] && widgetFields[field.Key] == field
	}
	gameSchema.StaleFacts = append(gameSchema.StaleFacts, listStaleFacts(gameSchema, facts, read, isWritten)...)
}

// listMade returns what each word a definition of vanilla makes for script is, by the word:
// ValueTriggers, ValueEffects, ValueNumber or ValueModifiers. A word two databases make is the
// later one's, in the order of their keys.
func listMade(gameSchema *Schema, read *vanilla) map[string]string {
	values := [...]string{ValueNumber, ValueModifiers, ValueTriggers, ValueEffects}
	made := map[string]string{}
	for _, key := range slices.Sorted(maps.Keys(read.definitions)) {
		database := gameSchema.Databases[key]
		if database == nil {
			continue
		}

		lists := [...][]string{database.Numbers, database.Modifiers, database.Triggers, database.Effects}
		for definition := range read.definitions[key] {
			for position, starKeys := range lists {
				for _, starKey := range starKeys {
					made[database.FillStarKey(starKey, definition)] = values[position]
				}
			}
		}
	}

	return made
}

// A counter counts what the script files of vanilla write at each field.
type counter struct {
	gameSchema *Schema
	read       *vanilla

	effects, triggers, eventTargets, modifiers map[string]*Field

	scriptValues *Database

	// named is as listNamedDatabases gives it.
	named map[string][]*Database

	// made is as listMade gives it.
	made map[string]string

	// defined holds the definitions of the script being counted. One written in a block is
	// counted as its own database's, and is no key of the block.
	defined map[int32]*Database

	tallies map[*Field]*tally

	// required holds the keys a doc file says a field's block must write, by the field, as far as
	// the count has asked.
	required map[*Field][]string

	// blocks holds every block written for each field that is a block's own, by the field. The
	// starts are counted over them once what each field holds is known.
	blocks map[*Field][]writtenBlock
}

// A writtenBlock is one block of a script file of vanilla.
type writtenBlock struct {
	tree  *jomini.Tree
	block int32
}

// A tally is what the writings of one field show.
type tally struct {
	// triggers, effects and fields count the keys written in the field's blocks that only a
	// block of triggers, of effects or of the field's own keys holds.
	triggers, effects, fields int

	// modifierBlocks counts the field's blocks that hold modifiers alone.
	modifierBlocks int

	// values counts the plain values the field is given, and numbers and booleans those that are
	// each.
	values, numbers, booleans int

	// valueNames is of those values, and listedNames of the values alone in the field's blocks.
	valueNames, listedNames nameTally
}

// A nameTally is what the values written in one place may name.
type nameTally struct {
	// databases are the databases every one of the values is a definition of.
	databases []string

	// hasName says one of the values at least is a name: neither a number, which may be a color or
	// a place, nor the word for a scope, as root and character are. Those key definitions of a few
	// databases by chance.
	hasName bool
}

func (c *counter) buildTally(field *Field) *tally {
	counted, ok := c.tallies[field]
	if !ok {
		counted = &tally{}
		c.tallies[field] = counted
	}

	return counted
}

// countBlock counts one block written for a field: each key in it, and each block inside it in
// turn. holds is what the block holds as far as a source has said: its own fields, triggers,
// effects or modifiers, and "" where none has. A key a doc file says the field's block must write
// is not required where this block leaves it out: the doc file's sentence said something else.
func (c *counter) countBlock(tree *jomini.Tree, block int32, field *Field, holds string) {
	required, ok := c.required[field]
	if !ok {
		required = field.ListRequired()
		c.required[field] = required
	}

	for _, key := range required {
		if _, isWritten := tree.FindChild(block, key); !isWritten {
			field.Fields[key].Required = false
		}
	}

	if c.effects[field.Key] != field && c.triggers[field.Key] != field {
		c.blocks[field] = append(c.blocks[field], writtenBlock{tree: tree, block: block})
	}

	if c.holdsModifiers(tree, block) {
		c.buildTally(field).modifierBlocks++
	}

	c.countKeys(tree, block, field, holds)
}

// holdsModifiers reports whether a block holds modifiers alone, one at least of them no trigger's
// and no effect's.
func (c *counter) holdsModifiers(tree *jomini.Tree, block int32) bool {
	isHolding := false
	for child := range tree.Children(block) {
		statement := tree.Statements[child]
		key := tree.TextAt(statement.Key)
		if statement.IsBlock() || !c.isModifier(key) {
			return false
		}

		isHolding = isHolding || c.triggers[key] == nil && c.effects[key] == nil
	}

	return isHolding
}

// countKeys counts each key written in one block at the block's field, and each value alone.
func (c *counter) countKeys(tree *jomini.Tree, block int32, field *Field, holds string) {
	counted := c.buildTally(field)
	for child := range tree.Children(block) {
		statement := tree.Statements[child]
		key := tree.TextAt(statement.Key)

		// A writing of a field that keys another database is still a field of this block.
		if database := c.defined[child]; database != nil && (key == "" || database.KeyedBy != key) {
			continue
		}

		c.countChain(tree, statement.KeyClass, statement.Key)
		c.countChain(tree, statement.ValueClass, tree.UnquotedSpan(statement.Value))
		if statement.IsValueAlone() {
			// A chain, a parameter and a text name no definition.
			switch statement.ValueClass {
			case jomini.TokenIdentifier, jomini.TokenEventID, jomini.TokenNumber:
				c.countName(&counted.listedNames, tree.Unquoted(statement.Value))
			}

			continue
		}

		if key == "" || c.isChain(tree, statement, field, holds) {
			// A chain's block holds what the block around it holds, in the scope it leads to, but
			// where the chain is compared with it: that works a number out, and its keys are no
			// field's. A block written alone is one of a list, and holds what the list's block
			// holds.
			switch {
			case !statement.IsBlock():
			case jomini.IsComparison(tree.TextAt(statement.Operator)):
				c.countKeys(tree, child, &Field{}, ValueNumber)
			default:
				c.countKeys(tree, child, field, holds)
			}

			continue
		}

		written := c.countKey(field, counted, tree, child, holds)
		switch {
		case written == nil:
		case !statement.IsBlock():
			c.countValue(written, tree, statement)
		case slices.Contains([]string{ValueTriggers, ValueEffects, ValueModifiers, ValueFields}, written.Value):
			c.countBlock(tree, child, written, written.Value)
		default:
			c.countBlock(tree, child, written, "")
		}
	}
}

// isChain reports whether a key written in a field's block is a chain: one that is no plain word,
// as scope:actor and liege.primary_title are, or an event target that is no effect and no trigger.
// A key the field holds is never one, as title is in send_interface_toast's block. In a block of
// the field's own keys a plain word is one of them, as father is in a character's history, and so
// is a key a switch takes as a case. A plain word given a plain value by = is a chain among
// triggers alone, which compare it. In a block no source has spoken of it is taken for a key of the
// block's own, as holder is in a title's history, until the count shows the block holds triggers.
func (c *counter) isChain(tree *jomini.Tree, statement jomini.Statement, field *Field, holds string) bool {
	key := tree.TextAt(statement.Key)
	isPlain := statement.KeyClass == jomini.TokenIdentifier
	isCompared := jomini.IsComparison(tree.TextAt(statement.Operator))
	switch {
	case statement.KeyClass.IsNumberKey() || field.Fields[key] != nil:
		return false
	case holds == ValueFields || holds == ValueModifiers:
		return !isPlain && field.Fields[CaseKey] == nil
	case !isPlain:
		return true
	case !statement.IsBlock() && !isCompared && (holds == ValueEffects || holds == ""):
		return false
	}

	return c.effects[key] == nil && c.triggers[key] == nil && c.isEventTarget(key)
}

// isOnlyIn reports whether a field is a definition of one of the two lists of script, the effects
// or the triggers, whose key the other lacks.
func (c *counter) isOnlyIn(list map[string]*Field, field *Field) bool {
	return list[field.Key] == field && (c.effects[field.Key] == nil || c.triggers[field.Key] == nil)
}

// countKey counts what one key written in a block shows of what the block holds, and returns the
// field the key's value or block is counted at. It returns nil for a key counted at none: a word a
// definition makes, as the key of a scripted trigger or effect is. Where no source says what the
// block holds, a key the dumps list is counted as the effect or trigger it may be, since which it
// is cannot be told before the count is done. A key that saves a scope may stand in any block and
// shows nothing: one written outside script saves what its block makes.
func (c *counter) countKey(field *Field, counted *tally, tree *jomini.Tree, statement int32, holds string) *Field {
	current := tree.Statements[statement]
	key := tree.TextAt(current.Key)
	effect, trigger, shared := c.effects[key], c.triggers[key], c.gameSchema.Databases[Triggers].Fields[key]
	isSaving := effect != nil && (effect.Value == ValueSavedScope || effect.Value == ValueTemporaryScope)
	switch {
	case holds == ValueModifiers && !current.IsBlock() && c.isModifier(key):
		return c.modifiers[key]
	case current.KeyClass.IsNumberKey():
		counted.fields++

		return buildField(&field.Fields, jomini.NumberKey, SourceVanilla)
	case field.Fields[CaseKey] != nil && field.Fields[key] == nil:
		return field.Fields[CaseKey]
	case isSaving && holds != ValueTriggers && holds != ValueEffects:
		own := buildField(&field.Fields, key, SourceVanilla)
		own.resolveValue(effect.Value, effect.Source)

		return own
	case holds == ValueFields || holds == ValueModifiers:
		return buildField(&field.Fields, key, SourceVanilla)
	case holds == "" && c.isOwnKey(field, tree, statement):
		counted.fields++

		return buildField(&field.Fields, key, SourceVanilla)
	case isLogic(trigger) || isLogic(effect):
		return cmp.Or(effect, trigger)
	case holds == ValueTriggers && shared != nil && (field.Fields[key] == nil || field.Fields[key].Source == SourceVanilla):
		return shared
	case effect != nil && trigger != nil && holds == ValueTriggers:
		return trigger
	case effect != nil && trigger != nil:
		return effect
	case field.Fields[key] != nil && (holds == ValueEffects && effect == nil || holds == ValueTriggers && trigger == nil):
		// A key of the field's own that is none of what the block holds, as category is in
		// every_trait_in_category.
		return field.Fields[key]
	case trigger != nil || c.made[key] == ValueTriggers || c.made[key] == ValueNumber && !current.IsBlock():
		counted.triggers++

		return trigger
	case effect != nil || c.made[key] == ValueEffects:
		counted.effects++

		return effect
	}

	// An event target may be a chain the block compares, so it shows nothing of the block. An
	// effect's block compares none.
	if !c.isEventTarget(key) || c.isOnlyIn(c.effects, field) {
		counted.fields++
	}

	return buildField(&field.Fields, key, SourceVanilla)
}

// isModifier reports whether a key is a modifier's: one the dumps list, or one a definition makes.
func (c *counter) isModifier(key string) bool {
	return c.modifiers[key] != nil || c.made[key] == ValueModifiers
}

// isOwnKey reports whether a key the dumps list is a key of the block's own all the same, in a
// block no source has spoken of. A trigger is, straight in the block of an effect, and an effect in
// that of a trigger, since neither can run there: strata is in add_loyalists's. So is a trigger
// that takes a number where it is given one by =, as gold is in a cost and age in a gene: a block
// of triggers holds others beside it, which show what it is. One given a block that writes a key
// the dumps declare in its own is the trigger, as has_building_levels_in_state_region is.
func (c *counter) isOwnKey(field *Field, tree *jomini.Tree, statement int32) bool {
	current := tree.Statements[statement]
	key := tree.TextAt(current.Key)
	effect, trigger := c.effects[key], c.triggers[key]
	switch {
	case effect != nil && trigger != nil || isLogic(effect) || isLogic(trigger):
		return false
	case effect != nil:
		return c.isOnlyIn(c.triggers, field)
	case trigger == nil:
		return false
	case c.isOnlyIn(c.effects, field):
		return true
	}

	for child := range tree.Children(statement) {
		if own := trigger.Fields[tree.TextAt(tree.Statements[child].Key)]; own != nil && own.Source == SourceDumps {
			return false
		}
	}

	return trigger.Value == ValueNumber && tree.TextAt(current.Operator) == "="
}

// isLogic reports whether a definition is a logic word, as AND and limit are: a keyword PMT's facts
// give a phrase. One shows nothing of the block it is written in.
func isLogic(definition *Field) bool {
	return definition != nil && definition.Phrase != ""
}

// countValue counts the value one statement gives a field. A chain, a parameter and a text name
// no definition and are not counted, but for a chain that is a localization key, as an event's
// title is in title = feast.1.t. A word the game's files give a field that takes a number, and
// that names no number, is one the field takes too, as low is in tax_level = low.
func (c *counter) countValue(field *Field, tree *jomini.Tree, statement jomini.Statement) {
	value := tree.Unquoted(statement.Value)
	counted := c.buildTally(field)
	isKey := statement.ValueClass == jomini.TokenIdentifier || statement.ValueClass == jomini.TokenEventID ||
		statement.ValueClass == jomini.TokenChain && c.read.definitions[ValueLocalization][value]
	isNumber, isBoolean := c.isNumber(statement, value), IsBoolean(value)

	// What a doc file says a key takes is an example where a file of the game writes another: its
	// list of words, its yes or no, and its number where the game writes a key.
	isOther := field.Value == ValueBoolean && (isKey || statement.ValueClass == jomini.TokenNumber) && !isBoolean ||
		field.Value == ValueNumber && isKey && !isNumber
	if field.Source == SourceDocFile && isOther {
		field.Value = ""
	}

	isListed := statement.ValueClass != jomini.TokenIdentifier || slices.Contains(field.Choices, value)
	switch {
	case isListed:
	case field.Value == ValueNumber && !isNumber && !isBoolean:
		field.Choices = append(field.Choices, value)
	case field.Value != ValueNumber && field.Source != SourcePMT:
		field.Choices = nil
	}

	switch {
	case isNumber:
		counted.numbers++
	case isBoolean:
		counted.booleans++
	case !isKey:
		return
	}

	counted.values++
	if !c.gameSchema.IsScope(field, value) {
		c.countName(&counted.valueNames, value)
	}
}

// countName counts one value among those written in one place. A value that stands for no
// definition, as none does, counts for nothing.
func (c *counter) countName(counted *nameTally, value string) {
	if slices.Contains(c.gameSchema.EmptyValues, value) {
		return
	}

	isScope := c.isEventTarget(value) || c.gameSchema.Databases[ScopeTypes].Definitions[value] != nil
	counted.hasName = counted.hasName || !isScope && jomini.Classify(value) != jomini.TokenNumber
	counted.databases = keepShared(counted.databases, c.read.owners[value])
}

// isEventTarget reports whether a key is an event target's, which the games' files write in any
// casing.
func (c *counter) isEventTarget(key string) bool {
	return c.eventTargets[strings.ToLower(key)] != nil
}

// countChain counts each name a chain writes after a prefix, as k_france in title:k_france, as a
// plain value of the prefix's event target. A text that is no chain counts nothing.
func (c *counter) countChain(tree *jomini.Tree, tokenClass jomini.TokenClass, chain jomini.Span) {
	if tokenClass != jomini.TokenChain {
		return
	}

	for target, name := range c.gameSchema.ListPrefixedNames(tree.TextAt(chain), chain.Start) {
		counted := c.buildTally(target)
		counted.values++
		counted.valueNames.hasName = true
		counted.valueNames.databases = keepShared(counted.valueNames.databases, c.read.owners[tree.TextAt(name)])
	}
}

// isNumber reports whether a plain value is a number: one written as a number, the key of a script
// value, a trigger the dumps compare with a number, as age, or an event target the dumps lead to
// a value, as gdp in Victoria 3.
func (c *counter) isNumber(statement jomini.Statement, value string) bool {
	trigger, target := c.triggers[value], c.eventTargets[strings.ToLower(value)]
	switch {
	case statement.ValueClass == jomini.TokenNumber || c.made[value] == ValueNumber:
		return true
	case trigger != nil && trigger.Value == ValueNumber:
		return true
	}

	return target != nil && slices.Contains(target.OutputScopes, NumberScopeType)
}

// resolveValues gives each field vanilla writes what its tally shows, where no source has said it.
// A definition's own block is not judged: it holds the definition's fields unless a fact says
// otherwise. A key the dumps list as both an effect and a trigger was counted as one, and shares
// what was found.
func (c *counter) resolveValues() {
	// A key's source is the one that first named it only until its value is resolved, so every
	// block's keys are judged before any value is.
	for field, counted := range c.tallies {
		if counted.triggers == 0 && counted.effects == 0 && !c.isModifierBlock(field, counted) {
			c.resolveKeys(field, counted)
		}
	}

	for field, counted := range c.tallies {
		switch {
		case c.isModifierBlock(field, counted):
			c.takeModifiers(field)
		case field.Value == "" && c.resolveValue(field, counted) == ValueTriggers:
			c.removeChains(field)
		}
	}

	for _, database := range c.gameSchema.Databases {
		delete(c.tallies, &database.Field)
	}

	for field, counted := range c.tallies {
		value := c.resolveValue(field, counted)
		database, isDatabase := c.gameSchema.Databases[value]
		isNamed := value == ValueLocalization || isDatabase && database.HasFiles()
		isDocScript := field.Source == SourceDocFile && (field.Value == ValueEffects || field.Value == ValueTriggers)
		switch {
		case isNamed && slices.Contains([]string{ValueKey, ValueText, ValueFields}, field.Value):
			// A source says the key takes a definition's key or a text, and counting of which
			// database. A key that a source gives a block of its own fields is written with a
			// plain value too: Value is what that names, and its Fields are what the block holds.
			field.Value = value
		case isDocScript && value == ValueNumber:
			// Europa Universalis V's doc files call the script value of ai_will_do an effect's
			// script, and that of ai_will_revoke a trigger.
			field.Value, field.Source = value, SourceVanilla
		}

		field.resolveValue(value, SourceVanilla)
		switch {
		case slices.Contains([]string{ValueTriggers, ValueEffects, ValueModifiers}, field.Value):
			field.PlainValue = c.resolvePlainValue(field, counted)
		case field.Value == ValueNumber && field.Source == SourceVanilla && counted.values > counted.numbers:
			// Its blocks work a number out, and a word given to it names no script value.
			field.PlainValue = cmp.Or(c.resolvePlainValue(field, counted), ValueKey)
		}
	}

	for key, effect := range c.effects {
		if trigger := c.triggers[key]; trigger != nil && c.tallies[effect] != nil {
			trigger.resolveValue(effect.Value, effect.Source)
			if trigger.Fields == nil {
				trigger.Fields = effect.Fields
			}
		}
	}
}

// resolveValue returns what a field's tally shows it is given, and "" where its writings disagree.
// A field whose every plain value is a number takes a number whatever its blocks hold: a block
// written for it works the number out, and the if written in one is no effect. So does a field
// whose blocks each work a number out, as a variable's value is, whatever its plain values are.
func (c *counter) resolveValue(field *Field, counted *tally) string {
	plainValue := c.resolvePlainValue(field, counted)
	switch {
	case plainValue == ValueNumber || counted.triggers == 0 && c.isNumberBlock(field):
		return ValueNumber
	case counted.triggers > 0 && counted.effects == 0:
		return ValueTriggers
	case counted.effects > 0 && counted.triggers == 0:
		return ValueEffects
	case plainValue != "":
		return plainValue
	case counted.fields > 0 && counted.triggers == 0 && counted.effects == 0:
		return ValueFields
	}

	return ""
}

// resolvePlainValue returns what a field's tally shows of its plain values alone, and "" where they
// disagree or there are none.
func (c *counter) resolvePlainValue(field *Field, counted *tally) string {
	switch {
	case counted.hasNumbers():
		return ValueNumber
	case counted.values > 0 && counted.booleans == counted.values:
		return ValueBoolean
	}

	return c.resolveDatabase(field, counted.valueNames)
}

// removeChains takes from a field whose block holds triggers the event targets that were counted as
// keys of its own: a trigger's block compares them.
func (c *counter) removeChains(field *Field) {
	maps.DeleteFunc(field.Fields, func(key string, own *Field) bool {
		return own.Source == SourceVanilla && c.isEventTarget(key) && c.triggers[key] == nil
	})
}

// hasNumbers reports whether the field is given plain values and each is a number.
func (t *tally) hasNumbers() bool {
	return t != nil && t.values > 0 && t.numbers == t.values
}

// isNumberBlock reports whether the keys of a field's own are those of a script value's block, one
// at least of them one that takes a number there, as add and multiply do, and none of those given
// other values alone. An every_vassal may stand among them, and in such a block adds for each.
func (c *counter) isNumberBlock(field *Field) bool {
	hasNumber := false
	for key, own := range field.Fields {
		known := c.scriptValues.Fields[key]
		isNumber := c.tallies[known].hasNumbers()
		counted := c.tallies[own]
		if known == nil || isNumber && counted != nil && counted.numbers == 0 && counted.values > 0 {
			return false
		}

		hasNumber = hasNumber || isNumber
	}

	return hasNumber
}

// listWrittenShared returns the fields that any block of triggers, of effects or of a script value
// may hold whose key vanilla writes, whatever block's field it is counted at.
func (c *counter) listWrittenShared() map[*Field]bool {
	writtenKeys, shared := map[string]bool{}, map[*Field]bool{}
	for field := range c.tallies {
		writtenKeys[field.Key] = true
	}

	for _, database := range []*Database{c.gameSchema.Databases[Triggers], c.gameSchema.Databases[Effects], c.scriptValues} {
		walkFields(database.Fields, func(field *Field) { shared[field] = writtenKeys[field.Key] })
	}

	return shared
}

// isModifierBlock reports whether a field no source has spoken of is given blocks of modifiers. One
// that holds modifiers alone shows it, and any other key is one the block takes beside them, as
// scale in a policy's country_modifier.
func (c *counter) isModifierBlock(field *Field, counted *tally) bool {
	return field.Value == "" && counted.values == 0 && counted.modifierBlocks > 0
}

// takeModifiers says a field's block holds modifiers. The modifiers written in it are no fields of
// the block's own, and what each is given there is counted at the modifier.
func (c *counter) takeModifiers(field *Field) {
	field.resolveValue(ValueModifiers, SourceVanilla)
	for key, own := range field.Fields {
		modifier, written := c.modifiers[key], c.tallies[own]
		if modifier != nil && written != nil {
			counted := c.buildTally(modifier)
			counted.values += written.values
			counted.numbers += written.numbers
			counted.booleans += written.booleans
		}
	}

	maps.DeleteFunc(field.Fields, func(key string, _ *Field) bool { return c.isModifier(key) })
}

// resolveDatabase returns the one database that the values given to a field name, of those every
// one of them is a definition of, and "" where none is left. Of several it is the one the field is
// named for. Where none of the values is a name it is only the one the field's whole key names: the
// numbers of provinces = { 10001 } are provinces, and those of age = 16 are none. A database the
// game's texts alone name is not one. Nor is one that another of them is taken as: where every
// value is a trait group the field takes a trait group, though each may be named in a trait's place
// too. Where each is a definition and a localization key too, the keys are those definitions'
// titles.
func (c *counter) resolveDatabase(field *Field, counted nameTally) string {
	databases := counted.databases
	if !counted.hasName {
		database, isShared := findNamedDatabase(c.named, field.Key)
		if database == nil || isShared || !slices.Contains(databases, database.Key) {
			return ""
		}

		return database.Key
	}

	named := slices.DeleteFunc(slices.Clone(databases), func(key string) bool {
		isTaken := func(other string) bool {
			database := c.gameSchema.Databases[other]

			return database != nil && database.TakenAs == key
		}
		database := c.gameSchema.Databases[key]

		return database == nil || database.TextOnly || slices.ContainsFunc(databases, isTaken)
	})
	switch {
	case len(named) == 1:
		return named[0]
	case len(named) == 0 && slices.Contains(databases, ValueLocalization):
		return ValueLocalization
	}

	return c.pickNamedDatabase(field, named)
}

// pickNamedDatabase returns the one of several databases that a field is named for, and "" where
// it is named for none. The field's key names it, as goods does, or the scope type the field leads
// to, as that of g: does. Either may have more before it: state_goods names goods.
func (c *counter) pickNamedDatabase(field *Field, databases []string) string {
	for _, name := range append([]string{strings.TrimSuffix(field.Key, ":")}, field.OutputScopes...) {
		for ending := name; ending != ""; _, ending, _ = strings.Cut(ending, "_") {
			database, isShared := findNamedDatabase(c.named, ending)
			if database != nil && !isShared && slices.Contains(databases, database.Key) {
				return database.Key
			}
		}
	}

	return ""
}

// resolveKeys gives a field the key of the one database that every key written in its blocks and
// every value alone there is a definition of, as traits is for random_traits_list, and marks each
// of those keys as made by a definition. A key a source declares is the block's own field and is
// not judged. A block of few keys and no value alone says nothing, since a few words may each name
// a definition by chance, and nor does a trigger's or an effect's, as gold. A key that is only
// localized names nothing.
func (c *counter) resolveKeys(field *Field, counted *tally) {
	// minKeys is the fewest keys of a field's blocks that are taken to name their database.
	const minKeys = 5

	named, names := counted.listedNames, 0
	var written []*Field
	for key, own := range field.Fields {
		if own.Source == SourceVanilla {
			written = append(written, own)
			named.databases = keepShared(named.databases, c.read.owners[key])
			if c.effects[key] == nil && c.triggers[key] == nil {
				names++
			}
		}
	}

	named.hasName = named.hasName || names >= minKeys
	database := c.resolveDatabase(field, named)
	if database == "" || len(written) > 0 && database == ValueLocalization {
		return
	}

	field.Keys = cmp.Or(field.Keys, database)
	for _, own := range written {
		own.Made = true
	}
}

// declareLists gives a database with files what the dumps declare of its definitions, for each
// list of the dumps that files define: the on actions, the custom localizations and the modifiers.
// The database is the one that every key of the list that a file defines is defined in: a
// localization of the key defines nothing. It takes the list's definitions, each with the scope
// type its script starts in. A modifier starts no script: every definition of its database is one
// instead, as the database's star key says.
func declareLists(gameSchema *Schema, read *vanilla) {
	isDatabase := func(key string) bool { return gameSchema.Databases[key] != nil }
	for _, list := range []string{OnActions, CustomLocalization, Modifiers} {
		declared := gameSchema.Databases[list]

		var defining []string
		for key := range declared.Definitions {
			if owners := read.owners[key]; slices.ContainsFunc(owners, isDatabase) {
				defining = keepShared(defining, owners)
			}
		}

		defining = slices.DeleteFunc(defining, func(key string) bool { return !isDatabase(key) })
		if len(defining) != 1 {
			continue
		}

		database := gameSchema.Databases[defining[0]]
		if list == Modifiers {
			database.Modifiers = append(database.Modifiers, KeyPlace)
		} else {
			database.Definitions = declared.Definitions
		}
	}
}

// placeholderName is a placeholder of the dumps' modifiers with its name, as $TERRAIN_TYPE$ is.
var placeholderName = regexp.MustCompile(`\$([A-Za-z0-9_]+)\$`)

// countStarKeys gives each database the star keys of the words the game makes from each of its
// definitions, beside those PMT's facts write. A word the dumps list among the triggers, the
// effects or the modifiers with a definition's key in it is one where the dumps list it for
// every definition of the database. A database of one definition is never counted, since any
// word with its key in it would be one. A modifier the dumps write with a placeholder is a star
// key of the placeholder's database. A placeholder with no row, and a row whose placeholder the
// dumps no longer write or that names no database, are reported with the stale facts. A row that
// names an empty value says the placeholder stands for no definition.
func countStarKeys(gameSchema *Schema, read *vanilla) {
	triggers := countKeyPlaces(read, maps.Keys(gameSchema.Databases[Triggers].Definitions))
	effects := countKeyPlaces(read, maps.Keys(gameSchema.Databases[Effects].Definitions))
	modifiers := countKeyPlaces(read, maps.Keys(gameSchema.Databases[Modifiers].Definitions))
	for key, database := range gameSchema.Databases {
		if definitions := len(read.definitions[key]); definitions > 1 {
			database.Triggers = addStarKeys(database.Triggers, triggers[key], definitions)
			database.Effects = addStarKeys(database.Effects, effects[key], definitions)
			database.Modifiers = addStarKeys(database.Modifiers, modifiers[key], definitions)
		}
	}

	isWritten := map[string]bool{}
	for _, modifier := range slices.Sorted(maps.Keys(gameSchema.Databases[Modifiers].Definitions)) {
		placeholder := placeholderName.FindStringSubmatch(modifier)
		if placeholder == nil {
			continue
		}

		isWritten[placeholder[1]] = true
		if database := gameSchema.Databases[gameSchema.Placeholders[placeholder[1]]]; database != nil {
			database.Modifiers = append(database.Modifiers, strings.Replace(modifier, placeholder[0], KeyPlace, 1))
		}
	}

	for _, name := range slices.Sorted(maps.Keys(isWritten)) {
		if _, hasFact := gameSchema.Placeholders[name]; !hasFact {
			gameSchema.StaleFacts = append(gameSchema.StaleFacts, "placeholder "+name+": it has no row")
		}
	}

	for _, name := range slices.Sorted(maps.Keys(gameSchema.Placeholders)) {
		named := gameSchema.Placeholders[name]
		switch {
		case !isWritten[name]:
			gameSchema.StaleFacts = append(gameSchema.StaleFacts, "placeholder "+name+": the dumps write it no longer")
		case gameSchema.Databases[named] == nil && !slices.Contains(gameSchema.EmptyValues, named):
			gameSchema.StaleFacts = append(gameSchema.StaleFacts, "placeholder "+name+": it names no database, "+named)
		}
	}
}

// addStarKeys returns a database's star keys with each counted one that every one of its
// definitions has, in the order of the star keys. counted is as countKeyPlaces gives it.
func addStarKeys(starKeys []string, counted map[string]int, definitions int) []string {
	for _, starKey := range slices.Sorted(maps.Keys(counted)) {
		if counted[starKey] >= definitions && !slices.Contains(starKeys, starKey) {
			starKeys = append(starKeys, starKey)
		}
	}

	return starKeys
}

// declareMade gives each list of the dumps the words that the definitions of vanilla make and the
// dumps leave out, so that a made word is looked up as a listed one is. A modifier the dumps write
// with a placeholder is made from each definition of the placeholder's database, as the dumps'
// own line says, and each definition of a database of modifiers is one. A definition that names its
// parent, as a scripted list names the list it is made from, makes each word of its star keys as
// the parent's word is: every_princely_state as every_country.
func declareMade(gameSchema *Schema, read *vanilla) {
	modifiers := gameSchema.Databases[Modifiers].Definitions
	for _, modifier := range slices.Sorted(maps.Keys(modifiers)) {
		placeholder := placeholderName.FindStringSubmatch(modifier)
		if placeholder == nil {
			continue
		}

		for definition := range read.definitions[gameSchema.Placeholders[placeholder[1]]] {
			declareKey(modifiers, strings.Replace(modifier, placeholder[0], definition, 1), modifiers[modifier])
		}
	}

	for key, database := range gameSchema.Databases {
		if !slices.Contains(database.Modifiers, KeyPlace) {
			continue
		}

		for definition := range read.definitions[key] {
			declareKey(modifiers, definition, &Field{Source: SourceVanilla})
		}
	}

	// parentKeys holds the key a definition names its parent under, by its database, for each
	// database whose definitions make triggers or effects.
	parentKeys := map[*Database]string{}
	for _, database := range gameSchema.Databases {
		for _, key := range slices.Sorted(maps.Keys(database.Fields)) {
			if database.Fields[key].Relation == RelationParent && len(database.Triggers)+len(database.Effects) > 0 {
				parentKeys[database] = key
			}
		}
	}

	triggers, effects := gameSchema.Databases[Triggers].Definitions, gameSchema.Databases[Effects].Definitions
	for _, script := range read.scripts {
		for _, statement := range slices.Sorted(maps.Keys(script.defined)) {
			database := script.defined[statement]
			parentKey, ok := parentKeys[database]
			if !ok {
				continue
			}

			parent, _ := script.tree.FindChildValue(statement, parentKey)
			key, _, _ := gameSchema.ReadKey(script.tree, statement, database, script.relativePath)
			for _, starKey := range database.Triggers {
				declareKey(triggers, database.FillStarKey(starKey, key), triggers[database.FillStarKey(starKey, parent)])
			}

			for _, starKey := range database.Effects {
				declareKey(effects, database.FillStarKey(starKey, key), effects[database.FillStarKey(starKey, parent)])
			}
		}
	}
}

// declareKey gives a list the key a definition makes, as a copy of the listed key it is made as.
// A key the list has is left, and so is one made as no listed key.
func declareKey(list map[string]*Field, key string, model *Field) {
	if model == nil || list[key] != nil {
		return
	}

	declared := *model
	declared.Key, declared.Made = key, true
	list[key] = &declared
}

// countStarts gives each field of a block's own that holds script the one scope type that every
// trigger and effect written in its blocks, before a change of scope, is supported in. It is the
// scope script starts in at the first such block down from a definition. Further down it is the
// scope of a block whose key leads to another without the dumps saying so: a scripted list's, as
// any_held_county, and a block an effect runs for what it made, as on_created. No field of a
// database whose definitions write their own scope is counted.
func (c *counter) countStarts() {
	isScoped := map[*Field]bool{}
	for _, database := range c.gameSchema.Databases {
		if database.ScopeField != "" {
			walkFields(database.Fields, func(field *Field) { isScoped[field] = true })
		}
	}

	for field, blocks := range c.blocks {
		isScript := field.Value == ValueTriggers || field.Value == ValueEffects || field.Value == ValueNumber
		if !isScript || field.OutputScopes != nil || isScoped[field] {
			continue
		}

		var scopes []string
		for _, written := range blocks {
			scopes = c.gameSchema.FilterScopes(scopes, written.tree, written.block)
		}

		if len(scopes) == 1 {
			field.OutputScopes = scopes
		}
	}
}

// FilterScopes returns, of the scope types script may start in, those each trigger and effect of
// one block is supported in. It is given nil for a start no block has filtered yet. It goes on into
// a block that holds script in the same scope: a logic word's, a numbered one's, and that of an
// effect or a trigger which leads to no other scope.
func (s *Schema) FilterScopes(scopes []string, tree *jomini.Tree, block int32) []string {
	effects, triggers := s.Databases[Effects].Definitions, s.Databases[Triggers].Definitions
	for child := range tree.Children(block) {
		statement := tree.Statements[child]
		key := tree.TextAt(statement.Key)
		listed := cmp.Or(effects[key], triggers[key])
		switch {
		case statement.Key.IsEmpty():
			continue
		case statement.KeyClass.IsNumberKey() || isLogic(listed):
		case listed == nil:
			continue
		default:
			if len(listed.Scopes) > 0 {
				scopes = keepShared(scopes, listed.Scopes)
			}

			isScript := slices.Contains([]string{ValueTriggers, ValueEffects, ""}, listed.Value)
			if !isScript || len(listed.OutputScopes) > 0 {
				continue
			}
		}

		if statement.IsBlock() {
			scopes = s.FilterScopes(scopes, tree, child)
		}
	}

	return scopes
}

// keepShared returns the members of a list that another has too. A nil list is one nothing has
// filtered yet, and takes the other's members.
func keepShared(kept, other []string) []string {
	if kept == nil {
		return append([]string{}, other...)
	}

	return slices.DeleteFunc(kept, func(member string) bool { return !slices.Contains(other, member) })
}

// countTitles gives each database the one localization key that names every definition of it, as
// trait_%s, where a definition has neither a title field nor its own key to name it. A key that is
// another with more after it, as trait_%s_desc, is set aside. PMT's facts write none where the key
// that is left is no title. A row of theirs is stale where its title key names no definition, and
// where it writes none and counting gives no key.
func countTitles(gameSchema *Schema, read *vanilla) {
	// noTitleKey is what PMT's facts write for a title key where the one counting gives is no
	// title.
	const noTitleKey = "none"

	held := countKeyPlaces(read, maps.Keys(read.definitions[ValueLocalization]))
	for key, database := range gameSchema.Databases {
		var every []string
		for titleKey, count := range held[key] {
			if read.untitled[key] && count >= len(read.definitions[key]) {
				every = append(every, titleKey)
			}
		}

		shortest := slices.DeleteFunc(slices.Clone(every), func(titleKey string) bool {
			return slices.ContainsFunc(every, func(other string) bool { return other != titleKey && strings.HasPrefix(titleKey, other) })
		})

		counted := ""
		if len(shortest) == 1 {
			counted = shortest[0]
		}

		switch written := database.TitleKey; {
		case written == "":
			database.TitleKey = counted
		case written == noTitleKey:
			database.TitleKey = ""
			if counted == "" {
				gameSchema.StaleFacts = append(gameSchema.StaleFacts, key+": its title key is none, and counting gives none")
			}
		case held[key][written] == 0:
			gameSchema.StaleFacts = append(gameSchema.StaleFacts, key+": no localization key is its title key, "+written)
		}
	}
}

// countKeyPlaces returns, by database, how many of its definitions each of the given keys with a
// definition's key in it names, written with KeyPlace where that key stands. A definition's key
// stands between underscores or dots, or at an end.
func countKeyPlaces(read *vanilla, keys iter.Seq[string]) map[string]map[string]int {
	held := map[string]map[string]int{}
	for key := range keys {
		for start := range len(key) {
			if start > 0 && key[start-1] != '_' && key[start-1] != '.' {
				continue
			}

			for end := start + 2; end <= len(key); end++ {
				if end < len(key) && key[end] != '_' && key[end] != '.' {
					continue
				}

				// An owner that defines no such key is one the definition is taken as.
				for _, database := range read.owners[key[start:end]] {
					if !read.definitions[database][key[start:end]] {
						continue
					}

					if held[database] == nil {
						held[database] = map[string]int{}
					}

					held[database][key[:start]+KeyPlace+key[end:]]++
				}
			}
		}
	}

	return held
}

// countIcons gives each database the path of its definitions' textures: the one folder that holds
// an image named for every definition, else a folder one of the game's defines names where the
// define's own name is the database's. An icon PMT's facts write that no definition has is stale.
func countIcons(gameSchema, facts *Schema, read *vanilla) {
	folders := map[string][]string{}
	for folder, names := range read.images {
		for name := range names {
			folders[name] = append(folders[name], folder)
		}
	}

	for key, definitions := range read.definitions {
		database := gameSchema.Databases[key]
		if database == nil {
			continue
		}

		if fact := facts.Databases[key]; fact != nil && fact.Icon != "" && !hasIcon(read, fact.Icon, definitions) {
			gameSchema.StaleFacts = append(gameSchema.StaleFacts, key+": no definition has its icon, "+fact.Icon)
		}

		var holding []string
		for definition := range definitions {
			holding = keepShared(holding, folders[strings.ToLower(definition)])
		}

		if len(holding) == 1 && database.Icon == "" {
			database.Icon = toIcon(read, holding[0])
		}
	}

	named := listNamedDatabases(gameSchema)
	for _, script := range read.scripts {
		if !strings.HasPrefix(script.relativePath, gameSchema.DefinesFolder+"/") {
			continue
		}

		for _, statement := range script.tree.Statements {
			folder := strings.TrimSuffix(strings.ToLower(script.tree.Unquoted(statement.Value)), "/")
			if folder == "" || read.images[folder] == nil {
				continue
			}

			// The define's name opens with the database's, as TRAIT_ICON_PATH does: the longest
			// opening that names one is taken.
			name := strings.ToLower(script.tree.TextAt(statement.Key))
			for opening := name; opening != ""; opening = opening[:max(strings.LastIndex(opening, "_"), 0)] {
				database, isShared := findNamedDatabase(named, opening)
				if database != nil && !isShared && database.Icon == "" {
					database.Icon = toIcon(read, folder)
				}

				if database != nil {
					break
				}
			}
		}
	}
}

// hasIcon reports whether an icon's path names an image for any of a database's definitions.
func hasIcon(read *vanilla, icon string, definitions map[string]bool) bool {
	folder, name := path.Split(strings.ToLower(icon))
	before, _, _ := strings.Cut(name, KeyPlace)
	for definition := range definitions {
		if _, ok := read.images[strings.TrimSuffix(folder, "/")][before+strings.ToLower(definition)]; ok {
			return true
		}
	}

	return false
}

// toIcon returns the path of the textures a folder holds, with the place of a definition's key.
// Its extension is that of the folder's first image by name.
func toIcon(read *vanilla, folder string) string {
	names := read.images[folder]

	return folder + "/" + KeyPlace + names[slices.Min(slices.Collect(maps.Keys(names)))]
}

// listNamedDatabases returns the databases that have files, by the word that names each: the name
// of its own folder, which two may share, as types, else its key. A database that sets up
// another's definitions is left out: a word names the definition, never its history or setup.
func listNamedDatabases(gameSchema *Schema) map[string][]*Database {
	named := map[string][]*Database{}
	for key, database := range gameSchema.Databases {
		if !database.HasFiles() || database.SetsUp != "" {
			continue
		}

		name := key
		if database.File == "" && database.hasOwnFiles() {
			name = path.Base(database.Folder)
		}

		named[name] = append(named[name], database)
	}

	return named
}

// findNamedDatabase returns a database that a word, its plural or its singular names, as trait
// names traits, else the word without _type, as estate_type names estates, and whether several
// databases share that name. It returns nil where none has it.
func findNamedDatabase(named map[string][]*Database, name string) (database *Database, isShared bool) {
	for _, base := range []string{name, strings.TrimSuffix(name, "_type"), strings.TrimSuffix(name, "s")} {
		for _, several := range []string{base, base + "s", base + "es", strings.TrimSuffix(base, "y") + "ies"} {
			for _, found := range named[several] {
				database, isShared = found, database != nil
			}
		}

		if database != nil {
			break
		}
	}

	return database, isShared
}
