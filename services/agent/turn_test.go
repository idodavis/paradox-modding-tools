package agent

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/loadorder"
	"paradox-modding-tools/services/app"
)

func TestService_EndTurn(t *testing.T) {
	const eventsPath, notesPath = "events/feast.txt", "notes.md"
	service, modFolder := makeService(t, map[string]string{
		traitsPath: "brave = { }\n", eventsPath: "namespace = feast\n", notesPath: "old\n", "gone.txt": "a\n",
	})
	open := service.workspace.FindOpenWorkspace()

	// What the user left unsaved is no change of the agent's, nor is what they type meanwhile.
	typeText(t, service, files.Join(modFolder, notesPath), "typed\n")
	turnID := beginTurn(t, service)
	typeText(t, service, files.Join(modFolder, eventsPath), "namespace = feasts\n")

	writeFile(t, modFolder, traitsPath, "brave = {\n")
	writeFile(t, modFolder, "common/traits/01_made.txt", "calm = { }\n")
	writeFile(t, open.AgentFolder, "plans/feast.md", "# Plan\n")
	writeFile(t, open.AgentFolder, "findings.md", "# Findings\n")
	if err := os.Remove(filepath.Join(modFolder, "gone.txt")); err != nil {
		t.Fatalf("delete a file: %v", err)
	}

	ended := endTurn(t, service, turnID)
	type changed struct {
		relativePath     string
		added, removed   int
		isNew, isDeleted bool
	}
	var got []changed
	for _, review := range ended.Reviews {
		got = append(got, changed{
			relativePath: review.Place.RelativePath, added: review.Added, removed: review.Removed,
			isNew: review.IsNew, isDeleted: review.IsDeleted,
		})
		if !slices.Equal(review.Turns, []string{turnID}) {
			t.Errorf("the review of %s has the turns %q, want %q", review.Place.RelativePath, review.Turns, turnID)
		}
	}
	want := []changed{
		{relativePath: "findings.md", added: 1, isNew: true},
		{relativePath: traitsPath, added: 1, removed: 1},
		{relativePath: "common/traits/01_made.txt", added: 1, isNew: true},
		{relativePath: "gone.txt", removed: 1, isDeleted: true},
	}
	if !slices.Equal(got, want) {
		t.Errorf("EndTurn() has the reviews %+v, want %+v", got, want)
	}

	if found := ended.NewFindings[files.Join(modFolder, traitsPath)]; len(found) == 0 {
		t.Errorf("EndTurn() has the new findings %+v, want one for the brace left open", ended.NewFindings)
	}
	if len(ended.RestoredPaths)+len(ended.ChangedPaths) != 0 {
		t.Errorf("EndTurn() has the game's files %q and %q, want none", ended.RestoredPaths, ended.ChangedPaths)
	}
	if _, err := service.EndTurn(turnID); err == nil {
		t.Error("EndTurn() of a turn that has ended returned no error, want one")
	}
}

func TestService_EndTurnReadOnly(t *testing.T) {
	service, _ := makeService(t, nil)
	gameFolder := files.Join(service.workspace.FindOpenWorkspace().Install.Folder, "game")
	held, made := files.Join(gameFolder, traitsPath), files.Join(gameFolder, "common/traits/01_made.txt")
	before := readFile(t, held)

	turnID := beginTurn(t, service)
	if restored, err := service.NoteFiles(turnID, []string{held, made}); err != nil || len(restored) != 0 {
		t.Fatalf("NoteFiles() = %q, %v, want nothing put back yet", restored, err)
	}

	writeFile(t, gameFolder, traitsPath, "edited = { }\n")
	restored, err := service.NoteFiles(turnID, []string{held})
	if err != nil || !slices.Equal(restored, []string{held}) || readFile(t, held) != before {
		t.Errorf("NoteFiles() after an edit = %q, %v and left %q, want the file put back", restored, err, readFile(t, held))
	}

	writeFile(t, gameFolder, "common/traits/01_made.txt", "made = { }\n")
	told := writeFile(t, gameFolder, "common/traits/02_told.txt", "told = { }\n")
	ended := endTurn(t, service, turnID)
	if !slices.Equal(ended.RestoredPaths, []string{made}) || files.IsFile(made) {
		t.Errorf("EndTurn() put back %q, want the file that was made gone", ended.RestoredPaths)
	}
	if !slices.Equal(ended.ChangedPaths, []string{told}) {
		t.Errorf("EndTurn() told of %q, want %q, which no agent named", ended.ChangedPaths, told)
	}
	if reviewed := listReviewed(t, service, ""); len(reviewed) != 0 {
		t.Errorf("%q are under review, want none of the game's files", reviewed)
	}
}

func TestService_NoteFilesOutside(t *testing.T) {
	service, modFolder := makeService(t, nil)
	path := writeFile(t, filepath.Dir(modFolder), "other/notes.txt", "a\n")

	turnID := beginTurn(t, service)
	if _, err := service.NoteFiles(turnID, []string{path}); err != nil {
		t.Fatalf("NoteFiles() returned an error: %v", err)
	}
	writeFile(t, filepath.Dir(modFolder), "other/notes.txt", "b\n")
	endTurn(t, service, turnID)

	if reviewed := listReviewed(t, service, turnID); !slices.Equal(reviewed, []string{path}) {
		t.Fatalf("%q are under review, want %q", reviewed, path)
	}
	if _, err := service.UndoChanges(ReviewFilter{Path: path}); err != nil {
		t.Fatalf("UndoChanges() returned an error: %v", err)
	}
	if got := readFile(t, path); got != "a\n" {
		t.Errorf("UndoChanges() left %q, want the text before", got)
	}
}

func TestService_EndTurnTogether(t *testing.T) {
	service, modFolder := makeService(t, map[string]string{"a.txt": "a\n", "b.txt": "b\n"})
	service.running = append(service.running, &runningAgent{id: "other", agent: &offeredAgents[1]})

	firstTurn := beginTurn(t, service)
	lastTurn, err := service.BeginTurn("other")
	if err != nil {
		t.Fatalf("BeginTurn() of a second agent returned an error: %v", err)
	}

	named := writeFile(t, modFolder, "a.txt", "named\n")
	unnamed := writeFile(t, modFolder, "b.txt", "unnamed\n")
	if _, err := service.NoteFiles(lastTurn, []string{named}); err != nil {
		t.Fatalf("NoteFiles() returned an error: %v", err)
	}
	endTurn(t, service, firstTurn)
	service.endTurns("other")

	if reviewed := listReviewed(t, service, firstTurn); !slices.Equal(reviewed, []string{unnamed}) {
		t.Errorf("the turn that ended first changed %q, want %q", reviewed, unnamed)
	}
	if reviewed := listReviewed(t, service, lastTurn); !slices.Equal(reviewed, []string{named}) {
		t.Errorf("the turn that named a file changed %q, want %q", reviewed, named)
	}
	if _, err := service.EndTurn(lastTurn); err == nil {
		t.Error("EndTurn() after the agent ended returned no error, want one")
	}
}

func TestService_ListReviewsUserEdits(t *testing.T) {
	service, modFolder := makeService(t, map[string]string{"a.txt": "a\n", "b.txt": "b\n", "c.txt": "c\n"})
	turnID := beginTurn(t, service)
	for _, relativePath := range []string{"a.txt", "b.txt", "c.txt"} {
		writeFile(t, modFolder, relativePath, "agent\n")
	}
	endTurn(t, service, turnID)

	// One file is moved, one is deleted, and one gets its old text back.
	moved := files.Join(modFolder, "moved.txt")
	_, err := service.workspace.ApplyEdit(loadorder.FileEdit{Parts: []loadorder.EditPart{
		{Work: loadorder.WorkMove, Path: files.Join(modFolder, "a.txt"), NewPath: moved},
	}})
	if err != nil {
		t.Fatalf("ApplyEdit() returned an error: %v", err)
	}
	undo, err := service.workspace.ApplyEdit(loadorder.FileEdit{Parts: []loadorder.EditPart{
		{Work: loadorder.WorkDelete, Path: files.Join(modFolder, "b.txt")},
	}})
	if err != nil {
		t.Fatalf("ApplyEdit() returned an error: %v", err)
	}
	typeText(t, service, files.Join(modFolder, "c.txt"), "c\n")
	if reviewed := listReviewed(t, service, ""); !slices.Equal(reviewed, []string{moved}) {
		t.Errorf("%q are under review, want only the file that was moved, %q", reviewed, moved)
	}

	if _, err := service.workspace.ApplyEdit(undo); err != nil {
		t.Fatalf("ApplyEdit() of the undo returned an error: %v", err)
	}
	if reviewed := listReviewed(t, service, ""); !slices.Equal(reviewed, []string{files.Join(modFolder, "b.txt"), moved}) {
		t.Errorf("once the delete is undone %q are under review, want the deleted file too", reviewed)
	}
}

func TestService_ListReviewsOpenedAgain(t *testing.T) {
	service, modFolder := makeService(t, map[string]string{"a.txt": "a\nb\nc\n"})
	turnID := beginTurn(t, service)
	path := writeFile(t, modFolder, "a.txt", "a\nb\nC\n")
	endTurn(t, service, turnID)

	service.keepReviews()
	service.workspace.CloseWorkspace()
	if _, err := service.ListReviews(""); err == nil {
		t.Error("ListReviews() with no workspace open returned no error, want one")
	}

	// Another editor changes the file while the workspace is closed.
	writeFile(t, modFolder, "a.txt", "A\nb\nC\n")
	if err := service.workspace.OpenWorkspace(workspaceID); err != nil {
		t.Fatalf("OpenWorkspace() returned an error: %v", err)
	}
	opened, err := service.OpenReview(path, turnID)
	if want := "A\nb\nc\n"; err != nil || opened.Before.Text != want || opened.After.Text != "A\nb\nC\n" {
		t.Errorf("OpenReview() = %q to %q, %v, want %q before", opened.Before.Text, opened.After.Text, err, want)
	}
}

func TestOpenReviews_deleteGone(t *testing.T) {
	service, _ := makeService(t, nil)
	gone := filepath.Join(resolveReviews(service.folders), "gone")
	kept := filepath.Join(resolveCopies(service.folders), workspaceID)
	writeFile(t, gone, textIndex, "")
	writeFile(t, kept, textIndex, "")

	if err := service.reviews.deleteGone([]app.Workspace{{ID: workspaceID}}); err != nil {
		t.Fatalf("deleteGone() returned an error: %v", err)
	}
	if files.IsFolder(gone) || !files.IsFolder(kept) {
		t.Errorf("deleteGone() left %s = %t and %s = %t, want the second alone", gone, files.IsFolder(gone), kept, files.IsFolder(kept))
	}
}
