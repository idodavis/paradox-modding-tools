// Package search is Code's text and file search service.
//
// [Service.SearchText] searches text files across the chosen origins in parallel, streaming each
// file's matches as [EventHits] and stopping at 10,000 hits or when [Service.StopSearch] or a newer
// search cancels it. [Service.SearchFile] returns the matches in one file, [Service.ReplaceText]
// returns the edits that replace matches across the user's own mods and folders, for the frontend
// to apply, and [Service.SearchFiles] ranks workspace files by path for Go to File. In a folder
// that is no mod, none of them reads a hidden folder or a file that git ignores.
//
// Unreadable files are skipped during search, while [Service.ReplaceText] fails at the first file
// it cannot read.
package search

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sync/errgroup"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/match"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

// EventHits is sent with one file's matches as [Service.SearchText] finds them.
const EventHits = "search:hits"

const maxHits = 10000

func init() {
	application.RegisterEvent[Hits](EventHits)
}

// A Service runs text searches, file replacements and file-path searches over the open workspace.
type Service struct {
	Workspace *workspace.Service

	mu   sync.Mutex
	stop chan struct{}
}

// A TextSearch specifies what text or regular expression to find and which files to search.
type TextSearch struct {
	Text      string   `json:"text" jsonschema:"the text to find, or a regular expression when isRegexp is true"`
	IsRegexp  bool     `json:"isRegexp" jsonschema:"whether the text is a regular expression"`
	MatchCase bool     `json:"matchCase" jsonschema:"whether letter case must match"`
	WholeWord bool     `json:"wholeWord" jsonschema:"whether a match must be a whole word"`
	Include   string   `json:"include" jsonschema:"comma-separated glob patterns of files to search; all if empty"`
	Exclude   string   `json:"exclude" jsonschema:"comma-separated glob patterns of files to skip"`
	Origins   []string `json:"origins" jsonschema:"ids of mods and folders to search, or vanilla; all but vanilla if empty"`
}

// Hits holds the search matches found in one workspace file.
type Hits struct {
	Place workspace.Place  `json:"place"`
	Hits  []workspace.Site `json:"hits"`
}

type hitTally struct {
	mu      sync.Mutex
	count   int
	limit   int
	receive func(Hits)
}

// ServiceShutdown cancels any running text search.
func (s *Service) ServiceShutdown() error {
	s.setStop(nil)

	return nil
}

// SearchText runs search across the open workspace and emits each matching file's hits on
// [EventHits]. It reports true when the 10,000-hit cap stopped the search.
func (s *Service) SearchText(search TextSearch) (bool, error) {
	stop := make(chan struct{})
	s.setStop(stop)

	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return false, err
	}

	return runTextSearch(ws, search, stop, &hitTally{
		limit: maxHits,
		receive: func(hits Hits) {
			application.Get().Event.Emit(EventHits, hits)
		},
	})
}

// CollectText runs search synchronously against ws and returns up to limit total hits across files.
//
//wails:ignore
func CollectText(
	ws *workspace.Workspace,
	search TextSearch,
	limit int,
	stop <-chan struct{},
) ([]Hits, bool, error) {
	collected := []Hits{}
	full, err := runTextSearch(ws, search, stop, &hitTally{
		limit: limit,
		receive: func(hits Hits) {
			collected = append(collected, hits)
		},
	})

	return collected, full, err
}

// StopSearch cancels the active text search, if any.
func (s *Service) StopSearch() {
	s.setStop(nil)
}

// SearchFile returns the matches for search in filePath alone.
func (s *Service) SearchFile(search TextSearch, filePath string) (Hits, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return Hits{}, err
	}

	compiled, err := compileTextSearch(search)
	if err != nil {
		return Hits{}, err
	}

	place := ws.Locate(filePath)
	if !search.hasOrigin(place.Origin) || !makeFileFilter(search)(place.File) || !isListed(ws, place) {
		return Hits{Place: place}, nil
	}

	source, err := ws.LoadSource(filePath)
	if err != nil {
		return Hits{Place: place}, nil
	}

	return Hits{
		Place: place,
		Hits:  findSites(source, compiled, search.WholeWord),
	}, nil
}

// isListed reports whether a file is among those of its mod, its folder or the game.
func isListed(ws *workspace.Workspace, place workspace.Place) bool {
	if position, ok := ws.Index.FindFile(place.Path); ok {
		return ws.Index.IsListed(position)
	}

	return slices.ContainsFunc(ws.Folders, func(folder app.PlainFolder) bool {
		return folder.ID == place.Origin &&
			slices.ContainsFunc(ws.ListFolderFiles(folder), func(file game.File) bool {
				return file.FoldedPath == place.FoldedPath
			})
	})
}

// ReplaceText returns the edits that replace every match of search in the user's own mods and
// folders, unsaved text included.
func (s *Service) ReplaceText(search TextSearch, replacement string) ([]workspace.FileEdit, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, err
	}

	compiled, err := compileTextSearch(search)
	if err != nil {
		return nil, err
	}

	if !search.IsRegexp {
		replacement = strings.ReplaceAll(replacement, "$", "$$")
	}

	var edits []workspace.FileEdit
	for _, file := range listSearchedFiles(ws, search) {
		if ws.Locate(file.Path).ReadOnly {
			continue
		}

		source, err := ws.LoadSource(file.Path)
		if errors.Is(err, files.ErrBinary) {
			continue // a folder that is no mod may have any file, whatever its name says
		}

		if err != nil {
			return nil, err
		}

		lines := jomini.NewLines(source)
		var changes []jomini.Edit
		for _, found := range findMatches(source, lines, compiled, search.WholeWord) {
			changes = append(changes, jomini.Edit{
				Span: jomini.Span{Start: found[0], End: found[1]},
				Text: string(compiled.ExpandString(nil, replacement, source, found)),
			})
		}

		if len(changes) > 0 {
			fileEdits := workspace.ToEdits(source, lines, changes)
			edits = append(edits, workspace.MakeFileEdit(file.Path, source, fileEdits))
		}
	}

	return edits, nil
}

// SearchFiles returns up to limit workspace files matching searchText. Of two that fit as well, a
// mod's file is ahead of one in a folder that is no mod, and that ahead of a vanilla file.
func (s *Service) SearchFiles(searchText string, limit int) []workspace.Place {
	if limit <= 0 {
		return []workspace.Place{}
	}

	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil
	}

	ranks := map[string]int{game.OriginVanilla: 2}
	for _, folder := range ws.Folders {
		ranks[folder.ID] = 1
	}

	hits := match.List(
		match.ParseSearch(searchText),
		slices.Values(listFiles(ws, func(string) bool { return true })),
		func(file *game.File) []string { return []string{file.RelativePath} },
		func(first, second *game.File) int { return ranks[first.Origin] - ranks[second.Origin] },
		limit,
	)

	places := make([]workspace.Place, len(hits))
	for i, hit := range hits {
		places[i] = ws.Locate(hit.Choice.Path)
	}

	return places
}

// listFiles returns the files of the origins asked for: those of the mods, a disabled one's too,
// then of the folders that are no mods, then of the game.
func listFiles(
	ws *workspace.Workspace, hasOrigin func(origin string) bool,
) []*game.File {
	var listed []*game.File
	for _, pos := range ws.Index.ListScanned() {
		if file := &ws.Index.Files[pos]; hasOrigin(file.Origin) {
			listed = append(listed, file)
		}
	}

	for _, folder := range ws.Folders {
		if !hasOrigin(folder.ID) {
			continue
		}

		folderFiles := ws.ListFolderFiles(folder)
		for pos := range folderFiles {
			listed = append(listed, &folderFiles[pos])
		}
	}

	if hasOrigin(game.OriginVanilla) {
		for _, pos := range ws.Install.ListOwnFiles() {
			listed = append(listed, &ws.Install.Files[pos])
		}
	}

	return listed
}

func (s *Service) setStop(stop chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.stop != nil {
		close(s.stop)
	}

	s.stop = stop
}

func runTextSearch(
	ws *workspace.Workspace,
	search TextSearch,
	stop <-chan struct{},
	tally *hitTally,
) (bool, error) {
	compiled, err := compileTextSearch(search)
	if err != nil {
		return false, err
	}

	var group errgroup.Group
	group.SetLimit(files.Workers)
	quickTest := makeQuickTest(search)

	for _, file := range listSearchedFiles(ws, search) {
		if isClosed(stop) || tally.isFull() {
			break
		}

		group.Go(func() error {
			source, err := ws.LoadSource(file.Path)
			if err != nil || !quickTest(source) {
				return nil
			}

			if sites := findSites(source, compiled, search.WholeWord); len(sites) > 0 && !isClosed(stop) {
				tally.send(Hits{Place: ws.Locate(file.Path), Hits: sites})
			}

			return nil
		})
	}

	_ = group.Wait()

	return tally.isFull(), nil
}

func compileTextSearch(search TextSearch) (*regexp.Regexp, error) {
	if search.Text == "" {
		return nil, errors.New("the search text is empty")
	}

	expr := search.Text
	if !search.IsRegexp {
		expr = regexp.QuoteMeta(expr)
	}

	if !search.MatchCase {
		expr = "(?i)" + expr
	}

	return regexp.Compile(expr)
}

func makeQuickTest(search TextSearch) func(text string) bool {
	lower := strings.ToLower(search.Text)
	switch {
	case search.IsRegexp:
		return func(string) bool { return true }
	case search.MatchCase:
		return func(text string) bool { return strings.Contains(text, search.Text) }
	case utf8.RuneCountInString(lower) != len(lower):
		return func(text string) bool { return strings.Contains(strings.ToLower(text), lower) }
	default:
		return func(text string) bool { return containsFoldASCII(text, lower) }
	}
}

func containsFoldASCII(text, piece string) bool {
	first := piece[:1] + strings.ToUpper(piece[:1])
	for len(text) >= len(piece) {
		offset := strings.IndexAny(text, first)
		if offset < 0 || len(text)-offset < len(piece) {
			return false
		}

		if strings.EqualFold(text[offset:offset+len(piece)], piece) {
			return true
		}

		text = text[offset+1:]
	}

	return false
}

// listSearchedFiles returns the files a search reads.
func listSearchedFiles(ws *workspace.Workspace, search TextSearch) []game.File {
	isSearched := makeFileFilter(search)
	var searched []game.File
	for _, file := range listFiles(ws, search.hasOrigin) {
		if isSearched(*file) {
			searched = append(searched, *file)
		}
	}

	return searched
}

func (s TextSearch) hasOrigin(origin string) bool {
	if len(s.Origins) == 0 {
		return origin != game.OriginVanilla
	}

	return slices.Contains(s.Origins, origin)
}

func makeFileFilter(search TextSearch) func(file game.File) bool {
	include, exclude := parseGlobs(search.Include), parseGlobs(search.Exclude)

	return func(file game.File) bool {
		return file.Format.IsText() &&
			(include == nil || include.Match(file.RelativePath, false)) &&
			!exclude.Match(file.RelativePath, false)
	}
}

// parseGlobs parses patterns that commas part. A backslash takes a character as it is.
func parseGlobs(text string) files.Ignore {
	var rules strings.Builder
	depth, isEscaped := 0, false
	for _, char := range text {
		wasEscaped := isEscaped
		isEscaped = char == '\\' && !wasEscaped
		switch {
		case wasEscaped:

		case char == '{':
			depth++
		case char == '}':
			depth = max(depth-1, 0)
		case char == ',' && depth == 0:
			char = '\n'
		}

		rules.WriteRune(char)
	}

	return files.ParseGlobs(rules.String())
}

func findSites(source string, compiled *regexp.Regexp, wholeWord bool) []workspace.Site {
	lines := jomini.NewLines(source)
	matches := findMatches(source, lines, compiled, wholeWord)
	sites := make([]workspace.Site, 0, len(matches))
	for _, found := range matches {
		span := jomini.Span{Start: found[0], End: found[1]}
		sites = append(sites, workspace.LocateSpan(workspace.Place{}, source, lines, span))
	}

	return sites
}

func findMatches(
	text string,
	lines jomini.Lines,
	compiled *regexp.Regexp,
	wholeWord bool,
) [][]int {
	var matches [][]int
	for line := range lines.CountLines() {
		span := lines.LineSpan(line)
		content := text[span.Start:span.End]
		for _, found := range compiled.FindAllStringSubmatchIndex(content, -1) {
			if found[0] == found[1] || (wholeWord && !isWholeWord(content, found[0], found[1])) {
				continue
			}

			for pos, offset := range found {
				if offset >= 0 {
					found[pos] = offset + span.Start
				}
			}

			matches = append(matches, found)
		}
	}

	return matches
}

func isWholeWord(content string, start, end int) bool {
	inWord := func(char rune) bool {
		return unicode.IsLetter(char) || unicode.IsDigit(char) || char == '_'
	}

	before, _ := utf8.DecodeLastRuneInString(content[:start])
	after, _ := utf8.DecodeRuneInString(content[end:])

	return !inWord(before) && !inWord(after)
}

func (t *hitTally) send(hits Hits) {
	t.mu.Lock()
	defer t.mu.Unlock()

	hits.Hits = hits.Hits[:min(len(hits.Hits), t.limit-t.count)]
	if len(hits.Hits) == 0 {
		return
	}

	t.count += len(hits.Hits)
	t.receive(hits)
}

func (t *hitTally) isFull() bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	return t.count >= t.limit
}

func isClosed(stop <-chan struct{}) bool {
	select {
	case <-stop:
		return true
	default:
		return false
	}
}
