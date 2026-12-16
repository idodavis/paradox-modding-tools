package loadorder

import (
	"cmp"
	"strings"
	"testing"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/install"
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

	return cmp.Or(record.Key, record.Value) + "{" + strings.Join(held, " ") + "}"
}
