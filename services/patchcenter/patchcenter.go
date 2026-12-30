// Package patchcenter is the service of the Patch Center page.
//
// It gives the frontend the list of game versions and paired wiki patch notes
// ([Service.ListPatches]), the full patch record for one version ([Service.FindPatch]), the digest
// articles touching each mod in the open workspace ([Service.ListTies]), and a manual or background
// Modding Co-op digest refresh ([Service.Refresh]).
//
// Opening a workspace starts a background refresh that checks GitHub at most once per day and stops
// rechecking once the digest covers the installed version or the workspace closes. Saving new
// patches or failing a refresh sends [EventUpdated]. The service never mutates mod files or
// descriptors on disk.
package patchcenter

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"paradox-modding-tools/internal/fetch"
	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/patch"
	"paradox-modding-tools/services/wiki"
	"paradox-modding-tools/services/workspace"
)

// EventUpdated is sent when a digest refresh saves new patches or fails. It carries the error text,
// or "" when the refresh succeeded.
const EventUpdated = "patchcenter:updated"

const recheckInterval = 24 * time.Hour

func init() {
	application.RegisterEvent[string](EventUpdated)
}

// Service fetches Modding Co-op digests, pairs game patches with wiki patch notes, and matches
// digest articles to workspace mods.
type Service struct {
	Workspace *workspace.Service
	Wiki      *wiki.Service
	Fetch     *fetch.Client

	mu        sync.Mutex
	stop      atomic.Pointer[context.CancelFunc]
	following sync.WaitGroup
}

// ServiceStartup starts and stops background digest rechecks as workspaces open and close.
func (s *Service) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	events := application.Get().Event
	events.On(workspace.EventOpened, func(*application.CustomEvent) {
		watching, stop := context.WithCancel(ctx)
		s.setStop(stop)
		s.following.Go(func() { s.watchDigest(watching) })
	})
	events.On(workspace.EventClosed, func(*application.CustomEvent) {
		s.setStop(nil)
	})

	return nil
}

// ServiceShutdown stops any running digest recheck and waits for it to finish.
func (s *Service) ServiceShutdown() error {
	s.setStop(nil)
	s.following.Wait()

	return nil
}

func (s *Service) setStop(stop context.CancelFunc) {
	if running := s.stop.Swap(&stop); running != nil && *running != nil {
		(*running)()
	}
}

func (s *Service) watchDigest(ctx context.Context) {
	for {
		_ = s.Refresh(ctx)

		ws, err := s.Workspace.OpenWorkspace()
		if err != nil || ws.Game.Digests == "" {
			return
		}

		hasPatch := slices.ContainsFunc(ws.Patches, func(gamePatch patch.Patch) bool {
			return !gamePatch.Local && game.IsInstalled(gamePatch.Version, ws.Schema.Version)
		})
		if hasPatch {
			return
		}

		select {
		case <-ctx.Done():
			return

		case <-time.After(recheckInterval):
		}
	}
}

// Refresh checks the open workspace game's Modding Co-op digest repository for a newer commit,
// writes updated patches and dump caches, reloads workspace patches and emits [EventUpdated].
func (s *Service) Refresh(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	ws, err := s.Workspace.OpenWorkspace()
	isSaved := false
	if err == nil {
		if ws.Game.Digests == "" {
			return nil
		}

		isSaved, err = s.fetchPatches(ctx, ws)
	}

	if errors.Is(err, context.Canceled) {
		return err
	}

	if isSaved {
		ws.LoadPatches()
	}

	if isSaved || err != nil {
		errText := ""
		if err != nil {
			errText = err.Error()
		}

		application.Get().Event.Emit(EventUpdated, errText)
	}

	return err
}

func (s *Service) fetchPatches(ctx context.Context, ws *workspace.Workspace) (bool, error) {
	records := s.Workspace.Config
	folder := patch.ResolveFolder(records.Folders.Cache, ws.Game)
	installs := workspace.ListInstallVersions(records.Config(), ws.Game)
	if time.Since(patch.FindAsked(folder)) < recheckInterval {
		return false, nil
	}

	client := s.fetchClient()
	head, err := fetchHead(ctx, client, ws.Game.Digests)
	if err != nil {
		return false, err
	}

	if patch.IsCurrent(folder, head, installs) {
		return false, patch.SetAsked(folder)
	}

	source, err := fetchArchive(ctx, client, ws.Game.Digests)
	if err != nil {
		return false, err
	}

	patches, dumps, skipped := readArchive(source, ws.Game.Digests, ws.Schema, installs)
	if len(patches) == 0 {
		return false, errors.Join(
			skipped, fmt.Errorf("the digest %s holds no version", ws.Game.Digests),
		)
	}

	if err := patch.WriteDigest(folder, head, patches, dumps); err != nil {
		return false, err
	}

	return true, skipped
}

func (s *Service) fetchClient() *fetch.Client {
	if s.Fetch != nil {
		return s.Fetch
	}

	return fetch.New("")
}
