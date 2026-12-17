package loadorder

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"testing"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/jomini"
)

func TestLoadOrder_Resolve(t *testing.T) {
	const guiPath = "gui/a.gui"
	vanilla := map[string]string{"gui/shared.gui": `
template red { color = red }
template framed { using = red block "frame" { frame = 1 } }
types shared {
	type plain_button = button { size = 1 using = framed }
	type big_button = plain_button { size = 2 blockoverride "frame" { frame = 2 } }
	type button = button { alpha = 1 }
	type panel = widget { plain_button = { block "inside" { size = 3 } } }
	type box = widget { size = 3 block "held" { } }
	type circle = other_circle { }
	type other_circle = circle { }
}`}

	tests := []struct {
		name string
		text string
		want string
	}{
		{name: "own", text: `widget = { size = 1 }`, want: "widget{size=1}"},
		{name: "type", text: `plain_button = { size = 5 }`, want: "plain_button{alpha=1 size=1 color=red frame=1 size=5}"},
		{name: "override_of_a_type", text: `big_button = { }`, want: "big_button{alpha=1 size=1 color=red frame=2 size=2}"},
		{
			name: "override_of_its_own", text: `big_button = { blockoverride "frame" { alpha = 3 } }`,
			want: "big_button{alpha=1 size=1 color=red alpha=3 size=2}",
		},
		{
			name: "override_below", text: `panel = { blockoverride "inside" { size = 4 } }`,
			want: "panel{plain_button{alpha=1 size=1 color=red frame=1 size=4}}",
		},
		{name: "type_with_an_empty_block", text: `widget = { button = { } }`, want: "widget{button{alpha=1}}"},
		{
			name: "override_that_holds_what_it_replaces",
			text: `panel = { blockoverride "inside" { plain_button = { size = 4 } } }`,
			want: "panel{plain_button{alpha=1 size=1 color=red frame=1 plain_button{alpha=1 size=1 color=red frame=1 size=4}}}",
		},
		{
			name: "override_that_holds_itself",
			text: `box = { blockoverride "held" { box = { size = 4 } } }`,
			want: "box{size=3 box{size=3 box{size=3 box{size=4} size=4} size=4}}",
		},
		{
			name: "tooltip", text: `widget = { tooltipwidget = { button = { size = 1 } } }`,
			want: "widget{tooltipwidget{button{size=1}}}",
		},
		{name: "unknown_template", text: `widget = { using = gone }`, want: "widget{using=gone}"},
		{name: "types_of_each_other", text: `circle = { size = 1 }`, want: "circle{size=1}"},
		{
			name: "template", text: `template mine { using = red block "a" { size = 1 } }`,
			want: "mine{color=red size=1}",
		},
		{name: "local_template", text: "widget = { using = own }\nlocal_template own { size = 1 }", want: "widget{size=1}"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			l := makeLoadOrder(t, install.CK3, vanilla, map[string]string{guiPath: test.text})
			walked := walkText(l, findFirst(t, l, guiPath), test.text)
			if got := joinRecord(l.Resolve(walked.Records[0])); got != test.want {
				t.Errorf("Resolve() of %s = %s, want %s", test.text, got, test.want)
			}
		})
	}
}

func TestLoadOrder_ResolveAnyCase(t *testing.T) {
	const relativePath, text = "in_game/gui/b.gui", "dropDown = { size = 2 }"
	l := makeLoadOrder(t, install.EU5,
		map[string]string{"in_game/gui/a.gui": "types shared {\n\ttype dropdown = dropDown { size = 1 }\n}"},
		map[string]string{relativePath: text},
	)

	walked := walkText(l, findFirst(t, l, relativePath), text)
	if got, want := joinRecord(l.Resolve(walked.Records[0])), "dropDown{size=1 size=2}"; got != want {
		t.Errorf("Resolve() of %s = %s, want %s", text, got, want)
	}
}

func TestLoadOrder_ResolveCoat(t *testing.T) {
	const coatPath = "common/coat_of_arms/coat_of_arms/a.txt"
	vanilla := map[string]string{"common/coat_of_arms/coat_of_arms/00.txt": `
crown = { pattern = solid color1 = red colored_emblem = { texture = crown } instance = { depth = 1 } }
plain = { pattern = solid }`}

	tests := []struct {
		text string
		want string
	}{
		{text: "SWE = plain", want: "SWE{pattern=solid}"},
		{
			text: "SWE = { sub = { parent = crown color1 = blue } }",
			want: "SWE{sub{pattern=solid color1=red colored_emblem{texture=crown} parent=crown color1=blue}}",
		},
		{
			text: "SWE = { sub = { parent = crown colored_emblem = { texture = lion } } }",
			want: "SWE{sub{pattern=solid color1=red parent=crown colored_emblem{texture=lion}}}",
		},
		{text: "SWE = { sub = { parent = gone } }", want: "SWE{sub{parent=gone}}"},
	}

	for _, test := range tests {
		l := makeLoadOrder(t, install.Vic3, vanilla, map[string]string{coatPath: test.text})
		walked := walkText(l, findFirst(t, l, coatPath), test.text)
		if got := joinRecord(l.Resolve(walked.Records[0])); got != test.want {
			t.Errorf("Resolve() of %s = %s, want %s", test.text, got, test.want)
		}
	}
}

func TestLoadOrder_ResolveValues(t *testing.T) {
	const coatPath = "common/coat_of_arms/coat_of_arms/a.txt"
	vanilla := map[string]string{
		"common/named_colors/00.txt": "colors = { red = { 1 0 0 } blue = hsv360 { 240 100 100 } }",
		"common/coat_of_arms/template_lists/00.txt": `
color_lists = { normal_colors = { 30 = "red" 12 = "blue" } }
pattern_texture_lists = { solids = { 1 = "solid.dds" } all = { 1 = list "solids" 2 = list "all" } }`,
		"common/coat_of_arms/coat_of_arms/00.txt": "@half = 0.5\nplain = { color1 = blue scale = @half }",
	}

	tests := []struct {
		text string
		want string
	}{
		{text: `SWE = { color1 = "red" }`, want: "{rgba(255, 0, 0, 1)}"},
		{text: `SWE = { color1 = rgb { 0 255 0 } }`, want: "{rgba(0, 255, 0, 1){0 255 0}}"},
		{text: `SWE = { color1 = gone }`, want: "{gone}"},
		{text: "@third = 0.25\nSWE = { scale = { @third @[third * 2] 1 } }", want: "{{0.25 0.5 1}}"},
		{text: "SWE = { scale = @gone }", want: "{@gone}"},
		{text: "@half = 2\nSWE = plain", want: "plain{rgba(0, 0, 255, 1) 0.5}"},
		{
			text: `SWE = { color1 = list "normal_colors" }`,
			want: "{normal_colors{rgba(255, 0, 0, 1) rgba(0, 0, 255, 1)}}",
		},
		{text: `SWE = { pattern = list "solids" }`, want: "{solids{solid.dds}}"},
		{text: `SWE = { pattern = list "all" }`, want: "{all{solids{solid.dds} all}}"},
		{text: `SWE = { pattern = list "gone" }`, want: "{gone}"},
	}

	for _, test := range tests {
		l := makeLoadOrder(t, install.Vic3, vanilla, map[string]string{coatPath: test.text})
		records := walkText(l, findFirst(t, l, coatPath), test.text).Records
		if got := joinValues(l.Resolve(records[len(records)-1])); got != test.want {
			t.Errorf("Resolve() of %s gives the values %s, want %s", test.text, got, test.want)
		}
	}
}

func TestLoadOrder_ListNamedColors(t *testing.T) {
	const colorsPath = "common/named_colors/00.txt"
	l := makeLoadOrder(t, install.CK3,
		map[string]string{
			colorsPath: "colors = { red = { 1 0 0 } blue = hsv360 { 240 100 100 } broken = { x } }",
			"common/coat_of_arms/template_lists/00.txt": `color_lists = { normal_colors = { 30 = "red" } }`,
		},
		map[string]string{"common/named_colors/01.txt": "colors = { red = rgb { 0 255 0 } }"},
	)

	want := []NamedColor{
		{Key: "blue", Color: jomini.Color{B: 1, A: 1}}, {Key: "red", Color: jomini.Color{G: 1, A: 1}},
	}
	if got := l.ListNamedColors(); !slices.Equal(got, want) {
		t.Errorf("ListNamedColors() = %+v, want %+v", got, want)
	}
}

func TestLoadOrder_ResolveTwice(t *testing.T) {
	const coatPath = "common/coat_of_arms/coat_of_arms/00.txt"
	l := makeLoadOrder(t, install.Vic3, map[string]string{coatPath: "@half = 0.5\nSWE = { scale = @half }"})
	record, ok := l.FindRecord(CoatDatabase, "SWE", "")
	if !ok {
		t.Fatal(`FindRecord("SWE") finds none`)
	}

	l.Resolve(record)
	if got := record.Records[0].Number; got != nil {
		t.Errorf("after Resolve() the record it was given has the number %v, want none", *got)
	}
}

// joinValues returns what the game reads for a record's value, the number or the color before the
// value as it is written, with those of the records its block holds in braces.
func joinValues(record document.Record) string {
	value := record.Value
	switch {
	case record.Color != nil:
		value = record.Color.ToCSS()
	case record.Number != nil:
		value = fmt.Sprint(*record.Number)
	}

	var held []string
	for _, inside := range record.Records {
		held = append(held, joinValues(inside))
	}

	if held == nil {
		return value
	}

	return value + "{" + strings.Join(held, " ") + "}"
}

// joinRecord returns a record as its key with its value, or with the records its block holds in
// braces.
func joinRecord(record document.Record) string {
	if len(record.Records) == 0 {
		return record.Key + "=" + record.Value
	}

	var held []string
	for _, inside := range record.Records {
		held = append(held, joinRecord(inside))
	}

	return cmp.Or(record.Key, record.Tag, record.Value) + "{" + strings.Join(held, " ") + "}"
}
