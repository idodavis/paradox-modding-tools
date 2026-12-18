package agent

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/services/workspace"
)

// readOnlyFiles are the files of the game and of the external mods while turns run, to put back one
// that an agent changes. An agent's own rules and the answers it gets keep it from most of that,
// and not from all.
type readOnlyFiles struct {
	folders []workspace.ReadOnlyFolder
	mounts  *files.Mounts
	begunAt time.Time

	held map[string]heldFile // by folded path
	size int                 // of every held content
}

// A heldFile is a file as it was before an agent could change it.
type heldFile struct {
	path      string
	isMissing bool // whether there was none
	content   []byte
	changedAt time.Time
}

func newReadOnlyFiles(open *workspace.OpenWorkspace) *readOnlyFiles {
	return &readOnlyFiles{
		folders: open.ListReadOnlyFolders(), mounts: open.LoadOrder.Mounts, begunAt: time.Now(),
		held: map[string]heldFile{},
	}
}

func (r *readOnlyFiles) has(path string) bool {
	return slices.ContainsFunc(r.folders, func(readOnly workspace.ReadOnlyFolder) bool {
		return files.IsWithin(readOnly.Folder, path)
	})
}

// hold keeps the content of a file that an agent names. One that was changed since the turn began,
// or that would make what is held too large, is not held.
func (r *readOnlyFiles) hold(path string) error {
	const limit = 32 << 20

	foldedPath := files.FoldPath(path)
	if _, isHeld := r.held[foldedPath]; isHeld {
		return nil
	}

	stat, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		if _, wasThere := r.mounts.FindFile(path); !wasThere {
			r.held[foldedPath] = heldFile{path: path, isMissing: true}
		}

		return nil
	}
	if err != nil {
		return err
	}
	if stat.IsDir() || !stat.ModTime().Before(r.begunAt) || stat.Size() > int64(limit-r.size) {
		return nil
	}

	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	r.held[foldedPath] = heldFile{path: path, content: content, changedAt: stat.ModTime()}
	r.size += len(content)

	return nil
}

// restore puts back each held file that is not as it was, and returns their paths.
func (r *readOnlyFiles) restore() ([]string, error) {
	var restored []string
	var restoreErrors []error
	for _, foldedPath := range slices.Sorted(maps.Keys(r.held)) {
		held := r.held[foldedPath]
		stat, err := os.Stat(held.path)
		isThere := err == nil

		switch {
		case held.isMissing && (!isThere || stat.IsDir()):
			continue
		case held.isMissing:
			err = os.Remove(held.path)
		case isThere && stat.Size() == int64(len(held.content)) && stat.ModTime().Equal(held.changedAt):
			continue
		default:
			err = errors.Join(
				files.WriteContent(held.path, held.content), os.Chtimes(held.path, time.Time{}, held.changedAt))
		}

		if err != nil {
			restoreErrors = append(restoreErrors, err)

			continue
		}
		restored = append(restored, held.path)
	}

	return restored, errors.Join(restoreErrors...)
}

// listChanged returns the path of each file that was changed, made or deleted since the turn began.
func (r *readOnlyFiles) listChanged() ([]string, error) {
	var roots []int
	for position, root := range r.mounts.Roots {
		if r.has(root.Folder) {
			roots = append(roots, position)
		}
	}

	fileChanges, err := r.mounts.ListDiskChanges(roots)
	if err != nil {
		return nil, err
	}

	var paths []string
	for _, fileChange := range fileChanges {
		changedPath := fileChange.Path
		if fileChange.Deleted {
			changedPath = filepath.Dir(changedPath)
		}

		// What the mounts do not know yet may be older, as a mod that Steam has just renewed.
		if stat, err := os.Stat(changedPath); err != nil || !stat.ModTime().Before(r.begunAt) {
			paths = append(paths, fileChange.Path)
		}
	}

	return paths, nil
}
