package schema

import (
	"bytes"
	"encoding/gob"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/files"
)

const (
	briefDoc  = "x/_x.info"
	readmeDoc = "x/readme.txt"
)

func TestReadDumpsFixtures(t *testing.T) {
	for _, gameID := range []string{"ck3", "vic3", "eu5"} {
		dumps, err := ReadDumps([]string{filepath.Join("..", "..", "testdata", gameID, "docs")})
		if err != nil {
			t.Fatal(err)
		}

		hasEffect := slices.ContainsFunc(dumps.Symbols, func(sym DumpSymbol) bool {
			return sym.Declared == declaredEffect
		})
		if !hasEffect {
			t.Errorf("%s: no effect read", gameID)
		}
	}

	dumps, err := ReadDumps([]string{filepath.Join("..", "..", "testdata", "ck3", "docs")})
	if err != nil {
		t.Fatal(err)
	}

	lookup := func(name string) DumpSymbol {
		pos := slices.IndexFunc(dumps.Symbols, func(sym DumpSymbol) bool {
			return sym.Name == name
		})
		if pos < 0 {
			t.Fatalf("ck3: no symbol %s", name)
		}

		return dumps.Symbols[pos]
	}

	if root := lookup("root"); strings.Contains(root.Description, "Global Link") {
		t.Errorf("root: description = %q", root.Description)
	}

	if scope := lookup("scope"); !scope.Prefixed {
		t.Error("scope: Prefixed = false, want true")
	}

	if len(dumps.Scopes) == 0 {
		t.Error("ck3: len(Scopes) = 0, want > 0")
	}
}

func TestLoadShipped(t *testing.T) {
	for _, gameID := range []string{"ck3", "vic3", "eu5"} {
		dumps, ok := LoadShipped(gameID)
		if !ok || dumps == nil {
			t.Fatalf("LoadShipped(%q) = nil, false, want non-empty Dumps", gameID)
		}

		if len(dumps.Symbols) == 0 || len(dumps.DataTypes) == 0 {
			t.Errorf("LoadShipped(%q): %d symbols, %d data types", gameID, len(dumps.Symbols), len(dumps.DataTypes))
		}
	}
}

func TestParseDocFile(t *testing.T) {
	docs, _, err := newBuilder("ck3", "")
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name  string
		rel   string
		text  string
		key   string
		check func(*lang.Spec) bool
	}{
		{
			name: "brief_header",
			rel:  briefDoc,
			text: "# ### Brief: cooldown ( duration, optional )\n# How long until it can be taken again.\n# Default: 0\ncooldown = { days = 10 }\n",
			key:  "cooldown",
			check: func(field *lang.Spec) bool {
				return field.Required == lang.RequirementOptional &&
					field.Default == "" &&
					strings.Contains(field.Description, "How long")
			},
		},
		{
			name: "commented_template",
			rel:  readmeDoc,
			text: "#<advance ID> = {\n#\tage = <age>\t\t# Determines in which age this advance is available\n#}\n",
			key:  "age",
			check: func(field *lang.Spec) bool {
				return strings.HasPrefix(field.Description, "Determines")
			},
		},
		{
			name: "markdown_slash_bool",
			rel:  "x/x.md",
			text: "# Reference\nA building of a state.\n\nexample = {\n\tbuildable = yes/no # can this building be built? default yes\n}\n",
			key:  "buildable",
			check: func(field *lang.Spec) bool {
				return field.ValueKind == lang.ValueBool && field.Default == ""
			},
		},
		{
			name: "enum_list",
			rel:  briefDoc,
			text: "key = {\n\tcategory = common # the category\n}\n# Possible values:\n# - common (default)\n# - skilled\n",
			key:  "category",
			check: func(field *lang.Spec) bool {
				return slices.Equal(field.Enum, []string{"common", "skilled"}) &&
					field.Default == ""
			},
		},
		{
			name: "key_and_text",
			rel:  readmeDoc,
			text: "# fire_only_once: yes/no - whether the disaster can occur again\n",
			key:  "fire_only_once",
			check: func(field *lang.Spec) bool {
				return strings.Contains(field.Description, "occur again")
			},
		},
		{
			name: "comment_run_above",
			rel:  briefDoc,
			text: "key = {\n\t# full path to the icon. Required, an error is logged if missing\n\ticon = \"gfx/x.dds\"\n}\n",
			key:  "icon",
			check: func(field *lang.Spec) bool {
				return field.Required == lang.RequirementAlways &&
					field.ValueKind == lang.ValueString
			},
		},
		{
			name: "bullet_statement",
			rel:  readmeDoc,
			text: "# - always_add_demands = <yes/no> when set to yes the building needs full demand\n",
			key:  "always_add_demands",
			check: func(field *lang.Spec) bool {
				return field.ValueKind == lang.ValueBool &&
					strings.HasPrefix(field.Description, "when set to yes")
			},
		},
		{
			name: "number_key",
			rel:  briefDoc,
			text: "key = {\n\tranks = {\n\t\t1 = {\n\t\t\tmen_at_arms = x # the men at arms\n\t\t}\n\t}\n}\n",
			key:  "ranks/<number>/men_at_arms",
			check: func(field *lang.Spec) bool {
				return field.Description == "the men at arms"
			},
		},
		{
			name: "header_required_bool",
			rel:  briefDoc,
			text: "# ### Brief: can_only_start_via_script ( optional bool )\ncan_only_start_via_script = yes\n",
			key:  "can_only_start_via_script",
			check: func(field *lang.Spec) bool {
				return field.ValueKind == lang.ValueBool &&
					field.Required == lang.RequirementOptional
			},
		},
		{
			name: "underscored_doc_type",
			rel:  readmeDoc,
			text: "#\ttraded_quantity = fixed_point # how many units are moved\n",
			key:  "traded_quantity",
			check: func(field *lang.Spec) bool {
				return field.ValueKind == lang.ValueNumber
			},
		},
		{
			name: "placeholder_bullet",
			rel:  readmeDoc,
			text: "# - allow: <trigger> can the building be built (root = location)\n",
			key:  "allow",
			check: func(field *lang.Spec) bool {
				return field.Shape == lang.ShapeTriggers
			},
		},
		{
			name: "shape_opening_comment",
			rel:  briefDoc,
			text: "key = {\n\t# Effect is executed when the owner dies\n\t# root - active story cycle\n\ton_owner_death = {}\n}\n",
			key:  "on_owner_death",
			check: func(field *lang.Spec) bool {
				return field.Shape == lang.ShapeEffects
			},
		},
		{
			name: "nested_path",
			rel:  briefDoc,
			text: "key = {\n\tranks = {\n\t\tliege_modifier = { } # what the liege gets\n\t}\n}\n",
			key:  "ranks/liege_modifier",
			check: func(field *lang.Spec) bool {
				return field.Description == "what the liege gets"
			},
		},
		{
			name: "nested_header",
			rel:  briefDoc,
			text: "key = {\n\toption = {\n\t\t# ### Brief: weight ( int )\n\t\tweight = 1\n\t}\n}\n",
			key:  "option/weight",
			check: func(field *lang.Spec) bool {
				return field.ValueKind == lang.ValueNumber
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			reader, ok := docs.parseDocFile(test.text, test.rel, false)
			if !ok {
				t.Fatalf("parseDocFile(%q) = false, want true", test.rel)
			}

			if field := findField(reader.root, test.key); field == nil || !test.check(field) {
				t.Errorf("field(%q) = %+v", test.key, field)
			}
		})
	}
}

func TestParseDocFileOpeningAndDataRejection(t *testing.T) {
	docs, _, err := newBuilder("ck3", "")
	if err != nil {
		t.Fatal(err)
	}

	text := "# Reference\nA building of a state.\n\nexample = {\n\tgroup = x\n}\n"
	reader, ok := docs.parseDocFile(text, "x/x.md", false)
	if !ok || strings.Join(reader.opening, " ") != "A building of a state." {
		t.Fatalf("opening = %v, want [A building of a state.]", reader)
	}

	if _, ok := docs.parseDocFile("a = 1\nb = 2\nc = { d = 3 }\n", "x/00_example_templates.txt", false); ok {
		t.Error("parseDocFile accepted a plain script data file as a doc file")
	}
}

func TestBuildFixtureLearns(t *testing.T) {
	built, _ := buildFixture(t)
	if built.Events != "events" {
		t.Errorf("Events = %q, want %q", built.Events, "events")
	}

	documented := false
	if traits := built.Databases["traits"]; traits != nil && traits.Field != nil {
		for _, child := range traits.Field.Fields {
			if child.Source.Kind == facts.SourceDocs || child.Source.Kind == facts.SourceFacts {
				documented = true
			}
		}
	}

	if !documented {
		t.Error("traits: no documented keys")
	}
}

func TestBuildConfirmsComments(t *testing.T) {
	const doc = "anvil = {\n" +
		"\tpart = {\n" +
		"\t\tkept = <int> # Required.\n" +
		"\t\tleft_out = <int> # Required.\n" +
		"\t\tdefaulted = <int> # Required. Defaults to 1.\n" +
		"\t}\n" +
		"\trare = {\n" +
		"\t\tseldom = <int> # Required.\n" +
		"\t}\n" +
		"\tkept_words = oak/elm # Its wood.\n" +
		"\tother_words = oak/elm # Its wood.\n" +
		"\tunseen_words = oak/elm # Its wood.\n" +
		"}\n"
	part := "\tpart = {\n\t\tkept = 1\n\t\tleft_out = 1\n\t\tdefaulted = 1\n\t}\n"
	texts := map[string]string{
		"_anvils.info": doc,
		"00_anvils.txt": strings.Repeat("anvil = {\n"+part+"}\n", 5) +
			"bell = {\n\tpart = {\n\t\tkept = 1\n\t\tdefaulted = 1\n\t}\n\trare = {\n\t\tseldom = 1\n\t}\n" +
			"\tkept_words = oak\n\tother_words = ash\n}\n",
	}

	install := t.TempDir()
	if err := os.CopyFS(install, os.DirFS(filepath.Join("..", "..", "testdata", "ck3"))); err != nil {
		t.Fatalf("copying the fixture: %v", err)
	}

	folder := filepath.Join(install, game.ScriptRoot, "common", "anvils")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatalf("making a folder: %v", err)
	}

	for name, text := range texts {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o644); err != nil {
			t.Fatalf("writing %s: %v", name, err)
		}
	}

	row := game.LookupGame("ck3")
	built, _, err := Build("ck3", nil, nil, install, "", listInstall(t, row, install), parseFile)
	if err != nil {
		t.Fatalf("Build() returned an error: %v", err)
	}

	type claim struct {
		Required lang.Requirement
		Enum     string
		OpenRef  bool
	}

	tests := []struct {
		key  string
		want claim
	}{
		{key: "part/kept", want: claim{Required: lang.RequirementAlways}},
		{key: "part/left_out", want: claim{Required: lang.RequirementOptional}},
		{key: "part/defaulted", want: claim{Required: lang.RequirementOptional}},
		{key: "rare/seldom", want: claim{Required: lang.RequirementOptional}},
		{key: "kept_words", want: claim{Enum: "oak elm"}},
		{key: "other_words", want: claim{OpenRef: true}},
		{key: "unseen_words", want: claim{Enum: "oak elm", OpenRef: true}},
	}
	for _, test := range tests {
		field := findField(built.Databases["anvils"].Field, test.key)
		if field == nil {
			t.Fatalf("Build() has no field %s", test.key)
		}

		got := claim{Required: field.Required, Enum: strings.Join(field.Enum, " "), OpenRef: field.OpenRef}
		if got != test.want {
			t.Errorf("Build() field %s = %+v, want %+v", test.key, got, test.want)
		}
	}
}

func TestWalkEventsFixture(t *testing.T) {
	built, install := buildFixture(t)
	seen := walkFixture(t, built, install, "events/v_events.txt")
	if event := seen.find(t, "v.1", ""); !event.record.Defines || event.record.Definition.Database != "events" {
		t.Errorf("v.1: %+v", event.record)
	}

	trigger := seen.find(t, "trigger_event", "v.2")
	hasEventRef := slices.ContainsFunc(trigger.record.References, func(ref lang.Reference) bool {
		return ref.Database == "events" && ref.Name == "v.2"
	})
	if !hasEventRef {
		t.Errorf("trigger_event = v.2: %+v", trigger.record.References)
	}

	if county := seen.find(t, "capital_county", ""); county.record.Category != lang.CategoryEventTarget {
		t.Errorf("capital_county: %q", county.record.Category)
	}

	saved := seen.find(t, "save_scope_as", "target")
	if !saved.record.Defines || saved.record.Definition.Database != lang.SavedScopesDatabase {
		t.Errorf("save_scope_as = target: %+v", saved.record)
	}

	if branch := seen.find(t, "90", ""); branch.record.Category != lang.CategoryControlFlow {
		t.Errorf("random_list 90: %q", branch.record.Category)
	}

	formulaShape := resolveCountedShape(fieldTally{
		shapes: map[lang.Shape]int{lang.ShapeFormula: 2, lang.ShapeTriggers: 1},
	})
	if formulaShape != lang.ShapeFormula {
		t.Errorf("resolveCountedShape(formula+triggers) = %q, want %q", formulaShape, lang.ShapeFormula)
	}

	mixedShape := resolveCountedShape(fieldTally{
		shapes: map[lang.Shape]int{lang.ShapeFields: 2, lang.ShapeTriggers: 1},
	})
	if mixedShape != lang.ShapeUnknown {
		t.Errorf("resolveCountedShape(fields+triggers) = %q, want %q", mixedShape, lang.ShapeUnknown)
	}
}

func TestWalkDiploChance(t *testing.T) {
	const text = "my_action = {\n\tdiplo_chance = {\n\t\tbase = -10\n\t\topinion = 0.2\n\t}\n}\n"
	file := game.File{
		Path:         filepath.Join(t.TempDir(), "t_interactions.txt"),
		RelativePath: "in_game/common/country_interactions/t_interactions.txt",
		Stage:        "in_game",
		Format:       game.FormatScript,
	}
	if err := os.WriteFile(file.Path, []byte(text), 0o644); err != nil {
		t.Fatalf("writing the script: %v", err)
	}

	install := filepath.Join("..", "..", "testdata", "eu5")
	listing := append(listInstall(t, game.LookupGame("eu5"), install), file)
	// The shipped dumps have the trigger opinion, and the fixture's do not.
	built, _, err := Build("eu5", nil, nil, install, "", listing, parseFile)
	if err != nil {
		t.Fatalf("Build() returned an error: %v", err)
	}

	tree := jomini.Parse(text)
	records, _ := built.Walk(tree, file, nil)
	for statement, record := range records[3:] {
		key := tree.Text(tree.Statements[statement+3].Key)
		if record.Category != lang.CategoryField || !record.Field.AcceptsValue(lang.ValueNumber) {
			t.Errorf("Walk() gives %s the category %q, want a field with a number", key, record.Category)
		}
	}
}

func TestBuildInstalls(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping real-install build in short mode")
	}

	for _, gameID := range []string{"ck3", "vic3", "eu5"} {
		t.Run(gameID, func(t *testing.T) {
			variable := "PMT_TEST_INSTALL_" + strings.ToUpper(gameID)
			install := os.Getenv(variable)
			if install == "" {
				t.Skipf("%s is not set", variable)
			}

			row := game.LookupGame(gameID)
			if row == nil {
				t.Fatalf("game.LookupGame(%q) = nil", gameID)
			}

			paths := listInstall(t, row, install)
			dumpFolders := row.FindDumpFolders(os.Getenv("PMT_TEST_DOCUMENTS"), install)
			start := time.Now()
			built, _, err := Build(gameID, dumpFolders, nil, install, "", paths, parseFile)
			if err != nil {
				t.Fatal(err)
			}

			elapsed := time.Since(start)
			symbols := len(built.Databases[lang.EffectsDatabase].Keys) +
				len(built.Databases[lang.TriggersDatabase].Keys) +
				len(built.Databases[lang.EventTargetsDatabase].Keys)
			if symbols == 0 {
				t.Fatal("no dump symbols loaded")
			}

			sources := make(map[facts.SourceKind]int)
			(&builder{Schema: built}).walkFields(func(field *lang.Spec, _ bool) {
				sources[field.Source.Kind]++
			})

			t.Logf("%d files in %s: %d databases, %d symbols, %d scripted definitions",
				len(paths), elapsed.Round(time.Millisecond), len(built.Databases),
				symbols, len(built.ScriptedCopies))
			t.Logf("fields by source: %d facts, %d dumps, %d docs, %d counted",
				sources[facts.SourceFacts], sources[facts.SourceDumps],
				sources[facts.SourceDocs], sources[facts.SourceCounted])

			var cached bytes.Buffer
			if err := gob.NewEncoder(&cached).Encode(built); err != nil {
				t.Fatal(err)
			}

			t.Logf("cached: %d bytes", cached.Len())
		})
	}
}

type visit struct {
	key    string
	value  string
	record lang.Record
}

type recorder struct {
	visits []visit
}

func (r *recorder) find(t *testing.T, key, value string) visit {
	t.Helper()
	for _, seen := range r.visits {
		if seen.key == key && (value == "" || seen.value == value) {
			return seen
		}
	}

	t.Fatalf("no statement %s = %s", key, value)

	return visit{}
}

func parseFile(filePath string) (*jomini.Tree, error) {
	text, err := files.ReadText(filePath)

	return jomini.Parse(text.Text), err
}

func listInstall(t *testing.T, row *game.Game, install string) []game.File {
	t.Helper()
	roots, err := row.ListInstallRoots(install)
	if err != nil {
		t.Fatal(err)
	}

	var listing []game.File
	for _, root := range roots {
		list, err := game.Walk(root)
		if err != nil {
			t.Fatal(err)
		}

		listing = append(listing, list...)
	}

	return listing
}

func buildFixture(t *testing.T) (*lang.Schema, string) {
	t.Helper()
	install, err := filepath.Abs(filepath.Join("..", "..", "testdata", "ck3"))
	if err != nil {
		t.Fatal(err)
	}

	row := game.LookupGame("ck3")
	if row == nil {
		t.Fatal("game.LookupGame(ck3) = nil")
	}

	dumpFolders, paths := row.FindDumpFolders("", install), listInstall(t, row, install)
	built, _, err := Build("ck3", dumpFolders, nil, install, "", paths, parseFile)
	if err != nil {
		t.Fatal(err)
	}

	return built, install
}

func openFixture(t *testing.T, install, rel string) (*jomini.Tree, game.File) {
	t.Helper()
	fullPath := filepath.Join(install, game.ScriptRoot, filepath.FromSlash(rel))
	tree, err := parseFile(fullPath)
	if err != nil {
		t.Fatal(err)
	}

	return tree, game.File{
		Path:         fullPath,
		RelativePath: rel,
		Origin:       game.OriginVanilla,
		Format:       game.Classify(rel),
	}
}

func walkFixture(t *testing.T, built *lang.Schema, install, rel string) *recorder {
	t.Helper()
	tree, file := openFixture(t, install, rel)
	seen := &recorder{}
	records, _ := built.Walk(tree, file, nil)
	for stmt, rec := range records {
		if stmt == 0 && rec.Definition == nil {
			continue
		}

		current := tree.Statements[stmt]
		seen.visits = append(seen.visits, visit{
			key:    tree.Text(current.Key),
			value:  tree.Text(current.Value),
			record: rec,
		})
	}

	return seen
}

func findField(field *lang.Spec, keyPath string) *lang.Spec {
	for key := range strings.SplitSeq(keyPath, "/") {
		if field == nil {
			return nil
		}

		field = field.Fields[key]
	}

	return field
}
