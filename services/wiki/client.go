package wiki

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/fetch"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/markup"
	"paradox-modding-tools/services/app"
)

const (
	actionParam     = "action"
	moddingCategory = "Modding"
	patchCategory   = "Patches"
	listingFile     = "listing.json"
	patchPrefix     = "Patch "
	titlesPerQuery  = 50
	recheckInterval = 6 * time.Hour
)

var patchTitleRegexp = regexp.MustCompile(`^` + patchPrefix + `(\d+(?:\.\d+)*(?:\.X)?)$`)

// A Page is one sanitized wiki page stored in PMT's wiki cache.
type Page struct {
	Title      string           `json:"title"`
	URL        string           `json:"url"`
	HTML       string           `json:"html"`
	Headings   []markup.Heading `json:"headings"`
	FetchedAt  time.Time        `json:"fetchedAt"`
	Revision   int64            `json:"revision"`
	HasModding bool             `json:"hasModding"`
	Released   string           `json:"released"`
}

// A Client fetches and caches one game's Paradox Wiki pages.
type Client struct {
	game        *game.Game
	origin      *url.URL
	fetchClient *fetch.Client
	folder      string

	refreshing sync.Mutex

	mu    sync.Mutex
	pages map[string]Page
	texts map[string]string
}

func newClient(cacheFolder string, row *game.Game, fetchClient *fetch.Client) *Client {
	return &Client{
		game:        row,
		origin:      &url.URL{Scheme: "https", Host: row.ID + ".paradoxwikis.com"},
		fetchClient: fetchClient,
		folder:      filepath.Join(cacheFolder, "wiki-articles", row.ID),
		pages:       map[string]Page{},
		texts:       map[string]string{},
	}
}

// FetchPage fetches title from the wiki API, sanitizes its HTML into an article, writes it to the
// cache, and returns the cached page.
func (c *Client) FetchPage(title string) (Page, error) {
	params := url.Values{
		actionParam: {"parse"},
		"page":      {title},
		"prop":      {"text|revid"},
	}
	var response struct {
		Parse struct {
			Title    string `json:"title"`
			Text     string `json:"text"`
			Revision int64  `json:"revid"`
		} `json:"parse"`
		Error struct {
			Code string `json:"code"`
			Info string `json:"info"`
		} `json:"error"`
	}
	if err := c.fetchJSON(params, &response); err != nil {
		return Page{}, fmt.Errorf("wiki page %q: %w", title, err)
	}

	if response.Error.Code != "" {
		return Page{}, fmt.Errorf("wiki page %q: %s", title, response.Error.Info)
	}

	article, err := c.parseArticle(response.Parse.Text)
	if err != nil {
		return Page{}, fmt.Errorf("wiki page %q: %w", title, err)
	}

	pageURL := c.origin.JoinPath(strings.ReplaceAll(response.Parse.Title, " ", "_")).String()
	page := Page{
		Title:      response.Parse.Title,
		URL:        pageURL,
		HTML:       article.HTML,
		Headings:   article.Headings,
		FetchedAt:  time.Now(),
		Revision:   response.Parse.Revision,
		HasModding: hasModdingHeading(article.Headings),
		Released:   resolveReleased(article.Text),
	}
	if err := app.WriteJSON(c.resolvePath(title), page); err != nil {
		return Page{}, fmt.Errorf("wiki page %q: %w", title, err)
	}

	c.mu.Lock()
	c.pages[title] = page
	c.texts[title] = article.Text
	c.mu.Unlock()

	return page, nil
}

// LoadPage returns title from memory or disk cache, or false when uncached.
func (c *Client) LoadPage(title string) (Page, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if page, ok := c.pages[title]; ok {
		return page, true
	}

	page, err := app.ReadJSON[Page](c.resolvePath(title))
	if err != nil || page.FetchedAt.IsZero() {
		return page, false
	}

	c.pages[title] = page

	return page, true
}

func (c *Client) parseArticle(rawHTML string) (markup.Article, error) {
	return markup.ParseHTML(rawHTML, markup.ArticleOptions{
		Address: c.origin.String() + "/",
		Opens:   c.opensLink,
	})
}

func (c *Client) opensLink(address *url.URL) string {
	if address == nil || address.Host != c.origin.Host {
		return ""
	}

	title := strings.TrimPrefix(strings.TrimPrefix(address.Path, "/"), "wiki/")
	if title == "" || title == "index.php" {
		return ""
	}

	decoded, err := url.PathUnescape(title)
	if err == nil {
		title = decoded
	}

	return "page:" + strings.ReplaceAll(title, "_", " ")
}

func (c *Client) loadText(title string) (string, bool) {
	page, ok := c.LoadPage(title)
	if !ok {
		return "", false
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if text, exists := c.texts[title]; exists {
		return text, true
	}

	article, err := c.parseArticle(page.HTML)
	if err != nil {
		return "", false
	}

	c.texts[title] = article.Text

	return article.Text, true
}

func (c *Client) fetchJSON(params url.Values, target any) error {
	const requestTimeout = 30 * time.Second

	params.Set("format", "json")
	params.Set("formatversion", "2")
	ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
	defer cancel()

	address := c.origin.JoinPath("api.php").String() + "?" + params.Encode()
	body, err := c.fetchClient.Fetch(ctx, address, nil)
	if err != nil {
		return err
	}

	return json.Unmarshal(body, target)
}

func (c *Client) resolvePath(title string) string {
	return filepath.Join(c.folder, files.ToSlug(title)+".json")
}

func hasModdingHeading(headings []markup.Heading) bool {
	return slices.ContainsFunc(headings, func(heading markup.Heading) bool {
		return strings.Contains(heading.Title, "Modding")
	})
}

// A PageList holds the cached modding page titles and patch versions of one game's Paradox Wiki.
type PageList struct {
	Pages       []string  `json:"pages"`
	Versions    []string  `json:"versions"`
	RefreshedAt time.Time `json:"refreshedAt"`
	FinishedAt  time.Time `json:"finishedAt"`
}

type categoryAnswer struct {
	Continue map[string]string `json:"continue"`
	Query    struct {
		CategoryMembers []struct {
			Title string `json:"title"`
		} `json:"categorymembers"`
	} `json:"query"`
}

// Refresh updates the wiki category page list and fetches each uncached or changed page, reporting
// progress after every fetched page.
func (c *Client) Refresh(progress func(done, total int)) error {
	c.refreshing.Lock()
	defer c.refreshing.Unlock()

	if cached, ok := c.LoadListing(); ok && time.Since(cached.FinishedAt) < recheckInterval {
		return nil
	}

	listing, err := c.fetchListing()
	if err != nil {
		return err
	}

	if err := app.WriteJSON(c.resolveListingPath(), listing); err != nil {
		return err
	}

	changed, err := c.listChanged(listing)
	if err != nil {
		return err
	}

	var errs []error
	for i, title := range changed {
		_, err := c.FetchPage(title)
		errs = append(errs, err)
		progress(i+1, len(changed))
	}

	if err := errors.Join(errs...); err != nil {
		return err
	}

	listing.FinishedAt = time.Now()

	return app.WriteJSON(c.resolveListingPath(), listing)
}

// LoadListing returns the cached wiki category page list, or false when uncached.
func (c *Client) LoadListing() (PageList, bool) {
	listing, err := app.ReadJSON[PageList](c.resolveListingPath())

	return listing, err == nil && !listing.RefreshedAt.IsZero()
}

func (c *Client) fetchListing() (PageList, error) {
	listing := PageList{RefreshedAt: time.Now()}
	pages, err := c.listCategory(moddingCategory)
	if err != nil {
		return PageList{}, err
	}

	listing.Pages = pages

	titles, err := c.listCategory(patchCategory)
	if err != nil {
		return PageList{}, err
	}

	for _, title := range titles {
		if found := patchTitleRegexp.FindStringSubmatch(title); found != nil {
			listing.Versions = append(listing.Versions, found[1])
		}
	}

	return listing, nil
}

func (c *Client) listCategory(category string) ([]string, error) {
	params := url.Values{
		actionParam:   {"query"},
		"list":        {"categorymembers"},
		"cmtitle":     {"Category:" + category},
		"cmnamespace": {"0"},
		"cmlimit":     {"500"},
	}
	var titles []string
	for {
		var reply categoryAnswer
		if err := c.fetchJSON(params, &reply); err != nil {
			return nil, err
		}

		for _, member := range reply.Query.CategoryMembers {
			titles = append(titles, member.Title)
		}

		if reply.Continue == nil {
			return titles, nil
		}

		for key, value := range reply.Continue {
			params.Set(key, value)
		}
	}
}

func (c *Client) listChanged(listing PageList) ([]string, error) {
	titles := make([]string, 0, len(listing.Pages)+len(listing.Versions))
	titles = append(titles, listing.Pages...)
	for _, version := range listing.Versions {
		titles = append(titles, resolvePatchTitle(version))
	}

	var changed []string
	for batch := range slices.Chunk(titles, titlesPerQuery) {
		revisions, err := c.fetchRevisions(batch)
		if err != nil {
			return nil, err
		}

		for _, title := range batch {
			revision, ok := revisions[title]
			if !ok {
				continue
			}

			if page, ok := c.LoadPage(title); !ok || page.Revision != revision {
				changed = append(changed, title)
			}
		}
	}

	return changed, nil
}

func (c *Client) fetchRevisions(titles []string) (map[string]int64, error) {
	params := url.Values{
		actionParam: {"query"},
		"prop":      {"info"},
		"titles":    {strings.Join(titles, "|")},
	}
	var reply struct {
		Query struct {
			Pages []struct {
				Title    string `json:"title"`
				Revision int64  `json:"lastrevid"`
			} `json:"pages"`
		} `json:"query"`
	}
	if err := c.fetchJSON(params, &reply); err != nil {
		return nil, err
	}

	revisions := make(map[string]int64, len(titles))
	for _, page := range reply.Query.Pages {
		if page.Revision != 0 {
			revisions[page.Title] = page.Revision
		}
	}

	return revisions, nil
}

func (c *Client) resolveListingPath() string {
	return filepath.Join(c.folder, listingFile)
}

func resolvePatchTitle(version string) string {
	return patchPrefix + version
}
