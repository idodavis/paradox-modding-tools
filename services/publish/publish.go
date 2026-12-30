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
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sync/singleflight"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/fetch"
	"paradox-modding-tools/internal/files"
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

func (s *Service) findMod(modID string) (*workspace.Workspace, workspace.Mod, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, workspace.Mod{}, err
	}

	mod, err := s.Workspace.LookupMod(modID)

	return ws, mod, err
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
	libraryPath := ws.Game.SteamSharedLibraryPath(ws.InstallPath)
	if libraryPath == "" {
		return CopyRequest{}, fmt.Errorf("%s has no Steam shared library for this system", ws.Game.Name)
	}

	return CopyRequest{
		AppID:       ws.Game.SteamAppID,
		LibraryPath: libraryPath,
	}, nil
}

func copyUploadFiles(
	cacheFolder string, src uploadArchive, list []game.File,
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
