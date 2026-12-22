package wiki

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"slices"
	"strings"

	"paradox-modding-tools/internal/fetch"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/markup"
)

// A Page is a page of the wiki, to read.
type Page struct {
	Title string `json:"title"`

	// Address is where the wiki has the page, for a browser.
	Address string `json:"address"`

	// Article is its text. A link in it to another page of the wiki has that page's title as its
	// data-opens.
	Article markup.Article `json:"article"`
}

// pageText is the words of a page at a revision, in lower case.
type pageText struct {
	revision string
	text     string
}

// ReadPage returns a page of the wiki of the open workspace's game by its title. A page PMT does
// not keep at its newest revision is fetched first.
func (s *Service) ReadPage(title string) (Page, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return Page{}, err
	}

	ctx, host := s.app.Context(), toHost(open.LoadOrder.Schema.Game)
	pages, err := s.listPages(ctx, host, keptAge)
	if err != nil {
		return Page{}, err
	}

	// A page outside the listing, which a link in another leads to, has no revision PMT knows.
	var answer fetch.ServerAnswer
	listed := slices.IndexFunc(pages, func(page listedPage) bool { return page.Title == title })
	if listed < 0 {
		answer, err = s.client.FetchKept(ctx, toPageQuestion(host, title), listingAge)
	} else {
		answer, err = s.client.FetchRevision(ctx, toPageQuestion(host, title), pages[listed].Revision)
	}
	if err != nil {
		return Page{}, fmt.Errorf("wiki page %s: %w", title, err)
	}

	article, err := parsePage(host, title, answer.Content)
	if err != nil {
		return Page{}, fmt.Errorf("wiki page %s: %w", title, err)
	}

	return Page{Title: title, Address: toPageAddress(host, title), Article: article}, nil
}

// ListFilePages returns the titles of the wiki's pages that belong to a file of the open workspace,
// the best first: the page titled as the file's database, one or many of it, the pages whose
// titles hold that word, the pages titled as the file's format or as a topic of the schema's
// WikiTopics that is the file's, and the pages whose titles hold such a topic.
func (s *Service) ListFilePages(filePath string) ([]string, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return nil, err
	}

	loadOrder := open.LoadOrder
	position, ok := loadOrder.Mounts.FindFile(filePath)
	if !ok {
		return nil, nil
	}

	pages, err := s.listPages(s.app.Context(), toHost(loadOrder.Schema.Game), keptAge)
	if err != nil {
		return nil, err
	}

	file := loadOrder.Mounts.Files[position]
	var labels []string
	if database, ok := loadOrder.Schema.FindOwnDatabase(file.PathBelowStage()); ok {
		labels = []string{database.SingularLabel, database.Label}
	}

	var topics []string
	for _, topic := range loadOrder.Schema.WikiTopics {
		isInFolder := topic.Folder != "" && strings.HasPrefix(file.PathBelowStage(), topic.Folder+"/")
		if isInFolder || topic.Format != "" && topic.Format == file.Format {
			topics = append(topics, topic.Title)
		}
	}

	titles := appendTitles(nil, pages, strings.EqualFold, labels...)
	titles = appendTitles(titles, pages, holdsFold, labels[:min(1, len(labels))]...)
	titles = appendTitles(titles, pages, strings.EqualFold, append([]string{string(file.Format)}, topics...)...)

	return appendTitles(titles, pages, holdsFold, topics...), nil
}

// FindDocFile returns the path of the game's own notes on the folder of a file of the open
// workspace: the game's readme or .info file in that folder, else in the nearest folder above it.
// It returns "" where the game has none.
func (s *Service) FindDocFile(filePath string) (string, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return "", err
	}

	mounts := open.LoadOrder.Mounts
	position, ok := mounts.FindFile(filePath)
	if !ok {
		return "", nil
	}

	folder := path.Dir(mounts.Files[position].PathBelowStage()) + "/"
	var found, foundFolder string
	for listed, file := range mounts.Files {
		if file.Origin != files.OriginVanilla || file.Format != files.FormatReadme || !mounts.IsListed(int32(listed)) {
			continue
		}

		docFolder := path.Dir(file.PathBelowStage()) + "/"
		if strings.HasPrefix(folder, docFolder) && len(docFolder) > len(foundFolder) {
			found, foundFolder = file.Path, docFolder
		}
	}

	return found, nil
}

// SearchPages returns the titles of the wiki's pages that hold a text, whatever its case: those
// whose title holds it, then those whose words do. A page PMT does not keep is searched by its
// title alone.
func (s *Service) SearchPages(text string) ([]string, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return nil, err
	}

	host := toHost(open.LoadOrder.Schema.Game)
	pages, err := s.listPages(s.app.Context(), host, keptAge)
	if err != nil {
		return nil, err
	}

	sought := strings.ToLower(strings.TrimSpace(text))
	if sought == "" {
		return nil, nil
	}

	var titled, worded []string
	for _, page := range pages {
		switch {
		case holdsFold(page.Title, sought):
			titled = append(titled, page.Title)
		case strings.Contains(s.readKeptText(host, page), sought):
			worded = append(worded, page.Title)
		}
	}

	return append(titled, worded...), nil
}

// readKeptText returns the words of a page as PMT keeps it, in lower case, and "" where it keeps
// none that can be read.
func (s *Service) readKeptText(host string, page listedPage) string {
	address := toPageQuestion(host, page.Title)
	kept, ok := s.client.ReadKept(address)
	if !ok {
		return ""
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if read := s.texts[address]; read.revision == kept.Revision && read.text != "" {
		return read.text
	}

	article, err := parsePage(host, page.Title, kept.Content)
	if err != nil {
		return ""
	}

	s.texts[address] = pageText{revision: kept.Revision, text: strings.ToLower(article.Text)}

	return s.texts[address].text
}

// parsePage returns the article of a page, given what the wiki answered when asked for it.
func parsePage(host, title string, answer []byte) (markup.Article, error) {
	var parsed struct {
		Parse struct{ Text string }
		Error struct{ Info string }
	}
	if err := json.Unmarshal(answer, &parsed); err != nil {
		return markup.Article{}, err
	}
	if parsed.Error.Info != "" {
		return markup.Article{}, errors.New(parsed.Error.Info)
	}

	return markup.ParseHTML(parsed.Parse.Text, markup.ArticleOptions{
		Address: toPageAddress(host, title),
		// A link to a page of the wiki's main space opens that page in PMT. A file, a category or
		// a page asked for with a question is the browser's.
		Opens: func(address *url.URL) string {
			linked := strings.ReplaceAll(strings.TrimPrefix(address.Path, "/"), "_", " ")
			if address.Hostname() != host || address.RawQuery != "" || strings.ContainsAny(linked, ":/") {
				return ""
			}

			return linked
		},
	})
}

// toPageAddress returns where a wiki has a page.
func toPageAddress(host, title string) string {
	return "https://" + host + "/" + url.PathEscape(strings.ReplaceAll(title, " ", "_"))
}

// appendTitles returns titles with those of the pages that fit one of the words by a test, each
// word's in the pages' order, less the titles it holds already.
func appendTitles(titles []string, pages []listedPage, fits func(title, word string) bool, words ...string) []string {
	for _, word := range words {
		for _, page := range pages {
			if word != "" && fits(page.Title, word) && !slices.Contains(titles, page.Title) {
				titles = append(titles, page.Title)
			}
		}
	}

	return titles
}

// holdsFold returns whether a text holds a word, whatever the case of either.
func holdsFold(text, word string) bool {
	return strings.Contains(strings.ToLower(text), strings.ToLower(word))
}
