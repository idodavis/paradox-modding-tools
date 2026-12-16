package files

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/google/go-cmp/cmp"
)

func TestNewWatcher(t *testing.T) {
	folder := t.TempDir()
	writeFiles(t, folder, "mod/common/a.txt", "mod/.git/HEAD", "mod/.claude/settings.json", "game/readme.txt")
	errorLog := Join(folder, "game/logs/error.log")

	watcher := newWatcher(t, []string{Join(folder, "mod"), errorLog}, []string{".claude"})

	got := foldPaths(watcher.notifier.WatchList())
	want := foldPaths([]string{
		Join(folder, "mod"),
		Join(folder, "mod/.claude"),
		Join(folder, "mod/common"),
		Join(folder, "game"),
	})
	if !slices.Equal(got, want) {
		t.Errorf("NewWatcher() of a mod and an error log not there yet watches %q, want %q", got, want)
	}
}

func TestWatcher_Move(t *testing.T) {
	folder := t.TempDir()
	writeFiles(t, folder, "mod/common/traits/a.txt", "mod/events/e.txt")

	watcher := newWatcher(t, []string{Join(folder, "mod")}, nil)
	path, newPath := Join(folder, "mod/common"), Join(folder, "mod/moved")

	// The file events of one move are met during the next.
	for range 50 {
		if err := watcher.Move(path, newPath); err != nil {
			t.Fatalf("Move() returned an error: %v", err)
		}
		if err := watcher.Move(newPath, path); err != nil {
			t.Fatalf("Move() back returned an error: %v", err)
		}
	}
}

func TestWatcher_MoveError(t *testing.T) {
	folder := t.TempDir()
	writeFiles(t, folder, "mod/common/traits/a.txt", "mod/events/e.txt")

	watcher := newWatcher(t, []string{Join(folder, "mod")}, nil)
	want := foldPaths(watcher.notifier.WatchList())
	if err := watcher.Move(Join(folder, "mod/common"), Join(folder, "mod/events")); err == nil {
		t.Error("Move() over a folder returned no error, want one")
	}
	if got := foldPaths(watcher.notifier.WatchList()); !slices.Equal(got, want) {
		t.Errorf("after an error of Move() the watcher watches %q, want %q", got, want)
	}
}

func TestWatcher_MoveWatchedPath(t *testing.T) {
	folder := t.TempDir()
	writeFiles(t, folder, "mod/common/a.txt")

	reports := make(chan []FileChange, 100)
	watch, err := NewWatcher([]string{Join(folder, "mod")}, nil, func(changes []FileChange) { reports <- changes })
	if err != nil {
		t.Fatalf("NewWatcher() returned an error: %v", err)
	}
	t.Cleanup(func() {
		if err := watch.Close(); err != nil {
			t.Errorf("Close() returned an error: %v", err)
		}
	})

	if err := watch.Move(Join(folder, "mod"), Join(folder, "moved")); err != nil {
		t.Fatalf("Move() returned an error: %v", err)
	}

	// The folder above the watched path is watched in its place, in the background.
	for start := time.Now(); len(watch.notifier.WatchList()) == 0 && time.Since(start) < 10*time.Second; {
		time.Sleep(time.Millisecond)
	}
	if err := watch.Move(Join(folder, "moved"), Join(folder, "mod")); err != nil {
		t.Fatalf("Move() back returned an error: %v", err)
	}

	select {
	case got := <-reports:
		if want := []FileChange{{Path: Join(folder, "mod"), Rescan: true}}; !slices.Equal(got, want) {
			t.Errorf("after the watched path came back the report is %+v, want %+v", got, want)
		}
	case <-time.After(10 * time.Second):
		t.Error("after the watched path came back nothing was reported in 10 seconds")
	}
}

func TestWatcher_Close(t *testing.T) {
	folder := t.TempDir()
	for position := range 100 {
		writeFiles(t, folder, fmt.Sprintf("mod/f%d/a.txt", position))
	}

	// The bubble fails the test where a goroutine started in it is left once it ends.
	synctest.Test(t, func(t *testing.T) {
		watcher, err := NewWatcher([]string{Join(folder, "mod")}, nil, func([]FileChange) {})
		if err != nil {
			t.Fatalf("NewWatcher() returned an error: %v", err)
		}

		// As a git checkout makes many folders at once.
		for position := range 100 {
			watcher.queueWatch(Join(folder, fmt.Sprintf("mod/f%d", position)))
		}

		if err := watcher.Close(); err != nil {
			t.Errorf("Close() during a burst of new folders returned an error: %v", err)
		}
	})
}

func TestToFileEvents(t *testing.T) {
	mod, agents, errorLog := "/m", "/m/.claude", "/logs/error.log"
	paths := []string{mod, agents, errorLog}

	tests := []struct {
		notifierEvent fsnotify.Event
		want          []fileEvent
	}{
		{
			notifierEvent: fsnotify.Event{Name: "/m/x.txt", Op: fsnotify.Remove},
			want:          []fileEvent{{watched: mod, path: "/m/x.txt", op: fsnotify.Remove}},
		},
		{
			notifierEvent: fsnotify.Event{Name: mod, Op: fsnotify.Write},
			want:          []fileEvent{{watched: mod, path: mod, op: fsnotify.Write}},
		},
		{
			notifierEvent: fsnotify.Event{Name: mod, Op: fsnotify.Remove},
			want:          []fileEvent{makeRescan(mod, fsnotify.Remove), makeRescan(agents, fsnotify.Remove)},
		},
		{
			notifierEvent: fsnotify.Event{Name: "/M", Op: fsnotify.Rename},
			want:          []fileEvent{makeRescan(mod, fsnotify.Rename), makeRescan(agents, fsnotify.Rename)},
		},
		{
			notifierEvent: fsnotify.Event{Name: "/logs", Op: fsnotify.Create},
			want:          []fileEvent{makeRescan(errorLog, fsnotify.Create)},
		},
		{
			notifierEvent: fsnotify.Event{Name: errorLog, Op: fsnotify.Write},
			want:          []fileEvent{{watched: errorLog, path: errorLog, op: fsnotify.Write}},
		},
		{notifierEvent: fsnotify.Event{Name: "/logs/other.log", Op: fsnotify.Create}},
	}

	for _, test := range tests {
		if got := toFileEvents(paths, test.notifierEvent); !slices.Equal(got, test.want) {
			t.Errorf("toFileEvents(%q, %v) = %+v, want %+v", paths, test.notifierEvent, got, test.want)
		}
	}
}

func TestFindWatched(t *testing.T) {
	paths := []string{"/mods/a", "/mods/a/.claude", "/logs/game.log"}

	tests := []struct {
		path   string
		want   string
		wantOK bool
	}{
		{path: "/mods/a/common/x.txt", want: "/mods/a", wantOK: true},
		{path: "/mods/a/.claude/settings.json", want: "/mods/a/.claude", wantOK: true},
		{path: "/Logs/game.log", want: "/logs/game.log", wantOK: true},
		{path: "/logs/other.log"},
		{path: "/mods/ab/x.txt"},
	}

	for _, test := range tests {
		got, ok := findWatched(paths, test.path)
		if got != test.want || ok != test.wantOK {
			t.Errorf("findWatched(%q, %q) = %q, %t, want %q, %t", paths, test.path, got, ok, test.want, test.wantOK)
		}
	}
}

func TestGather(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fileEvents := make(chan fileEvent)
		reports := make(chan []FileChange, 4)
		go gather(fileEvents, func(changes []FileChange) { reports <- changes })

		fileEvents <- makeFileEvent("mod/first.txt", fsnotify.Write)
		time.Sleep(150 * time.Millisecond)
		fileEvents <- makeFileEvent("mod/second.txt", fsnotify.Write)
		time.Sleep(150 * time.Millisecond)
		synctest.Wait()

		if len(reports) != 0 {
			t.Fatalf("150 ms after the last file event, gather reported %+v, want nothing until the disk is still",
				<-reports)
		}

		time.Sleep(50 * time.Millisecond)
		synctest.Wait()

		want := []FileChange{{Path: "mod/first.txt"}, {Path: "mod/second.txt"}}
		select {
		case got := <-reports:
			if !slices.Equal(got, want) {
				t.Errorf("200 ms after the last file event, gather reported %+v, want %+v", got, want)
			}
		default:
			t.Errorf("200 ms after the last file event, gather reported nothing, want %+v", want)
		}

		close(fileEvents)
	})
}

func TestGatherAtReport(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fileEvents := make(chan fileEvent)
		reports := make(chan []FileChange, 4)
		answer := make(chan struct{})
		go gather(fileEvents, func(changes []FileChange) {
			reports <- changes
			<-answer
		})

		fileEvents <- makeFileEvent("mod/first.txt", fsnotify.Write)
		time.Sleep(time.Second)

		// Received while the first report waits, which the send would wait for else.
		fileEvents <- makeFileEvent("mod/second.txt", fsnotify.Write)
		time.Sleep(time.Second)
		synctest.Wait()
		if len(reports) != 1 {
			t.Errorf("during a report gather made %d, want that one alone", len(reports))
		}

		close(answer)
		time.Sleep(time.Second)
		synctest.Wait()

		<-reports
		want := []FileChange{{Path: "mod/second.txt"}}
		if len(reports) != 1 {
			t.Fatalf("after a report gather made %d more, want 1", len(reports))
		}
		if got := <-reports; !slices.Equal(got, want) {
			t.Errorf("after a report gather reported %+v, want %+v", got, want)
		}

		close(fileEvents)
	})
}

func TestMerge(t *testing.T) {
	tests := []struct {
		name       string
		fileEvents []fileEvent
		want       []FileChange
	}{
		{
			name: "made_then_deleted",
			fileEvents: []fileEvent{
				makeFileEvent("mod/a.txt", fsnotify.Create),
				makeFileEvent("mod/a.txt", fsnotify.Write),
				makeFileEvent("mod/a.txt", fsnotify.Remove),
			},
		},
		{
			name: "deleted_then_made",
			fileEvents: []fileEvent{
				makeFileEvent("mod/b.txt", fsnotify.Remove),
				makeFileEvent("mod/b.txt", fsnotify.Create),
			},
			want: []FileChange{{Path: "mod/b.txt"}},
		},
		{
			name: "renamed",
			fileEvents: []fileEvent{
				makeFileEvent("mod/old.txt", fsnotify.Rename),
				makeFileEvent("mod/new.txt", fsnotify.Create),
			},
			want: []FileChange{{Path: "mod/new.txt"}, {Path: "mod/old.txt", Deleted: true}},
		},
		{
			name: "rescan_in_place_of_its_changes",
			fileEvents: []fileEvent{
				makeFileEvent("agents/c.txt", fsnotify.Write),
				makeFileEvent("other/d.txt", fsnotify.Write),
				makeRescan("agents", 0),
				makeRescan("agents", 0),
			},
			want: []FileChange{{Path: "agents", Rescan: true}, {Path: "other/d.txt"}},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if diff := cmp.Diff(test.want, merge(test.fileEvents)); diff != "" {
				t.Errorf("merge(%+v) (-want +got):\n%s", test.fileEvents, diff)
			}
		})
	}
}

// newWatcher watches paths with a report that does nothing, and closes the watcher when the test
// ends.
func newWatcher(t *testing.T, paths, dotFolders []string) *Watcher {
	t.Helper()

	watcher, err := NewWatcher(paths, dotFolders, func([]FileChange) {})
	if err != nil {
		t.Fatalf("watch %q: %v", paths, err)
	}

	t.Cleanup(func() {
		if err := watcher.Close(); err != nil {
			t.Errorf("close the watcher: %v", err)
		}
	})

	return watcher
}

// makeFileEvent returns a file event below the watched path that its path opens with.
func makeFileEvent(path string, op fsnotify.Op) fileEvent {
	watched, _, _ := strings.Cut(path, "/")

	return fileEvent{watched: watched, path: path, op: op}
}

// makeRescan returns a file event of a watched path itself, which is to be read again whole.
func makeRescan(watched string, op fsnotify.Op) fileEvent {
	return fileEvent{watched: watched, path: watched, op: op, rescan: true}
}

// foldPaths returns the folded paths of paths, sorted, as a watch list is in no order.
func foldPaths(paths []string) []string {
	folded := make([]string, len(paths))
	for position, path := range paths {
		folded[position] = FoldPath(path)
	}
	slices.Sort(folded)

	return folded
}
