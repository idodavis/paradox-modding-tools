// Package wiki is the service of Code's Wiki pane and Patch Center's wiki patch notes.
//
// [Service.ReadPage] returns a cached wiki page or fetches and sanitizes it from the game's
// Paradox Wiki, [Service.FindPages] ranks modding pages relevant to a workspace file,
// [Service.SearchPages] searches modding pages by title and cached body text,
// [Service.ListPatchNotes] lists the wiki's patch notes newest first, and [Service.Refresh]
// refreshes the category listing and any changed pages and emits [EventUpdated] when finished.
//
// Opening a workspace triggers a background [Service.Refresh], which skips network calls when a
// full refresh finished within the last six hours. A refresh is a job of [app.Jobs], which keeps
// the error of one that failed.
package wiki

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/fetch"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

// EventUpdated is sent when a refresh ended, also one that failed on some pages. It carries no
// data.
const EventUpdated = "wiki:updated"

func init() {
	application.RegisterEvent[application.Void](EventUpdated)
}

// A Service reads and caches the open workspace game's Paradox Wiki.
type Service struct {
	Workspace *workspace.Service
	Fetch     *fetch.Client
	Jobs      *app.Jobs

	mu      sync.Mutex
	clients map[string]*Client
}

// ServiceStartup starts a background wiki refresh whenever a workspace opens.
func (s *Service) ServiceStartup(context.Context, application.ServiceOptions) error {
	application.Get().Event.On(workspace.EventOpened, func(*application.CustomEvent) {
		go func() { _ = s.Refresh() }()
	})

	return nil
}

// ReadPage returns the wiki page with title, fetching and caching it when not yet cached.
func (s *Service) ReadPage(title string) (Page, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return Page{}, err
	}

	client := s.resolveClient(ws)
	if page, ok := client.LoadPage(title); ok {
		return page, nil
	}

	return client.FetchPage(title)
}

// ListPatchNotes returns the wiki's patch notes for the open workspace's game, newest first.
func (s *Service) ListPatchNotes() ([]PatchNotes, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, err
	}

	client := s.resolveClient(ws)
	listing, ok := client.LoadListing()
	if !ok {
		return nil, ErrNoListing
	}

	versions := slices.Clone(listing.Versions)
	slices.SortFunc(versions, func(first, second string) int {
		return game.CompareVersions(second, first)
	})

	notes := make([]PatchNotes, len(versions))
	for i, version := range versions {
		title := resolvePatchTitle(version)
		page, _ := client.LoadPage(title)
		notes[i] = PatchNotes{
			Version:    version,
			Released:   page.Released,
			Title:      title,
			HasModding: page.HasModding,
		}
	}

	return notes, nil
}

// Refresh updates the wiki category listing and fetches any uncached or newer pages, and emits
// [EventUpdated].
func (s *Service) Refresh() error {
	defer application.Get().Event.Emit(EventUpdated)

	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return err
	}

	client := s.resolveClient(ws)
	client.refreshing.Lock()
	defer client.refreshing.Unlock()

	job := app.Job{Kind: app.JobWiki, Title: ws.Game.Name + " wiki"}

	return s.Jobs.Run(job, func(report func(step string, percent int)) error {
		return client.Refresh(func(done, total int) {
			report(fmt.Sprintf("%d of %d", done, total), -1)
		})
	})
}

func (s *Service) resolveClient(ws *workspace.Workspace) *Client {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.clients == nil {
		s.clients = map[string]*Client{}
	}

	client, ok := s.clients[ws.Game.ID]
	if !ok {
		cacheFolder := s.Workspace.Config.Folders.Cache
		client = newClient(cacheFolder, ws.Game, s.Fetch)
		s.clients[ws.Game.ID] = client
	}

	return client
}
