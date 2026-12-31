package index

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/engine/schema"
	"paradox-modding-tools/internal/facts"
)

func TestScanFixtureIndexesFiles(t *testing.T) {
	_, scanned := scanFixture(t)

	folded := make(map[string]bool)
	for _, file := range scanned.Files {
		if folded[file.FoldedPath] {
			t.Errorf("%s is listed twice", file.Path)
		}

		folded[file.FoldedPath] = true
	}

	events := findFile(t, scanned, "events/v_events.txt")
	if count := scanned.CountDefinitions(events)["events"]; count < 2 {
		t.Errorf("events defined in events/v_events.txt = %d, want >= 2", count)
	}

	entries := scanned.ListLocalizations("v.1.t")
	if len(entries) != 1 || scanned.Text(entries[0]) != "Hello" {
		t.Errorf("localization v.1.t = %v", entries)
	}

	rows := findFile(t, scanned, "map_data/definition.csv")
	if scanned.CountDefinitions(rows)["province"] == 0 {
		t.Errorf("rows of map_data/definition.csv = %v", scanned.CountDefinitions(rows))
	}
}

func TestResolveReferenceFindsDefinition(t *testing.T) {
	built, scanned := scanFixture(t)

	for _, database := range []string{"events", ""} {
		sites := scanned.Resolve(built, lang.Reference{Database: database, Name: "v.2"})
		if len(sites) != 1 || scanned.File(sites[0]).RelativePath != "events/v_events.txt" {
			t.Errorf("Resolve(v.2 in %q) = %v", database, sites)
		}
	}

	if sites := scanned.Resolve(built, lang.Reference{Database: "events", Name: "v.404"}); len(sites) != 0 {
		t.Errorf("Resolve(v.404) = %v, want empty", sites)
	}
}

func TestListReferencesToFindsReferences(t *testing.T) {
	built, scanned := scanFixture(t)

	refs := scanned.ListReferencesTo(built, "events", "v.2")
	if len(refs) < 3 {
		t.Fatalf("ListReferencesTo(events, v.2) = %v, want >= 3", refs)
	}

	for _, refSite := range refs {
		if parent, ok := scanned.FindDefinition(refSite); !ok || scanned.Occurrence(parent).Role != RoleDefines {
			t.Errorf("reference %v sits inside %v", refSite, parent)
		}
	}
}

func TestLoadIndexLoadsSavedIndexEqual(t *testing.T) {
	built, scanned := scanFixture(t)

	cachePath := filepath.Join(t.TempDir(), "ck3", "index.gob")
	if err := scanned.Save(cachePath); err != nil {
		t.Fatal(err)
	}

	loaded, ok := LoadIndex(cachePath)
	if !ok {
		t.Fatal("LoadIndex returned false")
	}

	if !slices.Equal(loaded.Files, scanned.Files) ||
		!slices.Equal(loaded.Databases.Texts, scanned.Databases.Texts) ||
		!slices.Equal(loaded.Names.Texts, scanned.Names.Texts) {
		t.Error("files or tables differ after LoadIndex")
	}

	for pos := range scanned.Files {
		if !slices.Equal(loaded.Occurrences[pos], scanned.Occurrences[pos]) ||
			!slices.Equal(loaded.Texts[pos], scanned.Texts[pos]) {
			t.Errorf("%s differs", scanned.Files[pos].RelativePath)
		}
	}

	if !slices.Equal(loaded.ListReferencesTo(built, "events", "v.2"), scanned.ListReferencesTo(built, "events", "v.2")) {
		t.Error("loaded index returned different references")
	}

	if pos, ok := loaded.FindFile(scanned.Files[3].Path); !ok || pos != 3 {
		t.Errorf("FindFile(file 3) = %d, %v, want 3, true", pos, ok)
	}
}

func TestFindWinnerKeepsByWinnerRule(t *testing.T) {
	built, install, mods := scanFixtureMods(t)

	sites := mods.Resolve(built, lang.Reference{Database: "traits", Name: "brave"})
	if len(sites) != 2 ||
		mods.File(sites[0]).RelativePath != "common/traits/v_traits.txt" ||
		mods.File(sites[1]).RelativePath != "common/traits/m_traits.txt" {
		t.Fatalf("brave is defined at %v", sites)
	}

	vanilla, modded := sites[0], sites[1]
	keeping := func(policy lang.Policy, modes ...facts.EntryMode) *lang.Database {
		return &lang.Database{WinnerRule: lang.WinnerRule{Keep: policy, Modes: modes}}
	}
	last, ok := mods.FindWinner(sites, keeping(lang.PolicyLast))
	if !ok || last.Site != vanilla || last.Reason != lang.ReasonLast {
		t.Errorf("PolicyLast = %+v, %v", last, ok)
	}

	first, ok := mods.FindWinner(sites, keeping(lang.PolicyFirst))
	if !ok || first.Site != modded || first.Reason != lang.ReasonFirst {
		t.Errorf("PolicyFirst = %+v, %v", first, ok)
	}

	mods.Occurrences[modded.File][modded.Occurrence].Priority = 5
	highest, ok := mods.FindWinner(sites, keeping(lang.PolicyPriority))
	if !ok || highest.Site != modded || highest.Reason != lang.ReasonPriority {
		t.Errorf("PolicyPriority = %+v, %v", highest, ok)
	}

	install.Occurrences[vanilla.File][vanilla.Occurrence].Priority = 9
	if highest, ok = mods.FindWinner(sites, keeping(lang.PolicyPriority)); !ok || highest.Site != vanilla {
		t.Errorf("PolicyPriority with higher install = %+v, %v", highest, ok)
	}

	mods.Occurrences[modded.File][modded.Occurrence].Mode = uint8(mods.Modes.Intern("INJECT"))
	withModes := keeping(lang.PolicyFirst, lang.AllEntryModes()...)
	injected, ok := mods.FindWinner(sites, withModes)
	if !ok || injected.Site != vanilla || injected.Reason != lang.ReasonFirst || len(injected.Merged) != 2 {
		t.Errorf("INJECT = %+v, %v", injected, ok)
	}

	mods.Occurrences[modded.File][modded.Occurrence].Mode = uint8(mods.Modes.Intern("REPLACE"))
	replaced, ok := mods.FindWinner(sites, withModes)
	if !ok || replaced.Site != modded || replaced.Reason != lang.ReasonEntryMode {
		t.Errorf("REPLACE = %+v, %v", replaced, ok)
	}
}

func TestFindLoadedDropsReplacedFolder(t *testing.T) {
	_, _, mods := scanFixtureMods(t)

	loaded, hidden, ok := mods.FindLoaded("common/opinion_modifiers/v.txt")
	if ok || len(hidden) != 1 || hidden[0].RelativePath != "common/opinion_modifiers/v.txt" {
		t.Errorf("replaced folder file = %v, %v, %v", loaded.RelativePath, hidden, ok)
	}

	if loaded, _, ok = mods.FindLoaded("common/traits/v_traits.txt"); !ok || loaded.Origin != game.OriginVanilla {
		t.Errorf("install trait file = %v, %v", loaded.RelativePath, ok)
	}

	if loaded, _, ok = mods.FindLoaded("common/traits/m_traits.txt"); !ok || loaded.Origin != "fixture-mod" {
		t.Errorf("mod trait file = %v, %v", loaded.RelativePath, ok)
	}

	dropped, _ := mods.FindFile(hidden[0].Path)
	modded, _ := mods.FindFile(loaded.Path)
	if mods.IsLoaded(dropped) || !mods.IsLoaded(modded) {
		t.Error("IsLoaded disagrees with FindLoaded")
	}
}

func TestIndex_Judge(t *testing.T) {
	const (
		eventsPath   = "events/t_events.txt"
		eventStart   = "namespace = t\n\nt.1 = {\n\ttype = character_event\n"
		advancesPath = "in_game/common/advances/m_advances.txt"
	)
	gameTexts := map[string]string{
		"game/events/c_events.txt": "namespace = c\n@cost = 5\nc.1 = {\n\ttype = character_event\n" +
			"\timmediate = { add_gold = @cost }\n}\n",
		"game/events/_options.info":                   "my_event = {\n\toption = {\n\t\tai_chance = { } # What the AI goes by.\n\t}\n}\n",
		"game/in_game/common/advances/a_advances.txt": "first_advance = {\n}\n",
		"game/in_game/common/advances/z_advances.txt": "last_advance = {\n\trequires = first_advance\n}\n",
	}

	tests := []struct {
		name   string
		gameID string
		rel    string
		text   string
		want   []string // the code and the text it stands at
	}{
		{
			name:   "trigger_of_another_file",
			gameID: "ck3",
			rel:    eventsPath,
			text:   eventStart + "\ttrigger = { v_inline_trigger = yes }\n}\n",
			want:   []string{CheckUnresolved + " v_inline_trigger"},
		},
		{
			name:   "constant_of_another_file",
			gameID: "ck3",
			rel:    eventsPath,
			text:   eventStart + "\timmediate = { add_gold = @cost }\n}\n",
			want:   []string{CheckUnresolved + " @cost"},
		},
		{
			name:   "unused_parameter",
			gameID: "ck3",
			rel:    eventsPath,
			text:   eventStart + "\timmediate = { v_effect = { AMOUNT = 1 SIZE = 2 } }\n}\n",
			want:   []string{lang.CheckParameterMismatch + " SIZE"},
		},
		{
			name:   "script_value_after_a_chain",
			gameID: "ck3",
			rel:    eventsPath,
			text: eventStart + "\ttrigger = {\n\t\tscope:host.father.small_value >= 1\n" +
				"\t\tscope:host.father.no_value >= 1\n\t}\n}\n",
			want: []string{CheckUnresolved + " no_value"},
		},
		{
			name:   "formula_step_in_a_weight",
			gameID: "ck3",
			rel:    eventsPath,
			text:   eventStart + "\toption = { ai_chance = { base = 1 multiply = 3 } }\n}\n",
			want:   []string{lang.CheckUnknownKey + " multiply"},
		},
		{
			name:   "weight_step_in_a_formula",
			gameID: "ck3",
			rel:    "common/script_values/t_values.txt",
			text:   "my_value = {\n\tvalue = 1\n\tbase = 3\n}\n",
			want:   []string{lang.CheckUnknownKey + " base"},
		},
		{
			name:   "advance_of_a_later_file",
			gameID: "eu5",
			rel:    advancesPath,
			text:   "my_advance = {\n\trequires = last_advance\n}\n",
			want:   []string{CheckReadBeforeDefinition + " last_advance"},
		},
		{
			name:   "advance_of_an_earlier_file",
			gameID: "eu5",
			rel:    advancesPath,
			text:   "my_advance = {\n\trequires = first_advance\n}\n",
		},
		{
			name:   "advance_below",
			gameID: "eu5",
			rel:    advancesPath,
			text:   "my_advance = {\n\trequires = below\n}\nbelow = {\n\trequires = my_advance\n}\n",
			want:   []string{CheckReadBeforeDefinition + " below"},
		},
		{
			name:   "advance_of_no_file",
			gameID: "eu5",
			rel:    advancesPath,
			text:   "my_advance = {\n\trequires = no_advance\n}\n",
			want:   []string{CheckUnresolved + " no_advance"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			built, mods := scanTexts(t, test.gameID, gameTexts, map[string]string{test.rel: test.text})
			file := mods.Files[findFile(t, mods, test.rel)]
			document := lang.Document{File: file, Tree: jomini.Parse(test.text)}
			document.Records, document.Diagnostics = built.Walk(document.Tree, file, nil)

			var got []string
			for _, diag := range mods.Judge(built, mods, document, []string{"english"}, ParseFile) {
				got = append(got, diag.Code+" "+document.Tree.Text(diag.Span))
				if diag.Code == CheckReadBeforeDefinition && diag.Severity != facts.SeverityWarning {
					t.Errorf("Judge() severity of %s = %s, want warning", diag.Code, diag.Severity)
				}
			}

			if !slices.Equal(got, test.want) {
				t.Errorf("Judge() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestListFiresNamesEvents(t *testing.T) {
	built, install := scanFixture(t)
	first := findDefinition(t, install, "events", "v.1")
	second := findDefinition(t, install, "events", "v.2")
	onAction := findDefinition(t, install, "on_actions", "on_birth")

	fires := install.ListFires(built, onAction, false)
	if len(fires) != 2 || fires[0].Target != first || fires[1].Target != second {
		t.Errorf("ListFires(on_birth) = %+v", fires)
	}

	if fires = install.ListFires(built, first, true); len(fires) < 3 || fires[0].Target != second {
		t.Errorf("ListFires(v.1) = %+v", fires)
	}

	sources := make(map[Site]bool)
	for _, fire := range install.ListFiredBy(built, second, true) {
		sources[fire.Source] = true
	}

	if !sources[first] || !sources[onAction] {
		t.Errorf("ListFiredBy(v.2) sources = %v", sources)
	}
}

func TestEngineCheckCodesExistInFacts(t *testing.T) {
	expected := []struct {
		code string
		args int
	}{
		{lang.CheckUnknownKey, 2},
		{lang.CheckWrongScope, 3},
		{lang.CheckWrongValue, 3},
		{lang.CheckElseWithoutIf, 3},
		{lang.CheckWrongNamespace, 2},
		{lang.CheckMisplacedEntryMode, 2},
		{lang.CheckParameterMismatch, 3},
		{CheckUnresolved, 2},
		{CheckReadBeforeDefinition, 2},
		{CheckUnknownLocKey, 1},
		{CheckLiteralText, 1},
		{CheckUnknownTextMarkup, 1},
		{CheckDuplicateLocKey, 3},
		{CheckMissingKey, 2},
		{CheckOrphanEntryMode, 2},
		{CheckConflictingPriority, 2},
		{CheckMissingTitleLoc, 2},
		{CheckUnknownDataFunction, 2},
		{CheckMissingBOM, 0},
		{"unclosed-block", 0},
		{"unexpected-brace", 0},
		{"unclosed-string", 0},
		{"missing-value", 0},
		{"too-deep", 0},
		{"malformed-line", 0},
		{"line-above-header", 0},
	}

	for _, item := range expected {
		check, ok := facts.LookupCheck(item.code)
		if !ok {
			t.Errorf("facts.LookupCheck(%q) = false, want check in pmt.yaml", item.code)

			continue
		}

		if got := facts.CountPlaceholders(check.Message); got != item.args {
			t.Errorf("CountPlaceholders(%q) = %d, want %d (message: %q)",
				item.code, got, item.args, check.Message)
		}
	}
}

func TestScanInstalls(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping real-install scan in short mode")
	}

	for _, gameID := range []string{"ck3", "vic3", "eu5"} {
		t.Run(gameID, func(t *testing.T) {
			variable := "PMT_TEST_INSTALL_" + strings.ToUpper(gameID)
			install := os.Getenv(variable)
			if install == "" {
				t.Skipf("%s is not set", variable)
			}

			built, scanned, elapsed := scanInstall(t, gameID, install)
			if dir := os.Getenv("PMT_TEST_DUMP_DIR"); dir != "" {
				dumpInstall(t, filepath.Join(dir, gameID), built, scanned)
			}

			roles := make(map[Role]int)
			for _, occurrences := range scanned.Occurrences {
				for _, occ := range occurrences {
					roles[occ.Role]++
				}
			}

			t.Logf("%d files in %s: %d definitions, %d references, %d localizations",
				len(scanned.Files), elapsed.Round(time.Millisecond),
				roles[RoleDefines], roles[RoleRefers], roles[RoleLocalizes])

			cachePath := filepath.Join(t.TempDir(), "index.gob")
			start := time.Now()
			if err := scanned.Save(cachePath); err != nil {
				t.Fatal(err)
			}

			saved := time.Since(start)
			paths, err := filepath.Glob(cachePath + "*")
			if err != nil {
				t.Fatal(err)
			}

			var size int64
			for _, partPath := range paths {
				stat, err := os.Stat(partPath)
				if err != nil {
					t.Fatal(err)
				}

				size += stat.Size()
			}

			start = time.Now()
			if _, ok := LoadIndex(cachePath); !ok {
				t.Fatal("LoadIndex returned false")
			}

			t.Logf("cache: %d bytes, saved in %s, loaded in %s",
				size, saved.Round(time.Millisecond), time.Since(start).Round(time.Millisecond))
		})
	}
}

func TestRelationRowsReadInstalls(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping real-install relations check in short mode")
	}

	for _, gameID := range []string{"ck3", "vic3", "eu5"} {
		t.Run(gameID, func(t *testing.T) {
			variable := "PMT_TEST_INSTALL_" + strings.ToUpper(gameID)
			install := os.Getenv(variable)
			if install == "" {
				t.Skipf("%s is not set", variable)
			}

			built, scanned, _ := scanInstall(t, gameID, install)
			type relKey struct {
				db  string
				pos int
			}
			counts := make(map[relKey]int)
			for fileIdx, occurrences := range scanned.Occurrences {
				for occIdx, occ := range occurrences {
					if occ.Relation == 0 {
						continue
					}

					if parent, ok := scanned.FindDefinition(Site{File: int32(fileIdx), Occurrence: int32(occIdx)}); ok {
						counts[relKey{scanned.ToReference(parent).Database, int(occ.Relation - 1)}]++
					}
				}
			}

			for _, dbName := range slices.Sorted(maps.Keys(built.Databases)) {
				for pos, row := range built.Databases[dbName].Facts.Relations {
					count := counts[relKey{dbName, pos}]
					if row.Name == "written inside" || row.Name == "same key" {
						for _, def := range scanned.ListDefinitions(dbName) {
							count += len(scanned.listPlacedRelations(built, def, nil, nil))
						}
					}

					name := fmt.Sprintf("%s of %s at %q", row.Item.Verb, dbName, row.Name)
					t.Logf("%s[%d]: %s reads %d", dbName, pos, name, count)
					if count == 0 {
						t.Errorf("relation row %s[%d] (%s) reads nothing", dbName, pos, name)
					}
				}
			}
		})
	}
}

func scanInstall(t *testing.T, gameID, install string) (*lang.Schema, *Index, time.Duration) {
	t.Helper()
	row := game.LookupGame(gameID)
	if row == nil {
		t.Fatalf("game.LookupGame(%q) = nil", gameID)
	}

	roots, err := row.ListInstallRoots(install)
	if err != nil {
		t.Fatal(err)
	}

	mounts, err := game.Mount(roots)
	if err != nil {
		t.Fatal(err)
	}

	dumpFolders := row.FindDumpFolders(os.Getenv("PMT_TEST_DOCUMENTS"), install)
	built, _, err := schema.Build(gameID, dumpFolders, nil, install, "", mounts.Files, ParseFile)
	if err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	scanned := Scan(built, mounts, func(string, int) {})

	return built, scanned, time.Since(start)
}

func scanFixture(t *testing.T) (*lang.Schema, *Index) {
	t.Helper()
	install, err := filepath.Abs(filepath.Join("..", "..", "testdata", "ck3"))
	if err != nil {
		t.Fatal(err)
	}

	built, scanned, _ := scanInstall(t, "ck3", install)

	return built, scanned
}

// scanTexts scans a mod of modTexts on top of a game's fixture with gameTexts, each a text by the
// path of its file.
func scanTexts(
	t *testing.T, gameID string, gameTexts, modTexts map[string]string,
) (*lang.Schema, *Index) {
	t.Helper()
	installFolder, modFolder := t.TempDir(), t.TempDir()
	if err := os.CopyFS(installFolder, os.DirFS(filepath.Join("..", "..", "testdata", gameID))); err != nil {
		t.Fatalf("copying the fixture: %v", err)
	}

	for folder, texts := range map[string]map[string]string{installFolder: gameTexts, modFolder: modTexts} {
		for rel, text := range texts {
			filePath := filepath.Join(folder, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
				t.Fatalf("making a folder: %v", err)
			}

			if err := os.WriteFile(filePath, []byte(text), 0o644); err != nil {
				t.Fatalf("writing a text: %v", err)
			}
		}
	}

	built, install, _ := scanInstall(t, gameID, installFolder)
	roots := []game.Root{{Folder: modFolder, Origin: "text-mod", Stages: game.LookupGame(gameID).Stages}}
	mods, err := ScanMods(built, install, roots, func(int) {})
	if err != nil {
		t.Fatalf("scanning the mod: %v", err)
	}

	return built, mods
}

func scanFixtureMods(t *testing.T) (*lang.Schema, *Index, *Index) {
	t.Helper()
	built, install := scanFixture(t)
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "mods", "ck3"))
	if err != nil {
		t.Fatal(err)
	}

	roots := []game.Root{{
		Folder:       dir,
		Origin:       "fixture-mod",
		ReplacePaths: []string{"common/opinion_modifiers"},
	}}
	mods, err := ScanMods(built, install, roots, func(int) {})
	if err != nil {
		t.Fatal(err)
	}

	return built, install, mods
}

func findFile(t *testing.T, idx *Index, rel string) int32 {
	t.Helper()
	pos := slices.IndexFunc(idx.Files, func(file game.File) bool {
		return file.RelativePath == rel
	})
	if pos < 0 {
		t.Fatalf("no file %s", rel)
	}

	return int32(pos)
}

func findDefinition(t *testing.T, idx *Index, database, name string) Site {
	t.Helper()
	sites := idx.Resolve(nil, lang.Reference{Database: database, Name: name})
	if len(sites) == 0 {
		t.Fatalf("no %s %s", database, name)
	}

	return sites[0]
}

func dumpInstall(t *testing.T, prefix string, built *lang.Schema, scanned *Index) {
	t.Helper()
	text, err := json.MarshalIndent(built, "", " ")
	if err != nil {
		t.Fatal(err)
	}

	lines := make([]string, len(scanned.Files))
	for pos, file := range scanned.Files {
		loaded, hidden, _ := scanned.FindLoaded(file.RelativePath)
		rank := slices.IndexFunc(append(hidden, loaded), func(other game.File) bool {
			return other.FoldedPath == file.FoldedPath
		})
		place := fmt.Sprintf("%s %d", strings.ToLower(file.StageRelativePath()), rank)
		lines[pos] = describeFile(scanned, int32(pos)) + "\t" + place
	}

	slices.Sort(lines)
	dumps := map[string][]byte{
		prefix + "-schema.json": text,
		prefix + "-index.txt":   []byte(strings.Join(lines, "\n") + "\n"),
	}
	for filePath, content := range dumps {
		if err := os.WriteFile(filePath, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func describeFile(scanned *Index, pos int32) string {
	hash := fnv.New64a()
	counts := make(map[Role]int)
	for _, occ := range scanned.Occurrences[pos] {
		counts[occ.Role]++
		mode, language := "", ""
		if occ.Role == RoleDefines {
			mode = scanned.Modes.Texts[occ.Mode]
		}

		if occ.Role == RoleLocalizes {
			language = scanned.Languages.Texts[occ.Language]
		}

		_, _ = fmt.Fprintln(
			hash,
			occ.Role,
			scanned.Databases.Texts[occ.Database],
			scanned.Names.Texts[occ.Name],
			occ.Span,
			occ.Line,
			mode,
			occ.Priority,
			language,
			occ.Local,
			occ.Own,
			occ.Parent >= 0,
			occ.Firing,
			max(occ.Parent, 0),
			occ.Statement,
		)
	}

	for _, text := range scanned.Texts[pos] {
		_, _ = fmt.Fprintln(hash, text)
	}

	file := scanned.Files[pos]

	return fmt.Sprintf(
		"%s\t%s\t%d %d %d\t%x",
		file.FoldedPath,
		file.Origin,
		counts[RoleDefines],
		counts[RoleRefers],
		counts[RoleLocalizes],
		hash.Sum64(),
	)
}
