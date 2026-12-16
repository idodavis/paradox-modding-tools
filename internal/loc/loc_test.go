package loc

import (
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"paradox-modding-tools/internal/jomini"
)

func TestParse(t *testing.T) {
	tests := []struct {
		text              string
		path              string
		wantLanguage      Language
		wantLocalizations []Localization
	}{
		{
			text:         "l_english: # head\n# c\n\n a:0 \"Hi\"\n b: \"No\"\nl_french:\n",
			wantLanguage: BaseLanguage,
			wantLocalizations: []Localization{
				{
					Key: "a", Text: "Hi",
					Span: jomini.Span{Start: 24, End: 32}, KeySpan: jomini.Span{Start: 24, End: 25},
					TextSpan: jomini.Span{Start: 29, End: 31},
					Segments: []Segment{makeWant(SegmentPlain, "Hi", 29, 31, 29, 31)},
				},
				{
					Key: "b", Text: "No",
					Span: jomini.Span{Start: 34, End: 41}, KeySpan: jomini.Span{Start: 34, End: 35},
					TextSpan: jomini.Span{Start: 38, End: 40},
					Segments: []Segment{makeWant(SegmentPlain, "No", 38, 40, 38, 40)},
				},
			},
		},
		{
			text:         "l_english:\n c:12 \"a \"b\" c\"\n",
			wantLanguage: BaseLanguage,
			wantLocalizations: []Localization{{
				Key: "c", Version: 12, Text: `a "b" c`,
				Span: jomini.Span{Start: 12, End: 26}, KeySpan: jomini.Span{Start: 12, End: 13},
				TextSpan: jomini.Span{Start: 18, End: 25},
				Segments: []Segment{makeWant(SegmentPlain, `a "b" c`, 18, 25, 18, 25)},
			}},
		},
		{
			text:         "l_english:\r\n a:0 \"x\"\r\n",
			wantLanguage: BaseLanguage,
			wantLocalizations: []Localization{{
				Key: "a", Text: "x",
				Span: jomini.Span{Start: 13, End: 20}, KeySpan: jomini.Span{Start: 13, End: 14},
				TextSpan: jomini.Span{Start: 18, End: 19},
				Segments: []Segment{makeWant(SegmentPlain, "x", 18, 19, 18, 19)},
			}},
		},
		{
			text:         "l_english:\n a:0 \"open\n",
			wantLanguage: BaseLanguage,
			wantLocalizations: []Localization{{
				Key: "a", Text: "open",
				Span: jomini.Span{Start: 12, End: 21}, KeySpan: jomini.Span{Start: 12, End: 13},
				TextSpan: jomini.Span{Start: 17, End: 21},
				Segments: []Segment{makeWant(SegmentPlain, "open", 17, 21, 17, 21)},
			}},
		},
		{text: "  L_Polish: \n", path: "localization/german/x.yml", wantLanguage: "polish"},
	}

	for _, test := range tests {
		language, localizations, _ := Parse(test.text, test.path)
		if language != test.wantLanguage {
			t.Errorf("Parse(%q, %q) language = %q, want %q", test.text, test.path, language, test.wantLanguage)
		}
		if diff := cmp.Diff(test.wantLocalizations, localizations); diff != "" {
			t.Errorf("Parse(%q, %q) localizations (-want +got):\n%s", test.text, test.path, diff)
		}
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		text string
		want []jomini.ParseError
	}{
		{
			text: " a:0 \"x\"\nl_english:\n",
			want: []jomini.ParseError{
				{ID: LineAboveHeader, Damage: jomini.DamageUnexpected, Span: jomini.Span{Start: 0, End: 8}},
			},
		},
		{
			text: "l_english:\nnot one\n",
			want: []jomini.ParseError{
				{ID: UnknownLine, Damage: jomini.DamageUnexpected, Span: jomini.Span{Start: 11, End: 18}},
			},
		},
		{
			text: "l_english:\n a:0 \"open\n",
			want: []jomini.ParseError{
				{ID: QuoteNotClosed, Damage: jomini.DamageMissing, Span: jomini.Span{Start: 16, End: 21}},
			},
		},
		{
			text: "l_english:\n a:0 \"[Root.GetName\"\n",
			want: []jomini.ParseError{
				{ID: DataCallNotClosed, Damage: jomini.DamageMissing, Span: jomini.Span{Start: 17, End: 18}},
			},
		},
		{
			text: "l_english:\n a:0 \"#bold x#.\"\n",
			want: []jomini.ParseError{
				{ID: WrongFormatEnd, Damage: jomini.DamageUnexpected, Span: jomini.Span{Start: 24, End: 26}},
			},
		},
		{text: "l_english:\n a:0 \"a [ lone bracket #bold b#!\"\n"},
	}

	for _, test := range tests {
		if _, _, got := Parse(test.text, ""); !slices.Equal(got, test.want) {
			t.Errorf("Parse(%q) errors = %+v, want %+v", test.text, got, test.want)
		}
	}
}

func TestListLanguages(t *testing.T) {
	const text = "l_english:\n l_english:0 \"English\"\n l_chinese:0 \"中文\"\nl_polish:\n l_english:0 \"English\"\n"

	want := []Language{"english", "polish"}
	if got := ListLanguages(text); !slices.Equal(got, want) {
		t.Errorf("ListLanguages(%q) = %q, want the languages with a header, %q", text, got, want)
	}
}

func TestToText(t *testing.T) {
	localizations := []Localization{{Key: "a", Version: 1, Text: "One"}, {Key: "b", Text: `Two "2"`}}
	got := ToText(BaseLanguage, localizations)
	if want := "l_english:\n a:1 \"One\"\n b:0 \"Two \"2\"\"\n"; got != want {
		t.Errorf("ToText(%q, %+v) = %q, want %q", BaseLanguage, localizations, got, want)
	}
}

func TestIsReplacing(t *testing.T) {
	tests := []struct {
		path string
		want bool
	}{
		{path: "localization/english/replace/a_l_english.yml", want: true},
		{path: "in_game/localization/replace/english/a_l_english.yml", want: true},
		{path: "localization/english/replace_l_english.yml"},
		{path: "replace/localization/english/a_l_english.yml"},
	}

	for _, test := range tests {
		if got := IsReplacing(test.path); got != test.want {
			t.Errorf("IsReplacing(%q) = %t, want %t", test.path, got, test.want)
		}
	}
}

func TestResolveLanguage(t *testing.T) {
	tests := []struct {
		header Language
		path   string
		want   Language
		wantOK bool
	}{
		{header: "french", path: "localization/english/a_l_german.yml", want: "french", wantOK: true},
		{path: "localization/english/a_l_german.yml", want: "german", wantOK: true},
		{path: "mod/localization/a_l_German.yml", want: "german", wantOK: true},
		{path: "localization/english/a_l_german.txt", want: BaseLanguage, wantOK: true},
		{path: "mod/localization/braz_por/a.yml", want: "braz_por", wantOK: true},
		{path: "localization/english/replace/x.yml", want: BaseLanguage, wantOK: true},
		{path: "localization/replace/english/x.yml", want: BaseLanguage, wantOK: true},
		{path: "mod/localisation/Spanish/x.yml"},
		{path: "localization/x.yml"},
		{path: "events/english/x.yml"},
	}

	for _, test := range tests {
		got, ok := ResolveLanguage(test.header, test.path)
		if got != test.want || ok != test.wantOK {
			t.Errorf("ResolveLanguage(%q, %q) = %q, %t, want %q, %t",
				test.header, test.path, got, ok, test.want, test.wantOK)
		}
	}
}
