package files

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// A FileChange is what in the end happened to one path while the disk was busy.
type FileChange struct {
	Path    string `json:"path"`
	Deleted bool   `json:"deleted"`

	// Rescan is set where a change below a watched path, which Path then is, may have been missed.
	// Everything below it is to be read again, and no other change below it is reported.
	Rescan bool `json:"rescan"`
}

// A Watcher watches paths for what changes on disk below them. A folder is watched with the
// folders below it, and a file, or a path that is not there yet, through the nearest folder that
// holds it. Its methods are safe for use by several goroutines.
type Watcher struct {
	notifier *fsnotify.Watcher

	// paths are the watched paths, as given.
	paths []string

	// dotFolders are the dot folders watched beside the folders a walk of a root reads.
	dotFolders []string

	fileEvents chan fileEvent

	// queue holds the paths waiting for the goroutine that watches them, and mu guards it. queued
	// holds a value while queue holds a path.
	mu     sync.Mutex
	queue  []string
	queued chan struct{}

	// moving is held while a queued path is watched and while Move moves one, so that neither
	// happens during the other.
	moving sync.Mutex

	// stop is closed by Close, and watching once the goroutine that watches has returned.
	stop     chan struct{}
	watching chan struct{}

	// running counts the goroutines that read the notifier and gather its file events.
	running sync.WaitGroup
}

// NewWatcher watches paths, and calls report with what changed below them each time the disk has
// been still for 200 ms. It makes one call at a time: what changes during one is in the next. Since
// Close waits for report to return, report does not call it. The caller closes the Watcher.
func NewWatcher(paths, dotFolders []string, report func(changes []FileChange)) (*Watcher, error) {
	notifier, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}

	w := &Watcher{
		notifier:   notifier,
		paths:      paths,
		dotFolders: dotFolders,
		fileEvents: make(chan fileEvent),
		queued:     make(chan struct{}, 1),
		stop:       make(chan struct{}),
		watching:   make(chan struct{}),
	}
	// The notifier is read before anything is watched, since on Windows its Add waits on its
	// reader, which may be waiting to hand run a file event.
	go w.watchQueued()
	w.running.Go(w.run)
	w.running.Go(func() { gather(w.fileEvents, report) })

	for _, path := range paths {
		if err := w.watch(path); err != nil {
			return nil, errors.Join(err, w.Close())
		}
	}

	return w, nil
}

// Move moves a file or a folder as the function Move does. Windows refuses to move a folder while
// one below it is watched, so none is until the move is done. A folder moved elsewhere below a
// watched path is watched there through the file event that tells of it.
func (w *Watcher) Move(path, newPath string) error {
	w.moving.Lock()
	defer w.moving.Unlock()

	var removed []string
	for _, watched := range w.notifier.WatchList() {
		// One the notifier no longer has is gone, and needs no watching after either.
		if IsWithin(path, watched) && w.notifier.Remove(watched) == nil {
			removed = append(removed, watched)
		}
	}

	if err := Move(path, newPath); err != nil {
		for _, watched := range removed {
			err = errors.Join(err, w.notifier.Add(watched))
		}

		return err
	}

	// No file event tells that a watched path itself is gone, now that it is not watched.
	for _, watched := range w.paths {
		if IsWithin(path, watched) {
			w.queueWatch(watched)
		}
	}

	return nil
}

// Close stops the watcher, once. It returns when every goroutine of the Watcher has, a report
// under way first.
func (w *Watcher) Close() error {
	close(w.stop)
	<-w.watching

	err := w.notifier.Close()
	w.running.Wait()

	return err
}

// watch watches a path: a folder with the folders below it, and anything else through the nearest
// folder that holds it.
func (w *Watcher) watch(path string) error {
	if IsFolder(path) {
		return w.watchFolders(path)
	}

	folder, ok := FindNearestFolder(path)
	if !ok {
		return fmt.Errorf("no folder on disk holds %s", path)
	}

	return w.notifier.Add(folder)
}

// watchFolders watches a folder and the folders below it, but dot folders it was not given.
func (w *Watcher) watchFolders(folder string) error {
	return filepath.WalkDir(folder, func(path string, child fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case !child.IsDir():
			return nil
		case path != folder && !w.isWatched(child.Name()):
			return filepath.SkipDir
		}

		return w.notifier.Add(path)
	})
}

func (w *Watcher) isWatched(folderName string) bool {
	return !IsHiddenFolder(folderName) || slices.Contains(w.dotFolders, folderName)
}

// watchQueued watches the queued paths, one at a time, until Close stops it. Watching is done
// here and not by run, since on Windows the notifier's Add waits on the notifier's own reader,
// which may be waiting to hand run a file event. An error is dropped, since a path that cannot be
// watched now is gone again, and its file event tells of it.
func (w *Watcher) watchQueued() {
	defer close(w.watching)

	for {
		select {
		case <-w.stop:
			return
		case <-w.queued:
		}

		w.mu.Lock()
		paths := w.queue
		w.queue = nil
		w.mu.Unlock()

		for _, path := range paths {
			select {
			case <-w.stop:
				return
			default:
				w.moving.Lock()
				_ = w.watch(path)
				w.moving.Unlock()
			}
		}
	}
}

// queueWatch queues a path for watchQueued. It never waits, so that run never does.
func (w *Watcher) queueWatch(path string) {
	w.mu.Lock()
	w.queue = append(w.queue, path)
	w.mu.Unlock()

	select {
	case w.queued <- struct{}{}:
	default:
	}
}

// run passes the notifier's file events on to gather until the notifier is closed.
func (w *Watcher) run() {
	defer close(w.fileEvents)

	for {
		select {
		case notifierEvent, ok := <-w.notifier.Events:
			if !ok {
				return
			}

			w.pass(notifierEvent)

		case _, ok := <-w.notifier.Errors:
			if !ok {
				return
			}

			// An error of the notifier names no path, and any of them, an overflow first, may mean
			// that file events were lost.
			for _, path := range w.paths {
				w.fileEvents <- fileEvent{watched: path, path: path, rescan: true}
			}
		}
	}
}

// pass passes one of the notifier's file events on to gather, and queues what it tells of for
// watching.
func (w *Watcher) pass(notifierEvent fsnotify.Event) {
	if notifierEvent.Op == fsnotify.Chmod ||
		IsFolder(notifierEvent.Name) && !w.isWatched(filepath.Base(notifierEvent.Name)) {
		return
	}

	w.watchAfter(notifierEvent)

	for _, fileEvent := range toFileEvents(w.paths, notifierEvent) {
		w.fileEvents <- fileEvent
	}
}

// watchAfter queues for watching what a file event tells of: a folder made below a watched
// folder, and a watched path after it, or a folder above it, was made, removed or renamed.
func (w *Watcher) watchAfter(notifierEvent fsnotify.Event) {
	if !notifierEvent.Has(fsnotify.Create | fsnotify.Remove | fsnotify.Rename) {
		return
	}

	for _, path := range w.paths {
		switch {
		case notifierEvent.Has(fsnotify.Create) && IsUnder(path, notifierEvent.Name) && IsFolder(notifierEvent.Name):
			w.queueWatch(notifierEvent.Name)
		case IsWithin(notifierEvent.Name, path):
			w.queueWatch(path)
		}
	}
}

// A fileEvent is one file event of the notifier, below the watched path it falls under.
type fileEvent struct {
	watched string
	path    string
	op      fsnotify.Op

	// rescan is set where a change below the watched path may have been missed.
	rescan bool
}

// toFileEvents returns what a file event of the notifier tells of the watched paths. A watched
// path that is made, removed or renamed, itself or with a folder above it, is to be read again
// whole, as when Steam or git replaces a mod's folder. Any other file event is passed on below the
// innermost watched path that holds it.
func toFileEvents(paths []string, notifierEvent fsnotify.Event) []fileEvent {
	moved := notifierEvent.Has(fsnotify.Create | fsnotify.Remove | fsnotify.Rename)

	var fileEvents []fileEvent
	for _, watched := range paths {
		if moved && IsWithin(notifierEvent.Name, watched) {
			fileEvents = append(fileEvents, fileEvent{watched: watched, path: watched, op: notifierEvent.Op, rescan: true})
		}
	}

	watched, ok := findWatched(paths, notifierEvent.Name)
	if ok && (!moved || FoldPath(watched) != FoldPath(notifierEvent.Name)) {
		fileEvents = append(fileEvents, fileEvent{watched: watched, path: notifierEvent.Name, op: notifierEvent.Op})
	}

	return fileEvents
}

// findWatched returns the innermost watched path that is a path or holds it, and false where none
// does.
func findWatched(paths []string, path string) (string, bool) {
	watched, ok := "", false
	for _, other := range paths {
		if IsWithin(other, path) && len(other) > len(watched) {
			watched, ok = other, true
		}
	}

	return watched, ok
}

// gather merges the file events it receives until none has come for 200 ms, and reports them. It
// returns once fileEvents is closed and a report under way has returned, and drops what it holds
// then.
//
// It receives during a report too. The notifier answers no call while a file event of its own waits
// to be received, and a report may be waiting for whoever made that call.
func gather(fileEvents <-chan fileEvent, report func(changes []FileChange)) {
	const stillDelay = 200 * time.Millisecond

	timer := time.NewTimer(stillDelay)
	timer.Stop()

	var held []fileEvent
	var reporting sync.Mutex
	for {
		select {
		case received, ok := <-fileEvents:
			if !ok {
				timer.Stop()
				reporting.Lock() // once the report has returned

				return
			}

			held = append(held, received)
			timer.Reset(stillDelay)

		case <-timer.C:
			if !reporting.TryLock() {
				timer.Reset(stillDelay)

				continue
			}

			changes := merge(held)
			held = nil
			go func() {
				defer reporting.Unlock()
				if len(changes) > 0 {
					report(changes)
				}
			}()
		}
	}
}

// merge returns what in the end happened to each path of a burst of file events, in the order of
// the paths. A path made and then deleted is left out, and one deleted and then made is changed. A
// watched path to be read again stands in place of every change below it.
func merge(fileEvents []fileEvent) []FileChange {
	// A path's first file event decides whether it was made, and its last whether it is deleted.
	type merging struct {
		watched          string
		created, deleted bool
	}

	rescans := map[string]bool{}
	mergings := map[string]merging{}

	for _, fileEvent := range fileEvents {
		if fileEvent.rescan {
			rescans[fileEvent.watched] = true

			continue
		}

		pathMerging, ok := mergings[fileEvent.path]
		if !ok {
			pathMerging = merging{watched: fileEvent.watched, created: fileEvent.op.Has(fsnotify.Create)}
		}

		pathMerging.deleted = fileEvent.op.Has(fsnotify.Remove | fsnotify.Rename)
		mergings[fileEvent.path] = pathMerging
	}

	var changes []FileChange
	for path, pathMerging := range mergings {
		if rescans[pathMerging.watched] || pathMerging.created && pathMerging.deleted {
			continue
		}

		changes = append(changes, FileChange{Path: path, Deleted: pathMerging.deleted})
	}

	for _, watched := range slices.Sorted(maps.Keys(rescans)) {
		changes = append(changes, FileChange{Path: watched, Rescan: true})
	}

	slices.SortFunc(changes, func(fileChange, other FileChange) int {
		return strings.Compare(fileChange.Path, other.Path)
	})

	return changes
}
