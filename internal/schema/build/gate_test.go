package build

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/schema"
	"paradox-modding-tools/internal/walk"
)

// TestSchema_Installs builds the model of each install that PMT_TEST_INSTALL_CK3, _VIC3 and _EU5
// name, and holds PMT's rows against its dumps and its files. It fails on a difference the list in
// testdata/differences.tsv does not allow, and on a line of the list that no longer differs. It
// logs how much each cause holds back and how many keys no source explains, and where
// PMT_TEST_DUMP_DIR names a folder it writes both out there.
func TestSchema_Installs(t *testing.T) {
	allowed := readAllowedDifferences(t)
	for _, id := range []game.ID{game.CK3, game.Vic3, game.EU5} {
		t.Run(string(id), func(t *testing.T) {
			variable := "PMT_TEST_INSTALL_" + strings.ToUpper(string(id))
			installFolder := os.Getenv(variable)
			if testing.Short() || installFolder == "" {
				t.Skipf("%s is not set", variable)
			}

			installedGame, _ := game.LookupGame(id)
			dialect, _ := schema.LookupDialect(id)
			built, mounts := buildRealInstall(t, installedGame, installFolder)
			surveyed := surveyInstall(built, mounts)
			differences := listDifferences(built, dialect, mounts, surveyed)
			for _, difference := range differences {
				if _, ok := allowed[id][difference]; !ok {
					t.Errorf("%s: the game differs from PMT's rows, and testdata/differences.tsv does not allow it", difference)
				}
			}

			for _, difference := range slices.Sorted(maps.Keys(allowed[id])) {
				if !slices.Contains(differences, difference) {
					t.Errorf("%s: testdata/differences.tsv allows it, and the game no longer differs", difference)
				}
			}

			causeLines := listCauseLines(built, surveyed)
			unexplained := listUnexplainedKeys(built)
			t.Logf("%d keys no source explains; what each cause holds back, most first:\n%s", len(unexplained),
				strings.Join(causeLines, "\n"))
			if folder := os.Getenv("PMT_TEST_DUMP_DIR"); folder != "" {
				writeLines(t, filepath.Join(folder, string(id)+"-causes.tsv"), causeLines)
				writeLines(t, filepath.Join(folder, string(id)+"-unexplained.tsv"), unexplained)
				writeLines(t, filepath.Join(folder, string(id)+"-differences.tsv"), differences)
			}
		})
	}
}

// buildRealInstall builds the schema of a real install, and returns it with the install's mounts.
func buildRealInstall(t *testing.T, installedGame game.Game, installFolder string) (*schema.Schema, *files.Mounts) {
	t.Helper()

	roots, err := installedGame.ListInstallRoots(installFolder)
	if err != nil {
		t.Fatalf("list the install's roots: %v", err)
	}

	mounts, err := files.Mount(roots)
	if err != nil {
		t.Fatalf("mount the install: %v", err)
	}

	start := time.Now()
	built, _, err := Schema(installedGame, installFolder, installedGame.ReadVersion(installFolder), mounts, nil)
	if err != nil {
		t.Fatalf("Schema() returned an error: %v", err)
	}

	t.Logf("%d files built in %s: %d databases", len(mounts.Files), time.Since(start).Round(time.Millisecond),
		len(built.Databases))

	return built, mounts
}

// A keyPathRow is one row of PMT's tables that names a key path in the definitions of a database.
type keyPathRow struct {
	// difference is what is reported where no statement of the game's files fits the row.
	difference string

	// database is "" for a key a GUI file's widgets write at any depth.
	database string
	keyPath  string

	// spelledKey is a relation's key with %s for its target's, which the key path's block holds.
	spelledKey string
}

// fits reports whether a statement, with the keys from its definition down to its own, fits the
// row.
func (r keyPathRow) fits(context *walk.Context, keys []string) bool {
	if r.spelledKey != "" {
		_, ok := schema.RelationRow{SpelledKey: r.spelledKey}.MatchSpelledKey(context.Key)

		return ok && jomini.MatchKeyPath(r.keyPath, context.Keys)
	}

	return jomini.MatchKeyPath(r.keyPath, keys)
}

// listKeyPathRows returns the rows of the game that name key paths, by their database: the keys
// of the declarations, of the pictures, the relations and the firings.
func listKeyPathRows(built *schema.Schema, dialect *schema.Dialect) map[string][]keyPathRow {
	keyPathRows := map[string][]keyPathRow{}
	add := func(term, database, keyPath, spelledKey string) {
		difference := strings.TrimSpace(fmt.Sprintf("%s %s %s %s", term, database, keyPath, spelledKey))
		if database == schema.GUIWidgetDatabase {
			database, keyPath = "", "**/"+keyPath
		}

		keyPathRows[database] = append(keyPathRows[database], keyPathRow{difference, database, keyPath, spelledKey})
	}

	for name, database := range built.Databases {
		for _, reference := range database.Declaration.References {
			add("reference", name, reference.KeyPath, "")
		}

		for _, field := range database.Declaration.Fields {
			if field.KeyPath != "" {
				add("field", name, field.KeyPath, "")
			}
		}

		for _, pictureRow := range dialect.ListDefinitionPictures(name) {
			if pictureRow.Database == name && pictureRow.Key != "" {
				add("picture", name, pictureRow.Key, "")
			}
		}
	}

	for _, relationRow := range dialect.ListRelationRows() {
		if relationRow.KeyPath != "" {
			add("relation", relationRow.Database, relationRow.KeyPath, relationRow.SpelledKey)
		}
	}

	for database, references := range dialect.ListFiringFields() {
		for _, reference := range references {
			add("firing", database, reference.KeyPath, "")
		}
	}

	return keyPathRows
}

// A survey is what one walk over every file of an install found.
type survey struct {
	// keys are the keys and the tags the files write, in lower case, and prefixes the words written
	// before a key's colon.
	keys     map[string]bool
	prefixes map[string]bool

	// defined are the databases a file defines a key of, and fitted the key path rows some
	// statement fits, by their difference.
	defined map[string]bool
	fitted  map[string]bool

	// statements and references count, by cause, the statements and the references it holds back.
	statements map[schema.UnknownCause]int
	references map[schema.UnknownCause]int
}

// surveyInstall walks every file of an install, on several workers.
func surveyInstall(built *schema.Schema, mounts *files.Mounts) survey {
	dialect, _ := schema.LookupDialect(built.Game)
	keyPathRows := listKeyPathRows(built, dialect)
	surveys := make([]survey, files.Workers)
	for worker := range surveys {
		surveys[worker] = survey{
			keys: map[string]bool{}, prefixes: map[string]bool{}, defined: map[string]bool{}, fitted: map[string]bool{},
			statements: map[schema.UnknownCause]int{}, references: map[schema.UnknownCause]int{},
		}
	}

	contexts := make([][]walk.Context, files.Workers)
	files.Each(len(mounts.Files), func(worker, position int) {
		file := mounts.Files[position]
		switch {
		case file.Format == files.FormatLocalization:
			surveys[worker].surveyLocalizations(built, file)
		case file.Format.IsScript():
			contexts[worker] = surveys[worker].surveyFile(built, keyPathRows, file, contexts[worker])
		}
	})

	for _, other := range surveys[1:] {
		maps.Copy(surveys[0].keys, other.keys)
		maps.Copy(surveys[0].prefixes, other.prefixes)
		maps.Copy(surveys[0].defined, other.defined)
		maps.Copy(surveys[0].fitted, other.fitted)
		for cause, count := range other.statements {
			surveys[0].statements[cause] += count
		}

		for cause, count := range other.references {
			surveys[0].references[cause] += count
		}
	}

	return surveys[0]
}

// surveyFile walks one script file. A file that cannot be read is passed over, as the build
// passes over it.
func (s survey) surveyFile(
	built *schema.Schema, keyPathRows map[string][]keyPathRow, file files.File, contexts []walk.Context,
) []walk.Context {
	tree, err := parseFile(file.Path)
	if err != nil {
		return contexts
	}

	contexts, _ = walk.Walk(built, tree, file, nil, contexts)
	for position := range contexts {
		context, current := &contexts[position], tree.Statements[position]
		if key := tree.Unquoted(current.Key); key != "" {
			s.keys[strings.ToLower(key)] = true
			if prefix, _, ok := strings.Cut(key, ":"); ok {
				s.prefixes[prefix] = true
			}
		}

		// a widget type is often written as a block's tag, as hbox in type my_box = hbox { }
		if tag := tree.Unquoted(current.Tag); tag != "" {
			s.keys[strings.ToLower(tag)] = true
		}

		if context.Defines && context.Copy != nil {
			s.defined[context.Copy.Database] = true
		}

		s.countCauses(context.Cause, context.References)
		fitting := keyPathRows[context.Database]
		if file.Format == files.FormatGUI {
			fitting = slices.Concat(fitting, keyPathRows[""])
		}

		var keys []string
		for _, keyPathRow := range fitting {
			if keys == nil {
				keys = append(slices.Clone(context.Keys), context.Key)
			}

			if !s.fitted[keyPathRow.difference] && keyPathRow.fits(context, keys) {
				s.fitted[keyPathRow.difference] = true
			}
		}
	}

	return contexts
}

// surveyLocalizations walks one localization file. A file that cannot be read is passed over.
func (s survey) surveyLocalizations(built *schema.Schema, file files.File) {
	text, err := files.ReadText(file.Path)
	if err != nil {
		return
	}

	_, localizations, _ := loc.Parse(text.Text, file.Path)
	for _, context := range walk.Localizations(built, localizations) {
		s.countCauses(context.Cause, context.References)
	}
}

func (s survey) countCauses(cause schema.UnknownCause, references []walk.Reference) {
	if cause != "" {
		s.statements[cause]++
	}

	for _, reference := range references {
		if reference.Cause != "" {
			s.references[reference.Cause]++
		}
	}
}

// listDifferences returns what PMT's rows name that the game does not have, sorted: a folder or
// file a declaration names, a key path no statement fits, a fixed word, a built-in widget, an
// entry mode or a data call's database the files never write, and a key of the dumps a row of this
// package names that the dumps do not list.
func listDifferences(built *schema.Schema, dialect *schema.Dialect, mounts *files.Mounts, surveyed survey) []string {
	var differences []string
	present := map[string]bool{}
	for _, file := range mounts.Files {
		for folder := file.PathBelowStage(); folder != "."; folder = path.Dir(folder) {
			present[folder] = true
		}
	}

	for _, declaration := range dialect.ListDeclarations() {
		if declaration.Folder != "" && !present[declaration.Folder] {
			differences = append(differences, "declaration "+declaration.Folder)
		}
	}

	for _, keyPathRows := range listKeyPathRows(built, dialect) {
		for _, keyPathRow := range keyPathRows {
			if !surveyed.fitted[keyPathRow.difference] {
				differences = append(differences, keyPathRow.difference)
			}
		}
	}

	for _, keyword := range dialect.ListKeywords() {
		_, isDumped := built.FindDefinition(keyword.Key)
		isLiteral := !strings.HasSuffix(keyword.Key, "*") && keyword.Key != schema.AnyKey && keyword.Key != jomini.NumberKey
		if isLiteral && !isDumped && !surveyed.keys[keyword.Key] {
			differences = append(differences, "keyword "+keyword.Key)
		}
	}

	for _, widget := range slices.Concat(schema.ListBuiltinWidgets(), dialect.UndeclaredWidgets) {
		if !surveyed.keys[widget] {
			differences = append(differences, "widget "+widget)
		}
	}

	for _, database := range schema.ListStepDatabases() {
		if !surveyed.defined[database] {
			differences = append(differences, "data call database "+database)
		}
	}

	for _, entryMode := range schema.ListEntryModes() {
		if dialect.TakesEntryModes && !surveyed.prefixes[entryMode.Prefix] {
			differences = append(differences, "entry mode "+entryMode.Prefix)
		}
	}

	differences = append(differences, listDumpsDifferences(built, dialect)...)
	slices.Sort(differences)

	return slices.Compact(differences)
}

// listDumpsDifferences returns the keys this package's rows name that the dumps do not list.
func listDumpsDifferences(built *schema.Schema, dialect *schema.Dialect) []string {
	isDumped := func(key string) bool {
		_, isEffect := built.LookupDefinition(schema.DumpEffects, key)
		_, isTrigger := built.LookupDefinition(schema.DumpTriggers, key)

		return isEffect || isTrigger
	}

	var differences []string
	for _, keyDatabase := range keyDatabases {
		if key, _, _ := strings.Cut(keyDatabase.KeyPath, "/"); dialect.Matches(keyDatabase.Games) && !isDumped(key) {
			differences = append(differences, "key database "+keyDatabase.KeyPath)
		}
	}

	for _, correction := range dumpCorrections {
		if dialect.Matches(correction.Games) && !isDumped(correction.Key) {
			differences = append(differences, "dump correction "+correction.Key)
		}
	}

	for _, key := range sharedKeys {
		_, isEffect := built.LookupDefinition(schema.DumpEffects, key)
		_, isTrigger := built.LookupDefinition(schema.DumpTriggers, key)
		if !isEffect || !isTrigger {
			differences = append(differences, "shared key "+key)
		}
	}

	return differences
}

// listCauseLines returns, for each cause, how many statements, references and facts it holds back,
// most first, as lines of a table.
func listCauseLines(built *schema.Schema, surveyed survey) []string {
	facts := map[schema.UnknownCause]int{}
	forEachField(built, func(field *schema.Field) {
		if field.Cause != "" {
			facts[field.Cause]++
		}
	})

	// no field carries it: the dumps' state says it, stale with no version
	if built.Dumps.Stale && built.Dumps.Version.String() == "" {
		facts[schema.CauseDumpsVersion]++
	}

	causes := schema.ListCauses()
	total := func(cause schema.UnknownCause) int {
		return surveyed.statements[cause] + surveyed.references[cause] + facts[cause]
	}
	slices.SortStableFunc(causes, func(first, second schema.UnknownCause) int { return cmp.Compare(total(second), total(first)) })

	lines := []string{"cause\tstatements\treferences\tfacts"}
	for _, cause := range causes {
		lines = append(lines, fmt.Sprintf("%s\t%d\t%d\t%d", cause, surveyed.statements[cause], surveyed.references[cause], facts[cause]))
	}

	return lines
}

// listUnexplainedKeys returns the keys no source explains, which only the game's own files write,
// as lines of the database or the definition, the key path and how often the files write it.
func listUnexplainedKeys(built *schema.Schema) []string {
	var lines []string
	for _, name := range slices.Sorted(maps.Keys(built.Databases)) {
		database := built.Databases[name]
		lines = append(lines, listVanillaFields(name, database.Field)...)
		for _, key := range slices.Sorted(maps.Keys(database.Definitions)) {
			if field := database.Definitions[key].Field; field != nil && slices.Contains(schema.ListDefinitionDatabases(), name) {
				lines = append(lines, listVanillaFields(name+" "+key, field)...)
			}
		}
	}

	return slices.Compact(lines)
}

// listVanillaFields returns a line for each field below a root that only the game's own files
// write.
func listVanillaFields(owner string, root *schema.Field) []string {
	var lines []string
	var walk func(keyPath string, field *schema.Field)
	walk = func(keyPath string, field *schema.Field) {
		for _, key := range slices.Sorted(maps.Keys(field.Children)) {
			child := field.Children[key]
			childPath := strings.TrimPrefix(keyPath+"/"+key, "/")
			if child.Source == schema.SourceVanilla {
				lines = append(lines, fmt.Sprintf("%s\t%s\t%d", owner, childPath, child.Vanilla.Count))
			}

			walk(childPath, child)
		}
	}
	walk("", root)

	return lines
}

// forEachField calls a function once for every field of the schema: the fields of each database's
// definitions, and those of each definition the schema knows.
func forEachField(built *schema.Schema, visit func(field *schema.Field)) {
	visited := map[*schema.Field]bool{}
	each := func(root *schema.Field) {
		if root == nil || visited[root] {
			return
		}

		visited[root] = true
		visit(root)
		schema.WalkField(root, func(_ string, field *schema.Field) { visit(field) })
	}
	for _, database := range built.Databases {
		each(database.Field)
		for _, definition := range database.Definitions {
			each(definition.Field)
			each(definition.Both)
		}
	}
}

// readAllowedDifferences reads testdata/differences.tsv: a line for each difference allowed, as
// the game, the difference and why it is allowed, with tabs between. A line that opens with # is a
// comment.
func readAllowedDifferences(t *testing.T) map[game.ID]map[string]string {
	t.Helper()

	content, err := os.ReadFile(filepath.Join("testdata", "differences.tsv"))
	if err != nil {
		t.Fatalf("read the differences allowed: %v", err)
	}

	allowed := map[game.ID]map[string]string{}
	for line := range strings.Lines(string(content)) {
		line = strings.TrimRight(line, "\r\n")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		columns := strings.Split(line, "\t")
		if len(columns) != 3 || columns[2] == "" {
			t.Fatalf("read the differences allowed: %q is not a game, a difference and a reason", line)
		}

		id := game.ID(columns[0])
		if allowed[id] == nil {
			allowed[id] = map[string]string{}
		}

		allowed[id][columns[1]] = columns[2]
	}

	return allowed
}

func writeLines(t *testing.T, path string, lines []string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
