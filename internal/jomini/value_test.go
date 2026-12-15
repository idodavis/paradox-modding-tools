package jomini

import (
	"slices"
	"testing"
)

func TestClassify(t *testing.T) {
	tests := []struct {
		text string
		want TokenClass
	}{
		{text: "", want: TokenNone},
		{text: "a", want: TokenIdentifier},
		{text: "is_adult", want: TokenIdentifier},
		{text: "k_x", want: TokenIdentifier},
		{text: "x0974E5", want: TokenIdentifier},
		{text: "d'Este", want: TokenIdentifier},
		{text: "NGame|START_DATE", want: TokenIdentifier},
		{text: "été", want: TokenIdentifier},
		{text: "-x", want: TokenIdentifier},
		{text: "-", want: TokenIdentifier},
		{text: "0x", want: TokenIdentifier},
		{text: "1e3", want: TokenIdentifier},
		{text: "0", want: TokenNumber},
		{text: "5", want: TokenNumber},
		{text: "-1", want: TokenNumber},
		{text: "+1", want: TokenNumber},
		{text: "1.5", want: TokenNumber},
		{text: "-0.25", want: TokenNumber},
		{text: "100%", want: TokenNumber},
		{text: "-5%", want: TokenNumber},
		{text: "0xFF", want: TokenNumber},
		{text: "0xff0000", want: TokenNumber},
		{text: "1066.9", want: TokenNumber},
		{text: "867.1", want: TokenNumber},
		{text: "1066.9.15", want: TokenDate},
		{text: "1.2.3", want: TokenDate},
		{text: "867.1.1", want: TokenDate},
		{text: "v.1", want: TokenEventID},
		{text: "my_ns.1001", want: TokenEventID},
		{text: "ns2.0", want: TokenEventID},
		{text: "scope:target", want: TokenChain},
		{text: "c:FRA", want: TokenChain},
		{text: ".5", want: TokenChain},
		{text: "5.", want: TokenChain},
		{text: "v.", want: TokenChain},
		{text: ".1", want: TokenChain},
		{text: "v.1.t", want: TokenChain},
		{text: "scope:x.1", want: TokenChain},
		{text: "v.a", want: TokenChain},
		{text: "v-x.1", want: TokenChain},
		{text: "$X$", want: TokenParameter},
		{text: "$AMOUNT$", want: TokenParameter},
		{text: "$TARGET|root$", want: TokenParameter},
		{text: "$x$", want: TokenParameter},
		{text: "$X|$", want: TokenParameter},
		{text: "$X$Y$", want: TokenParameter},
		{text: "@x", want: TokenConstant},
		{text: "@my_value", want: TokenConstant},
		{text: "@[x * 2]", want: TokenExpression},
		{text: "@[a < b]", want: TokenExpression},
		{text: "[x]", want: TokenDataCall},
		{text: `"x"`, want: TokenText},
		{text: "a b", want: TokenText},
		{text: "a{", want: TokenText},
		{text: "5%%", want: TokenText},
		{text: "$", want: TokenText},
		{text: "$$", want: TokenText},
		{text: "$X", want: TokenText},
		{text: "X$", want: TokenText},
		{text: "$a b$", want: TokenText},
		{text: "$|x$", want: TokenText},
		{text: "@", want: TokenText},
		{text: "@5", want: TokenText},
		{text: "@[x", want: TokenText},
		{text: `@"x"`, want: TokenText},
	}

	for _, test := range tests {
		if got := Classify(test.text); got != test.want {
			t.Errorf("Classify(%q) = %d, want %d", test.text, got, test.want)
		}
	}
}

func TestParseGameDate(t *testing.T) {
	tests := []struct {
		text      string
		want      GameDate
		wantOK    bool
		wantValid bool
	}{
		{text: "1066.9.15", want: GameDate{Year: 1066, Month: 9, Day: 15}, wantOK: true, wantValid: true},
		{text: "867.1.1", want: GameDate{Year: 867, Month: 1, Day: 1}, wantOK: true, wantValid: true},
		{text: "1066.9", want: GameDate{Year: 1066, Month: 9}, wantOK: true, wantValid: true},
		{text: "1066.13.1", want: GameDate{Year: 1066, Month: 13, Day: 1}, wantOK: true},
		{text: "1066.0.1", want: GameDate{Year: 1066, Day: 1}, wantOK: true},
		{text: "1066.9.32", want: GameDate{Year: 1066, Month: 9, Day: 32}, wantOK: true},
		{text: "1066"},
		{text: "1066.9.15.1"},
		{text: "year.1.1"},
		{text: ""},
	}

	for _, test := range tests {
		got, ok := ParseGameDate(test.text)
		if got != test.want || ok != test.wantOK {
			t.Errorf("ParseGameDate(%q) = %+v, %t, want %+v, %t", test.text, got, ok, test.want, test.wantOK)
		}
		if valid := got.IsValid(); ok && valid != test.wantValid {
			t.Errorf("ParseGameDate(%q).IsValid() = %t, want %t", test.text, valid, test.wantValid)
		}
	}
}

func TestSplitChain(t *testing.T) {
	tests := []struct {
		text string
		want []string
	}{
		{text: "scope:x.var:y", want: []string{"scope:x", "var:y"}},
		{text: "scope:x.var:y.z", want: []string{"scope:x", "var:y", "z"}},
		{text: "root", want: []string{"root"}},
		{text: "@[a.b].c", want: []string{"@[a.b]", "c"}},
		{text: `"a.b".c`, want: []string{`"a.b"`, "c"}},
		{text: "", want: []string{""}},
	}

	for _, test := range tests {
		// The base moves every span, which the texts are cut back by.
		var got []string
		for _, step := range SplitChain(test.text, 10) {
			got = append(got, test.text[step.Span.Start-10:step.Span.End-10])
		}

		if !slices.Equal(got, test.want) {
			t.Errorf("SplitChain(%q, 10) = %q, want %q", test.text, got, test.want)
		}
	}
}

func TestSplitChainPrefixAndKey(t *testing.T) {
	tests := []struct {
		text       string
		wantPrefix string
		wantKey    string
	}{
		{text: "var:x", wantPrefix: "var", wantKey: "x"},
		{text: "scope:y:z", wantPrefix: "scope", wantKey: "y:z"},
		{text: "plain"},
		{text: ":x"},
		{text: "scope:"},
	}

	for _, test := range tests {
		step := SplitChain(test.text, 0)[0]
		prefix, key := test.text[step.Prefix.Start:step.Prefix.End], test.text[step.Key.Start:step.Key.End]
		if prefix != test.wantPrefix || key != test.wantKey {
			t.Errorf("SplitChain(%q, 0) splits into %q and %q, want %q and %q",
				test.text, prefix, key, test.wantPrefix, test.wantKey)
		}
	}
}
