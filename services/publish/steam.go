package publish

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Progress reports one step of a Steam Workshop upload.
type Progress struct {
	Step  UploadStep `json:"step"`
	Done  int64      `json:"done"`
	Total int64      `json:"total"`

	// Missing are the Workshop ids of the mods that a collection still lacks, during UploadMods.
	Missing []string `json:"missing,omitempty"`
}

// UploadStep is what an upload is at, in the words the user reads.
type UploadStep string

// The steps of an upload, in their order. A mod's has UploadSending, and a collection's UploadMods.
const (
	UploadPreparing UploadStep = "Preparing the upload"
	UploadSending   UploadStep = "Sending files to Steam"
	UploadMods      UploadStep = "Updating the collection's mods"
	UploadSaving    UploadStep = "Saving the page and note"
	UploadFinishing UploadStep = "Finishing"
)

// Client is a connection to the game's own copy of Steam's shared library.
type Client struct {
	// ugc is Steam's Workshop interface, and utils is its utilities interface.
	ugc   uintptr
	utils uintptr

	appID int
}

const (
	resultOK           = 1
	resultNotFound     = 9
	modFileType        = 0
	collectionFileType = 2
	imagePreviewType   = 0
	videoPreviewType   = 1

	// invalidHandle and invalidPending are what Steam returns when it could not create a handle or
	// start a request.
	invalidHandle  = math.MaxUint64
	invalidPending = 0

	pollInterval    = 100 * time.Millisecond
	downloadTimeout = 10 * time.Minute
	watchLink       = "https://www.youtube.com/watch?v="
)

// The call results Steam fills in: callback ids, sizes and the offsets of the fields read. Offsets
// after an 8-byte field follow the packing.
const (
	resultCode = 0

	// CreateItemResult_t.
	createItemResultID        = 3403
	createItemResultBytes     = 2*packBytes + 8
	createItemResultFile      = packBytes
	createItemResultAgreement = packBytes + 8

	// SubmitItemUpdateResult_t.
	submitItemUpdateResultID        = 3404
	submitItemUpdateResultBytes     = 16
	submitItemUpdateResultAgreement = 4

	// AddUGCDependencyResult_t and RemoveUGCDependencyResult_t.
	addDependencyResultID    = 3412
	removeDependencyResultID = 3413
	dependencyResultBytes    = packBytes + 16

	// AddAppDependencyResult_t and RemoveAppDependencyResult_t.
	addAppDependencyResultID    = 3414
	removeAppDependencyResultID = 3415
	appDependencyResultBytes    = 2*packBytes + 8

	// GetAppDependenciesResult_t. It has room for 32 app ids, and its total may exceed its count.
	appDependenciesResultID    = 3416
	appDependenciesResultBytes = packBytes + 144
	appDependenciesResultApps  = packBytes + 8
	appDependenciesResultCount = packBytes + 136
	appDependenciesResultTotal = packBytes + 140
	appDependenciesMax         = 32

	// SteamUGCQueryCompleted_t.
	queryCompletedID    = 3401
	queryCompletedBytes = 280
)

// The size of Steam's SteamUGCDetails_t, with room to spare, and its offsets.
const (
	detailsBytes       = 10 << 10
	detailsResult      = 8
	detailsType        = 12
	detailsApp         = 20
	detailsTitle       = 24
	detailsTitleBytes  = 129
	detailsDescription = 153
	detailsDescBytes   = 8000
	detailsOwner       = (detailsDescription + detailsDescBytes + packBytes - 1) / packBytes * packBytes
	detailsUpdated     = detailsOwner + 12
	detailsVisibility  = detailsOwner + 20
	detailsTags        = detailsOwner + 27
	detailsTagsBytes   = 1025
	detailsFile        = (detailsTags + detailsTagsBytes + packBytes - 1) / packBytes * packBytes
	detailsChildren    = detailsFile + 2*8 + 260 + 2*4 + 256 + 3*4
)

var (
	errAgreement = errors.New("the Steam user has not accepted the Workshop's legal agreement yet")

	// visibilities are in the order of Steam's numbers for them.
	visibilities = []string{"public", "friends", "private", "unlisted"}

	// updateSteps maps Steam's update statuses to upload steps. Status 0 is no job, and in the next
	// two Steam reads what it is given.
	updateSteps = []UploadStep{
		"", UploadSending, UploadSending, UploadSending, UploadSending, UploadSaving,
	}
)

var api struct {
	ugcInterface        func() uintptr
	utilsInterface      func() uintptr
	userInterface       func() uintptr
	isLoggedOn          func(user uintptr) bool
	steamID             func(user uintptr) uint64
	initialize          func() bool
	shutdown            func()
	runCallbacks        func()
	isCompleted         func(utils uintptr, pending uint64, failed *bool) bool
	getResult           func(utils uintptr, pending uint64, result unsafe.Pointer, size, callbackID int32, failed *bool) bool
	createItem          func(ugc uintptr, appID uint32, fileType int32) uint64
	startUpdate         func(ugc uintptr, appID uint32, id uint64) uint64
	setTitle            func(ugc uintptr, update uint64, text string) bool
	setDescription      func(ugc uintptr, update uint64, text string) bool
	setTags             func(ugc uintptr, update uint64, tags unsafe.Pointer) bool
	setContent          func(ugc uintptr, update uint64, dir string) bool
	setPreview          func(ugc uintptr, update uint64, file string) bool
	addPreviewFile      func(ugc uintptr, update uint64, file string, previewType int32) bool
	addPreviewVideo     func(ugc uintptr, update uint64, videoID string) bool
	removePreview       func(ugc uintptr, update uint64, pos uint32) bool
	setVisibility       func(ugc uintptr, update uint64, visibility int32) bool
	submit              func(ugc uintptr, update uint64, note string) uint64
	getProgress         func(ugc uintptr, update uint64, done, total *uint64) int32
	addAppDependency    func(ugc uintptr, id uint64, appID uint32) uint64
	removeAppDependency func(ugc uintptr, id uint64, appID uint32) uint64
	getAppDependencies  func(ugc uintptr, id uint64) uint64
	addDependency       func(ugc uintptr, parent, child uint64) uint64
	removeDependency    func(ugc uintptr, parent, child uint64) uint64
	createQuery         func(ugc uintptr, ids *uint64, count uint32) uint64
	sendQuery           func(ugc uintptr, query uint64) uint64
	getQueryResult      func(ugc uintptr, query uint64, pos uint32, details unsafe.Pointer) bool
	releaseQuery        func(ugc uintptr, query uint64) bool
	setLongDescription  func(ugc uintptr, query uint64, enable bool) bool
	setPreviewsReturned func(ugc uintptr, query uint64, enable bool) bool
	setChildrenReturned func(ugc uintptr, query uint64, enable bool) bool
	countPreviews       func(ugc uintptr, query uint64, pos uint32) uint32
	getPreview          func(
		ugc uintptr, query uint64, pos, preview uint32,
		previewURL *byte, previewURLBytes uint32,
		name *byte, nameBytes uint32, previewType *int32,
	) bool
	getChildren  func(ugc uintptr, query uint64, pos uint32, ids *uint64, count uint32) bool
	downloadItem func(ugc uintptr, id uint64, highPriority bool) bool
	getInstall   func(
		ugc uintptr, id uint64, size *uint64,
		folder *byte, folderBytes uint32, installedAt *uint32,
	) bool
}

var requiredSymbols = map[string]any{
	"SteamAPI_SteamUGC_v016":                              &api.ugcInterface,
	"SteamAPI_SteamUtils_v010":                            &api.utilsInterface,
	"SteamAPI_SteamUser_v021":                             &api.userInterface,
	"SteamAPI_ISteamUser_BLoggedOn":                       &api.isLoggedOn,
	"SteamAPI_ISteamUser_GetSteamID":                      &api.steamID,
	"SteamAPI_Init":                                       &api.initialize,
	"SteamAPI_Shutdown":                                   &api.shutdown,
	"SteamAPI_RunCallbacks":                               &api.runCallbacks,
	"SteamAPI_ISteamUtils_IsAPICallCompleted":             &api.isCompleted,
	"SteamAPI_ISteamUtils_GetAPICallResult":               &api.getResult,
	"SteamAPI_ISteamUGC_CreateItem":                       &api.createItem,
	"SteamAPI_ISteamUGC_StartItemUpdate":                  &api.startUpdate,
	"SteamAPI_ISteamUGC_SetItemTitle":                     &api.setTitle,
	"SteamAPI_ISteamUGC_SetItemDescription":               &api.setDescription,
	"SteamAPI_ISteamUGC_SetItemTags":                      &api.setTags,
	"SteamAPI_ISteamUGC_SetItemContent":                   &api.setContent,
	"SteamAPI_ISteamUGC_SetItemPreview":                   &api.setPreview,
	"SteamAPI_ISteamUGC_AddItemPreviewFile":               &api.addPreviewFile,
	"SteamAPI_ISteamUGC_AddItemPreviewVideo":              &api.addPreviewVideo,
	"SteamAPI_ISteamUGC_RemoveItemPreview":                &api.removePreview,
	"SteamAPI_ISteamUGC_SetItemVisibility":                &api.setVisibility,
	"SteamAPI_ISteamUGC_SubmitItemUpdate":                 &api.submit,
	"SteamAPI_ISteamUGC_GetItemUpdateProgress":            &api.getProgress,
	"SteamAPI_ISteamUGC_AddAppDependency":                 &api.addAppDependency,
	"SteamAPI_ISteamUGC_RemoveAppDependency":              &api.removeAppDependency,
	"SteamAPI_ISteamUGC_CreateQueryUGCDetailsRequest":     &api.createQuery,
	"SteamAPI_ISteamUGC_SendQueryUGCRequest":              &api.sendQuery,
	"SteamAPI_ISteamUGC_GetQueryUGCResult":                &api.getQueryResult,
	"SteamAPI_ISteamUGC_ReleaseQueryUGCRequest":           &api.releaseQuery,
	"SteamAPI_ISteamUGC_SetReturnLongDescription":         &api.setLongDescription,
	"SteamAPI_ISteamUGC_SetReturnAdditionalPreviews":      &api.setPreviewsReturned,
	"SteamAPI_ISteamUGC_GetQueryUGCNumAdditionalPreviews": &api.countPreviews,
	"SteamAPI_ISteamUGC_GetQueryUGCAdditionalPreview":     &api.getPreview,
	"SteamAPI_ISteamUGC_DownloadItem":                     &api.downloadItem,
	"SteamAPI_ISteamUGC_GetItemInstallInfo":               &api.getInstall,
}

// optionalSymbols maps functions older Steam shared libraries may lack; when absent, DLC and
// mod dependencies are left unchanged on upload.
var optionalSymbols = map[string]any{
	"SteamAPI_ISteamUGC_GetAppDependencies":  &api.getAppDependencies,
	"SteamAPI_ISteamUGC_AddDependency":       &api.addDependency,
	"SteamAPI_ISteamUGC_RemoveDependency":    &api.removeDependency,
	"SteamAPI_ISteamUGC_SetReturnChildren":   &api.setChildrenReturned,
	"SteamAPI_ISteamUGC_GetQueryUGCChildren": &api.getChildren,
}

func openSharedLibrary(libraryPath string, appID int) (*Client, error) {
	handle, err := loadSharedLibrary(libraryPath)
	if err != nil {
		return nil, fmt.Errorf("steam's shared library %s did not load: %w", libraryPath, err)
	}

	if err := os.Setenv("SteamAppId", strconv.Itoa(appID)); err != nil {
		return nil, err
	}

	for name, fn := range requiredSymbols {
		if err := lookupSharedFunction(handle, name, fn); err != nil {
			return nil, err
		}
	}

	for name, fn := range optionalSymbols {
		_ = lookupSharedFunction(handle, name, fn)
	}

	if !api.initialize() {
		return nil, errors.New(
			"steam is not running, or no user who owns the game is signed in to it",
		)
	}

	return &Client{ugc: api.ugcInterface(), utils: api.utilsInterface(), appID: appID}, nil
}

func lookupSharedFunction(handle uintptr, name string, fn any) error {
	symbol, err := findSharedSymbol(handle, name)
	if err != nil {
		return fmt.Errorf("steam's shared library has no %s: %w", name, err)
	}

	purego.RegisterFunc(fn, symbol)

	return nil
}

// Close shuts down the Steam API connection.
func (c *Client) Close() {
	api.shutdown()
}

// FetchDetails queries Steam for workshopID's metadata, gallery previews, required items and DLCs.
// A collection has its mods for required items, with their titles, and no DLC.
func (c *Client) FetchDetails(workshopID string, isCollection bool) (Details, error) {
	id, err := toItemID(workshopID)
	if err != nil {
		return Details{}, err
	}

	query, err := c.runQuery([]uint64{id})
	if err != nil {
		return Details{}, err
	}
	defer api.releaseQuery(c.ugc, query)

	raw := make([]byte, detailsBytes)
	if !api.getQueryResult(c.ugc, query, 0, unsafe.Pointer(&raw[0])) {
		return Details{}, fmt.Errorf("steam has no details of the item %s", workshopID)
	}

	if binary.LittleEndian.Uint32(raw[detailsResult:]) == resultNotFound {
		return Details{}, errors.New("steam does not find the item")
	}

	if err := toResultError(raw, detailsResult); err != nil {
		return Details{}, err
	}

	if err := verifyItem(raw, workshopID, c.appID, isCollection); err != nil {
		return Details{}, err
	}

	details := decodeDetails(raw)

	// A contributor added by the owner is not treated as the owner.
	user := api.userInterface()
	details.Owned = user != 0 && binary.LittleEndian.Uint64(raw[detailsOwner:]) == api.steamID(user)
	details.Previews = c.listQueryPreviews(query)
	details.Dependencies = c.listChildren(query, raw)
	if isCollection {
		if details.Dependencies == nil {
			return Details{}, errors.New("steam did not give the collection's mods: try again")
		}

		details.Description = cutLoadOrder(details.Description)
		details.Titles = c.fetchTitles(details.Dependencies)

		return details, nil
	}

	details.DLC, details.DLCCount, err = c.fetchDLC(id)

	return details, err
}

// runQuery asks Steam for the details of Workshop items, and returns the handle to read them by,
// which the caller releases.
func (c *Client) runQuery(ids []uint64) (uint64, error) {
	query := api.createQuery(c.ugc, unsafe.SliceData(ids), uint32(len(ids)))
	if query == invalidHandle {
		return 0, errors.New("steam did not start the query")
	}

	api.setLongDescription(c.ugc, query, true)
	api.setPreviewsReturned(c.ugc, query, true)
	if api.setChildrenReturned != nil {
		api.setChildrenReturned(c.ugc, query, true)
	}

	pending := api.sendQuery(c.ugc, query)
	if _, err := c.fetchResult(pending, queryCompletedID, queryCompletedBytes, nil); err != nil {
		api.releaseQuery(c.ugc, query)

		return 0, err
	}

	return query, nil
}

// FetchRequired returns the titles of the items that a mod's item requires, by their ids. One that
// Steam does not find has none.
func (c *Client) FetchRequired(workshopID string) (map[string]string, error) {
	details, err := c.FetchDetails(workshopID, false)
	if err != nil {
		return nil, err
	}

	return c.fetchTitles(details.Dependencies), nil
}

// CreateItem creates a new Steam Workshop item, a mod or a collection, and returns its id. It
// returns errAgreement alongside the id when the Workshop legal agreement still needs acceptance.
func (c *Client) CreateItem(isCollection bool) (string, error) {
	fileType := int32(modFileType)
	if isCollection {
		fileType = collectionFileType
	}

	pending := api.createItem(c.ugc, uint32(c.appID), fileType)
	result, err := c.fetchOK(pending, createItemResultID, createItemResultBytes, nil)
	if err != nil {
		return "", err
	}

	workshopID := strconv.FormatUint(binary.LittleEndian.Uint64(result[createItemResultFile:]), 10)
	if result[createItemResultAgreement] != 0 {
		return workshopID, errAgreement
	}

	return workshopID, nil
}

// Submit uploads request.UploadFolder and request.Listing to workshopID, reporting upload steps to
// progress.
func (c *Client) Submit(workshopID string, request CopyRequest, progress func(Progress)) error {
	id, err := toItemID(workshopID)
	if err != nil {
		return err
	}

	progress(Progress{Step: UploadPreparing})

	// Steam may not yet answer a query for a newly created item.
	details := Details{Previews: []Preview{}, DLC: []string{}}
	if canChangeDependencies() {
		details.Dependencies = []string{}
	}

	if request.WorkshopID != "" {
		if details, err = c.FetchDetails(workshopID, request.Listing.Collection); err != nil {
			return err
		}

		if !details.Owned {
			return errors.New(
				"the Workshop item belongs to another Steam user, so PMT cannot update it",
			)
		}
	}

	listing := request.Listing
	if listing.Collection {
		// Without a text of the user's own, the one on Steam stays above the new list.
		text := cmp.Or(listing.Description, details.Description)
		listing.Description = addLoadOrder(text, listing.Dependencies)
	}

	update := api.startUpdate(c.ugc, uint32(c.appID), id)
	if update == invalidHandle {
		return errors.New("steam did not start the update")
	}

	err = errors.Join(
		c.setTexts(update, listing),
		c.setVisibility(update, request.Visibility),
		c.setFiles(update, request, details),
	)
	if err != nil {
		return err
	}

	// Steam changes these at once, and the rest only when it is submitted.
	var modsErr error
	if listing.Collection {
		// A mod that Steam refuses keeps back neither the others nor the page.
		modsErr = c.setMods(id, request, details.Dependencies, progress)
	} else {
		progress(Progress{Step: UploadSending})
		if err := c.setDependencies(id, request, details); err != nil {
			return err
		}
	}

	var done, total uint64
	report := func() {
		if status := api.getProgress(c.ugc, update, &done, &total); status > 0 {
			step := updateSteps[min(int(status), len(updateSteps)-1)]
			if listing.Collection {
				step = UploadSaving
			}

			progress(Progress{Step: step, Done: int64(done), Total: int64(total)})
		}
	}

	pending := api.submit(c.ugc, update, listing.Changelog)
	result, err := c.fetchOK(pending, submitItemUpdateResultID, submitItemUpdateResultBytes, report)
	if err == nil && result[submitItemUpdateResultAgreement] != 0 {
		err = errAgreement
	}

	if err := errors.Join(modsErr, err); err != nil {
		return err
	}

	progress(Progress{Step: UploadFinishing, Done: int64(total), Total: int64(total)})

	return nil
}

func (c *Client) listQueryPreviews(query uint64) []Preview {
	previews := []Preview{}
	for pos := range api.countPreviews(c.ugc, query, 0) {
		var previewURL, name [1024]byte
		var previewType int32
		urlBytes, nameBytes := uint32(len(previewURL)), uint32(len(name))
		ok := api.getPreview(
			c.ugc, query, 0, pos, &previewURL[0], urlBytes, &name[0], nameBytes, &previewType,
		)
		if !ok {
			continue
		}

		switch previewType {
		case imagePreviewType:
			previews = append(previews, Preview{
				Kind:     previewImage,
				URL:      toText(previewURL[:]),
				Path:     toText(name[:]),
				Position: pos,
			})

		case videoPreviewType:
			id := toText(previewURL[:])
			previews = append(previews, Preview{
				Kind:     previewVideo,
				URL:      watchLink + id,
				Video:    id,
				Position: pos,
			})
		}
	}

	return previews
}

func (c *Client) listChildren(query uint64, raw []byte) []string {
	if !canChangeDependencies() {
		return nil
	}

	count := binary.LittleEndian.Uint32(raw[detailsChildren:])
	ids := make([]uint64, count)
	if count > 0 && !api.getChildren(c.ugc, query, 0, &ids[0], count) {
		return nil
	}

	children := make([]string, len(ids))
	for pos, id := range ids {
		children[pos] = strconv.FormatUint(id, 10)
	}

	return children
}

func (c *Client) fetchDLC(id uint64) ([]string, int, error) {
	if api.getAppDependencies == nil {
		return nil, 0, nil
	}

	pending := api.getAppDependencies(c.ugc, id)
	result, err := c.fetchOK(pending, appDependenciesResultID, appDependenciesResultBytes, nil)
	if err != nil {
		return nil, 0, err
	}

	count := min(binary.LittleEndian.Uint32(result[appDependenciesResultCount:]), appDependenciesMax)
	dlc := make([]string, count)
	for pos := range dlc {
		appID := binary.LittleEndian.Uint32(result[appDependenciesResultApps+4*pos:])
		dlc[pos] = strconv.FormatUint(uint64(appID), 10)
	}

	total := int(binary.LittleEndian.Uint32(result[appDependenciesResultTotal:]))

	return dlc, max(total, len(dlc)), nil
}

func (c *Client) fetchFolder(workshopID string, updatedAt time.Time) (string, error) {
	id, err := toItemID(workshopID)
	if err != nil {
		return "", err
	}

	if !api.downloadItem(c.ugc, id, true) {
		return "", errors.New("steam refused to download the item")
	}

	folder := make([]byte, 1024)
	deadline := time.Now().Add(downloadTimeout)
	for time.Now().Before(deadline) {
		api.runCallbacks()

		var size uint64
		var installedAt uint32
		installed := api.getInstall(
			c.ugc, id, &size, &folder[0], uint32(len(folder)), &installedAt,
		)
		if installed && int64(installedAt) >= updatedAt.Unix() {
			return toText(folder), nil
		}

		time.Sleep(pollInterval)
	}

	return "", errors.New("steam did not finish downloading the item")
}

func (c *Client) setDependencies(id uint64, request CopyRequest, details Details) error {
	const subject = "the dependency on"
	listing, names := request.Listing, request.Names
	var errs []error
	if details.DLC != nil {
		added, removed := diffDLC(listing.DLC, details)
		errs = append(errs,
			c.applyChanges(removed, subject, names, func(dlc uint64) uint64 {
				return api.removeAppDependency(c.ugc, id, uint32(dlc))
			}, removeAppDependencyResultID, appDependencyResultBytes),
			c.applyChanges(added, subject, names, func(dlc uint64) uint64 {
				return api.addAppDependency(c.ugc, id, uint32(dlc))
			}, addAppDependencyResultID, appDependencyResultBytes),
		)
	}

	if details.Dependencies != nil {
		added, removed := diffRequired(
			listing.Dependencies, details.Dependencies, request.ModWorkshopIDs,
		)
		errs = append(errs,
			c.applyChanges(removed, subject, names, func(child uint64) uint64 {
				return api.removeDependency(c.ugc, id, child)
			}, removeDependencyResultID, dependencyResultBytes),
			c.applyChanges(added, subject, names, func(child uint64) uint64 {
				return api.addDependency(c.ugc, id, child)
			}, addDependencyResultID, dependencyResultBytes),
		)
	}

	return errors.Join(errs...)
}

func (c *Client) applyChanges(
	ids []string, subject string, names map[string]string, change func(id uint64) uint64,
	callbackID, size int32,
) error {
	for _, steamID := range ids {
		number, err := strconv.ParseUint(steamID, 10, 64)
		if err != nil {
			return fmt.Errorf("%q is not a Steam id", steamID)
		}

		if _, err := c.fetchOK(change(number), callbackID, size, nil); err != nil {
			return fmt.Errorf(
				"%s %s was not changed: %w", subject, cmp.Or(names[steamID], steamID), err,
			)
		}
	}

	return nil
}

func (c *Client) setTexts(update uint64, listing Listing) error {
	errs := []error{toError(api.setTitle(c.ugc, update, listing.Title), "title")}
	if listing.Description != "" {
		errs = append(
			errs, toError(api.setDescription(c.ugc, update, listing.Description), "description"),
		)
	}

	tags := toSentTags(listing)
	pointers := make([]*byte, len(tags))
	for pos, tag := range tags {
		var err error
		if pointers[pos], err = syscall.BytePtrFromString(tag); err != nil {
			return fmt.Errorf("the tag %q is not text Steam takes: %w", tag, err)
		}
	}

	// Steam's string array struct holds a pointer to the C strings and their count.
	array := [2]uintptr{uintptr(unsafe.Pointer(unsafe.SliceData(pointers))), uintptr(len(pointers))}
	errs = append(errs, toError(api.setTags(c.ugc, update, unsafe.Pointer(&array)), "tags"))
	runtime.KeepAlive(pointers)

	return errors.Join(errs...)
}

func (c *Client) setVisibility(update uint64, visibility string) error {
	if visibility == "" {
		return nil
	}

	number := slices.Index(visibilities, visibility)

	return toError(api.setVisibility(c.ugc, update, int32(number)), "visibility")
}

// sendsGallery reports whether an upload sends the gallery again, whose pictures Steam only takes
// or removes: it does for a changed one, and where Steam's may have changed since GalleryAt.
func sendsGallery(request CopyRequest, details Details) bool {
	added, removed := diffPreviewLabels(request.Listing.Previews, details.Previews)

	return len(added)+len(removed)+len(request.Replaced) > 0 ||
		details.UpdatedAt.After(request.GalleryAt)
}

func (c *Client) setFiles(update uint64, request CopyRequest, details Details) error {
	listing := request.Listing
	var errs []error
	if !listing.Collection {
		isSet := api.setContent(c.ugc, update, request.UploadFolder)
		errs = append(errs, toError(isSet, "content folder"))
	}

	if listing.Thumbnail != "" {
		errs = append(errs, toError(api.setPreview(c.ugc, update, listing.Thumbnail), "thumbnail"))
	}

	if !sendsGallery(request, details) {
		return errors.Join(errs...)
	}

	for _, preview := range slices.Backward(details.Previews) {
		isRemoved := api.removePreview(c.ugc, update, preview.Position)
		errs = append(errs, toError(isRemoved, "removal of a preview"))
	}

	for _, preview := range listing.Previews {
		if preview.Kind == previewVideo {
			errs = append(
				errs, toError(api.addPreviewVideo(c.ugc, update, toVideoID(preview.URL)), "video"),
			)
		} else {
			errs = append(
				errs, toError(api.addPreviewFile(c.ugc, update, preview.Path, imagePreviewType), "picture"),
			)
		}
	}

	return errors.Join(errs...)
}

func (c *Client) fetchResult(pending uint64, callbackID, size int32, poll func()) ([]byte, error) {
	if pending == invalidPending {
		return nil, errors.New("steam did not start the request")
	}

	for {
		var failed bool
		completed := api.isCompleted(c.utils, pending, &failed)
		if failed {
			return nil, errors.New("steam failed the request")
		}

		if completed {
			break
		}

		api.runCallbacks()
		if poll != nil {
			poll()
		}

		time.Sleep(pollInterval)
	}

	var failed bool
	result := make([]byte, size)
	if !api.getResult(c.utils, pending, unsafe.Pointer(&result[0]), size, callbackID, &failed) || failed {
		return nil, errors.New("steam could not return the result of the request")
	}

	return result, nil
}

func (c *Client) fetchOK(pending uint64, callbackID, size int32, poll func()) ([]byte, error) {
	result, err := c.fetchResult(pending, callbackID, size, poll)
	if err != nil {
		return nil, err
	}

	return result, toResultError(result, resultCode)
}

func toItemID(workshopID string) (uint64, error) {
	id, err := strconv.ParseUint(workshopID, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not a Workshop item's id", workshopID)
	}

	return id, nil
}

func canChangeDependencies() bool {
	return api.setChildrenReturned != nil && api.getChildren != nil &&
		api.addDependency != nil && api.removeDependency != nil
}

// verifyItem fails for an item that is no mod of the game, or no collection where one is asked for,
// whose upload Steam would refuse.
func verifyItem(raw []byte, workshopID string, appID int, isCollection bool) error {
	fileType := binary.LittleEndian.Uint32(raw[detailsType:])
	switch {
	case binary.LittleEndian.Uint32(raw[detailsApp:]) != uint32(appID):
		return fmt.Errorf("workshop item %s is for another game", workshopID)

	case isCollection && fileType != collectionFileType:
		return fmt.Errorf("workshop item %s is a mod, not a collection", workshopID)

	case !isCollection && fileType != modFileType:
		return fmt.Errorf("workshop item %s is a collection, not a mod", workshopID)
	}

	return nil
}

func decodeDetails(raw []byte) Details {
	visibility := int(binary.LittleEndian.Uint32(raw[detailsVisibility:]))
	tags := toText(raw[detailsTags : detailsTags+detailsTagsBytes])
	details := Details{
		Title:       toText(raw[detailsTitle : detailsTitle+detailsTitleBytes]),
		Description: toText(raw[detailsDescription : detailsDescription+detailsDescBytes]),
		UpdatedAt:   time.Unix(int64(binary.LittleEndian.Uint32(raw[detailsUpdated:])), 0),
		Tags:        strings.FieldsFunc(tags, func(char rune) bool { return char == ',' }),
	}
	if visibility < len(visibilities) {
		details.Visibility = visibilities[visibility]
	}

	return details
}

func toText(field []byte) string {
	text, _, _ := bytes.Cut(field, []byte{0})

	return string(text)
}

// diffTags compares tags case-insensitively because Steam preserves each tag's existing casing.
func diffTags(sent, steam []string) (added, removed []string) {
	return listMissing(sent, steam, strings.EqualFold), listMissing(steam, sent, strings.EqualFold)
}

// diffDLC omits removals when Steam returned fewer DLCs than details.DLCCount.
func diffDLC(dlc []string, details Details) (added, removed []string) {
	added, removed = diffLists(dlc, details.DLC)
	if details.DLCCount > len(details.DLC) {
		removed = nil
	}

	return added, removed
}

// diffRequired removes only required Workshop items that belong to mods in the open workspace.
func diffRequired(dependencies []Dependency, steam, modIDs []string) (added, removed []string) {
	added, removed = diffLists(listWorkshopIDs(dependencies), steam)

	own := []string{}
	for _, id := range removed {
		if slices.Contains(modIDs, id) && !slices.Contains(own, id) {
			own = append(own, id)
		}
	}

	return added, own
}

func diffPreviewLabels(previews, steam []Preview) (added, removed []string) {
	return diffLists(listPreviewLabels(previews), listPreviewLabels(steam))
}

func diffLists(first, second []string) (added, removed []string) {
	same := func(entry, other string) bool { return entry == other }

	return listMissing(first, second, same), listMissing(second, first, same)
}

func listMissing(entries, others []string, equal func(entry, other string) bool) []string {
	missing := []string{}
	for _, entry := range entries {
		if !slices.ContainsFunc(others, func(other string) bool { return equal(entry, other) }) {
			missing = append(missing, entry)
		}
	}

	return missing
}

func toError(ok bool, part string) error {
	if ok {
		return nil
	}

	return fmt.Errorf("steam refused the %s", part)
}

func toVideoID(videoURL string) string {
	parsed, err := url.Parse(videoURL)
	if err != nil {
		return videoURL
	}

	if id := parsed.Query().Get("v"); id != "" {
		return id
	}

	if parsed.Host == "youtu.be" {
		return strings.TrimPrefix(parsed.Path, "/")
	}

	return videoURL
}

// refusals are the results, by Steam's number, that its documentation explains for the Workshop's
// calls, in ISteamUGC and steam_api's EResult.
var refusals = map[uint32]string{
	2:  "steam failed the request: try again later",
	3:  "steam has no connection to the internet",
	8:  "steam refused a field of the listing, or a picture that is too small",
	9:  "steam does not find the item on the Workshop, or cannot read a picture or the files",
	10: "steam is busy: try again in a minute",
	15: "steam denied access: the account signed in must own the game and the item",
	16: "steam took too long to answer: try again",
	20: "steam cannot reach the Workshop now: try again later",
	21: "steam is not signed in: sign in and try again",
	24: "steam does not let this account upload now: ask Steam Support why",
	25: "a picture is over 1 MB, or your Steam Cloud storage is full",
	33: "steam is still working on the item: try again in a few minutes",
	44: "steam blocks uploads for some days after a password or email change",
}

func toResultError(result []byte, offset int) error {
	code := binary.LittleEndian.Uint32(result[offset:])
	if code == resultOK {
		return nil
	}

	if refusal, ok := refusals[code]; ok {
		return errors.New(refusal)
	}

	return fmt.Errorf("steam answered with the result code %d", code)
}
