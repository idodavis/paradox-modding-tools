package files

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestMount(t *testing.T) {
	mounts, folder := mountWorkspace(t)

	path := Join(folder, "game/dlc/d1/common/traits/c.txt")
	position, ok := mounts.FindFile(path)
	if !ok {
		t.Fatal("FindFile() of a DLC's file found none")
	}

	want := makeFiles(Root{Folder: Join(folder, "game/dlc/d1"), Origin: OriginVanilla}, "common/traits/c.txt")[0]
	if diff := cmp.Diff(want, mounts.Files[position]); diff != "" {
		t.Errorf("a DLC's file inside the game's folder, listed by Mount() (-want +got):\n%s", diff)
	}
}

func TestMounts_FindLoaded(t *testing.T) {
	mounts, folder := mountWorkspace(t)

	tests := []struct {
		relativePath string
		want         string
		wantHidden   []string
	}{
		{relativePath: "common/traits/a.txt", want: "mod1/common/traits/a.txt", wantHidden: []string{"game/common/traits/a.txt"}},
		{relativePath: "Common/Traits/B.txt", want: "mod2/common/traits/b.txt", wantHidden: []string{"game/common/traits/b.txt"}},
		{relativePath: "common/traits/c.txt", want: "game/dlc/d1/common/traits/c.txt"},
		{relativePath: "events/e.txt", wantHidden: []string{"game/events/e.txt"}},
		{relativePath: "events/missing.txt"},
	}

	for _, test := range tests {
		loaded, hidden, ok := mounts.FindLoaded(test.relativePath)

		var hiddenPaths []string
		for _, file := range hidden {
			hiddenPaths = append(hiddenPaths, file.Path)
		}

		var want string
		if test.want != "" {
			want = Join(folder, test.want)
		}

		var wantHidden []string
		for _, relativePath := range test.wantHidden {
			wantHidden = append(wantHidden, Join(folder, relativePath))
		}

		if loaded.Path != want || ok != (want != "") || !slices.Equal(hiddenPaths, wantHidden) {
			t.Errorf("FindLoaded(%q) = %q, %q, %t, want %q, %q, %t",
				test.relativePath, loaded.Path, hiddenPaths, ok, want, wantHidden, want != "")
		}
	}
}

func TestMounts_FindHiding(t *testing.T) {
	mounts, folder := mountWorkspace(t)

	tests := []struct {
		relativePath string
		want         Hiding
		wantOK       bool
	}{
		{
			relativePath: "game/common/traits/a.txt",
			want:         Hiding{HidingRule: HidingShadowed, Root: mounts.Roots[2]},
			wantOK:       true,
		},
		{
			relativePath: "game/events/e.txt",
			want:         Hiding{HidingRule: HidingReplacePath, Root: mounts.Roots[3]},
			wantOK:       true,
		},
		{relativePath: "mod1/common/traits/a.txt"},
		{relativePath: "mod1/events/g.txt"},
	}

	for _, test := range tests {
		position, ok := mounts.FindFile(Join(folder, test.relativePath))
		if !ok {
			t.Fatalf("FindFile(%q) found none", test.relativePath)
		}

		got, ok := mounts.FindHiding(position)
		if diff := cmp.Diff(test.want, got); diff != "" || ok != test.wantOK {
			t.Errorf("FindHiding() of %s reports %t, want %t (-want +got):\n%s", test.relativePath, ok, test.wantOK, diff)
		}
	}
}

func TestMounts_FindHidingUnmounted(t *testing.T) {
	folder := t.TempDir()
	writeFiles(t, folder, "game/in_game/common/x.txt", "mod/common/x.txt", "mod/in_game/common/x.txt")
	stages := []string{"loading_screen", "in_game"}

	mounts, err := Mount([]Root{
		{Folder: Join(folder, "game"), Origin: OriginVanilla, Stages: stages},
		{Folder: Join(folder, "mod"), Origin: "1004", Stages: stages},
	})
	if err != nil {
		t.Fatalf("Mount() returned an error: %v", err)
	}

	position, _ := mounts.FindFile(Join(folder, "mod/common/x.txt"))
	got, ok := mounts.FindHiding(position)
	if diff := cmp.Diff(Hiding{HidingRule: HidingUnmounted}, got); diff != "" || !ok {
		t.Errorf("FindHiding() of a mod's file outside every stage reports %t, want true (-want +got):\n%s", ok, diff)
	}

	loaded, _, ok := mounts.FindLoaded("common/x.txt")
	if want := Join(folder, "mod/in_game/common/x.txt"); loaded.Path != want || !ok {
		t.Errorf("FindLoaded(%q) = %q, %t, want %q, true", "common/x.txt", loaded.Path, ok, want)
	}

	position, _ = mounts.FindFile(loaded.Path)
	if !mounts.IsVanillaFolder(position) {
		t.Errorf("IsVanillaFolder() of %s = false, want true", loaded.Path)
	}
}

func TestMounts_IsReplacedLater(t *testing.T) {
	mounts, folder := mountWorkspace(t)

	tests := []struct {
		relativePath string
		want         bool
	}{
		{relativePath: "mod1/events/g.txt", want: true},
		{relativePath: "game/common/traits/b.txt", want: false},
		{relativePath: "mod2/common/traits/b.txt", want: false},
	}

	for _, test := range tests {
		position, _ := mounts.FindFile(Join(folder, test.relativePath))
		if got := mounts.IsReplacedLater(position); got != test.want {
			t.Errorf("IsReplacedLater() of %s = %t, want %t", test.relativePath, got, test.want)
		}
	}
}

func TestMounts_ListLoaded(t *testing.T) {
	mounts, folder := mountWorkspace(t)

	var got []string
	for _, file := range mounts.ListLoaded("common/traits", FormatScript) {
		got = append(got, file.Path)
	}

	want := []string{
		Join(folder, "game/dlc/d1/common/traits/c.txt"),
		Join(folder, "mod1/common/traits/a.txt"),
		Join(folder, "mod2/common/traits/b.txt"),
	}
	if !slices.Equal(got, want) {
		t.Errorf("ListLoaded(%q) = %q, want %q", "common/traits", got, want)
	}
}

func TestMounts_ListRootFiles(t *testing.T) {
	folder := t.TempDir()
	writeFiles(t, folder, "game/whole.txt", "game/gone.txt", "game/dlc/d2/inner.txt")
	mounts, err := Mount([]Root{{Folder: Join(folder, "game")}, {Folder: Join(folder, "game/dlc/d2")}})
	if err != nil {
		t.Fatalf("Mount() returned an error: %v", err)
	}

	mounts.Remove(FoldPath(Join(folder, "game/gone.txt")))

	tests := []struct {
		root int
		want []string
	}{
		{root: 0, want: []string{"whole.txt"}},
		{root: 1, want: []string{"inner.txt"}},
	}

	for _, test := range tests {
		var got []string
		for _, file := range mounts.ListRootFiles(test.root) {
			got = append(got, file.RelativePath)
		}

		if !slices.Equal(got, test.want) {
			t.Errorf("ListRootFiles(%d) = %q, want %q", test.root, got, test.want)
		}
	}
}

func TestMounts_Filter(t *testing.T) {
	mounts, folder := mountWorkspace(t)
	filtered := mounts.Filter([]string{"mod1"})

	position, _ := filtered.FindFile(Join(folder, "mod2/common/traits/b.txt"))
	if filtered.Has(position) {
		t.Error("Has() of a mod Filter left out = true, want false")
	}

	loaded, _, ok := filtered.FindLoaded("events/e.txt")
	if want := Join(folder, "game/events/e.txt"); loaded.Path != want || !ok {
		t.Errorf("FindLoaded(%q) once the mod that replaces it is left out = %q, %t, want %q, true",
			"events/e.txt", loaded.Path, ok, want)
	}
	if _, _, ok := mounts.FindLoaded("events/e.txt"); ok {
		t.Error("Filter() changed the mounts it was called on")
	}
}

func TestMounts_Refresh(t *testing.T) {
	const changedPath = "mod1/common/traits/a.txt"
	mounts, folder := mountWorkspace(t)
	before := listPaths(mounts)

	writeFiles(t, folder,
		changedPath, "mod1/common/new/n.txt", "mod1/.git/config.txt", "mod1/common/.cache/c.txt",
		"game/dlc/d1/events/d.txt", "elsewhere/e.txt",
	)
	if err := os.RemoveAll(Join(folder, "mod1/events")); err != nil {
		t.Fatalf("delete a folder of the mod: %v", err)
	}

	var changes []FileChange
	for _, relativePath := range []string{
		changedPath, "mod1/common", "mod1/.git/config.txt", "mod1/common/.cache", "mod1/events",
		"game/dlc", "elsewhere/e.txt",
	} {
		changes = append(changes, FileChange{Path: Join(folder, relativePath)})
	}

	refreshed, changed := mounts.Refresh(changes)
	want, err := Mount(mounts.Roots)
	if err != nil {
		t.Fatalf("mount the changed roots: %v", err)
	}

	if got := listPaths(refreshed); !slices.Equal(got, listPaths(want)) {
		t.Errorf("Refresh() lists %q, want what Mount() does, %q", got, listPaths(want))
	}
	if got := listPaths(mounts); !slices.Equal(got, before) {
		t.Errorf("Refresh() left the mounts it was called on with %q, want %q", got, before)
	}

	var got []string
	for _, file := range changed {
		got = append(got, file.Origin+" "+file.RelativePath)
	}

	wantChanged := []string{
		"mod1 events/g.txt", "vanilla common/traits/c.txt", "vanilla events/d.txt",
		"mod1 common/new/n.txt", "mod1 common/traits/a.txt",
	}
	if !slices.Equal(got, wantChanged) {
		t.Errorf("Refresh() says %q changed, want %q", got, wantChanged)
	}
}

func TestMounts_ListDiskChanges(t *testing.T) {
	mounts, folder := mountWorkspace(t)
	if err := os.WriteFile(Join(folder, "game/dlc/d1/common/traits/c.txt"), []byte("c = {}"), 0o644); err != nil {
		t.Fatalf("change a file of the DLC: %v", err)
	}
	if err := os.Remove(Join(folder, "game/common/traits/b.txt")); err != nil {
		t.Fatalf("delete a file of the game: %v", err)
	}
	writeFiles(t, folder, "game/events/new.txt", "mod1/events/new.txt")

	got, err := mounts.ListDiskChanges([]int{0, 1, 3})
	if err != nil {
		t.Fatalf("ListDiskChanges() returned an error: %v", err)
	}

	want := []FileChange{
		{Path: Join(folder, "game/common/traits/b.txt"), Deleted: true},
		{Path: Join(folder, "game/dlc/d1/common/traits/c.txt")},
		{Path: Join(folder, "game/events/new.txt")},
	}
	if !slices.Equal(got, want) {
		t.Errorf("ListDiskChanges() of the game, its DLC and mod2 = %+v, want %+v", got, want)
	}
}

func TestMounts_Copy(t *testing.T) {
	mounts, folder := mountWorkspace(t)
	copied := mounts.Copy()
	path := Join(folder, "mod1/common/traits/a.txt")
	position, _ := copied.FindFile(path)

	copied.Remove(FoldPath(path))

	if copied.IsListed(position) || !mounts.IsListed(position) {
		t.Errorf("after Remove() on a copy, IsListed() = %t on the copy and %t on the original, want false, true",
			copied.IsListed(position), mounts.IsListed(position))
	}

	loaded, _, _ := copied.FindLoaded("common/traits/a.txt")
	if want := Join(folder, "game/common/traits/a.txt"); loaded.Path != want {
		t.Errorf("FindLoaded() once the mod's copy is removed = %q, want %q", loaded.Path, want)
	}

	if added := copied.Add(mounts.Files[position]); added != position {
		t.Errorf("Add() of a file removed before = %d, want its old position %d", added, position)
	}
}

func TestCompareLoadOrder(t *testing.T) {
	tests := []struct {
		first  string
		second string
		want   int
	}{
		{first: "z.txt", second: "b/a.txt", want: -1},
		{first: "c/a.txt", second: "y.txt", want: 1},
		{first: "B.txt", second: "a.txt", want: -1},
		{first: "x/a.txt", second: "x/b.txt", want: -1},
		{first: "x/c.txt", second: "x/c.txt", want: 0},
	}

	for _, test := range tests {
		if got := CompareLoadOrder(test.first, test.second); got != test.want {
			t.Errorf("CompareLoadOrder(%q, %q) = %d, want %d", test.first, test.second, got, test.want)
		}
	}
}

// listPaths returns the paths of the files the mounts list, in their order.
func listPaths(mounts *Mounts) []string {
	var paths []string
	for position, file := range mounts.Files {
		if mounts.IsListed(int32(position)) {
			paths = append(paths, file.Path)
		}
	}

	slices.Sort(paths)

	return paths
}

// mountWorkspace mounts a game with a DLC inside its folder and two mods, the second of which
// replaces the game's events folder, and returns the mounts and the folder that holds them all.
func mountWorkspace(t *testing.T) (*Mounts, string) {
	t.Helper()

	folder := t.TempDir()
	writeFiles(t, folder,
		"game/common/traits/a.txt", "game/common/traits/b.txt", "game/events/e.txt",
		"game/dlc/d1/common/traits/c.txt",
		"mod1/common/traits/a.txt", "mod1/events/g.txt",
		"mod2/common/traits/b.txt",
	)

	mounts, err := Mount([]Root{
		{Folder: filepath.Join(folder, "game"), Origin: OriginVanilla},
		{Folder: filepath.Join(folder, "game", "dlc", "d1"), Origin: OriginVanilla},
		{Folder: filepath.Join(folder, "mod1"), Origin: "mod1"},
		{Folder: filepath.Join(folder, "mod2"), Origin: "mod2", ReplacePaths: []string{"events"}},
	})
	if err != nil {
		t.Fatalf("mount the roots: %v", err)
	}

	return mounts, folder
}
