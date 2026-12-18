package files

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"maps"
	"os"
	"slices"
	"testing"
)

func TestUntar(t *testing.T) {
	tests := []struct {
		contents map[string]string
		want     []string
	}{
		{
			contents: map[string]string{"node/bin/node": "a", "node/lib/npm.js": "b"},
			want:     []string{"bin/node", "lib/npm.js"},
		},
		{contents: map[string]string{"./antigravity": "a"}, want: []string{"antigravity"}},
	}

	for _, test := range tests {
		names := slices.Sorted(maps.Keys(test.contents))
		folder := t.TempDir()
		if err := Untar(makeTar(t, test.contents, "node/bin/npm"), folder); err != nil {
			t.Errorf("Untar() of %q and a link returned an error: %v", names, err)
		}

		list, err := Walk(Root{Folder: folder})
		if err != nil {
			t.Fatalf("list the files of %q unpacked: %v", names, err)
		}

		var got []string
		for _, file := range list {
			got = append(got, file.RelativePath)
		}
		if !slices.Equal(got, test.want) {
			t.Errorf("Untar() of %q and a link wrote %q, want %q", names, got, test.want)
		}
	}
}

func TestUntarLeavingName(t *testing.T) {
	tests := []string{"../evil.txt", "node/../../evil.txt", `node\..\..\evil.txt`, "/evil.txt"}

	for _, test := range tests {
		folder := t.TempDir()

		err := Untar(makeTar(t, map[string]string{"node/a.txt": "a", test: "evil"}), folder)
		if !errors.Is(err, tar.ErrInsecurePath) {
			t.Errorf("Untar() of a tar that names %q error = %v, want %v", test, err, tar.ErrInsecurePath)
		}
		if children, _ := os.ReadDir(folder); len(children) != 0 {
			t.Errorf("Untar() of a tar that names %q wrote %d files, want none", test, len(children))
		}
	}
}

func TestUntarBroken(t *testing.T) {
	if err := Untar([]byte("not a tar"), t.TempDir()); err == nil {
		t.Error("Untar() of a text returned no error")
	}
}

// makeTar returns a tar packed by gzip of the given contents by name, with a link at each of the
// names after them.
func makeTar(t *testing.T, contents map[string]string, links ...string) []byte {
	t.Helper()

	var buffer bytes.Buffer
	packed := gzip.NewWriter(&buffer)
	writer := tar.NewWriter(packed)

	for _, name := range slices.Sorted(maps.Keys(contents)) {
		header := &tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(contents[name]))}
		if err := writer.WriteHeader(header); err != nil {
			t.Fatalf("add %s to the tar: %v", name, err)
		}
		if _, err := writer.Write([]byte(contents[name])); err != nil {
			t.Fatalf("add %s to the tar: %v", name, err)
		}
	}

	for _, name := range links {
		header := &tar.Header{Name: name, Typeflag: tar.TypeSymlink, Linkname: "../../outside"}
		if err := writer.WriteHeader(header); err != nil {
			t.Fatalf("add the link %s to the tar: %v", name, err)
		}
	}

	if err := errors.Join(writer.Close(), packed.Close()); err != nil {
		t.Fatalf("close the tar: %v", err)
	}

	return buffer.Bytes()
}
