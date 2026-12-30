package publish

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // decodes a GIF's header, so a GIF is told from a picture PMT cannot read
	"image/jpeg"
	"image/png"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/texture"
)

var (
	previewKinds      = []string{previewImage, previewVideo}
	contentExtensions = map[string]string{
		"image/png":  ".png",
		"image/jpeg": ".jpg",
		"image/gif":  ".gif",
		"image/webp": ".webp",
	}
)

// AddPreview adds an image or video preview to a listing's gallery.
func (s *Service) AddPreview(modID, listingKey string, preview Preview) error {
	if err := verifyChoice(preview.Kind, previewKinds, "kind of preview"); err != nil {
		return err
	}

	return s.changeListing(modID, listingKey, func(dir string) error {
		if preview.Kind == previewImage {
			content, err := os.ReadFile(preview.Path)
			if err != nil {
				return err
			}

			rel := path.Join(previewsFolder, filepath.Base(preview.Path))

			return s.writePicture(dir, rel, content)
		}

		return s.addVideo(dir, preview.URL)
	})
}

func (s *Service) writePicture(dir, rel string, content []byte) error {
	target := files.Join(dir, rel)
	if _, err := os.Stat(target); err == nil {
		return fmt.Errorf("the listing has %s already", rel)
	}

	return s.Workspace.WriteBytes(target, content)
}

func (s *Service) addVideo(dir, videoURL string) error {
	urls, err := listVideos(dir)
	if err != nil {
		return err
	}

	if slices.Contains(urls, videoURL) {
		return fmt.Errorf("the listing has the video %s already", videoURL)
	}

	return s.writeVideos(dir, append(urls, videoURL))
}

// RemovePreview removes an image or video preview from a listing's gallery.
func (s *Service) RemovePreview(modID, listingKey string, preview Preview) error {
	if err := verifyChoice(preview.Kind, previewKinds, "kind of preview"); err != nil {
		return err
	}

	return s.changeListing(modID, listingKey, func(dir string) error {
		if preview.Kind == previewImage {
			return s.deletePicture(dir, preview.Path)
		}

		urls, err := listVideos(dir)
		if err != nil {
			return err
		}

		if !slices.Contains(urls, preview.URL) {
			return fmt.Errorf("the listing has no video %s", preview.URL)
		}

		filtered := slices.DeleteFunc(urls, func(listed string) bool {
			return listed == preview.URL
		})

		return s.writeVideos(dir, filtered)
	})
}

func (s *Service) deletePicture(dir, picture string) error {
	if !files.IsUnder(files.Join(dir, previewsFolder), picture) {
		return fmt.Errorf("%s is not in the listing's previews folder", picture)
	}

	if _, err := os.Stat(picture); err != nil {
		return err
	}

	_, err := s.Workspace.Delete(picture)

	return err
}

func (s *Service) writeVideos(dir string, urls []string) error {
	return s.writeFile(files.Join(dir, videosFile), strings.Join(urls, "\n")+"\n")
}

// FetchPreviews imports any gallery previews present on the listing's Steam Workshop item that are
// missing locally.
func (s *Service) FetchPreviews(modID, listingKey string) error {
	ws, _, listing, err := s.findListing(modID, listingKey)
	if err != nil {
		return err
	}

	if listing.WorkshopID == "" {
		return fmt.Errorf("the listing of the mod %s has no Workshop item", modID)
	}

	s.removeAnswer(listing.WorkshopID)
	answer := s.resolveAnswer(ws, listing.WorkshopID)
	if answer.Steam == nil {
		return errors.New(answer.Reason)
	}

	return s.changeListing(modID, listingKey, func(dir string) error {
		return s.addPreviews(dir, answer.Steam.Previews)
	})
}

func (s *Service) addPreviews(dir string, steamPreviews []Preview) error {
	current, err := listPreviews(dir)
	if err != nil {
		return err
	}

	labels := make(map[string]bool, len(current))
	for _, preview := range current {
		labels[toPreviewLabel(preview)] = true
	}

	for _, preview := range steamPreviews {
		if labels[toPreviewLabel(preview)] {
			continue
		}

		if preview.Kind == previewVideo {
			err = s.addVideo(dir, preview.URL)
		} else {
			err = s.fetchPicture(dir, preview)
		}

		if err != nil {
			return err
		}
	}

	return nil
}

func toPreviewLabel(preview Preview) string {
	if preview.Kind == previewVideo {
		return watchLink + toVideoID(preview.URL)
	}

	name := filepath.Base(preview.Path)

	return strings.TrimSuffix(name, filepath.Ext(name))
}

func (s *Service) fetchPicture(dir string, preview Preview) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	content, err := s.Fetch.Fetch(ctx, preview.URL, nil)
	if err != nil {
		return err
	}

	name := filepath.Base(preview.Path)
	if !slices.Contains(game.PictureExtensions, strings.ToLower(filepath.Ext(name))) {
		name += cmp.Or(contentExtensions[http.DetectContentType(content)], ".png")
	}

	return s.writePicture(dir, path.Join(previewsFolder, name), content)
}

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
