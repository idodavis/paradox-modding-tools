package health

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/engine/loc"
	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/editor"
	"paradox-modding-tools/services/workspace"
)

const (
	modA   = "mod-a"
	modB   = "mod-b"
	titleA = "Fixture Mod"
	titleB = "Second Mod"
	french = "french"
	german = "german"
)

var modAFiles = map[string]string{
	"common/traits/a_shared.txt": "shared = { category = personality diplomacy = 1 }\n",
	"common/traits/m_unused.txt": "unloved = { category = personality }\n",
	"events/m_title_events.txt": "namespace = m\nm.3 = { type = character_event title = m.3.t }\n" +
		"m.4 = { type = character_event immediate = { trigger_event = m.99 } }\n" +
		"m.5 = { type = character_event immediate = { trigger_event = m.99 } }\n",
	"events/m_broken.txt": "broken = {\n",
	"events/v_events.txt": "namespace = v\nv.1 = { type = character_event }\n" +
		"v.2 = { type = character_event }\n",
	"localization/english/m_l_english.yml": "l_english:\n m_orphan:0 \"Alone\"\n m_kept:0 \"Kept\"\n",
	"localization/german/m_l_german.yml":   "l_german:\n m_kept:0 \"Behalten\"\n",
}

var modBFiles = map[string]string{
	"descriptor.mod":             "version=\"1.0\"\nname=\"" + titleB + "\"\nsupported_version=\"1.*\"\n",
	"common/traits/b_shared.txt": "shared = { category = personality diplomacy = 2 }\n",
}

const errorLogText = "[22:07:20][jomini_script_system.cpp:247]: Script system error!\n" +
	"  Error: custom_tooltip trigger\n\n" +
	"  Script location: common/country_definitions/m_countries.txt:2\n" +
	"[22:07:21][x.cpp:1]: Second message\n"

var devMods = map[string][]string{
	"ck3": {
		`C:\Program Files (x86)\Steam\steamapps\workshop\content\1158310\2243307127`,
		`C:\Dev\repos\More Historicity - CK3`,
		`C:\Dev\repos\ck3-quieter-events-OLd`,
		`C:\Dev\repos\Shut Up About Dynasty Bastards`,
	},
	"vic3": {
		`C:\Program Files (x86)\Steam\steamapps\workshop\content\529340\3385002128`,
		`C:\Dev\repos\Vic3\Hail, Columbia`,
		`C:\Dev\repos\Vic3\Morgenroete`,
	},
	"eu5": {
		`C:\Dev\repos\EU5\Community Flavor Pack`,
		`C:\Dev\repos\EU5\Fix Trade Companies`,
		`C:\Dev\repos\EU5\Urban Rights`,
	},
}

var createApp = sync.OnceFunc(func() { application.New(application.Options{}) })

func TestService_BuildReport(t *testing.T) {
	service := openService(
		t,
		"ck3",
		resolveFixture(t, "ck3"),
		createMod(t, "ck3", modA, modAFiles),
		createMod(t, "ck3", modB, modBFiles),
	)
	report, err := service.BuildReport(nil)
	if err != nil {
		t.Fatalf("BuildReport(nil): %v", err)
	}

	diagnostics := listReportDiagnostics(report)
	conflict := findDiagnostic(t, diagnostics, checkConflict, "shared", "traits")
	if conflict.Question != editor.QuestionConflicts || len(conflict.Sites) != 2 ||
		!conflict.Sites[0].Kept || conflict.Sites[1].Kept ||
		conflict.Sites[0].Reason != lang.ReasonLast || conflict.Sites[0].Place.Origin != modB {
		t.Errorf("conflict of shared: %+v", conflict)
	}

	shipped := findDiagnostic(
		t, diagnostics, checkFileConflict, "common/traits/m_traits.txt", lang.FilesDatabase,
	)
	if len(shipped.Sites) != 2 || !shipped.Sites[0].Kept || shipped.Sites[1].Kept ||
		shipped.Sites[0].Place.Origin != modB || shipped.Sites[0].Range.StartLine != 1 {
		t.Errorf("conflict of file m_traits.txt: %+v", shipped)
	}

	hasDescriptor := slices.ContainsFunc(diagnostics, func(diag Diagnostic) bool {
		return diag.Key == "descriptor.mod"
	})
	if hasDescriptor {
		t.Error("a descriptor file should not appear as a file conflict")
	}

	// Vanilla v_traits.txt sorts after the mods' m_traits.txt, so mod-b's copy is never used.
	unused := findDiagnostic(t, diagnostics, checkCopyNeverUsed, "brave", "traits")
	if unused.Facts["beaten"] != titleB || unused.Facts["winner"] == "" || len(unused.Sites) != 2 ||
		unused.Sites[0].Reason != lang.ReasonLast || !unused.Sites[0].Place.ReadOnly ||
		!unused.Sites[0].Kept || unused.Sites[1].Kept {
		t.Errorf("copy-never-used of brave: %+v", unused)
	}

	replaced := findDiagnostic(t, diagnostics, checkOverride, "events/v_events.txt", lang.FilesDatabase)
	hasEventOverride := slices.ContainsFunc(diagnostics, func(diag Diagnostic) bool {
		return diag.Code == checkOverride && diag.Key == "v.1"
	})
	if replaced.Facts["kept"] != "the game keeps the mod's" || len(replaced.Sites) != 2 ||
		!replaced.Sites[0].Kept || replaced.Sites[1].Kept || hasEventOverride {
		t.Errorf("override of file v_events.txt: %+v", replaced)
	}

	checkLocalizationDiagnostics(t, diagnostics)

	dangling := findDiagnostic(t, diagnostics, index.CheckUnresolved, "m.99", "")
	if dangling.Question != editor.QuestionHealth || len(dangling.Sites) != 1 ||
		dangling.Sites[0].Range.StartLine != 3 || dangling.Count != 2 ||
		len(dangling.Repeats) != 1 || dangling.Repeats[0].Range.StartLine != 4 {
		t.Errorf("unresolved reference m.99: %+v", dangling)
	}

	if script := findDiagnostic(t, diagnostics, "unclosed-block", "", ""); script.Question != editor.QuestionHealth {
		t.Errorf("unclosed-block diagnostic: %+v", script)
	}

	checkGroups(t, report, []string{modA, modB}, nil)
	if report.Conflicts.Worst != facts.SeverityCritical ||
		report.Conflicts.Checks[0].Severity != facts.SeverityCritical {
		t.Errorf(
			"conflicts group: worst %q, checks %+v",
			report.Conflicts.Worst,
			report.Conflicts.Checks,
		)
	}

	previewed, err := service.BuildReport([]string{modB, modA})
	if err != nil {
		t.Fatalf("BuildReport([modB, modA]): %v", err)
	}

	checkGroups(t, previewed, []string{modB, modA}, nil)
	kept := findDiagnostic(
		t, listReportDiagnostics(previewed), checkFileConflict, "common/traits/m_traits.txt", lang.FilesDatabase,
	).Sites
	if len(kept) != 2 || !kept[0].Kept || kept[0].Place.Origin != modA {
		t.Errorf("file conflict with modA loaded last: %+v", kept)
	}

	if _, err := service.BuildReport([]string{modA}); err == nil {
		t.Error("BuildReport([modA]) succeeded for an incomplete load order, want error")
	}
}

func TestService_ListErrorLog(t *testing.T) {
	service := openService(
		t,
		"vic3",
		createInstall(t, "vic3", errorLogText),
		createMod(t, "vic3", modA, nil),
	)
	errorLog, err := service.ListErrorLog()
	if err != nil {
		t.Fatalf("ListErrorLog(): %v", err)
	}

	diagnostics := errorLog.Diagnostics
	if len(diagnostics) != 2 || diagnostics[0].Code != checkErrorLog ||
		diagnostics[0].Question != editor.QuestionLog {
		t.Fatalf("ListErrorLog() diagnostics = %+v", diagnostics)
	}

	wantText := "Script system error!\n  Error: custom_tooltip trigger\n" +
		"  Script location: common/country_definitions/m_countries.txt:2"
	if diagnostics[0].Facts["text"] != wantText || len(diagnostics[0].Sites) != 1 ||
		diagnostics[0].Sites[0].Place.Origin != modA || diagnostics[0].Sites[0].Range.StartLine != 2 {
		t.Errorf("first error log row = %+v", diagnostics[0])
	}

	if diagnostics[1].Facts["text"] != "Second message" || len(diagnostics[1].Sites) != 0 {
		t.Errorf("second error log row = %+v", diagnostics[1])
	}
}

func TestService_WriteScaffold(t *testing.T) {
	mod := createMod(t, "ck3", modA, modAFiles)
	service := openService(t, "ck3", resolveFixture(t, "ck3"), mod)
	written, err := service.WriteScaffold(modA, french)
	if err != nil {
		t.Fatalf("WriteScaffold(%q, %q): %v", modA, french, err)
	}

	want := []string{
		filepath.Join(mod.Folder, "localization", french, "m_l_french.yml"),
		filepath.Join(mod.Folder, "localization", "replace", french, "m_replace_l_french.yml"),
	}
	if !slices.Equal(written, want) {
		t.Fatalf("WriteScaffold(%q, %q) = %v, want %v", modA, french, written, want)
	}

	text, err := files.ReadText(want[0])
	if err != nil {
		t.Fatalf("read written scaffold: %v", err)
	}

	wantFrench := "l_french:\n m_orphan:0 \"Alone\"\n m_kept:0 \"Kept\"\n"
	if text.Encoding != files.EncodingUTF8BOM || text.Text != wantFrench {
		t.Errorf("scaffold = %q in %s, want %q in UTF-8 BOM", text.Text, text.Encoding, wantFrench)
	}

	if again, err := service.WriteScaffold(modA, french); err != nil || len(again) != 0 {
		t.Errorf("second WriteScaffold(%q, %q) = %v, %v, want empty, nil", modA, french, again, err)
	}

	partial, err := service.WriteScaffold(modA, german)
	wantSuffix := "localization/replace/german/m_replace_l_german.yml"
	if err != nil || len(partial) != 2 ||
		!strings.HasSuffix(filepath.ToSlash(partial[1]), wantSuffix) {
		t.Fatalf("WriteScaffold(%q, %q) = %v, %v", modA, german, partial, err)
	}

	wantGerman := "l_german:\n m_kept:0 \"Behalten\"\n m_orphan:0 \"Alone\"\n"
	if germanText, _ := files.ReadText(partial[0]); germanText.Text != wantGerman {
		t.Errorf("german scaffold = %q, want %q", germanText.Text, wantGerman)
	}

	if _, err := service.WriteScaffold(modA, "../"+loc.BaseLanguage); err == nil {
		t.Error("WriteScaffold accepted an invalid language slug, want error")
	}
}

func TestService_BuildReportInstalls(t *testing.T) {
	for gameID, folders := range devMods {
		t.Run(gameID, func(t *testing.T) {
			variable := "PMT_TEST_INSTALL_" + strings.ToUpper(gameID)
			install := os.Getenv(variable)
			if install == "" {
				t.Skipf("%s is not set", variable)
			}

			var mods []app.Mod
			var ids []string
			for position, dir := range folders {
				id := fmt.Sprintf("dev-%d", position+1)
				mods = append(mods, app.Mod{ID: id, Folder: dir})
				ids = append(ids, id)
			}

			service := openService(t, gameID, install, mods...)
			started := time.Now()
			report, err := service.BuildReport(nil)
			if err != nil {
				t.Fatalf("BuildReport(nil): %v", err)
			}

			t.Logf(
				"%d diagnostics, %v counted, in %s",
				len(listReportDiagnostics(report)),
				report.Counts,
				time.Since(started).Round(time.Millisecond),
			)
			checkGroups(t, report, ids, service.listExternal())
			logCounts(t, report)

			started = time.Now()
			errorLog, err := service.ListErrorLog()
			if err != nil {
				t.Fatalf("ListErrorLog(): %v", err)
			}

			sited, owned, folded := 0, 0, 0
			for _, diag := range errorLog.Diagnostics {
				if len(diag.Sites) > 0 {
					sited++
				}

				if diag.Origin != "" {
					owned++
				}

				folded += diag.Count - 1
			}

			t.Logf(
				"error log: %d rows, %d with a site, %d a mod's, %d repeats folded, in %s",
				len(errorLog.Diagnostics),
				sited,
				owned,
				folded,
				time.Since(started).Round(time.Millisecond),
			)
			compareEditorDiagnostics(t, service, report)
		})
	}
}

func resolveFixture(t *testing.T, parts ...string) string {
	t.Helper()

	dir, err := filepath.Abs(filepath.Join(append([]string{"..", "..", "internal", "testdata"}, parts...)...))
	if err != nil {
		t.Fatalf("resolve fixture: %v", err)
	}

	return dir
}

func writeFixtureFile(t *testing.T, dir, rel, text string) {
	t.Helper()

	target := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", target, err)
	}

	if err := os.WriteFile(target, []byte(text), 0o644); err != nil {
		t.Fatalf("write %s: %v", target, err)
	}
}

func createMod(t *testing.T, gameID, id string, added map[string]string) app.Mod {
	t.Helper()

	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(resolveFixture(t, "mods", gameID))); err != nil {
		t.Fatalf("copy fixture mod: %v", err)
	}

	for rel, text := range added {
		writeFixtureFile(t, dir, rel, text)
	}

	return app.Mod{ID: id, Folder: dir}
}

func createInstall(t *testing.T, gameID, errorLog string) string {
	t.Helper()

	install, userData := t.TempDir(), t.TempDir()
	if err := os.CopyFS(install, os.DirFS(resolveFixture(t, gameID))); err != nil {
		t.Fatalf("copy fixture install: %v", err)
	}

	writeFixtureFile(t, userData, "logs/error.log", errorLog)
	settings, err := json.Marshal(map[string]string{"gameDataPath": userData})
	if err != nil {
		t.Fatalf("marshal launcher settings: %v", err)
	}

	writeFixtureFile(t, install, "launcher/launcher-settings.json", string(settings))

	return install
}

func openService(t *testing.T, gameID, installPath string, mods ...app.Mod) *Service {
	t.Helper()

	createApp()
	for _, variable := range []string{"APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_CACHE_HOME"} {
		t.Setenv(variable, t.TempDir())
	}

	config, err := app.OpenConfig()
	if err != nil {
		t.Fatalf("open config: %v", err)
	}

	err = config.Update("", func(records *app.Config) error {
		records.Installs = []app.Install{{ID: "i1", Game: gameID, Path: installPath}}
		records.Workspaces = []app.Workspace{{
			ID:       "w1",
			Name:     "Test",
			Install:  "i1",
			Mods:     mods,
			Language: "english",
		}}

		return nil
	})
	if err != nil {
		t.Fatalf("seed config: %v", err)
	}

	wsp := &workspace.Service{Config: config, Jobs: &app.Jobs{}, Build: "test"}
	t.Cleanup(func() { _ = wsp.ServiceShutdown() })
	wsp.Open("w1")
	if _, err := wsp.OpenWorkspace(); err != nil {
		t.Fatalf("open workspace: %v", err)
	}

	return &Service{
		Workspace: wsp,
		Editor:    &editor.Service{Workspace: wsp},
	}
}

func findDiagnostic(
	t *testing.T, diagnostics []Diagnostic, code, key, database string,
) Diagnostic {
	t.Helper()

	position := slices.IndexFunc(diagnostics, func(diag Diagnostic) bool {
		return diag.Code == code && diag.Key == key &&
			(database == "" || diag.Database == database)
	})
	if position < 0 {
		t.Fatalf("no %s diagnostic for %q among %d diagnostics", code, key, len(diagnostics))
	}

	return diagnostics[position]
}

func sumCounts(counts map[facts.Severity]int) int {
	total := 0
	for _, count := range counts {
		total += count
	}

	return total
}

func listReportDiagnostics(report Report) []Diagnostic {
	diagnostics := slices.Concat(report.Conflicts.Diagnostics, report.Patch.Diagnostics)
	for _, group := range report.Mods {
		diagnostics = slices.Concat(diagnostics, group.Diagnostics, group.Languages)
	}

	return diagnostics
}

func checkGroups(
	t *testing.T, report Report, order []string, external map[string]bool,
) {
	t.Helper()

	var ids []string
	for _, group := range report.Mods {
		ids = append(ids, group.Mod)
	}

	if !slices.Equal(ids, order) {
		t.Fatalf("mod groups = %v, want %v", ids, order)
	}

	severitiesCount := len(severityRows)
	var own []Diagnostic
	allGroups := slices.Concat([]ReportGroup{report.Conflicts, report.Patch}, report.Mods)
	for _, group := range allGroups {
		want := makeTally(group.Diagnostics)
		if !maps.Equal(group.Counts, want.Counts) ||
			group.Worst != want.Worst ||
			len(group.Counts) != severitiesCount {
			t.Errorf("group %q: tally = %+v, want %+v", group.Mod, group.Tally, want)
		}

		checked := 0
		for _, check := range group.Checks {
			checked += check.Count
		}

		if checked != sumCounts(group.Counts) {
			t.Errorf("group %q: checks count %d, tally %v", group.Mod, checked, group.Counts)
		}

		var ranks []int
		for _, diag := range group.Diagnostics {
			ranks = append(ranks, -diag.Severity.Rank())
		}

		if !slices.IsSorted(ranks) {
			t.Errorf("group %q: diagnostics not sorted worst first: %v", group.Mod, ranks)
		}

		if group.Mod != "" && !external[group.Mod] {
			own = slices.Concat(own, group.Diagnostics)
		}
	}

	if want := makeTally(own); report.Own.Worst == "" || !maps.Equal(report.Own.Counts, want.Counts) {
		t.Errorf("own mods tally = %+v, want %+v", report.Own, want)
	}

	ownPatch := slices.DeleteFunc(slices.Clone(report.Patch.Diagnostics), func(diag Diagnostic) bool {
		return external[diag.Origin]
	})
	want := makeTally(slices.Concat(report.Conflicts.Diagnostics, ownPatch, own))
	if !maps.Equal(report.Counts, want.Counts) {
		t.Errorf("report tally = %+v, want %+v", report.Tally, want)
	}
}

func checkLocalizationDiagnostics(t *testing.T, diagnostics []Diagnostic) {
	t.Helper()

	missing := findDiagnostic(t, diagnostics, index.CheckMissingTitleLoc, "m.3", "")
	coverage := findDiagnostic(t, diagnostics, checkCoverage, german, "")
	if missing.Facts["key"] != "m.3.t" || coverage.Facts["mod"] != titleA ||
		coverage.Facts["have"] != "1" || coverage.Facts["of"] != "3" ||
		len(coverage.Sites) != 1 {
		t.Errorf("localization diagnostics: %+v, %+v", missing, coverage)
	}
}

func logCounts(t *testing.T, report Report) {
	t.Helper()

	codes := make(map[string]int)
	severities := make(map[string]int)
	diagnostics := listReportDiagnostics(report)
	for _, diag := range diagnostics {
		codes[diag.Code] += diag.Count
		severities[diag.Question+"/"+string(diag.Severity)] += diag.Count
	}

	for _, key := range slices.Sorted(maps.Keys(severities)) {
		t.Logf("question/severity %s: %d", key, severities[key])
	}

	for _, code := range slices.Sorted(maps.Keys(codes)) {
		t.Logf("code %s: %d", code, codes[code])
	}

	for _, diag := range diagnostics {
		if diag.Code == checkRemovedKeys || diag.Code == checkIgnoredPair || len(diag.Order) > 0 {
			t.Logf(
				"%s %s: %s, severity %s, mods %v, facts %v, order %v",
				diag.Code,
				diag.Database,
				diag.Key,
				diag.Severity,
				diag.Mods,
				diag.Facts,
				diag.Order,
			)
		}
	}
}

func compareEditorDiagnostics(t *testing.T, service *Service, report Report) {
	t.Helper()

	ws, err := service.Workspace.OpenWorkspace()
	if err != nil {
		t.Fatalf("open workspace: %v", err)
	}

	undecided := make(map[string]bool)
	for _, diag := range listReportDiagnostics(report) {
		if diag.Code == checkUndecidedConflict {
			undecided[diag.Facts["database"]+":"+diag.Facts["name"]] = true
		}
	}

	var paths []string
	for _, position := range ws.Index.ListOwnFiles() {
		if ws.Index.Files[position].Format != game.FormatDescriptor {
			paths = append(paths, ws.Index.Files[position].Path)
		}
	}

	for _, mod := range ws.Order {
		if mod.Descriptor.Path != "" {
			paths = append(paths, mod.Descriptor.Path)
		}
	}

	want := make(map[string]int)
	for _, filePath := range paths {
		diagnostics, _ := service.Editor.JudgeFile(ws, filePath)
		for _, diag := range diagnostics {
			tied := diag.Code == index.CheckConflictingPriority &&
				undecided[diag.Facts["database"]+":"+diag.Facts["name"]]
			if !tied {
				want[diag.Code]++
			}
		}
	}

	got := make(map[string]int)
	for _, diag := range listReportDiagnostics(report) {
		isHealthOnly := checkRows[diag.Code].Question == editor.QuestionConflicts ||
			diag.Code == checkRemovedKeys ||
			diag.Code == checkCoverage ||
			diag.Code == checkUnmountedFolder ||
			diag.Code == checkStaleDumps ||
			diag.Code == checkErrorLog
		if !isHealthOnly {
			got[diag.Code] += len(diag.Sites) + len(diag.Repeats)
		}
	}

	t.Logf(
		"editor checks: %d places in report, %d in editor",
		sumIntCounts(got),
		sumIntCounts(want),
	)
	if !maps.Equal(got, want) {
		t.Errorf("report holds %v, editor finds %v", got, want)
	}
}

func sumIntCounts(counts map[string]int) int {
	total := 0
	for _, count := range counts {
		total += count
	}

	return total
}
