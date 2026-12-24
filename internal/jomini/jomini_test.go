package jomini

import (
	"slices"
	"testing"
)

func TestTree_LookupStatementAt(t *testing.T) {
	tree := Parse("a = {\n\tb = 1\n}\nc = 2")

	tests := []struct {
		textRange Range
		want      int32
		wantOK    bool
	}{
		{textRange: Range{StartLine: 1, StartColumn: 1, EndLine: 3, EndColumn: 2}, want: 1, wantOK: true},
		{textRange: Range{StartLine: 2, StartColumn: 2, EndLine: 2, EndColumn: 7}, want: 2, wantOK: true},
		{textRange: Range{StartLine: 4, StartColumn: 1, EndLine: 4, EndColumn: 6}, want: 3, wantOK: true},
		{textRange: Range{StartLine: 2, StartColumn: 2, EndLine: 2, EndColumn: 8}},
		{textRange: Range{StartLine: 9, StartColumn: 1, EndLine: 9, EndColumn: 6}},
	}

	for _, test := range tests {
		got, ok := tree.LookupStatementAt(test.textRange)
		if ok != test.wantOK || ok && got.Position != test.want {
			t.Errorf("LookupStatementAt(%+v) = %d, %t, want %d, %t", test.textRange, got.Position, ok, test.want, test.wantOK)
		}
	}
}

func TestTree_LocateStatement(t *testing.T) {
	text := "a = { b = 1 }  c = 2"
	tree := Parse(text)

	tests := []struct {
		offset int
		want   int32
	}{
		{offset: 0, want: 1},
		{offset: 6, want: 2},
		{offset: 10, want: 2},
		{offset: 11, want: 1},
		{offset: 12, want: 1},
		{offset: 13, want: 0},
		{offset: 15, want: 3},
		{offset: len(text), want: 0},
		{offset: -1, want: 0},
	}

	for _, test := range tests {
		if got := tree.LocateStatement(test.offset).Position; got != test.want {
			t.Errorf("LocateStatement(%d) = %d, want %d", test.offset, got, test.want)
		}
	}
}

func TestStatement_IsComparison(t *testing.T) {
	tests := []struct {
		text string
		want bool
	}{
		{text: "a >= 1", want: true},
		{text: "a != 1", want: true},
		{text: "a == 1", want: true},
		{text: "a = 1"},
		{text: "a ?= 1"},
		{text: "a"},
	}

	for _, test := range tests {
		if got := Parse(test.text).statements[1].IsComparison(); got != test.want {
			t.Errorf("IsComparison() of %q = %t, want %t", test.text, got, test.want)
		}
	}
}

func TestStatement_Children(t *testing.T) {
	tree := Parse("a = { b = { c = 1 d = 2 } e = 3 }\nf = 4")

	tests := []struct {
		position int32
		want     []string
	}{
		{position: 0, want: []string{"a", "f"}},
		{position: 1, want: []string{"b", "e"}},
		{position: 3},
	}

	for _, test := range tests {
		var got []string
		for child := range tree.statements[test.position].Children() {
			got = append(got, child.Key())
		}

		if !slices.Equal(got, test.want) {
			t.Errorf("Children() of statement %d = %q, want %q", test.position, got, test.want)
		}
	}
}

func TestStatement_FindChildValue(t *testing.T) {
	tree := Parse("a = { b = 1 b = 2 c = 3 } b = 4")

	tests := []struct {
		position int32
		key      string
		want     string
		wantOK   bool
	}{
		{position: 1, key: "b", want: "2", wantOK: true},
		{position: 1, key: "B"},
		{position: 0, key: "b", want: "4", wantOK: true},
	}

	for _, test := range tests {
		got, ok := tree.statements[test.position].FindChildValue(test.key)
		if got != test.want || ok != test.wantOK {
			t.Errorf(
				"FindChildValue(%q) of statement %d = %q, %t, want %q, %t",
				test.key, test.position, got, ok, test.want, test.wantOK,
			)
		}
	}
}

func TestStatement_Hash(t *testing.T) {
	tests := []struct {
		first, second string
		wantSame      bool
	}{
		{first: "r = { s = 1 t = 2 }", second: "r = {\n\ts = 1\n\tt = 2\n}\n", wantSame: true},
		{first: "t = { u = 1 # one\n}", second: "t = { u = 1 }", wantSame: true},
		{first: "old_key = { u = 2 }", second: "new_key = { u = 2 }", wantSame: true},
		{first: "s = { u = 3 }", second: "s = { u = 4 }"},
		{first: "s = { b c }", second: "s = { bc }"},
		{first: "v = 1", second: "v >= 1"},
		{first: `q = "b"`, second: "q = b"},
	}

	for _, test := range tests {
		first, second := Parse(test.first).statements[1].Hash(), Parse(test.second).statements[1].Hash()
		if got := first == second; got != test.wantSame {
			t.Errorf("Hash() of %q and of %q are the same: %t, want %t", test.first, test.second, got, test.wantSame)
		}
	}
}

func TestLines_Count(t *testing.T) {
	tests := []struct {
		text string
		want int
	}{
		{text: "ab\ncd\r\nef\rgh", want: 4},
		{text: "", want: 1},
		{text: "a\n", want: 2},
	}

	for _, test := range tests {
		if got := NewLines(test.text).Count(); got != test.want {
			t.Errorf("NewLines(%q).Count() = %d, want %d", test.text, got, test.want)
		}
	}
}

func TestLines_ToTextPosition(t *testing.T) {
	lines := NewLines("ab\ncd\r\nef\rgh")

	tests := []struct {
		offset int
		want   TextPosition
	}{
		{offset: 0, want: TextPosition{Line: 0, Column: 0}},
		{offset: 2, want: TextPosition{Line: 0, Column: 2}},
		{offset: 3, want: TextPosition{Line: 1, Column: 0}},
		{offset: 5, want: TextPosition{Line: 1, Column: 2}},
		{offset: 7, want: TextPosition{Line: 2, Column: 0}},
		{offset: 10, want: TextPosition{Line: 3, Column: 0}},
		{offset: 11, want: TextPosition{Line: 3, Column: 1}},
		{offset: 99, want: TextPosition{Line: 3, Column: 2}},
	}

	for _, test := range tests {
		if got := lines.ToTextPosition(test.offset); got != test.want {
			t.Errorf("ToTextPosition(%d) = %+v, want %+v", test.offset, got, test.want)
		}
	}
}

func TestLines_Span(t *testing.T) {
	lines := NewLines("ab\ncd\r\nef\rgh")

	tests := []struct {
		line int
		want Span
	}{
		{line: 0, want: Span{Start: 0, End: 2}},
		{line: 1, want: Span{Start: 3, End: 5}},
		{line: 2, want: Span{Start: 7, End: 9}},
		{line: 3, want: Span{Start: 10, End: 12}},
	}

	for _, test := range tests {
		if got := lines.Span(test.line); got != test.want {
			t.Errorf("Span(%d) = %+v, want %+v", test.line, got, test.want)
		}
	}
}

func TestToWholeLines(t *testing.T) {
	const text = "a = 1\r\n\tb = 2 \r\nc = 3 d = 4\r\ne = 5"
	lines := NewLines(text)

	tests := []struct {
		span Span
		want Span
	}{
		{span: Span{Start: 8, End: 13}, want: Span{Start: 7, End: 16}},
		{span: Span{Start: 16, End: 21}, want: Span{Start: 16, End: 21}},
		{span: Span{Start: 29, End: 34}, want: Span{Start: 29, End: 34}},
		{span: Span{Start: 0, End: 13}, want: Span{Start: 0, End: 16}},
	}

	for _, test := range tests {
		if got := ToWholeLines(text, lines, test.span); got != test.want {
			t.Errorf("ToWholeLines(%q, lines, %+v) = %+v, want %+v", text, test.span, got, test.want)
		}
	}
}

func TestToRange(t *testing.T) {
	text := "été = 1\nk = 2"
	lines := NewLines(text)

	tests := []struct {
		span Span
		want Range
	}{
		{span: Span{Start: 8, End: 9}, want: Range{StartLine: 1, StartColumn: 7, EndLine: 1, EndColumn: 8}},
		{span: Span{Start: 14, End: 15}, want: Range{StartLine: 2, StartColumn: 5, EndLine: 2, EndColumn: 6}},
	}

	for _, test := range tests {
		if got := ToRange(text, lines, test.span); got != test.want {
			t.Errorf("ToRange(%q, lines, %+v) = %+v, want %+v", text, test.span, got, test.want)
		}
	}
}
