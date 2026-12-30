// Package search is Code's text and file search service.
//
// [Service.SearchText] searches text files across the chosen origins in parallel, streaming each
// file's matches as [EventHits] and stopping at 10,000 hits or when [Service.StopSearch] or a newer
// search cancels it. [Service.SearchFile] returns the matches in one file, [Service.ReplaceText]
// replaces matches across closed mod files while preserving each file's text encoding, and
// [Service.SearchFiles] ranks workspace files by path for Go to File.
//
// Unreadable files are skipped during search, while [Service.ReplaceText] stops at the first file
// it cannot read or write and reports how many open editor buffers were skipped.
package search

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sync/errgroup"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/match"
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
	Origins   []string `json:"origins" jsonschema:"origins to search by mod id or vanilla; mods only if empty"`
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
	position, ok := ws.Index.FindFile(filePath)
	if !ok || !ws.Index.IsListed(position) || !makeFileFilter(search)(ws.Index.Files[position]) {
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

// ReplaceText replaces every match of search across closed mod files and returns the number of
// replacements made. Open editor buffers with matches are skipped and reported in the returned
// error.
func (s *Service) ReplaceText(search TextSearch, replacement string) (int, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return 0, err
	}

	compiled, err := compileTextSearch(search)
	if err != nil {
		return 0, err
	}

	if !search.IsRegexp {
		replacement = strings.ReplaceAll(replacement, "$", "$$")
	}

	count, openFiles := 0, 0
	var failure error
	for _, file := range listSearchedFiles(ws.Index, search) {
		if file.Origin == game.OriginVanilla {
			continue
		}

		if text, open := ws.LookupBuffer(file.Path); open {
			if len(findMatches(text, jomini.NewLines(text), compiled, search.WholeWord)) > 0 {
				openFiles++
			}

			continue
		}

		fileCount, err := s.replaceFile(file.Path, compiled, search.WholeWord, replacement)
		count += fileCount
		if err != nil {
			failure = err

			break
		}
	}

	if openFiles > 0 {
		failure = errors.Join(failure, fmt.Errorf("files open in the editor were skipped: %d", openFiles))
	}

	return count, failure
}

// SearchFiles returns up to limit workspace files matching searchText, ranking better path fits and
// mod files ahead of vanilla files.
func (s *Service) SearchFiles(searchText string, limit int) []workspace.Place {
	if limit <= 0 {
		return []workspace.Place{}
	}

	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil
	}

	positions := slices.Concat(ws.Index.ListOwnFiles(), ws.Install.ListOwnFiles())
	parsed := match.ParseSearch(searchText)
	hits := match.List(
		parsed,
		slices.Values(positions),
		func(pos int32) []string {
			return []string{ws.Index.Files[pos].RelativePath}
		},
		func(first, second int32) int {
			firstMod := ws.Index.Files[first].Origin != game.OriginVanilla
			secondMod := ws.Index.Files[second].Origin != game.OriginVanilla
			if firstMod != secondMod {
				if firstMod {
					return -1
				}

				return 1
			}

			return 0
		},
		limit,
	)

	places := make([]workspace.Place, len(hits))
	for i, hit := range hits {
		places[i] = ws.Locate(ws.Index.Files[hit.Choice].Path)
	}

	return places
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

	for _, file := range listSearchedFiles(ws.Index, search) {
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

func listSearchedFiles(modIndex *index.Index, search TextSearch) []game.File {
	isSearched := makeFileFilter(search)
	var own, vanilla []game.File
	for pos, file := range modIndex.Files {
		if !modIndex.IsListed(int32(pos)) || !isSearched(file) {
			continue
		}

		if file.Origin == game.OriginVanilla {
			vanilla = append(vanilla, file)
		} else {
			own = append(own, file)
		}
	}

	return slices.Concat(own, vanilla)
}

func makeFileFilter(search TextSearch) func(file game.File) bool {
	include, exclude := parseGlobs(search.Include), parseGlobs(search.Exclude)

	return func(file game.File) bool {
		searched := file.Origin != game.OriginVanilla
		if len(search.Origins) > 0 {
			searched = slices.Contains(search.Origins, file.Origin)
		}

		if !searched || !file.Format.IsText() {
			return false
		}

		return (include == nil || include.Match(file.RelativePath, false)) &&
			!exclude.Match(file.RelativePath, false)
	}
}

func parseGlobs(text string) files.Ignore {
	var rules strings.Builder
	depth := 0
	for _, char := range text {
		switch {
		case char == '{':
			depth++
		case char == '}':
			depth = max(depth-1, 0)
		case char == ',' && depth == 0:
			char = '\n'
		}

		rules.WriteRune(char)
	}

	return files.ParseIgnore(rules.String())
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

func (s *Service) replaceFile(
	filePath string,
	compiled *regexp.Regexp,
	wholeWord bool,
	replacement string,
) (int, error) {
	text, err := files.ReadText(filePath)
	if err != nil {
		return 0, err
	}

	matches := findMatches(text.Text, jomini.NewLines(text.Text), compiled, wholeWord)
	if len(matches) == 0 {
		return 0, nil
	}

	var replaced strings.Builder
	last := 0
	for _, found := range matches {
		replaced.WriteString(text.Text[last:found[0]])
		replaced.Write(compiled.ExpandString(nil, replacement, text.Text, found))
		last = found[1]
	}

	replaced.WriteString(text.Text[last:])
	text.Text = replaced.String()

	return len(matches), s.Workspace.Write(filePath, text)
}
