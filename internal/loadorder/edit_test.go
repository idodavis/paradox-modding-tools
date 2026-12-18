package loadorder

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"paradox-modding-tools/internal/jomini"
)

func TestCompareTexts(t *testing.T) {
	tests := []struct {
		before string
		after  string
		want   []jomini.Edit
	}{
		{before: "a = 1\n", after: "a = 1\n"},
		{
			before: "a = 1\nb = 2\nc = 3\n", after: "a = 1\nb = 4\nc = 3\n",
			want: []jomini.Edit{{Span: jomini.Span{Start: 6, End: 12}, Text: "b = 4\n"}},
		},
		{
			before: "a = 1\n", after: "a = 1\nb = 2\n",
			want: []jomini.Edit{{Span: jomini.Span{Start: 6, End: 6}, Text: "b = 2\n"}},
		},
		{before: "", after: "a = 1", want: []jomini.Edit{{Text: "a = 1"}}},
		{
			before: "a = 1\r\nb = 2\r\n", after: "",
			want: []jomini.Edit{{Span: jomini.Span{Start: 0, End: 14}}},
		},
		{
			before: "a = 1\nb = 2\nc = 3\nd = 4", after: "b = 2\nc = 3\nd = 5",
			want: []jomini.Edit{
				{Span: jomini.Span{Start: 0, End: 6}},
				{Span: jomini.Span{Start: 18, End: 23}, Text: "d = 5"},
			},
		},
	}

	for _, test := range tests {
		edits := CompareTexts(test.before, test.after)
		if difference := cmp.Diff(test.want, edits.Edits); difference != "" {
			t.Errorf("CompareTexts(%q, %q) has other edits (-want +got):\n%s", test.before, test.after, difference)
		}

		got, err := edits.Apply(test.before)
		if err != nil || got != test.after {
			t.Errorf("CompareTexts(%q, %q) makes %q, %v", test.before, test.after, got, err)
		}
	}
}
