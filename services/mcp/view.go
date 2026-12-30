package mcp

import (
	"errors"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// EventShow is sent when an agent asks the main app window to navigate to a page, file or Wiki
// lookup. It carries a [Show].
const EventShow = "mcp:show"

func init() {
	application.RegisterEvent[Show](EventShow)
	application.RegisterEvent[application.Void](EventAccessTokenCreated)
}

// View records the page and chip most recently reported by an app window.
type View struct {
	Page  string            `json:"page" jsonschema:"the page's id, such as code or health"`
	Query map[string]string `json:"query" jsonschema:"the page's route query, which says what it shows"`
	Chip  Chip              `json:"chip"`
}

// Chip describes the active file selection or subject offered to an agent prompt.
type Chip struct {
	Label     string `json:"label" jsonschema:"what the chip reads, such as a file's name or an event's id"`
	Path      string `json:"path" jsonschema:"a file's absolute path; empty for a text"`
	StartLine int    `json:"startLine" jsonschema:"the first selected line, counted from one; 0 for the whole file"`
	EndLine   int    `json:"endLine" jsonschema:"the last selected line"`
	Text      string `json:"text" jsonschema:"what a chip that is not a file carries"`
}

// Page describes one page of the app for read_guide.
type Page struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Help  []string `json:"help"`
}

// Show describes a page, file, coat of arms or Wiki lookup an agent asks the main app window to
// bring to the front.
type Show struct {
	Page      string            `json:"page,omitempty" jsonschema:"a page's id, shown with the query"`
	Query     map[string]string `json:"query,omitempty" jsonschema:"what the page shows, as read_guide's pages say"`
	Path      string            `json:"path,omitempty" jsonschema:"a file's absolute path, opened in Code"`
	StartLine int               `json:"startLine,omitempty" jsonschema:"the first line selected, counted from one"`
	EndLine   int               `json:"endLine,omitempty" jsonschema:"the last line selected"`
	Coat      string            `json:"coat,omitempty" jsonschema:"a coat of arms in the file, drawn in the Visual view"`
	Picks     map[string]string `json:"picks,omitempty" jsonschema:"for a coat, the option each of its random lists is drawn at"`
	Lookup    *Lookup           `json:"lookup,omitempty" jsonschema:"what Code's Wiki pane looks up"`
}

// Lookup identifies a wiki page title or a lexicon key to open in Code's Wiki pane.
type Lookup struct {
	Title    string `json:"title,omitempty" jsonschema:"a wiki page's title, as search_pages gives it"`
	Database string `json:"database,omitempty" jsonschema:"a lexicon database: effect, trigger, event_target, scope_type, modifier, on_action or data_function"`
	Key      string `json:"key,omitempty" jsonschema:"the lexicon symbol's key"`
}

// SetView records the active page, route query and chip of the focused app window.
func (s *Service) SetView(view View) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.view = view
}

// SetPages records the app's page catalog for read_guide.
func (s *Service) SetPages(pages []Page) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.pages = pages
}

func (s *Service) describeView(struct{}) (View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.view.Page == "" {
		return View{}, errors.New("PMT shows no page yet")
	}

	return s.view, nil
}

func (s *Service) show(request Show) (string, error) {
	if request.Page == "" && request.Path == "" && request.Lookup == nil {
		return "", errors.New("name a page, a file or a word to look up")
	}

	err := errors.Join(
		s.verifyPage(request.Page, request.Query),
		s.verifyFile(request),
		s.verifyLookup(request.Lookup),
	)
	if err != nil {
		return "", err
	}

	application.Get().Event.Emit(EventShow, request)

	return "PMT shows it.", nil
}
