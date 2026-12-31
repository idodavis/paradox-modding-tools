package publish

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/texture"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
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

	urls = append(urls, videoURL)

	return s.writeFile(files.Join(dir, videosFile), strings.Join(urls, "\n")+"\n")
}

// RemoveVideo returns the edit that removes a video from a listing's gallery. An image is a file of
// its own, which is removed by deleting it.
func (s *Service) RemoveVideo(modID, listingKey, videoURL string) (workspace.FileEdit, error) {
	_, mod, err := s.findMod(modID)
	if err != nil {
		return workspace.FileEdit{}, err
	}

	file := files.Join(resolveListingFolder(mod.Folder, listingKey), videosFile)
	text, err := files.ReadText(file)
	if err != nil {
		return workspace.FileEdit{}, err
	}

	source := text.Text
	urls := slices.DeleteFunc(strings.Fields(source), func(listed string) bool {
		return listed == videoURL
	})
	edits := []jomini.Edit{
		{Span: jomini.Span{End: len(source)}, Text: strings.Join(urls, "\n") + "\n"},
	}

	return workspace.MakeFileEdit(
		file, source, workspace.ToEdits(source, jomini.NewLines(source), edits),
	), nil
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
		return s.addPreviews(dir, listing.WorkshopID, answer.Steam.Previews)
	})
}

func (s *Service) addPreviews(dir, workshopID string, steamPreviews []Preview) error {
	current, err := listPreviews(dir)
	if err != nil {
		return err
	}

	imported := make(map[string]string)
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
			imported[toPreviewLabel(preview)], err = s.fetchPicture(dir, preview)
		}

		if err != nil {
			return err
		}
	}

	if len(imported) == 0 {
		return nil
	}

	pictures := slices.DeleteFunc(slices.Clone(steamPreviews), func(preview Preview) bool {
		return preview.Kind != previewImage
	})
	cacheFolder := s.Workspace.Config.Folders.Cache
	if len(imported) == len(pictures) {
		writeGallery(cacheFolder, workshopID, sentGallery{SentAt: time.Now(), Hashes: imported})
	} else {
		changeGallery(cacheFolder, workshopID, imported)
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

// fetchPicture writes one of Steam's pictures into the gallery and returns its hash.
func (s *Service) fetchPicture(dir string, preview Preview) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	content, err := s.Fetch.Fetch(ctx, preview.URL, nil)
	if err != nil {
		return "", err
	}

	name := filepath.Base(preview.Path)
	if !slices.Contains(game.PictureExtensions, strings.ToLower(filepath.Ext(name))) {
		name += cmp.Or(contentExtensions[http.DetectContentType(content)], ".png")
	}

	err = s.writePicture(dir, path.Join(previewsFolder, name), content)

	return files.HashContent(content), err
}

const (
	pictureBytes = 1 << 20
	shrinkFactor = 0.8
	jpegQuality  = 90
)

// sentGallery is the pictures of an item that Steam has, as far as PMT knows on this computer. Its
// zero value is of an item PMT knows none of.
type sentGallery struct {
	// SentAt is when the hashes were right. A later change on Steam makes them unknown.
	SentAt time.Time `json:"sentAt"`

	// Hashes are of the pictures' files, by label, and "" for one that Steam may have or not.
	Hashes map[string]string `json:"hashes"`
}

func resolveGalleryPath(cacheFolder, workshopID string) string {
	return filepath.Join(cacheFolder, "gallery-"+workshopID+".json")
}

func loadGallery(cacheFolder, workshopID string) sentGallery {
	// A record that cannot be read counts as none.
	gallery, _ := app.ReadJSON[sentGallery](resolveGalleryPath(cacheFolder, workshopID))

	return gallery
}

func writeGallery(cacheFolder, workshopID string, gallery sentGallery) {
	// An upload without the record sends every picture, so nothing is lost where this fails.
	_ = app.WriteJSON(resolveGalleryPath(cacheFolder, workshopID), gallery)
}

// changeGallery changes some hashes of an item's record, if it has one. Its time stays, since that
// holds for the other pictures.
func changeGallery(cacheFolder, workshopID string, hashes map[string]string) {
	gallery := loadGallery(cacheFolder, workshopID)
	if gallery.Hashes == nil {
		return
	}

	maps.Copy(gallery.Hashes, hashes)
	writeGallery(cacheFolder, workshopID, gallery)
}

// hashPictures returns the hash of each gallery picture's file, by its label.
func hashPictures(previews []Preview) (map[string]string, error) {
	hashes := make(map[string]string)
	for _, preview := range previews {
		if preview.Kind != previewImage {
			continue
		}

		content, err := os.ReadFile(preview.Path)
		if err != nil {
			return nil, err
		}

		hashes[toPreviewLabel(preview)] = files.HashContent(content)
	}

	return hashes, nil
}

// listReplaced returns the labels of the gallery pictures that Steam has another file for.
func listReplaced(gallery sentGallery, previews []Preview) ([]string, error) {
	hashes, err := hashPictures(previews)
	if err != nil {
		return nil, err
	}

	var replaced []string
	for _, preview := range previews {
		label := toPreviewLabel(preview)
		if last, ok := gallery.Hashes[label]; ok && last != hashes[label] {
			replaced = append(replaced, label)
		}
	}

	return replaced, nil
}

// resolvePictures returns a listing whose pictures fit under Steam's 1 MB limit, writing smaller
// copies into dir when needed. It fails if an oversized picture is unreadable or cannot shrink
// below 1 MB.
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
