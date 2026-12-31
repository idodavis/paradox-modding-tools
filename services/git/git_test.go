package git

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

const (
	testBranch = "main"
	testFile   = "a.txt"
)

var startApp = sync.OnceFunc(func() { application.New(application.Options{}) })

func TestService_ReadStatus(t *testing.T) {
	service, folder := createRepository(t)
	verify := func(want ...Change) {
		t.Helper()

		status, err := service.ReadStatus(folder)
		must(t, err)
		if status.Branch != testBranch || !slices.Equal(status.Changes, want) {
			t.Fatalf("ReadStatus() = %+v, want changes %+v", status, want)
		}
	}

	writeFile(t, folder, testFile, "one\n")
	verify(Change{Path: testFile, Status: "untracked", Unstaged: true})

	mustRun(t, service, folder, "add", "--", testFile)
	verify(Change{Path: testFile, Status: "added", Staged: true})

	mustRun(t, service, folder, "commit", "-m", "add")
	verify()

	writeFile(t, folder, testFile, "two\n")
	verify(Change{Path: testFile, Status: "modified", Unstaged: true})

	mustRun(t, service, folder, "add", "--", testFile)
	mustRun(t, service, folder, "commit", "-m", "change")

	target := "b.txt"
	mustRun(t, service, folder, "mv", testFile, target)
	verify(Change{Path: target, From: testFile, Status: "renamed", Staged: true})

	mustRun(t, service, folder, "commit", "-m", "move")
	must(t, os.Remove(filepath.Join(folder, target)))
	verify(Change{Path: target, Status: "deleted", Unstaged: true})
}

func TestService_ReadFileAndDiffFile(t *testing.T) {
	service, folder := createRepository(t)
	writeFile(t, folder, testFile, "old\nkeep\n")
	mustRun(t, service, folder, "add", "--", testFile)
	mustRun(t, service, folder, "commit", "-m", "old")

	writeFile(t, folder, testFile, "new\nkeep\nadded\n")
	mustRun(t, service, folder, "add", "--", testFile)

	for revision, want := range map[string]string{
		":0":   "new\nkeep\nadded\n",
		"HEAD": "old\nkeep\n",
	} {
		text, err := service.ReadFile(folder, revision, testFile)
		must(t, err)
		if text != want {
			t.Fatalf("ReadFile(%q) = %q, want %q", revision, text, want)
		}
	}

	if _, err := service.ReadFile(folder, "HEAD", "missing.txt"); err == nil {
		t.Fatal("ReadFile(missing.txt) = nil error, want error")
	}

	hunks, err := service.DiffFile(filepath.Join(folder, testFile), "new\nkeep\nadded\n")
	must(t, err)
	wantHunks := []Hunk{
		{Kind: "changed", Start: 1, End: 1},
		{Kind: "added", Start: 3, End: 3},
	}
	if !slices.Equal(hunks, wantHunks) {
		t.Errorf("DiffFile() = %+v, want %+v", hunks, wantHunks)
	}
}

func TestService_ListRefs(t *testing.T) {
	service, folder := createRepository(t)
	writeFile(t, folder, testFile, "one\n")
	mustRun(t, service, folder, "add", "--", testFile)
	mustRun(t, service, folder, "commit", "-m", "first")
	mustRun(t, service, folder, "switch", "-c", "feature")

	commits, err := service.ListCommits(folder, 1, nil)
	must(t, err)
	latest := commits[0]

	refs, err := service.ListRefs(folder)
	must(t, err)
	want := []Ref{
		{Name: "feature", Kind: "branch", Hash: latest.Hash, Date: latest.Date, Current: true},
		{Name: testBranch, Kind: "branch", Hash: latest.Hash, Date: latest.Date},
	}
	if !slices.Equal(refs, want) {
		t.Fatalf("ListRefs() = %+v, want %+v", refs, want)
	}
}

func TestService_ListCommits(t *testing.T) {
	service, folder := createRepository(t)
	commits, err := service.ListCommits(folder, 10, []string{testBranch})
	must(t, err)
	if len(commits) != 0 {
		t.Fatalf("ListCommits(empty) = %+v, want empty", commits)
	}

	subjects := []string{"first", "second"}
	for _, subject := range subjects {
		writeFile(t, folder, testFile, subject)
		mustRun(t, service, folder, "add", "--", testFile)
		mustRun(t, service, folder, "commit", "-m", subject)
	}

	commits, err = service.ListCommits(folder, 10, []string{testBranch})
	must(t, err)
	if len(commits) != 2 {
		t.Fatalf("ListCommits() = %+v, want 2 commits", commits)
	}

	newest, oldest := commits[0], commits[1]
	wantRefs := []Ref{{Name: testBranch, Kind: refKinds["refs/heads/"], Current: true}}
	if newest.Subject != subjects[1] ||
		!slices.Equal(newest.Parents, []string{oldest.Hash}) ||
		newest.Date.IsZero() ||
		!strings.HasPrefix(newest.Hash, newest.Short) ||
		!slices.Equal(newest.Refs, wantRefs) {
		t.Fatalf("newest commit = %+v", newest)
	}

	if oldest.Subject != subjects[0] || len(oldest.Parents) != 0 || len(oldest.Refs) != 0 {
		t.Fatalf("oldest commit = %+v", oldest)
	}

	commits, err = service.ListCommits(folder, 1, []string{testBranch})
	must(t, err)
	if len(commits) != 1 || commits[0].Hash != newest.Hash {
		t.Fatalf("ListCommits(limit 1) = %+v, want newest alone", commits)
	}
}

func createRepository(t *testing.T) (*Service, string) {
	t.Helper()

	startApp()
	service := &Service{Workspace: &workspace.Service{}, Jobs: &app.Jobs{}}
	if !service.IsInstalled() {
		t.Skip("git is not installed")
	}

	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	folder := t.TempDir()
	t.Cleanup(func() {
		_ = filepath.WalkDir(filepath.Join(folder, ".git"), func(entryPath string, entry os.DirEntry, err error) error {
			if err == nil && !entry.IsDir() {
				_ = os.Chmod(entryPath, 0o666)
			}

			return nil
		})
	})
	mustRun(t, service, folder, "init", "-q", "-b", testBranch)
	for _, pair := range [][2]string{
		{"user.name", "Tester"},
		{"user.email", "tester@example.com"},
		{"core.autocrlf", "false"},
	} {
		mustRun(t, service, folder, "config", pair[0], pair[1])
	}

	return service, folder
}

func writeFile(t *testing.T, folder, rel, text string) {
	t.Helper()

	must(t, os.WriteFile(filepath.Join(folder, rel), []byte(text), 0o644))
}

func mustRun(t *testing.T, service *Service, folder string, args ...string) {
	t.Helper()

	_, err := service.Run(folder, args...)
	must(t, err)
}

func must(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}
