package schema

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/game"
)

func TestCopy_IsOwn(t *testing.T) {
	tests := []struct {
		written Copy
		want    bool
	}{
		{written: Copy{Database: "traits", Key: "brave"}, want: true},
		{written: Copy{Database: "traits", Key: "group", Alias: true}, want: false},
		{written: Copy{Database: "common.parameter", Key: "x", Sets: true}, want: false},
		{written: Copy{Database: SavedScopes, Key: "target"}, want: false},
	}

	for _, test := range tests {
		if got := test.written.IsOwn(); got != test.want {
			t.Errorf("IsOwn() of %+v = %v, want %v", test.written, got, test.want)
		}
	}
}

func TestWinnerRule_FindWinner(t *testing.T) {
	tests := []struct {
		name       string
		winnerRule WinnerRule
		entryModes []string
		priorities []int
		want       Winner
		wantOK     bool
	}{
		{name: "none", winnerRule: WinnerRule{Pick: PickLast}, wantOK: false},
		{name: "lone", winnerRule: WinnerRule{Pick: PickLast}, entryModes: []string{""}, priorities: []int{0}, wantOK: true},
		{
			name: "last", winnerRule: WinnerRule{Pick: PickLast}, entryModes: []string{"", ""}, priorities: []int{0, 0},
			want: Winner{Position: 1, Reason: ReasonLast}, wantOK: true,
		},
		{
			name: "first", winnerRule: WinnerRule{Pick: PickFirst}, entryModes: []string{"", ""}, priorities: []int{0, 0},
			want: Winner{Reason: ReasonFirst}, wantOK: true,
		},
		{
			name: "load_order", winnerRule: WinnerRule{Pick: PickLast, ByLoadOrder: true}, entryModes: []string{"", "", ""},
			priorities: []int{0, 0, 0}, want: Winner{Position: 2, Reason: ReasonLoadOrder}, wantOK: true,
		},
		{
			name: "merge", winnerRule: WinnerRule{Pick: PickMerge}, entryModes: []string{"", ""}, priorities: []int{0, 0},
			want: Winner{Merged: []int{0, 1}, Reason: ReasonMerge}, wantOK: true,
		},
		{
			name: "highest", winnerRule: WinnerRule{Pick: PickHighest}, entryModes: []string{"", "", ""},
			priorities: []int{1, 5, 3}, want: Winner{Position: 1, Reason: ReasonPriority}, wantOK: true,
		},
		{
			name: "highest_tie", winnerRule: WinnerRule{Pick: PickHighest}, entryModes: []string{"", ""},
			priorities: []int{5, 5}, want: Winner{Reason: ReasonUnknown, Cause: CausePriorityTie}, wantOK: true,
		},
		{
			name:       "highest_replaces_some_keys",
			winnerRule: WinnerRule{Pick: PickHighest, ReplacedKeys: []string{"name"}},
			entryModes: []string{"", ""}, priorities: []int{0, 2},
			want: Winner{Position: 1, Merged: []int{0, 1}, Reason: ReasonPriority}, wantOK: true,
		},
		{
			name: "entry_mode_in_a_database_that_takes_none", winnerRule: WinnerRule{Pick: PickLast},
			entryModes: []string{"", "REPLACE"}, priorities: []int{0, 0},
			want: Winner{Reason: ReasonUnknown, Cause: CauseEntryModePrefix, Prefix: "REPLACE"}, wantOK: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, ok := test.winnerRule.FindWinner(test.entryModes, test.priorities)
			if diff := cmp.Diff(test.want, got); diff != "" || ok != test.wantOK {
				t.Errorf("FindWinner(%q, %v) = %v, want %v, and the winner (-want +got):\n%s",
					test.entryModes, test.priorities, ok, test.wantOK, diff)
			}
		})
	}
}

func TestWinnerRule_FindWinnerEntryModes(t *testing.T) {
	entryModeRule := WinnerRule{Pick: PickFirst, EntryModes: EntryModeTop}

	tests := []struct {
		name       string
		winnerRule WinnerRule
		entryModes []string
		want       Winner
		wantOK     bool
	}{
		{
			name: "replace", winnerRule: entryModeRule, entryModes: []string{"", "REPLACE"},
			want: Winner{Position: 1, Merged: []int{1}, Reason: ReasonEntryMode}, wantOK: true,
		},
		{
			name: "replace_written_first", winnerRule: entryModeRule, entryModes: []string{"REPLACE", ""},
			want: Winner{Merged: []int{0}, Reason: ReasonEntryMode}, wantOK: true,
		},
		{
			name: "first_plain_copy", winnerRule: entryModeRule, entryModes: []string{"", ""},
			want: Winner{Merged: []int{0}, Reason: ReasonFirst}, wantOK: true,
		},
		{name: "inject_alone", winnerRule: entryModeRule, entryModes: []string{"INJECT"}, wantOK: false},
		{
			name: "inject_or_create_alone", winnerRule: entryModeRule, entryModes: []string{"INJECT_OR_CREATE"},
			want: Winner{Merged: []int{0}}, wantOK: true,
		},
		{
			name: "inject_adds", winnerRule: entryModeRule, entryModes: []string{"", "INJECT"},
			want: Winner{Merged: []int{0, 1}, Reason: ReasonFirst}, wantOK: true,
		},
		{
			name:       "inject_replaces",
			winnerRule: WinnerRule{Pick: PickFirst, EntryModes: EntryModeTop, Injection: InjectionReplaces},
			entryModes: []string{"", "INJECT"},
			want:       Winner{Position: 1, Merged: []int{1}, Reason: ReasonEntryMode}, wantOK: true,
		},
		{
			name:       "inject_unknown",
			winnerRule: WinnerRule{Pick: PickFirst, EntryModes: EntryModeTop, Injection: InjectionUnknown},
			entryModes: []string{"", "INJECT"},
			want:       Winner{Merged: []int{0, 1}, Reason: ReasonUnknown, Cause: CauseInject, Prefix: "INJECT"},
			wantOK:     true,
		},
		{
			name:       "replace_after_an_unknown_inject",
			winnerRule: WinnerRule{Pick: PickFirst, EntryModes: EntryModeTop, Injection: InjectionUnknown},
			entryModes: []string{"INJECT_OR_CREATE", "REPLACE"},
			want: Winner{
				Position: 1, Merged: []int{1}, Reason: ReasonUnknown, Cause: CauseInject, Prefix: "INJECT_OR_CREATE",
			},
			wantOK: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			priorities := make([]int, len(test.entryModes))
			got, ok := test.winnerRule.FindWinner(test.entryModes, priorities)
			if diff := cmp.Diff(test.want, got); diff != "" || ok != test.wantOK {
				t.Errorf("FindWinner(%q, %v) = %v, want %v, and the winner (-want +got):\n%s",
					test.entryModes, priorities, ok, test.wantOK, diff)
			}
		})
	}
}

func TestWinnerRule_Describe(t *testing.T) {
	tests := []struct {
		winnerRule WinnerRule
		want       string
	}{
		{
			winnerRule: WinnerRule{Pick: PickLast},
			want: "The game reads the files in a folder in order of file name and keeps the last copy it reads. " +
				"A mod's copy wins when its file name sorts after the others.",
		},
		{
			winnerRule: onActionWinnerRule,
			want: "The game keeps every copy and combines them into one. Two copies cannot both write a trigger or " +
				"effect block; the game does not say which one it keeps.",
		},
		{
			winnerRule: WinnerRule{Pick: PickFirst, EntryModes: EntryModeInside},
			want: "The game reads the files in a folder in order of file name and keeps the first copy it reads. " +
				"A mod changes a definition by writing REPLACE: in front of the key inside the block that holds it " +
				"to take its place, or INJECT: to add to it.",
		},
	}

	for _, test := range tests {
		if got := test.winnerRule.Describe(); got != test.want {
			t.Errorf("Describe() of %+v = %q, want %q", test.winnerRule, got, test.want)
		}
	}
}

func TestDialect_ResolveWinnerRule(t *testing.T) {
	tests := []struct {
		id             game.ID
		folder         string
		database       string
		wantPick       WinnerPick
		wantEntryModes EntryModeDepth
	}{
		{id: game.CK3, folder: "events", database: "events", wantPick: PickHighest},
		{id: game.CK3, folder: "common/traits", database: "traits", wantPick: PickLast},
		{id: game.CK3, folder: "history/titles", database: "history/titles", wantPick: PickMerge},
		{id: game.Vic3, folder: "common/buildings", database: "buildings", wantPick: PickFirst, wantEntryModes: EntryModeTop},
		{id: game.Vic3, folder: "events", database: "events", wantPick: PickFirst},
		{id: game.EU5, folder: "common/traits", database: "traits", wantPick: PickFirst, wantEntryModes: EntryModeTop},
		{id: game.EU5, database: SetupFolder + ".character", wantPick: PickMerge},
		{id: game.EU5, database: "gui.type", wantPick: PickLast},
	}

	for _, test := range tests {
		dialect, _ := LookupDialect(test.id)
		declaration, _ := dialect.LookupDeclaration(test.database)
		declaration.Folder = test.folder
		got := dialect.ResolveWinnerRule(declaration, test.database)
		if got.Pick != test.wantPick || got.EntryModes != test.wantEntryModes {
			t.Errorf("ResolveWinnerRule(%q) of %q = pick %q, entry modes %d, want %q, %d",
				test.database, test.id, got.Pick, got.EntryModes, test.wantPick, test.wantEntryModes)
		}
	}
}

func TestLookupEntryMode(t *testing.T) {
	tests := []struct {
		prefix string
		want   EntryMode
		wantOK bool
	}{
		{prefix: "REPLACE_OR_CREATE", want: EntryMode{Prefix: "REPLACE_OR_CREATE", Replaces: true, Creates: true}, wantOK: true},
		{prefix: "TRY_INJECT", want: EntryMode{Prefix: "TRY_INJECT", Optional: true}, wantOK: true},
		{prefix: "replace", wantOK: false},
		{prefix: "", wantOK: false},
	}

	for _, test := range tests {
		got, ok := LookupEntryMode(test.prefix)
		if got != test.want || ok != test.wantOK {
			t.Errorf("LookupEntryMode(%q) = %+v, %v, want %+v, %v", test.prefix, got, ok, test.want, test.wantOK)
		}
	}
}

func TestDialect_SplitEntryMode(t *testing.T) {
	ck3, _ := LookupDialect(game.CK3)
	vic3, _ := LookupDialect(game.Vic3)
	tests := []struct {
		dialect       *Dialect
		key           string
		wantEntryMode string
		wantKey       string
	}{
		{dialect: vic3, key: "REPLACE:x", wantEntryMode: "REPLACE", wantKey: "x"},
		{dialect: vic3, key: "INJECT_OR_CREATE:x", wantEntryMode: "INJECT_OR_CREATE", wantKey: "x"},
		{dialect: vic3, key: "scope:x", wantKey: "scope:x"},
		{dialect: vic3, key: "x", wantKey: "x"},
		{dialect: ck3, key: "REPLACE:x", wantKey: "REPLACE:x"},
	}

	for _, test := range tests {
		entryMode, key := test.dialect.SplitEntryMode(test.key)
		if entryMode != test.wantEntryMode || key != test.wantKey {
			t.Errorf("%s SplitEntryMode(%q) = %q, %q, want %q, %q",
				test.dialect.ID, test.key, entryMode, key, test.wantEntryMode, test.wantKey)
		}
	}
}

func TestWinnerReason_Describe(t *testing.T) {
	tests := []struct {
		reason    WinnerReason
		wantLabel string
		wantWhy   bool
	}{
		{reason: ReasonLast, wantLabel: "Last file by name", wantWhy: true},
		{reason: ReasonInjected, wantLabel: "Injected", wantWhy: false},
		{reason: ReasonUnknown, wantLabel: "Not documented", wantWhy: false},
		{reason: "nothing", wantLabel: "", wantWhy: false},
	}

	for _, test := range tests {
		label, why := test.reason.Describe()
		if label != test.wantLabel || (why != "") != test.wantWhy {
			t.Errorf("%q.Describe() = %q, %q, want %q and a sentence: %v", test.reason, label, why, test.wantLabel, test.wantWhy)
		}
	}
}

func TestResolveWinner(t *testing.T) {
	vanilla := files.Root{Folder: "C:/game", Origin: files.OriginVanilla}
	mod := files.Root{Folder: "C:/mod", Origin: "mod"}
	mounts := files.NewMounts([]files.Root{vanilla, mod}, []files.File{
		makeFile(t, vanilla, "common/scripted_effects/b.txt"),
		makeFile(t, mod, "common/scripted_effects/a.txt"),
		makeFile(t, mod, "common/scripted_effects/c.txt"),
	})
	copies := []located{
		{file: 0, written: Copy{Statement: 3}},
		{file: 1, written: Copy{Statement: 7}},
		{file: 2, written: Copy{Statement: 1}},
		{file: 1, written: Copy{Statement: 2}},
	}

	tests := []struct {
		name        string
		winnerRule  WinnerRule
		copies      []located
		wantOrdered []located
		wantWinner  Winner
	}{
		{
			name:        "by_path",
			winnerRule:  WinnerRule{Pick: PickLast},
			copies:      copies,
			wantOrdered: []located{copies[3], copies[1], copies[0], copies[2]},
			wantWinner:  Winner{Position: 3, Reason: ReasonLast},
		},
		{
			name:        "by_load_order",
			winnerRule:  WinnerRule{Pick: PickLast, ByLoadOrder: true},
			copies:      copies,
			wantOrdered: []located{copies[0], copies[3], copies[1], copies[2]},
			wantWinner:  Winner{Position: 3, Reason: ReasonLoadOrder},
		},
		{
			name:       "entry_mode",
			winnerRule: WinnerRule{Pick: PickFirst, EntryModes: EntryModeTop},
			copies: []located{
				{file: 1, written: Copy{Statement: 1, EntryMode: "REPLACE"}},
				{file: 0, written: Copy{Statement: 1}},
			},
			wantOrdered: []located{
				{file: 1, written: Copy{Statement: 1, EntryMode: "REPLACE"}},
				{file: 0, written: Copy{Statement: 1}},
			},
			wantWinner: Winner{Merged: []int{0}, Reason: ReasonEntryMode},
		},
	}

	locate := func(copied located) (int32, Copy) { return copied.file, copied.written }
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ordered, winner, ok := ResolveWinner(mounts, test.winnerRule, test.copies, locate)
			if !ok {
				t.Fatalf("ResolveWinner() found no winner")
			}

			if diff := cmp.Diff(test.wantOrdered, ordered, cmp.AllowUnexported(located{})); diff != "" {
				t.Errorf("ResolveWinner() ordered the copies (-want +got):\n%s", diff)
			}

			if diff := cmp.Diff(test.wantWinner, winner); diff != "" {
				t.Errorf("ResolveWinner() found the winner (-want +got):\n%s", diff)
			}
		})
	}
}

func TestLookupWinnerGuide(t *testing.T) {
	tests := []struct {
		id                    game.ID
		wantExampleEntryModes bool
		wantOK                bool
	}{
		{id: game.CK3, wantExampleEntryModes: false, wantOK: true},
		{id: game.Vic3, wantExampleEntryModes: true, wantOK: true},
		{id: game.EU5, wantExampleEntryModes: true, wantOK: true},
		{id: "hoi4", wantOK: false},
	}

	for _, test := range tests {
		got, ok := LookupWinnerGuide(test.id)
		if got.ExampleEntryModes != test.wantExampleEntryModes || ok != test.wantOK {
			t.Errorf("LookupWinnerGuide(%q) = example entry modes %v, %v, want %v, %v",
				test.id, got.ExampleEntryModes, ok, test.wantExampleEntryModes, test.wantOK)
		}
	}
}

// located is a copy of a key with its file's position in the mounts.
type located struct {
	file    int32
	written Copy
}

// makeFile returns the file at a relative path below a root.
func makeFile(t *testing.T, root files.Root, relativePath string) files.File {
	t.Helper()

	file, ok := files.ToFile(root, root.Folder+"/"+relativePath)
	if !ok {
		t.Fatalf("make the file %q below %q", relativePath, root.Folder)
	}

	return file
}
