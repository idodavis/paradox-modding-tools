package workspace

import (
	"cmp"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/lang"
	"paradox-modding-tools/internal/texture"
	"paradox-modding-tools/services/app"
)

// Place describes where one file sits in the workspace, its owning root and database, and whether
// it is read-only, drawable or hidden.
type Place struct {
	files.File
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
	Hiding files.Hiding `json:"hiding"`
	Hider  string       `json:"hider"`
}

// FileText pairs a file's Place with its decoded text and any unsaved editor buffer text.
type FileText struct {
	Place  Place      `json:"place"`
	Text   files.Text `json:"text"`
	Draft  string     `json:"draft"`
	Binary bool       `json:"binary"`
}

const (
	plainLanguage      = "plaintext"
	scriptLanguage     = "paradox-script"
	javascriptLanguage = "javascript"
	typescriptLanguage = "typescript"
)

var editorLanguages = map[files.Format]string{
	files.FormatScript:       scriptLanguage,
	files.FormatAsset:        scriptLanguage,
	files.FormatFont:         scriptLanguage,
	files.FormatGFX:          scriptLanguage,
	files.FormatGUI:          "paradox-gui",
	files.FormatLocalization: "paradox-localization",
	files.FormatReadme:       "paradox-readme",
	files.FormatMarkdown:     "markdown",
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

// Locate resolves path to its Place inside w.
func (w *Workspace) Locate(path string) Place {
	extLanguage := extensionLanguages[strings.ToLower(filepath.Ext(path))]
	place := Place{
		File:     files.File{Path: path, FoldedPath: files.FoldPath(path)},
		Name:     filepath.Base(path),
		Position: -1,
		Language: cmp.Or(extLanguage, plainLanguage),
	}
	root, ok := w.Index.FindRoot(path)
	if !ok {
		return w.locateAgentFile(place)
	}

	place.File, _ = files.NewFile(root, path)
	place.Language = cmp.Or(editorLanguages[place.Format], place.Language)
	if place.Format == files.FormatDescriptor {
		place.Language = descriptorLanguages[filepath.Ext(path)]
	}

	if folder, _, ok := strings.CutLast(place.RelativePath, "/"); ok {
		place.Folder = folder
	}

	place.Root = root.Folder
	place.ReadOnly = root.Origin == files.OriginVanilla ||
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
	place.Format = files.Classify(rel)
	_, hasDatabase := w.Schema.FindDatabase(place.File)
	if hasDatabase || place.Format == files.FormatLocalization || place.Format == files.FormatGUI {
		place.Hiding = files.HidingUnmounted
	}

	if place.Format.IsText() && place.Format != files.FormatMarkdown {
		place.Format = files.FormatText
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

	loaded, copies, ok := ws.Index.FindLoaded(ws.Locate(path).RelativePath)
	if ok {
		copies = append(slices.Clip(copies), loaded)
	}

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

	hideBinaries, _ := s.Config.LookupSetting(ws.ID, "code.hideBinaries")
	hideDots, _ := s.Config.LookupSetting(ws.ID, "code.hideDotFolders")
	folders, others := []Place{}, []Place{}
	for _, child := range children {
		place := ws.Locate(filepath.Join(dir, child.Name()))
		place.IsDir = child.IsDir()
		switch {
		case place.IsDir && isListed(child.Name(), hideDots == "true"):
			folders = append(folders, place)

		case !place.IsDir && (hideBinaries != "true" || place.Format.IsText()):
			others = append(others, place)
		}
	}

	return append(folders, others...), nil
}

func isListed(name string, hideDots bool) bool {
	return name != ".git" && (!hideDots || !files.IsHiddenDir(name))
}

// Read returns path's decoded text, its Place and any unsaved buffer text, marking binary files.
func (s *Service) Read(path string) (FileText, error) {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return FileText{}, err
	}

	place := ws.Locate(path)
	text, err := files.ReadText(path)
	if errors.Is(err, files.ErrBinary) {
		return FileText{Place: place, Binary: true}, nil
	}

	if err == nil && text.Text == "" && text.Encoding == files.EncodingUTF8 {
		text.Encoding = place.Format.DefaultEncoding()
	}

	unsaved, open := ws.LookupBuffer(path)
	if !open || unsaved == text.Text {
		unsaved = ""
	}

	return FileText{Place: place, Text: text, Draft: unsaved}, err
}

// ReadHeader returns an image file's decoded header when path lies inside the open workspace.
func (s *Service) ReadHeader(path string) (texture.Header, error) {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return texture.Header{}, err
	}

	if ws.Locate(path).Root == "" {
		return texture.Header{}, fmt.Errorf("%s is outside the workspace", path)
	}

	return texture.ReadHeader(path)
}

// FindWritable verifies that every path lies in a writable mod, the agent folder, an agent's home
// instruction file or an active review, returning the open Workspace.
//
//wails:ignore
func (s *Service) FindWritable(paths ...string) (*Workspace, error) {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return nil, err
	}

	for _, path := range paths {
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
	for _, loads := range app.AgentFiles {
		if files.FoldPath(loads.ResolveHome()) == place.FoldedPath {
			return true
		}
	}

	return false
}

// ListReadOnlyFolders returns the install folder and every external mod folder in the open
// workspace.
//
//wails:ignore
func (s *Service) ListReadOnlyFolders() []files.Root {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return nil
	}

	roots := []files.Root{{Folder: ws.InstallPath, Origin: files.OriginVanilla}}
	for _, mod := range ws.Order {
		if mod.External && !mod.Broken {
			roots = append(roots, files.Root{Folder: mod.Folder, Origin: mod.ID})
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
	case place.Origin == files.OriginVanilla:
		return errors.New("the game's own files are not changed")

	case place.ReadOnly:
		return fmt.Errorf("%s is an external mod, which PMT does not change", w.DescribeMod(place.Origin))
	}

	return nil
}

// Write writes text to path in its encoding.
func (s *Service) Write(path string, text files.Text) error {
	return s.WriteBytes(path, text.Encode())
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

// CreateCopy copies path to the matching relative path inside modID and returns the new path.
func (s *Service) CreateCopy(path, modID string) (string, error) {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return "", err
	}

	mod, ok := s.LookupMod(modID)
	if !ok || mod.Broken {
		return "", fmt.Errorf("the mod %s is not in the workspace or has no folder", modID)
	}

	place := ws.Locate(path)
	if place.Root == "" {
		return "", fmt.Errorf("%s is outside the workspace", path)
	}

	target := files.Join(mod.Folder, place.RelativePath)
	if files.IsFile(target) {
		return "", fmt.Errorf("%s has %s already", ws.DescribeMod(modID), place.RelativePath)
	}

	content, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}

	return target, s.WriteBytes(target, content)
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
		mod, ok := s.LookupMod(origin)
		if !ok || mod.Broken || mod.External {
			return Place{}, fmt.Errorf("the mod %s is not one of your own with a folder", origin)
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
	for _, mod := range ws.Order {
		if files.FoldPath(mod.Folder) == files.FoldPath(path) {
			return trashed, s.RemoveMod(ws.ID, mod.ID)
		}
	}

	return trashed, nil
}

func (s *Service) trashPath(path string) string {
	stamp := strconv.FormatInt(time.Now().UnixNano(), 10)

	return filepath.Join(s.Config.Folders.Trash, stamp, filepath.Base(path))
}

// Restore moves a trashed file or folder back to path.
func (s *Service) Restore(trashed, path string) error {
	if !files.IsUnder(s.Config.Folders.Trash, trashed) {
		return fmt.Errorf("%s is not in the trash", trashed)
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

func move(source, target string) error {
	if _, err := os.Lstat(target); err == nil {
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

	if files.IsFolder(source) {
		err = os.CopyFS(target, os.DirFS(source))
	} else {
		var content []byte
		if content, err = os.ReadFile(source); err == nil {
			err = os.WriteFile(target, content, 0o644)
		}
	}

	if err != nil {
		return err
	}

	return os.RemoveAll(source)
}

// ServeHTTP serves recorded install, mod and Workshop files at /files, decoding DDS/TGA textures
// and sprite-sheet frames to PNG.
func (s *Service) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	records := s.Config.Config()
	path := filepath.Clean(query.Get("path"))

	var dirs []string
	for _, install := range records.Installs {
		dirs = append(dirs, install.Path)
	}

	for _, record := range records.Workspaces {
		for _, mod := range record.Mods {
			dirs = append(dirs, mod.Folder)
		}
	}

	isServed := slices.ContainsFunc(dirs, func(dir string) bool {
		_, ok := files.ToRelativePath(dir, path)

		return ok
	}) || slices.ContainsFunc(records.Installs, func(install app.Install) bool {
		row := game.LookupGame(install.Game)

		return row != nil && game.IsWorkshopFolder(row.ListWorkshopRoots(), path)
	})
	if !isServed {
		http.Error(writer, "the path is outside every recorded install and mod", http.StatusForbidden)

		return
	}

	isCut := query.Has("framesize") || query.Has("framegrid") || query.Has("level")
	if ext := strings.ToLower(filepath.Ext(path)); ext != ".dds" && ext != ".tga" && !isCut {
		http.ServeFile(writer, request, path)

		return
	}

	servePicture(writer, request, path)
}

func servePicture(writer http.ResponseWriter, request *http.Request, path string) {
	info, err := os.Stat(path)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusNotFound)

		return
	}

	writer.Header().Set("Cache-Control", "no-cache")
	writer.Header().Set("Last-Modified", info.ModTime().UTC().Format(http.TimeFormat))
	since, err := http.ParseTime(request.Header.Get("If-Modified-Since"))
	if err == nil && !info.ModTime().Truncate(time.Second).After(since) {
		writer.WriteHeader(http.StatusNotModified)

		return
	}

	content, err := os.ReadFile(path)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusNotFound)

		return
	}

	query := request.URL.Query()
	picture, err := decodePicture(content, query)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusUnprocessableEntity)

		return
	}

	writer.Header().Set("Content-Type", "image/png")
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	_ = encoder.Encode(writer, cutFrame(picture, query))
}

func decodePicture(content []byte, query url.Values) (image.Image, error) {
	if size, _ := strconv.Atoi(query.Get("size")); size > 0 {
		return texture.DecodeFitting(content, size)
	}

	mipLevel, _ := strconv.Atoi(query.Get("level"))

	return texture.Decode(content, mipLevel)
}

func cutFrame(picture image.Image, query url.Values) image.Image {
	bounds := picture.Bounds()
	var width, height, columns, rows float64
	if _, err := fmt.Sscan(query.Get("framesize"), &width, &height); err == nil {
		density, err := strconv.ParseFloat(query.Get("density"), 64)
		if err != nil || density <= 0 {
			density = 1
		}

		width, height = width*density, height*density
	} else if _, err := fmt.Sscan(query.Get("framegrid"), &columns, &rows); err == nil && columns >= 1 && rows >= 1 {
		width, height = float64(bounds.Dx())/columns, float64(bounds.Dy())/rows
	}

	size := image.Pt(int(width), int(height))
	sheet, ok := picture.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok || size.X < 1 || size.Y < 1 || size.X > bounds.Dx() || size.Y > bounds.Dy() {
		return picture
	}

	frame, _ := strconv.Atoi(query.Get("frame"))
	rowFrames := bounds.Dx() / size.X
	position := min(max(frame, 1), rowFrames*(bounds.Dy()/size.Y)) - 1
	corner := bounds.Min.Add(image.Pt(position%rowFrames*size.X, position/rowFrames*size.Y))

	return sheet.SubImage(image.Rectangle{Min: corner, Max: corner.Add(size)})
}
