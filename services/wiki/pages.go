package wiki

import (
	"cmp"
	"errors"
	"regexp"
	"slices"
	"strings"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/match"
	"paradox-modding-tools/services/workspace"
)

// ErrNoListing is returned by [Service.ListPatchNotes] before a refresh has cached the wiki's
// category listing.
var ErrNoListing = errors.New("the wiki's listing has not been fetched yet")

var releaseDateRegexp = regexp.MustCompile(`released on (?:the )?(\d{4}-\d{2}-\d{2})`)

// PatchNotes describes one patch notes page on the game's Paradox Wiki.
type PatchNotes struct {
	Version    string `json:"version"`
	Released   string `json:"released"`
	Title      string `json:"title"`
	HasModding bool   `json:"hasModding"`
}

type wikiTopic struct {
	Title  string      `yaml:"title"`
	Format game.Format `yaml:"format"`
	Folder string      `yaml:"folder"`
}

// ResolvePatchNotes returns the wiki patch-notes version identifier covering version (such as
// "1.15" for "1.15.0" or "1.15.X" for "1.15.2"), or "" when version has no major.minor release.
func ResolvePatchNotes(version string) string {
	release := game.ResolveRelease(version)
	number, _, _ := strings.Cut(version, "-")
	rest := strings.Split(strings.TrimPrefix(number, release), ".")
	isHotfix := slices.ContainsFunc(rest, func(part string) bool {
		return part != "" && part != "0"
	})
	if release == "" || !isHotfix {
		return release
	}

	return release + ".X"
}

// FindPages returns the wiki modding page titles relevant to filePath, best match first, or nil
// without error before the wiki listing has been fetched.
func (s *Service) FindPages(filePath string) ([]string, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, err
	}

	listing, ok := s.resolveClient(ws).LoadListing()
	if !ok {
		return nil, nil
	}

	place := ws.Locate(filePath)
	singular := strings.ToLower(ws.Schema.DescribeDefinition(place.Database, false))
	plural := strings.ToLower(ws.Schema.DescribeDefinition(place.Database, true))
	format := strings.ToLower(string(place.Format))
	topics := matchingTopics(place)

	holds := func(title, term string) bool {
		return term != "" && strings.Contains(title, term)
	}
	rank := func(title string) int {
		lower := strings.ToLower(title)
		switch {
		case lower == singular:
			return 0
		case lower == plural:
			return 1
		case holds(lower, singular) || holds(lower, plural):
			return 2
		case lower == format || slices.Contains(topics, lower):
			return 3
		case slices.ContainsFunc(topics, func(term string) bool { return holds(lower, term) }):
			return 4
		default:
			return -1
		}
	}

	pages := make([]string, 0, len(listing.Pages))
	for _, title := range listing.Pages {
		if rank(title) >= 0 {
			pages = append(pages, title)
		}
	}

	slices.SortStableFunc(pages, func(first, second string) int {
		return cmp.Compare(rank(first), rank(second))
	})

	return pages, nil
}

// SearchPages returns the modding page titles matching searchText, ranking title matches ahead of
// cached body-text matches.
func (s *Service) SearchPages(searchText string) ([]string, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, err
	}

	client := s.resolveClient(ws)
	listing, ok := client.LoadListing()
	if !ok {
		return nil, nil
	}

	titleSearch := match.ParseSearch(searchText)
	titleHits := match.List(
		titleSearch,
		slices.Values(listing.Pages),
		func(title string) []string { return []string{title} },
		nil,
		len(listing.Pages),
	)

	seen := make(map[string]bool, len(titleHits))
	pages := make([]string, 0, len(listing.Pages))
	for _, hit := range titleHits {
		seen[hit.Choice] = true
		pages = append(pages, hit.Choice)
	}

	var rest []string
	for _, title := range listing.Pages {
		if !seen[title] {
			rest = append(rest, title)
		}
	}

	bodyHits := match.List(
		titleSearch,
		slices.Values(rest),
		func(title string) []string {
			text, _ := client.loadText(title)

			return []string{title, text}
		},
		nil,
		len(rest),
	)
	for _, hit := range bodyHits {
		pages = append(pages, hit.Choice)
	}

	return pages, nil
}

var wikiTopics = []wikiTopic{
	{Title: "interface", Format: game.FormatGUI},
	{Title: "gui script", Format: game.FormatGUI},
	{Title: "scripted gui", Format: game.FormatGUI},
	{Title: "interface", Folder: "gfx/interface"},
	{Title: "model", Format: game.FormatAsset},
	{Title: "model", Folder: "gfx/models"},
	{Title: "graphical asset", Format: game.FormatImage},
	{Title: "map modding", Folder: "gfx/map"},
}

func matchingTopics(place workspace.Place) []string {
	lowerRel := strings.ToLower(place.RelativePath)
	var topics []string
	for _, row := range wikiTopics {
		inFolder := row.Folder == "" || strings.HasPrefix(lowerRel, strings.ToLower(row.Folder)+"/")
		if (row.Format == "" || row.Format == place.Format) && inFolder && row.Title != "" {
			topics = append(topics, strings.ToLower(row.Title))
		}
	}

	return topics
}

func resolveReleased(text string) string {
	const releaseSpan = 2000

	found := releaseDateRegexp.FindStringSubmatch(text[:min(len(text), releaseSpan)])
	if len(found) < 2 {
		return ""
	}

	return found[1]
}
