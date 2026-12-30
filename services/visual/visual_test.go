package visual

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/editor"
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

	wsp := &workspace.Service{Config: config, Build: "test"}
	t.Cleanup(wsp.Close)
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

func makeEditor(t *testing.T, text string) func([]editor.Edit, error) (string, *jomini.Tree) {
	t.Helper()

	return func(edits []editor.Edit, err error) (string, *jomini.Tree) {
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

		after := jomini.ApplyEdits(text, byteEdits)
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

func errOf(_ []editor.Edit, err error) error {
	return err
}
