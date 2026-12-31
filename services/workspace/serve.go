package workspace

import (
	"image"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/texture"
	"paradox-modding-tools/services/app"
)

// ServeHTTP serves the files of recorded installs, of workspaces' mods, folders and collections, of
// the Workshop and of the launchers' mod folders at /files, with DDS and TGA textures decoded to
// PNG.
func (s *Service) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	records, documents := s.Config.Config(), s.Config.Folders.Documents
	path := filepath.Clean(query.Get("path"))

	var dirs []string
	for _, install := range records.Installs {
		dirs = append(dirs, install.Path)
	}

	for _, record := range records.Workspaces {
		dirs = append(dirs, resolveCollectionFolder(documents, record, records.Workspaces))
		for _, mod := range record.Mods {
			dirs = append(dirs, mod.Folder)
		}

		for _, folder := range listPlainFolders(documents, record, records.Workspaces) {
			dirs = append(dirs, folder.Folder)
		}
	}

	isServed := slices.ContainsFunc(dirs, func(dir string) bool {
		_, ok := files.ToRelativePath(dir, path)

		return ok
	}) || slices.ContainsFunc(records.Installs, func(install app.Install) bool {
		row := game.LookupGame(install.Game)

		return row != nil && (game.IsWorkshopFolder(row.ListWorkshopRoots(), path) ||
			files.IsWithin(resolveLauncherDir(documents, row, install), path))
	})
	if !isServed {
		http.Error(writer, "the path is outside every recorded install and mod", http.StatusForbidden)

		return
	}

	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".dds" && ext != ".tga" && !query.Has("level") {
		http.ServeFile(writer, request, path)

		return
	}

	servePicture(writer, request, path)
}

func servePicture(writer http.ResponseWriter, request *http.Request, path string) {
	info, err := os.Stat(path)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusNotFound)

		return
	}

	writer.Header().Set("Cache-Control", "no-cache")
	writer.Header().Set("Last-Modified", info.ModTime().UTC().Format(http.TimeFormat))
	since, err := http.ParseTime(request.Header.Get("If-Modified-Since"))
	if err == nil && !info.ModTime().Truncate(time.Second).After(since) {
		writer.WriteHeader(http.StatusNotModified)

		return
	}

	content, err := os.ReadFile(path)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusNotFound)

		return
	}

	picture, err := decodePicture(content, request.URL.Query())
	if err != nil {
		http.Error(writer, err.Error(), http.StatusUnprocessableEntity)

		return
	}

	writer.Header().Set("Content-Type", "image/png")
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	_ = encoder.Encode(writer, picture)
}

func decodePicture(content []byte, query url.Values) (image.Image, error) {
	if size, _ := strconv.Atoi(query.Get("size")); size > 0 {
		return texture.DecodeFitting(content, size)
	}

	mipLevel, _ := strconv.Atoi(query.Get("level"))

	return texture.Decode(content, mipLevel)
}
