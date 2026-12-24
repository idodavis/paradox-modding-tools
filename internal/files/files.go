// Package files lists the files of a game's install, a mod or a dump folder, tells what format each
// one is, and decides which of them the game reads. It reads a file's content once, as a text with
// the encoding and line ending it came with, and writes it back the same. It says what two texts
// differ by, reads ignore rules with the file and line each was written on, reads and writes zips
// and the files PMT keeps a value of its own in, and watches folders for what changes in them. Each
// runs a pass over many files on several goroutines.
//
// It knows no game: it names a file by its place below a root and by its extension, never by its
// contents. A root carries what the game mounts below it: its stage folders, and a mod's
// replace_path folders.
//
// # Formats
//
// Classify gives a file its format from its extension and its folder:
//
//   - A .yml file is localization only below a localization folder.
//   - A .mod file is a descriptor only at the root, and metadata.json only in .metadata, where
//     Victoria 3 and Europa Universalis V keep it.
//   - A .txt file whose name starts with readme is a readme: the games' are comments only.
//   - A .txt file below a fonts, a licenses or a banks folder is text: a license, or the listing of
//     a sound bank that stands beside it.
//   - Script written directly at a root is text, since the games never read it.
//   - An extension the table of formats does not know is text.
//
// # Stages
//
// A game may mount its files below stage folders in each root, as Europa Universalis V mounts
// loading_screen, main_menu and in_game, in that order. A stage folder is no part of a file's path
// for the game, so in_game/common/traits and common/traits are one folder.
//
// # Mounts
//
// Mounts decides which file the game reads at each path:
//
//   - A file below a root inside another root mounted with it belongs to the inner one, as a DLC's
//     folder sits inside the game's.
//   - Roots mounted later, as a workspace's mods are on its install, load after the roots mounted
//     before them, whose files keep their positions.
//   - In a game with stages, a mod's file outside every stage is never mounted: it is not read and
//     hides no file.
//   - Of the files at one path, the game reads the last, by root in load order and then by stage,
//     and the others are hidden.
//   - A mod's replace_path hides the game's files in exactly the folder it names, not in its
//     subfolders. No source says whether it also hides an earlier mod's files there, so those are
//     read, and IsReplacedLater tells where that is open.
//   - CompareLoadOrder orders the paths of one folder: its files before its subfolders', and names
//     byte by byte, with case.
//
// A hiding names its rule and the root that hides the file.
//
// # Tables
//
// A table file, such as Crusader Kings III's map_data/definition.csv, writes one row a line, with
// its columns separated by ; and a comment row opened by #. Its first column is the row's key.
//
// # Texts
//
// A file is read as UTF-8, with or without a byte order mark, and as Windows-1252 where it is not
// UTF-8. Its line ending is CRLF where any of its lines ends so, else LF, and its hash is taken
// from the bytes it was decoded from. An unchanged text is written back as the bytes it was read
// from. A text with a letter that Windows-1252 lacks is not written in it.
//
// # Ignore rules
//
// An ignore rule has gitignore's meaning. The last rule that matches a path decides, and a rule
// opened by ! brings back what an earlier one left out. A file inside a folder that is left out
// cannot be brought back. A rule with a slash before its end is matched against the whole relative
// path, any other against the last name in it, and a rule ended by a slash matches folders only.
// Blanks are trimmed at a line's end only, and a brace is an ordinary character.
//
// # Watching
//
// A Watcher reports what changed once the disk has been still for 200 ms, merged by path to what
// in the end happened: a file made and then deleted is no change, and one deleted and then made is
// a change. Where it may have missed a change, it reports that a watched path is to be read again
// whole. A change of mode alone is no change.
//
// # Robustness
//
// ReadText refuses a file over 32 MB and one with a NUL byte in its first kilobyte, both with an
// error that wraps ErrBinary. A backslash in a name in a zip is read as a slash. Unzip and ToFS
// refuse a zip that names a path outside its folder, with an error that wraps
// zip.ErrInsecurePath, and Unzip writes regular files only. Every write replaces a file whole or
// not at all.
//
// Walk passes over a folder below its root that cannot be read. ListTableRows passes over a row
// whose first column is empty. Whether the game on Linux mounts a stage folder written in another
// letter case is not known: no install writes one, so a stage is matched in any case, as on
// Windows.
package files

import (
	"io/fs"
	"path"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/charlievieth/fastwalk"
)

// A Format is what a file is.
type Format string

// The formats a file can be.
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

	// FormatReadme is a game's notes in prose: an .info file or a readme .txt.
	FormatReadme Format = "readme"

	FormatMarkdown Format = "markdown"

	// FormatText is any other text, and script written directly at a root.
	FormatText Format = "text"

	FormatBinary Format = "binary"
)

// A fileExtension is a file name's extension in lower case, with its dot.
type fileExtension string

// formats holds the format of each extension a game's or a mod's file is written with. An
// extension that is not here is text. The extensions the games ship were read from the files of
// the Crusader Kings III, Victoria 3 and Europa Universalis V installs on 2026-12-12. The rest no
// install ships, and are here for what a mod's folder holds.
var formats = map[fileExtension]Format{
	".anim":   FormatBinary,
	".asset":  FormatAsset,
	".bin":    FormatBinary,
	".bk2":    FormatBinary,
	".csv":    FormatTable,
	".dds":    FormatImage,
	".dll":    FormatBinary,
	".exe":    FormatBinary,
	".font":   FormatFont,
	".fxh":    FormatShader,
	".gfx":    FormatGFX,
	".gif":    FormatWebImage,
	".gui":    FormatGUI,
	".hlsl":   FormatShader,
	".info":   FormatReadme,
	".jpeg":   FormatWebImage,
	".jpg":    FormatWebImage,
	".md":     FormatMarkdown,
	".mesh":   FormatBinary,
	".mp3":    FormatBinary,
	".ogg":    FormatBinary,
	".otf":    FormatBinary,
	".pak":    FormatBinary,
	".pdx":    FormatBinary,
	".png":    FormatImage,
	".shader": FormatShader,
	".so":     FormatBinary,
	".tga":    FormatImage,
	".ttf":    FormatBinary,
	".txt":    FormatScript,
	".wav":    FormatBinary,
	".webp":   FormatWebImage,
	".zip":    FormatBinary,
}

// Classify returns the format of a file from its relative path.
func Classify(relativePath string) Format {
	// textFolders are the folders whose .txt files are no script.
	textFolders := []string{"fonts", "licenses", "banks"}

	folder, base := path.Split(strings.ToLower(relativePath))
	extension, folders := fileExtension(path.Ext(base)), strings.Split(folder, "/")
	isInTextFolder := slices.ContainsFunc(folders, func(folder string) bool { return slices.Contains(textFolders, folder) })

	switch {
	case extension == ".yml" && slices.Contains(folders, "localization"):
		return FormatLocalization
	case extension == ".txt" && strings.HasPrefix(base, "readme"):
		return FormatReadme
	case extension == ".txt" && isInTextFolder:
		return FormatText
	case extension == ".mod" && folder == "", base == "metadata.json" && path.Base(folder) == ".metadata":
		return FormatDescriptor
	}

	format, ok := formats[extension]
	if !ok || folder == "" && format.IsScript() {
		return FormatText
	}

	return format
}

// IsScript reports whether files of the format are written in script.
func (f Format) IsScript() bool {
	return slices.Contains([]Format{FormatScript, FormatGUI, FormatAsset, FormatFont, FormatGFX}, f)
}

// IsText reports whether files of the format hold text.
func (f Format) IsText() bool {
	return !slices.Contains([]Format{FormatImage, FormatWebImage, FormatBinary}, f)
}

// DefaultEncoding returns the encoding a new file of the format is written in.
func (f Format) DefaultEncoding() Encoding {
	if f.IsScript() || f == FormatLocalization {
		return EncodingUTF8BOM
	}

	return EncodingUTF8
}

// A Root is one folder laid out like the game's own: the game's, a DLC's or a mod's.
type Root struct {
	Folder string `json:"folder"`

	// Origin is OriginVanilla for the game's own folders, else the mod's id.
	Origin string `json:"origin"`

	// Stages are the stage folders the game mounts, in order, and none for a game without stages.
	Stages []string `json:"stages"`

	// ReplacePaths are the folders the mod's replace_path names.
	ReplacePaths []string `json:"replacePaths"`
}

// OriginVanilla is the origin of the game's own files.
const OriginVanilla = "vanilla"

// A File is one file below a root.
type File struct {
	Path       string `json:"path"`
	FoldedPath string `json:"foldedPath"`

	// RelativePath is the path from the file's root, and Origin is that root's.
	RelativePath string `json:"relativePath"`
	Origin       string `json:"origin"`

	// Stage is the stage folder RelativePath opens with, or "" for none.
	Stage string `json:"stage"`

	Format Format `json:"format"`

	// Hash is the hash of the file's content, as the ContentHash of a Text read from it. It is ""
	// for a file not read, and the frontend never sees it.
	Hash string `json:"-"`

	// Size is the file's size in bytes, and ChangedAt the time it was last changed, in nanoseconds
	// since 1970. Walk alone sets them, and the frontend never sees them.
	Size      int64 `json:"-"`
	ChangedAt int64 `json:"-"`
}

// ToFile returns the file at a path below a root, and false where the path is not below it.
func ToFile(root Root, path string) (File, bool) {
	relativePath, ok := ToRelativePath(root.Folder, path)
	if !ok {
		return File{}, false
	}

	return makeFile(root, path, relativePath), true
}

// PathBelowStage returns the file's relative path below its stage folder, which is the path the
// game reads it at. It is RelativePath for a file under no stage.
func (f File) PathBelowStage() string {
	if f.Stage == "" {
		return f.RelativePath
	}

	return f.RelativePath[len(f.Stage)+1:]
}

// Walk lists every file below a root, in the order of their relative paths. It passes over hidden
// folders, as IsHiddenFolder tells them, and follows links to folders. It returns an error only
// where the root itself cannot be read.
func Walk(root Root) ([]File, error) {
	var mu sync.Mutex
	var list []File

	listFile := func(filePath string, child fs.DirEntry, err error) error {
		file, below := ToFile(root, filePath)

		switch {
		// A folder below the root that cannot be read is passed over, so that one locked folder
		// does not fail a whole mod.
		case err != nil && below:
			return nil

		case err != nil:
			return err

		case !below:
			return nil
		}

		// For a link, onDisk is what it leads to. One that leads nowhere is passed over, as is a
		// file that went since its folder was read.
		onDisk, err := fastwalk.StatDirEntry(filePath, child)
		if err != nil {
			return nil
		}

		switch {
		case onDisk.IsDir() && IsHiddenFolder(child.Name()):
			return fastwalk.SkipDir

		case !onDisk.IsDir():
			file.Size, file.ChangedAt = onDisk.Size(), onDisk.ModTime().UnixNano()

			mu.Lock()
			defer mu.Unlock()

			list = append(list, file)
		}

		return nil
	}

	if err := fastwalk.Walk(&fastwalk.Config{Follow: true}, root.Folder, listFile); err != nil {
		return nil, err
	}

	slices.SortFunc(list, compareRelativePaths)

	return list, nil
}

// Workers is how many goroutines Each runs: two fewer than the computer's cores, which are left to
// the rest of the app, and at least one.
var Workers = max(runtime.NumCPU()-2, 1)

// Each calls a function once for each position from 0 up to a count, on Workers goroutines, and
// returns when every call has returned. The calls run at once and in no set order. Each is given
// the worker that runs it, from 0 up to Workers, so that a caller can keep a buffer for each.
func Each(count int, visit func(worker, position int)) {
	var next atomic.Int64
	var running sync.WaitGroup
	for worker := range min(Workers, count) {
		running.Go(func() {
			for position := int(next.Add(1) - 1); position < count; position = int(next.Add(1) - 1) {
				visit(worker, position)
			}
		})
	}

	running.Wait()
}

// IsHiddenFolder reports whether a walk of a root passes over a folder of the given name: a dot
// folder, but .metadata, where Victoria 3 and Europa Universalis V keep a mod's descriptor.
func IsHiddenFolder(name string) bool {
	return strings.HasPrefix(name, ".") && name != ".metadata"
}

// SplitStage splits a relative path into its stage folder and the rest. A stage matches in any
// letter case. A path under no stage gives "" and the path.
func SplitStage(relativePath string, stages []string) (stage, rest string) {
	head, below, ok := strings.Cut(relativePath, "/")
	if ok && slices.ContainsFunc(stages, func(folder string) bool { return strings.EqualFold(folder, head) }) {
		return head, below
	}

	return "", relativePath
}

func makeFile(root Root, path, relativePath string) File {
	stage, _ := SplitStage(relativePath, root.Stages)

	return File{
		Path:         path,
		FoldedPath:   FoldPath(path),
		RelativePath: relativePath,
		Origin:       root.Origin,
		Stage:        stage,
		Format:       Classify(relativePath),
	}
}

func compareRelativePaths(file, other File) int {
	return strings.Compare(file.RelativePath, other.RelativePath)
}
