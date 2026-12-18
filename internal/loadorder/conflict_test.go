package loadorder

import (
	"fmt"
	"slices"
	"testing"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/install"
)

func TestLoadOrder_judgeConflicts(t *testing.T) {
	const otherPath = "common/traits/z.txt"
	tests := []struct {
		name         string
		game         install.ID
		vanilla      map[string]string
		mods         []map[string]string
		dependencies [2][]string
		want         []string
	}{
		{
			name: "conflict", game: install.CK3, vanilla: map[string]string{traitsPath: "brave = { index = 1 }"},
			mods: []map[string]string{
				{"common/traits/a.txt": "calm = { index = 2 }"},
				{otherPath: "calm = { index = 3 }"},
			},
			want: []string{"critical conflict: The first mod and The last mod both define calm. The game uses The last mod's."},
		},
		{
			name: "conflict_with_a_dependency", game: install.CK3, vanilla: map[string]string{traitsPath: "brave = { index = 1 }"},
			mods: []map[string]string{
				{"common/traits/a.txt": "calm = { index = 2 }"},
				{otherPath: "calm = { index = 3 }"},
			},
			dependencies: [2][]string{nil, {firstMod}},
			want:         []string{"info conflict: The first mod and The last mod both define calm. The game uses The last mod's."},
		},
		{
			name: "same_copies", game: install.CK3, vanilla: map[string]string{traitsPath: "brave = { index = 1 }"},
			mods: []map[string]string{
				{"common/traits/a.txt": "calm = { index = 2 }"},
				{otherPath: "calm = { index = 2 }"},
			},
		},
		{
			name: "merged", game: install.CK3,
			vanilla: map[string]string{"common/on_action/a.txt": "on_birth = { effect = { } }\non_death = { events = { a.1 } }"},
			mods: []map[string]string{
				{"common/on_action/b.txt": "on_birth = { effect = { } }\non_death = { events = { b.1 } }"},
				{"common/on_action/c.txt": "on_death = { events = { c.1 } }"},
			},
			want: []string{
				"critical conflict: The first mod and the game both write effect in on_birth. " +
					"The game takes it from one copy alone, and no source says which.",
			},
		},
		{
			name: "same_priority", game: install.CK3,
			mods: []map[string]string{
				{"events/a.txt": "namespace = a\na.1 = { hidden = yes }"},
				{"events/b.txt": "namespace = a\na.1 = { hidden = no }"},
			},
			want: []string{
				"critical conflicting-priority: a.1 is defined more than once with the same id_override_priority. " +
					"No source says which copy the game uses.",
			},
		},
		{
			name: "override", game: install.CK3, vanilla: map[string]string{traitsPath: "brave = { index = 1 }"},
			mods: []map[string]string{{otherPath: "brave = { index = 2 }"}},
			want: []string{"info override-of-the-game: The first mod has its own copy of the game's brave."},
		},
		{
			name: "never_used", game: install.CK3, vanilla: map[string]string{"common/traits/z.txt": "brave = { index = 1 }"},
			mods: []map[string]string{{traitsPath: "brave = { index = 2 }"}},
			want: []string{"critical copy-never-used: The game uses its own brave and never The first mod's."},
		},
		{
			name: "file_override", game: install.CK3, vanilla: map[string]string{traitsPath: "brave = { index = 1 }"},
			mods: []map[string]string{{traitsPath: "brave = { index = 2 }"}},
			want: []string{"info override-of-the-game: The first mod has its own copy of the game's common/traits/00_traits.txt."},
		},
		{
			name: "file_conflict", game: install.CK3, vanilla: map[string]string{traitsPath: "brave = { index = 1 }"},
			mods:         []map[string]string{{otherPath: "calm = { index = 2 }"}, {otherPath: "calm = { index = 3 }"}},
			dependencies: [2][]string{{lastMod}, nil},
			want: []string{
				"critical file-conflict: The first mod and The last mod both have the file common/traits/z.txt. " +
					"The game reads The last mod's, which is later in the load order. (fixed by the order)",
			},
		},
		{
			name: "localization", game: install.CK3, vanilla: map[string]string{localizationPath: "l_english:\n calm: \"Calm\"\n"},
			mods: []map[string]string{
				{"localization/english/y_l_english.yml": "l_english:\n calm: \"Cool\"\n cold: \"Cold\"\n same: \"Same\"\n"},
				{"localization/english/z_l_english.yml": "l_english:\n cold: \"Chill\"\n same: \"Same\"\n"},
			},
			want: []string{
				"warning localization-key-in-several-mods: The first mod and The last mod both write the localization " +
					"key cold in English. The game shows The last mod's.",
			},
		},
		{
			name: "replaced_by_an_entry_mode", game: install.EU5,
			vanilla: map[string]string{"in_game/common/laws/a.txt": "harvest = { a = 1 }"},
			mods: []map[string]string{
				{"in_game/common/laws/z.txt": "harvest = { a = 2 }"},
				{"in_game/common/laws/b.txt": "REPLACE:harvest = { a = 3 }"},
			},
			want: []string{
				"info override-of-the-game: The last mod has its own copy of the game's harvest.",
				"critical conflict: The first mod and The last mod both define harvest. The game uses The last mod's.",
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			l := makeLoadOrder(t, test.game, test.vanilla, test.mods...)
			for position := range l.Mods {
				l.Mods[position].Dependencies = test.dependencies[position]
			}

			var got []string
			for _, finding := range l.judgeConflicts() {
				described := fmt.Sprintf("%s %s: %s", finding.Severity, finding.Check, document.JoinSentence(finding.Sentence))
				if finding.IsFixedByOrder {
					described += " (fixed by the order)"
				}

				got = append(got, described)
			}

			if !slices.Equal(got, test.want) {
				t.Errorf("judgeConflicts() = %q, want %q", got, test.want)
			}
		})
	}
}
