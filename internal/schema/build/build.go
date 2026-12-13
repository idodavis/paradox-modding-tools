// Package build learns one game version's schema from an install. It reads the dumps the game
// writes of its own documentation, the doc files the install ships beside its script, and the
// game's own files, which it walks and counts to learn what no dump and no doc file says. It stands
// on schema, whose model it fills, and on walk, which reads the game's files. Every fact keeps the
// source that stated it, so what only the game's files show never accuses a mod, and where the
// build holds a fact back, the field says why.
//
// # Robustness
//
// Schema returns an error where a dump file's time or a doc file cannot be read, and where no
// script file of the install can be read. A dump file that cannot be read is left for the shipped
// backup to fill, and a script file that cannot be read is left out of the count. A doc file with
// no sentence and no comment, or a .txt file with more lines of script than of sentences, is data
// and no doc file.
package build

//go:generate go run ./gen ck3 vic3 eu5

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/schema"
	"paradox-modding-tools/internal/walk"
)

// Schema returns the schema of a game version from an install: its dumps, its doc files and its
// own files, which the mounts list, the game's alone. The version is the install's, as the
// workspace reads it. Where the install's dumps are missing or older than its last update, the
// digest's dumps of the version are taken, nil for none. Schema also returns the install's own
// dumps where the schema took them, else nil.
//
// It builds in this order: a database for each folder; what the rows say; the dumps; the doc
// files; the count of the game's own files; then the doc files' hover texts spread.
func Schema(
	installedGame game.Game, installFolder string, version game.Version, mounts *files.Mounts, digest *Dumps,
) (*schema.Schema, *Dumps, error) {
	dialect, ok := schema.LookupDialect(installedGame.ID)
	if !ok {
		return nil, nil, fmt.Errorf("no rules of the game %s", installedGame.ID)
	}

	gameSchema := &schema.Schema{
		Game: installedGame.ID, Version: version, Databases: map[string]*schema.Database{}, Callees: map[string][]string{},
		TypeDatabases: map[string]string{}, InlineDatabases: map[string]string{}, UnlistedDataCalls: map[string]bool{},
	}
	gameSchema.Setups = walk.ListSetups(dialect, mounts, parseFile)
	folders := listFolders(dialect, mounts.Files)
	declareDatabases(gameSchema, dialect, folders)
	declareFields(gameSchema)

	dumpFolders := installedGame.ListDumpFolders(installFolder)
	dumps, dumpsState, err := resolveDumps(dialect, dumpFolders, installFolder, version, digest)
	if err != nil {
		return nil, nil, err
	}

	gameSchema.Dumps = dumpsState
	declareDumps(gameSchema, dialect, dumps)
	if err := readDocFiles(gameSchema, dialect, installFolder, mounts.Files, folders); err != nil {
		return nil, nil, err
	}

	// the count reads the keys an effect and a trigger of one key share, and then adds to both, so
	// the two are joined before the count and again after it
	declareBoth(gameSchema)
	if err := countVanilla(gameSchema, dialect, mounts); err != nil {
		return nil, nil, err
	}

	declareBoth(gameSchema)
	spreadDescriptions(gameSchema)
	for _, database := range gameSchema.Databases {
		database.Keys = slices.Sorted(maps.Keys(database.Definitions))
	}

	if dumpsState.Holder != schema.DumpsInstall || dumpsState.Stale {
		dumps = nil
	}

	return gameSchema, dumps, nil
}

// parseFile reads a script file and parses it. Several workers call it at once.
func parseFile(path string) (*jomini.Tree, error) {
	text, err := files.ReadText(path)
	if err != nil {
		return nil, err
	}

	return jomini.Parse(text.Text), nil
}

// listFolders returns the folder of each database the game's files make: the folder each script
// file belongs to, and each folder or file a row declares that the install has.
func listFolders(dialect *schema.Dialect, list []files.File) []string {
	folders, present := map[string]bool{}, map[string]bool{}
	for _, file := range list {
		relativePath := file.PathBelowStage()
		for folder := relativePath; folder != "."; folder = path.Dir(folder) {
			present[folder] = true
		}

		if files.Classify(relativePath) == files.FormatScript {
			folders[findFolder(dialect, relativePath)] = true
		}
	}

	for _, declaration := range dialect.ListDeclarations() {
		if present[declaration.Folder] {
			folders[declaration.Folder] = true
		}
	}

	delete(folders, ".")

	return slices.Sorted(maps.Keys(folders))
}

// findFolder returns the folder of the database a script file belongs to: the file itself or a
// folder above it where a row declares one, else the file's own folder.
func findFolder(dialect *schema.Dialect, relativePath string) string {
	if _, ok := dialect.FindDeclaration(relativePath); ok {
		return relativePath
	}

	for folder := path.Dir(relativePath); folder != "."; folder = path.Dir(folder) {
		if _, ok := dialect.FindDeclaration(folder); ok {
			return folder
		}
	}

	return path.Dir(relativePath)
}

// fireTypes are the types of database whose definitions fire one another. A message fires when an
// effect sends it.
var fireTypes = []schema.DatabaseType{schema.TypeEvent, schema.TypeOnAction, schema.TypeDecision, schema.TypeMessage}

// declareDatabases makes a database for each folder and each nesting, for what GUI files declare,
// and for the events' namespaces. The start setups' folders make one database between them. It
// then names the database of each type the schema names, where exactly one has that type. Of
// several called databases of effects, or of script values, the first by name is taken.
func declareDatabases(gameSchema *schema.Schema, dialect *schema.Dialect, folders []string) {
	for _, folder := range folders {
		if slices.Contains(gameSchema.Setups, folder) {
			folder = schema.SetupFolder
		}

		declaration, _ := dialect.FindDeclaration(folder)
		declaration.Folder = folder
		declaration.Nestings = dialect.ListNestings(declaration)
		addDatabase(gameSchema, dialect, schema.ToDatabase(folder), declaration)
		addNested(gameSchema, dialect, declaration.Nestings)
	}

	names := []string{schema.GUIWidgetDatabase, schema.GUIWidgetTypes, schema.GUITextFormats, schema.GUITextIcons, schema.EventNamespaces}
	for _, declaringKey := range schema.ListGUIDeclaringKeys() {
		names = append(names, schema.GUIDatabasePrefix+declaringKey)
	}

	for _, name := range names {
		declaration, _ := dialect.LookupDeclaration(name)
		addDatabase(gameSchema, dialect, name, declaration)
	}

	typed := map[schema.DatabaseType][]string{}
	for name, database := range gameSchema.Databases {
		typed[database.Declaration.DatabaseType] = append(typed[database.Declaration.DatabaseType], name)
		isCalled, shape := len(database.Declaration.Callers) > 0, database.Declaration.Shape
		switch {
		case isCalled && shape == schema.ShapeEffects && (gameSchema.Effects == "" || name < gameSchema.Effects):
			gameSchema.Effects = name
		case isCalled && shape == schema.ShapeValue && (gameSchema.Values == "" || name < gameSchema.Values):
			gameSchema.Values = name
		}
	}

	findOnly := func(databaseType schema.DatabaseType) string {
		if len(typed[databaseType]) == 1 {
			return typed[databaseType][0]
		}

		return ""
	}
	gameSchema.Events, gameSchema.Messages, gameSchema.Lists = findOnly(schema.TypeEvent), findOnly(schema.TypeMessage), findOnly(schema.TypeList)
	gameSchema.Concepts, gameSchema.ModifierTypes = findOnly(schema.TypeConcept), findOnly(schema.TypeModifier)
	gameSchema.OnActions = findOnly(schema.TypeOnAction)
	for _, databaseType := range fireTypes {
		gameSchema.FireDatabases = append(gameSchema.FireDatabases, typed[databaseType]...)
	}

	slices.Sort(gameSchema.FireDatabases)
	gameSchema.DeclareWidgets(slices.Concat(schema.ListBuiltinWidgets(), dialect.UndeclaredWidgets))
	for _, name := range schema.ListCalledDatabases() {
		if database := gameSchema.Databases[name]; database != nil {
			for _, caller := range database.Declaration.Callers {
				gameSchema.Callees[caller] = append(gameSchema.Callees[caller], name)
			}
		}
	}
}

// addDatabase adds a database from its declaration, unless the schema has one of the name. It
// files the database under the words of its name, so "government type" finds governments, unless
// its definitions are named after another database's. Of two databases of the same words the
// top-level one keeps them, as buildings over domiciles/buildings, and neither does where neither
// is.
func addDatabase(gameSchema *schema.Schema, dialect *schema.Dialect, name string, declaration schema.Declaration) {
	if gameSchema.Databases[name] != nil {
		return
	}

	declaration.References = slices.DeleteFunc(slices.Clone(declaration.References), func(reference schema.KeyReference) bool {
		return !dialect.Matches(reference.Games)
	})
	declaration.Fields = slices.DeleteFunc(slices.Clone(declaration.Fields), func(field schema.DatabaseField) bool {
		return !dialect.Matches(field.Games)
	})
	gameSchema.Databases[name] = &schema.Database{
		Name: name, Field: &schema.Field{}, Declaration: declaration, WinnerRule: dialect.ResolveWinnerRule(declaration, name),
	}

	for _, key := range declaration.DeclaringKeys {
		gameSchema.InlineDatabases[key] = name
	}

	if declaration.Target != "" {
		return
	}

	phrase, filed := schema.DescribeDefinition(name), name
	if earlier, ok := gameSchema.TypeDatabases[phrase]; ok && !isTopLevel(name) {
		filed = ""
		if earlier != "" && isTopLevel(earlier) {
			filed = earlier
		}
	}

	gameSchema.TypeDatabases[phrase] = filed
}

func isTopLevel(database string) bool {
	return !strings.ContainsAny(database, "/.")
}

// addNested adds the database of each nesting that has one of its own, and lists it in its parent
// database.
func addNested(gameSchema *schema.Schema, dialect *schema.Dialect, nestings []schema.Nesting) {
	for _, nesting := range nestings {
		if nesting.Database == "" {
			continue
		}

		name := nesting.JoinDatabase()
		declaration := schema.Declaration{
			DatabaseType: nesting.DatabaseType, Target: nesting.Target, Prefixes: nesting.Prefixes, Fields: nesting.Fields,
		}
		if nesting.WinnerRule.Pick != "" {
			declaration.WinnerRules = []schema.WinnerRule{nesting.WinnerRule}
		}

		addDatabase(gameSchema, dialect, name, declaration)
		if parent := gameSchema.Databases[schema.ToDatabase(nesting.Parent)]; parent != nil && !slices.Contains(parent.Nested, name) {
			parent.Nested = append(parent.Nested, name)
		}
	}
}

// declareFields gives each field a database's declaration lists what its row says. A row with no
// key path is about the definition's own block.
func declareFields(gameSchema *schema.Schema) {
	for _, database := range gameSchema.Databases {
		for _, databaseField := range database.Declaration.Fields {
			field := database.Field
			for key := range strings.SplitSeq(databaseField.KeyPath, "/") {
				if key != "" {
					field = field.BuildChild(key, schema.SourceRows)
				}
			}

			if databaseField.Keys != "" {
				field.Keys.Resolve(databaseField.Keys, schema.SourceRows)
			}

			field.Weighted = databaseField.Weighted
			field.Description.Resolve(databaseField.Description, schema.SourceRows)
			if databaseField.Shape != "" {
				field.Shape.Resolve(databaseField.Shape, schema.SourceRows)
			}
		}
	}
}
