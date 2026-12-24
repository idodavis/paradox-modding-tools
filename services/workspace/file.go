package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/loadorder"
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
	open, err := s.VerifyOpen()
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
	open, err := s.VerifyOpen()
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

// ListRoots returns the roots the game reads in the open workspace, in load order: its own, then
// each mod's whose folder is on disk. The agent folder is none of them.
func (s *Service) ListRoots() ([]files.Root, error) {
	open, err := s.VerifyOpen()
	if err != nil {
		return nil, err
	}

	return open.LoadOrder.Mounts.Roots, nil
}

// FindGameFolder returns the folder of the open workspace's install that holds the game's own
// files, the ones a mod's stand over: the root the explorer lists the game's files from. The
// engine's folders are roots beside it, and each DLC's is a root within it.
func (s *Service) FindGameFolder() (string, error) {
	open, err := s.VerifyOpen()
	if err != nil {
		return "", err
	}

	return filepath.Join(open.Install.Folder, install.GameFolder), nil
}

// VerifyWritable returns an error, for the user to read, where a path may not be changed: it is the
// game's, an external mod's or outside the open workspace.
func (s *Service) VerifyWritable(path string) error {
	open, err := s.VerifyOpen()
	if err != nil {
		return err
	}

	return open.verifyWritable(path)
}

// VerifyCommand returns an error, for the user to read, where the text of a command names a folder
// that may not be changed, in whatever way its shell has a path written. A command can reach such a
// folder without its name, so no error is no proof that it does not.
func (s *Service) VerifyCommand(command string) error {
	open, err := s.VerifyOpen()
	if err != nil {
		return err
	}

	words := toWords(command)
	for _, readOnly := range open.ListReadOnlyFolders() {
		if strings.Contains(words, toWords(readOnly.Folder)) {
			return fmt.Errorf("the command names %s: %s", readOnly.Folder, readOnly.Reason)
		}
	}

	return nil
}

var betweenWords = regexp.MustCompile(`[^\pL\pN]+`)

// toWords returns the words of a text with a space around each. A path has the same ones whether it
// is quoted, escaped or written with either slash.
func toWords(text string) string {
	words := betweenWords.ReplaceAllString(strings.ToLower(text), " ")

	return " " + strings.TrimSpace(words) + " "
}

// DescribeNewFile returns the path to offer for a new file in a folder of a mod, which nothing has.
func (s *Service) DescribeNewFile(folder string) (string, error) {
	open, err := s.VerifyOpen()
	if err != nil {
		return "", err
	}
	if err := open.verifyWritable(folder); err != nil {
		return "", err
	}

	return open.LoadOrder.BuildNewPath(folder), nil
}

// ApplyEdit does what a FileEdit says, and returns the one that undoes it, which can be undone
// the same way to do it again. Where one part cannot be done, those before it are undone and the
// error says why.
func (s *Service) ApplyEdit(edit loadorder.FileEdit) (loadorder.FileEdit, error) {
	return s.applyEdit(edit, func(running *runningEdit) error {
		s.addUserEdits(running)

		return nil
	})
}

// ApplySavedEdit is ApplyEdit for an edit of many files at once, as Replace all: an open text
// with nothing unsaved is saved at once, so that the edit is on disk as it is for the files that
// are not open. One with unsaved text stays unsaved.
func (s *Service) ApplySavedEdit(edit loadorder.FileEdit) (loadorder.FileEdit, error) {
	return s.applyEdit(edit, func(running *runningEdit) error {
		s.addUserEdits(running)

		return s.saveEdited(running)
	})
}

// ApplyAgentEdit is ApplyEdit for an edit that is not the user's own, as one an agent makes by a
// tool of PMT's or one that undoes an agent's. An open text with nothing unsaved is saved at once,
// so that the agent reads it from the disk.
func (s *Service) ApplyAgentEdit(edit loadorder.FileEdit) (loadorder.FileEdit, error) {
	return s.applyEdit(edit, s.saveEdited)
}

// applyEdit runs an edit, finishes what it did as the caller's finish says, and then has the open
// workspace and the tabs follow it. finish runs under mu.
func (s *Service) applyEdit(edit loadorder.FileEdit, finish func(running *runningEdit) error) (loadorder.FileEdit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	running, undo, err := s.runEdit(edit)
	if running == nil {
		return loadorder.FileEdit{}, err
	}

	// An edit that failed is undone, so the tabs have no part of it to follow.
	followed := edit.Parts
	if err != nil {
		followed = nil
	}

	// The undo brings a mod's launcher descriptor back once the mod's record no longer names it.
	for _, editPart := range followed {
		isNamed := func(mod Mod) bool { return files.IsSamePath(mod.LauncherDescriptorPath, editPart.Path) }
		if editPart.Work == loadorder.WorkDelete && slices.ContainsFunc(running.open.Mods, isNamed) {
			s.allowedPaths = append(slices.Clone(s.allowedPaths), editPart.Path)
			running.open.allowedPaths = s.allowedPaths
		}
	}

	finishErr := finish(running)
	s.followDisk(running.open, running.fileChanges, running.textChanges, followed)

	return undo, errors.Join(err, finishErr)
}

// saveEdited saves each open text that a running edit left unsaved and that had nothing unsaved
// before it. The caller holds mu.
func (s *Service) saveEdited(running *runningEdit) error {
	var saveErrs []error
	before := s.open.Load().texts
	for foldedPath, text := range running.open.texts {
		wasUnsaved := before[foldedPath].document == nil || before[foldedPath].toState().IsUnsaved
		if wasUnsaved || !text.toState().IsUnsaved {
			continue
		}

		saved, saveErr := running.open.saveText(text.path, "")
		if saveErr != nil {
			saveErrs = append(saveErrs, saveErr)

			continue
		}

		running.open.texts = withText(running.open.texts, saved)
		running.addFileChange(saved.path)
		running.textChanges = append(running.textChanges, saved.toChange())
	}

	return errors.Join(saveErrs...)
}

// A UserEdit is a change the user made to a file or a folder through PMT, by the work that made it.
type UserEdit struct {
	Work loadorder.EditWork `json:"work"`

	// Path and NewPath are as an EditPart has them.
	Path    string `json:"path"`
	NewPath string `json:"newPath"`

	// Before and After are the file's newest text before and after a WorkEdit.
	Before string `json:"before"`
	After  string `json:"after"`
}

// TakeUserEdits returns the open workspace with each change the user has made through PMT since it
// was last asked, the first one first. What was typed in one file with nothing between is one edit.
// It is for the review of what agents change, where the user's own changes are told apart.
func (s *Service) TakeUserEdits() (*OpenWorkspace, []UserEdit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	taken := s.userEdits
	s.userEdits = nil
	open, err := s.VerifyOpen()

	return open, taken, err
}

// addUserEdits keeps the edits of a running edit for TakeUserEdits. The caller holds mu.
func (s *Service) addUserEdits(running *runningEdit) {
	for _, edit := range running.userEdits {
		s.addUserEdit(edit)
	}
}

// addUserEdit keeps an edit for TakeUserEdits. The caller holds mu.
func (s *Service) addUserEdit(edit UserEdit) {
	if edit.Work == loadorder.WorkEdit && edit.Before == edit.After {
		return
	}

	for position, kept := range slices.Backward(s.userEdits) {
		if edit.Work != loadorder.WorkEdit || kept.Work != loadorder.WorkEdit {
			break // a file that was moved has another path from there on
		}

		if kept.Path == edit.Path {
			if kept.After != edit.Before {
				break
			}
			s.userEdits[position].After = edit.After

			return
		}
	}

	s.userEdits = append(s.userEdits, edit)
}

// runEdit does what a FileEdit says to the files and to a copy of the open workspace, which the
// caller puts in place, and returns the FileEdit that undoes it. Where one part cannot be done,
// those before it are undone, and the error says why. It returns nil for one that was not begun.
// The caller holds mu.
func (s *Service) runEdit(edit loadorder.FileEdit) (*runningEdit, loadorder.FileEdit, error) {
	open, err := s.VerifyOpen()
	if err != nil {
		return nil, loadorder.FileEdit{}, err
	}

	for _, editPart := range edit.Parts {
		if err := s.verifyPart(open, editPart); err != nil {
			return nil, loadorder.FileEdit{}, err
		}
	}

	edited := *open
	running := &runningEdit{open: &edited, makeTrashPath: s.makeTrashPath}
	undo := loadorder.FileEdit{Label: edit.Label}
	for _, editPart := range edit.Parts {
		var undoPart loadorder.EditPart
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
		undo = loadorder.FileEdit{}
	}

	return running, undo, err
}

// verifyPart returns an error where a part changes a path that may not be changed. A move may go
// into PMT's trash and out of it, as that of a delete that is undone and done again does.
func (s *Service) verifyPart(open *OpenWorkspace, editPart loadorder.EditPart) error {
	paths := []string{editPart.Path}
	switch editPart.Work {
	case loadorder.WorkCopy:
		paths = []string{editPart.NewPath}
	case loadorder.WorkMove:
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
	userEdits   []UserEdit
}

// apply does one part and returns the one that undoes it.
func (r *runningEdit) apply(editPart loadorder.EditPart) (loadorder.EditPart, error) {
	path, newPath := editPart.Path, editPart.NewPath
	if editPart.Work != loadorder.WorkEdit {
		r.userEdits = append(r.userEdits, UserEdit{Work: editPart.Work, Path: path, NewPath: newPath})
	}

	switch editPart.Work {
	case loadorder.WorkEdit:
		return r.applyEdits(editPart)

	case loadorder.WorkCreate, loadorder.WorkCreateFolder:
		return loadorder.EditPart{Work: loadorder.WorkDelete, Path: path}, r.create(editPart)

	case loadorder.WorkCopy:
		err := files.Copy(path, newPath)
		r.addFileChange(newPath)

		return loadorder.EditPart{Work: loadorder.WorkDelete, Path: newPath}, err

	case loadorder.WorkMove:
		return loadorder.EditPart{Work: loadorder.WorkMove, Path: newPath, NewPath: path}, r.move(path, newPath)

	case loadorder.WorkDelete:
		newPath = r.makeTrashPath(path)

		return loadorder.EditPart{Work: loadorder.WorkMove, Path: newPath, NewPath: path}, r.move(path, newPath)
	}

	return loadorder.EditPart{}, fmt.Errorf("PMT cannot %q a file", editPart.Work)
}

// applyEdits changes a text, in the open texts where it is one and else on disk.
func (r *runningEdit) applyEdits(editPart loadorder.EditPart) (loadorder.EditPart, error) {
	open, isOpen := r.open.texts[files.FoldPath(editPart.Path)]

	var text files.Text
	if isOpen {
		text = open.document.Text
	} else {
		var err error
		if text, err = files.ReadText(editPart.Path); err != nil {
			return loadorder.EditPart{}, err
		}
	}

	applied, err := editPart.Edits.Apply(text.Text)
	if err != nil {
		return loadorder.EditPart{}, fmt.Errorf("%s: %w", editPart.Path, err)
	}

	undo := loadorder.EditPart{
		Work: loadorder.WorkEdit, Path: editPart.Path, Edits: editPart.Edits.ToUndo(text.Text, applied),
	}
	// What is typed under another program's change is not the file's newest text.
	if !isOpen || !open.toState().IsStale {
		r.userEdits = append(r.userEdits, UserEdit{
			Work: loadorder.WorkEdit, Path: editPart.Path, Before: text.Text, After: applied,
		})
	}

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
func (r *runningEdit) create(editPart loadorder.EditPart) error {
	if _, err := os.Lstat(editPart.Path); err == nil {
		return fmt.Errorf("%s: %w", editPart.Path, fs.ErrExist)
	}

	var err error
	switch {
	case editPart.Work == loadorder.WorkCreateFolder:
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

		textChange := TextChange{Path: text.path, NewPath: files.ToMovedPath(text.path, path, newPath)}

		text.path = textChange.NewPath
		text.version++
		text.document = r.open.walk(text.path, text.document.Text)
		textChange.TextState, textChange.Encoding = text.toState(), text.document.Text.Encoding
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

// AgentRoot returns the agent folder as a root, its files laid out as the game's are. The load
// order's mounts leave it out, since the game reads nothing there.
func (o *OpenWorkspace) AgentRoot() files.Root {
	return files.Root{Folder: o.AgentFolder, Origin: OriginAgentFolder, Stages: o.game.Stages}
}

// findAgentPlace fills in the place of a path in the agent folder, and returns any other as it is.
// The game reads nothing there, so what it would read as script is plain text.
func (o *OpenWorkspace) findAgentPlace(place Place) Place {
	if !files.IsWithin(o.AgentFolder, place.Path) {
		return place
	}

	root := o.AgentRoot()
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

// A ReadOnlyFolder is a folder whose files nothing in PMT changes, with the reason.
type ReadOnlyFolder struct {
	Folder string `json:"folder"`
	Reason string `json:"reason"`
}

// ListReadOnlyFolders returns the folder of the install and that of each external mod.
func (o *OpenWorkspace) ListReadOnlyFolders() []ReadOnlyFolder {
	readOnly := []ReadOnlyFolder{{Folder: o.Install.Folder, Reason: "the game's own files are not changed"}}
	for _, mod := range o.Mods {
		if mod.IsExternal {
			reason := mod.Name + " is an external mod, which PMT does not change"
			readOnly = append(readOnly, ReadOnlyFolder{Folder: mod.Folder, Reason: reason})
		}
	}

	return readOnly
}

// ListOwnFolders returns the agent folder and then that of each mod of the user's own, in load
// order. One that is gone is left out.
func (o *OpenWorkspace) ListOwnFolders() []string {
	folders := []string{o.AgentFolder}
	for _, mod := range o.Mods {
		if !mod.IsExternal {
			folders = append(folders, mod.Folder)
		}
	}

	return slices.DeleteFunc(folders, func(folder string) bool { return !files.IsFolder(folder) })
}

// dotFolders are the names of the folders git, an agent or a Workshop item keeps its files in.
var dotFolders = []string{".agents", ".claude", ".codex", ".github", ".workshop"}

// ListDotFolders returns the folders in a folder that a walk of it passes over and PMT follows all
// the same: those of git, of the agents and of a Workshop item.
func ListDotFolders(folder string) []string {
	var folders []string
	for _, name := range dotFolders {
		if path := filepath.Join(folder, name); files.IsFolder(path) {
			folders = append(folders, path)
		}
	}

	return folders
}

// AllowPath has a path outside the workspace be one that may be changed until PMT closes, as a file
// the user let an agent change. The game's files and those of an external mod stay as they are.
func (s *Service) AllowPath(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.allowedPaths = append(slices.Clone(s.allowedPaths), path)
	if open := s.open.Load(); open != nil {
		allowed := *open
		allowed.allowedPaths = s.allowedPaths
		s.open.Store(&allowed)
	}
}

// verifyWritable returns an error where a path may not be changed. The agent folder comes last,
// since one the user picked may hold an external mod.
func (o *OpenWorkspace) verifyWritable(path string) error {
	for _, readOnly := range o.ListReadOnlyFolders() {
		if files.IsWithin(readOnly.Folder, path) {
			return errors.New(readOnly.Reason)
		}
	}

	// A mod whose folder is gone is asked for too, since undoing its delete brings that back.
	writable := append([]string{o.AgentFolder}, o.allowedPaths...)
	for _, mod := range o.Mods {
		writable = append(writable, mod.Folder, mod.LauncherDescriptorPath)
	}
	if !slices.ContainsFunc(writable, func(folder string) bool { return files.IsWithin(folder, path) }) {
		return fmt.Errorf("%s is outside the workspace", path)
	}

	return nil
}
