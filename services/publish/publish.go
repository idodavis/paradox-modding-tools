// Package publish is the service of the Publish page.
//
// It gives the frontend the Workshop listings of a mod, and the one of the workspace's collection
// for [CollectionID] in place of a mod's id ([Service.ListListings], [Service.ReadListing],
// [Service.WriteListing], [Service.CreateListing], [Service.ImportListing], [Service.LinkItem]),
// gallery preview management ([Service.AddPreview], [Service.RemoveVideo],
// [Service.FetchPreviews]), BBCode and HTML conversion ([Service.ToBBCode], [Service.ToHTML]),
// upload file selection and ignore rules ([Service.ListUpload], [Service.ReadIgnore],
// [Service.WriteIgnore], [Service.ExportDescription], [Service.WriteZip]),
// Steam Workshop comparisons ([Service.CompareUpload], [Service.FetchItem], [Service.CompareFile]),
// change-note drafts, DLCs and Workshop tags ([Service.ListChangeNotes], [Service.ListDLC],
// [Service.ListTags]), the item of a mod that another needs ([Service.FindRequired]), Steam itself
// ([Service.DescribeSteam], [Service.HasSteam]), and uploading ([Service.Publish],
// [Service.StopUpload], [Service.ListUploadSteps]).
//
// Uploading and querying Steam run in a second copy of PMT ([ServePublish]) that loads the game's
// own Steam shared library. An upload is a job of kind [app.JobUpload], and listing edits and
// uploads emit [EventListingChanged]. Leftover temporary upload staging folders in the cache are
// cleaned in the background on startup.
package publish

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sync/singleflight"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/fetch"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/git"
	"paradox-modding-tools/services/workspace"
)

// EventListingChanged is sent when a listing was edited or uploaded. It carries the mod's id, or
// [CollectionID].
const EventListingChanged = "publish:listing-changed"

const (
	snapshotPrefix = "snapshot-"
	copyPrefix     = "copy-"
	picturesPrefix = "pictures-"
)

func init() {
	application.RegisterEvent[string](EventListingChanged)
}

// Service manages mod Workshop listings, Steam comparisons and Workshop uploads.
type Service struct {
	Workspace *workspace.Service
	Git       *git.Service
	Fetch     *fetch.Client
	Jobs      *app.Jobs

	flight singleflight.Group

	mu         sync.Mutex
	stopUpload func() string // guarded by mu, nil while no upload runs
	isUploaded bool          // guarded by mu, true once an upload went through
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

	var mod workspace.Mod
	if modID == CollectionID {
		mod, err = s.findCollection(ws)
	} else {
		mod, err = workspace.LookupMod(s.Workspace.ListModsOf(ws), modID)
	}

	return ws, mod, err
}

func verifyChoice(text string, choices []string, kind string) error {
	if slices.Contains(choices, text) {
		return nil
	}

	return fmt.Errorf("%q is not a %s: use %s", text, kind, strings.Join(choices, " or "))
}

func (s *Service) changeListing(modID, listingKey string, change func(dir string) error) error {
	if err := s.recordFolder(modID); err != nil {
		return err
	}

	_, mod, err := s.findMod(modID)
	if err != nil {
		return err
	}

	dir, err := findListingFolder(mod, listingKey)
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

// Publish uploads modID's listing to the Steam Workshop, creating the item when none is linked. It
// is a job whose id is "workspace:mod:listing key", and goes on when another workspace opens. While
// one upload runs, a second is refused. It returns false for an upload that [Service.StopUpload]
// stopped.
func (s *Service) Publish(
	ctx context.Context, modID, listingKey, visibility string,
) (bool, error) {
	if visibility != "" {
		if err := verifyChoice(visibility, visibilities, "visibility"); err != nil {
			return false, err
		}
	}

	if err := s.recordFolder(modID); err != nil {
		return false, err
	}

	ws, mod, listing, err := s.findListing(modID, listingKey)
	if err != nil {
		return false, err
	}

	if len(listing.Obstacles) > 0 {
		return false, errors.New(strings.Join(listing.Obstacles, "\n"))
	}

	request, err := s.buildUploadRequest(ws, listing, visibility)
	if err != nil {
		return false, err
	}

	ctx, stop := context.WithCancel(ctx)
	defer stop()

	var stopped string
	ended := make(chan struct{})

	s.mu.Lock()
	if s.stopUpload != nil {
		s.mu.Unlock()

		return false, errors.New("another listing is uploading: this one can start when it ends")
	}

	s.stopUpload = func() string {
		stop()
		<-ended

		return stopped
	}
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.stopUpload = nil
		s.mu.Unlock()
		close(ended)
	}()

	step := UploadPreparing
	var missing []string
	err = s.Jobs.Run(app.Job{
		ID:    strings.Join([]string{ws.ID, modID, listingKey}, ":"),
		Kind:  app.JobUpload,
		Title: strings.TrimSpace(listing.Title + " " + listing.Version),
	}, func(report func(step string, percent int)) error {
		err := s.upload(ctx, ws, mod, request, func(progress Progress) {
			step = progress.Step
			if step == UploadMods {
				missing = progress.Missing
			}

			percent := -1
			if progress.Total > 0 {
				percent = int(100 * progress.Done / progress.Total)
			}

			report(string(step), percent)
		})
		if err != nil && len(missing) > 0 {
			err = fmt.Errorf("%w\n%s", err, describeMissing(missing, request.Names))
		}

		return err
	})

	s.removeAnswer(listing.WorkshopID)
	application.Get().Event.Emit(EventListingChanged, modID)

	if !errors.Is(err, context.Canceled) {
		return err == nil, err
	}

	stopped = "Nothing was sent."
	if step != UploadPreparing {
		stopped = strings.TrimSpace("Steam may already have applied part of it. " +
			describeMissing(missing, request.Names))
	}

	return false, nil
}

func (s *Service) buildUploadRequest(
	ws *workspace.Workspace, listing Listing, visibility string,
) (CopyRequest, error) {
	gallery := loadGallery(s.Workspace.Config.Folders.Cache, listing.WorkshopID)
	replaced, err := listReplaced(gallery, listing.Previews)
	if err != nil {
		return CopyRequest{}, err
	}

	request, err := s.buildCopyRequest(ws)
	if err != nil {
		return CopyRequest{}, err
	}

	request.Replaced = replaced
	request.GalleryAt = gallery.SentAt
	request.Names = s.listSteamNames(ws)
	request.WorkshopID = listing.WorkshopID
	request.Listing = listing
	request.Visibility = visibility
	request.ModWorkshopIDs = s.listRemovable(ws)

	return request, nil
}

// StopUpload stops the running upload and waits for its end, which for a new item comes once its id
// is written. It returns what the user should know of it, or "" where nothing was stopped.
func (s *Service) StopUpload() string {
	s.mu.Lock()
	stop := s.stopUpload
	s.mu.Unlock()

	if stop == nil {
		return ""
	}

	return stop()
}

// ListUploadSteps returns the steps of an upload of modID's listing in their order.
func (s *Service) ListUploadSteps(modID string) []UploadStep {
	if modID == CollectionID {
		return []UploadStep{UploadPreparing, UploadMods, UploadSaving, UploadFinishing}
	}

	return []UploadStep{UploadPreparing, UploadSending, UploadSaving, UploadFinishing}
}

func (s *Service) upload(
	ctx context.Context, ws *workspace.Workspace, mod workspace.Mod, request CopyRequest,
	report func(progress Progress),
) error {
	report(Progress{Step: UploadPreparing})

	src, upload, err := s.openUpload(ws, mod, request.Listing)
	if err != nil {
		return err
	}
	defer func() { _ = src.close() }()

	hashes, err := hashPictures(request.Listing.Previews)
	if err != nil {
		return err
	}

	cacheFolder := s.Workspace.Config.Folders.Cache
	picturesFolder, err := os.MkdirTemp(cacheFolder, picturesPrefix)
	if err != nil {
		return err
	}
	defer func() { _ = removeCacheFolder(cacheFolder, picturesFolder) }()

	if request.Listing, err = resolvePictures(picturesFolder, request.Listing); err != nil {
		return err
	}

	if !request.Listing.Collection {
		request.UploadFolder, err = copyUploadFiles(ctx, cacheFolder, src, upload.Files)
		if err != nil {
			return err
		}
		defer func() { _ = removeCacheFolder(cacheFolder, request.UploadFolder) }()
	}

	var linkErr error
	workshopID := request.WorkshopID
	err = startCopy(ctx, publishFlag, request, func(line string) {
		if _, parseErr := strconv.ParseUint(line, 10, 64); parseErr == nil {
			workshopID = line
			if err := s.writeWorkshopID(ws, mod, request.Listing.Key, line); err != nil {
				linkErr = fmt.Errorf("link the listing to its new Workshop item %s yourself: %w", line, err)
			}

			return
		}

		var progress Progress
		if json.Unmarshal([]byte(line), &progress) != nil {
			return
		}

		// From here on Steam may have the old picture or the new one, however the upload ends.
		if progress.Step != UploadPreparing && len(request.Replaced) > 0 {
			unknown := make(map[string]string)
			for _, label := range request.Replaced {
				unknown[label] = ""
			}

			changeGallery(cacheFolder, workshopID, unknown)
			request.Replaced = nil
		}

		report(progress)
	})
	if err != nil && ctx.Err() != nil {
		// A stopped job goes, and would take the id of an item that is not linked with it.
		return cmp.Or(linkErr, ctx.Err())
	}

	if err == nil {
		writeGallery(cacheFolder, workshopID, sentGallery{SentAt: time.Now(), Hashes: hashes})
		s.mu.Lock()
		s.isUploaded = true
		s.mu.Unlock()
	}

	return errors.Join(err, linkErr)
}

// HasSteam reports whether the Steam app is on this computer, to open a Workshop item in it.
func (s *Service) HasSteam() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	// An upload needs Steam, which may stand in a folder of the user's own.
	return s.isUploaded || game.HasSteam()
}

// listRemovable returns the Workshop ids of a workspace's mods that an upload may take out of the
// required items. One that only the folder of Steam's copy gives may have been put in on Steam.
func (s *Service) listRemovable(ws *workspace.Workspace) []string {
	workshopIDs := []string{}
	for _, mod := range s.Workspace.ListModsOf(ws) {
		if workshopID := cmp.Or(mod.WorkshopID, mod.Descriptor.WorkshopID); workshopID != "" {
			workshopIDs = append(workshopIDs, workshopID)
		}
	}

	return workshopIDs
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
	ctx context.Context, cacheFolder string, src uploadArchive, list []game.File,
) (string, error) {
	dir, err := os.MkdirTemp(cacheFolder, copyPrefix)
	if err != nil {
		return "", err
	}

	for _, file := range list {
		err := ctx.Err()
		if err == nil {
			err = copySingleFile(src, file.RelativePath, files.Join(dir, file.RelativePath))
		}

		if err != nil {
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
