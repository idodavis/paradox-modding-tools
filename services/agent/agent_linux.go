package agent

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ownNodePath returns the Linux bin/node binary path inside PMT's unpacked Node folder.
func ownNodePath(dir string) string {
	return filepath.Join(dir, "bin", "node")
}

// nodeArchiveAsset returns the Linux tar.gz archive file name on nodejs.org for version.
func nodeArchiveAsset(version string) string {
	arch := runtime.GOARCH
	if arch == "amd64" {
		arch = "x64"
	}

	return fmt.Sprintf("node-%s-linux-%s.tar.gz", version, arch)
}

// unpackNodeArchive extracts regular files from a Linux Node tar.gz archive into dir without its
// top-level folder.
func unpackNodeArchive(archive []byte, dir string) error {
	unpacked, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return err
	}

	reader := tar.NewReader(unpacked)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}

		if err != nil {
			return err
		}

		// Stripping the top archive folder leaves "" on its own header, which IsLocal rejects.
		_, rest, _ := strings.Cut(filepath.ToSlash(header.Name), "/")
		rel := filepath.FromSlash(rest)
		if header.Typeflag != tar.TypeReg || !filepath.IsLocal(rel) {
			continue
		}

		target := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}

		mode := header.FileInfo().Mode().Perm() | 0o600
		file, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			return err
		}

		_, err = io.Copy(file, reader)
		if err = errors.Join(err, file.Close()); err != nil {
			return err
		}
	}
}

// npmModulesFolder returns the Linux lib/node_modules folder shipped beside bin/node.
func npmModulesFolder(nodePath string) string {
	return filepath.Join(filepath.Dir(nodePath), "..", "lib", "node_modules")
}
