package workspace

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/texture"
	"paradox-modding-tools/services/app"
)

// Place describes where one file sits in the workspace, its owning root and database, and whether
// it is read-only, drawable or hidden.
type Place struct {
	game.File
	Name string `json:"name"`

	// Folder is "" for a file directly at its root.
	Folder   string `json:"folder"`
	Root     string `json:"root"`
	Database string `json:"database"`
	ReadOnly bool   `json:"readOnly"`

	// Position is where the index lists the file, or -1 if unlisted.
	Position int32 `json:"-"`
	IsDir    bool  `json:"isDir"`

	// Missing is true when path is absent on disk (populated by Service.Locate).
	Missing bool `json:"missing"`

	// Drawable is true for Coat of Arms files drawn by the Visual view.
	Drawable bool `json:"drawable"`

	// Readme is the doc file path of the file's database, or "" if none.
	Readme string `json:"readme"`

	// Language is Monaco's editor language id.
	Language string `json:"language"`

	// Hiding is why the game skips reading the file, or "" when loaded. Hider is the hiding mod's
	// id, or "".
	Hiding game.Hiding `json:"hiding"`
	Hider  string      `json:"hider"`
}

// FileText is a file's Place, its decoded text on the disk and its unsaved text in the editor.
type FileText struct {
	Place Place      `json:"place"`
	Text  files.Text `json:"text"`

	// Hash is the files.HashText of Text.
	Hash string `json:"hash"`

	// Unsaved is nil where the editor has no text that the disk lacks.
	Unsaved *UnsavedText `json:"unsaved"`
	Binary  bool         `json:"binary"`
}

// UnsavedText is the text of an open file that is not on the disk.
type UnsavedText struct {
	Text string `json:"text"`

	// Hash is the files.HashText of the disk's text that Text was typed on.
	Hash string `json:"hash"`

	// DiskChanged is true where the disk has another text since.
	DiskChanged bool `json:"diskChanged"`
}

// FileEdit is the edits of one file, which hold for one text of it alone.
type FileEdit struct {
	Path string `json:"path"`

	// Hash is the files.HashText of that text, or "" for a file that the edits make.
	Hash  string `json:"hash"`
	Edits []Edit `json:"edits"`
}

// AppliedEdits is what ApplyEdits did.
type AppliedEdits struct {
	// Undo has, for each edited file, the edits that take its edits back.
	Undo []FileEdit `json:"undo"`

	// Left has a sentence for each file left as it was, which says why.
	Left []string `json:"left"`
}

const (
	plainLanguage      = "plaintext"
	scriptLanguage     = "paradox-script"
	javascriptLanguage = "javascript"
	typescriptLanguage = "typescript"
)

var editorLanguages = map[game.Format]string{
	game.FormatScript:       scriptLanguage,
	game.FormatAsset:        scriptLanguage,
	game.FormatFont:         scriptLanguage,
	game.FormatGFX:          scriptLanguage,
	game.FormatGUI:          "paradox-gui",
	game.FormatLocalization: "paradox-localization",
	game.FormatReadme:       "paradox-readme",
	game.FormatMarkdown:     "markdown",
}

var descriptorLanguages = map[string]string{
	".mod":  "paradox-descriptor",
	".json": "json",
}

var extensionLanguages = map[string]string{
	".js":  javascriptLanguage,
	".mjs": javascriptLanguage,
	".cjs": javascriptLanguage,
	".ts":  typescriptLanguage,
	".mts": typescriptLanguage,
	".cts": typescriptLanguage,
	".py":  "python",
}

// MakePlace returns the Place of a text that is in no file.
func MakePlace(format game.Format) Place {
	return Place{File: game.File{Format: format}, Position: -1, Language: editorLanguages[format]}
}

// Locate resolves path to its Place inside w.
func (w *Workspace) Locate(path string) Place {
	extLanguage := extensionLanguages[strings.ToLower(filepath.Ext(path))]
	place := Place{
		File:     game.File{Path: path, FoldedPath: files.FoldPath(path)},
		Name:     filepath.Base(path),
		Position: -1,
		Language: cmp.Or(extLanguage, plainLanguage),
	}
	root, ok := w.Index.FindRoot(path)
	if !ok {
		return w.locateAgentFile(place)
	}

	place.File, _ = game.NewFile(root, path)
	place.Language = cmp.Or(editorLanguages[place.Format], place.Language)
	if place.Format == game.FormatDescriptor {
		place.Language = descriptorLanguages[filepath.Ext(path)]
	}

	if folder, _, ok := strings.CutLast(place.RelativePath, "/"); ok {
		place.Folder = folder
	}

	place.Root = root.Folder
	place.ReadOnly = root.Origin == game.OriginVanilla ||
		slices.ContainsFunc(w.Order, func(mod Mod) bool {
			return mod.ID == root.Origin && mod.External
		})
	if database, ok := w.Schema.FindDatabase(place.File); ok {
		place.Database = database.Name
		if database.Readme != "" {
			place.Readme = files.Join(w.InstallPath, database.Readme)
		}
	}

	place.Drawable = place.Database == lang.CoatDatabase
	if position, ok := w.Index.FindFile(path); ok {
		hiding, hider := w.Index.FindHiding(position)
		place.Position, place.Hiding, place.Hider = position, hiding, hider.Origin
	}

	return place
}

func (w *Workspace) locateAgentFile(place Place) Place {
	if w.AgentFolder == "" {
		return place
	}

	rel, ok := files.ToRelativePath(w.AgentFolder, place.Path)
	if !ok && files.FoldPath(w.AgentFolder) != place.FoldedPath {
		return place
	}

	place.RelativePath, place.Origin, place.Root = rel, OriginAgentFolder, w.AgentFolder
	place.Format = game.Classify(rel)
	_, hasDatabase := w.Schema.FindDatabase(place.File)
	if hasDatabase || place.Format == game.FormatLocalization || place.Format == game.FormatGUI {
		place.Hiding = game.HidingUnmounted
	}

	if place.Format.IsText() && place.Format != game.FormatMarkdown {
		place.Format = game.FormatText
	}

	place.Language = cmp.Or(editorLanguages[place.Format], place.Language)
	if parent, _, ok := strings.CutLast(rel, "/"); ok {
		place.Folder = parent
	}

	return place
}

// Locate returns the Place of a file or folder on disk, or an empty Place when no workspace is
// open.
func (s *Service) Locate(path string) Place {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return Place{}
	}

	place := ws.Locate(path)
	stat, err := os.Stat(path)
	place.IsDir = err == nil && stat.IsDir()
	place.Missing = errors.Is(err, os.ErrNotExist)

	return place
}

// ListCopies returns every copy of a file across roots in load order, vanilla first.
func (s *Service) ListCopies(path string) []Place {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return nil
	}

	copies := ws.Index.ListCopies(ws.Locate(path).RelativePath)
	places := make([]Place, len(copies))
	for position, file := range copies {
		places[position] = ws.Locate(file.Path)
	}

	return places
}

// ListRoots returns the explorer roots of the open workspace: the agent folder when present on
// disk, the mods in load order, then the game's own script root.
func (s *Service) ListRoots() []Place {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return nil
	}

	var dirs []string
	if files.IsFolder(ws.AgentFolder) {
		dirs = append(dirs, ws.AgentFolder)
	}

	for _, root := range ws.Index.Roots[len(ws.Install.Roots):] {
		dirs = append(dirs, root.Folder)
	}

	for _, root := range ws.Install.Roots {
		if filepath.Base(root.Folder) == game.ScriptRoot {
			dirs = append(dirs, root.Folder)

			break
		}
	}

	places := make([]Place, len(dirs))
	for position, dir := range dirs {
		places[position] = ws.Locate(dir)
		places[position].IsDir = true
	}

	return places
}

// ListFolder returns the visible children of dir, folders first.
func (s *Service) ListFolder(dir string) ([]Place, error) {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return nil, err
	}

	children, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	binaries, _ := s.Config.LookupSetting(ws.ID, "code.hideBinaries")
	hideBinaries := binaries == "true"
	hideDots, _ := s.Config.LookupSetting(ws.ID, "code.hideDotFolders")
	var binaryFolders map[string]bool
	if hideBinaries {
		binaryFolders = ws.listBinaryFolders(dir)
	}

	folders, others := []Place{}, []Place{}
	for _, child := range children {
		place := ws.Locate(filepath.Join(dir, child.Name()))
		place.IsDir = child.IsDir()
		switch {
		case place.IsDir && binaryFolders[strings.ToLower(child.Name())]:

		case place.IsDir && isListed(child.Name(), hideDots == "true"):
			folders = append(folders, place)

		case !place.IsDir && (!hideBinaries || place.Format.IsText()):
			others = append(others, place)
		}
	}

	return append(folders, others...), nil
}

// listBinaryFolders returns, by lower-case name, whether each folder of dir that has files in the
// index has no text among them.
func (w *Workspace) listBinaryFolders(dir string) map[string]bool {
	binary, prefix := make(map[string]bool), files.FoldPath(dir)+"/"
	for position, file := range w.Index.Files {
		rest, isUnder := strings.CutPrefix(file.FoldedPath, prefix)
		name, _, isInFolder := strings.Cut(rest, "/")
		if !isUnder || !isInFolder || !w.Index.IsListed(int32(position)) {
			continue
		}

		isBinary, isKnown := binary[name]
		binary[name] = !file.Format.IsText() && (isBinary || !isKnown)
	}

	return binary
}

func isListed(name string, hideDots bool) bool {
	return name != ".git" && (!hideDots || !game.IsHiddenDir(name))
}

// Read returns path's decoded text, its Place and any unsaved text, marking binary files. A file
// deleted while it is open is no error: all its text is unsaved.
func (s *Service) Read(path string) (FileText, error) {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return FileText{}, err
	}

	return ws.readFile(path)
}

// readFile is what Read returns. It alone says whether a file has unsaved text and whether the disk
// has changed under it.
func (w *Workspace) readFile(path string) (FileText, error) {
	file := FileText{Place: w.Locate(path)}
	typed, open := w.findBuffer(path)

	text, err := files.ReadText(path)
	file.Place.Missing = errors.Is(err, fs.ErrNotExist)
	switch {
	case errors.Is(err, files.ErrBinary):
		file.Binary = true

		return file, nil

	case err != nil && (!open || !file.Place.Missing):
		return file, err
	}

	if text.Text == "" && text.Encoding != files.EncodingUTF8BOM {
		text.Encoding = file.Place.Format.DefaultEncoding()
	}

	file.Text, file.Hash = text, files.HashText(text.Text)
	if !open {
		return file, nil
	}

	source := typed.document.Tree.Src
	typedHash := files.HashText(source)
	if file.Place.Missing || (typedHash != typed.hash && typedHash != file.Hash) {
		file.Unsaved = &UnsavedText{
			Text:        source,
			Hash:        typed.hash,
			DiskChanged: !file.Place.Missing && file.Hash != typed.hash,
		}
	}

	return file, nil
}

// ListUnsaved returns the files of the open workspace that have unsaved text, by path.
func (s *Service) ListUnsaved() []Place {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return nil
	}

	ws.state.mu.RLock()
	buffers := slices.Collect(maps.Values(ws.state.buffers))
	ws.state.mu.RUnlock()

	var unsaved []Place
	for _, typed := range buffers {
		// A file that cannot be read now may have text to lose.
		if file, err := ws.readFile(typed.document.File.Path); err != nil || file.Unsaved != nil {
			unsaved = append(unsaved, file.Place)
		}
	}

	slices.SortFunc(unsaved, func(a, b Place) int { return cmp.Compare(a.Path, b.Path) })

	return unsaved
}

// ReadHeader returns an image file's decoded header when path lies inside the open workspace.
func (s *Service) ReadHeader(path string) (texture.Header, error) {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return texture.Header{}, err
	}

	if ws.Locate(path).Root == "" && !files.IsUnder(ws.CollectionFolder, path) {
		return texture.Header{}, fmt.Errorf("%s is outside the workspace", path)
	}

	return texture.ReadHeader(path)
}

// FindWritable verifies that every path lies in a writable mod, the agent folder, the workspace's
// collection, an agent's home instruction file or an active review, returning the open Workspace.
//
//wails:ignore
func (s *Service) FindWritable(paths ...string) (*Workspace, error) {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return nil, err
	}

	for _, path := range paths {
		if files.IsUnder(ws.CollectionFolder, path) {
			continue
		}

		place := ws.Locate(path)
		if _, err := ws.findReview(path); place.Root == "" && err != nil && !isAgentHome(place) {
			return nil, fmt.Errorf("%s is outside the workspace", path)
		}

		if err := ws.verifyWritable(place); err != nil {
			return nil, err
		}
	}

	return ws, nil
}

func isAgentHome(place Place) bool {
	for _, agent := range app.Agents {
		if agent.Loads.Home != "" && files.FoldPath(agent.Loads.ResolveHome()) == place.FoldedPath {
			return true
		}
	}

	return false
}

// ListReadOnlyFolders returns the install folder and every external mod folder in the open
// workspace.
//
//wails:ignore
func (s *Service) ListReadOnlyFolders() []game.Root {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return nil
	}

	roots := []game.Root{{Folder: ws.InstallPath, Origin: game.OriginVanilla}}
	for _, mod := range ws.Order {
		if mod.External && !mod.Broken {
			roots = append(roots, game.Root{Folder: mod.Folder, Origin: mod.ID})
		}
	}

	return roots
}

// FindReadOnlyOrigin returns the origin of any read-only folder mentioned inside text, or "".
func (s *Service) FindReadOnlyOrigin(text string) string {
	text = strings.ToLower(strings.ReplaceAll(text, `\`, "/"))
	for strings.Contains(text, "//") {
		text = strings.ReplaceAll(text, "//", "/")
	}

	for _, root := range s.ListReadOnlyFolders() {
		if strings.Contains(text, files.FoldPath(root.Folder)) {
			return root.Origin
		}
	}

	return ""
}

func (w *Workspace) verifyWritable(place Place) error {
	switch {
	case place.Origin == game.OriginVanilla:
		return errors.New("the game's own files are not changed")

	case place.ReadOnly:
		return fmt.Errorf("%s is an external mod, so it is read-only", w.DescribeMod(place.Origin))
	}

	return nil
}

// Write writes text to path in its encoding, and returns the files.HashText of it.
func (s *Service) Write(path string, text files.Text) (string, error) {
	ws, err := s.FindWritable(path)
	if err != nil {
		return "", err
	}

	if err := files.WriteText(path, text); err != nil {
		return "", err
	}

	hash := files.HashText(text.Text)
	ws.saveBuffer(path, text.Text, hash)

	return hash, nil
}

// MakeFileEdit returns the given edits of source, which is path's text as LoadSource gives it.
func MakeFileEdit(path, source string, edits []Edit) FileEdit {
	edit := FileEdit{Path: path, Edits: edits}
	if source != "" || files.IsFile(path) {
		edit.Hash = files.HashText(source)
	}

	return edit
}

// MakeAddition returns the edit that adds text to the end of source, as MakeFileEdit does.
func MakeAddition(path, source, text string) FileEdit {
	end := jomini.Span{Start: len(source), End: len(source)}
	edits := []jomini.Edit{{Span: end, Text: text}}

	return MakeFileEdit(path, source, ToEdits(source, jomini.NewLines(source), edits))
}

// ApplyEdits edits files on the disk and scans them, and makes those that are missing. It leaves a
// file that may not be changed, has unsaved text or has another text than its edits are for.
func (s *Service) ApplyEdits(edits []FileEdit) (AppliedEdits, error) {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return AppliedEdits{}, err
	}

	var applied AppliedEdits
	var changes []FileChange
	for _, edit := range edits {
		undo, err := s.editFile(edit)
		if err != nil {
			applied.Left = append(applied.Left, err.Error())

			continue
		}

		changes = append(changes, FileChange{Path: edit.Path})
		applied.Undo = append(applied.Undo, undo)
	}

	// A file that cannot be scanned waits for the folder watcher's next scan.
	_ = ws.Rescan(changes)

	return applied, nil
}

// EditFiles is ApplyEdits for a caller that offers no undo. It returns the paths of the edited
// files, and an error that names those it left.
//
//wails:ignore
func (s *Service) EditFiles(edits []FileEdit) ([]string, error) {
	applied, err := s.ApplyEdits(edits)
	paths := make([]string, len(applied.Undo))
	for position, edit := range applied.Undo {
		paths[position] = edit.Path
	}

	if len(applied.Left) > 0 {
		err = errors.New(strings.Join(applied.Left, "\n"))
	}

	return paths, err
}

// editFile applies edits to a file on the disk, and returns the edits that take them back.
func (s *Service) editFile(edit FileEdit) (FileEdit, error) {
	file, err := s.Read(edit.Path)
	name := cmp.Or(file.Place.RelativePath, edit.Path)
	switch {
	case file.Unsaved != nil:
		return FileEdit{}, fmt.Errorf("%s has unsaved text", name)

	case file.Place.Missing:
		file.Hash, file.Text.Encoding = "", file.Place.Format.DefaultEncoding()

	case err != nil:
		return FileEdit{}, err

	case edit.Hash == "":
		return FileEdit{}, fmt.Errorf("%s exists already", name)
	}

	if file.Hash != edit.Hash {
		return FileEdit{}, fmt.Errorf("%s has changed since", name)
	}

	source := file.Text.Text
	lines, ending := jomini.NewLines(source), jomini.LineEnding(source)
	changes := make([]jomini.Edit, len(edit.Edits))
	for position, change := range edit.Edits {
		text := strings.ReplaceAll(change.Text, "\r\n", "\n")
		changes[position] = jomini.Edit{
			Span: jomini.ToSpan(source, lines, change.Range),
			Text: strings.ReplaceAll(text, "\n", ending),
		}
	}

	if file.Text.Text, err = jomini.Apply(source, changes); err != nil {
		return FileEdit{}, fmt.Errorf("%s: %w", name, err)
	}

	hash, err := s.Write(edit.Path, file.Text)
	if err != nil {
		return FileEdit{}, fmt.Errorf("%s: %w", name, err)
	}

	edited := file.Text.Text
	undo := ToEdits(edited, jomini.NewLines(edited), jomini.Reverse(source, changes))

	return FileEdit{Path: edit.Path, Hash: hash, Edits: undo}, nil
}

// WriteBytes writes raw bytes atomically to a writable workspace path.
//
//wails:ignore
func (s *Service) WriteBytes(path string, content []byte) error {
	if _, err := s.FindWritable(path); err != nil {
		return err
	}

	return files.WriteAtomic(path, content)
}

// CreateCopy copies path, with its unsaved text, to the matching relative path inside modID and
// returns the new path.
func (s *Service) CreateCopy(path, modID string) (string, error) {
	target, err := s.ResolveCopy(path, modID)
	if err != nil {
		return "", err
	}

	if err := s.createParentFolder(target); err != nil {
		return "", err
	}

	return target, copyAll(path, target, s.listTyped(path))
}

// ResolveCopy returns the path that a copy of path has in modID. It fails where modID has the file
// already.
func (s *Service) ResolveCopy(path, modID string) (string, error) {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return "", err
	}

	mod, err := s.LookupModFolder(modID)
	if err != nil {
		return "", err
	}

	place := ws.Locate(path)
	if place.Root == "" {
		return "", fmt.Errorf("%s is outside the workspace", path)
	}

	target := files.Join(mod.Folder, place.RelativePath)
	if files.IsFile(target) {
		return "", fmt.Errorf("%s has %s already", ws.DescribeMod(modID), place.RelativePath)
	}

	return target, nil
}

// CopyTo copies files and folders, with their unsaved text, into folder and returns the copies'
// paths. A copy whose name folder has already gets a number, as traits_2.txt. Where one fails, none
// is kept.
func (s *Service) CopyTo(paths []string, folder string) ([]string, error) {
	if _, err := s.FindWritable(folder); err != nil {
		return nil, err
	}

	var copies []string
	for _, path := range paths {
		base, ending := filepath.Base(path), ""
		if files.IsFile(path) {
			ending = filepath.Ext(path)
		}

		err := fmt.Errorf("%s cannot be copied into itself", base)
		if !files.IsWithin(path, folder) {
			target := files.Join(folder, files.FindFreeName(folder, base, ending))
			copies = append(copies, target)
			err = copyAll(path, target, s.listTyped(path))
		}

		if err != nil {
			for _, target := range copies {
				err = errors.Join(err, os.RemoveAll(target))
			}

			return nil, err
		}
	}

	return copies, nil
}

// ReadState returns the hash of every file at and under path, by its path below it, which is "."
// for path itself. Files that the explorer hides are among them, and unsaved text counts as a
// file's.
func (s *Service) ReadState(path string) (map[string]string, error) {
	state := make(map[string]string)
	err := filepath.WalkDir(path, func(child string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}

		content, err := os.ReadFile(child)
		if err != nil {
			return err
		}

		rel, err := filepath.Rel(path, child)
		state[filepath.ToSlash(rel)] = files.HashContent(content)

		return err
	})
	for rel, text := range s.listTyped(path) {
		state[rel] = files.HashContent(text.Encode())
	}

	return state, err
}

// listTyped returns the unsaved texts of the files on the disk at and under path, by their path
// below it, which is "." for path itself.
func (s *Service) listTyped(path string) map[string]files.Text {
	typed := make(map[string]files.Text)
	for _, place := range s.ListUnsaved() {
		rel, isUnder := files.ToRelativePath(path, place.Path)
		if files.FoldPath(place.Path) == files.FoldPath(path) {
			rel, isUnder = ".", true
		}

		file, err := s.Read(place.Path)
		if isUnder && err == nil && file.Unsaved != nil && !file.Place.Missing {
			typed[rel] = files.Text{Text: file.Unsaved.Text, Encoding: file.Text.Encoding}
		}
	}

	return typed
}

// ListFiles returns the paths of all files under a folder but those in hidden ones.
func (s *Service) ListFiles(folder string) ([]string, error) {
	walked, err := game.Walk(game.Root{Folder: folder})
	paths := make([]string, len(walked))
	for position, file := range walked {
		paths[position] = file.Path
	}

	return paths, err
}

// CheckName returns an error that says why what is at path cannot have a name, as one that Windows
// refuses or that its folder has already.
func (s *Service) CheckName(path, name string) error {
	if err := files.CheckName(name); err != nil {
		return err
	}

	if isTaken(path, filepath.Join(filepath.Dir(path), name)) {
		return fmt.Errorf("%s is here already", name)
	}

	return nil
}

// CreateFile creates an empty file and its parent folders, failing if path already exists.
func (s *Service) CreateFile(path string) error {
	if err := s.createParentFolder(path); err != nil {
		return err
	}

	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}

	return file.Close()
}

// CreateAgentFile ensures an instruction or skill file exists under origin (OriginAgentFolder or a
// writable mod id) and returns its Place.
func (s *Service) CreateAgentFile(origin, rel, text string) (Place, error) {
	folder, err := s.CreateAgentFolder()
	if err != nil {
		return Place{}, err
	}

	if origin != OriginAgentFolder {
		mod, err := s.LookupModFolder(origin)
		if err != nil {
			return Place{}, err
		}

		if mod.External {
			return Place{}, fmt.Errorf("the mod %s is an external mod, so it is read-only", origin)
		}

		folder = mod.Folder
	}

	if !filepath.IsLocal(filepath.FromSlash(rel)) {
		return Place{}, fmt.Errorf("%s is not a path under %s", rel, folder)
	}

	path := files.Join(folder, rel)
	if !files.IsFile(path) {
		if err := s.createParentFolder(path); err != nil {
			return Place{}, err
		}

		if err := files.WriteAtomic(path, []byte(text)); err != nil {
			return Place{}, err
		}
	}

	ws, err := s.OpenWorkspace()
	if err != nil {
		return Place{}, err
	}

	return ws.Locate(path), nil
}

// CreateFolder creates a folder and its parent folders, failing if path already exists.
func (s *Service) CreateFolder(path string) error {
	if err := s.createParentFolder(path); err != nil {
		return err
	}

	return os.Mkdir(path, 0o755)
}

func (s *Service) createParentFolder(path string) error {
	if _, err := s.FindWritable(path); err != nil {
		return err
	}

	return os.MkdirAll(filepath.Dir(path), 0o755)
}

// Rename moves a file or folder to target, failing if target already exists.
func (s *Service) Rename(source, target string) error {
	ws, err := s.FindWritable(source, target)
	if err != nil {
		return err
	}

	return ws.state.watcher.Move(source, target)
}

// deletedMod is a mod whose folder Delete moved to the trash, as its workspace had it.
type deletedMod struct {
	workspaceID string
	record      app.Mod
	position    int // in the load order
}

// Delete moves a file or folder to PMT's trash and returns the trash path, removing a deleted mod
// folder from the workspace record as well.
func (s *Service) Delete(path string) (string, error) {
	ws, err := s.FindWritable(path)
	if err != nil {
		return "", err
	}

	trashed := s.trashPath(path)
	if err := ws.state.watcher.Move(path, trashed); err != nil {
		return "", err
	}

	ws.reportAgentFolder(path)
	for position, mod := range s.ListMods() {
		if files.FoldPath(mod.Folder) == files.FoldPath(path) {
			s.deleted.Store(trashed, deletedMod{workspaceID: ws.ID, record: mod.Mod, position: position})

			return trashed, s.RemoveMod(ws.ID, mod.ID)
		}
	}

	return trashed, nil
}

func (s *Service) trashPath(path string) string {
	stamp := strconv.FormatInt(time.Now().UnixNano(), 10)

	return filepath.Join(s.Config.Folders.Trash, stamp, filepath.Base(path))
}

// Restore moves a trashed file or folder back to path. A mod whose folder it is goes back to its
// place in the load order.
func (s *Service) Restore(trashed, path string) error {
	if !files.IsUnder(s.Config.Folders.Trash, trashed) {
		return fmt.Errorf("%s is not in the trash", trashed)
	}

	kept, _ := s.deleted.Load(trashed)
	if mod, ok := kept.(deletedMod); ok && files.FoldPath(mod.record.Folder) == files.FoldPath(path) {
		return s.restoreMod(trashed, mod)
	}

	ws, err := s.FindWritable(path)
	if err != nil {
		return err
	}

	if err := ws.state.watcher.Move(trashed, path); err != nil {
		return err
	}

	ws.reportAgentFolder(path)

	return nil
}

func (s *Service) restoreMod(trashed string, mod deletedMod) error {
	if err := move(trashed, mod.record.Folder); err != nil {
		return err
	}

	s.deleted.Delete(trashed)

	return s.UpdateRecord(mod.workspaceID, func(workspace *app.Workspace) error {
		record := mod.record
		isTaken := slices.ContainsFunc(workspace.Mods, func(other app.Mod) bool {
			return other.Color == record.Color
		})
		if isTaken {
			record.Color = resolveSlot(workspace.Mods)
		}

		position := min(mod.position, len(workspace.Mods))
		workspace.Mods = slices.Insert(workspace.Mods, position, record)

		return nil
	})
}

func move(source, target string) error {
	if isTaken(source, target) {
		return fmt.Errorf("%s exists already", target)
	}

	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}

	err := os.Rename(source, target)
	crossesDrives := errors.Is(err, syscall.EXDEV) ||
		filepath.VolumeName(source) != filepath.VolumeName(target)
	if err == nil || !crossesDrives {
		return err
	}

	if err := copyAll(source, target, nil); err != nil {
		return err
	}

	return os.RemoveAll(source)
}

// isTaken reports whether something other than source, whose letter case may change, is at target.
func isTaken(source, target string) bool {
	there, err := os.Lstat(target)
	if err != nil {
		return false
	}

	own, err := os.Lstat(source)

	return err != nil || !os.SameFile(own, there)
}

// copyAll copies a file or folder to target, where nothing is, with the given texts in place of
// those on the disk. The texts go by their path below source. Nothing stays of a copy that fails.
func copyAll(source, target string, typed map[string]files.Text) error {
	var err error
	if files.IsFolder(source) {
		err = os.CopyFS(target, os.DirFS(source))
	} else {
		var content []byte
		if content, err = os.ReadFile(source); err == nil {
			err = os.WriteFile(target, content, 0o644)
		}
	}

	for rel, text := range typed {
		if err == nil {
			err = files.WriteText(files.Join(target, rel), text)
		}
	}

	if err != nil {
		return errors.Join(err, os.RemoveAll(target))
	}

	return nil
}
