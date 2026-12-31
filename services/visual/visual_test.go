package visual

import (
	"cmp"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

const (
	cssRed        = "rgba(255, 0, 0, 1)"
	cssBlue       = "rgba(0, 0, 255, 1)"
	cssGreen      = "rgba(0, 255, 0, 1)"
	rolePattern   = "pattern"
	roleEmblem    = "colored_emblem"
	roleSub       = "sub"
	colorKeyOne   = "color1"
	colorKeyTwo   = "color2"
	colorKeyThree = "color3"
	coatParent    = "d_parent"
	modID         = "mod-a"
	patternFile   = "v_pattern.dds"
	otherFile     = "other.dds"
)

var (
	installGames = []string{"ck3", "vic3", "eu5"}
	modCoatPath  = filepath.Join("common", "coat_of_arms", "coat_of_arms", "d_coats.txt")
	listsPath    = filepath.Join("game", "common", "coat_of_arms", "template_lists", "v_lists.txt")
	startApp     = sync.OnceFunc(func() { application.New(application.Options{}) })
)

const listsText = `coat_of_arms_template_lists = {
	d_heavy = {
		10 = "other.dds"
		30 = "v_pattern.dds"
		special_selection = {
			trigger = { always = yes }
			99 = "special.dds"
		}
	}
	d_equal = {
		5 = "first.dds"
		5 = "second.dds"
	}
}
`

var modFiles = map[string]string{
	modCoatPath: `d_parent = {
	pattern = "v_pattern.dds"
	color1 = d_red
	color2 = "d_blue"
	colored_emblem = {
		texture = "v_emblem.dds"
		color1 = color2
		mask = { 1 2 }
		instance = { position = { 0.25 0.75 } scale = { 0.5 0.5 } rotation = 45 depth = 2 }
		instance = { depth = 1 }
	}
}
d_child = {
	parent = d_parent
	color1 = rgb { 0 255 0 }
}
d_listed = {
	pattern = list "d_heavy"
	color1 = list "d_nowhere_list"
	colored_emblem = { texture = list "d_equal" }
	colored_emblem = { texture = list "d_nowhere_list" }
	sub = {
		parent = d_parent
		instance = { offset = { 0.5 0 } scale = { 0.5 0.5 } }
	}
}
d_alias = d_parent
`,
	filepath.Join("common", "named_colors", "d_colors.txt"): `colors = {
	d_red = rgb { 255 0 0 }
	d_blue = rgb { 0 0 255 }
}
`,
}

func TestService_ResolveCoat(t *testing.T) {
	service, modFolder := openFixture(t)
	coatFile := filepath.Join(modFolder, modCoatPath)

	resolved, err := service.ResolveCoat(coatFile, coatParent, nil)
	if err != nil {
		t.Fatal(err)
	}

	if len(resolved.Layers) != 2 || resolved.Key != coatParent {
		t.Fatalf("ResolveCoat(%q) = %+v", coatParent, resolved)
	}

	pattern, emblem := resolved.Layers[0], resolved.Layers[1]
	wantColors := []string{fallbackCSSColor, cssRed, cssBlue, "", "", ""}
	if pattern.Role != rolePattern ||
		pattern.Texture != patternFile ||
		!strings.HasSuffix(filepath.ToSlash(pattern.Path), "patterns/v_pattern.dds") ||
		!slices.Equal(pattern.Colors, wantColors) {
		t.Errorf("pattern = %+v, want colors %v", pattern, wantColors)
	}

	if emblem.Role != roleEmblem ||
		emblem.Path == "" ||
		emblem.Mask != pattern.Path ||
		!slices.Equal(emblem.Regions, []int{1, 2}) ||
		emblem.Colors[1] != cssBlue ||
		len(emblem.Instances) != 2 {
		t.Errorf("emblem = %+v", emblem)
	}

	first, second := emblem.Instances[0], emblem.Instances[1]
	if first.Position != [2]float64{0.25, 0.75} ||
		first.Scale != [2]float64{0.5, 0.5} ||
		first.Rotation != 45 ||
		first.Depth != 2 ||
		second.Position != [2]float64{0.5, 0.5} ||
		second.Scale != [2]float64{1, 1} ||
		second.Depth != 1 {
		t.Errorf("instances = %+v", emblem.Instances)
	}

	verifyChildAndAliasCoats(t, service, coatFile)
	verifyListedCoat(t, service, coatFile)

	if _, err := service.ResolveCoat(coatFile, "nowhere", nil); err == nil {
		t.Error("ResolveCoat(nowhere) = nil error, want error")
	}
}

func verifyChildAndAliasCoats(t *testing.T, service *Service, coatFile string) {
	t.Helper()

	child, err := service.ResolveCoat(coatFile, "d_child", nil)
	if err != nil {
		t.Fatal(err)
	}

	if len(child.Layers) != 2 ||
		child.Layers[0].Colors[1] != cssGreen ||
		child.Layers[1].Colors[1] != cssBlue {
		t.Errorf("ResolveCoat(d_child) layers = %+v", child.Layers)
	}

	alias, err := service.ResolveCoat(coatFile, "d_alias", nil)
	if err != nil || alias.Key != "d_alias" || len(alias.Layers) != 2 {
		t.Errorf("ResolveCoat(d_alias) = %+v, %v", alias, err)
	}
}

func verifyListedCoat(t *testing.T, service *Service, coatFile string) {
	t.Helper()

	listed, err := service.ResolveCoat(coatFile, "d_listed", nil)
	if err != nil {
		t.Fatal(err)
	}

	heavy, equal := listed.Layers[0], listed.Layers[1]
	wantHeavyOptions := []string{otherFile, patternFile, "special.dds"}
	if heavy.Texture != patternFile ||
		len(heavy.Lists) != 1 ||
		heavy.Lists[0].Key != "d_heavy" ||
		!slices.Equal(heavy.Lists[0].Options, wantHeavyOptions) ||
		heavy.Lists[0].Picked != patternFile {
		t.Errorf("ResolveCoat(d_listed) heavy = %+v", heavy)
	}

	if equal.Texture != "first.dds" ||
		equal.Lists[0].Picked != "first.dds" ||
		listed.Layers[2].Texture != "missing:d_nowhere_list" ||
		listed.Layers[2].Path != "" ||
		listed.Layers[3].Role != roleSub ||
		listed.Layers[3].Sub.Key != coatParent ||
		len(listed.Layers[3].Sub.Layers) != 2 ||
		listed.Layers[3].Instances[0].Position != [2]float64{0.5, 0} {
		t.Errorf("ResolveCoat(d_listed) layers = %+v", listed.Layers)
	}

	if len(equal.Instances) != 1 || equal.Instances[0].Range != (jomini.Range{}) {
		t.Errorf("default instance range = %+v, want zero range", equal.Instances)
	}

	picked, err := service.ResolveCoat(
		coatFile,
		"d_listed",
		map[string]string{heavy.Lists[0].ID: otherFile},
	)
	if err != nil || picked.Layers[0].Texture != otherFile || picked.Layers[0].Lists[0].Picked != otherFile {
		t.Errorf("ResolveCoat(d_listed, pick) = %+v, %v", picked.Layers[0], err)
	}
}

func TestService_EditProperties(t *testing.T) {
	service, modFolder := openFixture(t)
	coatFile := filepath.Join(modFolder, modCoatPath)
	coatBytes, err := os.ReadFile(coatFile)
	if err != nil {
		t.Fatal(err)
	}

	edit := makeEditor(t, string(coatBytes))
	listed := mustResolveCoat(t, service, coatFile, "d_listed")
	_, replaced := edit(service.EditProperties(coatFile, []CoatProperty{
		{Block: listed.Range, Key: rolePattern, Value: `"v_pattern.dds"`},
	}))
	patternStmt := mustFindChild(t, replaced, mustFindChild(t, replaced, 0, "d_listed"), rolePattern)
	pattern := replaced.Statements[patternStmt]
	if !pattern.Tag.IsEmpty() || replaced.Text(pattern.Value) != `"v_pattern.dds"` {
		t.Errorf("EditProperties(pattern) = %q", replaced.Text(pattern.Span))
	}

	parent := mustResolveCoat(t, service, coatFile, coatParent)
	emblem, instance := parent.Layers[1], parent.Layers[1].Instances[0]
	_, retextured := edit(service.EditProperties(coatFile, []CoatProperty{
		{Block: emblem.Range, Key: "texture", Value: `"v_textured.dds"`},
	}))
	block := mustFindChild(t, retextured, mustFindChild(t, retextured, 0, coatParent), roleEmblem)
	textureStmt := mustFindChild(t, retextured, block, "texture")
	if got := retextured.Unquoted(retextured.Statements[textureStmt].Value); got != "v_textured.dds" {
		t.Errorf("EditProperties(texture) = %q, want %q", got, "v_textured.dds")
	}

	deeper, _ := edit(service.EditProperties(coatFile, []CoatProperty{
		{Block: instance.Range, Key: "depth", Value: "5"},
	}))
	if !strings.Contains(deeper, "rotation = 45 depth = 5 }") {
		t.Errorf("EditProperties(depth) = %s", deeper)
	}

	added, _ := edit(service.EditProperties(coatFile, []CoatProperty{
		{Block: emblem.Range, Key: colorKeyTwo, Value: `"white"`},
	}))
	if !strings.Contains(added, "\n\t\tcolor2 = \"white\"\n") {
		t.Errorf("EditProperties(emblem color2) =\n%s", added)
	}

	_, colored := edit(service.EditProperties(coatFile, []CoatProperty{
		{Block: parent.Range, Key: colorKeyThree, Value: `"white"`},
	}))
	if _, ok := colored.FindChild(mustFindChild(t, colored, 0, coatParent), colorKeyThree); !ok {
		t.Error("EditProperties(coat color3) did not add color3")
	}

	if _, err := service.EditProperties(coatFile, []CoatProperty{
		{Block: parent.Layers[0].Range, Key: colorKeyOne, Value: "red"},
	}); err == nil {
		t.Error("EditProperties(non-block pattern) = nil error, want error")
	}
}

func TestService_EditCoatLayers(t *testing.T) {
	service, modFolder := openFixture(t)
	coatFile := filepath.Join(modFolder, modCoatPath)
	coatBytes, err := os.ReadFile(coatFile)
	if err != nil {
		t.Fatal(err)
	}

	edit := makeEditor(t, string(coatBytes))
	_, added := edit(service.AddLayer(coatFile, coatParent, roleEmblem, 1))
	wantAdded := []string{rolePattern, roleEmblem, colorKeyOne, colorKeyTwo, roleEmblem}
	if got := listKeys(t, added, coatParent); !slices.Equal(got, wantAdded) {
		t.Errorf("AddLayer() keys = %v, want %v", got, wantAdded)
	}

	emblem := mustResolveCoat(t, service, coatFile, coatParent).Layers[1]
	_, removed := edit(service.RemoveBlock(coatFile, emblem.Range))
	if got := listKeys(t, removed, coatParent); !slices.Equal(got, []string{rolePattern, colorKeyOne, colorKeyTwo}) {
		t.Errorf("RemoveBlock() keys = %v", got)
	}

	_, moved := edit(service.MoveLayer(coatFile, coatParent, 1, 0))
	if got := listKeys(t, moved, coatParent); !slices.Equal(got, []string{roleEmblem, rolePattern, colorKeyOne, colorKeyTwo}) {
		t.Errorf("MoveLayer(1, 0) keys = %v", got)
	}

	_, later := edit(service.MoveLayer(coatFile, coatParent, 0, 1))
	if got := listKeys(t, later, coatParent); !slices.Equal(got, []string{colorKeyOne, colorKeyTwo, roleEmblem, rolePattern}) {
		t.Errorf("MoveLayer(0, 1) keys = %v", got)
	}

	for label, editErr := range map[string]error{
		"second_pattern":      errOf(service.AddLayer(coatFile, coatParent, rolePattern, 0)),
		"layer_after_nothing": errOf(service.AddLayer(coatFile, coatParent, roleEmblem, 9)),
		"layer_on_alias":      errOf(service.AddLayer(coatFile, "d_alias", roleEmblem, 0)),
	} {
		if editErr == nil {
			t.Errorf("%s returned nil error, want error", label)
		}
	}
}

func TestService_CreateAndCopyCoat(t *testing.T) {
	service, modFolder := openFixture(t)
	coatFile := filepath.Join(modFolder, modCoatPath)

	created, err := service.CreateCoatFile(modID, "New Coat", "")
	if err != nil {
		t.Fatalf("CreateCoatFile() error: %v", err)
	}

	if created.Origin != modID || !strings.HasSuffix(created.RelativePath, "/new_coat.txt") {
		t.Errorf("CreateCoatFile() place = %+v", created)
	}

	copied, err := service.CopyCoat(coatFile, coatParent, modID)
	if err != nil {
		t.Fatalf("CopyCoat() error: %v", err)
	}

	if copied.Origin != modID || !strings.HasSuffix(copied.RelativePath, "/d_parent.txt") {
		t.Errorf("CopyCoat() place = %+v", copied)
	}
}

func TestResolveCoatsOnInstalls(t *testing.T) {
	for _, gameID := range installGames {
		t.Run(gameID, func(t *testing.T) {
			variable := "PMT_TEST_INSTALL_" + strings.ToUpper(gameID)
			install := os.Getenv(variable)
			if install == "" {
				t.Skipf("%s is not set", variable)
			}

			service := openService(t, gameID, install)
			ws, err := service.Workspace.OpenWorkspace()
			if err != nil {
				t.Fatal(err)
			}

			started := time.Now()
			var totals coatTotals
			for _, file := range ws.Install.Files {
				if file.Format.IsScript() && strings.Contains(file.RelativePath, "coat_of_arms/coat_of_arms/") {
					totals.add(t, service, file.Path)
				}
			}

			t.Logf("%d coats, %d errors, %d layers (%d patterns, %d emblems, %d subs), %d instances, %d lists, %s",
				totals.coats, totals.errors, totals.layers, totals.patterns, totals.emblems, totals.subs,
				totals.instances, totals.lists, time.Since(started).Round(time.Millisecond))
			t.Logf("textures: %d found, %d not found; colors: %d found, %d not found; %d lists missing",
				totals.found, totals.lost, totals.colored, totals.uncolored, totals.missing)
		})
	}
}

type coatTotals struct {
	coats, errors, layers, patterns, emblems, subs, instances, lists int
	found, lost, colored, uncolored, missing                         int
}

func (totals *coatTotals) add(t *testing.T, service *Service, filePath string) {
	t.Helper()

	coats, err := service.ListCoats(filePath)
	if err != nil {
		t.Fatalf("%s: %v", filePath, err)
	}

	for _, listed := range coats {
		resolved, err := service.ResolveCoat(filePath, listed.Key, nil)
		if err != nil {
			totals.errors++
			t.Errorf("%s %s: %v", filePath, listed.Key, err)

			continue
		}

		totals.coats++
		totals.count(resolved)
	}
}

func (totals *coatTotals) count(resolved Coat) {
	for _, layer := range resolved.Layers {
		totals.layers++
		totals.instances += len(layer.Instances)
		totals.lists += len(layer.Lists)
		switch layer.Role {
		case rolePattern:
			totals.patterns++
		case roleSub:
			totals.subs++
			totals.count(*layer.Sub)
		default:
			totals.emblems++
		}

		if layer.Role != roleSub && layer.Texture != "" {
			totals.found += boolCount(layer.Path != "")
			totals.lost += boolCount(layer.Path == "")
		}

		totals.missing += boolCount(strings.HasPrefix(layer.Texture, missingListMark))
		for _, css := range layer.Colors[min(1, len(layer.Colors)):] {
			totals.colored += boolCount(css != "")
			totals.uncolored += boolCount(css == "")
		}
	}
}

func boolCount(holds bool) int {
	if holds {
		return 1
	}

	return 0
}

func resolveFixture(t *testing.T, parts ...string) string {
	t.Helper()

	folder, err := filepath.Abs(filepath.Join(append([]string{"..", "..", "internal", "testdata"}, parts...)...))
	if err != nil {
		t.Fatal(err)
	}

	return folder
}

func createMod(t *testing.T, added map[string]string) app.Mod {
	t.Helper()

	folder := t.TempDir()
	if err := os.CopyFS(folder, os.DirFS(resolveFixture(t, "mods", "ck3"))); err != nil {
		t.Fatal(err)
	}

	writeFiles(t, folder, added)

	return app.Mod{ID: modID, Folder: folder}
}

func createInstall(t *testing.T) string {
	t.Helper()

	folder := t.TempDir()
	if err := os.CopyFS(folder, os.DirFS(resolveFixture(t, "ck3"))); err != nil {
		t.Fatal(err)
	}

	writeFiles(t, folder, map[string]string{listsPath: listsText})

	return folder
}

func writeFiles(t *testing.T, folder string, added map[string]string) {
	t.Helper()

	for rel, text := range added {
		target := filepath.Join(folder, rel)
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

	startApp()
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
	t.Cleanup(func() { _ = wsp.ServiceShutdown() })
	wsp.Open("w1")
	if _, err := wsp.OpenWorkspace(); err != nil {
		t.Fatal(err)
	}

	return &Service{Workspace: wsp}
}

func openFixture(t *testing.T) (*Service, string) {
	t.Helper()

	mod, install := createMod(t, modFiles), createInstall(t)

	return openService(t, "ck3", install, mod), mod.Folder
}

func mustResolveCoat(t *testing.T, service *Service, filePath, key string) Coat {
	t.Helper()

	resolved, err := service.ResolveCoat(filePath, key, nil)
	if err != nil {
		t.Fatal(err)
	}

	return resolved
}

func mustFindChild(t *testing.T, tree *jomini.Tree, parent int32, key string) int32 {
	t.Helper()

	child, ok := tree.FindChild(parent, key)
	if !ok {
		t.Fatalf("statement %d has no %s", parent, key)
	}

	return child
}

func makeEditor(t *testing.T, text string) func([]workspace.Edit, error) (string, *jomini.Tree) {
	t.Helper()

	return func(edits []workspace.Edit, err error) (string, *jomini.Tree) {
		t.Helper()

		if err != nil {
			t.Fatal(err)
		}

		lines := jomini.NewLines(text)
		byteEdits := make([]jomini.Edit, len(edits))
		for i, edit := range edits {
			byteEdits[i] = jomini.Edit{
				Span: jomini.ToSpan(text, lines, edit.Range),
				Text: edit.Text,
			}
		}

		after, err := jomini.Apply(text, byteEdits)
		if err != nil {
			t.Fatal(err)
		}

		parsed := jomini.Parse(after)
		if len(parsed.Diagnostics) > 0 {
			t.Fatalf("edited text has parse diagnostics %+v:\n%s", parsed.Diagnostics, after)
		}

		return after, parsed
	}
}

func listKeys(t *testing.T, tree *jomini.Tree, coatKey string) []string {
	t.Helper()

	coatStmt := mustFindChild(t, tree, 0, coatKey)
	var keys []string
	for child := range tree.Children(coatStmt) {
		keys = append(keys, tree.Unquoted(tree.Statements[child].Key))
	}

	return keys
}

func errOf(_ []workspace.Edit, err error) error {
	return err
}

const editedCoat = "x = {\n" + editedPattern + editedEmblem + editedSub + "}\n"

const (
	editedPattern = "\tpattern = \"pattern_bend.dds\"\n\tcolor1 = hsv { 0 1 1 }\n"
	editedEmblem  = "\tcolored_emblem = {\n\t\ttexture = \"lion.dds\"\n\t\tinstance = { position = { 0.5 0.5 } }\n\t}\n"
	editedSub     = "\tsub = { parent = crown }\n"
)

const (
	testShadingTexture = "gfx/coat_of_arms/coa_mask_texture.dds"
	testColorBlue      = "blue"
	testParentCrown    = "crown"
	testPatternSolid   = "pattern_solid.dds"
)

func TestLookupCoatRules(t *testing.T) {
	for _, gameID := range facts.Games() {
		rules, err := lookupCoatRules(gameID)
		if err != nil {
			t.Errorf("lookupCoatRules(%q) = %v, want nil", gameID, err)

			continue
		}

		if rules.Layers[layerRolePattern] == nil {
			t.Errorf("lookupCoatRules(%q) missing pattern layer", gameID)
		}
	}

	if _, err := lookupCoatRules("unknown"); err == nil {
		t.Error(`lookupCoatRules("unknown") = nil, want error`)
	}
}

func TestResolveCoatUnit(t *testing.T) {
	rules := mustCoatRules(t, "ck3")
	finder := makeCoatFinder()

	tests := []struct {
		name string
		text string
		want string
	}{
		{
			name: "pattern_alone",
			text: `x = { pattern = "pattern_bend.dds" color1 = "red" color2 = rgb { 0 0 255 } }`,
			want: "pattern pattern_bend.dds [r:rgba(255, 0, 0, 1) g:rgba(0, 0, 255, 1) b:]",
		},
		{
			name: "emblem_takes_the_coat_s_colors",
			text: `x = { color1 = "red" color2 = "blue" colored_emblem = { texture = "lion.dds" color2 = color1 color3 = "white" } }`,
			want: "colored_emblem lion.dds [rgba(255, 0, 0, 1) g:rgba(255, 0, 0, 1) r:rgba(255, 255, 255, 1)] 0:0.5,0.5 1,1",
		},
		{
			name: "textured_emblem_keeps_its_colors",
			text: `x = { textured_emblem = { texture = "shield.dds" } }`,
			want: "textured_emblem shield.dds 0:0.5,0.5 1,1",
		},
		{
			name: "texture_by_its_path",
			text: `x = { colored_emblem = { texture = "gfx/coat_of_arms/textured_emblems/shield.dds" } }`,
			want: "colored_emblem shield.dds [ g: r:] 0:0.5,0.5 1,1",
		},
		{
			name: "texture_that_is_missing",
			text: `x = { textured_emblem = { texture = "gone.dds" } }`,
			want: "textured_emblem ? 0:0.5,0.5 1,1",
		},
		{
			name: "deeper_instance_is_drawn_first",
			text: "@half = 0.5\nx = { textured_emblem = { instance = { scale = @half } instance = { position = { 0.2 0.3 } depth = 2 } } " +
				"textured_emblem = { instance = { depth = 1 scale = { a b } } } }",
			want: "textured_emblem ? 2:0.5,0.5 0.5,0.5 0:0.2,0.3 1,1 | textured_emblem ? 1:0.5,0.5 1,1",
		},
		{
			name: "mask",
			text: `x = { pattern = "pattern_bend.dds" textured_emblem = { mask = { 1 3 } } textured_emblem = { mask = { } } }`,
			want: "pattern pattern_bend.dds [r: g: b:] | textured_emblem ? mask r b 0:0.5,0.5 1,1 | " +
				"textured_emblem ? mask r g b 1:0.5,0.5 1,1",
		},
		{
			name: "sub_after_the_emblems",
			text: `x = { sub = { parent = crown color1 = "blue" instance = { offset = { 0.5 0 } } } textured_emblem = { } }`,
			want: "textured_emblem ? 0:0.5,0.5 1,1 | sub 1:0.5,0 1,1 (theirs pattern pattern_bend.dds [r:rgba(0, 0, 255, 1) g: b:] | " +
				"theirs colored_emblem crown.dds [rgba(0, 0, 255, 1) g: r:] 0:0.5,0.5 1,1)",
		},
		{
			name: "written_as_another",
			text: "x = crown",
			want: "theirs pattern pattern_bend.dds [r:rgba(255, 0, 0, 1) g: b:] | theirs colored_emblem crown.dds [rgba(255, 0, 0, 1) g: r:] 0:0.5,0.5 1,1",
		},
		{
			name: "lists",
			text: `x = { pattern = list "patterns" color1 = list "normal" color2 = list "gone" }`,
			want: "pattern pattern_solid.dds [r:rgba(0, 0, 255, 1) g: b:]",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			file := parseTestFile(1, test.text)
			got := resolveCoat(file, lastTopStmt(file.Tree), rules, nil, finder)
			if got.Width != 230 || got.Height != 200 || got.Shading == nil ||
				got.Shading.Path != testShadingTexture {
				t.Fatalf("resolveCoat(%q) size/shading = %dx%d %+v, want 230x200 with shading",
					test.text, got.Width, got.Height, got.Shading)
			}

			if layers := joinCoatLayers(got.Layers); layers != test.want {
				t.Errorf("resolveCoat(%q) layers = %q, want %q", test.text, layers, test.want)
			}
		})
	}
}

func TestResolveCoatWithPicks(t *testing.T) {
	rules := mustCoatRules(t, "ck3")
	finder := makeCoatFinder()

	file := parseTestFile(1, `x = { pattern = "pattern_bend.dds" color1 = list "all" }`)
	got := resolveCoat(file, 1, rules, nil, finder)

	const option = "white"
	if len(got.Layers[0].Lists) == 0 {
		t.Fatal("resolveCoat() returned no lists")
	}

	list := got.Layers[0].Lists[0]
	wantOptions := []string{"red", testColorBlue, option}
	if !slices.Equal(list.Options, wantOptions) || list.Picked != testColorBlue {
		t.Fatalf("resolveCoat() list = %+v, want options %q with blue picked", list, wantOptions)
	}

	picked := resolveCoat(file, 1, rules, []coatListPick{{Site: list.site, Option: option}}, finder)
	if picked.Layers[0].ColorNames[1] != option || picked.Layers[0].Lists[0].Picked != option {
		t.Errorf("resolveCoat() with pick %q = %+v, want %q", option, picked.Layers[0].ColorNames, option)
	}
}

func TestAddCoatLayerUnit(t *testing.T) {
	const textured = "textured_emblem"

	rules := mustCoatRules(t, "ck3")
	tests := []struct {
		name    string
		role    string
		after   func(resolved Coat) *coatSite
		options []string
		want    string
		wantErr bool
	}{
		{
			name:    "first",
			role:    textured,
			after:   func(Coat) *coatSite { return nil },
			options: []string{"shield.dds"},
			want: "x = {\n\ttextured_emblem = {\n\t\ttexture = \"shield.dds\"\n" +
				"\t\tinstance = { position = { 0.5 0.5 } scale = { 0.5 0.5 } }\n\t}\n" + editedPattern + editedEmblem + editedSub + "}\n",
		},
		{
			name:    "after_another",
			role:    layerRoleSub,
			after:   func(resolved Coat) *coatSite { return &resolved.Layers[2].site },
			options: []string{testParentCrown, "x"},
			want: "x = {\n" + editedPattern + editedEmblem + editedSub +
				"\tsub = {\n\t\tparent = \"crown\"\n\t\tinstance = { offset = { 0.25 0.25 } scale = { 0.5 0.5 } }\n\t}\n}\n",
		},
		{
			name:    "second_pattern",
			role:    layerRolePattern,
			after:   func(Coat) *coatSite { return nil },
			options: []string{"pattern_bend.dds", testPatternSolid},
			wantErr: true,
		},
		{
			name:    "after_a_parent_s",
			role:    textured,
			after:   func(resolved Coat) *coatSite { return &resolved.Layers[2].Sub.Layers[0].site },
			options: []string{"shield.dds"},
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := editCoatUnit(t, func(file coatFileTree, resolved Coat) ([]jomini.Edit, error) {
				return addCoatLayer(file, resolved.site, rules, test.role, test.after(resolved), test.options)
			})
			if (err != nil) != test.wantErr || got != test.want {
				t.Errorf("addCoatLayer() = %q, %v, want %q, wantErr=%t", got, err, test.want, test.wantErr)
			}
		})
	}
}

func TestAddCoatLayerAlias(t *testing.T) {
	rules := mustCoatRules(t, "ck3")
	file := parseTestFile(1, "x = crown")
	resolved := resolveCoat(file, 1, rules, nil, makeCoatFinder())

	if edits, err := addCoatLayer(file, resolved.site, rules, layerRoleSub, nil, []string{testParentCrown}); err == nil {
		t.Errorf("addCoatLayer() on alias coat = %+v, want error", edits)
	}
}

func TestMoveCoatLayerUnit(t *testing.T) {
	got, err := editCoatUnit(t, func(file coatFileTree, resolved Coat) ([]jomini.Edit, error) {
		return moveCoatLayer(file, resolved.Layers[2].site, resolved.Layers[1].site)
	})
	want := "x = {\n" + editedPattern + editedSub + editedEmblem + "}\n"
	if err != nil || got != want {
		t.Errorf("moveCoatLayer() = %q, %v, want %q", got, err, want)
	}
}

func TestAddCoatInstancesUnit(t *testing.T) {
	rules := mustCoatRules(t, "ck3")
	got, err := editCoatUnit(t, func(file coatFileTree, resolved Coat) ([]jomini.Edit, error) {
		return addCoatInstances(file, rules, []coatSite{resolved.Layers[1].site, resolved.Layers[2].site})
	})
	want := strings.NewReplacer(
		"0.5 } }\n", "0.5 } }\n\t\tinstance = { position = { 0.5 0.5 } scale = { 0.5 0.5 } }\n",
		"crown }", "crown instance = { offset = { 0.25 0.25 } scale = { 0.5 0.5 } } }",
	).Replace(editedCoat)
	if err != nil || got != want {
		t.Errorf("addCoatInstances() = %q, %v, want %q", got, err, want)
	}

	if _, err := editCoatUnit(t, func(file coatFileTree, resolved Coat) ([]jomini.Edit, error) {
		return addCoatInstances(file, rules, []coatSite{resolved.Layers[0].site})
	}); err == nil {
		t.Error("addCoatInstances() on pattern = nil error, want error")
	}
}

func TestSetCoatPropertiesUnit(t *testing.T) {
	rules := mustCoatRules(t, "ck3")
	rotation := 45.0
	tests := []struct {
		name       string
		properties func(resolved Coat) []coatPropertyEdit
		old, next  string
	}{
		{
			name: "of_the_coat",
			properties: func(resolved Coat) []coatPropertyEdit {
				site := resolved.site

				return []coatPropertyEdit{
					{Site: site, Key: layerRolePattern, Text: testPatternSolid},
					{Site: site, Key: "color1", Color: &jomini.RGBA{B: 1, A: 1}},
					{Site: site, Key: "color2", Color: &jomini.RGBA{R: 1, G: 0.5, A: 1}},
					{Site: site, Key: "color4"},
				}
			},
			old:  "bend.dds\"\n\tcolor1 = hsv { 0 1 1 }\n",
			next: "solid.dds\"\n\tcolor1 = hsv { 0.67 1 1 }\n\tcolor2 = rgb { 255 128 0 }\n",
		},
		{
			name: "of_an_instance_and_its_layer",
			properties: func(resolved Coat) []coatPropertyEdit {
				instance := *resolved.Layers[1].Instances[0].site

				return []coatPropertyEdit{
					{Site: instance, Key: "position", Numbers: []float64{0.1 + 0.2, 0.75}},
					{Site: instance, Key: "rotation", Number: &rotation},
					{Site: resolved.Layers[1].site, Key: "mask", Numbers: []float64{1}},
				}
			},
			old:  "\t\tinstance = { position = { 0.5 0.5 } }",
			next: "\t\tmask = { 1 }\n\t\tinstance = { position = { 0.3 0.75 } rotation = 45 }",
		},
		{
			name: "deleted",
			properties: func(resolved Coat) []coatPropertyEdit {
				return []coatPropertyEdit{{Site: resolved.site, Key: "color1"}}
			},
			old: "\tcolor1 = hsv { 0 1 1 }\n",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := editCoatUnit(t, func(file coatFileTree, resolved Coat) ([]jomini.Edit, error) {
				return setCoatProperties(file, rules, test.properties(resolved))
			})
			want := strings.Replace(editedCoat, test.old, test.next, 1)
			if err != nil || got != want {
				t.Errorf("setCoatProperties() = %q, %v, want %q", got, err, want)
			}
		})
	}
}

func TestDeleteCoatBlocksUnit(t *testing.T) {
	tests := []struct {
		name    string
		sites   func(resolved Coat) []coatSite
		want    string
		wantErr bool
	}{
		{
			name: "layer_and_its_instance",
			sites: func(resolved Coat) []coatSite {
				return []coatSite{*resolved.Layers[1].Instances[0].site, resolved.Layers[1].site}
			},
			want: "x = {\n" + editedPattern + editedSub + "}\n",
		},
		{
			name:  "coat",
			sites: func(resolved Coat) []coatSite { return []coatSite{resolved.site} },
		},
		{
			name: "site_of_another_text",
			sites: func(resolved Coat) []coatSite {
				resolved.site.Span.End++

				return []coatSite{resolved.site}
			},
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := editCoatUnit(t, func(file coatFileTree, resolved Coat) ([]jomini.Edit, error) {
				return deleteCoatBlocks(file, test.sites(resolved))
			})
			if (err != nil) != test.wantErr || got != test.want {
				t.Errorf("deleteCoatBlocks() = %q, %v, want %q, wantErr=%t", got, err, test.want, test.wantErr)
			}
		})
	}
}

func TestPasteCoatUnit(t *testing.T) {
	const want = "x = {\n\tpattern=\"a.dds\"\n\tcolored_emblem={\n\t\ttexture=\"b.dds\"\n\t}\n}\n"

	rules := mustCoatRules(t, "ck3")
	tests := []struct {
		script  string
		want    string
		wantErr bool
	}{
		{script: "coa_copied={\n  pattern=\"a.dds\"\n  colored_emblem={\n  texture=\"b.dds\"\n  }\n}", want: want},
		{script: "pattern=\"a.dds\"\ncolored_emblem={\ntexture=\"b.dds\"\n}", want: want},
		{script: "a text that was copied", wantErr: true},
		{script: `{ pattern = "a.dds"`, wantErr: true},
	}

	for _, test := range tests {
		got, err := editCoatUnit(t, func(file coatFileTree, resolved Coat) ([]jomini.Edit, error) {
			return pasteCoat(file, resolved.site, rules, test.script)
		})
		if (err != nil) != test.wantErr || got != test.want {
			t.Errorf("pasteCoat(%q) = %q, %v, want %q, wantErr=%t", test.script, got, err, test.want, test.wantErr)
		}
	}
}

func TestBuildCoatUnit(t *testing.T) {
	rules := mustCoatRules(t, "ck3")
	patterns := []string{"pattern_bend.dds", testPatternSolid}
	tests := []struct {
		label    string
		script   string
		wantKey  string
		wantText string
		wantErr  bool
	}{
		{
			label:    "House Ærn's Arms",
			wantKey:  "house_rn_s_arms",
			wantText: "house_rn_s_arms = {\n\tpattern = \"pattern_solid.dds\"\n\tcolor1 = \"white\"\n\tcolor2 = \"black\"\n}\n",
		},
		{
			label:    "pasted",
			script:   "\tpattern=\"a.dds\"\n\tcolored_emblem={\n\t\ttexture=\"b.dds\"\n\t}\n",
			wantKey:  "pasted",
			wantText: "pasted = {\n\tpattern=\"a.dds\"\n\tcolored_emblem={\n\t\ttexture=\"b.dds\"\n\t}\n}\n",
		},
		{label: "bad", script: "no coat", wantErr: true},
		{label: "!", wantErr: true},
	}

	for _, test := range tests {
		key, text, err := buildCoat(rules, test.label, test.script, patterns)
		if (err != nil) != test.wantErr || key != test.wantKey || text != test.wantText {
			t.Errorf("buildCoat(%q, %q) = %q, %q, %v, want %q, %q, wantErr=%t",
				test.label, test.script, key, text, err, test.wantKey, test.wantText, test.wantErr)
		}
	}
}

func TestCoatTextUnit(t *testing.T) {
	const text = "@third = 0.3\n@other = 1\n@large = @[third * 2]\nk_Sweden = {\n\tsub = { parent = crown instance = { scale = @large } }\n}\n"

	file := parseTestFile(1, text)
	stmt := lastTopStmt(file.Tree)
	site := coatSite{File: file.ID, Span: file.Tree.Statements[stmt].Span}
	got, err := coatText(file, site)
	want := "@third = 0.3\n@large = @[third * 2]\nk_Sweden = {\n\tsub = { parent = crown instance = { scale = @large } }\n}\n"
	if err != nil || got != want {
		t.Errorf("coatText() = %q, %v, want %q", got, err, want)
	}
}

type testCoatFinder struct {
	coats    map[string]testCoatRef
	colors   map[string]jomini.RGBA
	textures map[string]string
	lists    map[string]testCoatRef
	files    map[string]coatFileTree
}

type testCoatRef struct {
	file coatFileTree
	stmt int32
}

func (f testCoatFinder) Coat(key string) (coatFileTree, int32) {
	ref := f.coats[key]

	return ref.file, ref.stmt
}

func (f testCoatFinder) Color(key string) (jomini.RGBA, bool) {
	color, ok := f.colors[key]

	return color, ok
}

func (f testCoatFinder) Texture(relativePath string) (string, bool) {
	texturePath, ok := f.textures[relativePath]

	return texturePath, ok
}

func (f testCoatFinder) List(key string) (coatFileTree, int32) {
	ref := f.lists[key]

	return ref.file, ref.stmt
}

func (f testCoatFinder) File(relativePath string) coatFileTree {
	return f.files[relativePath]
}

func (f testCoatFinder) LocateSite(coatSite) (workspace.Place, *jomini.Tree, jomini.Range) {
	return workspace.Place{}, nil, jomini.Range{}
}

func (f testCoatFinder) FormatListID(coatSite) string { return "" }

func parseTestFile(id int32, text string) coatFileTree {
	return coatFileTree{ID: id, Tree: jomini.Parse(text)}
}

func lastTopStmt(tree *jomini.Tree) int32 {
	top := slices.Collect(tree.Children(0))

	return top[len(top)-1]
}

func makeCoatFinder() testCoatFinder {
	crownFile := parseTestFile(2, `crown = { pattern = "pattern_bend.dds" color1 = "red" colored_emblem = { texture = "crown.dds" } }`)
	listFile := parseTestFile(3, `
patterns = { 1 = "pattern_bend.dds" 2 = "pattern_solid.dds" }
normal = { 5 = "red" 20 = "blue" special_selection = { trigger = { always = yes } 90 = "white" } }
all = { 1 = "red" 2 = list "normal" }
`)
	atlasFile := parseTestFile(4, "atlas = { tile_size = { 230 200 } }\natlas = { tile_size = { 88 88 } }\n")
	listTop := slices.Collect(listFile.Tree.Children(0))

	return testCoatFinder{
		coats: map[string]testCoatRef{
			testParentCrown: {file: crownFile, stmt: 1},
		},
		lists: map[string]testCoatRef{
			"patterns": {file: listFile, stmt: listTop[0]},
			"normal":   {file: listFile, stmt: listTop[1]},
			"all":      {file: listFile, stmt: listTop[2]},
		},
		colors: map[string]jomini.RGBA{
			"red":         {R: 1, G: 0, B: 0, A: 1},
			testColorBlue: {R: 0, G: 0, B: 1, A: 1},
			"white":       {R: 1, G: 1, B: 1, A: 1},
		},
		textures: map[string]string{
			"gfx/coat_of_arms/patterns/pattern_bend.dds":   "gfx/coat_of_arms/patterns/pattern_bend.dds",
			"gfx/coat_of_arms/patterns/pattern_solid.dds":  "gfx/coat_of_arms/patterns/pattern_solid.dds",
			"gfx/coat_of_arms/colored_emblems/lion.dds":    "gfx/coat_of_arms/colored_emblems/lion.dds",
			"gfx/coat_of_arms/colored_emblems/crown.dds":   "gfx/coat_of_arms/colored_emblems/crown.dds",
			"gfx/coat_of_arms/textured_emblems/shield.dds": "gfx/coat_of_arms/textured_emblems/shield.dds",
			testShadingTexture:                             testShadingTexture,
		},
		files: map[string]coatFileTree{
			"common/coat_of_arms/options/atlases.txt": atlasFile,
		},
	}
}

func mustCoatRules(t *testing.T, gameID string) coatRules {
	t.Helper()

	rules, err := lookupCoatRules(gameID)
	if err != nil {
		t.Fatalf("lookupCoatRules(%q) = %v", gameID, err)
	}

	return rules
}

func editCoatUnit(
	t *testing.T,
	edit func(file coatFileTree, resolved Coat) ([]jomini.Edit, error),
) (string, error) {
	t.Helper()

	file := parseTestFile(1, editedCoat)
	resolved := resolveCoat(file, 1, mustCoatRules(t, "ck3"), nil, makeCoatFinder())
	edits, err := edit(file, resolved)
	if err != nil {
		return "", err
	}

	after, err := jomini.Apply(file.Tree.Src, edits)
	if err != nil {
		t.Fatalf("jomini.Apply() returned an error: %v", err)
	}

	return after, nil
}

func joinCoatLayers(layers []Layer) string {
	var joined []string
	for _, layer := range layers {
		var parts []string
		if !layer.isOwn {
			parts = append(parts, "theirs")
		}

		parts = append(parts, layer.Role)
		if layer.Sub == nil {
			base := "?"
			if layer.Path != "" {
				base = path.Base(layer.Path)
			}

			parts = append(parts, cmp.Or(base, "?"))
		}

		if layer.Recolor != nil {
			parts = append(parts, coatRecolorText(layer))
		}

		if len(layer.MaskChannels) > 0 {
			parts = append(parts, "mask", strings.Join(layer.MaskChannels, " "))
		}

		for _, instance := range layer.Instances {
			parts = append(parts, fmt.Sprintf("%d:%v,%v %v,%v", instance.Rank,
				instance.Position[0], instance.Position[1], instance.Scale[0], instance.Scale[1]))
		}

		if layer.Sub != nil {
			parts = append(parts, "("+joinCoatLayers(layer.Sub.Layers)+")")
		}

		joined = append(joined, strings.Join(parts, " "))
	}

	return strings.Join(joined, " | ")
}

func coatRecolorText(layer Layer) string {
	var colors []string
	if layer.Role != layerRolePattern {
		colors = append(colors, layer.Recolor.Start)
	}

	for _, blend := range layer.Recolor.Blends {
		colors = append(colors, blend.Channel+":"+blend.Color)
	}

	return "[" + strings.Join(colors, " ") + "]"
}
