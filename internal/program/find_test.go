package program

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFind(t *testing.T) {
	home, onPath := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PATH", onPath)

	homeFolder := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(homeFolder, 0o755); err != nil {
		t.Fatalf("make the folder at home: %v", err)
	}
	for _, path := range []string{
		filepath.Join(homeFolder, toFileName("claude")), filepath.Join(homeFolder, toFileName("codex")),
		filepath.Join(onPath, toFileName("codex")), filepath.Join(onPath, "npm.cmd"),
	} {
		if err := os.WriteFile(path, nil, 0o755); err != nil {
			t.Fatalf("write the program %s: %v", path, err)
		}
	}

	tests := []struct {
		name   string
		want   string
		wantOK bool
	}{
		{name: "codex", want: filepath.Join(onPath, toFileName("codex")), wantOK: true},
		{name: "claude", want: filepath.Join(homeFolder, toFileName("claude")), wantOK: true},
		{name: "npm"},
	}

	for _, test := range tests {
		got, ok := Find(test.name, []string{"missing", ".local/bin"})
		if got != test.want || ok != test.wantOK {
			t.Errorf("Find(%q) = %q, %t, want %q, %t", test.name, got, ok, test.want, test.wantOK)
		}
	}
}
