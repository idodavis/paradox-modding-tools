package agent

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/loadorder"
)

func TestMerge(t *testing.T) {
	tests := []struct {
		name  string
		text  files.Text
		first files.Text
		other files.Text
		want  files.Text
	}{
		{name: "one_change", text: makeText("a\nb\n"), first: makeText("a\nb\n"), other: makeText("a\nc\n"), want: makeText("a\nc\n")},
		{
			name: "two_places", text: makeText("a\nb\nc\nd\n"), first: makeText("A\nb\nc\nd\n"),
			other: makeText("a\nb\nc\nD\ne\n"), want: makeText("A\nb\nc\nD\ne\n"),
		},
		{name: "same_line", text: makeText("a\nb\nc\n"), first: makeText("a\nB\nc\n"), other: makeText("a\nx\nc\n"), want: makeText("a\nB\nc\n")},
		{name: "same_place", text: makeText("a\nb\n"), first: makeText("a\nB\nb\n"), other: makeText("a\nx\nb\n"), want: makeText("a\nB\nb\n")},
		{
			name: "line_before_a_deleted_one", text: makeText("a\nb\nc\n"), first: makeText("a\nc\n"),
			other: makeText("a\nx\nb\nc\n"), want: makeText("a\nx\nc\n"),
		},
		{name: "first_is_gone", text: makeText("a\n"), other: makeText("b\n")},
		{name: "other_is_gone", text: makeText("a\n"), first: makeText("b\n"), want: makeText("b\n")},
		{
			name: "encoding", text: makeText("a\nb\n"), first: makeText("A\nb\n"),
			other: files.Text{Text: "a\nb\n", Encoding: files.EncodingUTF8BOM, LineEnding: "\r\n"},
			want:  files.Text{Text: "A\nb\n", Encoding: files.EncodingUTF8BOM, LineEnding: "\r\n"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := merge(test.text, test.first, test.other); got != test.want {
				t.Errorf("merge() = %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestToEditParts(t *testing.T) {
	const path = "a.txt"
	withBOM := files.Text{Text: "a\n", Encoding: files.EncodingUTF8BOM, LineEnding: "\n"}
	made := makeText("a\n")

	tests := []struct {
		name   string
		newest files.Text
		want   files.Text
		parts  []loadorder.EditPart
	}{
		{name: "gone"},
		{name: "made", want: made, parts: []loadorder.EditPart{{Work: loadorder.WorkCreate, Path: path, Text: &made}}},
		{name: "deleted", newest: made, parts: []loadorder.EditPart{{Work: loadorder.WorkDelete, Path: path}}},
		{
			name: "encoding", newest: made, want: withBOM,
			parts: []loadorder.EditPart{
				{Work: loadorder.WorkDelete, Path: path}, {Work: loadorder.WorkCreate, Path: path, Text: &withBOM},
			},
		},
		{
			// The first line ends otherwise than the rest, and stays as it is.
			name:   "line_endings",
			newest: files.Text{Text: "a\nb\r\nc\r\n", Encoding: files.EncodingUTF8, LineEnding: "\r\n"},
			want:   files.Text{Text: "a\nB\nc\n", Encoding: files.EncodingUTF8, LineEnding: "\r\n"},
			parts: []loadorder.EditPart{{
				Work: loadorder.WorkEdit, Path: path, Edits: loadorder.CompareTexts("a\nb\r\nc\r\n", "a\nB\r\nc\r\n"),
			}},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if diff := cmp.Diff(test.parts, toEditParts(path, test.newest, test.want)); diff != "" {
				t.Errorf("toEditParts() differs (-want +got):\n%s", diff)
			}
		})
	}
}

// makeText returns a text of UTF-8, as a review holds one.
func makeText(text string) files.Text {
	return files.Text{Text: text, Encoding: files.EncodingUTF8, LineEnding: "\n"}
}
