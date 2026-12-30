package wiki

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"paradox-modding-tools/internal/fetch"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/markup"
	"paradox-modding-tools/services/app"
)

const actionParam = "action"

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
