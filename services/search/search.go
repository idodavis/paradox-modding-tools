// Package search is the service of Code's Search view and of the top bar's search: it looks
// through the open workspace for what the user typed.
//
// The top bar's search asks [Service.SearchDefinitions] for the definitions and the localization
// keys that fit, and [Service.SearchFiles] for the files. For "Find all references" the Search view
// asks [Service.ListReferenceHits], and lists its answer as it lists a search's hits.
//
// The Search view opens the stream [StreamSearch] with a [TextSearch] and is sent a [FileHits] for
// each file that has a hit, in the order the files are searched, until the stream ends. Closing
// the stream stops the search. When one file's text changes, the view asks [Service.SearchFile]
// for that file's hits alone. Replace all, and the Replace of one file's row or one hit's, call
// [Service.Replace] with the hits they replace, so that a dismissed one is skipped, and it returns
// the edit that undoes it.
//
// A file is searched as its text is now, so what is typed and not yet saved is found. The service
// keeps nothing. A search that cannot run says why in its one FileHits.
package search

import (
	"context"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"paradox-modding-tools/services/workspace"
)

// StreamSearch is the name of the stream that searches the files' text.
const StreamSearch = "search"

// A Service searches the files of the open workspace.
type Service struct {
	app       *application.App
	workspace *workspace.Service

	working sync.WaitGroup
}

// NewService returns a Service for the workspace that is open in another.
func NewService(wailsApp *application.App, workspaceService *workspace.Service) *Service {
	return &Service{app: wailsApp, workspace: workspaceService}
}

// ServiceStartup serves StreamSearch.
func (s *Service) ServiceStartup(context.Context, application.ServiceOptions) error {
	s.app.HandleStream(StreamSearch, s.serveSearch)

	return nil
}

// ServiceShutdown waits until every search has ended, which it does when its stream closes.
func (s *Service) ServiceShutdown() error {
	s.working.Wait()

	return nil
}
