package loadorder

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/install"
)

func TestLoadOrder_resolveCopies(t *testing.T) {
	tests := []struct {
		name     string
		game     install.ID
		database string
		key      string
		vanilla  map[string]string
		mods     []map[string]string
		want     []string
		keyState string
	}{
		{
			name: "last", game: install.CK3, database: "traits", key: "brave", keyState: KeyStateConflict,
			vanilla: map[string]string{"common/traits/00.txt": "brave = { index = 1 }"},
			mods: []map[string]string{
				{"common/traits/z.txt": "brave = { index = 2 }"},
				{"common/traits/a.txt": "brave = { index = 3 }"},
			},
			want: []string{"first winner", "last not-taken", "vanilla not-taken"},
		},
		{
			name: "first", game: install.CK3, database: "gui_templates", key: "frame", keyState: KeyStateOverride,
			vanilla: map[string]string{"gui/shared/a.gui": "template frame { size = { 1 1 } }"},
			mods:    []map[string]string{{"gui/a.gui": "template frame { size = { 2 2 } }"}},
			want:    []string{"first winner", "vanilla not-taken"},
		},
		{
			name: "merged", game: install.CK3, database: "on_action", key: "on_birth", keyState: KeyStateMerged,
			vanilla: map[string]string{"common/on_action/a.txt": "on_birth = { events = { a.1 } }"},
			mods:    []map[string]string{{"common/on_action/b.txt": "on_birth = { events = { b.1 } }"}},
			want:    []string{"vanilla winner", "first merged"},
		},
		{
			name: "priority", game: install.CK3, database: "events", key: "a.1", keyState: KeyStateOverride,
			vanilla: map[string]string{"events/z.txt": "namespace = a\na.1 = { }"},
			mods:    []map[string]string{{"events/a.txt": "namespace = a\na.1 = { id_override_priority = 2 }"}},
			want:    []string{"first winner", "vanilla not-taken"},
		},
		{
			name: "same_priority", game: install.CK3, database: "events", key: "a.1", keyState: KeyStateConflict,
			mods: []map[string]string{
				{"events/a.txt": "namespace = a\na.1 = { hidden = yes }"},
				{"events/b.txt": "namespace = a\na.1 = { hidden = no }"},
			},
			want: []string{"last unknown", "first unknown"},
		},
		{
			name: "same_path", game: install.CK3, database: "traits", key: "brave", keyState: KeyStateOverride,
			vanilla: map[string]string{"common/traits/00.txt": "brave = { index = 1 }"},
			mods:    []map[string]string{{"common/traits/00.txt": "brave = { index = 2 }"}},
			want:    []string{"first winner", "vanilla not-loaded"},
		},
		{
			name: "same", game: install.CK3, database: "traits", key: "brave", keyState: KeyStateOverride,
			vanilla: map[string]string{"common/traits/00.txt": "brave = { index = 1 }"},
			mods: []map[string]string{
				{"common/traits/a.txt": "brave = { index = 1 }"},
				{"common/traits/b.txt": "brave = { index = 2 }"},
			},
			want: []string{"last winner", "first same", "vanilla not-taken"},
		},
		{
			name: "same_winner", game: install.CK3, database: "traits", key: "brave", keyState: KeyStateConflict,
			vanilla: map[string]string{"common/traits/00.txt": "brave = { index = 1 }"},
			mods: []map[string]string{
				{"common/traits/a.txt": "brave = { index = 2 }"},
				{"common/traits/b.txt": "brave = { index = 1 }"},
			},
			want: []string{"last same-winner", "first not-taken", "vanilla not-taken"},
		},
		{
			name: "entry_mode_added", game: install.EU5, database: "laws", key: "harvest", keyState: KeyStateMerged,
			vanilla: map[string]string{"in_game/common/laws/a.txt": "harvest = { a = 1 }"},
			mods:    []map[string]string{{"in_game/common/laws/b.txt": "INJECT:harvest = { b = 1 }"}},
			want:    []string{"vanilla winner", "first merged"},
		},
		{
			name: "entry_mode_replaced", game: install.EU5, database: "laws", key: "harvest", keyState: KeyStateConflict,
			vanilla: map[string]string{"in_game/common/laws/a.txt": "harvest = { a = 1 }"},
			mods: []map[string]string{
				{"in_game/common/laws/b.txt": "harvest = { a = 2 }"},
				{"in_game/common/laws/a.txt": "REPLACE:harvest = { a = 3 }"},
			},
			want: []string{"last winner", "first not-taken", "vanilla not-loaded"},
		},
		{
			name: "entry_mode_ignored", game: install.EU5, database: "laws", key: "sowing", keyState: KeyStatePlain,
			vanilla: map[string]string{"in_game/common/laws/a.txt": "harvest = { a = 1 }"},
			mods:    []map[string]string{{"in_game/common/laws/b.txt": "REPLACE:sowing = { b = 1 }"}},
			want:    []string{"first ignored"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			l := makeLoadOrder(t, test.game, test.vanilla, test.mods...)
			resolved := l.resolveCopies(l.Schema.Databases[test.database], l.listCopies(test.database, test.key))

			var got []string
			for _, current := range resolved {
				got = append(got, fmt.Sprintf("%s %s", current.Origin, current.CopyState))
			}

			if !slices.Equal(got, test.want) {
				t.Errorf("resolveCopies() of %s = %q, want %q", test.key, got, test.want)
			}
			if keyState := resolveKeyState(resolved); keyState != test.keyState {
				t.Errorf("resolveKeyState() of %s = %q, want %q", test.key, keyState, test.keyState)
			}
		})
	}
}

func TestLoadOrder_describeWinner(t *testing.T) {
	tests := []struct {
		name     string
		game     install.ID
		database string
		key      string
		vanilla  map[string]string
		mod      map[string]string
		want     string
	}{
		{
			name: "one_copy", game: install.CK3, database: "traits", key: "brave",
			vanilla: map[string]string{traitsPath: "brave = { }"},
		},
		{
			name: "last", game: install.CK3, database: "traits", key: "brave",
			vanilla: map[string]string{traitsPath: "brave = { index = 1 }"},
			mod:     map[string]string{"common/traits/z.txt": "brave = { index = 2 }"},
			want: "The game reads the files of common/traits in the order of their names and uses the copy it reads " +
				"last. common/traits/z.txt comes after common/traits/00_traits.txt.",
		},
		{
			name: "one_file", game: install.CK3, database: "traits", key: "brave",
			vanilla: map[string]string{traitsPath: "brave = { index = 1 }\nbrave = { index = 2 }"},
			want: "The game reads the files of common/traits in the order of their names and uses the copy it reads " +
				"last. common/traits/00_traits.txt:2 comes after common/traits/00_traits.txt:1.",
		},
		{
			name: "only_read", game: install.CK3, database: "traits", key: "brave",
			vanilla: map[string]string{traitsPath: "brave = { index = 1 }"},
			mod:     map[string]string{traitsPath: "brave = { index = 2 }"},
			want: "Of the copies in common/traits the game reads only common/traits/00_traits.txt of The first mod. " +
				"It does not read common/traits/00_traits.txt of the game.",
		},
		{
			name: "priority", game: install.CK3, database: "events", key: "a.1",
			vanilla: map[string]string{"events/z.txt": "namespace = a\na.1 = { }"},
			mod:     map[string]string{"events/a.txt": "namespace = a\na.1 = { id_override_priority = 2 }"},
			want: "In events the game uses the copy with the highest override priority. events/a.txt has a higher " +
				"one than events/z.txt.",
		},
		{
			name: "entry_mode", game: install.EU5, database: "laws", key: "harvest",
			vanilla: map[string]string{"in_game/common/laws/b.txt": "harvest = { a = 1 }"},
			mod:     map[string]string{"in_game/common/laws/a.txt": "INJECT:harvest = { b = 1 }"},
			want: "In common/laws the game applies entry modes after every plain copy. The one in " +
				"in_game/common/laws/a.txt acts after in_game/common/laws/b.txt.",
		},
		{
			name: "replace_folder", game: install.CK3, database: "localization", key: "feast",
			vanilla: map[string]string{"localization/english/z_l_english.yml": "l_english:\n feast: \"A\"\n"},
			mod:     map[string]string{"localization/replace/a_l_english.yml": "l_english:\n feast: \"B\"\n"},
			want: "In localization a key in a replace folder stands over every other. " +
				"localization/replace/a_l_english.yml is in one, and localization/english/z_l_english.yml is not.",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			l := makeLoadOrder(t, test.game, test.vanilla, test.mod)
			database, _ := l.lookupDatabase(test.database)
			resolved := l.resolveCopies(database, l.listCopies(test.database, test.key))
			if got := joinSentence(l.describeWinner(database, resolved)); got != test.want {
				t.Errorf("describeWinner() of %s = %q, want %q", test.key, got, test.want)
			}
		})
	}
}

// joinSentence returns the text of a sentence's parts.
func joinSentence(sentence []document.SentencePart) string {
	var text strings.Builder
	for _, sentencePart := range sentence {
		text.WriteString(sentencePart.Text)
	}

	return text.String()
}
