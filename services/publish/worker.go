package publish

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/program"
	"paradox-modding-tools/services/app"
)

// CopyRequest holds the request passed on standard input to PMT's second copy for Steam Workshop
// work.
type CopyRequest struct {
	LibraryPath    string    `json:"libraryPath"`
	AppID          int       `json:"appId"`
	UploadFolder   string    `json:"uploadFolder"`
	WorkshopID     string    `json:"workshopId"`
	UpdatedAt      time.Time `json:"updatedAt"`
	Listing        Listing   `json:"listing"`
	Visibility     string    `json:"visibility"`
	ModWorkshopIDs []string  `json:"modWorkshopIds"`

	// Names are of the mods and DLC that the listing may require, by their Steam id.
	Names map[string]string `json:"names"`

	// Replaced are the labels of the pictures Steam has another file for, as it was at GalleryAt.
	Replaced  []string  `json:"replaced"`
	GalleryAt time.Time `json:"galleryAt"`
}

const (
	publishFlag  = "--steam-publish"
	detailsFlag  = "--steam-details"
	requiredFlag = "--steam-required"
	statusFlag   = "--steam-status"
	downloadFlag = "--steam-download"
)

var (
	// copyTurn is full while a copy runs, since one runs at a time.
	copyTurn = make(chan struct{}, 1)

	copyWork = map[string]func(client *Client, request CopyRequest) error{
		publishFlag:  runPublish,
		downloadFlag: runDownload,
		detailsFlag: func(client *Client, request CopyRequest) error {
			details, err := client.FetchDetails(request.WorkshopID, request.Listing.Collection)
			if err != nil {
				return err
			}

			return json.NewEncoder(os.Stdout).Encode(details)
		},
		requiredFlag: func(client *Client, request CopyRequest) error {
			titles, err := client.FetchRequired(request.WorkshopID)
			if err != nil {
				return err
			}

			return json.NewEncoder(os.Stdout).Encode(titles)
		},
		statusFlag: func(*Client, CopyRequest) error {
			if user := api.userInterface(); user == 0 || !api.isLoggedOn(user) {
				return errors.New("steam is running but offline: go online to upload")
			}

			return nil
		},
	}
)

func startCopy(
	ctx context.Context, flag string, request CopyRequest, handle func(line string),
) error {
	select {
	case copyTurn <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-copyTurn }()

	if ctx.Err() != nil {
		return ctx.Err()
	}

	if flag == publishFlag && request.WorkshopID == "" {
		var stop context.CancelFunc
		ctx, handle, stop = holdStop(ctx, handle)
		defer stop()
	}

	executable, err := os.Executable()
	if err != nil {
		return err
	}

	input, err := json.Marshal(request)
	if err != nil {
		return err
	}

	_, err = program.Run(ctx, program.Program{
		Path:  executable,
		Args:  []string{flag},
		Input: input,
		OnOutput: func(line []byte) {
			if handle != nil {
				handle(string(line))
			}
		},
	})
	if exitErr, ok := errors.AsType[*program.ExitError](err); ok {
		return errors.New(cmp.Or(decodeCopyError(exitErr.Text), exitErr.Error()))
	}

	return err
}

// holdStop returns a context that ends with ctx, but only once handle has had the first line. That
// is the id of the item Steam makes, and a copy stopped before it would leave an item nobody knows.
func holdStop(
	ctx context.Context, handle func(line string),
) (context.Context, func(line string), context.CancelFunc) {
	held, stop := context.WithCancel(context.WithoutCancel(ctx))
	release := sync.OnceFunc(func() { context.AfterFunc(ctx, stop) })

	// Steam may never answer.
	context.AfterFunc(ctx, func() { time.AfterFunc(time.Minute, stop) })

	return held, func(line string) {
		handle(line)
		release()
	}, stop
}

func decodeCopyError(output string) string {
	text := strings.TrimSpace(output)
	var errText string
	lastLine := text[strings.LastIndex(text, "\n")+1:]
	if json.Unmarshal([]byte(lastLine), &errText) == nil {
		return errText
	}

	return text
}

func runCopy(work func(client *Client, request CopyRequest) error) error {
	log.SetFlags(0)

	var request CopyRequest
	if err := json.NewDecoder(os.Stdin).Decode(&request); err != nil {
		return encodeCopyError(fmt.Errorf("the request did not arrive: %w", err))
	}

	client, err := openSharedLibrary(request.LibraryPath, request.AppID)
	if err != nil {
		return encodeCopyError(err)
	}
	defer client.Close()

	return encodeCopyError(work(client, request))
}

func runPublish(client *Client, request CopyRequest) error {
	if request.Listing.Collection && !canChangeDependencies() {
		return errors.New("the game's copy of Steam's library is too old to fill a collection")
	}

	workshopID := request.WorkshopID
	if workshopID == "" {
		created, err := client.CreateItem(request.Listing.Collection)
		if created != "" {
			fmt.Println(created)
		}

		if err != nil {
			return err
		}

		workshopID = created
	}

	lines := json.NewEncoder(os.Stdout)

	return client.Submit(workshopID, request, func(step Progress) {
		_ = lines.Encode(step)
	})
}

func runDownload(client *Client, request CopyRequest) error {
	folder, err := client.fetchFolder(request.WorkshopID, request.UpdatedAt)
	if err != nil {
		return err
	}

	folders, err := app.ResolveFolders()
	if err != nil {
		return err
	}

	walked, err := game.Walk(game.Root{Folder: folder})
	if err != nil {
		return err
	}

	src := uploadArchive{files: os.DirFS(folder), root: folder}

	return app.WriteJSON(resolveSnapshotPath(folders.Cache, request.WorkshopID), Snapshot{
		WorkshopID: request.WorkshopID,
		UpdatedAt:  request.UpdatedAt,
		Folder:     folder,
		Files:      buildHashes(src, walked),
	})
}

func encodeCopyError(err error) error {
	if err == nil {
		return nil
	}

	encoded, _ := json.Marshal(err.Error())

	return errors.New(string(encoded))
}
