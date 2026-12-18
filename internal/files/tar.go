package files

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"strings"
)

// Untar writes the regular files of a tar packed by gzip into a folder, without the one folder that
// holds them all. A program in it stays one that can be run. It writes nothing and returns an error
// that wraps tar.ErrInsecurePath where a name in the tar leaves its folder.
func Untar(content []byte, folder string) error {
	var relativePaths []string
	err := walkTar(content, func(relativePath string, _ *tar.Header, _ io.Reader) error {
		if !filepath.IsLocal(filepath.FromSlash(relativePath)) {
			return fmt.Errorf("the tar names %s: %w", relativePath, tar.ErrInsecurePath)
		}
		relativePaths = append(relativePaths, relativePath)

		return nil
	})
	if err != nil {
		return err
	}

	top, _ := findTopFolder(relativePaths)

	return walkTar(content, func(relativePath string, header *tar.Header, reader io.Reader) error {
		unpackedPath := Join(folder, strings.TrimPrefix(relativePath, top+"/"))

		return writeUnpacked(reader, unpackedPath, header.FileInfo().Mode().Perm())
	})
}

// walkTar calls visit with each regular file of a tar packed by gzip, in order, until one call
// returns an error.
func walkTar(content []byte, visit func(relativePath string, header *tar.Header, reader io.Reader) error) error {
	unpacked, err := gzip.NewReader(bytes.NewReader(content))
	if err != nil {
		return err
	}

	archive := tar.NewReader(unpacked)
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil && !errors.Is(err, tar.ErrInsecurePath) {
			return err
		}
		if header.Typeflag != tar.TypeReg {
			continue
		}

		if err := visit(path.Clean(toSlash(header.Name)), header, archive); err != nil {
			return err
		}
	}
}
