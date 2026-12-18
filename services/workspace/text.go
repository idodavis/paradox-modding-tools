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

	// Edits turn the text of the version before into this one's, each counted in that text. There
	// are none where only the file changed, as by a save.
	Edits []TextEdit `json:"edits"`
}

// A TextSave is one open text to save.
type TextSave struct {
	Path string `json:"path"`

	// DiskHash is that of the TextState the user saw. Where the file has another content by now,
	// it is not written over.
	DiskHash string `json:"diskHash"`

	// Encoding is the encoding to save in, and "" for the one the text has.
	Encoding files.Encoding `json:"encoding"`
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

	return OpenText{TextState: text.toState(), Text: text.document.Text}, nil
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

	after, err := made.Apply(before)
	if err != nil {
		return TextState{}, err
	}

	// What is typed under another program's change is not the file's newest text.
	if !text.toState().IsStale {
		s.addUserEdit(UserEdit{Work: loadorder.WorkEdit, Path: text.path, Before: before, After: after})
	}

	text, textChange := open.changeText(text, after, made.Edits)
	s.open.Store(open.refresh(nil, withText(open.texts, text)))
	s.sendTextChanges([]TextChange{textChange})
	s.app.Event.Emit(EventFilesChanged)

	return textChange.TextState, nil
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

// ReadDiskText returns the text of a file as the disk holds it, to compare an unsaved one with.
func (s *Service) ReadDiskText(path string) (files.Text, error) { return files.ReadText(path) }

// SaveTexts writes open texts to their files. One that cannot be saved stays unsaved and is an
// error, and the others are saved all the same.
func (s *Service) SaveTexts(saves []TextSave) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	open, err := s.VerifyOpen()
	if err != nil {
		return err
	}

	saved := *open
	var fileChanges []files.FileChange
	var textChanges []TextChange
	var saveErrors []error
	for _, save := range saves {
		newest, _ := open.ReadNewestText(save.Path) // saveText returns the error of a file it cannot read
		text, err := open.saveText(save)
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
		textChanges = append(textChanges, TextChange{Path: text.path, TextState: text.toState()})
	}

	s.followDisk(&saved, fileChanges, textChanges)

	return errors.Join(saveErrors...)
}

// ResetText gives an open text the content its file has on disk.
func (s *Service) ResetText(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	open, text, err := s.lookupText(path)
	if err != nil {
		return err
	}

	newest, err := open.ReadNewestText(path)
	if err != nil {
		return err
	}
	disk, err := files.ReadText(path)
	if err != nil {
		return err
	}

	s.addUserEdit(UserEdit{Work: loadorder.WorkEdit, Path: text.path, Before: newest.Text, After: disk.Text})
	text, textChange := open.replaceText(text, disk)
	s.open.Store(open.refresh(nil, withText(open.texts, text)))
	s.sendTextChanges([]TextChange{textChange})
	s.app.Event.Emit(EventFilesChanged)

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

// lookupText returns the open workspace and its open text of a file. The caller holds mu.
func (s *Service) lookupText(path string) (*OpenWorkspace, openText, error) {
	open, err := s.VerifyOpen()
	if err != nil {
		return nil, openText{}, err
	}

	text, err := open.lookupText(path)

	return open, text, err
}

func (s *Service) sendTextChanges(textChanges []TextChange) {
	for _, textChange := range textChanges {
		s.app.Event.Emit(EventTextChanged, textChange)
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

// saveText writes an open text to its file, and returns it as it is then.
func (o *OpenWorkspace) saveText(save TextSave) (openText, error) {
	text, err := o.lookupText(save.Path)
	if err != nil {
		return openText{}, err
	}
	if err := o.verifyWritable(save.Path); err != nil {
		return openText{}, err
	}

	disk, err := readDisk(save.Path)
	if err != nil {
		return openText{}, err
	}
	if disk.ContentHash != save.DiskHash {
		return openText{}, fmt.Errorf("another program changed %s", save.Path)
	}

	saved := *text.document
	saved.Text.Encoding = cmp.Or(save.Encoding, saved.Text.Encoding)
	saved.Text.ContentHash = saved.Text.Hash()
	text.document, text.diskHash = &saved, saved.Text.ContentHash

	return text, files.WriteText(save.Path, saved.Text)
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

	textChange := TextChange{TextState: text.toState(), Path: text.path}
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
	textChange.TextState = text.toState()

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

		textChange := TextChange{Path: text.path}
		if disk.ContentHash != "" && !text.toState().IsUnsaved {
			text, textChange = o.replaceText(text, disk)
		} else {
			text.diskHash = disk.ContentHash
			textChange.TextState = text.toState()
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
