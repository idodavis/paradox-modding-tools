package workspace

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"

	"paradox-modding-tools/internal/engine/game"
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
	return !game.IsHiddenDir(folder) || slices.Contains(watchedFolders, folder)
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

// Rescan updates the mod overlay index for a batch of disk file changes and publishes a new
// Workspace snapshot.
func (w *Workspace) Rescan(changes []FileChange) error {
	w.state.mu.Lock()
	defer w.state.mu.Unlock()

	current := w.Current()
	var changed []game.File
	var failure error
	for position, change := range changes {
		place := current.Locate(change.Path)
		changes[position].Root = place.Origin == OriginAgentFolder && place.RelativePath == ""
		if place.Root == "" || place.Origin == OriginAgentFolder {
			continue
		}

		descriptor := files.Join(place.Root, current.Game.Descriptor)
		if files.FoldPath(descriptor) == place.FoldedPath {
			mod, _ := findMod(current.Order, place.Origin)
			w.refreshModLocked(mod.Mod)
			current = w.Current()
			changes[position].Descriptor = true
		}

		isHidden := slices.ContainsFunc(strings.Split(place.RelativePath, "/"), func(folder string) bool {
			return slices.Contains(watchedFolders, folder)
		})
		if place.Origin == game.OriginVanilla || isHidden {
			continue
		}

		listed, err := current.listChanged(place, change.Deleted)
		changed = append(changed, listed...)
		failure = errors.Join(failure, err)
	}

	unique := uniqueFiles(changed)
	if len(unique) == 0 {
		return failure
	}

	nextIndex := current.Index.Clone()
	if err := nextIndex.ScanFiles(current.Schema, unique); err != nil {
		return errors.Join(failure, err)
	}

	next := *current
	next.Index = nextIndex
	w.state.current.Store(&next)

	w.state.documents.clear()
	for key, document := range w.state.buffers {
		if document.Records != nil {
			w.state.buffers[key] = next.walk(document)
		}
	}

	return failure
}

func uniqueFiles(changed []game.File) []game.File {
	seen := make(map[string]bool, len(changed))
	var unique []game.File
	for _, file := range changed {
		if !seen[file.FoldedPath] {
			seen[file.FoldedPath] = true
			unique = append(unique, file)
		}
	}

	return unique
}

func (w *Workspace) listChanged(place Place, deleted bool) ([]game.File, error) {
	switch {
	case deleted:
		var listed []game.File
		for _, position := range w.Index.ListOwnFiles() {
			file := w.Index.Files[position]
			if files.IsWithin(place.Path, file.Path) {
				listed = append(listed, file)
			}
		}

		return listed, nil

	case files.IsFolder(place.Path):
		listing, err := game.Walk(game.Root{Folder: place.Path})
		listed := make([]game.File, len(listing))
		for position, file := range listing {
			listed[position] = w.Locate(file.Path).File
		}

		return listed, err
	}

	return []game.File{place.File}, nil
}
