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

	// findIgnoreRoot is the Workspace's. It is "" in a mod, since the game reads what git ignores.
	findIgnoreRoot func(path string) string
}

var watchedFolders = []string{".claude", ".codex", ".github", WorkshopFolder}

func startWatcher(
	dirs []string, findIgnoreRoot func(path string) string, change func(changes []FileChange),
) (*Watcher, error) {
	notifier, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}

	watcher := &Watcher{
		notifier: notifier, done: make(chan struct{}), findIgnoreRoot: findIgnoreRoot,
	}
	for _, dir := range dirs {
		if err := watcher.addFolders(dir); err != nil {
			return nil, errors.Join(err, notifier.Close())
		}
	}

	go watcher.run(change)

	return watcher, nil
}

func (w *Watcher) addFolders(dir string) error {
	isSkipped := func(folder string) bool { return !isWatched(filepath.Base(folder)) }
	root := w.findIgnoreRoot(dir)
	// Windows holds a buffer for each watched folder, and a folder of code has many. Where one
	// overflows, its root is read again, which costs no scan outside the mods.
	bufferSize := 64 << 10
	if root != "" {
		bufferSize = 8 << 10
	}

	return files.Walk(dir, root, isSkipped, func(path string, entry fs.DirEntry) error {
		switch {
		case !entry.IsDir():
			return nil

		case root != "" && w.findIgnoreRoot(path) == "":
			return fs.SkipDir // a mod is watched by itself, and what left the workspace not at all
		}

		return w.notifier.AddWith(path, fsnotify.WithBufferSize(bufferSize))
	})
}

// removeFolders stops watching those of the watched folders that isLeft names.
func (w *Watcher) removeFolders(isLeft func(folder string) bool) {
	for _, folder := range w.notifier.WatchList() {
		if isLeft(folder) {
			_ = w.notifier.Remove(folder)
		}
	}
}

func (w *Watcher) isWatching(folder string) bool {
	return slices.Contains(w.notifier.WatchList(), filepath.Clean(folder))
}

func isWatched(folder string) bool {
	return !game.IsHiddenDir(folder) || slices.Contains(watchedFolders, folder)
}

func (w *Watcher) run(change func(changes []FileChange)) {
	defer close(w.done)

	// pending holds each path with events, and whether the first of them made it.
	pending := map[string]bool{}
	var batch <-chan time.Time
	for {
		if len(pending) > 0 && batch == nil {
			batch = time.After(200 * time.Millisecond)
		}

		select {
		case event, ok := <-w.notifier.Events:
			if !ok {
				return
			}

			isFolder := files.IsFolder(event.Name)
			if event.Op == fsnotify.Chmod || (isFolder && !isWatched(filepath.Base(event.Name))) {
				continue
			}

			if isFolder && event.Has(fsnotify.Create) {
				go func() { _ = w.addFolders(event.Name) }()
			}

			if _, ok := pending[event.Name]; !ok {
				pending[event.Name] = event.Has(fsnotify.Create)
			}

		case _, ok := <-w.notifier.Errors:
			if !ok {
				return
			}

			// An error means that events were lost, so every watched folder is read again, once
			// however many errors come in one batch.
			for _, dir := range w.listRoots() {
				if _, ok := pending[dir]; ok {
					continue
				}

				go func() { _ = w.addFolders(dir) }()
				pending[dir] = false
			}

		case <-batch:
			var changes []FileChange
			for _, path := range slices.Sorted(maps.Keys(pending)) {
				_, err := os.Stat(path)
				isDeleted := errors.Is(err, fs.ErrNotExist)
				// What was made and is gone again, as a save's temporary file, changed nothing.
				if !isDeleted || !pending[path] {
					changes = append(changes, FileChange{Path: path, Deleted: isDeleted})
				}
			}

			clear(pending)
			batch = nil
			if len(changes) > 0 {
				change(changes)
			}
		}
	}
}

// listRoots returns the watched folders that are inside no other watched folder.
func (w *Watcher) listRoots() []string {
	watched := w.notifier.WatchList()

	return slices.DeleteFunc(slices.Clone(watched), func(dir string) bool {
		return slices.Contains(watched, filepath.Dir(dir))
	})
}

// Close stops the watcher and waits for any pending callback to return.
func (w *Watcher) Close() {
	_ = w.notifier.Close()
	<-w.done
}

// Move moves source to target after unwatching folders inside source so Windows permits folder
// renames.
func (w *Watcher) Move(source, target string) error {
	w.removeFolders(func(folder string) bool { return files.IsWithin(source, folder) })

	err := move(source, target)
	if err != nil {
		_ = w.addFolders(source)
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
		if place.Root == "" {
			continue
		}

		if folder, ok := current.lookupFolder(place.Origin); ok {
			current.dropFolderFiles(folder.ID)
			changes[position].Plain, changes[position].Root = true, place.RelativePath == ""
			isBack := slices.ContainsFunc(current.Order, func(mod Mod) bool {
				return mod.Broken && files.IsWithin(change.Path, mod.Folder)
			})
			if isBack {
				w.refreshModsLocked()
				current = w.Current()
				changes[position].Plain, changes[position].Descriptor = false, true
			}

			if place.Name == ".gitignore" {
				// The watcher sends no more events until Rescan returns, and would wait for itself.
				go func() { _ = w.state.watcher.addFolders(folder.Folder) }()
			}

			continue
		}

		descriptor := files.Join(place.Root, current.Game.Descriptor)
		if place.RelativePath == "" || files.FoldPath(descriptor) == place.FoldedPath {
			w.refreshModsLocked()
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

	next := current.clone()
	next.setIndex(nextIndex)
	next.putIndexLocked()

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

// listChanged returns the files a change at place covers. For a folder these are the files in it
// and those the index has of it, which may be gone.
func (w *Workspace) listChanged(place Place, deleted bool) ([]game.File, error) {
	isFolder := files.IsFolder(place.Path)
	if !deleted && !isFolder {
		return []game.File{place.File}, nil
	}

	var listed []game.File
	var err error
	if isFolder {
		var listing []game.File
		listing, err = game.Walk(game.Root{Folder: place.Path})
		for _, file := range listing {
			listed = append(listed, w.Locate(file.Path).File)
		}
	}

	for _, position := range w.Index.ListScanned() {
		if file := w.Index.Files[position]; files.IsWithin(place.Path, file.Path) {
			listed = append(listed, file)
		}
	}

	return listed, err
}
