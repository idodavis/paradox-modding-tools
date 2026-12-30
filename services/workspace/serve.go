package workspace

import (
	"fmt"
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

// ServeHTTP serves recorded install, mod and Workshop files at /files, decoding DDS/TGA textures
// and sprite-sheet frames to PNG.
func (s *Service) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	records := s.Config.Config()
	path := filepath.Clean(query.Get("path"))

	var dirs []string
	for _, install := range records.Installs {
		dirs = append(dirs, install.Path)
	}

	for _, record := range records.Workspaces {
		for _, mod := range record.Mods {
			dirs = append(dirs, mod.Folder)
		}
	}

	isServed := slices.ContainsFunc(dirs, func(dir string) bool {
		_, ok := files.ToRelativePath(dir, path)

		return ok
	}) || slices.ContainsFunc(records.Installs, func(install app.Install) bool {
		row := game.LookupGame(install.Game)

		return row != nil && game.IsWorkshopFolder(row.ListWorkshopRoots(), path)
	})
	if !isServed {
		http.Error(writer, "the path is outside every recorded install and mod", http.StatusForbidden)

		return
	}

	isCut := query.Has("framesize") || query.Has("framegrid") || query.Has("level")
	if ext := strings.ToLower(filepath.Ext(path)); ext != ".dds" && ext != ".tga" && !isCut {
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

	query := request.URL.Query()
	picture, err := decodePicture(content, query)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusUnprocessableEntity)

		return
	}

	writer.Header().Set("Content-Type", "image/png")
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	_ = encoder.Encode(writer, cutFrame(picture, query))
}

func decodePicture(content []byte, query url.Values) (image.Image, error) {
	if size, _ := strconv.Atoi(query.Get("size")); size > 0 {
		return texture.DecodeFitting(content, size)
	}

	mipLevel, _ := strconv.Atoi(query.Get("level"))

	return texture.Decode(content, mipLevel)
}

func cutFrame(picture image.Image, query url.Values) image.Image {
	bounds := picture.Bounds()
	var width, height, columns, rows float64
	if _, err := fmt.Sscan(query.Get("framesize"), &width, &height); err == nil {
		density, err := strconv.ParseFloat(query.Get("density"), 64)
		if err != nil || density <= 0 {
			density = 1
		}

		width, height = width*density, height*density
	} else if _, err := fmt.Sscan(query.Get("framegrid"), &columns, &rows); err == nil && columns >= 1 && rows >= 1 {
		width, height = float64(bounds.Dx())/columns, float64(bounds.Dy())/rows
	}

	size := image.Pt(int(width), int(height))
	sheet, ok := picture.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok || size.X < 1 || size.Y < 1 || size.X > bounds.Dx() || size.Y > bounds.Dy() {
		return picture
	}

	frame, _ := strconv.Atoi(query.Get("frame"))
	rowFrames := bounds.Dx() / size.X
	position := min(max(frame, 1), rowFrames*(bounds.Dy()/size.Y)) - 1
	corner := bounds.Min.Add(image.Pt(position%rowFrames*size.X, position/rowFrames*size.Y))

	return sheet.SubImage(image.Rectangle{Min: corner, Max: corner.Add(size)})
}
