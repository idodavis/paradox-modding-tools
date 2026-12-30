package workspace

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/fsnotify/fsnotify"

	"paradox-modding-tools/internal/files"
)

// Watcher watches folders on disk for changed and deleted files.
type Watcher struct {
	notifier *fsnotify.Watcher
	done     chan struct{}
}

var watchedFolders = []string{".claude", ".codex", ".github", ".workshop"}

func startWatcher(dirs []string, change func(changes []FileChange)) (*Watcher, error) {
	notifier, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}

	for _, dir := range dirs {
		if err := addFolders(notifier, dir); err != nil {
			return nil, errors.Join(err, notifier.Close())
		}
	}

	watcher := &Watcher{notifier: notifier, done: make(chan struct{})}
	go watcher.run(change)

	return watcher, nil
}

func addFolders(notifier *fsnotify.Watcher, dir string) error {
	return filepath.WalkDir(dir, func(path string, child fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err

		case !child.IsDir():
			return nil

		case path != dir && !isWatched(child.Name()):
			return filepath.SkipDir
		}

		return notifier.Add(path)
	})
}

func isWatched(folder string) bool {
	return !files.IsHiddenDir(folder) || slices.Contains(watchedFolders, folder)
}

func (w *Watcher) run(change func(changes []FileChange)) {
	defer close(w.done)

	pending := map[string]bool{}
	var batch <-chan time.Time
	for {
		select {
		case event, ok := <-w.notifier.Events:
			if !ok {
				return
			}

			isSkipped := event.Op == fsnotify.Chmod ||
				(files.IsFolder(event.Name) && !isWatched(filepath.Base(event.Name)))
			if isSkipped {
				continue
			}

			if event.Has(fsnotify.Create) {
				go func() { _ = addFolders(w.notifier, event.Name) }()
			}

			if len(pending) == 0 {
				batch = time.After(200 * time.Millisecond)
			}

			pending[event.Name] = true

		case _, ok := <-w.notifier.Errors:
			if !ok {
				return
			}

		case <-batch:
			paths := slices.Sorted(maps.Keys(pending))
			changes := make([]FileChange, len(paths))
			for position, path := range paths {
				_, err := os.Stat(path)
				changes[position] = FileChange{Path: path, Deleted: errors.Is(err, fs.ErrNotExist)}
			}

			clear(pending)
			batch = nil
			change(changes)
		}
	}
}

// Close stops the watcher and waits for any pending callback to return.
func (w *Watcher) Close() {
	_ = w.notifier.Close()
	<-w.done
}

// Move moves source to target after unwatching folders inside source so Windows permits folder
// renames.
func (w *Watcher) Move(source, target string) error {
	for _, dir := range w.notifier.WatchList() {
		if files.IsWithin(source, dir) {
			_ = w.notifier.Remove(dir)
		}
	}

	err := move(source, target)
	if err != nil {
		_ = addFolders(w.notifier, source)
	}

	return err
}
