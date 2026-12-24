package workspace

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loadorder"
)

// An OpenText is what an editor is given of a file it opens.
type OpenText struct {
	TextState

	Text files.Text `json:"text"`

	// Format is what the file is, which the editor picks its language by.
	Format files.Format `json:"format"`
}

// A TextState is how an open text stands to its file.
type TextState struct {
	// Version goes up by one with each change of the text.
	Version int `json:"version"`

	// IsUnsaved is whether the text is another than the one last read or saved.
	IsUnsaved bool `json:"isUnsaved"`

	// DiskHash is the hash of the file's content on disk, and "" where the file is gone. IsStale is
	// whether that is another than the one last read or saved, as after a change by another
	// program under unsaved text.
	DiskHash string `json:"diskHash"`
	IsStale  bool   `json:"isStale"`
}

// A TextEdit is one change to a text, as an editor counts it.
type TextEdit struct {
	Range jomini.Range `json:"range"`
	Text  string       `json:"text"`
}

// A TextChange is what EventTextChanged carries.
type TextChange struct {
	TextState

	Path string `json:"path"`

	// NewPath is the path the file was moved to, and "" where it was not.
	NewPath string `json:"newPath"`

	// Encoding is the encoding the text is saved in, which a save may change.
	Encoding files.Encoding `json:"encoding"`

	// Edits turn the text of the version before into this one's, each counted in that text. There
	// are none where only the file changed, as by a save.
	Edits []TextEdit `json:"edits"`
}

// An openText is the text of a file that a tab shows or that is unsaved.
type openText struct {
	path     string
	document *document.Document // the text as it is now, walked
	version  int
	tabs     int
	diskHash string // as TextState has it
}

func (t openText) toState() TextState {
	text := t.document.Text

	return TextState{
		Version: t.version, IsUnsaved: text.Hash() != text.ContentHash,
		DiskHash: t.diskHash, IsStale: t.diskHash != text.ContentHash,
	}
}

// toChange returns the change that tells how the text stands now, with no edits.
func (t openText) toChange() TextChange {
	return TextChange{TextState: t.toState(), Path: t.path, Encoding: t.document.Text.Encoding}
}

// OpenText opens a file's text for a tab, which closes it with CloseText. An unsaved text is given
// as it was left. A file that is no text, or is too large to be one, is an error.
func (s *Service) OpenText(path string) (OpenText, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	open, err := s.VerifyOpen()
	if err != nil {
		return OpenText{}, err
	}

	text, ok := open.texts[files.FoldPath(path)]
	if !ok {
		disk, err := files.ReadText(path)
		if err != nil {
			return OpenText{}, err
		}

		text = openText{path: path, document: open.walk(path, disk), diskHash: disk.ContentHash}
	}

	text.tabs++
	s.open.Store(open.refresh(nil, withText(open.texts, text)))

	return OpenText{TextState: text.toState(), Text: text.document.Text, Format: open.findPlace(path).Format}, nil
}

// EditText changes an open text as it was typed, and returns its state after. The edits are
// counted in the text of the version given, which must be the text's own: an editor whose text is
// older opens it again. A file that may not be changed is an error.
func (s *Service) EditText(path string, version int, edits []TextEdit) (TextState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	open, text, err := s.lookupText(path)
	if err != nil {
		return TextState{}, err
	}
	if err := open.verifyWritable(path); err != nil {
		return TextState{}, err
	}
	if version != text.version {
		return TextState{}, fmt.Errorf("%s has changed since version %d", path, version)
	}

	before := text.document.Text.Text
	lines := jomini.NewLines(before)
	made := jomini.Edits{Hash: jomini.HashText(before)}
	for _, edit := range edits {
		made.Edits = append(made.Edits, jomini.Edit{Span: jomini.ToSpan(before, lines, edit.Range), Text: edit.Text})
	}

	// An editor gives the edits of several carets from the last to the first.
	slices.SortStableFunc(made.Edits, func(edit, other jomini.Edit) int {
		return cmp.Compare(edit.Span.Start, other.Span.Start)
	})

	edited := *open
	running := &runningEdit{open: &edited}
	if _, err := running.applyEdits(loadorder.EditPart{Work: loadorder.WorkEdit, Path: text.path, Edits: made}); err != nil {
		return TextState{}, err
	}

	for _, userEdit := range running.userEdits {
		s.addUserEdit(userEdit)
	}
	s.followTexts(open, edited.texts, running.textChanges)

	return running.textChanges[0].TextState, nil
}

// ListUnsavedTexts returns the paths of the texts that closing the workspace would lose.
func (s *Service) ListUnsavedTexts() []string {
	open := s.open.Load()
	if open == nil {
		return nil
	}

	var paths []string
	for _, text := range open.texts {
		if text.toState().IsUnsaved {
			paths = append(paths, text.path)
		}
	}
	slices.Sort(paths)

	return paths
}

// ListLostTexts returns the paths of the unsaved texts that closing the tabs at the positions given
// of an editor group would leave in no tab, which the user saves or lets go before they close.
func (s *Service) ListLostTexts(appWindowName string, groupID int, positions []int) ([]string, error) {
	closing, err := s.layout.ListClosingFiles(appWindowName, groupID, positions)
	if err != nil {
		return nil, err
	}

	unsaved := s.ListUnsavedTexts()
	isSaved := func(path string) bool {
		return !slices.ContainsFunc(unsaved, func(other string) bool { return files.IsSamePath(path, other) })
	}

	return slices.DeleteFunc(closing, isSaved), nil
}

// ReadDiskText returns the text of a file as the disk holds it, to compare another text of it
// with. A file that is gone from the disk is an empty text.
func (s *Service) ReadDiskText(path string) (files.Text, error) {
	text, err := files.ReadText(path)
	if errors.Is(err, fs.ErrNotExist) {
		return files.NewText(path, ""), nil
	}

	return text, err
}

// SaveTexts writes open texts to their files by their paths, whether or not a tab shows them, in
// the encoding given or each in its own for "". One that cannot be saved stays unsaved and is an
// error, and the others are saved all the same. It returns the paths of those whose file another
// program changed, which stay unsaved too: the user is asked, and overwritten names the ones that
// may be written over all the same.
func (s *Service) SaveTexts(paths []string, encoding files.Encoding, overwritten []string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	open, err := s.VerifyOpen()
	if err != nil {
		return nil, err
	}

	saved := *open
	var changedPaths []string
	var fileChanges []files.FileChange
	var textChanges []TextChange
	var saveErrors []error
	for _, path := range paths {
		newest, _ := open.ReadNewestText(path) // saveText returns the error of a file it cannot read
		kept, err := open.lookupText(path)
		isChanged := err == nil && newest.ContentHash != "" && newest.ContentHash != kept.document.Text.ContentHash
		if isChanged && !slices.Contains(overwritten, path) {
			changedPaths = append(changedPaths, path)

			continue
		}

		text, err := open.saveText(path, encoding)
		if err != nil {
			saveErrors = append(saveErrors, err)

			continue
		}

		// A save over another program's change puts the typed text in place of it.
		s.addUserEdit(UserEdit{
			Work: loadorder.WorkEdit, Path: text.path, Before: newest.Text, After: text.document.Text.Text,
		})

		saved.texts = withText(saved.texts, text)
		fileChanges = append(fileChanges, files.FileChange{Path: text.path})
		textChanges = append(textChanges, text.toChange())
	}

	s.followDisk(&saved, fileChanges, textChanges, nil)

	return changedPaths, errors.Join(saveErrors...)
}

// ResetText gives an open text the content its file has on disk. The text of a file that is gone
// goes with it: it is open no longer, and its change tells of a text with nothing unsaved.
func (s *Service) ResetText(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	open, text, err := s.lookupText(path)
	if err != nil {
		return err
	}

	disk, err := readDisk(path)
	if err != nil {
		return err
	}

	texts := maps.Clone(open.texts)
	textChange := text.toChange()
	textChange.TextState = TextState{Version: text.version + 1}
	if disk.ContentHash == "" {
		delete(texts, files.FoldPath(path))
	} else {
		newest, _ := open.ReadNewestText(path) // readDisk read the file a moment ago

		s.addUserEdit(UserEdit{Work: loadorder.WorkEdit, Path: text.path, Before: newest.Text, After: disk.Text})
		text, textChange = open.replaceText(text, disk)
		texts = withText(texts, text)
	}

	s.followTexts(open, texts, []TextChange{textChange})

	return nil
}

// CloseText closes a file's text for one tab. Unsaved text is kept once no tab shows it, until it
// is saved or reset.
func (s *Service) CloseText(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	open, text, err := s.lookupText(path)
	if err != nil {
		return // the workspace closed first
	}

	text.tabs = max(text.tabs-1, 0)
	s.open.Store(open.refresh(nil, withText(open.texts, text)))
}

// ReadNewestText returns the newest text of a file: the typed one where that was typed on what the
// disk holds now, and else the disk's. It returns the zero Text for a file that is gone.
func (o *OpenWorkspace) ReadNewestText(path string) (files.Text, error) {
	disk, err := readDisk(path)
	if open, ok := o.texts[files.FoldPath(path)]; ok && err == nil && open.document.Text.ContentHash == disk.ContentHash {
		return open.document.Text, nil
	}

	return disk, err
}

// HasStaleUnsavedText reports whether a file is open with unsaved text and changed on disk under
// it, so that an edit of its newest text cannot be applied to the open one.
func (o *OpenWorkspace) HasStaleUnsavedText(path string) bool {
	text, ok := o.texts[files.FoldPath(path)]
	if !ok {
		return false
	}
	textState := text.toState()

	return textState.IsStale && textState.IsUnsaved
}

// lookupText returns the open workspace and its open text of a file. The caller holds mu.
func (s *Service) lookupText(path string) (*OpenWorkspace, openText, error) {
	open, err := s.VerifyOpen()
	if err != nil {
		return nil, openText{}, err
	}

	text, err := open.lookupText(path)

	return open, text, err
}

// followTexts puts open texts that changed with nothing changed on disk in place, and tells of
// them. The caller holds mu.
func (s *Service) followTexts(open *OpenWorkspace, texts map[string]openText, textChanges []TextChange) {
	s.open.Store(open.refresh(nil, texts))
	s.sendTextChanges(textChanges, nil)
	s.app.Event.Emit(EventFilesChanged, FilesChange{})
}

// sendTextChanges tells of the changes of open texts, and has the tabs follow them and the parts
// of the edit that made them, whether or not a text of theirs is open. Unsaved text that no tab
// shows gets one. The tabs of what a part moved show it where it is now. Those of what a part
// deleted, and of an open text whose file is gone, close, unless unsaved text is left there. A
// move into PMT's trash is a delete. The caller holds mu.
func (s *Service) sendTextChanges(textChanges []TextChange, editParts []loadorder.EditPart) {
	moved := map[string]string{}
	for _, textChange := range textChanges {
		s.app.Event.Emit(EventTextChanged, textChange)

		switch {
		case textChange.NewPath != "":
		case textChange.IsUnsaved:
			s.showUnsavedText(textChange.Path)
		case textChange.DiskHash == "":
			moved[textChange.Path] = ""
		}
	}

	unsavedPaths := s.ListUnsavedTexts()
	for _, editPart := range editParts {
		isDeleted := editPart.Work == loadorder.WorkDelete || files.IsUnder(s.folders.Trash, editPart.NewPath)
		isLeft := slices.ContainsFunc(unsavedPaths, func(path string) bool { return files.IsWithin(editPart.Path, path) })
		switch {
		case isDeleted && !isLeft:
			moved[editPart.Path] = ""
		case !isDeleted && editPart.Work == loadorder.WorkMove:
			moved[editPart.Path] = editPart.NewPath
		}
	}

	if len(moved) == 0 {
		return
	}

	if err := s.layout.FollowFiles(moved); err != nil {
		s.app.Logger.Error("have the tabs follow the files", "error", err)
	}
}

// showUnsavedText has a tab show a file whose text is unsaved, in the app window that holds Code
// where none does.
func (s *Service) showUnsavedText(path string) {
	if err := s.layout.ShowFile(path); err != nil {
		s.app.Logger.Error("show unsaved text in a tab", "path", path, "error", err)
	}
}

func (o *OpenWorkspace) lookupText(path string) (openText, error) {
	text, ok := o.texts[files.FoldPath(path)]
	if !ok {
		return openText{}, fmt.Errorf("%s is not open", path)
	}

	return text, nil
}

// walk returns the document of a file's text. A file of no root has its text alone.
func (o *OpenWorkspace) walk(path string, text files.Text) *document.Document {
	root, ok := o.LoadOrder.Mounts.FindRoot(path)
	if !ok {
		return &document.Document{Text: text}
	}

	file, _ := files.ToFile(root, path)

	return document.Walk(o.vanilla.Schema, file, text)
}

// saveText writes an open text to its file, in an encoding or in its own for "", and returns it as
// it is then. It is an error where the file has another content than the text's state tells.
func (o *OpenWorkspace) saveText(path string, encoding files.Encoding) (openText, error) {
	text, err := o.lookupText(path)
	if err != nil {
		return openText{}, err
	}
	if err := o.verifyWritable(path); err != nil {
		return openText{}, err
	}

	disk, err := readDisk(path)
	if err != nil {
		return openText{}, err
	}
	if disk.ContentHash != text.diskHash {
		return openText{}, fmt.Errorf("another program changed %s", path)
	}

	saved := *text.document
	saved.Text.Encoding = cmp.Or(encoding, saved.Text.Encoding)
	saved.Text.ContentHash = saved.Text.Hash()
	text.document, text.diskHash = &saved, saved.Text.ContentHash

	return text, files.WriteText(path, saved.Text)
}

// changeText returns an open text with another text in its place, and the change that tells of it,
// given the edits between the two.
func (o *OpenWorkspace) changeText(text openText, after string, edits []jomini.Edit) (openText, TextChange) {
	before := text.document.Text
	changed := before
	changed.Text = after

	// An empty file has no encoding of its own, so what is first written in it takes the one a new
	// file there gets.
	if emptyText := files.DecodeText(nil); before.ContentHash == emptyText.ContentHash {
		changed.Encoding = emptyText.Encoding
		if after != "" {
			changed.Encoding = o.findPlace(text.path).Format.DefaultEncoding()
		}
	}

	text.document = o.walk(text.path, changed)
	text.version++

	textChange := text.toChange()
	lines := jomini.NewLines(before.Text)
	for _, edit := range edits {
		textChange.Edits = append(textChange.Edits, TextEdit{
			Range: jomini.ToRange(before.Text, lines, edit.Span), Text: edit.Text,
		})
	}

	return text, textChange
}

// replaceText returns an open text with what the disk holds in its place, and the change that tells
// of it. Its edits change only the lines that differ, so that an editor keeps its place.
func (o *OpenWorkspace) replaceText(text openText, disk files.Text) (openText, TextChange) {
	edits := loadorder.CompareTexts(text.document.Text.Text, disk.Text)
	text, textChange := o.changeText(text, disk.Text, edits.Edits)
	text.document.Text, text.diskHash = disk, disk.ContentHash
	textChange.TextState, textChange.Encoding = text.toState(), disk.Encoding

	return text, textChange
}

// refreshTexts returns the open texts after changes on disk, and the change of each that has one.
// A text with nothing unsaved takes what the disk holds, and an unsaved one stays as it is.
func (o *OpenWorkspace) refreshTexts(fileChanges []files.FileChange) (map[string]openText, []TextChange) {
	texts := maps.Clone(o.texts)

	var textChanges []TextChange
	for foldedPath, text := range texts {
		isAbove := func(fileChange files.FileChange) bool { return files.IsWithin(fileChange.Path, text.path) }
		if !slices.ContainsFunc(fileChanges, isAbove) {
			continue
		}

		// A file that cannot be read now, as one another program still writes, is read at its
		// next change.
		disk, err := readDisk(text.path)
		if err != nil || disk.ContentHash == text.diskHash {
			continue
		}

		var textChange TextChange
		if disk.ContentHash != "" && !text.toState().IsUnsaved {
			text, textChange = o.replaceText(text, disk)
		} else {
			text.diskHash = disk.ContentHash
			textChange = text.toChange()
		}

		texts[foldedPath] = text
		textChanges = append(textChanges, textChange)
	}

	return texts, textChanges
}

// isOwnSave reports whether a change on disk is one PMT knows of already: the file of an open text,
// with the content it was last saved with or read as.
func (o *OpenWorkspace) isOwnSave(fileChange files.FileChange) bool {
	text, ok := o.texts[files.FoldPath(fileChange.Path)]
	if !ok {
		return false
	}

	disk, err := readDisk(text.path)

	return err == nil && disk.ContentHash == text.diskHash
}

// withText returns the open texts with one in its place, and without it where no tab shows it and
// nothing of it is unsaved.
func withText(texts map[string]openText, text openText) map[string]openText {
	changed := map[string]openText{}
	maps.Copy(changed, texts)
	changed[files.FoldPath(text.path)] = text
	if text.tabs == 0 && !text.toState().IsUnsaved {
		delete(changed, files.FoldPath(text.path))
	}

	return changed
}

// readDisk returns the text of a file, and the zero Text for a file that is gone.
func readDisk(path string) (files.Text, error) {
	text, err := files.ReadText(path)
	if errors.Is(err, fs.ErrNotExist) {
		return files.Text{}, nil
	}

	return text, err
}
