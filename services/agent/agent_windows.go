package agent

import (
	"archive/zip"
	"bytes"
	"fmt"
	"path/filepath"
	"runtime"

	"paradox-modding-tools/internal/files"
)

// ownNodePath returns the Windows node.exe binary path inside PMT's unpacked Node folder.
func ownNodePath(dir string) string {
	return filepath.Join(dir, "node.exe")
}

// nodeArchiveAsset returns the Windows zip archive file name on nodejs.org for version.
func nodeArchiveAsset(version string) string {
	arch := runtime.GOARCH
	if arch == "amd64" {
		arch = "x64"
	}

	return fmt.Sprintf("node-%s-win-%s.zip", version, arch)
}

// unpackNodeArchive extracts a Windows Node zip archive into dir without its top-level folder.
func unpackNodeArchive(archive []byte, dir string) error {
	reader, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return err
	}

	return files.Unzip(reader, dir)
}

// npmModulesFolder returns the Windows node_modules folder shipped beside node.exe.
func npmModulesFolder(nodePath string) string {
	return filepath.Join(filepath.Dir(nodePath), "node_modules")
}
