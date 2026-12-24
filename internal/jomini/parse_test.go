package jomini

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	tests := []struct {
		text string
		want []string
	}{
		{text: "a = 1", want: []string{"0:a = 1"}},
		{text: "a == 1", want: []string{"0:a == 1"}},
		{text: "a != 1", want: []string{"0:a != 1"}},
		{text: "a < 1", want: []string{"0:a < 1"}},
		{text: "a > 1", want: []string{"0:a > 1"}},
		{text: "a <= 1", want: []string{"0:a <= 1"}},
		{text: "a >= 1", want: []string{"0:a >= 1"}},
		{text: "a ?= { b = 1 }", want: []string{"0:a ?= {}", "1:  b = 1"}},
		{text: "a=b", want: []string{"0:a = b"}},
		{text: `a="b"`, want: []string{`0:a = "b"`}},
		{text: "a==b c!=d e?=f g<=h i>=j", want: []string{"0:a == b", "1:c != d", "2:e ?= f", "3:g <= h", "4:i >= j"}},
		{text: "text = [Root.GetName]", want: []string{"0:text = [Root.GetName]"}},
		{text: "value = @[a < b]", want: []string{"0:value = @[a < b]"}},
		{text: "a>b", want: []string{"0:a>b"}},
		{text: "= 1", want: []string{"0:1"}},
		{text: "color = rgb { 255 0 0 }", want: []string{"0:color = rgb {}", "1:  255", "2:  0", "3:  0"}},
		{text: "color = hsv360 { 0 1 1 }", want: []string{"0:color = hsv360 {}", "1:  0", "2:  1", "3:  1"}},
		{text: "template v_plain { alpha = 1 }", want: []string{"0:template", "1:v_plain {}", "2:  alpha = 1"}},
		{
			text: "type v_button = button { size = { 10 10 } }",
			want: []string{"0:type", "1:v_button = button {}", "2:  size = {}", "3:    10", "4:    10"},
		},
		{text: `block "rows" { v_button = { } }`, want: []string{"0:block", `1:"rows" {}`, "2:  v_button = {}"}},
		{text: "{ a b }", want: []string{"0:{}", "1:  a", "2:  b"}},
		{
			text: "pattern = list \"faction_patterns_list\"\ncolor1 = list",
			want: []string{`0:pattern = list "faction_patterns_list"`, "1:color1 = list"},
		},
	}

	for _, test := range tests {
		if got := describeStatements(Parse(test.text)); !slices.Equal(got, test.want) {
			t.Errorf("Parse(%q) = %q, want %q", test.text, got, test.want)
		}
	}
}

func TestParseList(t *testing.T) {
	text := `pattern = list "faction_patterns_list"`
	tree := Parse(text)

	want := Statement{
		tree:         tree,
		Position:     1,
		last:         2,
		Span:         Span{Start: 0, End: 38},
		KeySpan:      Span{Start: 0, End: 7},
		OperatorSpan: Span{Start: 8, End: 9},
		TagSpan:      Span{Start: 10, End: 14},
		ValueSpan:    Span{Start: 15, End: 38},
		KeyClass:     TokenIdentifier,
		TagClass:     TokenIdentifier,
		ValueClass:   TokenIdentifier,
	}
	if got := tree.statements[1]; got != want {
		t.Errorf("Parse(%q) has the statement %+v, want %+v", text, got, want)
	}
}

func TestParseBrokenText(t *testing.T) {
	tests := []struct {
		text       string
		wantErrors []ParseError
		want       []string
	}{
		{
			text:       "a = { b = 1",
			wantErrors: []ParseError{{ID: BlockNotClosed, Damage: DamageMissing, Span: Span{Start: 4, End: 5}}},
			want:       []string{"0:a = {}", "1:  b = 1"},
		},
		{
			text:       "a = 1 }\nb = 2",
			wantErrors: []ParseError{{ID: BlockNotOpened, Damage: DamageUnexpected, Span: Span{Start: 6, End: 7}}},
			want:       []string{"0:a = 1", "1:b = 2"},
		},
		{
			text: "a = \"one\ntwo\"\nb = 2",
			want: []string{"0:a = \"one\ntwo\"", "1:b = 2"},
		},
		{
			text:       "a = \"open\nb = 2",
			wantErrors: []ParseError{{ID: TextNotClosed, Damage: DamageMissing, Span: Span{Start: 4, End: 15}}},
			want:       []string{"0:a = \"open\nb = 2"},
		},
		{
			text:       `a = "`,
			wantErrors: []ParseError{{ID: TextNotClosed, Damage: DamageMissing, Span: Span{Start: 4, End: 5}}},
			want:       []string{`0:a = "`},
		},
		{
			text:       `a = "b\"`,
			wantErrors: []ParseError{{ID: TextNotClosed, Damage: DamageMissing, Span: Span{Start: 4, End: 8}}},
			want:       []string{`0:a = "b\"`},
		},
		{
			text:       "a =",
			wantErrors: []ParseError{{ID: MissingValue, Damage: DamageMissing, Span: Span{Start: 2, End: 3}}},
			want:       []string{"0:a ="},
		},
	}

	for _, test := range tests {
		tree := Parse(test.text)
		if !slices.Equal(tree.Errors, test.wantErrors) {
			t.Errorf("Parse(%q).Errors = %+v, want %+v", test.text, tree.Errors, test.wantErrors)
		}
		if got := describeStatements(tree); !slices.Equal(got, test.want) {
			t.Errorf("Parse(%q) = %q, want %q", test.text, got, test.want)
		}
	}
}

func TestParseDepthLimit(t *testing.T) {
	text := strings.Repeat("{ ", 1001) + strings.Repeat("} ", 1001)
	tree := Parse(text)

	want := []ParseError{{ID: DepthLimit, Damage: DamageLimit, Span: Span{Start: 2000, End: 2001}}}
	if !slices.Equal(tree.Errors, want) {
		t.Errorf("Parse of 1,001 nested blocks has Errors %+v, want %+v", tree.Errors, want)
	}
	// The block past the limit is a statement, and what it holds is skipped.
	if got := tree.Len(); got != 1002 {
		t.Errorf("Parse of 1,001 nested blocks has %d statements, want the file and the 1,001 blocks", got)
	}
}

func TestParseNesting(t *testing.T) {
	text := "a = { b = { c = 1 d = 2 } e = 3 }\nf = 4"
	tree := Parse(text)

	var parents, lasts []int32
	for _, statement := range tree.statements {
		parents, lasts = append(parents, statement.parent), append(lasts, statement.last)
	}

	if want := []int32{0, 0, 1, 2, 2, 1, 0}; !slices.Equal(parents, want) {
		t.Errorf("Parse(%q) has the parents %v, want %v", text, parents, want)
	}
	if want := []int32{7, 6, 5, 4, 5, 6, 7}; !slices.Equal(lasts, want) {
		t.Errorf("Parse(%q) has the lasts %v, want %v", text, lasts, want)
	}
	if got, want := tree.statements[2].Text(), "b = { c = 1 d = 2 }"; got != want {
		t.Errorf("Parse(%q) has b's span over %q, want %q", text, got, want)
	}
}

func TestParseBlockNotClosed(t *testing.T) {
	text := "a = {\n\tb = { c = 1 }\n"
	tree := Parse(text)

	if got, want := tree.statements[1].Span, (Span{Start: 0, End: len(text)}); got != want {
		t.Errorf("Parse(%q) has a's span %+v, want it to the end of the text, %+v", text, got, want)
	}
}

// describeStatements returns one numbered line for each statement of a tree after the file,
// indented by its depth, with a block as {}.
func describeStatements(tree *Tree) []string {
	var lines []string
	for statement := range tree.File().Descendants() {
		depth := 0
		for range statement.Ancestors() {
			depth++
		}

		texts := []string{
			statement.Key(), statement.Operator(), tree.TextAt(statement.TagSpan), tree.TextAt(statement.ValueSpan),
		}
		if statement.IsBlock() {
			texts = append(texts, "{}")
		}

		texts = slices.DeleteFunc(texts, func(text string) bool { return text == "" })
		indentation := strings.Repeat("  ", depth)
		lines = append(lines, fmt.Sprintf("%d:%s%s", statement.Position-1, indentation, strings.Join(texts, " ")))
	}

	return lines
}
