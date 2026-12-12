package files

import (
	"archive/zip"
	"bytes"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/go-cmp/cmp"
)

func TestUnzip(t *testing.T) {
	archive := makeZip(t, map[string]string{
		"mod/descriptor.mod":      "name = \"Mod\"",
		"mod/common/traits/a.txt": "a = {}",
	}, "mod/link")
	folder := t.TempDir()

	if err := Unzip(archive, folder); err != nil {
		t.Fatalf("Unzip() returned an error: %v", err)
	}

	got, err := Walk(Root{Folder: folder})
	if err != nil {
		t.Fatalf("list the files unzipped: %v", err)
	}

	var relativePaths []string
	for _, file := range got {
		relativePaths = append(relativePaths, file.RelativePath)
	}

	want := []string{"common/traits/a.txt", "descriptor.mod"}
	if !slices.Equal(relativePaths, want) {
		t.Errorf("Unzip() of a mod's folder with a link wrote %q, want %q", relativePaths, want)
	}
}

func TestUnzipLeavingName(t *testing.T) {
	tests := []string{"../evil.txt", "mod/../../evil.txt", `mod\..\..\evil.txt`, "/evil.txt"}

	for _, test := range tests {
		folder := t.TempDir()

		if err := Unzip(makeZip(t, map[string]string{"mod/a.txt": "a", test: "evil"}), folder); !errors.Is(err, zip.ErrInsecurePath) {
			t.Errorf("Unzip() of a zip that names %q error = %v, want %v", test, err, zip.ErrInsecurePath)
		}
		if children, _ := os.ReadDir(folder); len(children) != 0 {
			t.Errorf("Unzip() of a zip that names %q wrote %d entries, want none", test, len(children))
		}
	}
}

func TestToFS(t *testing.T) {
	tests := []struct {
		contents map[string]string
		path     string
	}{
		{contents: map[string]string{"mod/a.txt": "a", "mod/b/c.txt": "c"}, path: "b/c.txt"},
		{contents: map[string]string{`mod\a.txt`: "a", `mod\d\c.txt`: "c"}, path: "d/c.txt"},
		{contents: map[string]string{"top.txt": "a", "d/e.txt": "c"}, path: "d/e.txt"},
	}

	for _, test := range tests {
		zipFS, err := ToFS(makeZip(t, test.contents))
		if err != nil {
			t.Fatalf("ToFS() of a zip of %q returned an error: %v", slices.Sorted(maps.Keys(test.contents)), err)
		}

		got, err := fs.ReadFile(zipFS, test.path)
		if err != nil || string(got) != "c" {
			t.Errorf("ReadFile(ToFS() of a zip of %q, %q) = %q, %v, want %q",
				slices.Sorted(maps.Keys(test.contents)), test.path, got, err, "c")
		}
	}
}

func TestToFSLeavingName(t *testing.T) {
	tests := []string{"../evil.txt", "mod/../../evil.txt", `mod\..\..\evil.txt`, "/evil.txt"}

	for _, test := range tests {
		if _, err := ToFS(makeZip(t, map[string]string{"mod/b.txt": "b", test: "evil"})); !errors.Is(err, zip.ErrInsecurePath) {
			t.Errorf("ToFS() of a zip that names %q error = %v, want %v", test, err, zip.ErrInsecurePath)
		}
	}
}

func TestFindZipFolder(t *testing.T) {
	tests := []struct {
		contents map[string]string
		want     string
		wantOK   bool
	}{
		{contents: map[string]string{"mod/x.txt": "", "mod/y/z.txt": ""}, want: "mod", wantOK: true},
		{contents: map[string]string{`mod\descriptor.mod`: "", `mod\common\a.txt`: ""}, want: "mod", wantOK: true},
		{contents: map[string]string{"mod/w.txt": "", "other/v.txt": ""}},
		{contents: map[string]string{"top.txt": ""}},
		{contents: map[string]string{}},
	}

	for _, test := range tests {
		got, ok := FindZipFolder(makeZip(t, test.contents))
		if got != test.want || ok != test.wantOK {
			t.Errorf("FindZipFolder() of a zip of %q = %q, %t, want %q, %t",
				slices.Sorted(maps.Keys(test.contents)), got, ok, test.want, test.wantOK)
		}
	}
}

func TestWalkZip(t *testing.T) {
	zipFS := fstest.MapFS{
		".git/HEAD":               {},
		".metadata/metadata.json": {},
		"common/traits/w.txt":     {},
	}
	root := Root{Folder: filepath.Join("listings", "old.zip"), Origin: "1003"}

	got, err := WalkZip(zipFS, root)
	if err != nil {
		t.Fatalf("WalkZip() returned an error: %v", err)
	}

	want := makeFiles(root, ".metadata/metadata.json", "common/traits/w.txt")
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("WalkZip() of a zip with a .git folder (-want +got):\n%s", diff)
	}
}

func TestWriteZip(t *testing.T) {
	folder := t.TempDir()
	writeFiles(t, folder, "descriptor.mod", "common/traits/a.txt")
	modified := time.Date(2026, 3, 4, 5, 6, 8, 0, time.UTC)

	list, err := Walk(Root{Folder: folder})
	if err != nil {
		t.Fatalf("list the files: %v", err)
	}
	for _, file := range list {
		if err := os.Chtimes(file.Path, modified, modified); err != nil {
			t.Fatalf("set the modified time of %s: %v", file.RelativePath, err)
		}
	}

	path := filepath.Join(t.TempDir(), "mod.zip")
	if err := WriteZip(path, list); err != nil {
		t.Fatalf("WriteZip() returned an error: %v", err)
	}

	archive, err := zip.OpenReader(path)
	if err != nil {
		t.Fatalf("open the zip written: %v", err)
	}
	t.Cleanup(func() {
		if err := archive.Close(); err != nil {
			t.Errorf("close the zip written: %v", err)
		}
	})

	for position, zipFile := range archive.File {
		if zipFile.Name != list[position].RelativePath || !zipFile.Modified.Equal(modified) {
			t.Errorf("the zip's file %d is %q, modified %v, want %q, modified %v",
				position, zipFile.Name, zipFile.Modified, list[position].RelativePath, modified)
		}
	}
	if len(archive.File) != len(list) {
		t.Errorf("WriteZip() wrote %d files, want %d", len(archive.File), len(list))
	}
}

// makeZip returns a zip of the given contents by name, with a link at each of the names after them.
func makeZip(t *testing.T, contents map[string]string, links ...string) *zip.Reader {
	t.Helper()

	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)

	for _, name := range slices.Sorted(maps.Keys(contents)) {
		zipFile, err := writer.Create(name)
		if err != nil {
			t.Fatalf("add %s to the zip: %v", name, err)
		}
		if _, err := zipFile.Write([]byte(contents[name])); err != nil {
			t.Fatalf("add %s to the zip: %v", name, err)
		}
	}

	for _, name := range links {
		header := &zip.FileHeader{Name: name}
		header.SetMode(fs.ModeSymlink | 0o777)
		zipFile, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatalf("add the link %s to the zip: %v", name, err)
		}
		if _, err := zipFile.Write([]byte("../../outside")); err != nil {
			t.Fatalf("add the link %s to the zip: %v", name, err)
		}
	}

	if err := writer.Close(); err != nil {
		t.Fatalf("close the zip: %v", err)
	}

	archive, err := zip.NewReader(bytes.NewReader(buffer.Bytes()), int64(buffer.Len()))
	if err != nil {
		t.Fatalf("read the zip: %v", err)
	}

	return archive
}
