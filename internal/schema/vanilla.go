package schema

import (
	"cmp"
	"maps"
	"path"
	"slices"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loc"
)

// Vanilla is the files of the game's own roots. They are read once: each script file parsed, the
// keys of the base language's localization listed and the images named. Counting then says of a
// key only what every writing of it agrees on, never what most do.

// A script is one script file of vanilla, parsed, with the database its top statements define in.
type script struct {
	tree     *jomini.Tree
	database *Database
}

// vanilla is what one read of the game's own files holds for the counts.
type vanilla struct {
	scripts []script

	// definitions holds the keys the files of each database define, by the database's key, and
	// owners the databases that define each key. A localization key of the base language is a
	// definition of ValueLocalization.
	definitions map[string]map[string]bool
	owners      map[string][]string

	// images holds the extension of each image, by its folder below a stage and its name without
	// the extension, all in lower case.
	images map[string]map[string]string
}

// readVanilla reads the game's own files, and gives the schema the database of each folder that
// holds script files. A file that cannot be read is passed over.
func readVanilla(gameSchema, facts *Schema, list []files.File) *vanilla {
	trees, keys := make([]*jomini.Tree, len(list)), make([][]string, len(list))
	files.Each(len(list), func(_, position int) {
		file := list[position]
		language, _ := loc.FindSuffixLanguage(file.Path)
		isBase := file.Format == files.FormatLocalization && language == loc.BaseLanguage
		if file.Format != files.FormatScript && !isBase {
			return
		}

		text, err := files.ReadText(file.Path)
		if err != nil {
			return
		}

		if !isBase {
			trees[position] = jomini.Parse(text.Text)

			return
		}

		_, localizations, _ := loc.Parse(text.Text, file.Path)
		for _, localization := range localizations {
			keys[position] = append(keys[position], localization.Key)
		}
	})

	read := &vanilla{definitions: map[string]map[string]bool{}, owners: map[string][]string{}, images: map[string]map[string]string{}}
	for position, file := range list {
		if file.Format == files.FormatImage {
			folder, name := path.Split(strings.ToLower(file.PathBelowStage()))
			folder, extension := strings.TrimSuffix(folder, "/"), path.Ext(name)
			if read.images[folder] == nil {
				read.images[folder] = map[string]string{}
			}

			read.images[folder][strings.TrimSuffix(name, extension)] = extension
		}

		for _, key := range keys[position] {
			read.define(ValueLocalization, key)
		}

		tree := trees[position]
		if tree == nil {
			continue
		}

		database := findDatabase(gameSchema, facts, file.PathBelowStage())
		if database == nil {
			continue
		}

		read.scripts = append(read.scripts, script{tree: tree, database: database})
		for top := range tree.Children(0) {
			if statement := tree.Statements[top]; isDefinition(statement) {
				read.define(database.Key, tree.TextAt(statement.Key))
			}
		}
	}

	return read
}

// isDefinition reports whether a top statement of a script file defines its key: one with a key
// that is no @constant.
func isDefinition(statement jomini.Statement) bool {
	return !statement.Key.IsEmpty() && statement.KeyClass != jomini.TokenConstant
}

// findDatabase returns the database a script file defines in. A folder or a file PMT's facts write
// is one database, with every folder below it, and any other file defines in the database of its
// own folder. A file in no folder, as the game's credits are, defines in none.
func findDatabase(gameSchema, facts *Schema, relativePath string) *Database {
	folder := path.Dir(relativePath)
	for above := relativePath; above != "."; above = path.Dir(above) {
		if _, ok := facts.Databases[above]; ok {
			folder = above

			break
		}
	}

	if folder == "." {
		return nil
	}

	database := gameSchema.buildDatabase(folder)
	database.Folder = folder

	return database
}

func (v *vanilla) define(database, key string) {
	if v.definitions[database] == nil {
		v.definitions[database] = map[string]bool{}
	}

	if !v.definitions[database][key] {
		v.definitions[database][key] = true
		v.owners[key] = append(v.owners[key], database)
	}
}

// countVanilla gives the schema what every writing in vanilla agrees on, where no other source has
// said it: what each field is given and what its block holds, the scope type script starts in, and
// the localization key and the texture that name every definition of a database. It lists the
// rows of PMT's facts that no longer hold.
func countVanilla(gameSchema, facts *Schema, read *vanilla) {
	if len(read.scripts) == 0 {
		return
	}

	c := &counter{
		gameSchema: gameSchema, read: read, scripted: map[string]string{}, tallies: map[*Field]*tally{},
		effects: gameSchema.buildDatabase(Effects).Definitions, triggers: gameSchema.buildDatabase(Triggers).Definitions,
		eventTargets: gameSchema.buildDatabase(EventTargets).Definitions,
	}

	for key, definitions := range read.definitions {
		database := gameSchema.Databases[key]
		if database == nil || !slices.Contains([]string{ValueTriggers, ValueEffects, ValueNumber}, database.Value) {
			continue
		}

		for definition := range definitions {
			c.scripted[definition] = database.Value
		}
	}

	for _, script := range read.scripts {
		for top := range script.tree.Children(0) {
			if script.tree.Statements[top].IsBlock() {
				c.countBlock(script.tree, top, &script.database.Field, cmp.Or(script.database.Value, ValueFields))
			}
		}
	}

	c.resolveValues()
	c.countStarts()
	countTitles(gameSchema, read)
	countIcons(gameSchema, facts, read)
	gameSchema.StaleFacts = append(gameSchema.StaleFacts, listStaleFacts(gameSchema, facts, func(field *Field) bool {
		return c.tallies[field] != nil
	})...)
}

// A counter counts what the script files of vanilla write at each field.
type counter struct {
	gameSchema *Schema
	read       *vanilla

	effects, triggers, eventTargets map[string]*Field

	// scripted holds what the block of each scripted definition holds, by its key: triggers,
	// effects, or a number for a script value.
	scripted map[string]string

	tallies map[*Field]*tally
}

// A tally is what the writings of one field show.
type tally struct {
	// triggers, effects and fields count the keys written in the field's blocks that only a
	// block of triggers, of effects or of the field's own keys holds.
	triggers, effects, fields int

	// values counts the plain values the field is given, and numbers and booleans those that are
	// each. databases are the databases every one of them is a definition of.
	values, numbers, booleans int
	databases                 []string
}

func (c *counter) buildTally(field *Field) *tally {
	counted, ok := c.tallies[field]
	if !ok {
		counted = &tally{}
		c.tallies[field] = counted
	}

	return counted
}

// countBlock counts each key written in one block at the block's field, and each block inside it
// in turn. holds is what the block holds as far as a source has said: its own fields, triggers,
// effects or modifiers, and "" where none has.
func (c *counter) countBlock(tree *jomini.Tree, block int32, field *Field, holds string) {
	counted := c.buildTally(field)
	for child := range tree.Children(block) {
		statement := tree.Statements[child]
		key := tree.TextAt(statement.Key)
		if c.isChain(statement, key) {
			// A chain's block holds what the block around it holds, in the scope it leads to.
			if statement.IsBlock() {
				c.countBlock(tree, child, field, holds)
			}

			continue
		}

		written := c.countKey(field, counted, statement, key, holds)
		switch {
		case written == nil:
		case !statement.IsBlock():
			c.countValue(written, tree, statement)
		case slices.Contains([]string{ValueTriggers, ValueEffects, ValueModifiers, ValueFields}, written.Value):
			c.countBlock(tree, child, written, written.Value)
		case holds == ValueTriggers || holds == ValueEffects:
			// A block no source has spoken of holds what the script around it holds.
			c.countBlock(tree, child, written, holds)
		default:
			c.countBlock(tree, child, written, "")
		}
	}
}

// isChain reports whether a key written in a block is a chain: one that is no plain word, as
// scope:actor and liege.primary_title are, or an event target that is no effect and no trigger.
func (c *counter) isChain(statement jomini.Statement, key string) bool {
	switch {
	case statement.Key.IsEmpty() || statement.KeyClass.IsNumberKey():
		return false
	case statement.KeyClass != jomini.TokenIdentifier:
		return true
	}

	return c.effects[key] == nil && c.triggers[key] == nil && c.eventTargets[strings.ToLower(key)] != nil
}

// countKey counts what one key written in a block shows of what the block holds, and returns the
// field the key's value or block is counted at. It returns nil for a key counted at none: a value
// alone, a modifier, and the key of a scripted trigger or effect. Where no source says what the
// block holds, a key the dumps list is counted as the effect or trigger it may be, since which it
// is cannot be told before the count is done.
func (c *counter) countKey(field *Field, counted *tally, statement jomini.Statement, key, holds string) *Field {
	effect, trigger := c.effects[key], c.triggers[key]
	switch {
	case statement.Key.IsEmpty() || holds == ValueModifiers && !statement.IsBlock():
		return nil
	case statement.KeyClass.IsNumberKey():
		return buildField(&field.Fields, jomini.NumberKey, SourceVanilla)
	case holds == ValueFields || holds == ValueModifiers:
		return buildField(&field.Fields, key, SourceVanilla)
	case isLogic(trigger) || isLogic(effect):
		return cmp.Or(effect, trigger)
	case effect != nil && trigger != nil && holds == ValueTriggers:
		return trigger
	case effect != nil && trigger != nil:
		return effect
	case trigger != nil:
		counted.triggers++

		return trigger
	case effect != nil:
		counted.effects++

		return effect
	case c.scripted[key] == ValueEffects:
		counted.effects++

		return nil
	case c.scripted[key] != "":
		counted.triggers++

		return nil
	}

	counted.fields++

	return buildField(&field.Fields, key, SourceVanilla)
}

// isLogic reports whether a definition is a logic word, as AND and limit are: a keyword PMT's facts
// give a phrase. One shows nothing of the block it is written in.
func isLogic(definition *Field) bool {
	return definition != nil && definition.Phrase != ""
}

// countValue counts the value one statement gives a field. A chain, a parameter and a text name
// no definition and are not counted.
func (c *counter) countValue(field *Field, tree *jomini.Tree, statement jomini.Statement) {
	value := tree.Unquoted(statement.Value)
	counted := c.buildTally(field)
	switch {
	case statement.ValueClass == jomini.TokenNumber || c.scripted[value] == ValueNumber:
		counted.numbers++
	case isBoolean(value):
		counted.booleans++
	case statement.ValueClass != jomini.TokenIdentifier && statement.ValueClass != jomini.TokenEventID:
		return
	}

	owners := c.read.owners[value]
	if counted.values++; counted.values == 1 {
		counted.databases = slices.Clone(owners)

		return
	}

	counted.databases = slices.DeleteFunc(counted.databases, func(database string) bool {
		return !slices.Contains(owners, database)
	})
}

// resolveValues gives each field vanilla writes what its tally shows, where no source has said it.
// A definition's own block is not judged: it holds the definition's fields unless a fact says
// otherwise. A key the dumps list as both an effect and a trigger was counted as one, and shares
// what was found.
func (c *counter) resolveValues() {
	for _, database := range c.gameSchema.Databases {
		delete(c.tallies, &database.Field)
	}

	for field, counted := range c.tallies {
		field.resolveValue(counted.resolve(), SourceVanilla)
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

// resolve returns what the tally shows its field is given, and "" where its writings disagree.
func (t *tally) resolve() string {
	switch {
	case t.triggers > 0 && t.effects == 0:
		return ValueTriggers
	case t.effects > 0 && t.triggers == 0:
		return ValueEffects
	case t.values > 0 && t.numbers == t.values:
		return ValueNumber
	case t.values > 0 && t.booleans == t.values:
		return ValueBoolean
	case len(t.databases) == 1:
		return t.databases[0]
	case t.fields > 0 && t.triggers == 0 && t.effects == 0:
		return ValueFields
	}

	return ""
}

// countStarts gives each field script starts in the one scope type that every trigger and effect
// written there, before a change of scope, is supported in. Script starts at the first block down
// from a definition that holds triggers or effects.
func (c *counter) countStarts() {
	starts := map[*Field][]string{}
	for _, script := range c.read.scripts {
		for top := range script.tree.Children(0) {
			if script.tree.Statements[top].IsBlock() {
				c.findStarts(script.tree, top, &script.database.Field, starts)
			}
		}
	}

	for field, scopes := range starts {
		if len(scopes) == 1 && field.OutputScopes == nil {
			field.OutputScopes = scopes
		}
	}
}

// findStarts walks down one block of a definition to each block script starts in, and narrows the
// scope types of its field there.
func (c *counter) findStarts(tree *jomini.Tree, block int32, field *Field, starts map[*Field][]string) {
	if field.Value == ValueTriggers || field.Value == ValueEffects {
		c.narrowStart(tree, block, field, starts)

		return
	}

	for child := range tree.Children(block) {
		statement := tree.Statements[child]
		key := tree.TextAt(statement.Key)
		if statement.KeyClass.IsNumberKey() {
			key = jomini.NumberKey
		}

		if own := field.Fields[key]; own != nil && statement.IsBlock() {
			c.findStarts(tree, child, own, starts)
		}
	}
}

// narrowStart keeps, of the scope types a start may be, those each trigger and effect of one block
// is supported in. It goes on into a block that holds script in the same scope: a logic word's, a
// numbered one's, and that of an effect or a trigger which leads to no one scope type.
func (c *counter) narrowStart(tree *jomini.Tree, block int32, start *Field, starts map[*Field][]string) {
	for child := range tree.Children(block) {
		statement := tree.Statements[child]
		key := tree.TextAt(statement.Key)
		listed := cmp.Or(c.effects[key], c.triggers[key])
		switch {
		case statement.Key.IsEmpty():
			continue
		case statement.KeyClass.IsNumberKey() || isLogic(listed):
		case listed == nil:
			continue
		default:
			if scopes, isNarrowed := starts[start]; !isNarrowed && len(listed.Scopes) > 0 {
				starts[start] = slices.Clone(listed.Scopes)
			} else if len(listed.Scopes) > 0 {
				starts[start] = slices.DeleteFunc(scopes, func(scope string) bool { return !slices.Contains(listed.Scopes, scope) })
			}

			isScript := slices.Contains([]string{ValueTriggers, ValueEffects, ""}, listed.Value)
			if !isScript || len(listed.OutputScopes) == 1 {
				continue
			}
		}

		if statement.IsBlock() {
			c.narrowStart(tree, child, start, starts)
		}
	}
}

// keyPlace is where a definition's key stands in a localization key or a texture's path that
// names it, as in trait_%s.
const keyPlace = "%s"

// countTitles gives each database the one localization key that names every definition of it, as
// trait_%s, where a definition has neither a title field nor its own key to name it. A key that is
// another with more after it, as trait_%s_desc, is set aside. PMT's facts write none where the key
// that is left is no title. A row of theirs is stale where its title key names no definition, and
// where it writes none and counting gives no key.
func countTitles(gameSchema *Schema, read *vanilla) {
	// untitled holds the databases with a definition that neither its title field nor its own key
	// names.
	localized, untitled := read.definitions[ValueLocalization], map[string]bool{}
	for _, script := range read.scripts {
		for top := range script.tree.Children(0) {
			if !isDefinition(script.tree.Statements[top]) {
				continue
			}

			isTitled := localized[script.tree.TextAt(script.tree.Statements[top].Key)]
			for _, field := range gameSchema.TitleFields {
				title, _ := script.tree.FindChildValue(top, field)
				isTitled = isTitled || localized[title]
			}

			untitled[script.database.Key] = untitled[script.database.Key] || !isTitled
		}
	}

	// noTitleKey is what PMT's facts write for a title key where the one counting gives is no
	// title.
	const noTitleKey = "none"

	held := countKeyPlaces(read)
	for key, database := range gameSchema.Databases {
		var every []string
		for titleKey, count := range held[key] {
			if untitled[key] && count >= len(read.definitions[key]) {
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

// countKeyPlaces returns, by database, how many of its definitions each localization key with a
// definition's key in it names, written with keyPlace where that key stands. A definition's key
// stands between underscores or dots, or at an end.
func countKeyPlaces(read *vanilla) map[string]map[string]int {
	held := map[string]map[string]int{}
	for key := range read.definitions[ValueLocalization] {
		for start := range len(key) {
			if start > 0 && key[start-1] != '_' && key[start-1] != '.' {
				continue
			}

			for end := start + 2; end <= len(key); end++ {
				if end < len(key) && key[end] != '_' && key[end] != '.' {
					continue
				}

				for _, database := range read.owners[key[start:end]] {
					if held[database] == nil {
						held[database] = map[string]int{}
					}

					held[database][key[:start]+keyPlace+key[end:]]++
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
		for position, definition := range slices.Sorted(maps.Keys(definitions)) {
			named := folders[strings.ToLower(definition)]
			if position == 0 {
				holding = slices.Clone(named)
			}

			holding = slices.DeleteFunc(holding, func(folder string) bool { return !slices.Contains(named, folder) })
		}

		if len(holding) == 1 && database.Icon == "" {
			database.Icon = toIcon(read, holding[0])
		}
	}

	named := listNamedDatabases(gameSchema)
	for _, script := range read.scripts {
		if script.database.Key != gameSchema.DefinesFolder {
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
	before, _, _ := strings.Cut(name, keyPlace)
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

	return folder + "/" + keyPlace + names[slices.Min(slices.Collect(maps.Keys(names)))]
}

// listNamedDatabases returns the databases of a folder, by the folder's last part.
func listNamedDatabases(gameSchema *Schema) map[string][]*Database {
	named := map[string][]*Database{}
	for _, database := range gameSchema.Databases {
		if database.Folder != "" {
			named[path.Base(database.Folder)] = append(named[path.Base(database.Folder)], database)
		}
	}

	return named
}

// findNamedDatabase returns a database whose folder's last part is a name or its plural, as trait
// names common/traits, and whether several databases share that last part. It returns nil where
// none has it.
func findNamedDatabase(named map[string][]*Database, name string) (database *Database, isShared bool) {
	for _, plural := range []string{name, name + "s", name + "es", strings.TrimSuffix(name, "y") + "ies"} {
		for _, found := range named[plural] {
			database, isShared = found, database != nil
		}
	}

	return database, isShared
}
