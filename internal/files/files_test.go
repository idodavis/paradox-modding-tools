package files

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestDecodeText checks that each encoding is told apart and round-trips byte for byte, and that a rune Windows-1252
// lacks is written as a question mark.
func TestDecodeText(t *testing.T) {
	samples := map[Encoding][]byte{
		EncodingUTF8:        []byte("name = \"caf\xC3\xA9\"\r\n"),
		EncodingUTF8BOM:     []byte("\xEF\xBB\xBFname = \"caf\xC3\xA9\"\n"),
		EncodingWindows1252: []byte("name = \"caf\xE9\"\n"),
	}
	path := filepath.Join(t.TempDir(), "sample.txt")
	for encoding, bytes := range samples {
		sample := DecodeText(bytes)
		if sample.Encoding != encoding || !strings.HasPrefix(sample.Text, "name = \"caf\xC3\xA9\"") {
			t.Errorf("DecodeText(%q) = %+v, want %s", bytes, sample, encoding)
		}
		if !slices.Equal(sample.Encode(), bytes) {
			t.Errorf("%s: Encode() = %q, want %q", encoding, sample.Encode(), bytes)
		}
		if err := WriteText(path, sample); err != nil {
			t.Fatal(err)
		}
		if text, err := ReadText(path); err != nil || text != sample {
			t.Errorf("%s: ReadText after WriteText = %+v, %v, want %+v", encoding, text, err, sample)
		}
	}
	sample := Text{Text: "\xE2\x82\xAC\xC4\x80", Encoding: EncodingWindows1252}
	if string(sample.Encode()) != "\x80?" {
		t.Errorf("Encode() = %q, want %q", sample.Encode(), "\x80?")
	}
}

// TestIsBinary checks that a NUL byte marks bytes as binary, and only within the first kilobyte.
func TestIsBinary(t *testing.T) {
	if !IsBinary([]byte("MZ\x00\x02")) || IsBinary([]byte("name = x\n")) {
		t.Error("IsBinary does not tell a NUL byte from text")
	}
	if IsBinary([]byte(strings.Repeat("a", 1024) + "\x00")) {
		t.Error("IsBinary looked past the first kilobyte")
	}
}

func TestFoldPath(t *testing.T) {
	folded := map[string]string{
		`C:\Mods\My Mod\events\..\common/traits.txt`: "c:/mods/my mod/common/traits.txt",
		"/home/me/Mods/x/":                           "/home/me/mods/x",
		"C:/MODS/x/./y":                              "c:/mods/x/y",
	}
	for path, want := range folded {
		if FoldPath(path) != want {
			t.Errorf("FoldPath(%q) = %q, want %q", path, FoldPath(path), want)
		}
	}
}

func TestToRelativePath(t *testing.T) {
	rows := []struct {
		root, path, rel string
		ok              bool
	}{
		{`C:\Mods\Mod`, `c:\mods\mod\events\A.txt`, "events/A.txt", true},
		{"C:/Mods/Mod", `C:\Mods\Mod`, "", false},
		{"C:/Mods/Mod", `C:\Mods\Mod2\x.txt`, "", false},
		{"/home/me/mod/", "/home/me/mod/common/x.txt", "common/x.txt", true},
		{"/home/me/mod", "/home/me/mod/../other/x.txt", "", false},
		{`C:\Users\İsmail\mod`, `C:\Users\İsmail\mod\common\x.txt`, "common/x.txt", true},
	}
	for _, row := range rows {
		rel, ok := ToRelativePath(row.root, row.path)
		if rel != row.rel || ok != row.ok || IsUnder(row.root, row.path) != row.ok {
			t.Errorf("ToRelativePath(%q, %q) = %q, %v, want %q, %v", row.root, row.path, rel, ok, row.rel, row.ok)
		}
	}
}

// TestJoinPath checks that a root and a rel join into this platform's spelling.
func TestJoinPath(t *testing.T) {
	root := filepath.Join("mods", "mod")
	if Join(root, "events/a.txt") != filepath.Join(root, "events", "a.txt") {
		t.Errorf("Join(%q, %q) = %q", root, "events/a.txt", Join(root, "events/a.txt"))
	}
}

// TestToSlug checks the slug of a title: case, runs of other characters, trimming and letters outside ASCII.
func TestToSlug(t *testing.T) {
	slugs := map[string]string{
		"  My Great Mod!! v2.0 ":            "my_great_mod_v2_0",
		"Cr\xC3\xA8me Br\xC3\xBBl\xC3\xA9e": "creme_brulee",
		"\xC3\x9Cnal's Mod":                 "unal_s_mod",
		"Stra\xC3\x9Fe":                     "strae",
		"___":                               "",
		"a-b_c d":                           "a_b_c_d",
	}
	for text, slug := range slugs {
		if ToSlug(text) != slug {
			t.Errorf("ToSlug(%q) = %q, want %q", text, ToSlug(text), slug)
		}
	}
}

// TestMatchIgnore checks anchored, negated, folder-only and `**` patterns, the last matching rule winning, and a
// file inside a covered folder.
func TestMatchIgnore(t *testing.T) {
	ignore := ParseIgnore("# comment\n\n*.dds\n!keep.dds\n/thumbnail.png\nbuild/\ndocs/**/*.md\n**/generated\n")
	rows := []struct {
		rel       string
		dir, want bool
	}{
		{"gfx/a.dds", false, true},
		{"gfx/keep.dds", false, false},
		{"thumbnail.png", false, true},
		{"gfx/thumbnail.png", false, false},
		{"build", true, true},
		{"build", false, false},
		{"build/out.txt", false, true},
		{"src/build", true, true},
		{"docs/a/b/c.md", false, true},
		{"docs/c.md", false, true},
		{"x/docs/c.md", false, false},
		{"a/b/generated", true, true},
		{"generated", false, true},
	}
	for _, row := range rows {
		if ignore.Match(row.rel, row.dir) != row.want {
			t.Errorf("Match(%q, %v) = %v, want %v", row.rel, row.dir, !row.want, row.want)
		}
	}
	var none Ignore
	if none.Match("gfx/a.dds", false) {
		t.Error("a nil Ignore matched")
	}
}

// TestWriteAtomic fails a write by aiming it at a folder and checks that no temporary file is left beside it.
func TestWriteAtomic(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(target, []byte("text")); err == nil {
		t.Fatal("a write over a folder passed")
	}
	children, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(children) != 1 {
		t.Fatalf("the folder holds %d files after the failed write, want the target alone", len(children))
	}
}
