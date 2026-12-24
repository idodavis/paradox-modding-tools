package jomini

import (
	"errors"
	"testing"
)

func TestEdits_Apply(t *testing.T) {
	text := "hello world"

	tests := []struct {
		edits   []Edit
		want    string
		wantErr bool
	}{
		{
			edits: []Edit{
				{Span: Span{Start: 0, End: 0}, Text: "oh, "},
				{Span: Span{Start: 5, End: 5}, Text: "!"},
				{Span: Span{Start: 5, End: 6}, Text: " "},
				{Span: Span{Start: 6, End: 11}, Text: "there"},
				{Span: Span{Start: 11, End: 11}, Text: "?"},
			},
			want: "oh, hello! there?",
		},
		{edits: []Edit{{Span: Span{Start: 0, End: 3}}, {Span: Span{Start: 2, End: 5}}}, wantErr: true},
		{edits: []Edit{{Span: Span{Start: 6, End: 11}}, {Span: Span{Start: 0, End: 1}}}, wantErr: true},
		{edits: []Edit{{Span: Span{Start: 6, End: 12}}}, wantErr: true},
		{edits: []Edit{{Span: Span{Start: 3, End: 2}}}, wantErr: true},
	}

	for _, test := range tests {
		got, err := Edits{Hash: HashText(text), Edits: test.edits}.Apply(text)
		if gotErr := err != nil; gotErr != test.wantErr {
			t.Errorf("Apply(%q) of %+v error = %v, want error presence = %t", text, test.edits, err, test.wantErr)
		}
		if got != test.want {
			t.Errorf("Apply(%q) of %+v = %q, want %q", text, test.edits, got, test.want)
		}
	}
}

func TestEdits_ToUndo(t *testing.T) {
	text := "hello world"
	edits := Edits{Hash: HashText(text), Edits: []Edit{
		{Span: Span{Start: 0, End: 0}, Text: "oh, "},
		{Span: Span{Start: 5, End: 6}},
		{Span: Span{Start: 6, End: 11}, Text: "there"},
	}}

	applied, err := edits.Apply(text)
	if err != nil {
		t.Fatalf("Apply(%q) returned an error: %v", text, err)
	}

	got, err := edits.ToUndo(text, applied).Apply(applied)
	if err != nil || got != text {
		t.Errorf("ToUndo(%q, %q) applied = %q, %v, want %q", text, applied, got, err, text)
	}
}

func TestEdits_ApplyStale(t *testing.T) {
	edits := Edits{Hash: HashText("old text"), Edits: []Edit{{Span: Span{Start: 0, End: 3}, Text: "new"}}}

	if _, err := edits.Apply("old text, changed"); !errors.Is(err, ErrStaleEdits) {
		t.Errorf("Apply of edits made for another text returned the error %v, want ErrStaleEdits", err)
	}
}

func TestTree_Edit(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		requests []testRequest
		want     string
	}{
		{name: "value_in_quotes", text: "texture = \"gfx/a.dds\"\n",
			requests: []testRequest{{Act: ReplaceValue, Statement: 1, Value: "gfx/b.dds"}}, want: "texture = \"gfx/b.dds\"\n"},
		{name: "block_with_its_tag", text: "color = rgb { 200 30 30 }",
			requests: []testRequest{{Act: ReplaceValue, Statement: 1, Value: "hsv { 0 1 1 }"}}, want: "color = hsv { 0 1 1 }"},
		{name: "value_with_its_tag", text: `pattern = list "a"`,
			requests: []testRequest{{Act: ReplaceValue, Statement: 1, Value: `"b"`}}, want: `pattern = "b"`},
		{name: "lines_before_a_statement", text: "trait = {\n\tcost = 1\n\tlevel = 2\n}\n",
			requests: []testRequest{{Act: AddBefore, Statement: 3, Lines: []string{"modifier = {", "prowess = 1", "}"}}},
			want:     "trait = {\n\tcost = 1\n\tmodifier = {\n\t\tprowess = 1\n\t}\n\tlevel = 2\n}\n"},
		{name: "lines_after_a_statement_in_spaces_and_crlf", text: "event = {\r\n    type = character_event\r\n}\r\n",
			requests: []testRequest{{Act: AddAfter, Statement: 2, Lines: []string{"hidden = yes"}}},
			want:     "event = {\r\n    type = character_event\r\n    hidden = yes\r\n}\r\n"},
		{name: "lines_after_a_statement_on_a_shared_line", text: "size = { x = 1 y = 2 }",
			requests: []testRequest{{Act: AddAfter, Statement: 2, Lines: []string{"z = 3"}}}, want: "size = { x = 1 z = 3 y = 2 }"},
		{name: "lines_as_a_block_s_last", text: "effect = {\n\tadd_gold = 10\n}\n",
			requests: []testRequest{{Act: AddLast, Statement: 1, Lines: []string{"add_prestige = 5"}}},
			want:     "effect = {\n\tadd_gold = 10\n\tadd_prestige = 5\n}\n"},
		{name: "lines_as_a_one_line_block_s_last", text: "limit = { is_adult = yes }",
			requests: []testRequest{{Act: AddLast, Statement: 1, Lines: []string{"is_ruler = yes"}}},
			want:     "limit = { is_adult = yes is_ruler = yes }"},
		{name: "lines_in_a_file_with_no_indentation", text: "on_actions = {\n}\n",
			requests: []testRequest{{Act: AddLast, Statement: 1, Lines: []string{"on_birth = yes"}}},
			want:     "on_actions = {\n\ton_birth = yes\n}\n"},
		{name: "lines_at_the_end_of_the_file", text: "@size = 10",
			requests: []testRequest{{Act: AddLast, Statement: 0, Lines: []string{"@width = 20"}}}, want: "@size = 10\n@width = 20\n"},
		{name: "statement_removed_with_its_line", text: "culture = {\n\tethos = a\n\theritage = b\n}\n",
			requests: []testRequest{{Act: Remove, Statement: 2}}, want: "culture = {\n\theritage = b\n}\n"},
		{name: "statement_removed_from_a_shared_line", text: "list = { one = 1 two = 2 }",
			requests: []testRequest{{Act: Remove, Statement: 2}}, want: "list = {  two = 2 }"},
		{name: "statement_moved_down", text: "coat = {\n\tp = 1\n\tq = 2\n\tr = 3\n}\n",
			requests: []testRequest{{Act: Move, Statement: 2, Target: 4}}, want: "coat = {\n\tq = 2\n\tr = 3\n\tp = 1\n}\n"},
		{name: "statement_moved_up", text: "layers = {\n\tlow = 1\n\tmid = 2\n\ttop = 3\n}\n",
			requests: []testRequest{{Act: Move, Statement: 4, Target: 2}}, want: "layers = {\n\ttop = 3\n\tlow = 1\n\tmid = 2\n}\n"},
		{name: "block_moved_with_its_lines", text: "x = {\n\ta = {\n\t\tv = 1\n\t}\n\tb = 2\n}\n",
			requests: []testRequest{{Act: Move, Statement: 2, Target: 4}}, want: "x = {\n\tb = 2\n\ta = {\n\t\tv = 1\n\t}\n}\n"},
		{name: "value_replaced_and_lines_added_together", text: "w = {\n\tsize = 1\n}\n",
			requests: []testRequest{{Act: ReplaceValue, Statement: 2, Value: "2"}, {Act: AddLast, Statement: 1, Lines: []string{"alpha = 0.5"}}},
			want:     "w = {\n\tsize = 2\n\talpha = 0.5\n}\n"},
		{name: "format", text: "a = {\nb=1\n  }",
			requests: []testRequest{{Act: Format, Indentation: "\t"}}, want: "a = {\n\tb = 1\n}"},
		{name: "format_of_a_stray_carriage_return", text: "x = {\r\r\n\ta = 1\r\n}\r\n",
			requests: []testRequest{{Act: Format, Indentation: "\t"}}, want: "x = {\r\n\r\n\ta = 1\r\n}\r\n"},
		{name: "format_of_lone_carriage_returns", text: "# note\ra = 1\r",
			requests: []testRequest{{Act: Format, Indentation: "\t"}}, want: "# note\na = 1\n"},
		{name: "format_after_a_brace_that_closes_nothing", text: "}\nc = {\nd = 1\n}\n",
			requests: []testRequest{{Act: Format, Indentation: "\t"}}, want: "}\nc = {\n\td = 1\n}\n"},
		{name: "format_keeps_white_space_after_a_semicolon", text: "e = {\n\tf = 1;\n          g = 2\n}\n",
			requests: []testRequest{{Act: Format, Indentation: "\t"}}, want: "e = {\n\tf = 1;\n          g = 2\n}\n"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			tree := Parse(test.text)
			edits, err := tree.Edit(makeRequests(tree, test.requests)...)
			if err != nil {
				t.Fatalf("Edit(%+v) of %q returned an error: %v", test.requests, test.text, err)
			}

			got, err := edits.Apply(test.text)
			if err != nil {
				t.Fatalf("Apply(%q) of the edits made for it returned an error: %v", test.text, err)
			}
			if got != test.want {
				t.Errorf("Apply(%q) of the edits made for it = %q, want %q", test.text, got, test.want)
			}
		})
	}
}

func TestTree_EditRefused(t *testing.T) {
	tests := []struct {
		text     string
		requests []testRequest
	}{
		{text: "k = 1", requests: []testRequest{{Act: Remove, Statement: 9}}},
		{text: "k = 2", requests: []testRequest{{Act: Remove, Statement: 0}}},
		{text: "k = 3", requests: []testRequest{{Statement: 1}}},
		{text: "k =", requests: []testRequest{{Act: ReplaceValue, Statement: 1, Value: "1"}}},
		{text: "k = 4", requests: []testRequest{{Act: AddLast, Statement: 1, Lines: []string{"m = 5"}}}},
		{text: "k = { m = { }", requests: []testRequest{{Act: AddLast, Statement: 1, Lines: []string{"n = 6"}}}},
		{text: "k = { m = 1 } n = 2", requests: []testRequest{{Act: Move, Statement: 2, Target: 3}}},
		{
			text:     "k = {\n\tm = 1\n}\n",
			requests: []testRequest{{Act: Remove, Statement: 1}, {Act: ReplaceValue, Statement: 2, Value: "3"}},
		},
		{text: `say = "hello"`, requests: []testRequest{{Act: ReplaceValue, Statement: 1, Value: `say "hi"`}}},
		{text: "a = {\n\tb = 1\n", requests: []testRequest{{Act: AddAfter, Statement: 1, Lines: []string{"c = 7"}}}},
		{text: "p = {\n\tq = 1\n", requests: []testRequest{{Act: AddLast, Statement: 0, Lines: []string{"r = 8"}}}},
		{text: "x = 1\na = {\n\tb = 1\n", requests: []testRequest{{Act: Move, Statement: 1, Target: 2}}},
	}

	for _, test := range tests {
		tree := Parse(test.text)
		if edits, err := tree.Edit(makeRequests(tree, test.requests)...); err == nil {
			t.Errorf("Edit(%+v) of %q = %+v, want an error", test.requests, test.text, edits)
		}
	}
}

func TestTree_Indentation(t *testing.T) {
	tests := []struct {
		text string
		want string
	}{
		{text: "a = {\n\tb = 1\n}\n", want: "\t"},
		{text: "a = {\n    b = 1\n}\n", want: "    "},
		{text: "a = {\n  \n   b = 1\n}", want: "   "},
		{text: "a = 1\nb = 2\n"},
		{text: ""},
	}

	for _, test := range tests {
		if got := Parse(test.text).Indentation(); got != test.want {
			t.Errorf("Indentation() of %q = %q, want %q", test.text, got, test.want)
		}
	}
}

// A testRequest is an EditRequest whose statements are named by their positions.
type testRequest struct {
	Act               EditAct
	Statement, Target int32
	Value             string
	Lines             []string
	Indentation       string
}

// makeRequests returns the requests for a tree, with no statement for a position it does not have.
func makeRequests(tree *Tree, requests []testRequest) []EditRequest {
	find := func(position int32) *Statement {
		if int(position) >= tree.Len() {
			return nil
		}

		return &tree.statements[position]
	}

	var made []EditRequest
	for _, request := range requests {
		made = append(made, EditRequest{
			Act: request.Act, Statement: find(request.Statement), Target: find(request.Target), Value: request.Value,
			Lines: request.Lines, Indentation: request.Indentation,
		})
	}

	return made
}
