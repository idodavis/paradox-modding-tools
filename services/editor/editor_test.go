package editor

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sync/errgroup"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

const (
	ck3                  = "ck3"
	vic3                 = "vic3"
	eu5                  = "eu5"
	fixtureModID         = "mod-a"
	eventsPath           = "events/t_events.txt"
	entriesPath          = "localization/english/t_l_english.yml"
	genesPath            = "common/genes/m_genes.txt"
	traitsPath           = "common/traits/m_traits.txt"
	unresolvedReference  = "unresolved-reference"
	wrongNamespace       = "wrong-namespace"
	artifactsPath        = "common/artifacts/z_artifacts.txt"
	artifactsDocsPath    = "game/common/artifacts/_artifacts.info"
	artifactsShippedPath = "game/common/artifacts/v_artifacts.txt"
)

var startApp sync.Once

func TestToRangeCountsUtf16Units(t *testing.T) {
	text := "a = \"é😀x\"\nnext = 1\n"
	lines := jomini.NewLines(text)
	start := strings.Index(text, "x")
	wantFirst := jomini.Range{StartLine: 1, StartColumn: 9, EndLine: 1, EndColumn: 10}
	if got := jomini.ToRange(text, lines, jomini.Span{Start: start, End: start + 1}); got != wantFirst {
		t.Errorf("ToRange(surrogate) = %+v, want %+v", got, wantFirst)
	}

	start = strings.Index(text, "next")
	wantNext := jomini.Range{StartLine: 2, StartColumn: 1, EndLine: 2, EndColumn: 5}
	if got := jomini.ToRange(text, lines, jomini.Span{Start: start, End: start + 4}); got != wantNext {
		t.Errorf("ToRange(next line) = %+v, want %+v", got, wantNext)
	}

	wantAll := jomini.Range{StartLine: 1, StartColumn: 1, EndLine: 3, EndColumn: 1}
	if got := jomini.ToRange(text, lines, jomini.Span{Start: 0, End: len(text)}); got != wantAll {
		t.Errorf("ToRange(whole) = %+v, want %+v", got, wantAll)
	}
}

func TestToOffsetInvertsToRange(t *testing.T) {
	text := "a = \"é😀x\"\nnext = 1\n"
	lines := jomini.NewLines(text)
	for offset := range len(text) + 1 {
		if offset < len(text) && !strings.HasPrefix(text[offset:], string([]rune(text[offset:])[:1])) {
			continue
		}

		span := jomini.ToRange(text, lines, jomini.Span{Start: offset, End: offset})
		if got := jomini.ToOffset(text, lines, span.StartLine, span.StartColumn); got != offset {
			t.Errorf("ToOffset(%+v) = %d, want %d", span, got, offset)
		}
	}

	if got := jomini.ToOffset(text, lines, 1, 99); got != strings.Index(text, "\n") {
		t.Errorf("ToOffset(1, 99) = %d, want newline offset", got)
	}

	if got := jomini.ToOffset(text, lines, 99, 1); got != len(text) {
		t.Errorf("ToOffset(99, 1) = %d, want %d", got, len(text))
	}
}

func TestService_SetText(t *testing.T) {
	service, dir := openFixture(t, ck3, nil)
	target := filepath.Join(dir, filepath.FromSlash(traitsPath))
	text := "bold = {\n\tcategory = personality\n\tdiplomacy = \"very high\"\n}\n"
	if _, err := service.SetText(target, text, ""); err != nil {
		t.Fatal(err)
	}

	diagnostics, err := service.Judge(target)
	if err != nil || !slices.Equal(listCodes(diagnostics), []string{"wrong-value"}) {
		t.Fatalf("Judge(typed) = %+v, %v", diagnostics, err)
	}

	wantRange := jomini.Range{StartLine: 3, StartColumn: 14, EndLine: 3, EndColumn: 25}
	if diagnostics[0].Range != wantRange {
		t.Errorf("diagnostics[0].Range = %+v, want %+v", diagnostics[0].Range, wantRange)
	}

	hoverCard, err := service.Hover(target, 3, 3)
	if err != nil || hoverCard == nil || hoverCard.Title != "diplomacy" || hoverCard.Kind != "modifier" {
		t.Errorf("Hover() = %+v, %v", hoverCard, err)
	}

	service.CloseFile(target)
	if diagnostics, err = service.Judge(target); err != nil || len(diagnostics) != 0 {
		t.Errorf("Judge(closed) = %+v, %v, want empty", diagnostics, err)
	}
}

func TestService_Judge(t *testing.T) {
	service, dirs := openFixtures(t, ck3, map[string]string{
		eventsPath: "namespace = t\n\nt.1 = {\n\ttype = character_event\n\ttrigger_event = t.99\n" +
			"\timmediate = {\n\t\tcapital_county = { add_gold = 1 }\n\t}\n}\nother.1 = {\n\ttype = character_event\n}\n",
		"events/t_tie.txt":           "namespace = v\n\nv.1 = {\n\tid_override_priority = 5\n\ttype = character_event\n}\n",
		"events/t_default.txt":       "namespace = n\n\nn.1 = {\n\ttype = character_event\n}\n",
		"common/traits/t_traits.txt": "bold = {\n\tcategory = personality\n\tdiplomacy = \"very high\"\n}\n",
		"common/traits/t_broken.txt": "broken = {\n\tcategory = personality\n",
		entriesPath:                  "l_english:\n a:0 \"x\"\n a:0 \"y\"\n broken\n",
	}, map[string]string{
		"events/u_tie.txt":     "namespace = v\n\nv.1 = {\n\tid_override_priority = 5\n\ttype = character_event\n}\n",
		"events/u_default.txt": "namespace = n\n\nn.1 = {\n\ttype = character_event\n}\n",
	})

	verifyCodes(t, service, dirs[0], map[string][]string{
		eventsPath:                   {unresolvedReference, wrongNamespace, "wrong-scope"},
		"events/t_tie.txt":           {},
		"events/t_default.txt":       {},
		traitsPath:                   {},
		"common/traits/t_traits.txt": {"wrong-value"},
		"common/traits/t_broken.txt": {"unclosed-block"},
		entriesPath: {
			"duplicate-localization-key",
			"duplicate-localization-key",
			"malformed-line",
			"missing-byte-order-mark",
		},
		"events/m_events.txt": {},
	})
	verifyCodes(t, service, dirs[1], map[string][]string{
		"events/u_tie.txt":     {},
		"events/u_default.txt": {},
	})
}

func TestService_JudgeEntryModes(t *testing.T) {
	service, dirs := openFixtures(t, vic3, map[string]string{
		genesPath: "INJECT:hair = {\n\tgenes = { }\n}\n",
	})
	verifyCodes(t, service, dirs[0], map[string][]string{
		"common/country_definitions/m_countries.txt": {},
		genesPath: {"misplaced-entry-mode"},
	})
}

func TestService_JudgeRequiredKeys(t *testing.T) {
	docs := "weight = <int> # How heavy it is. Required.\n"
	anvils := strings.Repeat("anvil = {\n\tweight = 5\n}\n", 5)
	for shipped, want := range map[string][]string{
		anvils:                   {"missing-key"},
		anvils + "bell = {\n}\n": {},
	} {
		install := copyFolder(t, resolveFixture(t, ck3))
		writeFiles(t, install, map[string]string{
			artifactsDocsPath:    docs,
			artifactsShippedPath: shipped,
		})
		dir := copyFolder(t, resolveFixture(t, "mods", ck3))
		writeFiles(t, dir, map[string]string{
			artifactsPath: "rock = {\n}\npebble = {\n\tweight = 1\n}\n",
		})
		service := openService(t, ck3, install, app.Mod{ID: fixtureModID, Folder: dir})
		diagnostics, err := service.Judge(filepath.Join(dir, filepath.FromSlash(artifactsPath)))
		got := listCodes(diagnostics)
		if err != nil || !slices.Equal(got, want) ||
			(len(want) > 0 && (diagnostics[0].Facts["key"] != "weight" || diagnostics[0].Facts["name"] != "rock")) {
			t.Errorf("Judge(shipped %q) = %+v, %v, want %v", shipped, diagnostics, err, want)
		}
	}
}

func TestService_Hover(t *testing.T) {
	service, dir := openFixture(t, ck3, nil)
	target := filepath.Join(dir, "events", "m_events.txt")
	hover := func(line, column int) *HoverCard {
		t.Helper()
		hoverCard, err := service.Hover(target, line, column)
		if err != nil {
			t.Fatal(err)
		}

		return hoverCard
	}

	wantDefRange := jomini.Range{StartLine: 3, StartColumn: 1, EndLine: 3, EndColumn: 4}
	if hc := hover(3, 1); hc == nil || hc.Kind != "event" || len(hc.Sites) != 1 || !hc.Sites[0].Kept ||
		hc.Sites[0].Place.Origin != fixtureModID || hc.Sites[0].Line != 3 || hc.Range != wantDefRange {
		t.Errorf("Hover(definition) = %+v", hc)
	}

	if hc := hover(11, 19); hc == nil || hc.Kind != "event" || hc.Title != "v.2" || len(hc.Sites) != 1 ||
		hc.Sites[0].Place.Origin != game.OriginVanilla || !hc.Sites[0].Place.ReadOnly {
		t.Errorf("Hover(reference) = %+v", hc)
	}

	if hc := hover(14, 5); hc == nil || hc.Kind != "effect" || findRow(hc, hoverFactLabel(factScopes)) != "The game does not say" {
		t.Errorf("Hover(effect) = %+v", hc)
	}

	if hc := hover(7, 3); hc == nil || hc.Kind != "logical operator" || hc.Category != lang.CategoryLogic || hc.Description == "" {
		t.Errorf("Hover(logical operator) = %+v", hc)
	}

	if hc := hover(4, 3); hc == nil || hc.Kind != "field" || findRow(hc, hoverFactLabel(factTakes)) == "" || !hc.Inferred {
		t.Errorf("Hover(field) = %+v", hc)
	}

	if hc := hover(15, 10); hc == nil || hc.Kind != "saved scope" || hc.Title != "made" || len(hc.Sites) != 0 {
		t.Errorf("Hover(saved scope) = %+v", hc)
	}

	if hc := hover(2, 1); hc != nil {
		t.Errorf("Hover(blank) = %+v, want nil", hc)
	}

	guiFile := filepath.Join(resolveFixture(t, ck3), "game", "gui", "v_window.gui")
	if hc, err := service.Hover(guiFile, 20, 16); err != nil || hc == nil || !strings.Contains(findRow(hc, hoverFactLabel(factImage)), " dds") {
		t.Errorf("Hover(image path) = %+v, %v", hc, err)
	}
}

func TestService_HoverDatesAndColors(t *testing.T) {
	install := copyFolder(t, resolveFixture(t, ck3))
	writeFiles(t, install, map[string]string{
		artifactsShippedPath: "anvil = {\n\tmade = 1000.1.1\n\tage = 7.5\n}\n",
	})
	dir := copyFolder(t, resolveFixture(t, "mods", ck3))
	months := []string{"A", "B", "C", "D", "E", "F", "G", "H", "I", "J", "K", "L"}
	calendar := app.Calendar{
		Eras:   []app.Era{{Name: "Old", Year: 1}, {Name: "New", Year: 1000}},
		Months: months,
	}
	service := openService(t, ck3, install, app.Mod{ID: fixtureModID, Folder: dir, Calendar: calendar})
	target := filepath.Join(dir, filepath.FromSlash(artifactsPath))
	text := "x = {\n\tmade = 1066.9.15\n\tcolor = rgb { 255 0 0 }\n\tage = 10.12\n}\n"
	if _, err := service.SetText(target, text, ""); err != nil {
		t.Fatal(err)
	}

	hoverCard, err := service.Hover(target, 2, 12)
	if want := "15 I 1066 New"; err != nil || findRow(hoverCard, hoverFactLabel(factDate)) != want {
		t.Errorf("Hover(date) = %+v, %v, want %q", hoverCard, err, want)
	}

	if hoverCard, err = service.Hover(target, 4, 10); err != nil || findRow(hoverCard, hoverFactLabel(factDate)) != "" {
		t.Errorf("Hover(float) = %+v, %v", hoverCard, err)
	}

	if hoverCard, err = service.Hover(target, 3, 3); err != nil || hoverCard == nil || hoverCard.Color != "rgba(255, 0, 0, 1)" {
		t.Errorf("Hover(color) = %+v, %v", hoverCard, err)
	}
}

func TestService_HoverNumber(t *testing.T) {
	const rel = "events/t_events.txt"
	service, dir := openFixture(t, ck3, map[string]string{
		rel: "namespace = t\n\nt.1 = {\n\ttype = character_event\n\timmediate = {\n" +
			"\t\tadd_gold = small_value\n\t\tadd_gold = root.small_value\n" +
			"\t\tadd_gold = age_limit_value\n\t\tadd_gold = define:NGame|MAX_AGE\n" +
			"\t\tadd_gold = big_value\n\t}\n}\n",
	})
	events := filepath.Join(dir, filepath.FromSlash(rel))
	values := filepath.Join(resolveFixture(t, ck3), "game", "common", "script_values", "v_values.txt")
	tests := []struct {
		filePath     string
		line, column int
		want         string
	}{
		{filePath: events, line: 6, column: 14, want: "5"},
		{filePath: events, line: 7, column: 19, want: "5"},
		{filePath: events, line: 8, column: 14, want: "100"},
		{filePath: events, line: 9, column: 27, want: "100"},
		{filePath: events, line: 10, column: 14},
		{filePath: values, line: 1, column: 1, want: "5"},
	}
	for _, test := range tests {
		hoverCard, err := service.Hover(test.filePath, test.line, test.column)
		if err != nil || hoverCard == nil {
			t.Fatalf("Hover(%d, %d) = %+v, %v", test.line, test.column, hoverCard, err)
		}

		if got := findRow(hoverCard, hoverFactLabel(factNumber)); got != test.want {
			t.Errorf("Hover(%d, %d) says the number %q, want %q", test.line, test.column, got, test.want)
		}
	}
}

func TestService_JudgeVanillaSyntaxOnly(t *testing.T) {
	service, _ := openFixture(t, ck3, nil)
	vanilla := filepath.Join(resolveFixture(t, ck3), "game", "common", "traits", "v_traits.txt")
	text := "brave = {\n\tdiplomacy = \"very high\"\n\ttrigger_event = nothing_defines_this\n"
	if _, err := service.SetText(vanilla, text, ""); err != nil {
		t.Fatal(err)
	}

	diagnostics, err := service.Judge(vanilla)
	if err != nil || !slices.Equal(listCodes(diagnostics), []string{"unclosed-block"}) {
		t.Errorf("Judge(vanilla) = %+v, %v", diagnostics, err)
	}
}

func TestEncodeTokensWritesDeltas(t *testing.T) {
	text := "ab cd\nef\n  gh😀i\n\"x\ny\" z\n"
	tokens := []semanticToken{
		{jomini.Span{Start: 11, End: 18}, lang.CategoryReference},
		{jomini.Span{Start: 3, End: 5}, lang.CategoryEffect},
		{jomini.Span{Start: 0, End: 2}, lang.CategoryConditional},
		{jomini.Span{Start: 6, End: 8}, lang.CategoryField},
		{jomini.Span{Start: 19, End: 24}, lang.CategoryField},
		{jomini.Span{Start: 9, End: 10}, lang.CategoryNone},
	}
	want := []uint32{
		0, 0, 2, 0, 0,
		0, 3, 2, 5, 0,
		1, 0, 2, 8, 0,
		1, 2, 5, 13, 0,
	}
	if got := encodeTokens(text, jomini.NewLines(text), tokens); !slices.Equal(got, want) {
		t.Errorf("encodeTokens() = %v, want %v", got, want)
	}
}

func TestService_Tokens(t *testing.T) {
	service, dir := openFixture(t, ck3, nil)
	whole := jomini.Range{StartLine: 1, StartColumn: 1, EndLine: 1 << 20, EndColumn: 1}
	tokens, err := service.Tokens(filepath.Join(dir, "events", "m_events.txt"), whole)
	if err != nil || len(tokens) < 50 || len(tokens)%5 != 0 {
		t.Fatalf("Tokens() = %d integers, %v", len(tokens), err)
	}

	for position := 3; position < len(tokens); position += 5 {
		if int(tokens[position]) >= len(service.ListLegend().Types) {
			t.Errorf("token %d type %d outside legend", position/5, tokens[position])
		}
	}
}

func TestService_Format(t *testing.T) {
	service, dir := openFixture(t, ck3, nil)
	target := filepath.Join(dir, "common", "traits", "m_traits.txt")
	format := func(text string) string {
		t.Helper()
		if _, err := service.SetText(target, text, ""); err != nil {
			t.Fatal(err)
		}

		edits, err := service.Format(target, 4, true)
		if err != nil {
			t.Fatal(err)
		}

		ws, _ := service.Workspace.OpenWorkspace()
		tree, _ := ws.LoadTree(target)

		formatted, err := jomini.Apply(tree.Src, toByteEdits(tree, edits))
		if err != nil {
			t.Fatal(err)
		}

		return formatted
	}

	text := "a = {b = 1   c=2}\n# note\nd = { # trailing\n  e = 1  f = 2\n}\n\n\ng = {}\ntypes Z {\nh = { i = 1 }\n}\n"
	want := "a = { b = 1 c = 2 }\n# note\nd = { # trailing\n  e = 1 f = 2\n}\n\n\ng = { }\ntypes Z {\n  h = { i = 1 }\n}\n"
	if got := format(text); got != want {
		t.Errorf("Format() = %q, want %q", got, want)
	}

	if again := format(want); again != want {
		t.Errorf("Format(idempotent) = %q, want %q", again, want)
	}
}

func TestService_Complete(t *testing.T) {
	service, dir := openFixture(t, ck3, nil)
	install := copyFolder(t, resolveFixture(t, ck3))
	writeFiles(t, install, map[string]string{
		artifactsDocsPath:    "icon = <texture> # Its icon.\n",
		artifactsShippedPath: "anvil = {\n\ticon = x\n}\n",
	})
	artifacts := openService(t, ck3, install, app.Mod{ID: fixtureModID, Folder: dir})
	artifactFile := filepath.Join(dir, "common", "artifacts", "t_artifacts.txt")
	if _, err := artifacts.SetText(artifactFile, "x = {\n\ticon = \"gfx/interface/\n}\n", ""); err != nil {
		t.Fatal(err)
	}

	paths, err := artifacts.Complete(artifactFile, 2, 24)
	if labels := listLabels(paths.Completions); err != nil ||
		!slices.Contains(labels, "gfx/interface/v_bg.dds") ||
		slices.Contains(labels, "gfx/coat_of_arms/patterns/v_pattern.dds") {
		t.Errorf("Complete(images) = %v, %v", labels, err)
	}

	traits := filepath.Join(dir, "common", "traits", "m_traits.txt")
	if _, err := service.SetText(traits, "x = {\n\tcategory = \n\t\n}\n", ""); err != nil {
		t.Fatal(err)
	}

	enums, _ := service.Complete(traits, 2, 13)
	if labels := listLabels(enums.Completions); !slices.Equal(labels, []string{"personality", "education"}) &&
		!slices.Equal(labels, []string{"education", "personality"}) {
		t.Errorf("Complete(enum) = %v", labels)
	}

	if _, err := service.SetText(traits, "x = { category = pe }\n", ""); err != nil {
		t.Fatal(err)
	}

	inline, _ := service.Complete(traits, 1, 20)
	if labels := listLabels(inline.Completions); len(labels) != 2 {
		t.Errorf("Complete(inline enum) = %v", labels)
	}

	events := filepath.Join(dir, "events", "t_events.txt")
	_, err = service.SetText(events, "namespace = t\nt.1 = {\n\timmediate = {\n\t\t\n\t}\n}\n", "")
	if err != nil {
		t.Fatal(err)
	}

	list, err := service.Complete(events, 4, 3)
	keys := list.Completions
	hasAddGold := slices.ContainsFunc(keys, func(completion Completion) bool {
		return completion.Label == "add_gold" && completion.Category == lang.CategoryEffect
	})
	if err != nil || len(keys) == 0 || !keys[0].Category.IsConstruct() || !hasAddGold {
		t.Errorf("Complete(keys) = %d items, %v", len(keys), err)
	}
}

func TestService_Navigation(t *testing.T) {
	service, dir := openFixture(t, ck3, nil)
	target := filepath.Join(dir, "events", "m_events.txt")
	locations, err := service.Definition(target, 11, 19)
	if err != nil || len(locations) != 1 || !locations[0].Place.ReadOnly || locations[0].Range.StartLine < 1 {
		t.Errorf("Definition() = %+v, %v", locations, err)
	}

	references, err := service.References(target, 3, 1)
	if err != nil || len(references) != 2 {
		t.Errorf("References() = %+v, %v", references, err)
	}

	wantRename := jomini.Range{StartLine: 3, StartColumn: 1, EndLine: 3, EndColumn: 4}
	renamable, err := service.PrepareRename(target, 3, 1)
	if err != nil || renamable == nil || *renamable != wantRename {
		t.Errorf("PrepareRename(mod) = %+v, %v", renamable, err)
	}

	if refused, err := service.PrepareRename(target, 11, 19); err != nil || refused != nil {
		t.Errorf("PrepareRename(vanilla) = %+v, %v", refused, err)
	}

	renaming, err := service.Rename(target, 3, 1, "m.9")
	if got := renaming.Edits; err != nil || len(got) != 1 || got[0].Path != target ||
		len(got[0].Edits) != 2 || got[0].Edits[0].Text != "m.9" {
		t.Errorf("Rename() = %+v, %v", renaming, err)
	}
}

func TestService_RenameConstant(t *testing.T) {
	const firstPath, secondPath = "common/traits/t_first.txt", "common/traits/t_second.txt"
	service, dir := openFixture(t, ck3, map[string]string{
		firstPath:  "@cost = 50\nfirst = {\n\tadd_gold = @cost\n\tmartial = @[cost * 2]\n}\n",
		secondPath: "@cost = 50\nsecond = {\n\tadd_gold = @cost\n}\n",
	})
	target := filepath.Join(dir, filepath.FromSlash(firstPath))
	want := "@price = 50\nfirst = {\n\tadd_gold = @price\n\tmartial = @[price * 2]\n}\n"

	tests := []struct {
		line, column int
		newName      string
	}{
		{line: 1, column: 1, newName: "@price"},
		{line: 3, column: 14, newName: "price"},
		{line: 4, column: 15, newName: "price"},
	}
	for _, test := range tests {
		renaming, err := service.Rename(target, test.line, test.column, test.newName)
		if err != nil || len(renaming.Edits) != 1 || renaming.Edits[0].Path != target {
			t.Fatalf(
				"Rename(%d, %d, %q) = %+v, %v, want edits of %s alone",
				test.line, test.column, test.newName, renaming, err, target,
			)
		}

		if got := applyEdits(t, service, target, renaming.Edits[0].Edits); got != want {
			t.Errorf(
				"Rename(%d, %d, %q) = %q, want %q", test.line, test.column, test.newName, got, want,
			)
		}
	}
}

func TestService_ReferencesUnindexed(t *testing.T) {
	const (
		eventsText = "namespace = my_mod\n\nmy_mod.1 = {\n\ttype = character_event\n" +
			"\timmediate = {\n\t\tpay = { AMOUNT = 3 }\n\t\ttrigger_event = v.1\n\t}\n}\n"
		onActionsPath = "common/on_action/t_on_actions.txt"
		onActionsText = "on_birth = {\n\tevents = { my_mod.1 v.1 }\n}\n"
		effectsPath   = "common/scripted_effects/t_effects.txt"
		effectsText   = "pay = {\n\tadd_gold = $AMOUNT$\n\tadd_gold = $AMOUNT|5$\n}\n"
	)
	service, dir := openFixture(t, ck3, map[string]string{
		eventsPath:    eventsText,
		onActionsPath: onActionsText,
		effectsPath:   effectsText,
	})

	tests := []struct {
		rel          string
		line, column int
		want         []string // each site's path and line
	}{
		{
			rel:    eventsPath,
			line:   1,
			column: 13,
			want:   []string{eventsPath + ":3", onActionsPath + ":2"},
		},
		{
			rel:    effectsPath,
			line:   3,
			column: 14,
			want:   []string{effectsPath + ":2", effectsPath + ":3", eventsPath + ":6"},
		},
	}
	for _, test := range tests {
		target := filepath.Join(dir, filepath.FromSlash(test.rel))
		sites, err := service.References(target, test.line, test.column)
		if err != nil {
			t.Fatalf("References(%s, %d): %v", test.rel, test.line, err)
		}

		var got []string
		for _, site := range sites {
			got = append(got, fmt.Sprintf("%s:%d", site.Place.RelativePath, site.Line))
		}

		if !slices.Equal(got, test.want) {
			t.Errorf("References(%s, %d) = %q, want %q", test.rel, test.line, got, test.want)
		}
	}
}

func TestService_BuildOverrideWithLocals(t *testing.T) {
	const (
		event = "w.1 = {\n\ttype = character_event\n\ttrigger = { w_outer = yes }\n" +
			"\timmediate = {\n\t\tadd_gold = @cost\n\t\tadd_gold = @[cost * 3]\n\t}\n" +
			"\tid_override_priority = 1\n}"
		triggers = "scripted_trigger w_inner = { gold > @base }\n" +
			"scripted_trigger w_outer = { w_inner = yes }\n\n"
		constants = "@base = 5\n@cost = @[base * 2]\n"
	)
	install := copyFolder(t, resolveFixture(t, ck3))
	writeFiles(t, install, map[string]string{
		"game/events/w_events.txt": "namespace = w\n\n@unused = 1\n" + constants +
			triggers + strings.Replace(event, "priority = 1", "priority = 0", 1) + "\n",
	})
	dir := copyFolder(t, resolveFixture(t, "mods", ck3))
	service := openService(t, ck3, install, app.Mod{ID: fixtureModID, Folder: dir})
	vanilla := filepath.Join(install, "game", "events", "w_events.txt")
	first, err := service.BuildOverride(vanilla, 9, 1, fixtureModID)
	if err != nil || first == nil {
		t.Fatalf("BuildOverride() = %+v, %v", first, err)
	}

	tests := []struct {
		name    string
		target  string // what the mod's file has already
		want    string // what the override adds to it
		wantErr bool
	}{
		{name: "empty", want: "namespace = w\n\n" + constants + triggers + event},
		{
			name:   "same_constant_and_trigger",
			target: "namespace = w\n@base = 5\nscripted_trigger w_inner = { gold > @base }\n\n",
			want: "@cost = @[base * 2]\n" +
				"scripted_trigger w_outer = { w_inner = yes }\n\n" + event,
		},
		{
			name:    "other_constant",
			target:  "namespace = w\n@base = 7\n\n",
			wantErr: true,
		},
		{
			name:    "other_trigger",
			target:  "namespace = w\nscripted_trigger w_inner = { gold > 1 }\n\n",
			wantErr: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			target := first.Reveal.Place.Path
			if _, err := service.SetText(target, test.target, ""); err != nil {
				t.Fatal(err)
			}

			fix, err := service.BuildOverride(vanilla, 9, 1, fixtureModID)
			if (err != nil) != test.wantErr {
				t.Fatalf("BuildOverride() error = %v, want one: %t", err, test.wantErr)
			}

			if fix == nil {
				return
			}

			if edit := fix.Edits[0]; edit.Path != target || edit.Edits[0].Text != test.want {
				t.Errorf("BuildOverride() = %+v, want %q in %s", edit, test.want, target)
			}
		})
	}
}

func TestService_HoverLocalization(t *testing.T) {
	service, dir := openFixture(t, ck3, map[string]string{
		entriesPath: "l_english:\n a:0 \"Hello $b$ [Root.GetName]\"\n b:0 \"Bee\"\n",
	})
	target := filepath.Join(dir, "localization", "english", "t_l_english.yml")
	if hc, err := service.Hover(target, 3, 2); err != nil || hc == nil ||
		hc.Kind != "localization key" || hc.Quote != "Bee" || len(hc.Sites) != 1 {
		t.Errorf("Hover(loc key) = %+v, %v", hc, err)
	}

	if hc, err := service.Hover(target, 2, 14); err != nil || hc == nil || hc.Title != "b" || hc.Quote != "Bee" {
		t.Errorf("Hover($b$) = %+v, %v", hc, err)
	}

	if hc, err := service.Hover(target, 2, 19); err != nil || hc == nil || hc.Kind != "data function" {
		t.Errorf("Hover(data call) = %+v, %v", hc, err)
	}
}

func TestService_BuildLexicon(t *testing.T) {
	service := openService(t, ck3, resolveFixture(t, ck3))
	ws, err := service.Workspace.OpenWorkspace()
	if err != nil {
		t.Fatal(err)
	}

	effects, err := service.BuildLexicon("effect", "", "")
	if err != nil {
		t.Fatal(err)
	}

	declared := len(ws.Schema.ListKeys(lang.EffectsDatabase))
	scripted := map[string]bool{}
	for _, site := range ws.Index.ListDefinitions(ws.Schema.Effects) {
		scripted[ws.Index.ToReference(site).Name] = true
	}

	isSorted := slices.IsSortedFunc(effects, func(first, second LexiconRow) int {
		return strings.Compare(first.Key, second.Key)
	})
	if len(effects) == 0 || len(effects) != declared+len(scripted) || !isSorted {
		t.Fatalf("BuildLexicon(effect) = %d rows, want %d+%d sorted", len(effects), declared, len(scripted))
	}

	for _, row := range effects {
		if row.Defined != nil {
			if !scripted[row.Key] || (row.Example != "" && !strings.HasPrefix(row.Example, row.Key+" = { ")) {
				t.Errorf("scripted row = %+v", row)
			}

			continue
		}

		sym := ws.Schema.LookupSymbol(lang.EffectsDatabase, row.Key)
		if row.Database != lang.EffectsDatabase || row.Kind != lang.SymbolEffect ||
			row.Example != sym.Example || row.Description != sym.Description {
			t.Errorf("row %+v != sym %+v", row, sym)
		}
	}

	verifyLexiconFunctions(t, service, ws)
	scopes, err := service.BuildLexicon("scope_type", "", "")
	if err != nil || len(scopes) != len(ws.Schema.ListKeys(lang.ScopeTypesDatabase)) {
		t.Errorf("BuildLexicon(scope_type) = %d, %v", len(scopes), err)
	}

	if _, err := service.BuildLexicon("nothing", "", ""); err == nil {
		t.Error("BuildLexicon(nothing) returned nil error")
	}
}

var vanillaClean = []string{
	"else-without-if",
	"wrong-value", // an invalid date too
	"unknown-key",
	"missing-key",
	"reference-read-before-its-definition",
	"unknown-data-function",
	"unknown-localization-key",
	"parameter-not-used-or-not-set",
}

func TestJudgeInstalls(t *testing.T) {
	for _, gameID := range []string{ck3, vic3, eu5} {
		t.Run(gameID, func(t *testing.T) {
			variable := "PMT_TEST_INSTALL_" + strings.ToUpper(gameID)
			install := os.Getenv(variable)
			if install == "" {
				t.Skipf("%s is not set", variable)
			}

			opening := time.Now()
			service := openService(t, gameID, install)
			ws, _ := service.Workspace.OpenWorkspace()
			started := time.Now()
			found, checked, failures := judgeAll(judgeAsMod(ws), ws.Install.Files)
			t.Logf(
				"opened in %s; judged %d files in %s: %d diagnostics, %d unread or crashed",
				started.Sub(opening).Round(time.Second),
				checked,
				time.Since(started).Round(time.Millisecond),
				len(found),
				len(failures),
			)
			logDiagnostics(t, found)
			reportFailures(t, failures)
			for _, item := range found {
				if slices.Contains(vanillaClean, item.code) {
					t.Errorf("%s %s:%d %v", item.code, item.rel, item.line, item.facts)
				}
			}
		})
	}
}

func TestSweepMods(t *testing.T) {
	for _, gameID := range []string{ck3, vic3, eu5} {
		t.Run(gameID, func(t *testing.T) {
			upper := strings.ToUpper(gameID)
			install := os.Getenv("PMT_TEST_INSTALL_" + upper)
			folder := os.Getenv("PMT_TEST_MODS_" + upper)
			if install == "" || folder == "" {
				t.Skipf("PMT_TEST_INSTALL_%[1]s or PMT_TEST_MODS_%[1]s is not set", upper)
			}

			children, err := os.ReadDir(folder)
			if err != nil {
				t.Fatal(err)
			}

			var mods []app.Mod
			for _, child := range children {
				if child.IsDir() {
					mods = append(mods, app.Mod{
						ID:     "sweep-" + child.Name(),
						Folder: filepath.Join(folder, child.Name()),
					})
				}
			}

			service := openService(t, gameID, install, mods...)
			ws, _ := service.Workspace.OpenWorkspace()
			own := slices.Clone(ws.Index.Files[len(ws.Install.Files):])
			for _, mod := range ws.Order {
				if mod.Descriptor.Path != "" {
					own = append(own, game.File{
						Path:         mod.Descriptor.Path,
						RelativePath: filepath.Base(mod.Descriptor.Path),
						Format:       game.FormatDescriptor,
					})
				}
			}

			started := time.Now()
			found, checked, failures := judgeAll(judgeAsMod(ws), own)
			t.Logf(
				"%d mods; judged %d files in %s: %d diagnostics",
				len(mods),
				checked,
				time.Since(started).Round(time.Millisecond),
				len(found),
			)
			logDiagnostics(t, found)
			reportFailures(t, failures)
		})
	}
}

func resolveFixture(t *testing.T, parts ...string) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join(append([]string{"..", "..", "internal", "testdata"}, parts...)...))
	if err != nil {
		t.Fatal(err)
	}

	return dir
}

func copyFolder(t *testing.T, source string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(source)); err != nil {
		t.Fatal(err)
	}

	return dir
}

func writeFiles(t *testing.T, dir string, texts map[string]string) {
	t.Helper()
	for rel, text := range texts {
		target := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(target, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func openService(t *testing.T, gameID, installPath string, mods ...app.Mod) *Service {
	t.Helper()
	startApp.Do(func() { application.New(application.Options{}) })
	for _, variable := range []string{"APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_CACHE_HOME"} {
		t.Setenv(variable, t.TempDir())
	}

	config, err := app.OpenConfig()
	if err != nil {
		t.Fatal(err)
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
		t.Fatal(err)
	}

	wsp := &workspace.Service{Config: config, Jobs: &app.Jobs{}, Build: "test"}
	wsp.Open("w1")
	t.Cleanup(func() { _ = wsp.ServiceShutdown() })
	waitForWorkspace(t, wsp)

	return &Service{Workspace: wsp}
}

func waitForWorkspace(t *testing.T, wsp *workspace.Service) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := wsp.OpenWorkspace(); err == nil {
			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatal("timed out waiting for workspace to open")
}

func openFixtures(t *testing.T, gameID string, texts ...map[string]string) (*Service, []string) {
	t.Helper()
	var dirs []string
	var mods []app.Mod
	for position, contents := range texts {
		dir := copyFolder(t, resolveFixture(t, "mods", gameID))
		writeFiles(t, dir, contents)
		dirs = append(dirs, dir)
		mods = append(mods, app.Mod{ID: "mod-" + string(rune('a'+position)), Folder: dir})
	}

	return openService(t, gameID, resolveFixture(t, gameID), mods...), dirs
}

func openFixture(t *testing.T, gameID string, texts map[string]string) (*Service, string) {
	t.Helper()
	service, dirs := openFixtures(t, gameID, texts)

	return service, dirs[0]
}

func listCodes(diagnostics []jomini.Diagnostic) []string {
	codes := make([]string, len(diagnostics))
	for position, diagnostic := range diagnostics {
		codes[position] = diagnostic.Code
	}

	slices.Sort(codes)

	return codes
}

func verifyCodes(t *testing.T, service *Service, dir string, want map[string][]string) {
	t.Helper()
	checks := facts.ListChecks()
	for rel, codes := range want {
		diagnostics, err := service.Judge(filepath.Join(dir, filepath.FromSlash(rel)))
		if got := listCodes(diagnostics); err != nil || !slices.Equal(got, codes) {
			t.Errorf("%s: got %v (%v), want %v", rel, got, err, codes)
		}

		for _, diagnostic := range diagnostics {
			known := slices.ContainsFunc(checks, func(row facts.Check) bool {
				return row.Code == diagnostic.Code
			})
			if !known {
				t.Errorf("%s: unknown check code %q", rel, diagnostic.Code)
			}
		}
	}
}

func findRow(hoverCard *HoverCard, label string) string {
	if hoverCard == nil {
		return ""
	}

	for _, row := range hoverCard.Rows {
		if row.Label == label {
			return row.Text
		}
	}

	return ""
}

func toByteEdits(tree *jomini.Tree, edits []workspace.Edit) []jomini.Edit {
	converted := make([]jomini.Edit, len(edits))
	for position, edit := range edits {
		converted[position] = jomini.Edit{
			Span: jomini.ToSpan(tree.Src, tree.Lines, edit.Range),
			Text: edit.Text,
		}
	}

	return converted
}

func applyEdits(t *testing.T, service *Service, filePath string, edits []workspace.Edit) string {
	t.Helper()
	_, tree, err := service.loadTree(filePath)
	if err != nil {
		t.Fatalf("reading the file to edit: %v", err)
	}

	edited, err := jomini.Apply(tree.Src, toByteEdits(tree, edits))
	if err != nil {
		t.Fatalf("applying the edits: %v", err)
	}

	return edited
}

func listLabels(completions []Completion) []string {
	labels := make([]string, len(completions))
	for position, completion := range completions {
		labels[position] = completion.Label
	}

	return labels
}

func verifyLexiconFunctions(t *testing.T, service *Service, ws *workspace.Workspace) {
	t.Helper()
	rows, err := service.BuildLexicon("data_function", "", "")
	if err != nil {
		t.Fatal(err)
	}

	count := 0
	for _, dataType := range ws.Schema.DataTypes {
		count += len(dataType.Functions)
	}

	if len(rows) == 0 || len(rows) != count {
		t.Fatalf("BuildLexicon(data_function) = %d rows, want %d", len(rows), count)
	}

	for _, row := range rows {
		typeName, functionName, ok := strings.Cut(row.Key, ".")
		fn := ws.Schema.DataTypes[typeName].Functions[functionName]
		if !ok ||
			row.Database != lang.DataFunctionsDatabase ||
			row.Kind != lang.SymbolDataFunction ||
			row.Target != lang.ReturnType(fn) ||
			row.Description != fn.Description {
			t.Fatalf("row %+v != fn %+v of %s", row, fn, typeName)
		}
	}
}

type fileDiagnostic struct {
	code, rel string
	line      int
	facts     map[string]string
}

var errCrash = errors.New("panic")

func judgeAsMod(ws *workspace.Workspace) func(filePath string) ([]jomini.Diagnostic, error) {
	return func(filePath string) ([]jomini.Diagnostic, error) {
		place := ws.Locate(filePath)
		if !isJudged(place) {
			return nil, nil
		}

		document, err := ws.WalkDocument(filePath)
		if err != nil {
			return nil, err
		}

		place.Origin = ""

		return judgeDocument(ws, place, document), nil
	}
}

func judgeAll(
	judge func(filePath string) ([]jomini.Diagnostic, error),
	listing []game.File,
) ([]fileDiagnostic, int, []error) {
	var (
		mu       sync.Mutex
		group    errgroup.Group
		found    []fileDiagnostic
		checked  int
		failures []error
	)
	group.SetLimit(max(runtime.NumCPU()-2, 1))
	for _, file := range listing {
		switch file.Format {
		case game.FormatScript, game.FormatGUI, game.FormatAsset, game.FormatFont,
			game.FormatGFX, game.FormatLocalization, game.FormatDescriptor:
			checked++
			group.Go(func() error {
				diagnostics, err := judgeSafely(judge, file.Path)
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					failures = append(failures, fmt.Errorf("%s: %w", file.RelativePath, err))
				}

				for _, diagnostic := range diagnostics {
					found = append(found, fileDiagnostic{
						code:  diagnostic.Code,
						rel:   file.RelativePath,
						line:  diagnostic.Range.StartLine,
						facts: diagnostic.Facts,
					})
				}

				return nil
			})
		}
	}

	_ = group.Wait()
	slices.SortFunc(found, func(first, second fileDiagnostic) int {
		return cmp.Or(
			strings.Compare(first.code, second.code),
			strings.Compare(first.rel, second.rel),
			cmp.Compare(first.line, second.line),
		)
	})

	return found, checked, failures
}

func judgeSafely(
	judge func(filePath string) ([]jomini.Diagnostic, error),
	target string,
) (diagnostics []jomini.Diagnostic, err error) {
	defer func() {
		if crash := recover(); crash != nil {
			err = fmt.Errorf("%w: %v", errCrash, crash)
		}
	}()

	return judge(target)
}

func reportFailures(t *testing.T, failures []error) {
	t.Helper()
	for _, failure := range failures {
		if errors.Is(failure, errCrash) {
			t.Error(failure)
		} else {
			t.Log(failure)
		}
	}
}

func logDiagnostics(t *testing.T, found []fileDiagnostic) {
	t.Helper()
	counts := map[string]int{}
	for _, item := range found {
		if counts[item.code]++; counts[item.code] <= 10 {
			t.Logf("%s %s:%d %v", item.code, item.rel, item.line, item.facts)
		}
	}

	for _, code := range slices.SortedFunc(slices.Values(uniqueKeys(counts)), func(a, b string) int {
		return cmp.Or(counts[b]-counts[a], strings.Compare(a, b))
	}) {
		t.Logf("count %s: %d", code, counts[code])
	}
}

func uniqueKeys(counts map[string]int) []string {
	keys := make([]string, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}

	return keys
}
