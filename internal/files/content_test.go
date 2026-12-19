package files

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

func TestReadText(t *testing.T) {
	folder := t.TempDir()
	content := []byte("\xEF\xBB\xBFtrait = {\r\n\tname = \"caf\xC3\xA9\"\r\n}\r\n")
	path := filepath.Join(folder, "read.txt")
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatalf("write the file: %v", err)
	}

	got, err := ReadText(path)
	if err != nil {
		t.Fatalf("ReadText() returned an error: %v", err)
	}

	want := Text{
		Text:        "trait = {\r\n\tname = \"caf\xC3\xA9\"\r\n}\r\n",
		Encoding:    EncodingUTF8BOM,
		LineEnding:  "\r\n",
		ContentHash: hashOf(content),
	}
	if got != want {
		t.Errorf("ReadText() of a file with a byte order mark and CRLF = %+v, want %+v", got, want)
	}

	written := filepath.Join(folder, "written.txt")
	if err := WriteText(written, got); err != nil {
		t.Fatalf("WriteText() returned an error: %v", err)
	}

	writtenContent, err := os.ReadFile(written)
	if err != nil {
		t.Fatalf("read the written file: %v", err)
	}
	if !bytes.Equal(writtenContent, content) {
		t.Errorf("WriteText() of the text read = %q, want the bytes read, %q", writtenContent, content)
	}
}

func TestReadTextRefused(t *testing.T) {
	folder := t.TempDir()

	binary := filepath.Join(folder, "binary.dds")
	if err := os.WriteFile(binary, []byte("DDS \x00\x01"), 0o644); err != nil {
		t.Fatalf("write the binary file: %v", err)
	}

	// A sparse file is over the limit without 32 MB written.
	large := filepath.Join(folder, "large.txt")
	file, err := os.Create(large)
	if err != nil {
		t.Fatalf("make the large file: %v", err)
	}
	if err := errors.Join(file.Truncate(32<<20+1), file.Close()); err != nil {
		t.Fatalf("make the large file: %v", err)
	}

	tests := []struct {
		path string
		want error
	}{
		{path: binary, want: ErrBinary},
		{path: large, want: ErrBinary},
		{path: filepath.Join(folder, "missing.txt"), want: fs.ErrNotExist},
	}

	for _, test := range tests {
		if _, err := ReadText(test.path); !errors.Is(err, test.want) {
			t.Errorf("ReadText(%q) error = %v, want %v", test.path, err, test.want)
		}
	}
}

func TestNewText(t *testing.T) {
	tests := []struct {
		relativePath string
		want         Encoding
	}{
		{relativePath: "events/feast.txt", want: EncodingUTF8BOM},
		{relativePath: "localization/english/feast_l_english.yml", want: EncodingUTF8BOM},
		{relativePath: "descriptor.mod", want: EncodingUTF8},
		{relativePath: ".metadata/metadata.json", want: EncodingUTF8},
	}

	for _, test := range tests {
		want := Text{Text: "a text", Encoding: test.want, LineEnding: "\n"}
		if got := NewText(test.relativePath, "a text"); got != want {
			t.Errorf("NewText(%q) = %+v, want %+v", test.relativePath, got, want)
		}
	}
}

func TestDecodeText(t *testing.T) {
	tests := []struct {
		content []byte
		want    Text
	}{
		{
			content: []byte("name = \"caf\xC3\xA9\"\r\n"),
			want:    Text{Text: "name = \"caf\xC3\xA9\"\r\n", Encoding: EncodingUTF8, LineEnding: "\r\n"},
		},
		{
			content: []byte("\xEF\xBB\xBFname = \"caf\xC3\xA9\"\n"),
			want:    Text{Text: "name = \"caf\xC3\xA9\"\n", Encoding: EncodingUTF8BOM, LineEnding: "\n"},
		},
		{
			content: []byte("name = \"caf\xE9\"\n"),
			want:    Text{Text: "name = \"caf\xC3\xA9\"\n", Encoding: EncodingWindows1252, LineEnding: "\n"},
		},
		{
			content: []byte("a\nb\r\n"),
			want:    Text{Text: "a\nb\r\n", Encoding: EncodingUTF8, LineEnding: "\r\n"},
		},
		{
			content: []byte{},
			want:    Text{Encoding: EncodingUTF8, LineEnding: "\n"},
		},
	}

	for _, test := range tests {
		test.want.ContentHash = hashOf(test.content)

		got := DecodeText(test.content)
		if got != test.want {
			t.Errorf("DecodeText(%q) = %+v, want %+v", test.content, got, test.want)
		}
		if encoded := got.Encode(); !bytes.Equal(encoded, test.content) {
			t.Errorf("Encode() of DecodeText(%q) = %q, want the bytes decoded", test.content, encoded)
		}
	}
}

func TestText_Encode(t *testing.T) {
	text := Text{Text: "\xE2\x82\xAC\xC4\x80", Encoding: EncodingWindows1252}

	if got := text.Encode(); string(got) != "\x80?" {
		t.Errorf("Encode() of a character Windows-1252 cannot hold = %q, want %q", got, "\x80?")
	}
}

func TestText_Hash(t *testing.T) {
	tests := []string{"", "a = b", "\xEF\xBB\xBFa = b", "caf\xE9"}

	for _, content := range tests {
		text := DecodeText([]byte(content))
		if got := text.Hash(); got != text.ContentHash {
			t.Errorf("Hash() of %q as it was decoded = %s, want its ContentHash %s", content, got, text.ContentHash)
		}

		text.Text += "c"
		if got := text.Hash(); got == text.ContentHash {
			t.Errorf("Hash() of %q with a letter added is still its ContentHash", content)
		}
	}
}

func TestListTableRows(t *testing.T) {
	text := "#province;red;green\n1;10;20\n;0;0\n2;30;40\r\n"

	want := []TableRow{
		{Key: "1", Start: 20, Line: 1},
		{Key: "2", Start: 33, Line: 3},
	}
	if got := ListTableRows(text); !slices.Equal(got, want) {
		t.Errorf("ListTableRows(%q) = %+v, want %+v", text, got, want)
	}
}

func TestListHunks(t *testing.T) {
	tests := []struct {
		before string
		after  string
		want   []Hunk
	}{
		{before: "a\nb\n", after: "a\nb\n"},
		{
			before: "a\nb\nc\n",
			after:  "a\nB\nc\nd\n",
			want: []Hunk{
				{BeforeLine: 2, AfterLine: 2, Removed: []string{"b\n"}, Added: []string{"B\n"}},
				{BeforeLine: 4, AfterLine: 4, Added: []string{"d\n"}},
			},
		},
		{
			before: "a\nb\nc\nd\n",
			after:  "a\nd\n",
			want:   []Hunk{{BeforeLine: 2, AfterLine: 2, Removed: []string{"b\n", "c\n"}}},
		},
		{
			before: "a\n",
			after:  "a\r\n",
			want:   []Hunk{{BeforeLine: 1, AfterLine: 1, Removed: []string{"a\n"}, Added: []string{"a\r\n"}}},
		},
	}

	for _, test := range tests {
		got := ListHunks(test.before, test.after)
		if diff := cmp.Diff(test.want, got); diff != "" {
			t.Errorf("ListHunks(%q, %q) (-want +got):\n%s", test.before, test.after, diff)
		}
	}
}

func TestCountLines(t *testing.T) {
	hunks := []Hunk{
		{Removed: []string{"b\n"}, Added: []string{"B\n"}},
		{Added: []string{"d\n", "e\n"}},
	}

	added, removed := CountLines(hunks)
	if added != 3 || removed != 1 {
		t.Errorf("CountLines(%+v) = %d, %d, want 3, 1", hunks, added, removed)
	}
}

func TestWriteContent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "folder", "a.txt")

	if err := WriteContent(path, []byte("text")); err != nil {
		t.Fatalf("WriteContent() returned an error: %v", err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read the written file: %v", err)
	}
	if string(got) != "text" {
		t.Errorf("WriteContent() into a new folder wrote %q, want %q", got, "text")
	}
}

func TestWriteContentOverFolder(t *testing.T) {
	folder := t.TempDir()
	target := filepath.Join(folder, "target")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatalf("make the target folder: %v", err)
	}

	if err := WriteContent(target, []byte("text")); err == nil {
		t.Fatal("WriteContent() over a folder returned no error")
	}

	children, err := os.ReadDir(folder)
	if err != nil {
		t.Fatalf("read the folder: %v", err)
	}
	if len(children) != 1 {
		t.Errorf("after a failed WriteContent() the folder holds %d entries, want the target alone", len(children))
	}
}

func TestMove(t *testing.T) {
	tests := []struct {
		path    string
		newPath string
		want    []string
		wantErr bool
	}{
		{path: "a.txt", newPath: "new/b.txt", want: []string{"folder/c.txt", "folder/d.txt", "new/b.txt"}},
		{path: "folder", newPath: "new/other", want: []string{"a.txt", "new/other/c.txt", "new/other/d.txt"}},
		{path: "a.txt", newPath: "A.txt", want: []string{"A.txt", "folder/c.txt", "folder/d.txt"}},
		{path: "a.txt", newPath: "folder/c.txt", want: []string{"a.txt", "folder/c.txt", "folder/d.txt"}, wantErr: true},
		{path: "a.txt", newPath: "folder", want: []string{"a.txt", "folder/c.txt", "folder/d.txt"}, wantErr: true},
	}

	for _, test := range tests {
		folder := t.TempDir()
		writeFiles(t, folder, "a.txt", "folder/c.txt", "folder/d.txt")

		err := Move(Join(folder, test.path), Join(folder, test.newPath))
		if gotErr := errors.Is(err, fs.ErrExist); gotErr != test.wantErr || !gotErr && err != nil {
			t.Errorf("Move(%q, %q) returned the error %v, want fs.ErrExist presence = %t",
				test.path, test.newPath, err, test.wantErr)
		}
		if got := listBelow(t, folder); !slices.Equal(got, test.want) {
			t.Errorf("Move(%q, %q) leaves %q, want %q", test.path, test.newPath, got, test.want)
		}
	}
}

func TestCopy(t *testing.T) {
	tests := []struct {
		path    string
		newPath string
		want    []string
		wantErr bool
	}{
		{path: "a.txt", newPath: "new/b.txt", want: []string{"a.txt", "folder/c.txt", "new/b.txt"}},
		{path: "folder", newPath: "new/other", want: []string{"a.txt", "folder/c.txt", "new/other/c.txt"}},
		{path: "a.txt", newPath: "folder/c.txt", want: []string{"a.txt", "folder/c.txt"}, wantErr: true},
		{path: "folder", newPath: "a.txt", want: []string{"a.txt", "folder/c.txt"}, wantErr: true},
	}

	for _, test := range tests {
		folder := t.TempDir()
		writeFiles(t, folder, "a.txt", "folder/c.txt")

		err := Copy(Join(folder, test.path), Join(folder, test.newPath))
		if gotErr := errors.Is(err, fs.ErrExist); gotErr != test.wantErr || !gotErr && err != nil {
			t.Errorf("Copy(%q, %q) returned the error %v, want fs.ErrExist presence = %t",
				test.path, test.newPath, err, test.wantErr)
		}
		if got := listBelow(t, folder); !slices.Equal(got, test.want) {
			t.Errorf("Copy(%q, %q) leaves %q, want %q", test.path, test.newPath, got, test.want)
		}
	}
}

func TestReadGob(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "cache.gob")
	want := map[string][]int{"brave": {1, 2}, "craven": {3}}
	if err := WriteGob(path, want); err != nil {
		t.Fatalf("WriteGob() returned an error: %v", err)
	}

	var got map[string][]int
	if err := ReadGob(path, &got); err != nil {
		t.Fatalf("ReadGob() returned an error: %v", err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("ReadGob() of what WriteGob() wrote (-want +got):\n%s", diff)
	}
}

func TestReadGobBroken(t *testing.T) {
	folder := t.TempDir()
	whole := filepath.Join(folder, "whole.gob")
	if err := WriteGob(whole, []string{"brave", "craven"}); err != nil {
		t.Fatalf("write the whole file: %v", err)
	}

	content, err := os.ReadFile(whole)
	if err != nil {
		t.Fatalf("read the whole file: %v", err)
	}

	for name, content := range map[string][]byte{"half.gob": content[:len(content)/2], "text.gob": []byte("brave")} {
		if err := os.WriteFile(filepath.Join(folder, name), content, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	for _, name := range []string{"half.gob", "text.gob", "missing.gob"} {
		var got []string
		if err := ReadGob(filepath.Join(folder, name), &got); err == nil {
			t.Errorf("ReadGob(%q) returned no error", name)
		}
	}
}

func TestClearUnused(t *testing.T) {
	folder := t.TempDir()
	old := time.Now().Add(-48 * time.Hour)
	for _, name := range []string{"unused.gob", "ck3/read.gob", "new.gob"} {
		if err := WriteGob(filepath.Join(folder, name), "kept"); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	if err := os.WriteFile(filepath.Join(folder, "agent.exe"), []byte("a program"), 0o644); err != nil {
		t.Fatalf("write agent.exe: %v", err)
	}
	for _, name := range []string{"unused.gob", "ck3/read.gob", "agent.exe"} {
		if err := os.Chtimes(filepath.Join(folder, name), old, old); err != nil {
			t.Fatalf("set the time of %s: %v", name, err)
		}
	}

	var got string
	if err := ReadGob(filepath.Join(folder, "ck3/read.gob"), &got); err != nil {
		t.Fatalf("ReadGob() returned an error: %v", err)
	}

	if err := ClearUnused(folder, 24*time.Hour); err != nil {
		t.Fatalf("ClearUnused() returned an error: %v", err)
	}
	want := []string{"agent.exe", "ck3/read.gob", "new.gob"}
	if got := listBelow(t, folder); !slices.Equal(got, want) {
		t.Errorf("ClearUnused() leaves %q, want %q", got, want)
	}

	if err := ClearUnused(filepath.Join(folder, "missing"), 24*time.Hour); err != nil {
		t.Errorf("ClearUnused() of a folder that is not there returned an error: %v", err)
	}
}

// listBelow returns the relative path of each file below a folder, in their order.
func listBelow(t *testing.T, folder string) []string {
	t.Helper()

	walked, err := Walk(Root{Folder: folder})
	if err != nil {
		t.Fatalf("walk the folder: %v", err)
	}

	var relativePaths []string
	for _, file := range walked {
		relativePaths = append(relativePaths, file.RelativePath)
	}

	return relativePaths
}

func hashOf(content []byte) string {
	sum := sha256.Sum256(content)

	return hex.EncodeToString(sum[:])
}
