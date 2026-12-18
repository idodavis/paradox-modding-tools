package agent

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/services/workspace"
)

func TestService_UndoChanges(t *testing.T) {
	const before = "brave = { }\ncalm = { }\ncold = { }\nkind = { }\n"
	service, modFolder := makeService(t, map[string]string{traitsPath: before})
	path := files.Join(modFolder, traitsPath)

	// Two turns change the file, and then the user does, in a line of their own.
	firstTurn := beginTurn(t, service)
	writeFile(t, modFolder, traitsPath, "brave = { }\nCALM = { }\ncold = { }\nkind = { }\n")
	endTurn(t, service, firstTurn)
	lastTurn := beginTurn(t, service)
	writeFile(t, modFolder, traitsPath, "brave = { }\nCALM = { }\ncold = { }\nkind = { }\nnew = { }\n")
	endTurn(t, service, lastTurn)
	typeText(t, service, path, "BRAVE = { }\nCALM = { }\ncold = { }\nkind = { }\nnew = { }\n")

	opened, err := service.OpenReview(path, "")
	if err != nil {
		t.Fatalf("OpenReview() returned an error: %v", err)
	}
	if want := "BRAVE" + before[5:]; opened.Before.Text != want || len(opened.Hunks) != 2 {
		t.Errorf("OpenReview() = %q before and %d hunks, want %q with what the user typed, and 2", opened.Before.Text, len(opened.Hunks), want)
	}

	tests := []struct {
		name   string
		filter ReviewFilter
		want   string
	}{
		{
			name: "turn", filter: ReviewFilter{Path: path, TurnID: firstTurn},
			want: "BRAVE = { }\ncalm = { }\ncold = { }\nkind = { }\nnew = { }\n",
		},
		{
			name: "hunk", filter: ReviewFilter{Path: path, Hunk: &opened.Hunks[1]},
			want: "BRAVE = { }\nCALM = { }\ncold = { }\nkind = { }\n",
		},
		{name: "all", want: "BRAVE = { }\ncalm = { }\ncold = { }\nkind = { }\n"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			want, err := service.ListReviews("")
			if err != nil {
				t.Fatalf("ListReviews() returned an error: %v", err)
			}

			undo, err := service.UndoChanges(test.filter)
			if err != nil {
				t.Fatalf("UndoChanges() returned an error: %v", err)
			}
			if got := readNewest(t, service, path); got != test.want {
				t.Errorf("UndoChanges() left %q, want %q", got, test.want)
			}

			// The undo is taken back as the user's own edit.
			if _, err := service.workspace.ApplyEdit(undo); err != nil {
				t.Fatalf("ApplyEdit() of what puts the changes back returned an error: %v", err)
			}
			got, err := service.ListReviews("")
			if diff := cmp.Diff(want, got); err != nil || diff != "" {
				t.Errorf("once the undo is taken back the reviews are others, %v (-want +got):\n%s", err, diff)
			}
		})
	}

	if _, err := service.UndoChanges(ReviewFilter{Path: path, Hunk: &files.Hunk{BeforeLine: 1}}); err == nil {
		t.Error("UndoChanges() of a hunk that is not there returned no error, want one")
	}
}

func TestService_UndoChangesMade(t *testing.T) {
	service, modFolder := makeService(t, nil)
	path := files.Join(modFolder, traitsPath)
	turnID := beginTurn(t, service)
	writeFile(t, modFolder, traitsPath, "brave = { }\n")
	endTurn(t, service, turnID)

	undo, err := service.UndoChanges(ReviewFilter{})
	if err != nil {
		t.Fatalf("UndoChanges() returned an error: %v", err)
	}
	trashed, err := filepath.Glob(filepath.Join(service.folders.Trash, "*", filepath.Base(path)))
	if files.IsFile(path) || err != nil || len(trashed) != 1 {
		t.Errorf("after UndoChanges() the file that the agent made is there = %t, with %q in the trash", files.IsFile(path), trashed)
	}

	if _, err := service.workspace.ApplyEdit(undo); err != nil {
		t.Fatalf("ApplyEdit() of what puts the changes back returned an error: %v", err)
	}
	if got := listReviewed(t, service, ""); !slices.Equal(got, []string{path}) {
		t.Errorf("once the undo is taken back the reviews are of %q, want %q", got, path)
	}
}

func TestService_KeepChanges(t *testing.T) {
	const after = "BRAVE = { }\ncalm = { }\nCOLD = { }\n"
	service, modFolder := makeService(t, map[string]string{traitsPath: "brave = { }\ncalm = { }\ncold = { }\n"})
	path := files.Join(modFolder, traitsPath)
	turnID := beginTurn(t, service)
	writeFile(t, modFolder, traitsPath, after)
	endTurn(t, service, turnID)

	opened, err := service.OpenReview(path, turnID)
	if err != nil {
		t.Fatalf("OpenReview() returned an error: %v", err)
	}
	if err := service.KeepChanges(ReviewFilter{Path: path, Hunk: &opened.Hunks[0]}); err != nil {
		t.Fatalf("KeepChanges() of a hunk returned an error: %v", err)
	}

	opened, err = service.OpenReview(path, turnID)
	if want := "BRAVE = { }\ncalm = { }\ncold = { }\n"; err != nil || opened.Before.Text != want {
		t.Errorf("after KeepChanges() of a hunk the text before is %q, %v, want %q", opened.Before.Text, err, want)
	}

	if err := service.KeepChanges(ReviewFilter{}); err != nil {
		t.Fatalf("KeepChanges() returned an error: %v", err)
	}
	if got := listReviewed(t, service, ""); len(got) != 0 {
		t.Errorf("after KeepChanges() %q are under review, want none", got)
	}
	if got := readFile(t, path); got != after {
		t.Errorf("KeepChanges() left %q, want the file as it was, %q", got, after)
	}
	if err := service.KeepChanges(ReviewFilter{Path: path}); err == nil {
		t.Error("KeepChanges() of a file under no review returned no error, want one")
	}
}

func TestUndoChange(t *testing.T) {
	hunk := files.Hunk{BeforeLine: 1, AfterLine: 1, Removed: []string{"a\n"}, Added: []string{"A\n"}}
	texts := makeTexts("a\nb\nc\n", "A\nb\nc\n", "A\nb\nC\n")

	tests := []struct {
		name  string
		first int
		last  int
		hunk  *files.Hunk
		want  []files.Text
	}{
		{name: "all", last: 2, want: makeTexts("a\nb\nc\n", "a\nb\nc\n", "a\nb\nc\n")},
		{name: "first_turn", last: 1, want: makeTexts("a\nb\nc\n", "a\nb\nc\n", "a\nb\nC\n")},
		{name: "last_turn", first: 1, last: 2, want: makeTexts("a\nb\nc\n", "A\nb\nc\n", "A\nb\nc\n")},
		{name: "hunk", last: 2, hunk: &hunk, want: makeTexts("a\nb\nc\n", "a\nb\nc\n", "a\nb\nC\n")},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if diff := cmp.Diff(test.want, undoChange(texts, test.first, test.last, test.hunk)); diff != "" {
				t.Errorf("undoChange() differs (-want +got):\n%s", diff)
			}
		})
	}
}

func TestKeepChange(t *testing.T) {
	hunk := files.Hunk{BeforeLine: 3, AfterLine: 3, Removed: []string{"c\n"}, Added: []string{"C\n"}}
	texts := makeTexts("a\nb\nc\n", "A\nb\nc\n", "A\nb\nC\n")

	tests := []struct {
		name  string
		first int
		last  int
		hunk  *files.Hunk
		want  []files.Text
	}{
		{name: "all", last: 2, want: makeTexts("A\nb\nC\n", "A\nb\nC\n", "A\nb\nC\n")},
		{name: "first_turn", last: 1, want: makeTexts("A\nb\nc\n", "A\nb\nc\n", "A\nb\nC\n")},
		{name: "last_turn", first: 1, last: 2, want: makeTexts("a\nb\nC\n", "A\nb\nC\n", "A\nb\nC\n")},
		{name: "hunk", last: 2, hunk: &hunk, want: makeTexts("a\nb\nC\n", "A\nb\nC\n", "A\nb\nC\n")},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if diff := cmp.Diff(test.want, keepChange(texts, test.first, test.last, test.hunk), cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("keepChange() differs (-want +got):\n%s", diff)
			}
		})
	}
}

// makeTexts returns texts of UTF-8, as a review holds them.
func makeTexts(texts ...string) []files.Text {
	var made []files.Text
	for _, text := range texts {
		made = append(made, makeText(text))
	}

	return made
}

func endTurn(t *testing.T, service *Service, turnID string) EndedTurn {
	t.Helper()

	ended, err := service.EndTurn(turnID)
	if err != nil {
		t.Fatalf("EndTurn() returned an error: %v", err)
	}

	return ended
}

// typeText has the user put a text in the place of a file's, in an editor that does not save.
func typeText(t *testing.T, service *Service, path, text string) {
	t.Helper()

	opened, err := service.workspace.OpenText(path)
	if err != nil {
		t.Fatalf("OpenText() returned an error: %v", err)
	}

	hunks := files.ListHunks(opened.Text.Text, text)
	var edits []workspace.TextEdit
	for _, hunk := range hunks {
		edit := workspace.TextEdit{}
		edit.Range.StartLine, edit.Range.StartColumn = hunk.BeforeLine, 1
		edit.Range.EndLine, edit.Range.EndColumn = hunk.BeforeLine+len(hunk.Removed), 1
		for _, line := range hunk.Added {
			edit.Text += line
		}
		edits = append(edits, edit)
	}
	if _, err := service.workspace.EditText(path, opened.Version, edits); err != nil {
		t.Fatalf("EditText() returned an error: %v", err)
	}
}

// readNewest returns the newest text of a file, typed or on disk.
func readNewest(t *testing.T, service *Service, path string) string {
	t.Helper()

	newest, err := service.workspace.FindOpenWorkspace().ReadNewestText(path)
	if err != nil {
		t.Fatalf("read the newest text of %s: %v", path, err)
	}

	return newest.Text
}

// listReviewed returns the paths of the files under review that a turn changed, or with "" of all.
func listReviewed(t *testing.T, service *Service, turnID string) []string {
	t.Helper()

	reviews, err := service.ListReviews(turnID)
	if err != nil {
		t.Fatalf("ListReviews() returned an error: %v", err)
	}

	var paths []string
	for _, review := range reviews {
		paths = append(paths, review.Place.Path)
	}

	return paths
}
