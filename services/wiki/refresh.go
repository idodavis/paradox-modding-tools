package wiki

import (
	"errors"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"paradox-modding-tools/services/app"
)

const (
	moddingCategory = "Modding"
	patchCategory   = "Patches"
	listingFile     = "listing.json"
	patchPrefix     = "Patch "
	titlesPerQuery  = 50
	recheckInterval = 6 * time.Hour
)

var patchTitleRegexp = regexp.MustCompile(`^` + patchPrefix + `(\d+(?:\.\d+)*(?:\.X)?)$`)

// A Listing holds the cached modding page titles and patch versions of one game's Paradox Wiki.
type Listing struct {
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

// Refresh updates the wiki category listing and fetches each uncached or changed page, reporting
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

// LoadListing returns the cached wiki category listing, or false when uncached.
func (c *Client) LoadListing() (Listing, bool) {
	listing, err := app.ReadJSON[Listing](c.resolveListingPath())

	return listing, err == nil && !listing.RefreshedAt.IsZero()
}

func (c *Client) fetchListing() (Listing, error) {
	listing := Listing{RefreshedAt: time.Now()}
	pages, err := c.listCategory(moddingCategory)
	if err != nil {
		return Listing{}, err
	}

	listing.Pages = pages

	titles, err := c.listCategory(patchCategory)
	if err != nil {
		return Listing{}, err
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

func (c *Client) listChanged(listing Listing) ([]string, error) {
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
