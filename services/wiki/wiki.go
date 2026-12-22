// Package wiki is the service of Code's Wiki pane: the pages on modding of the wiki of the open
// workspace's game, and the Lexicon, the keys of the game's language.
//
// Each game's wiki is at its ID below paradoxwikis.com. The pages are those of its Modding
// category. PMT keeps each as the wiki sent it, and asks the wiki again only for a page whose
// revision is newer than the one it keeps. [Service.Refresh] fetches them all as a job, and the
// service runs it each time a workspace opens: once it has listed the wiki, it does not ask for
// the listing again for six hours. [EventChanged] tells that a refresh has ended, and
// [Service.LookupWiki] why the last one did not fetch every page. A refresh runs for one wiki at a
// time: opening a workspace of another game stops the one that runs.
//
// [Service.ListFilePages] gives the titles of the pages that belong to a file,
// [Service.FindDocFile] the game's own notes on the file's folder, and [Service.SearchPages] the
// pages that hold a text. [Service.ReadPage] gives a page as an article, which it fetches where PMT
// keeps none.
//
// The Lexicon asks [Service.ListLexiconTabs] for its tabs, [Service.ListLexicon] for the keys of
// one, [Service.DescribeLexiconKey] for the card of a key opened, [Service.ListLexiconVersions] for
// the versions "Changed since" offers, and [Service.ListLexiconChanges] for what each did to a key.
// The editor's "Look up in the wiki" asks [Service.FindLexiconKey] for the key of the Lexicon that
// a key of a file is.
//
// The service changes nothing of the workspace. A page that cannot be fetched is the error of the
// call that asked for it, and of the refresh, which goes on with the other pages. The failure of a
// refresh that no call waits for is written to PMT's log.
package wiki

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"paradox-modding-tools/internal/fetch"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

// EventChanged is sent when a refresh of the wiki has ended, however it ended. It carries no data.
const EventChanged = "wiki:changed"

func init() {
	application.RegisterEvent[application.Void](EventChanged)
}

// keptAge is how old PMT's copy of an answer may be where it is never to ask the wiki for a
// newer one, and listingAge how old the wiki's listing may be before a refresh asks for it again.
const (
	keptAge    = time.Duration(math.MaxInt64)
	listingAge = 6 * time.Hour
)

// A Wiki is the wiki of the open workspace's game, as PMT has it.
type Wiki struct {
	// Host is the wiki's host, as ck3.paradoxwikis.com, and "" where no workspace is open.
	Host string `json:"host"`

	// Title is what the wiki is called, as Crusader Kings III wiki.
	Title string `json:"title"`

	// Failure says why the last refresh did not fetch every page, and is "" where it did.
	Failure string `json:"failure"`
}

// A Service reads the wiki of the open workspace's game, and the game's language.
type Service struct {
	app       *application.App
	client    *fetch.Client
	jobs      *app.RunningJobs
	workspace *workspace.Service

	mu          sync.Mutex
	refreshedID string              // the workspace whose opening last started a refresh
	running     *runningRefresh     // nil where no refresh runs; guarded by mu, as the fields below
	failure     string              // why the last refresh did not fetch every page
	texts       map[string]pageText // the words of each page read for a search, by its address

	working sync.WaitGroup
}

// A runningRefresh is the refresh of one wiki that runs.
type runningRefresh struct {
	host string
	stop context.CancelFunc
}

// NewService returns a Service that asks the wikis through a client, for the workspace that is open
// in another.
func NewService(
	wailsApp *application.App, client *fetch.Client, jobs *app.RunningJobs, workspaceService *workspace.Service,
) *Service {
	return &Service{
		app: wailsApp, client: client, jobs: jobs, workspace: workspaceService, texts: map[string]pageText{},
	}
}

// ServiceStartup refreshes the wiki each time another workspace has opened, until PMT ends.
func (s *Service) ServiceStartup(context.Context, application.ServiceOptions) error {
	s.app.Event.On(workspace.EventOpenWorkspaceChanged, func(*application.CustomEvent) {
		open := s.workspace.FindOpenWorkspace()

		s.mu.Lock()
		isNew := open != nil && open.ID != s.refreshedID
		if isNew {
			s.refreshedID = open.ID
		}
		s.mu.Unlock()

		if !isNew {
			return
		}

		s.working.Go(func() {
			if err := s.Refresh(); err != nil && !errors.Is(err, context.Canceled) {
				s.app.Logger.Error("refresh the wiki", "error", err)
			}
		})
	})

	return nil
}

// ServiceShutdown waits until no refresh runs, which PMT's end stops.
func (s *Service) ServiceShutdown() error {
	s.working.Wait()

	return nil
}

// LookupWiki returns the wiki of the open workspace's game.
func (s *Service) LookupWiki() Wiki {
	open := s.workspace.FindOpenWorkspace()
	if open == nil {
		return Wiki{}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	game := open.LoadOrder.Schema.Game

	return Wiki{Host: toHost(game), Title: toTitle(game), Failure: s.failure}
}

// Refresh fetches every page of the wiki of the open workspace's game that PMT does not keep at its
// newest revision, as a job that can be stopped. A page that fails does not stop the others, and
// the error names each. It does nothing while a refresh of the same wiki runs, and stops one of
// another game's wiki.
func (s *Service) Refresh() error {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return err
	}

	game := open.LoadOrder.Schema.Game
	ctx, stop := context.WithCancel(s.app.Context())
	defer stop()
	started := &runningRefresh{host: toHost(game), stop: stop}

	s.mu.Lock()
	running := s.running
	if running == nil || running.host != started.host {
		s.running = started
	}
	s.mu.Unlock()

	switch {
	case running != nil && running.host == started.host:
		return nil
	case running != nil:
		running.stop()
	}

	err = s.jobs.Run(ctx, app.JobProgress{Title: toTitle(game), CanStop: true}, func(
		ctx context.Context, report func(description string, percent int),
	) error {
		return s.fetchPages(ctx, started.host, report)
	})

	// A refresh stopped for another wiki leaves that one's state alone.
	s.mu.Lock()
	if s.running == started {
		s.running, s.failure = nil, ""
		if err != nil && !errors.Is(err, context.Canceled) {
			s.failure = err.Error()
		}
	}
	s.mu.Unlock()

	s.app.Event.Emit(EventChanged)

	return err
}

// fetchPages fetches each listed page of a wiki that PMT does not keep at its newest revision, and
// returns the failures of them all. It ends at once where the wiki takes no more questions.
func (s *Service) fetchPages(ctx context.Context, host string, report func(description string, percent int)) error {
	report("Listing the pages", -1)

	pages, err := s.listPages(ctx, host, listingAge)
	if err != nil {
		return err
	}

	var failures []error
	for position, page := range pages {
		report(fmt.Sprintf("%d of %d", position+1, len(pages)), position*100/len(pages))

		_, err := s.client.FetchRevision(ctx, toPageQuestion(host, page.Title), page.Revision)
		var limit *fetch.LimitError
		switch {
		case err == nil:
		case ctx.Err() != nil, errors.As(err, &limit):
			return err
		default:
			failures = append(failures, fmt.Errorf("wiki page %s: %w", page.Title, err))
		}
	}

	return errors.Join(failures...)
}

// A listedPage is a page of a wiki's Modding category, with its newest revision.
type listedPage struct {
	Title    string
	Revision string
}

// listPages returns the pages of a wiki's Modding category in the order of their titles. It asks
// the wiki only for what PMT keeps no copy of that is younger than maxAge.
func (s *Service) listPages(ctx context.Context, host string, maxAge time.Duration) ([]listedPage, error) {
	// The wiki answers 50 pages a question, and says in its answer how the next one continues.
	question := url.Values{
		"action": {"query"}, "format": {"json"}, "formatversion": {"2"},
		"generator": {"categorymembers"}, "gcmtitle": {"Category:Modding"}, "gcmtype": {"page"}, "gcmlimit": {"50"},
		"prop": {"revisions"}, "rvprop": {"ids"},
	}

	var pages []listedPage
	for {
		answer, err := s.client.FetchKept(ctx, toQuestion(host, question), maxAge)
		if err != nil {
			return nil, fmt.Errorf("the wiki's listing: %w", err)
		}

		var listed struct {
			Continue map[string]string
			Query    struct {
				Pages []struct {
					Title     string
					Revisions []struct {
						RevID int `json:"revid"`
					}
				}
			}
		}
		if err := json.Unmarshal(answer.Content, &listed); err != nil {
			return nil, fmt.Errorf("the wiki's listing: %w", err)
		}

		for _, page := range listed.Query.Pages {
			if len(page.Revisions) > 0 {
				pages = append(pages, listedPage{Title: page.Title, Revision: strconv.Itoa(page.Revisions[0].RevID)})
			}
		}

		if len(listed.Continue) == 0 {
			break
		}
		for key, value := range listed.Continue {
			question.Set(key, value)
		}
	}

	slices.SortFunc(pages, func(a, b listedPage) int { return strings.Compare(a.Title, b.Title) })

	return pages, nil
}

// toHost returns the host of a game's wiki.
func toHost(game install.ID) string { return string(game) + ".paradoxwikis.com" }

// toTitle returns what a game's wiki is called: the game's name before "wiki".
func toTitle(game install.ID) string {
	described, ok := install.LookupGame(game)
	if !ok {
		return string(game) + " wiki"
	}

	return described.Name + " wiki"
}

// toQuestion returns the address that asks a wiki's own program a question.
func toQuestion(host string, question url.Values) string {
	return "https://" + host + "/api.php?" + question.Encode()
}

// toPageQuestion returns the address that asks a wiki for a page as HTML.
func toPageQuestion(host, title string) string {
	return toQuestion(host, url.Values{
		"action": {"parse"}, "format": {"json"}, "formatversion": {"2"}, "prop": {"text"}, "redirects": {"1"},
		"disableeditsection": {"1"}, "disabletoc": {"1"}, "page": {title},
	})
}
