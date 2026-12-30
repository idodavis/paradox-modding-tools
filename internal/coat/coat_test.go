package coat

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strings"
	"testing"

	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/jomini"
)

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

func TestLookupRules(t *testing.T) {
	for _, game := range facts.Games() {
		if _, err := facts.Rows[Rules](game, "coats"); err != nil {
			t.Errorf("facts.Rows[Rules](%q, coats) error: %v", game, err)
		}

		rules, ok := LookupRules(game)
		if !ok {
			t.Errorf("LookupRules(%q) = false, want true", game)

			continue
		}

		if rules.Layers[RolePattern] == nil {
			t.Errorf("LookupRules(%q) missing pattern layer", game)
		}
	}

	if _, ok := LookupRules("unknown"); ok {
		t.Error(`LookupRules("unknown") = true, want false`)
	}
}

func TestResolve(t *testing.T) {
	rules := mustRules(t, "ck3")
	finder := makeCoatFinder()

	tests := []struct {
		name string
		text string
		want string
	}{
		{
			name: "pattern_alone",
			text: `x = { pattern = "pattern_bend.dds" color1 = "red" color2 = rgb { 0 0 255 } }`,
			want: "pattern pattern_bend.dds [r:red g:0,0,1 b:]",
		},
		{
			name: "emblem_takes_the_coat_s_colors",
			text: `x = { color1 = "red" color2 = "blue" colored_emblem = { texture = "lion.dds" color2 = color1 color3 = "white" } }`,
			want: "colored_emblem lion.dds [red g:red r:white] 0:0.5,0.5 1,1",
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
			want: "textured_emblem ? 0:0.5,0.5 1,1 | sub 1:0.5,0 1,1 (theirs pattern pattern_bend.dds [r:blue g: b:] | " +
				"theirs colored_emblem crown.dds [blue g: r:] 0:0.5,0.5 1,1)",
		},
		{
			name: "written_as_another",
			text: "x = crown",
			want: "theirs pattern pattern_bend.dds [r:red g: b:] | theirs colored_emblem crown.dds [red g: r:] 0:0.5,0.5 1,1",
		},
		{
			name: "lists",
			text: `x = { pattern = list "patterns" color1 = list "normal" color2 = list "gone" }`,
			want: "pattern pattern_solid.dds [r:blue g: b:]",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			file := parseTestFile(1, test.text)
			got := Resolve(file, lastTopStmt(file.Tree), rules, nil, finder)
			if got.Width != 230 || got.Height != 200 || got.Shading == nil ||
				got.Shading.TexturePath != testShadingTexture {
				t.Fatalf("Resolve(%q) size/shading = %dx%d %+v, want 230x200 with shading",
					test.text, got.Width, got.Height, got.Shading)
			}

			if layers := joinLayers(got.Layers); layers != test.want {
				t.Errorf("Resolve(%q) layers = %q, want %q", test.text, layers, test.want)
			}
		})
	}
}

func TestResolveWithPicks(t *testing.T) {
	rules := mustRules(t, "ck3")
	finder := makeCoatFinder()

	file := parseTestFile(1, `x = { pattern = "pattern_bend.dds" color1 = list "all" }`)
	got := Resolve(file, 1, rules, nil, finder)

	const option = "white"
	list := got.Layers[0].Colors[0].List
	wantOptions := []string{"red", testColorBlue, option}
	if list == nil || !slices.Equal(list.Options, wantOptions) || list.Picked != testColorBlue {
		t.Fatalf("Resolve() list = %+v, want options %q with blue picked", list, wantOptions)
	}

	picked := Resolve(file, 1, rules, []ListPick{{Site: list.Site, Option: option}}, finder)
	if color := picked.Layers[0].Colors[0]; color.Name != option || color.List.Picked != option {
		t.Errorf("Resolve() with pick %q = %+v, want %q", option, color, option)
	}
}

func TestAddLayer(t *testing.T) {
	const textured LayerRole = "textured_emblem"

	rules := mustRules(t, "ck3")
	tests := []struct {
		name    string
		role    LayerRole
		after   func(resolved Coat) *Site
		options []string
		want    string
		wantErr bool
	}{
		{
			name:    "first",
			role:    textured,
			after:   func(Coat) *Site { return nil },
			options: []string{"shield.dds"},
			want: "x = {\n\ttextured_emblem = {\n\t\ttexture = \"shield.dds\"\n" +
				"\t\tinstance = { position = { 0.5 0.5 } scale = { 0.5 0.5 } }\n\t}\n" + editedPattern + editedEmblem + editedSub + "}\n",
		},
		{
			name:    "after_another",
			role:    RoleSub,
			after:   func(resolved Coat) *Site { return &resolved.Layers[2].Site },
			options: []string{testParentCrown, "x"},
			want: "x = {\n" + editedPattern + editedEmblem + editedSub +
				"\tsub = {\n\t\tparent = \"crown\"\n\t\tinstance = { offset = { 0.25 0.25 } scale = { 0.5 0.5 } }\n\t}\n}\n",
		},
		{
			name:    "second_pattern",
			role:    RolePattern,
			after:   func(Coat) *Site { return nil },
			options: []string{"pattern_bend.dds", testPatternSolid},
			wantErr: true,
		},
		{
			name:    "after_a_parent_s",
			role:    textured,
			after:   func(resolved Coat) *Site { return &resolved.Layers[2].Coat.Layers[0].Site },
			options: []string{"shield.dds"},
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := editCoat(t, func(file FileTree, resolved Coat) ([]jomini.Edit, error) {
				return AddLayer(file, resolved.Site, rules, test.role, test.after(resolved), test.options)
			})
			if (err != nil) != test.wantErr || got != test.want {
				t.Errorf("AddLayer() = %q, %v, want %q, wantErr=%t", got, err, test.want, test.wantErr)
			}
		})
	}
}

func TestAddLayerAlias(t *testing.T) {
	rules := mustRules(t, "ck3")
	file := parseTestFile(1, "x = crown")
	resolved := Resolve(file, 1, rules, nil, makeCoatFinder())

	if edits, err := AddLayer(file, resolved.Site, rules, RoleSub, nil, []string{testParentCrown}); err == nil {
		t.Errorf("AddLayer() on alias coat = %+v, want error", edits)
	}
}

func TestMoveLayer(t *testing.T) {
	got, err := editCoat(t, func(file FileTree, resolved Coat) ([]jomini.Edit, error) {
		return MoveLayer(file, resolved.Layers[2].Site, resolved.Layers[1].Site)
	})
	want := "x = {\n" + editedPattern + editedSub + editedEmblem + "}\n"
	if err != nil || got != want {
		t.Errorf("MoveLayer() = %q, %v, want %q", got, err, want)
	}
}

func TestAddInstances(t *testing.T) {
	rules := mustRules(t, "ck3")
	got, err := editCoat(t, func(file FileTree, resolved Coat) ([]jomini.Edit, error) {
		return AddInstances(file, rules, []Site{resolved.Layers[1].Site, resolved.Layers[2].Site})
	})
	want := strings.NewReplacer(
		"0.5 } }\n", "0.5 } }\n\t\tinstance = { position = { 0.5 0.5 } scale = { 0.5 0.5 } }\n",
		"crown }", "crown instance = { offset = { 0.25 0.25 } scale = { 0.5 0.5 } } }",
	).Replace(editedCoat)
	if err != nil || got != want {
		t.Errorf("AddInstances() = %q, %v, want %q", got, err, want)
	}

	if _, err := editCoat(t, func(file FileTree, resolved Coat) ([]jomini.Edit, error) {
		return AddInstances(file, rules, []Site{resolved.Layers[0].Site})
	}); err == nil {
		t.Error("AddInstances() on pattern = nil error, want error")
	}
}

func TestSetProperties(t *testing.T) {
	rules := mustRules(t, "ck3")
	rotation := 45.0
	tests := []struct {
		name       string
		properties func(resolved Coat) []Property
		old, next  string
	}{
		{
			name: "of_the_coat",
			properties: func(resolved Coat) []Property {
				site := resolved.Layers[0].BlockSite

				return []Property{
					{Site: site, Key: string(RolePattern), Text: testPatternSolid},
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
			properties: func(resolved Coat) []Property {
				instance := *resolved.Layers[1].Instances[0].Site

				return []Property{
					{Site: instance, Key: "position", Numbers: []float64{0.1 + 0.2, 0.75}},
					{Site: instance, Key: "rotation", Number: &rotation},
					{Site: resolved.Layers[1].BlockSite, Key: "mask", Numbers: []float64{1}},
				}
			},
			old:  "\t\tinstance = { position = { 0.5 0.5 } }",
			next: "\t\tmask = { 1 }\n\t\tinstance = { position = { 0.3 0.75 } rotation = 45 }",
		},
		{
			name:       "deleted",
			properties: func(resolved Coat) []Property { return []Property{{Site: resolved.Site, Key: "color1"}} },
			old:        "\tcolor1 = hsv { 0 1 1 }\n",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := editCoat(t, func(file FileTree, resolved Coat) ([]jomini.Edit, error) {
				return SetProperties(file, rules, test.properties(resolved))
			})
			want := strings.Replace(editedCoat, test.old, test.next, 1)
			if err != nil || got != want {
				t.Errorf("SetProperties() = %q, %v, want %q", got, err, want)
			}
		})
	}
}

func TestDeleteBlocks(t *testing.T) {
	tests := []struct {
		name    string
		sites   func(resolved Coat) []Site
		want    string
		wantErr bool
	}{
		{
			name: "layer_and_its_instance",
			sites: func(resolved Coat) []Site {
				return []Site{*resolved.Layers[1].Instances[0].Site, resolved.Layers[1].Site}
			},
			want: "x = {\n" + editedPattern + editedSub + "}\n",
		},
		{
			name:  "coat",
			sites: func(resolved Coat) []Site { return []Site{resolved.Site} },
		},
		{
			name: "site_of_another_text",
			sites: func(resolved Coat) []Site {
				resolved.Site.Span.End++

				return []Site{resolved.Site}
			},
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := editCoat(t, func(file FileTree, resolved Coat) ([]jomini.Edit, error) {
				return DeleteBlocks(file, test.sites(resolved))
			})
			if (err != nil) != test.wantErr || got != test.want {
				t.Errorf("DeleteBlocks() = %q, %v, want %q, wantErr=%t", got, err, test.want, test.wantErr)
			}
		})
	}
}

func TestPaste(t *testing.T) {
	const want = "x = {\n\tpattern=\"a.dds\"\n\tcolored_emblem={\n\t\ttexture=\"b.dds\"\n\t}\n}\n"

	rules := mustRules(t, "ck3")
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
		got, err := editCoat(t, func(file FileTree, resolved Coat) ([]jomini.Edit, error) {
			return Paste(file, resolved.Site, rules, test.script)
		})
		if (err != nil) != test.wantErr || got != test.want {
			t.Errorf("Paste(%q) = %q, %v, want %q, wantErr=%t", test.script, got, err, test.want, test.wantErr)
		}
	}
}

func TestBuild(t *testing.T) {
	rules := mustRules(t, "ck3")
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
		key, text, err := Build(rules, test.label, test.script, patterns)
		if (err != nil) != test.wantErr || key != test.wantKey || text != test.wantText {
			t.Errorf("Build(%q, %q) = %q, %q, %v, want %q, %q, wantErr=%t",
				test.label, test.script, key, text, err, test.wantKey, test.wantText, test.wantErr)
		}
	}
}

func TestText(t *testing.T) {
	const text = "@third = 0.3\n@other = 1\n@large = @[third * 2]\nk_Sweden = {\n\tsub = { parent = crown instance = { scale = @large } }\n}\n"

	file := parseTestFile(1, text)
	stmt := lastTopStmt(file.Tree)
	site := Site{File: file.ID, Span: file.Tree.Statements[stmt].Span}
	got, err := Text(file, site)
	want := "@third = 0.3\n@large = @[third * 2]\nk_Sweden = {\n\tsub = { parent = crown instance = { scale = @large } }\n}\n"
	if err != nil || got != want {
		t.Errorf("Text() = %q, %v, want %q", got, err, want)
	}
}

type testFinder struct {
	coats    map[string]testRef
	colors   map[string]jomini.RGBA
	textures map[string]string
	lists    map[string]testRef
	files    map[string]FileTree
}

type testRef struct {
	file FileTree
	stmt int32
}

func (f testFinder) Coat(key string) (FileTree, int32) {
	ref := f.coats[key]

	return ref.file, ref.stmt
}

func (f testFinder) Color(key string) (jomini.RGBA, bool) {
	color, ok := f.colors[key]

	return color, ok
}

func (f testFinder) Texture(relativePath string) (string, bool) {
	texturePath, ok := f.textures[relativePath]

	return texturePath, ok
}

func (f testFinder) List(key string) (FileTree, int32) {
	ref := f.lists[key]

	return ref.file, ref.stmt
}

func (f testFinder) File(relativePath string) FileTree {
	return f.files[relativePath]
}

func parseTestFile(id int32, text string) FileTree {
	return FileTree{ID: id, Tree: jomini.Parse(text)}
}

func lastTopStmt(tree *jomini.Tree) int32 {
	top := slices.Collect(tree.Children(0))

	return top[len(top)-1]
}

func makeCoatFinder() testFinder {
	crownFile := parseTestFile(2, `crown = { pattern = "pattern_bend.dds" color1 = "red" colored_emblem = { texture = "crown.dds" } }`)
	listFile := parseTestFile(3, `
patterns = { 1 = "pattern_bend.dds" 2 = "pattern_solid.dds" }
normal = { 5 = "red" 20 = "blue" special_selection = { trigger = { always = yes } 90 = "white" } }
all = { 1 = "red" 2 = list "normal" }
`)
	atlasFile := parseTestFile(4, "atlas = { tile_size = { 230 200 } }\natlas = { tile_size = { 88 88 } }\n")
	listTop := slices.Collect(listFile.Tree.Children(0))

	return testFinder{
		coats: map[string]testRef{
			testParentCrown: {file: crownFile, stmt: 1},
		},
		lists: map[string]testRef{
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
		files: map[string]FileTree{
			"common/coat_of_arms/options/atlases.txt": atlasFile,
		},
	}
}

func mustRules(t *testing.T, game string) Rules {
	t.Helper()

	rules, ok := LookupRules(game)
	if !ok {
		t.Fatalf("LookupRules(%q) = false", game)
	}

	return rules
}

func editCoat(
	t *testing.T,
	edit func(file FileTree, resolved Coat) ([]jomini.Edit, error),
) (string, error) {
	t.Helper()

	file := parseTestFile(1, editedCoat)
	resolved := Resolve(file, 1, mustRules(t, "ck3"), nil, makeCoatFinder())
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

func joinLayers(layers []Layer) string {
	var joined []string
	for _, layer := range layers {
		var parts []string
		if !layer.IsOwn {
			parts = append(parts, "theirs")
		}

		parts = append(parts, string(layer.Role))
		if layer.Coat == nil {
			base := "?"
			if layer.Texture.Path != "" {
				base = path.Base(layer.Texture.Path)
			}

			parts = append(parts, cmp.Or(base, "?"))
		}

		if layer.Recolor != nil {
			parts = append(parts, recolorText(layer))
		}

		if layer.Mask != nil {
			parts = append(parts, "mask", strings.Join(layer.Mask.Channels, " "))
		}

		for _, instance := range layer.Instances {
			parts = append(parts, fmt.Sprintf("%d:%v,%v %v,%v", instance.DrawOrder,
				instance.Position[0], instance.Position[1], instance.Scale[0], instance.Scale[1]))
		}

		if layer.Coat != nil {
			parts = append(parts, "("+joinLayers(layer.Coat.Layers)+")")
		}

		joined = append(joined, strings.Join(parts, " "))
	}

	return strings.Join(joined, " | ")
}

func recolorText(layer Layer) string {
	labels := map[*jomini.RGBA]string{}
	for _, color := range layer.Colors {
		if color.Color == nil {
			continue
		}

		label := color.Name
		if label == "" {
			label = fmt.Sprintf("%v,%v,%v", color.Color.R, color.Color.G, color.Color.B)
		}

		labels[color.Color] = label
	}

	var colors []string
	if layer.Role != RolePattern {
		colors = append(colors, labels[layer.Recolor.Base])
	}

	for _, blend := range layer.Recolor.Blends {
		colors = append(colors, blend.Channel+":"+labels[blend.Color])
	}

	return "[" + strings.Join(colors, " ") + "]"
}
