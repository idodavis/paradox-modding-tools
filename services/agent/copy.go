package agent

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/services/workspace"
)

// A textFolder is the path of a folder that keeps texts, each in a file named for its hash, so that
// what is held of a text is its hash alone.
type textFolder string

const textIndex = "index.gob"

// resolveIndex returns the path of the file that says what the texts are of.
func (f textFolder) resolveIndex() string { return filepath.Join(string(f), textIndex) }

// write keeps a text as a review holds it and returns its hash, which is "" for a file that is
// gone.
func (f textFolder) write(text files.Text) (string, error) {
	if isGone(text) {
		return "", nil
	}

	text = toFileText(text)
	hash, content := text.Hash(), text.Encode()
	path := filepath.Join(string(f), hash)
	if stat, err := os.Stat(path); err == nil && stat.Size() == int64(len(content)) {
		return hash, nil
	}

	// A write that is cut off is told by the size above and by the hash in read, so it needs no
	// second file, which would take four times as long for a large mod.
	if err := os.MkdirAll(string(f), 0o755); err != nil {
		return "", err
	}

	return hash, os.WriteFile(path, content, 0o644)
}

// read returns the text with a hash, as a review holds it.
func (f textFolder) read(hash string) (files.Text, error) {
	if hash == "" {
		return files.Text{}, nil
	}

	path := filepath.Join(string(f), hash)
	text, err := files.ReadText(path)
	if err == nil && text.ContentHash != hash {
		err = fmt.Errorf("%s is not the text PMT kept there", path)
	}

	return toReviewText(text), err
}

// deleteOld deletes each text whose hash is not wanted any more.
func (f textFolder) deleteOld(wanted map[string]bool) error {
	children, err := os.ReadDir(string(f))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}

	for _, child := range children {
		if name := child.Name(); name != textIndex && !wanted[name] {
			err = errors.Join(err, os.Remove(filepath.Join(string(f), name)))
		}
	}

	return err
}

// A folderCopy is a copy in PMT's cache of the text files in the folders an agent may change. It is
// what tells the text a file had before an agent changed it, since an agent asks nobody before it
// writes to the disk.
type folderCopy struct {
	texts textFolder

	// mounts are the files with the size and the time they were copied with. The Hash of each is
	// that of its text, and "" for a file that is no text.
	mounts *files.Mounts
}

// openCopy returns the copy that a folder of the cache keeps of the given folders, as it was last
// brought up to date. It is empty where there is none, and knows no file outside those folders.
func openCopy(cacheFolder string, folders []string) *folderCopy {
	c := &folderCopy{texts: textFolder(cacheFolder)}
	var list []files.File
	if err := files.ReadGob(c.texts.resolveIndex(), &list); err != nil {
		list = nil
	}

	// A walk passes over the dot folders, so each is a root of its own. They come first: what is
	// below a folder that was walked is not walked again.
	var roots []files.Root
	for _, folder := range folders {
		for _, dotFolder := range workspace.ListDotFolders(folder) {
			roots = append(roots, files.Root{Folder: dotFolder})
		}
	}
	for _, folder := range folders {
		roots = append(roots, files.Root{Folder: folder})
	}

	c.mounts = files.NewMounts(roots, slices.DeleteFunc(list, func(file files.File) bool {
		isAround := func(root files.Root) bool { return files.IsUnder(root.Folder, file.Path) }

		return !slices.ContainsFunc(roots, isAround)
	}))

	return c
}

func (c *folderCopy) listFiles() []files.File {
	var list []files.File
	for position, file := range c.mounts.Files {
		if c.mounts.IsListed(int32(position)) {
			list = append(list, file)
		}
	}

	return list
}

// listDiskChanges returns each file that the disk has otherwise than the copy.
func (c *folderCopy) listDiskChanges() ([]files.FileChange, error) {
	roots := make([]int, len(c.mounts.Roots))
	for root := range roots {
		roots[root] = root
	}

	return c.mounts.ListDiskChanges(roots)
}

// refresh copies the files at and below the paths that changed.
func (c *folderCopy) refresh(fileChanges []files.FileChange) error {
	if len(fileChanges) == 0 {
		return nil
	}

	refreshed, changed := c.mounts.Refresh(fileChanges)
	readErrors := make([]error, len(changed))
	files.Each(len(changed), func(_, position int) {
		file := &changed[position]
		if _, isOnDisk := refreshed.FindFile(file.Path); !isOnDisk || !file.Format.IsText() {
			return
		}

		text, err := files.ReadText(file.Path)
		if err == nil {
			file.Hash, err = c.texts.write(toReviewText(text))
		}
		if !errors.Is(err, files.ErrBinary) {
			readErrors[position] = err
		}
	})

	for position, file := range changed {
		_, isOnDisk := refreshed.FindFile(file.Path)
		switch {
		case !isOnDisk:
		case readErrors[position] != nil:
			refreshed.Remove(file.FoldedPath) // it is copied the next time, as a new file is
		default:
			refreshed.Add(file)
		}
	}
	c.mounts = refreshed

	list, wanted := c.listFiles(), map[string]bool{}
	for _, file := range list {
		wanted[file.Hash] = true
	}

	return errors.Join(files.WriteGob(c.texts.resolveIndex(), list), c.texts.deleteOld(wanted))
}

// readText returns the text a file had when it was copied, and the zero Text for a file that is new
// since. It returns false for a file the copy does not tell of, which is no text or in none of its
// folders.
func (c *folderCopy) readText(path string) (files.Text, bool) {
	root, ok := c.mounts.FindRoot(path)
	if !ok {
		return files.Text{}, false
	}

	position, isListed := c.mounts.FindFile(path)
	if !isListed {
		file, _ := files.ToFile(root, path)

		return files.Text{}, file.Format.IsText()
	}

	hash := c.mounts.Files[position].Hash
	text, err := c.texts.read(hash)

	return text, hash != "" && err == nil
}

// move has the copies of the files at and below a path be those of the files at a new one, and
// reports whether there were any.
func (c *folderCopy) move(path, newPath string) bool {
	moved := false
	for _, file := range c.listFiles() {
		if !files.IsWithin(path, file.Path) {
			continue
		}

		moved = true
		c.mounts.Remove(file.FoldedPath)
		filePath := movePath(path, newPath, file.Path)
		if root, ok := c.mounts.FindRoot(filePath); ok {
			movedFile, _ := files.ToFile(root, filePath)
			movedFile.Hash, movedFile.Size, movedFile.ChangedAt = file.Hash, file.Size, file.ChangedAt
			c.mounts.Add(movedFile)
		}
	}

	return moved
}

// movePath returns where a file at or below a path is once that has moved to a new one.
func movePath(path, newPath, filePath string) string {
	if relativePath, isBelow := files.ToRelativePath(path, filePath); isBelow {
		return files.Join(newPath, relativePath)
	}

	return newPath
}
