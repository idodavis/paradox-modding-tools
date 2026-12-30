package publish

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // decodes a GIF's header, so a GIF is told from a picture PMT cannot read
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	"paradox-modding-tools/internal/texture"
)

const (
	pictureBytes = 1 << 20
	shrinkFactor = 0.8
	jpegQuality  = 90
)

var errGIF = errors.New("resize the GIF: Steam takes pictures under 1 MB")

// resolvePictures returns a listing whose pictures fit under Steam's 1 MB limit, writing smaller
// copies into dir when needed. It fails if an oversized picture is an animated GIF, unreadable or
// cannot shrink below 1 MB.
func resolvePictures(dir string, listing Listing) (Listing, error) {
	listing.Previews = append([]Preview{}, listing.Previews...)
	pictures := []*string{&listing.Thumbnail}
	for pos := range listing.Previews {
		if listing.Previews[pos].Kind == previewImage {
			pictures = append(pictures, &listing.Previews[pos].Path)
		}
	}

	for _, picture := range pictures {
		file, err := resolvePicture(dir, *picture)
		if err != nil {
			return Listing{}, err
		}

		*picture = file
	}

	return listing, nil
}

func resolvePicture(dir, file string) (string, error) {
	if file == "" {
		return "", nil
	}

	stat, err := os.Stat(file)
	if err != nil || stat.Size() < pictureBytes {
		return file, err
	}

	content, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}

	if _, format, err := image.DecodeConfig(bytes.NewReader(content)); err == nil && format == "gif" {
		return "", errGIF
	}

	picture, _, err := image.Decode(bytes.NewReader(content))
	if err != nil {
		return "", fmt.Errorf(
			"%s is 1 MB or more, and PMT cannot read it to make it smaller: %w", file, err,
		)
	}

	opaque, ok := picture.(interface{ Opaque() bool })
	transparent := !ok || !opaque.Opaque()
	if content, err = encodePicture(picture, transparent); err != nil {
		return "", fmt.Errorf("%s: %w", file, err)
	}

	folder, err := os.MkdirTemp(dir, "picture-")
	if err != nil {
		return "", err
	}

	ext := ".jpg"
	if transparent {
		ext = ".png"
	}

	name := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	smaller := filepath.Join(folder, name+ext)

	return smaller, os.WriteFile(smaller, content, 0o644)
}

func encodePicture(picture image.Image, transparent bool) ([]byte, error) {
	for smaller := picture; ; smaller = texture.Shrink(smaller, shrinkFactor) {
		var buf bytes.Buffer
		var err error
		if transparent {
			err = (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buf, smaller)
		} else {
			err = jpeg.Encode(&buf, smaller, &jpeg.Options{Quality: jpegQuality})
		}

		if err != nil {
			return nil, err
		}

		if buf.Len() < pictureBytes {
			return buf.Bytes(), nil
		}

		if min(smaller.Bounds().Dx(), smaller.Bounds().Dy()) <= 1 {
			return nil, errors.New("the picture cannot be made smaller than 1 MB")
		}
	}
}
