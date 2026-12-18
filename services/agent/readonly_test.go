package agent

import (
	"os"
	"slices"
	"testing"
	"time"

	"paradox-modding-tools/internal/files"
)

func TestReadOnlyFiles_hold(t *testing.T) {
	service, modFolder := makeService(t, nil)
	open := service.workspace.FindOpenWorkspace()
	gameFolder := files.Join(open.Install.Folder, "game")
	first := writeFile(t, gameFolder, "first.txt", "first")
	large := writeFile(t, gameFolder, "large.txt", "")
	if err := os.Truncate(large, 32<<20); err != nil {
		t.Fatalf("make a large file: %v", err)
	}

	readOnly := newReadOnlyFiles(open)
	readOnly.begunAt = time.Now().Add(time.Minute) // after every file above
	if readOnly.has(files.Join(modFolder, "a.txt")) || !readOnly.has(first) {
		t.Error("has() wants the game's file alone, and not the mod's")
	}

	// One that was changed since the turn began, as late is, may be the agent's work already.
	late := writeFile(t, gameFolder, "late.txt", "late")
	after := readOnly.begunAt.Add(time.Minute)
	if err := os.Chtimes(late, after, after); err != nil {
		t.Fatalf("set the time of a file: %v", err)
	}
	for _, path := range []string{first, large, late, gameFolder} {
		if err := readOnly.hold(path); err != nil {
			t.Errorf("hold(%q) returned an error: %v", path, err)
		}
	}

	for _, relativePath := range []string{"first.txt", "large.txt", "late.txt"} {
		writeFile(t, gameFolder, relativePath, "agent")
	}
	restored, err := readOnly.restore()
	if err != nil || !slices.Equal(restored, []string{first}) {
		t.Errorf("restore() = %q, %v, want %q alone", restored, err, first)
	}
	if got := readFile(t, first); got != "first" {
		t.Errorf("restore() left %q, want the text before", got)
	}
	if again, err := readOnly.restore(); err != nil || len(again) != 0 {
		t.Errorf("restore() again = %q, %v, want nothing to put back", again, err)
	}
}
