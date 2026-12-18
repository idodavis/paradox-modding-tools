package files

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Unzip writes a zip's regular files into a folder, without the one folder that holds them all. It
// writes nothing and returns an error that wraps zip.ErrInsecurePath where a name in the zip leaves
// its folder.
func Unzip(archive *zip.Reader, folder string) error {
	if err := verifyZipNames(archive); err != nil {
		return err
	}

	top, _ := FindZipFolder(archive)
	for _, zipFile := range listZipFiles(archive) {
		relativePath := strings.TrimPrefix(zipRelativePath(zipFile), top+"/")
		if err := writeZipFile(zipFile, Join(folder, relativePath)); err != nil {
			return err
		}
	}

	return nil
}

// ToFS returns a zip as a file system from the one folder that holds all its files, or from its
// top where no one folder does. It returns an error that wraps zip.ErrInsecurePath where a name in
// the zip leaves its folder.
func ToFS(archive *zip.Reader) (fs.FS, error) {
	if err := verifyZipNames(archive); err != nil {
		return nil, err
	}

	top, ok := FindZipFolder(archive)
	if !ok {
		return archive, nil
	}

	return fs.Sub(archive, top)
}

// FindZipFolder returns the one folder that holds every regular file of a zip, and false where no
// one folder does.
func FindZipFolder(archive *zip.Reader) (string, bool) {
	var relativePaths []string
	for _, zipFile := range listZipFiles(archive) {
		relativePaths = append(relativePaths, zipRelativePath(zipFile))
	}

	return findTopFolder(relativePaths)
}

// WalkZip lists every file of a zip read as a file system, as Walk lists a root's, with the zip's
// path as the root's folder.
func WalkZip(zipFS fs.FS, root Root) ([]File, error) {
	var list []File

	err := fs.WalkDir(zipFS, ".", func(relativePath string, child fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err

		case child.IsDir() && relativePath != "." && IsHiddenFolder(child.Name()):
			return fs.SkipDir

		case !child.IsDir():
			list = append(list, makeFile(root, Join(root.Folder, relativePath), relativePath))
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	slices.SortFunc(list, compareRelativePaths)

	return list, nil
}

// WriteZip writes files as a zip, each under its relative path and with its modified time. It
// replaces the zip whole or not at all.
func WriteZip(path string, list []File) error {
	return writeWhole(path, func(file io.Writer) error {
		archive := zip.NewWriter(file)
		for _, listed := range list {
			if err := addZipFile(archive, listed); err != nil {
				return errors.Join(err, archive.Close())
			}
		}

		return archive.Close()
	})
}

// verifyZipNames returns an error where a name in a zip leaves its folder.
func verifyZipNames(archive *zip.Reader) error {
	for _, zipFile := range archive.File {
		if !filepath.IsLocal(filepath.FromSlash(zipRelativePath(zipFile))) {
			return fmt.Errorf("the zip names %s: %w", zipFile.Name, zip.ErrInsecurePath)
		}
	}

	return nil
}

// zipRelativePath returns a file's name in a zip as a relative path. A backslash is read as a
// slash, as Windows and Go's file system of a zip read it.
func zipRelativePath(zipFile *zip.File) string {
	return toSlash(zipFile.Name)
}

// listZipFiles returns a zip's regular files, leaving out its folders and links.
func listZipFiles(archive *zip.Reader) []*zip.File {
	var zipFiles []*zip.File
	for _, zipFile := range archive.File {
		if zipFile.Mode().IsRegular() {
			zipFiles = append(zipFiles, zipFile)
		}
	}

	return zipFiles
}

func writeZipFile(zipFile *zip.File, path string) error {
	reader, err := zipFile.Open()
	if err != nil {
		return err
	}

	return errors.Join(writeUnpacked(reader, path, 0o666), reader.Close())
}

// findTopFolder returns the one folder that holds every file of an archive, and false where no one
// folder does.
func findTopFolder(relativePaths []string) (string, bool) {
	if len(relativePaths) == 0 {
		return "", false
	}

	top, _, _ := strings.Cut(relativePaths[0], "/")
	for _, relativePath := range relativePaths {
		if !strings.HasPrefix(relativePath, top+"/") {
			return "", false
		}
	}

	return top, true
}

// writeUnpacked writes a file of an archive, with the folders it is in.
func writeUnpacked(reader io.Reader, path string, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}

	file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}

	_, err = io.Copy(file, reader)

	return errors.Join(err, file.Close())
}

func addZipFile(archive *zip.Writer, file File) error {
	stat, err := os.Stat(file.Path)
	if err != nil {
		return err
	}

	header, err := zip.FileInfoHeader(stat)
	if err != nil {
		return err
	}
	header.Name, header.Method = file.RelativePath, zip.Deflate

	writer, err := archive.CreateHeader(header)
	if err != nil {
		return err
	}

	reader, err := os.Open(file.Path)
	if err != nil {
		return err
	}

	_, err = io.Copy(writer, reader)

	return errors.Join(err, reader.Close())
}
