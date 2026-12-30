// Package publish is the service of the Publish page.
//
// It gives the frontend a mod's Workshop listings ([Service.ListListings], [Service.ReadListing],
// [Service.WriteListing], [Service.CreateListing], [Service.ImportListing], [Service.LinkItem]),
// gallery preview management ([Service.AddPreview], [Service.RemovePreview],
// [Service.FetchPreviews]), BBCode and HTML conversion ([Service.ToBBCode], [Service.ToHTML]),
// upload file selection and ignore rules ([Service.ListUpload], [Service.ListIgnoreRules],
// [Service.ReadIgnore], [Service.WriteIgnore], [Service.ExportDescription], [Service.WriteZip]),
// Steam Workshop comparisons ([Service.CompareUpload], [Service.FetchItem], [Service.CompareFile]),
// change-note drafts, DLCs and Workshop tags ([Service.ListChangeNotes], [Service.ListDLC],
// [Service.ListTags]), Steam readiness ([Service.DescribeSteam]), and mod uploading
// ([Service.Publish]).
//
// Uploading and querying Steam run in a second copy of PMT ([ServePublish]) that loads the game's
// own Steam shared library. Upload steps emit [EventProgress], and listing edits emit
// [EventListingChanged]. Leftover temporary upload staging folders in the cache are cleaned in the
// background on startup.
package publish

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sync/singleflight"

	"paradox-modding-tools/internal/fetch"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/services/git"
	"paradox-modding-tools/services/workspace"
)

// Events sent by the publish service.
const (
	EventProgress       = "publish:progress"
	EventListingChanged = "publish:listing-changed"
)

const (
	snapshotPrefix = "snapshot-"
	copyPrefix     = "copy-"
	picturesPrefix = "pictures-"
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

func init() {
	application.RegisterEvent[Progress](EventProgress)
	application.RegisterEvent[string](EventListingChanged)
}

// Service manages mod Workshop listings, Steam comparisons and Workshop uploads.
type Service struct {
	Workspace *workspace.Service
	Git       *git.Service
	Fetch     *fetch.Client

	flight singleflight.Group

	mu         sync.Mutex
	answers    map[string]Comparison
	hashes     map[string]string
	lines      map[string]Difference
	tagFetches map[int]bool
}

// ServePublish runs a second-copy Steam Workshop command when args holds one of its flags,
// reporting true when a command was served and returning any encoded error for main to exit with.
func ServePublish(args []string) (served bool, err error) {
	for flag, work := range copyWork {
		if slices.Contains(args, flag) {
			return true, runCopy(work)
		}
	}

	return false, nil
}

// ServiceStartup removes leftover upload staging folders from the cache in the background.
func (s *Service) ServiceStartup(context.Context, application.ServiceOptions) error {
	cacheFolder := s.Workspace.Config.Folders.Cache
	children, _ := os.ReadDir(cacheFolder)
	go func() {
		for _, child := range children {
			name := child.Name()
			if strings.HasPrefix(name, copyPrefix) || strings.HasPrefix(name, picturesPrefix) {
				_ = removeCacheFolder(cacheFolder, filepath.Join(cacheFolder, name))
			}
		}
	}()

	return nil
}

func (s *Service) fetchClient() *fetch.Client {
	if s.Fetch != nil {
		return s.Fetch
	}

	return fetch.New("")
}

func (s *Service) findMod(modID string) (*workspace.Workspace, workspace.Mod, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, workspace.Mod{}, err
	}

	mod, ok := s.Workspace.LookupMod(modID)
	if !ok {
		return nil, workspace.Mod{}, fmt.Errorf("the mod %s is not in the open workspace", modID)
	}

	return ws, mod, nil
}

func verifyChoice(text string, choices []string, kind string) error {
	if slices.Contains(choices, text) {
		return nil
	}

	return fmt.Errorf("%q is not a %s: use %s", text, kind, strings.Join(choices, " or "))
}

func (s *Service) changeListing(modID, listingKey string, change func(dir string) error) error {
	_, mod, err := s.findMod(modID)
	if err != nil {
		return err
	}

	dir, err := findListingFolder(mod.Folder, listingKey)
	if err != nil {
		return err
	}

	if err := change(dir); err != nil {
		return err
	}

	application.Get().Event.Emit(EventListingChanged, modID)

	return nil
}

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

	content, err := s.fetchClient().Fetch(ctx, preview.URL, nil)
	if err != nil {
		return err
	}

	name := filepath.Base(preview.Path)
	if !slices.Contains(game.PictureExtensions, strings.ToLower(filepath.Ext(name))) {
		name += cmp.Or(contentExtensions[http.DetectContentType(content)], ".png")
	}

	return s.writePicture(dir, path.Join(previewsFolder, name), content)
}

// DescribeSteam returns "" when Steam is running and online for the open workspace's game, or a
// plain-English reason why uploading is unavailable.
func (s *Service) DescribeSteam() string {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return err.Error()
	}

	request, err := s.buildCopyRequest(ws)
	if err != nil {
		return err.Error()
	}

	if err := startCopy(context.Background(), statusFlag, request, nil); err != nil {
		return err.Error()
	}

	return ""
}

// Publish uploads modID's listing to the Steam Workshop, creating the item when none is linked and
// emitting [EventProgress].
func (s *Service) Publish(
	ctx context.Context, modID, listingKey, visibility string,
) error {
	if visibility != "" {
		if err := verifyChoice(visibility, visibilities, "visibility"); err != nil {
			return err
		}
	}

	ws, mod, listing, err := s.findListing(modID, listingKey)
	if err != nil {
		return err
	}

	src, err := s.openArchive(ws, mod, listing)
	if err != nil {
		return err
	}
	defer func() { _ = src.close() }()

	upload, _, err := s.buildUpload(mod, src)
	if err != nil {
		return err
	}

	request, err := s.buildCopyRequest(ws)
	if err != nil {
		return err
	}

	cacheFolder := s.Workspace.Config.Folders.Cache
	picturesFolder, err := os.MkdirTemp(cacheFolder, picturesPrefix)
	if err != nil {
		return err
	}
	defer func() { _ = removeCacheFolder(cacheFolder, picturesFolder) }()

	if listing, err = resolvePictures(picturesFolder, listing); err != nil {
		return err
	}

	if request.UploadFolder, err = copyUploadFiles(cacheFolder, src, upload.Files); err != nil {
		return err
	}
	defer func() { _ = removeCacheFolder(cacheFolder, request.UploadFolder) }()

	request.WorkshopID = listing.WorkshopID
	request.Listing = listing
	request.Visibility = visibility
	request.ModWorkshopIDs = slices.Collect(maps.Keys(s.listModTitles()))

	pmt := application.Get()
	var linkErr error
	err = startCopy(ctx, publishFlag, request, func(line string) {
		var step Progress
		if _, parseErr := strconv.ParseUint(line, 10, 64); parseErr == nil {
			linkErr = s.LinkItem(modID, listingKey, line)
		} else if json.Unmarshal([]byte(line), &step) == nil {
			pmt.Event.Emit(EventProgress, step)
		}
	})

	s.removeAnswer(listing.WorkshopID)
	if err != nil && ctx.Err() != nil {
		err = errors.New("the upload was stopped: Steam may already have applied part of it")
	}

	return errors.Join(err, linkErr)
}

func (s *Service) listModTitles() map[string]string {
	titles := make(map[string]string)
	for _, mod := range s.Workspace.ListMods() {
		if workshopID := mod.ResolveWorkshopID(); workshopID != "" {
			titles[workshopID] = mod.Descriptor.Name
		}
	}

	return titles
}

func (s *Service) buildCopyRequest(ws *workspace.Workspace) (CopyRequest, error) {
	sharedLib, ok := lookupSteamSharedLibrary(ws.Game)
	if !ok {
		return CopyRequest{}, fmt.Errorf("%s has no Steam shared library for this system", ws.Game.Name)
	}

	return CopyRequest{
		AppID:       ws.Game.SteamAppID,
		LibraryPath: files.Join(ws.InstallPath, sharedLib),
	}, nil
}

func copyUploadFiles(
	cacheFolder string, src uploadArchive, list []files.File,
) (string, error) {
	dir, err := os.MkdirTemp(cacheFolder, copyPrefix)
	if err != nil {
		return "", err
	}

	for _, file := range list {
		target := files.Join(dir, file.RelativePath)
		if err := copySingleFile(src, file.RelativePath, target); err != nil {
			return "", errors.Join(err, removeCacheFolder(cacheFolder, dir))
		}
	}

	return dir, nil
}

func copySingleFile(src uploadArchive, rel, target string) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}

	content, err := src.open(rel)
	if err != nil {
		return err
	}
	defer func() { _ = content.Close() }()

	file, err := os.Create(target)
	if err != nil {
		return err
	}

	_, err = io.Copy(file, content)

	return errors.Join(err, file.Close())
}

func removeCacheFolder(cacheFolder, dir string) error {
	if !files.IsUnder(cacheFolder, dir) {
		return fmt.Errorf("%s is not in PMT's cache folder, so it is not deleted", dir)
	}

	return os.RemoveAll(dir)
}
