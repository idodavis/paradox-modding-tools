package loc

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"paradox-modding-tools/internal/jomini"
)

func TestParseSegments(t *testing.T) {
	tests := []struct {
		text string
		want []Segment
	}{
		{text: "just text", want: []Segment{makeWant(SegmentPlain, "just text", 0, 9, 0, 9)}},
		{text: "a $KEY$ b", want: []Segment{
			makeWant(SegmentPlain, "a ", 0, 2, 0, 2),
			makeWant(SegmentKey, "KEY", 2, 7, 3, 6),
			makeWant(SegmentPlain, " b", 7, 9, 7, 9),
		}},
		{text: "$VALUE|+=0$", want: []Segment{makeWant(SegmentKey, "VALUE", 0, 11, 1, 6)}},
		{text: "$|x$", want: []Segment{makeWant(SegmentPlain, "$|x$", 0, 4, 0, 4)}},
		{text: "['x']", want: []Segment{makeWant(SegmentDataCall, "'x'", 0, 5, 1, 4)}},
		{text: "a[ ]b", want: []Segment{makeWant(SegmentPlain, "a[ ]b", 0, 5, 0, 5)}},
		{text: "#bold Words#! after", want: []Segment{
			makeWant(SegmentFormat, "bold", 0, 6, 1, 5),
			makeWant(SegmentPlain, "Words", 6, 11, 6, 11),
			makeWant(SegmentFormat, "", 11, 13, 13, 13),
			makeWant(SegmentPlain, " after", 13, 19, 13, 19),
		}},
		{text: "#P a #N b#! c#!", want: []Segment{
			makeWant(SegmentFormat, "P", 0, 3, 1, 2),
			makeWant(SegmentPlain, "a ", 3, 5, 3, 5),
			makeWant(SegmentFormat, "N", 5, 8, 6, 7),
			makeWant(SegmentPlain, "b", 8, 9, 8, 9),
			makeWant(SegmentFormat, "", 9, 11, 11, 11),
			makeWant(SegmentPlain, " c", 11, 13, 11, 13),
			makeWant(SegmentFormat, "", 13, 15, 15, 15),
		}},
		{text: "a#", want: []Segment{makeWant(SegmentPlain, "a", 0, 1, 0, 1), makeWant(SegmentFormat, "", 1, 2, 2, 2)}},
		{text: "#TOOLTIP:$BREAKDOWN_TAG$ $VAL|-=2$#!", want: []Segment{
			makeWant(SegmentFormat, "TOOLTIP:$BREAKDOWN_TAG$", 0, 25, 1, 24),
			makeWant(SegmentKey, "BREAKDOWN_TAG", 9, 24, 10, 23),
			makeWant(SegmentKey, "VAL", 25, 34, 26, 29),
			makeWant(SegmentFormat, "", 34, 36, 36, 36),
		}},
		{text: "gold @gold_icon! more", want: []Segment{
			makeWant(SegmentPlain, "gold ", 0, 5, 0, 5),
			makeWant(SegmentIcon, "gold_icon", 5, 16, 6, 15),
			makeWant(SegmentPlain, " more", 16, 21, 16, 21),
		}},
		{text: `one\ntwo`, want: []Segment{
			makeWant(SegmentPlain, "one", 0, 3, 0, 3),
			makeWant(SegmentLineBreak, "", 3, 5, 5, 5),
			makeWant(SegmentPlain, "two", 5, 8, 5, 8),
		}},
		{
			text: "cost $5 and [open # and @ end",
			want: []Segment{makeWant(SegmentPlain, "cost $5 and [open # and @ end", 0, 29, 0, 29)},
		},
	}

	for _, test := range tests {
		if diff := cmp.Diff(test.want, ParseSegments(test.text, 0)); diff != "" {
			t.Errorf("ParseSegments(%q, 0) (-want +got):\n%s", test.text, diff)
		}
	}
}

func TestParseSegmentsBase(t *testing.T) {
	want := []Segment{
		makeWant(SegmentPlain, "a ", 100, 102, 100, 102),
		makeWant(SegmentKey, "KEY", 102, 107, 103, 106),
	}
	if diff := cmp.Diff(want, ParseSegments("a $KEY$", 100)); diff != "" {
		t.Errorf("ParseSegments(%q, 100) (-want +got):\n%s", "a $KEY$", diff)
	}
}

func TestParseSegmentsDataCall(t *testing.T) {
	tests := []struct {
		text string
		want []Segment
	}{
		{text: "[Root.GetName]", want: []Segment{{
			SegmentClass: SegmentDataCall, Text: "Root.GetName",
			Span: jomini.Span{Start: 0, End: 14}, TextSpan: jomini.Span{Start: 1, End: 13},
			DataCall: &jomini.DataCall{
				Steps: []jomini.DataCallStep{
					{Text: "Root", Span: jomini.Span{Start: 1, End: 5}},
					{Text: "GetName", Span: jomini.Span{Start: 6, End: 13}},
				},
				Span: jomini.Span{Start: 1, End: 13},
			},
		}}},
		{text: "[A('[B]')]x", want: []Segment{
			{
				SegmentClass: SegmentDataCall, Text: "A('[B]')",
				Span: jomini.Span{Start: 0, End: 10}, TextSpan: jomini.Span{Start: 1, End: 9},
				DataCall: &jomini.DataCall{
					Steps: []jomini.DataCallStep{{
						Text: "A", Span: jomini.Span{Start: 1, End: 2},
						Arguments: []jomini.DataCallArgument{{Text: "[B]", Span: jomini.Span{Start: 4, End: 7}, Quoted: true}},
					}},
					Span: jomini.Span{Start: 1, End: 9},
				},
			},
			makeWant(SegmentPlain, "x", 10, 11, 10, 11),
		}},
		{text: "#tooltippable;tooltip:[GetPlayer.GetTooltipTag],liberal_tt Liberal#!", want: []Segment{
			makeWant(SegmentFormat, "tooltippable;tooltip:[GetPlayer.GetTooltipTag],liberal_tt", 0, 59, 1, 58),
			{
				SegmentClass: SegmentDataCall, Text: "GetPlayer.GetTooltipTag",
				Span: jomini.Span{Start: 22, End: 47}, TextSpan: jomini.Span{Start: 23, End: 46},
				DataCall: &jomini.DataCall{
					Steps: []jomini.DataCallStep{
						{Text: "GetPlayer", Span: jomini.Span{Start: 23, End: 32}},
						{Text: "GetTooltipTag", Span: jomini.Span{Start: 33, End: 46}},
					},
					Span: jomini.Span{Start: 23, End: 46},
				},
			},
			makeWant(SegmentPlain, "Liberal", 59, 66, 59, 66),
			makeWant(SegmentFormat, "", 66, 68, 68, 68),
		}},
	}

	for _, test := range tests {
		if diff := cmp.Diff(test.want, ParseSegments(test.text, 0)); diff != "" {
			t.Errorf("ParseSegments(%q, 0) (-want +got):\n%s", test.text, diff)
		}
	}
}

func TestListKeys(t *testing.T) {
	tests := []struct {
		text string
		want []Segment
	}{
		{text: "$VALUE|+=0$", want: []Segment{makeWant(SegmentKey, "VALUE", 0, 11, 1, 6)}},
		{text: "#bold;italic Words", want: []Segment{
			makeWant(SegmentFormat, "bold", 1, 5, 1, 5),
			makeWant(SegmentFormat, "italic", 6, 12, 6, 12),
		}},
		{text: "#size:20;bold Words", want: []Segment{makeWant(SegmentFormat, "bold", 9, 13, 9, 13)}},
		{text: "@gold!", want: []Segment{makeWant(SegmentIcon, "gold", 0, 6, 1, 5)}},
		{text: "@aptitude:4!", want: []Segment{makeWant(SegmentIcon, "aptitude", 0, 12, 1, 9)}},
		{text: "@$ICON$_small!"},
		{text: "[GetName('$KEY$')]", want: []Segment{makeWant(SegmentKey, "KEY", 10, 15, 11, 14)}},
		{text: "just text"},
	}

	for _, test := range tests {
		if diff := cmp.Diff(test.want, ListKeys(ParseSegments(test.text, 0)[0])); diff != "" {
			t.Errorf("ListKeys() of the first segment of %q (-want +got):\n%s", test.text, diff)
		}
	}
}

func TestToPlain(t *testing.T) {
	tests := []struct {
		text string
		want string
	}{
		{text: `#bold Gain $AMOUNT$[Scope.GetName]@gold!#!\nnext`, want: "Gain \nnext"},
		{text: "#tooltippable;tooltip:[GetPlayer.GetTooltipTag],liberal_tt Liberal#!", want: "Liberal"},
	}

	for _, test := range tests {
		if got := ToPlain(ParseSegments(test.text, 0)); got != test.want {
			t.Errorf("ToPlain() of the segments of %q = %q, want %q", test.text, got, test.want)
		}
	}
}

func makeWant(segmentClass SegmentClass, text string, start, end, textStart, textEnd int) Segment {
	return Segment{
		SegmentClass: segmentClass,
		Text:         text,
		Span:         jomini.Span{Start: start, End: end},
		TextSpan:     jomini.Span{Start: textStart, End: textEnd},
	}
}
