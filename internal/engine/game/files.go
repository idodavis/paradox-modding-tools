package game

import (
	"io/fs"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/charlievieth/fastwalk"

	"paradox-modding-tools/internal/files"
)

// Format is the class of a file.
type Format string

// The formats of a file.
const (
	FormatScript Format = "script"
	FormatGUI    Format = "gui"
	FormatAsset  Format = "asset"
	FormatFont   Format = "font"
	FormatGFX    Format = "gfx"

	// FormatLocalization is a .yml file below a localization folder.
	FormatLocalization Format = "localization"

	FormatImage Format = "image"

	// FormatWebImage is a picture the games do not read.
	FormatWebImage Format = "web-image"

	FormatTable Format = "table"

	// FormatDescriptor is a mod's .mod file or metadata.json.
	FormatDescriptor Format = "descriptor"

	FormatShader Format = "shader"

	// FormatReadme is a game's prose notes: an .info or a readme .txt.
	FormatReadme Format = "readme"

	FormatMarkdown Format = "markdown"

	// FormatText is any other text, and script directly at a root.
	FormatText Format = "text"

	FormatBinary Format = "binary"
)

var formats = map[string]Format{
	".txt": FormatScript, ".gui": FormatGUI, ".asset": FormatAsset, ".font": FormatFont, ".gfx": FormatGFX,
	".dds": FormatImage, ".png": FormatImage, ".tga": FormatImage,
	".jpg": FormatWebImage, ".jpeg": FormatWebImage, ".gif": FormatWebImage, ".webp": FormatWebImage,
	".csv": FormatTable, ".fxh": FormatShader, ".shader": FormatShader, ".hlsl": FormatShader,
	".info": FormatReadme, ".md": FormatMarkdown,
	".dll": FormatBinary, ".exe": FormatBinary, ".so": FormatBinary, ".bin": FormatBinary, ".ogg": FormatBinary,
	".wav": FormatBinary, ".mp3": FormatBinary, ".bk2": FormatBinary, ".mesh": FormatBinary, ".anim": FormatBinary,
	".pdx": FormatBinary, ".ttf": FormatBinary, ".otf": FormatBinary, ".zip": FormatBinary, ".pak": FormatBinary,
}

// Classify returns the format of a file from its path below its root. An
// extension it does not know is text.
func Classify(rel string) Format {
	folder, base := path.Split(strings.ToLower(rel))
	ext, folders := path.Ext(base), strings.Split(folder, "/")

	switch {
	case ext == ".yml" && slices.Contains(folders, "localization"):
		return FormatLocalization
	case ext == ".txt" && strings.HasPrefix(base, "readme"):
		return FormatReadme
	case ext == ".txt" && slices.Contains(folders, "fonts"):
		return FormatText
	case ext == ".mod" && folder == "", base == "metadata.json" && path.Base(folder) == ".metadata":
		return FormatDescriptor
	}

	format, ok := formats[ext]
	if !ok || folder == "" && format.IsScript() {
		return FormatText
	}

	return format
}

// IsScript reports whether files of the format are written in script.
func (f Format) IsScript() bool {
	return slices.Contains([]Format{FormatScript, FormatGUI, FormatAsset, FormatFont, FormatGFX}, f)
}

// DefaultEncoding returns the encoding a new file of the format is written
// in.
func (f Format) DefaultEncoding() files.Encoding {
	if f.IsScript() || f == FormatLocalization {
		return files.EncodingUTF8BOM
	}

	return files.EncodingUTF8
}

// IsText reports whether files of the format hold text.
func (f Format) IsText() bool {
	return !slices.Contains([]Format{FormatImage, FormatWebImage, FormatBinary}, f)
}

// Root is one folder laid out like the game's own: the game's, a DLC's or a
// mod's.
type Root struct {
	Folder string `json:"folder"`

	// Origin is OriginVanilla for the game's own folders, else the mod's id.
	Origin string `json:"origin"`

	// Stages are the stage folders the game mounts, in order, and none for a
	// game without stages.
	Stages []string `json:"stages"`

	// ReplacePaths are the folders the mod's replace_path names.
	ReplacePaths []string `json:"replacePaths"`
}

// OriginVanilla is the origin of the game's own files.
const OriginVanilla = "vanilla"

// File is one file below a root.
type File struct {
	Path string `json:"path"`

	// FoldedPath is the path as paths are compared: lower case, with slashes.
	FoldedPath string `json:"foldedPath"`

	// RelativePath is the path below the file's root, with slashes, and Origin
	// is that root's.
	RelativePath string `json:"relativePath"`
	Origin       string `json:"origin"`

	// Stage is the stage folder RelativePath opens with, or "" for none.
	Stage string `json:"stage"`

	Format Format `json:"format"`

	// Hash is the SHA-256 of the file's content in hex, taken when the index
	// scan read the file. It is "" for a file the scan did not read, and the
	// pages never see it.
	Hash string `json:"-"`
}

// NewFile returns the file at a path below a root. It returns false, and a
// file with no RelativePath, if the path is not below the root.
func NewFile(root Root, filePath string) (File, bool) {
	rel, ok := files.ToRelativePath(root.Folder, filePath)
	stage, _ := SplitStage(rel, root.Stages)
	file := File{
		Path:         filePath,
		FoldedPath:   files.FoldPath(filePath),
		RelativePath: rel,
		Origin:       root.Origin,
		Stage:        stage,
		Format:       Classify(rel),
	}

	return file, ok
}

// SplitStage splits a path below a root into its stage folder and the rest. A
// stage matches in any letter case. A path under none gives "" and the path.
func SplitStage(rel string, stages []string) (stage, rest string) {
	head, tail, ok := strings.Cut(rel, "/")
	if ok && slices.ContainsFunc(stages, func(folder string) bool { return strings.EqualFold(folder, head) }) {
		return head, tail
	}

	return "", rel
}

// StageRelativePath returns the file's path below its stage folder, which is
// the path the game reads it at. It is RelativePath for a file under no stage.
func (f File) StageRelativePath() string {
	if f.Stage == "" {
		return f.RelativePath
	}

	return f.RelativePath[len(f.Stage)+1:]
}

// Walk lists every file under a root, sorted by RelativePath. It skips hidden
// folders and follows links to folders. It returns an error only if the root
// itself cannot be read.
func Walk(root Root) ([]File, error) {
	var mu sync.Mutex
	var list []File

	// walk goes through folder with so many workers, or with fastwalk's own number for 0.
	var walk func(folder string, workers int) error
	visit := func(folder, filePath string, child fs.DirEntry, err error) error {
		file, below := NewFile(root, filePath)

		switch {
		// A folder below the root that cannot be read is passed over, so one
		// locked folder does not fail a whole mod.
		case err != nil && below:
			return nil

		case err != nil:
			return err

		case !below:
			return nil
		}

		dir := child.IsDir()
		if child.Type()&fs.ModeSymlink != 0 {
			target, err := fastwalk.StatDirEntry(filePath, child)
			if err != nil {
				return nil
			}

			dir = target.IsDir()
		}

		switch {
		// fastwalk goes into no folder that OneDrive keeps, and SkipDir would end the one it is in.
		case dir && child.Type()&fs.ModeIrregular != 0:
			if filePath != folder && !IsHiddenDir(child.Name()) {
				_ = walk(filePath, 1) // one that cannot be read is passed over too
			}

		case dir && IsHiddenDir(child.Name()):
			return fastwalk.SkipDir

		case !dir:
			mu.Lock()
			defer mu.Unlock()

			list = append(list, file)
		}

		return nil
	}
	walk = func(folder string, workers int) error {
		config := &fastwalk.Config{Follow: true, NumWorkers: workers}

		return fastwalk.Walk(config, folder, func(path string, child fs.DirEntry, err error) error {
			return visit(folder, path, child, err)
		})
	}

	if err := walk(root.Folder, 0); err != nil {
		return nil, err
	}

	slices.SortFunc(list, func(file, other File) int {
		return strings.Compare(file.RelativePath, other.RelativePath)
	})

	return list, nil
}

// IsHiddenDir reports whether a folder name is a dot folder. .metadata is
// not, as Vic3 and EU5 keep a mod's descriptor there.
func IsHiddenDir(name string) bool {
	return strings.HasPrefix(name, ".") && name != ".metadata"
}

// Row is one row of a table file.
type Row struct {
	// Name is the row's first column.
	Name string

	// Start is the row's offset in the text, and Line its line from 0.
	Start, Line int
}

// The marks of a table's columns and comment rows, as in CK3's
// map_data/definition.csv.
const (
	tableSeparator = ";"
	tableComment   = "#"
)

// ListRows returns the rows of a table's text. It skips a row with an empty
// first column or a comment mark.
func ListRows(text string) []Row {
	var rows []Row
	start, number := 0, 0

	for line := range strings.Lines(text) {
		column, _, _ := strings.Cut(strings.TrimRight(line, "\r\n"), tableSeparator)
		if column != "" && !strings.HasPrefix(column, tableComment) {
			rows = append(rows, Row{Name: column, Start: start, Line: number})
		}

		start += len(line)
		number++
	}

	return rows
}
