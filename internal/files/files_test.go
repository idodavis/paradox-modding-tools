package files

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestClassify(t *testing.T) {
	tests := []struct {
		relativePath string
		want         Format
	}{
		{relativePath: "localization/english/v_l_english.yml", want: FormatLocalization},
		{relativePath: "localisation/replace/x_l_french.YML", want: FormatText},
		{relativePath: "launcher/settings.yml", want: FormatText},
		{relativePath: "common/traits/v_traits.txt", want: FormatScript},
		{relativePath: "sound/GUIDs.TXT", want: FormatScript},
		{relativePath: "notes.txt", want: FormatText},
		{relativePath: "gui/v_window.gui", want: FormatGUI},
		{relativePath: "gfx/models/v_shared.asset", want: FormatAsset},
		{relativePath: "fonts/v.font", want: FormatFont},
		{relativePath: "gfx/interface/v.gfx", want: FormatGFX},
		{relativePath: "gfx/interface/v_bg.dds", want: FormatImage},
		{relativePath: "gfx/interface/v.png", want: FormatImage},
		{relativePath: "gfx/interface/v.tga", want: FormatImage},
		{relativePath: "thumbnail.jpg", want: FormatWebImage},
		{relativePath: "map_data/definition.csv", want: FormatTable},
		{relativePath: "descriptor.mod", want: FormatDescriptor},
		{relativePath: ".Metadata/metadata.json", want: FormatDescriptor},
		{relativePath: "sub/descriptor.mod", want: FormatText},
		{relativePath: "sub/metadata.json", want: FormatText},
		{relativePath: "gfx/shaders/v.fxh", want: FormatShader},
		{relativePath: "gfx/shaders/v.shader", want: FormatShader},
		{relativePath: "binaries/ck3.exe", want: FormatBinary},
		{relativePath: "fonts/Go-Regular.ttf", want: FormatBinary},
		{relativePath: "gfx/models/v_shared.mesh", want: FormatBinary},
		{relativePath: "common/traits/_traits.info", want: FormatReadme},
		{relativePath: "common/advances/readme.txt", want: FormatReadme},
		{relativePath: "fonts/license.txt", want: FormatText},
		{relativePath: "licenses/software/zlib.txt", want: FormatText},
		{relativePath: "sound/banks/windows/sb_music.txt", want: FormatText},
		{relativePath: "README.md", want: FormatMarkdown},
		{relativePath: "fonts/LICENSE", want: FormatText},
	}

	for _, test := range tests {
		if got := Classify(test.relativePath); got != test.want {
			t.Errorf("Classify(%q) = %q, want %q", test.relativePath, got, test.want)
		}
	}
}

func TestFormat_DefaultEncoding(t *testing.T) {
	tests := []struct {
		format Format
		want   Encoding
	}{
		{format: FormatScript, want: EncodingUTF8BOM},
		{format: FormatGUI, want: EncodingUTF8BOM},
		{format: FormatLocalization, want: EncodingUTF8BOM},
		{format: FormatMarkdown, want: EncodingUTF8},
		{format: FormatText, want: EncodingUTF8},
	}

	for _, test := range tests {
		if got := test.format.DefaultEncoding(); got != test.want {
			t.Errorf("%q.DefaultEncoding() = %q, want %q", test.format, got, test.want)
		}
	}
}

func TestToFile(t *testing.T) {
	folder := filepath.Join("mods", "mod")
	root := Root{Folder: folder, Origin: "1001", Stages: []string{"early"}}

	tests := []struct {
		path   string
		want   File
		wantOK bool
	}{
		{
			path: filepath.Join(folder, "early", "gui", "a.gui"),
			want: File{
				Path:         filepath.Join(folder, "early", "gui", "a.gui"),
				FoldedPath:   "mods/mod/early/gui/a.gui",
				RelativePath: "early/gui/a.gui",
				Origin:       "1001",
				Stage:        "early",
				Format:       FormatGUI,
			},
			wantOK: true,
		},
		{path: filepath.Join("mods", "other", "a.txt")},
		{path: folder},
	}

	for _, test := range tests {
		got, ok := ToFile(root, test.path)
		if ok != test.wantOK {
			t.Errorf("ToFile(%+v, %q) reports %t, want %t", root, test.path, ok, test.wantOK)
		}
		if diff := cmp.Diff(test.want, got); diff != "" {
			t.Errorf("ToFile(%+v, %q) (-want +got):\n%s", root, test.path, diff)
		}
	}
}

func TestFile_PathBelowStage(t *testing.T) {
	tests := []struct {
		file File
		want string
	}{
		{file: File{RelativePath: "late/events/e.txt", Stage: "late"}, want: "events/e.txt"},
		{file: File{RelativePath: "history/h.txt"}, want: "history/h.txt"},
	}

	for _, test := range tests {
		if got := test.file.PathBelowStage(); got != test.want {
			t.Errorf("%+v.PathBelowStage() = %q, want %q", test.file, got, test.want)
		}
	}
}

func TestWalk(t *testing.T) {
	folder := t.TempDir()
	writeFiles(t, folder, ".git/HEAD", ".gitignore", ".metadata/metadata.json", "gfx/b.dds", "common/traits/a.txt")
	root := Root{Folder: folder, Origin: "1002"}

	got, err := Walk(root)
	if err != nil {
		t.Fatalf("Walk() returned an error: %v", err)
	}

	want := makeFiles(root, ".gitignore", ".metadata/metadata.json", "common/traits/a.txt", "gfx/b.dds")
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Walk() of a mod with a .git folder (-want +got):\n%s", diff)
	}
}

func TestWalkMissingRoot(t *testing.T) {
	if _, err := Walk(Root{Folder: filepath.Join(t.TempDir(), "missing")}); err == nil {
		t.Error("Walk() of a root that is not there returned no error")
	}
}

func TestEach(t *testing.T) {
	tests := []struct {
		count int
	}{
		{count: 0},
		{count: 1},
		{count: 1000},
	}

	for _, test := range tests {
		calls := make([]atomic.Int32, test.count)
		var outside atomic.Bool
		Each(test.count, func(worker, position int) {
			calls[position].Add(1)
			if worker < 0 || worker >= Workers {
				outside.Store(true)
			}
		})

		for position := range calls {
			if got := calls[position].Load(); got != 1 {
				t.Errorf("Each(%d) called position %d %d times, want 1", test.count, position, got)
			}
		}

		if outside.Load() {
			t.Errorf("Each(%d) gave a worker outside 0 to %d", test.count, Workers)
		}
	}
}

func TestIsHiddenFolder(t *testing.T) {
	tests := []struct {
		name string
		want bool
	}{
		{name: ".git", want: true},
		{name: ".claude", want: true},
		{name: ".metadata", want: false},
		{name: "common", want: false},
	}

	for _, test := range tests {
		if got := IsHiddenFolder(test.name); got != test.want {
			t.Errorf("IsHiddenFolder(%q) = %t, want %t", test.name, got, test.want)
		}
	}
}

func TestSplitStage(t *testing.T) {
	stages := []string{"main_menu", "in_game"}

	tests := []struct {
		relativePath string
		wantStage    string
		wantRest     string
	}{
		{relativePath: "main_menu/gui/a.gui", wantStage: "main_menu", wantRest: "gui/a.gui"},
		{relativePath: "IN_GAME/gui/b.gui", wantStage: "IN_GAME", wantRest: "gui/b.gui"},
		{relativePath: "common/c.txt", wantRest: "common/c.txt"},
		{relativePath: "In_Game", wantRest: "In_Game"},
	}

	for _, test := range tests {
		stage, rest := SplitStage(test.relativePath, stages)
		if stage != test.wantStage || rest != test.wantRest {
			t.Errorf("SplitStage(%q) = %q, %q, want %q, %q",
				test.relativePath, stage, rest, test.wantStage, test.wantRest)
		}
	}
}

// writeFiles writes an empty file at each relative path below a folder.
func writeFiles(t *testing.T, folder string, relativePaths ...string) {
	t.Helper()

	for _, relativePath := range relativePaths {
		path := Join(folder, relativePath)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("make the folder of %s: %v", relativePath, err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatalf("write %s: %v", relativePath, err)
		}
	}
}

// makeFiles returns the files a listing of a root under no stage gives for relative paths, with the
// size and the time of those on disk.
func makeFiles(root Root, relativePaths ...string) []File {
	var list []File
	for _, relativePath := range relativePaths {
		path := Join(root.Folder, relativePath)
		file := File{
			Path:         path,
			FoldedPath:   FoldPath(path),
			RelativePath: relativePath,
			Origin:       root.Origin,
			Format:       Classify(relativePath),
		}
		if onDisk, err := os.Stat(path); err == nil {
			file.Size, file.ChangedAt = onDisk.Size(), onDisk.ModTime().UnixNano()
		}

		list = append(list, file)
	}

	return list
}
