package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"paradox-modding-tools/internal/files"
)

func TestFolderCopy_refresh(t *testing.T) {
	cacheFolder, folder := t.TempDir(), t.TempDir()
	for relativePath, text := range map[string]string{
		"changed.txt": "a\r\n", "gone.txt": "a\n", "stays.txt": "a\n", "icon.dds": "a", "nul.txt": "a\x00",
		".claude/skills/feast/SKILL.md": "a\n", ".git/index.txt": "a\n",
	} {
		writeFile(t, folder, relativePath, text)
	}

	copied := openCopy(cacheFolder, []string{folder})
	refreshCopy(t, copied)
	writeFile(t, folder, "changed.txt", "a\r\nb\r\n")
	writeFile(t, folder, "new/made.txt", "a\n")
	if err := os.Remove(filepath.Join(folder, "gone.txt")); err != nil {
		t.Fatalf("delete a file: %v", err)
	}

	fileChanges, err := copied.listDiskChanges()
	if err != nil {
		t.Fatalf("listDiskChanges() returned an error: %v", err)
	}
	want := []files.FileChange{
		{Path: filepath.Join(folder, "changed.txt")}, {Path: filepath.Join(folder, "gone.txt"), Deleted: true},
		{Path: filepath.Join(folder, "new", "made.txt")},
	}
	if diff := cmp.Diff(want, fileChanges); diff != "" {
		t.Errorf("listDiskChanges() differs (-want +got):\n%s", diff)
	}

	tests := []struct {
		relativePath string
		want         string
		wantOK       bool
	}{
		{relativePath: "changed.txt", want: "a\n", wantOK: true},
		{relativePath: "gone.txt", want: "a\n", wantOK: true},
		{relativePath: "new/made.txt", wantOK: true},
		{relativePath: ".claude/skills/feast/SKILL.md", want: "a\n", wantOK: true},
		{relativePath: "icon.dds"},
		{relativePath: "nul.txt"},
	}
	for _, test := range tests {
		got, ok := copied.readText(files.Join(folder, test.relativePath))
		if got.Text != test.want || ok != test.wantOK {
			t.Errorf("readText(%s) = %q, %t, want %q, %t", test.relativePath, got.Text, ok, test.want, test.wantOK)
		}
	}

	refreshCopy(t, copied)
	reopened := openCopy(cacheFolder, []string{folder})
	if fileChanges, err := reopened.listDiskChanges(); err != nil || len(fileChanges) != 0 {
		t.Errorf("listDiskChanges() of the copy opened again = %+v, %v, want none", fileChanges, err)
	}
	if got, _ := reopened.readText(filepath.Join(folder, "changed.txt")); got.Text != "a\nb\n" || got.LineEnding != "\r\n" {
		t.Errorf("readText() of the copy opened again = %+v, want the newest text", got)
	}
}

func TestFolderCopy_move(t *testing.T) {
	folder := t.TempDir()
	writeFile(t, folder, "old/a.txt", "a\n")
	copied := openCopy(t.TempDir(), []string{folder})
	refreshCopy(t, copied)

	if err := os.Rename(filepath.Join(folder, "old"), filepath.Join(folder, "new")); err != nil {
		t.Fatalf("rename a folder: %v", err)
	}
	if !copied.move(filepath.Join(folder, "old"), filepath.Join(folder, "new")) {
		t.Error("move() of a folder with a file = false, want true")
	}
	if fileChanges, err := copied.listDiskChanges(); err != nil || len(fileChanges) != 0 {
		t.Errorf("after move() listDiskChanges() = %+v, %v, want none", fileChanges, err)
	}
	if copied.move(filepath.Join(folder, "old"), filepath.Join(folder, "newer")) {
		t.Error("move() of a folder that is gone = true, want false")
	}
}

// refreshCopy brings a copy up to date with the disk.
func refreshCopy(t *testing.T, copied *folderCopy) {
	t.Helper()

	fileChanges, err := copied.listDiskChanges()
	if err != nil {
		t.Fatalf("listDiskChanges() returned an error: %v", err)
	}
	if err := copied.refresh(fileChanges); err != nil {
		t.Fatalf("refresh() returned an error: %v", err)
	}
}
