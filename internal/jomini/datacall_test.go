package jomini

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestParseDataCall(t *testing.T) {
	tests := []struct {
		text   string
		base   int
		want   DataCall
		wantOK bool
	}{
		{text: "Root.GetCharacter.GetName", base: 10, wantOK: true, want: DataCall{
			Steps: []DataCallStep{
				{Text: "Root", Span: Span{Start: 10, End: 14}},
				{Text: "GetCharacter", Span: Span{Start: 15, End: 27}},
				{Text: "GetName", Span: Span{Start: 28, End: 35}},
			},
			Span: Span{Start: 10, End: 35},
		}},
		{text: "Concat( 'a', GetPlayer.GetTitle, 5 )", wantOK: true, want: DataCall{
			Steps: []DataCallStep{{Text: "Concat", Span: Span{Start: 0, End: 6}, Arguments: []DataCallArgument{
				{Text: "a", Span: Span{Start: 9, End: 10}, Quoted: true},
				{Text: "GetPlayer.GetTitle", Span: Span{Start: 13, End: 31}, DataCall: &DataCall{
					Steps: []DataCallStep{
						{Text: "GetPlayer", Span: Span{Start: 13, End: 22}},
						{Text: "GetTitle", Span: Span{Start: 23, End: 31}},
					},
					Span: Span{Start: 13, End: 31},
				}},
				{Text: "5", Span: Span{Start: 33, End: 34}},
			}}},
			Span: Span{Start: 0, End: 36},
		}},
		{text: "(int_bool)GetPlayer.IsAlive", wantOK: true, want: DataCall{
			Steps: []DataCallStep{
				{Text: "GetPlayer", Span: Span{Start: 10, End: 19}, Cast: "int_bool"},
				{Text: "IsAlive", Span: Span{Start: 20, End: 27}},
			},
			Span: Span{Start: 0, End: 27},
		}},
		{text: "Character.GetFirstName|U", wantOK: true, want: DataCall{
			Steps: []DataCallStep{
				{Text: "Character", Span: Span{Start: 0, End: 9}},
				{Text: "GetFirstName", Span: Span{Start: 10, End: 22}},
			},
			Suffix: "U",
			Span:   Span{Start: 0, End: 24},
		}},
		{text: "Not( GetRuler.IsAlive )", wantOK: true, want: DataCall{
			Steps: []DataCallStep{{Text: "Not", Span: Span{Start: 0, End: 3}, Arguments: []DataCallArgument{
				{Text: "GetRuler.IsAlive", Span: Span{Start: 5, End: 21}, DataCall: &DataCall{
					Steps: []DataCallStep{
						{Text: "GetRuler", Span: Span{Start: 5, End: 13}},
						{Text: "IsAlive", Span: Span{Start: 14, End: 21}},
					},
					Span: Span{Start: 5, End: 21},
				}},
			}}},
			Span: Span{Start: 0, End: 23},
		}},
		{text: ""},
		{text: "   "},
		{text: "|U"},
		{text: "'x'"},
	}

	for _, test := range tests {
		got, ok := ParseDataCall(test.text, test.base)
		if ok != test.wantOK {
			t.Errorf("ParseDataCall(%q, %d) reports %t, want %t", test.text, test.base, ok, test.wantOK)
		}
		if diff := cmp.Diff(test.want, got); diff != "" {
			t.Errorf("ParseDataCall(%q, %d) mismatch (-want +got):\n%s", test.text, test.base, diff)
		}
	}
}
