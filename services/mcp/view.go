package mcp

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
)

// A Page is a page of PMT, as the frame's own table of them has it.
type Page struct {
	// Name is its route's name, which is its address after the slash.
	Name  string `json:"name"`
	Title string `json:"title"`

	// Holds are the names of what its address holds, as the mod and the check for Health.
	Holds []string `json:"holds"`

	// Help is its help, in Markdown.
	Help string `json:"help"`
}

// A View is what an app window shows, as the window said it last.
type View struct {
	// AppWindow is the app window's name.
	AppWindow string `json:"appWindow"`

	// Address is the address it is at, which names a page and what the page shows.
	Address string `json:"address"`

	Chip Chip `json:"chip"`
}

// A Chip is what a page offers an agent's prompt: a file with its selected lines, or a text. One
// with no label is none.
type Chip struct {
	// Label is what it reads on the page, as a file's name or an event's key.
	Label string `json:"label"`

	// Path is the file's, and "" for a text.
	Path string `json:"path"`

	// StartLine and EndLine are the selected lines, counted from 1, and 0 for the whole file.
	StartLine int `json:"startLine"`
	EndLine   int `json:"endLine"`

	// Text is what a chip that is no file holds.
	Text string `json:"text"`
}

// SetPages keeps the pages of PMT, which the main window sends as it starts.
func (s *Service) SetPages(pages []Page) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.pages = pages
}

// SetView keeps what an app window shows. A window sends it when it comes to the front, and
// whenever its address or its chip changes there.
func (s *Service) SetView(view View) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.view = view
}

// describeView answers describe_view.
func (s *Service) describeView(struct{}) (string, error) {
	s.mu.Lock()
	view := s.view
	s.mu.Unlock()

	if view.Address == "" {
		return "", errors.New("PMT shows no page yet")
	}

	lines := []string{"The user is looking at " + view.Address + ", in the app window " + view.AppWindow + "."}
	switch chip := view.Chip; {
	case chip.Label == "":
	case chip.Path == "":
		lines = append(lines, fmt.Sprintf("The page offers a prompt %s: %s", chip.Label, chip.Text))
	case chip.StartLine == 0:
		lines = append(lines, "The page offers a prompt the file "+chip.Path)
	default:
		lines = append(lines, fmt.Sprintf("The page offers a prompt lines %d to %d of the file %s", chip.StartLine,
			chip.EndLine, chip.Path))
	}

	return strings.Join(lines, "\n"), nil
}

type showRequest struct {
	Address string `json:"address" jsonschema:"a page's address, as describe_view gives one and read_guide with the topic pages says what each holds, such as /health?mod=my_mod"`
}

// show answers show: the app window that holds the page of an address shows it and comes to the
// front. An address the pages do not have is an error that says what they have.
func (s *Service) show(request showRequest) (string, error) {
	address, err := url.Parse(request.Address)
	if err != nil {
		return "", fmt.Errorf("%q is no address of a page: %w", request.Address, err)
	}

	page, err := s.findPage(strings.TrimPrefix(address.Path, "/"))
	if err != nil {
		return "", err
	}
	for _, held := range slices.Sorted(maps.Keys(address.Query())) {
		if slices.Contains(page.Holds, held) {
			continue
		}
		if len(page.Holds) == 0 {
			return "", fmt.Errorf("the address of %s holds nothing after the page", page.Title)
		}

		return "", fmt.Errorf("the address of %s holds no %q; it holds %s", page.Title, held, strings.Join(page.Holds, ", "))
	}

	if err := s.appService.ShowAddress(s.appService.FindPageHolder(page.Name), request.Address); err != nil {
		return "", err
	}

	return "PMT shows " + page.Title + ".", nil
}

// findPage returns the page whose route has a name. It is an error where there is none, which
// names the pages there are.
func (s *Service) findPage(name string) (Page, error) {
	pages, err := s.listPages()
	if err != nil {
		return Page{}, err
	}

	names := make([]string, len(pages))
	for position, page := range pages {
		if page.Name == name {
			return page, nil
		}
		names[position] = page.Name
	}

	return Page{}, fmt.Errorf("PMT has no page %q; its pages are %s", name, strings.Join(names, ", "))
}

// listPages returns the pages. It is an error where the main window has not sent them yet.
func (s *Service) listPages() ([]Page, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.pages) == 0 {
		return nil, errors.New("PMT shows no page yet")
	}

	return s.pages, nil
}

// describePages returns the help of each page with what its address holds, and then what show
// takes.
func describePages(pages []Page) string {
	var lines []string
	for _, page := range pages {
		lines = append(lines, fmt.Sprintf("# %s, at /%s", page.Title, page.Name), "", page.Help, "")
		if len(page.Holds) > 0 {
			lines = append(lines, "Its address holds: "+strings.Join(page.Holds, ", "), "")
		}
	}

	return strings.Join(append(lines, "show brings a page to the front by its address: the page after the slash, and what "+
		"its address holds after a question mark, as in /health?mod=my_mod. describe_view gives the address the user is at."),
		"\n")
}
