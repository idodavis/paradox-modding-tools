// Package wiki is the service of Code's Wiki pane and Patch Center's wiki patch notes.
//
// [Service.ReadPage] returns a cached wiki page or fetches and sanitizes it from the game's
// Paradox Wiki, [Service.FindPages] ranks modding pages relevant to a workspace file,
// [Service.SearchPages] searches modding pages by title and cached body text,
// [Service.ListPatchNotes] lists the wiki's patch notes newest first, and [Service.Refresh]
// refreshes the category listing and any changed pages while emitting [EventProgress] after each
// page and [EventUpdated] when finished.
//
// Opening a workspace triggers a background [Service.Refresh], which skips network calls when a
// full refresh finished within the last six hours. Background refresh errors are sent on
// [EventUpdated].
package wiki

import (
	"context"
	"slices"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"paradox-modding-tools/internal/fetch"
	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/services/workspace"
)

// Events emitted during and after a wiki refresh.
const (
	EventUpdated  = "wiki:updated"
	EventProgress = "wiki:progress"
)

func init() {
	application.RegisterEvent[string](EventUpdated)
	application.RegisterEvent[Progress](EventProgress)
}

// Progress reports how many changed wiki pages a running refresh has fetched so far.
type Progress struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

// A Service reads and caches the open workspace game's Paradox Wiki.
type Service struct {
	Workspace *workspace.Service
	Fetch     *fetch.Client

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

// Refresh updates the wiki category listing and fetches any uncached or newer pages, emitting
// [EventProgress] and [EventUpdated].
func (s *Service) Refresh() error {
	ws, err := s.Workspace.OpenWorkspace()
	if err == nil {
		err = s.resolveClient(ws).Refresh(func(done, total int) {
			application.Get().Event.Emit(EventProgress, Progress{Done: done, Total: total})
		})
	}

	errText := ""
	if err != nil {
		errText = err.Error()
	}

	application.Get().Event.Emit(EventUpdated, errText)

	return err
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
		fetchClient := s.Fetch
		if fetchClient == nil {
			fetchClient = fetch.New(cacheFolder)
		}

		client = newClient(cacheFolder, ws.Game, fetchClient)
		s.clients[ws.Game.ID] = client
	}

	return client
}
