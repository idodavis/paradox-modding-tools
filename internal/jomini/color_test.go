package jomini

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestStatement_ToColorBlock(t *testing.T) {
	tests := []struct {
		text   string
		want   ColorBlock
		wantOK bool
	}{
		{text: "color = rgb { 255 0 0 }", want: ColorBlock{Tag: "rgb", Parts: []string{"255", "0", "0"}}, wantOK: true},
		{text: "color = hsv { 0.66 1 1 }", want: ColorBlock{Tag: "hsv", Parts: []string{"0.66", "1", "1"}}, wantOK: true},
		{
			text:   "color = hsv360 { 240 100 100 }",
			want:   ColorBlock{Tag: "hsv360", Parts: []string{"240", "100", "100"}},
			wantOK: true,
		},
		{text: "color = hex { 0xffff0055 }", want: ColorBlock{Tag: "hex", Parts: []string{"0xffff0055"}}, wantOK: true},
		{text: "color = { 1 0 0 }", want: ColorBlock{Parts: []string{"1", "0", "0"}}, wantOK: true},
		{text: "color = { 200 30 30 128 }", want: ColorBlock{Parts: []string{"200", "30", "30", "128"}}, wantOK: true},
		{text: "color = { 1 0 }"},
		{text: "color = { 1 0 0 0 0 }"},
		{text: "color = { r = 1 g = 0 b = 0 }"},
		{text: "color = rgb { 255 x 0 }"},
		{text: "color = { NaN 1 0 }"},
		{text: "color = v_red"},
		{text: "size = { 10 10 }"},
		{text: "color = cmyk { 1 0 0 }", want: ColorBlock{Tag: "cmyk", Parts: []string{"1", "0", "0"}}, wantOK: true},
	}

	for _, test := range tests {
		got, ok := Parse(test.text).statements[1].ToColorBlock()
		if ok != test.wantOK {
			t.Errorf("ToColorBlock() of %q reports %t, want %t", test.text, ok, test.wantOK)
		}
		if diff := cmp.Diff(test.want, got); diff != "" {
			t.Errorf("ToColorBlock() of %q mismatch (-want +got):\n%s", test.text, diff)
		}
	}
}

func TestStatement_ToColor(t *testing.T) {
	tests := []struct {
		text string
		want string // the color as CSS, "" for no color
	}{
		{text: "a = rgb { 255 0 0 }", want: "rgba(255, 0, 0, 1)"},
		{text: "b = rgb { 1 0.5 0 }", want: "rgba(255, 128, 0, 1)"},
		{text: "c = hsv { 0.5 1 1 }", want: "rgba(0, 255, 255, 1)"},
		{text: "d = hsv360 { 180 100 100 }", want: "rgba(0, 255, 255, 1)"},
		{text: "e = hex { 0xff684b33 }", want: "rgba(104, 75, 51, 1)"},
		{text: "e = hex { 0x80ff0000 }", want: "rgba(255, 0, 0, 0.5019607843137255)"},
		{text: "f = rgb { 255 0 }"},
		{text: "g = { 1 2 3 }", want: "rgba(1, 2, 3, 1)"},
		{text: "h = foo { 1 2 3 }"},
	}

	for _, test := range tests {
		got := ""
		if color, ok := Parse(test.text).statements[1].ToColor(); ok {
			got = color.ToCSS()
		}

		if got != test.want {
			t.Errorf("ToColor() of %q = %q, want %q", test.text, got, test.want)
		}
	}
}
