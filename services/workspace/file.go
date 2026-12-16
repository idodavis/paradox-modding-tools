package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
)

// OriginAgentFolder is the origin of a file in the agent folder, which the game never reads.
const OriginAgentFolder = "agentFolder"

// A Place is where a file or a folder is in the open workspace. One that is in none of its roots
// has its path alone.
type Place struct {
	files.File

	// RootFolder is the folder of its root.
	RootFolder string `json:"rootFolder"`
	IsFolder   bool   `json:"isFolder"`

	// Database is the key of the database it is an own file of, and "" for none.
	Database string `json:"database"`

	// ReadOnlyReason is why it may not be changed, and "" where it may.
	ReadOnlyReason string `json:"readOnlyReason"`

	// Hiding is why the game does not read it, and nil where it does. A file of the agent folder
	// has one only where the game would read it from a mod, so that it is in the wrong place.
	Hiding *files.Hiding `json:"hiding"`

	// Copies are the other files at its relative path, in load order. Only FindPlace gives them.
	Copies []files.File `json:"copies"`
}

// FindPlace returns the place of a file or a folder.
func (s *Service) FindPlace(path string) (Place, error) {
	open, err := s.verifyOpen()
	if err != nil {
		return Place{}, err
	}

	place := open.findPlace(path)
	place.IsFolder = files.IsFolder(path)
	if place.IsFolder || place.Origin == "" || place.Origin == OriginAgentFolder {
		return place, nil
	}

	if loaded, hidden, ok := open.LoadOrder.Mounts.FindLoaded(place.RelativePath); ok {
		place.Copies = slices.DeleteFunc(append(hidden, loaded), func(other files.File) bool {
			return other.FoldedPath == place.FoldedPath
		})
	}

	return place, nil
}

// FolderOptions say what ListFolder leaves out.
type FolderOptions struct {
	NoDotFolders  bool `json:"noDotFolders"`
	NoBinaryFiles bool `json:"noBinaryFiles"`
}

// ListFolder returns the places of what a folder holds, its folders first. It never lists .git.
func (s *Service) ListFolder(folder string, options FolderOptions) ([]Place, error) {
	open, err := s.verifyOpen()
	if err != nil {
		return nil, err
	}

	children, err := os.ReadDir(folder)
	if err != nil {
		return nil, err
	}

	var folders, others []Place
	for _, child := range children {
		place := open.findPlace(filepath.Join(folder, child.Name()))
		place.IsFolder = child.IsDir()
		if !place.IsFolder {
			if !options.NoBinaryFiles || place.Format.IsText() {
				others = append(others, place)
			}

			continue
		}

		if child.Name() != ".git" && (!options.NoDotFolders || !files.IsHiddenFolder(child.Name())) {
			folders = append(folders, place)
		}
	}

	return append(folders, others...), nil
}

// VerifyWritable returns an error, for the user to read, where a path may not be changed: it is the
// game's, an external mod's or outside the open workspace.
func (s *Service) VerifyWritable(path string) error {
	open, err := s.verifyOpen()
	if err != nil {
		return err
	}

	return open.verifyWritable(path)
}

// DescribeNewFile returns the path to offer for a new file in a folder of a mod, which nothing has.
func (s *Service) DescribeNewFile(folder string) (string, error) {
	open, err := s.verifyOpen()
	if err != nil {
		return "", err
	}
	if err := open.verifyWritable(folder); err != nil {
		return "", err
	}

	return open.LoadOrder.BuildNewPath(folder), nil
}

// A FileEdit is one act of the user on any number of files.
type FileEdit struct {
	// Label is what the act is called where it can be undone.
	Label string     `json:"label"`
	Parts []EditPart `json:"parts"`
}

// An EditPart is what a FileEdit does to one file or folder.
type EditPart struct {
	Work EditWork `json:"work"`
	Path string   `json:"path"`

	// NewPath is the path WorkMove moves to and WorkCopy copies to.
	NewPath string `json:"newPath"`

	// Edits are the edits of WorkEdit, worked out for the text as it is now.
	Edits jomini.Edits `json:"edits"`

	// Text is the text of WorkCreate, and nil for the one a new file at its path opens with.
	Text *files.Text `json:"text"`
}

// An EditWork is what an EditPart does. None of them writes over a file.
type EditWork string

const (
	// WorkEdit changes a text: an open one, which stays unsaved, and any other on disk.
	WorkEdit EditWork = "edit"

	// WorkCreate makes a file with the folders it goes in.
	WorkCreate EditWork = "create"

	// WorkCreateFolder makes a folder with the folders it goes in.
	WorkCreateFolder EditWork = "createFolder"

	// WorkMove moves or renames a file or a folder.
	WorkMove EditWork = "move"

	// WorkCopy copies a file or a folder, of the game or of an external mod too.
	WorkCopy EditWork = "copy"

	// WorkDelete moves a file or a folder to PMT's trash.
	WorkDelete EditWork = "delete"
)

// ApplyEdit does what a FileEdit says, and returns the one that undoes it, which can be undone
// the same way to do it again. Where one part cannot be done, those before it are undone and the
// error says why.
func (s *Service) ApplyEdit(edit FileEdit) (FileEdit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	open, err := s.verifyOpen()
	if err != nil {
		return FileEdit{}, err
	}

	for _, editPart := range edit.Parts {
		if err := s.verifyPart(open, editPart); err != nil {
			return FileEdit{}, err
		}
	}

	edited := *open
	running := &runningEdit{open: &edited, makeTrashPath: s.makeTrashPath}
	undo := FileEdit{Label: edit.Label}
	for _, editPart := range edit.Parts {
		var undoPart EditPart
		undoPart, err = running.apply(editPart)
		if err != nil {
			break
		}

		undo.Parts = slices.Insert(undo.Parts, 0, undoPart)
	}

	if err != nil {
		for _, undoPart := range undo.Parts {
			_, undoErr := running.apply(undoPart)
			err = errors.Join(err, undoErr)
		}
		undo = FileEdit{}
	}

	s.followDisk(&edited, running.fileChanges, running.textChanges)

	return undo, err
}

// verifyPart returns an error where a part changes a path that may not be changed. A move may go
// into PMT's trash and out of it, as that of a delete that is undone and done again does.
func (s *Service) verifyPart(open *OpenWorkspace, editPart EditPart) error {
	paths := []string{editPart.Path}
	switch editPart.Work {
	case WorkCopy:
		paths = []string{editPart.NewPath}
	case WorkMove:
		paths = slices.DeleteFunc([]string{editPart.Path, editPart.NewPath}, func(path string) bool {
			return files.IsUnder(s.folders.Trash, path)
		})
	}

	for _, path := range paths {
		if err := open.verifyWritable(path); err != nil {
			return err
		}
	}

	return nil
}

// A runningEdit is a FileEdit that is being applied, with what its parts have changed so far.
type runningEdit struct {
	open          *OpenWorkspace // a copy, whose texts the parts change
	makeTrashPath func(path string) string

	textChanges []TextChange
	fileChanges []files.FileChange
}

// apply does one part and returns the one that undoes it.
func (r *runningEdit) apply(editPart EditPart) (EditPart, error) {
	path, newPath := editPart.Path, editPart.NewPath
	switch editPart.Work {
	case WorkEdit:
		return r.applyEdits(editPart)

	case WorkCreate, WorkCreateFolder:
		return EditPart{Work: WorkDelete, Path: path}, r.create(editPart)

	case WorkCopy:
		err := files.Copy(path, newPath)
		r.addFileChange(newPath)

		return EditPart{Work: WorkDelete, Path: newPath}, err

	case WorkMove:
		return EditPart{Work: WorkMove, Path: newPath, NewPath: path}, r.move(path, newPath)

	case WorkDelete:
		newPath = r.makeTrashPath(path)

		return EditPart{Work: WorkMove, Path: newPath, NewPath: path}, r.move(path, newPath)
	}

	return EditPart{}, fmt.Errorf("PMT cannot %q a file", editPart.Work)
}

// applyEdits changes a text, in the open texts where it is one and else on disk.
func (r *runningEdit) applyEdits(editPart EditPart) (EditPart, error) {
	open, isOpen := r.open.texts[files.FoldPath(editPart.Path)]

	var text files.Text
	if isOpen {
		text = open.document.Text
	} else {
		var err error
		if text, err = files.ReadText(editPart.Path); err != nil {
			return EditPart{}, err
		}
	}

	applied, err := editPart.Edits.Apply(text.Text)
	if err != nil {
		return EditPart{}, fmt.Errorf("%s: %w", editPart.Path, err)
	}

	undo := EditPart{Work: WorkEdit, Path: editPart.Path, Edits: editPart.Edits.ToUndo(text.Text, applied)}
	if isOpen {
		changed, textChange := r.open.changeText(open, applied, editPart.Edits.Edits)
		r.open.texts = withText(r.open.texts, changed)
		r.textChanges = append(r.textChanges, textChange)

		return undo, nil
	}

	text.Text = applied
	err = files.WriteText(editPart.Path, text)
	r.addFileChange(editPart.Path)

	return undo, err
}

// create makes a file or a folder.
func (r *runningEdit) create(editPart EditPart) error {
	if _, err := os.Lstat(editPart.Path); err == nil {
		return fmt.Errorf("%s: %w", editPart.Path, fs.ErrExist)
	}

	var err error
	switch {
	case editPart.Work == WorkCreateFolder:
		err = os.MkdirAll(editPart.Path, 0o755)
	case editPart.Text != nil:
		err = files.WriteText(editPart.Path, *editPart.Text)
	default:
		err = files.WriteText(editPart.Path, r.open.LoadOrder.BuildNewText(editPart.Path))
	}
	r.addFileChange(editPart.Path)

	return err
}

// move moves a file or a folder on disk, and the open texts at and below it with it. Those of one
// that is deleted stay where they were.
func (r *runningEdit) move(path, newPath string) error {
	if err := r.open.watch.Move(path, newPath); err != nil {
		return err
	}

	r.addFileChange(path)
	r.addFileChange(newPath)
	if r.open.verifyWritable(newPath) == nil {
		r.moveTexts(path, newPath)
	}

	return nil
}

// moveTexts gives the open texts at and below a path that moved their new paths. They are walked
// again, since what a file may hold follows from where it is.
func (r *runningEdit) moveTexts(path, newPath string) {
	texts := maps.Clone(r.open.texts)
	for foldedPath, text := range r.open.texts {
		if !files.IsWithin(path, text.path) {
			continue
		}

		textChange := TextChange{Path: text.path, NewPath: newPath}
		if relativePath, ok := files.ToRelativePath(path, text.path); ok {
			textChange.NewPath = files.Join(newPath, relativePath)
		}

		text.path = textChange.NewPath
		text.version++
		text.document = r.open.walk(text.path, text.document.Text)
		textChange.TextState = text.toState()
		r.textChanges = append(r.textChanges, textChange)

		delete(texts, foldedPath)
		texts[files.FoldPath(text.path)] = text
	}
	r.open.texts = texts
}

func (r *runningEdit) addFileChange(path string) {
	r.fileChanges = append(r.fileChanges, files.FileChange{
		Path: path, Deleted: !files.IsFile(path) && !files.IsFolder(path),
	})
}

// findPlace returns the place of a path without its Copies and IsFolder, which take more than its
// path to tell.
func (o *OpenWorkspace) findPlace(path string) Place {
	place := Place{File: files.File{Path: path, FoldedPath: files.FoldPath(path)}}
	if err := o.verifyWritable(path); err != nil {
		place.ReadOnlyReason = err.Error()
	}

	root, ok := o.LoadOrder.Mounts.FindRoot(path)
	if !ok {
		return o.findAgentPlace(place)
	}

	place.RootFolder, place.Origin = root.Folder, root.Origin
	if file, ok := files.ToFile(root, path); ok {
		place.File = file
	}
	if database, ok := o.vanilla.Schema.FindOwnDatabase(place.PathBelowStage()); ok {
		place.Database = database.Key
	}
	if position, ok := o.LoadOrder.Mounts.FindFile(path); ok {
		if hiding, isHidden := o.LoadOrder.Mounts.FindHiding(position); isHidden {
			place.Hiding = &hiding
		}
	}

	return place
}

// findAgentPlace fills in the place of a path in the agent folder, and returns any other as it is.
// The game reads nothing there, so what it would read as script is plain text.
func (o *OpenWorkspace) findAgentPlace(place Place) Place {
	if !files.IsWithin(o.AgentFolder, place.Path) {
		return place
	}

	root := files.Root{Folder: o.AgentFolder, Origin: OriginAgentFolder, Stages: o.game.Stages}
	place.RootFolder, place.Origin = root.Folder, root.Origin
	file, ok := files.ToFile(root, place.Path)
	if !ok {
		return place
	}

	place.File = file
	_, hasDatabase := o.vanilla.Schema.FindOwnDatabase(file.PathBelowStage())
	if hasDatabase || file.Format == files.FormatLocalization || file.Format == files.FormatGUI {
		place.Hiding = &files.Hiding{HidingRule: files.HidingUnmounted}
	}
	if file.Format.IsText() && file.Format != files.FormatMarkdown {
		place.Format = files.FormatText
	}

	return place
}

// verifyWritable returns an error where a path may not be changed. The agent folder comes last,
// since one the user picked may hold an external mod.
func (o *OpenWorkspace) verifyWritable(path string) error {
	if files.IsWithin(o.Install.Folder, path) {
		return errors.New("the game's own files are not changed")
	}

	// A mod whose folder is gone is asked for too, since undoing its delete brings that back.
	position := slices.IndexFunc(o.Mods, func(mod Mod) bool { return files.IsWithin(mod.Folder, path) })
	switch {
	case position >= 0 && o.Mods[position].IsExternal:
		return fmt.Errorf("%s is an external mod, which PMT does not change", o.Mods[position].Name)
	case position < 0 && !files.IsWithin(o.AgentFolder, path):
		return fmt.Errorf("%s is outside the workspace", path)
	}

	return nil
}
