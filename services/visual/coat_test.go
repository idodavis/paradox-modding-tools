package visual

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/loadorder"
)

func TestService_ResolveCoat(t *testing.T) {
	tests := []struct {
		name string
		text string
		want string
	}{
		{
			name: "pattern_alone", text: `x = { pattern = "pattern_bend.dds" color1 = "red" color2 = rgb { 0 0 255 } }`,
			want: "pattern pattern_bend.dds [r:red g:0,0,1 b:]",
		},
		{
			name: "emblem_takes_the_coat_s_colors",
			text: `x = { color1 = "red" color2 = "blue" colored_emblem = { texture = "lion.dds" color2 = color1 color3 = "white" } }`,
			want: "colored_emblem lion.dds [red g:red r:white] 0:0.5,0.5 1,1",
		},
		{
			name: "textured_emblem_keeps_its_colors", text: `x = { textured_emblem = { texture = "shield.dds" } }`,
			want: "textured_emblem shield.dds 0:0.5,0.5 1,1",
		},
		{
			name: "texture_by_its_path",
			text: `x = { colored_emblem = { texture = "gfx/coat_of_arms/textured_emblems/shield.dds" } }`,
			want: "colored_emblem shield.dds [ g: r:] 0:0.5,0.5 1,1",
		},
		{
			name: "texture_that_is_missing", text: `x = { textured_emblem = { texture = "gone.dds" } }`,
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
			name: "written_as_another", text: "x = crown",
			want: "theirs pattern pattern_bend.dds [r:red g: b:] | theirs colored_emblem crown.dds [red g: r:] 0:0.5,0.5 1,1",
		},
		{
			name: "lists", text: `x = { pattern = list "patterns" color1 = list "normal" color2 = list "gone" }`,
			want: "pattern pattern_solid.dds [r:blue g: b:]",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service, _, modFolder := makeService(t, nil, map[string]string{coatPath: test.text})
			coat, err := service.ResolveCoat(files.Join(modFolder, coatPath), 1, nil)
			if err != nil {
				t.Fatalf("ResolveCoat() returned an error: %v", err)
			}

			if got := joinLayers(coat.Layers); got != test.want {
				t.Errorf("ResolveCoat() of %s gives the layers\n%s, want\n%s", test.text, got, test.want)
			}
		})
	}
}

func TestService_ResolveCoatOfLine(t *testing.T) {
	const text = "@size = 1\nfirst = { color1 = red }\n\ntemplate = {\n\tinner = {\n\t}\n}\nlast = { }\nlast = { color1 = blue }\n"
	service, _, modFolder := makeService(t, nil, map[string]string{coatPath: text, "common/traits/a.txt": "x = { }"})

	tests := []struct {
		line       int
		want       string
		wantScript string
	}{
		{line: 1, want: "first", wantScript: "color1 = red"},
		{line: 3, want: "first", wantScript: "color1 = red"},
		{line: 6, want: "inner"},
		{line: 8, want: "last"},
		{line: 20, want: "last", wantScript: "color1 = blue"},
	}

	for _, test := range tests {
		coat, err := service.ResolveCoat(files.Join(modFolder, coatPath), test.line, nil)
		if err != nil || coat.Key != test.want || coat.Script != test.wantScript {
			t.Errorf("ResolveCoat(%d) = the coat %s with the script %q, %v, want %s with %q",
				test.line, coat.Key, coat.Script, err, test.want, test.wantScript)
		}
	}

	if coat, err := service.ResolveCoat(files.Join(modFolder, "common/traits/a.txt"), 1, nil); err == nil {
		t.Errorf("ResolveCoat() of a file of traits = %s, want an error", coat.Key)
	}
}

func TestService_ResolveCoatWithPicks(t *testing.T) {
	// The options of normal are those of a list in the list all.
	service, _, modFolder := makeService(t, nil, map[string]string{
		coatPath: `x = { pattern = "pattern_bend.dds" color1 = list "all" }`,
		"common/coat_of_arms/template_lists/a.txt": `color_lists = { all = { 1 = "red" 2 = list "normal" } }`,
	})
	path := files.Join(modFolder, coatPath)
	coat, err := service.ResolveCoat(path, 1, nil)
	if err != nil {
		t.Fatalf("ResolveCoat() returned an error: %v", err)
	}

	const option = "white"
	list := coat.Layers[0].Colors[0].List
	if want := []string{"red", "blue", option}; list == nil || !slices.Equal(list.Options, want) || list.Picked != "blue" {
		t.Fatalf("ResolveCoat() gives the list %+v, want the options %q with blue picked", list, want)
	}

	picked, err := service.ResolveCoat(path, 1, []ListPick{{Site: list.Site, Option: option}})
	if err != nil || picked.Layers[0].Colors[0].Name != option || picked.Layers[0].Colors[0].List.Picked != option {
		t.Errorf("ResolveCoat() with %s picked gives the color %+v, %v, want it", option, picked.Layers[0].Colors[0], err)
	}
}

func TestService_ResolveCoatOfTheGame(t *testing.T) {
	service, gameFolder, modFolder := makeService(t,
		map[string]string{"common/coat_of_arms/coat_of_arms/01.txt": `x = { pattern = "pattern_bend.dds" color1 = "red" }`},
		map[string]string{
			"common/named_colors/a.txt": "colors = { red = { 0 1 0 } }",
			coatPath:                    `y = { pattern = "pattern_bend.dds" color1 = "red" }`,
		})

	coat, err := service.ResolveCoat(files.Join(gameFolder, "common/coat_of_arms/coat_of_arms/01.txt"), 1, nil)
	if err != nil || coat.Layers[0].Colors[0].Color.R != 1 {
		t.Errorf("ResolveCoat() of the game's coat gives the color %+v, %v, want the game's red", coat.Layers[0].Colors[0], err)
	}
	if coat.Width != 230 || coat.Height != 200 {
		t.Errorf("ResolveCoat() gives the size %d by %d, want 230 by 200", coat.Width, coat.Height)
	}
	if want := files.Join(gameFolder, "gfx/coat_of_arms/coa_mask_texture.dds"); coat.Shading == nil || coat.Shading.TexturePath != want {
		t.Errorf("ResolveCoat() gives the shading %+v, want the texture %s", coat.Shading, want)
	}

	coat, err = service.ResolveCoat(files.Join(modFolder, coatPath), 1, nil)
	if err != nil || coat.Layers[0].Colors[0].Color.G != 1 {
		t.Errorf("ResolveCoat() of the mod's coat gives the color %+v, %v, want the mod's red", coat.Layers[0].Colors[0], err)
	}
}

func TestService_ListCoatChoices(t *testing.T) {
	service, _, _ := makeService(t, nil, map[string]string{"gfx/coat_of_arms/colored_emblems/bear.dds": ""})
	choices, err := service.ListCoatChoices()
	if err != nil {
		t.Fatalf("ListCoatChoices() returned an error: %v", err)
	}

	joinChoices := func(choices []ImageChoice) string {
		var labels []string
		for _, choice := range choices {
			labels = append(labels, choice.Label+" "+choice.Origin)
		}

		return strings.Join(labels, ", ")
	}
	joinColors := func(colors []loadorder.NamedColor) string {
		var keys []string
		for _, color := range colors {
			keys = append(keys, color.Key)
		}

		return strings.Join(keys, ", ")
	}

	tests := []struct {
		name string
		got  string
		want string
	}{
		{name: "patterns", got: joinChoices(choices.Textures[RolePattern]), want: "pattern_bend.dds vanilla, pattern_solid.dds vanilla"},
		{
			name: "colored_emblems", got: joinChoices(choices.Textures["colored_emblem"]),
			want: "bear.dds mod, crown.dds vanilla, lion.dds vanilla",
		},
		{name: "frames", got: joinChoices(choices.Frames), want: "House vanilla, Title vanilla"},
		{name: "colors", got: joinColors(choices.NamedColors), want: "blue, red, white"},
		{name: "mask_numbers", got: fmt.Sprint(choices.MaskNumbers), want: "[1 2 3]"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if test.got != test.want {
				t.Errorf("ListCoatChoices() gives %s, want %s", test.got, test.want)
			}
		})
	}
}

// joinLayers returns layers as a text: theirs before one the coat does not write, its role, its
// texture, the colors that is recolored with, the channels of its mask, and each instance with its
// draw order, position and scale.
func joinLayers(layers []Layer) string {
	var joined []string
	for _, layer := range layers {
		var words []string
		if !layer.IsOwn {
			words = append(words, "theirs")
		}

		words = append(words, string(layer.Role))
		if layer.Coat == nil {
			words = append(words, cmp.Or(strings.TrimPrefix(filepath.Base(layer.Texture.Path), "."), "?"))
		}

		if layer.Recolor != nil {
			names := map[any]string{}
			for _, color := range layer.Colors {
				names[color.Color] = color.Name
				if color.Color != nil && color.Name == "" {
					names[color.Color] = fmt.Sprintf("%v,%v,%v", color.Color.R, color.Color.G, color.Color.B)
				}
			}

			var colors []string
			if layer.Role != RolePattern {
				colors = append(colors, names[layer.Recolor.Base])
			}
			for _, blend := range layer.Recolor.Blends {
				name := ""
				if blend.Color != nil {
					name = names[blend.Color]
				}
				colors = append(colors, blend.Channel+":"+name)
			}
			words = append(words, "["+strings.Join(colors, " ")+"]")
		}

		if layer.Mask != nil {
			words = append(words, "mask", strings.Join(layer.Mask.Channels, " "))
		}
		for _, instance := range layer.Instances {
			words = append(words, fmt.Sprintf("%d:%v,%v %v,%v", instance.DrawOrder,
				instance.Position[0], instance.Position[1], instance.Scale[0], instance.Scale[1]))
		}
		if layer.Coat != nil {
			words = append(words, "("+joinLayers(layer.Coat.Layers)+")")
		}

		joined = append(joined, strings.Join(words, " "))
	}

	return strings.Join(joined, " | ")
}
