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

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/texture"
	"paradox-modding-tools/services/app"
)

// ServeHTTP gives the frontend the file at the query's path, where that is in an install, a mod
// of a workspace or a Workshop folder, and no other. A DDS or a TGA, which a browser cannot show,
// comes as PNG. The query may ask of these and of a PNG for:
//
//   - fit, the image no larger than a square of that many pixels a side needs
//   - mipLevel, the mip level of a DDS, from 0
//   - frame, width and height, one frame of a sheet of frames of that size, counted from 1
//
// A file that has not changed since the frontend last had it is not sent again.
func (s *Service) ServeHTTP(answer http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()

	// Cleaned, since a .. would leave the folder it is found to be in.
	path := filepath.Clean(query.Get("path"))
	if !s.isServed(path) {
		http.Error(answer, "the path is outside every install and mod PMT has", http.StatusForbidden)

		return
	}

	file, err := os.Stat(path)
	if err != nil || file.IsDir() {
		http.Error(answer, "no file is at the path", http.StatusNotFound)

		return
	}

	extension := strings.ToLower(filepath.Ext(path))
	isDrawn := extension == ".dds" || extension == ".tga" ||
		extension == ".png" && (query.Has("fit") || query.Has("frame"))
	if !isDrawn {
		http.ServeFile(answer, request, path)

		return
	}

	changedAt := file.ModTime().UTC().Truncate(time.Second)
	answer.Header().Set("Cache-Control", "no-cache")
	answer.Header().Set("Last-Modified", changedAt.Format(http.TimeFormat))
	if sentAt, err := http.ParseTime(request.Header.Get("If-Modified-Since")); err == nil && !changedAt.After(sentAt) {
		answer.WriteHeader(http.StatusNotModified)

		return
	}

	content, err := os.ReadFile(path)
	if err != nil {
		http.Error(answer, err.Error(), http.StatusNotFound)

		return
	}

	picture, err := decodePicture(content, query)
	if err != nil && extension == ".png" {
		// A mod's thumbnail may be a JPEG under a PNG's name. It is sent as it is, since a browser
		// tells an image by its content.
		http.ServeFile(answer, request, path)

		return
	}
	if err != nil {
		http.Error(answer, err.Error(), http.StatusUnprocessableEntity)

		return
	}

	// An error here means that the frontend went away.
	answer.Header().Set("Content-Type", "image/png")
	_ = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(answer, picture)
}

// isServed reports whether a path is in an install, a mod of a workspace or a mod ListKnownMods
// gives for an install.
func (s *Service) isServed(path string) bool {
	config := s.config.Config()
	for _, kept := range config.Installs {
		if files.IsWithin(kept.Folder, path) {
			return true
		}
	}

	for _, workspace := range config.Workspaces {
		for _, mod := range workspace.Mods {
			if files.IsWithin(mod.Folder, path) {
				return true
			}
		}
	}

	// A known mod's thumbnail is shown before the mod is added. These come last, since listing them
	// reads Steam's files and the launcher's.
	return slices.ContainsFunc(config.Installs, func(kept app.Install) bool {
		game, ok := install.LookupGame(kept.Game)
		if !ok {
			return false
		}

		folders, _ := listKnownFolders(game, kept.Folder)

		return slices.ContainsFunc(folders, func(folder string) bool { return files.IsWithin(folder, path) })
	})
}

// decodePicture returns an image as the query asks for it.
func decodePicture(content []byte, query url.Values) (image.Image, error) {
	// A number that is missing or is none is 0, which asks for the image as it is.
	readNumber := func(name string) int {
		number, _ := strconv.Atoi(query.Get(name))

		return number
	}

	if query.Has("frame") {
		return texture.DecodeFrame(content, image.Pt(readNumber("width"), readNumber("height")), readNumber("frame"))
	}
	if side := readNumber("fit"); side > 0 {
		return texture.DecodeFitting(content, side)
	}

	return texture.Decode(content, readNumber("mipLevel"))
}
