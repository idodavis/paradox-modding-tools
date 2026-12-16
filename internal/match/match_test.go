package match

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

func listLabel(label string) []string { return []string{label} }

func TestList(t *testing.T) {
	paths := []string{
		"common/traits/00_traits.txt", "events/trait_events.txt", "gfx/portraits/a.txt", "gui/hud.gui", "traits.txt",
	}
	tests := []struct {
		typed string
		want  []string
	}{
		{typed: "", want: paths},
		{typed: `"traits.txt"`, want: []string{"traits.txt", "common/traits/00_traits.txt"}},
		{typed: "TRAIT", want: []string{"traits.txt", "events/trait_events.txt", "common/traits/00_traits.txt", "gfx/portraits/a.txt"}},
		{typed: "trait common", want: []string{"common/traits/00_traits.txt"}},
		{typed: "cmtraits", want: []string{"common/traits/00_traits.txt"}},
		{typed: "^trait", want: []string{"traits.txt", "events/trait_events.txt"}},
		{typed: "^", want: paths},
		{typed: "!trait", want: []string{"gui/hud.gui"}},
		{typed: "trait !^trait", want: []string{"common/traits/00_traits.txt", "gfx/portraits/a.txt"}},
		{typed: `"cmtraits"`},
		{typed: `"traits/00`, want: []string{"common/traits/00_traits.txt"}},
		{typed: "zebra"},
	}

	for _, test := range tests {
		var got []string
		for _, hit := range List(ParseSearch(test.typed), slices.Values(paths), listLabel, nil, 10) {
			got = append(got, hit.Choice)
		}
		if !slices.Equal(got, test.want) {
			t.Errorf("List(%q) = %q, want %q", test.typed, got, test.want)
		}
	}
}

func TestListOrder(t *testing.T) {
	labels := []string{"xgold", "g_o_l_d", "go_ld", "my_gold", "gold_mine", "gold", "gold_b"}
	compare := func(label, other string) int { return strings.Compare(other, label) }
	tests := []struct {
		name    string
		typed   string
		compare func(label, other string) int
		limit   int
		want    []string
	}{
		{
			name: "fit_then_length", typed: "gold", limit: 10,
			want: []string{"gold", "gold_b", "gold_mine", "my_gold", "xgold", "go_ld", "g_o_l_d"},
		},
		{name: "caller_before_length", typed: "gold", compare: compare, limit: 3, want: []string{"gold", "gold_mine", "gold_b"}},
		{name: "nothing_typed", compare: compare, limit: 2, want: []string{"xgold", "my_gold"}},
		{name: "no_limit", typed: "gold"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var got []string
			for _, hit := range List(ParseSearch(test.typed), slices.Values(labels), listLabel, test.compare, test.limit) {
				got = append(got, hit.Choice)
			}
			if !slices.Equal(got, test.want) {
				t.Errorf("List(%q) = %q, want %q", test.typed, got, test.want)
			}
		})
	}
}

func TestListBatches(t *testing.T) {
	var labels []string
	for number := range 3000 {
		labels = append(labels, "trait_"+strconv.Itoa(number))
	}
	labels = append(labels, "trait")

	var got []string
	for _, hit := range List(ParseSearch("trait"), slices.Values(labels), listLabel, nil, 3) {
		got = append(got, hit.Choice)
	}
	if want := []string{"trait", "trait_0", "trait_1"}; !slices.Equal(got, want) {
		t.Errorf("List(%q) of 3001 labels = %q, want %q", "trait", got, want)
	}
}

func TestListRanges(t *testing.T) {
	tests := []struct {
		typed string
		texts []string
		want  []string // the pieces of the texts the ranges cover, after the text's position
	}{
		{typed: "brave", texts: []string{"trait_brave", "Brave"}, want: []string{"1 Brave"}},
		{typed: "trait heart", texts: []string{"trait_brave", "Brave heart"}, want: []string{"0 trait", "1 heart"}},
		{typed: "tbv", texts: []string{"trait_brave", "tbv no"}, want: []string{"1 tbv"}},
		{typed: "tbv", texts: []string{"trait_brave"}, want: []string{"0 t", "0 b", "0 v"}},
		{typed: "tbv", texts: []string{"other", "trait_brave"}},
		{typed: "trai rait", texts: []string{"trait"}, want: []string{"0 trait"}},
		{typed: "örn", texts: []string{"Åland och Örnsköldsvik"}, want: []string{"0 Örn"}},
	}

	for _, test := range tests {
		var got []string
		listTexts := func(texts []string) []string { return texts }
		for _, hit := range List(ParseSearch(test.typed), slices.Values([][]string{test.texts}), listTexts, nil, 1) {
			for position, ranges := range hit.Ranges {
				for _, found := range ranges {
					letters := []rune(test.texts[position])[found.StartColumn-1 : found.EndColumn-1]
					got = append(got, strconv.Itoa(position)+" "+string(letters))
				}
			}
		}
		if !slices.Equal(got, test.want) {
			t.Errorf("List(%q) of %q lights %q, want %q", test.typed, test.texts, got, test.want)
		}
	}
}
