package search

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/wailsapp/wails/v3/pkg/application"
	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loadorder"
	"paradox-modding-tools/services/workspace"
)

// A TextSearch is what the Search view's form asks for: a text, and the files to look for it in.
type TextSearch struct {
	// Text is looked for as it is written, in any letter case, unless IsRegexp or MatchesCase
	// says otherwise. With IsWholeWord a hit has no letter, digit or underscore beside it.
	Text        string `json:"text"`
	IsRegexp    bool   `json:"isRegexp"`
	MatchesCase bool   `json:"matchesCase"`
	IsWholeWord bool   `json:"isWholeWord"`

	// Include and Exclude are ignore rules with commas between them, as "common/**, *.txt", read
	// against a file's relative path. An empty Include takes every file.
	Include string `json:"include"`
	Exclude string `json:"exclude"`

	// Origins are the mods whose files are searched, with files.OriginVanilla for the game's.
	Origins []string `json:"origins"`

	// Limit is the most hits the search finds before it stops.
	Limit int `json:"limit"`
}

// compile returns the regular expression the search looks for. It returns an error for a search
// with no text, and for a regular expression that does not parse.
func (t TextSearch) compile() (*regexp.Regexp, error) {
	if t.Text == "" {
		return nil, errors.New("type what to search for")
	}

	expression := t.Text
	if !t.IsRegexp {
		expression = regexp.QuoteMeta(expression)
	}
	if !t.MatchesCase {
		expression = "(?i)" + expression
	}

	// Go's error quotes the expression as compiled, with the (?i) PMT added, so only its fault is
	// told.
	compiled, err := regexp.Compile(expression)
	if syntaxErr := (*syntax.Error)(nil); errors.As(err, &syntaxErr) {
		return nil, fmt.Errorf("the regular expression does not parse: %s", syntaxErr.Code)
	}

	return compiled, err
}

// listMatches returns each place a text has what the search looks for, as regexp gives a match
// with its groups. None is empty and none spans two lines.
func (t TextSearch) listMatches(compiled *regexp.Regexp, text string) [][]int {
	isOfWord := func(letter rune) bool {
		return letter == '_' || unicode.IsLetter(letter) || unicode.IsDigit(letter)
	}

	return slices.DeleteFunc(compiled.FindAllStringSubmatchIndex(text, -1), func(match []int) bool {
		start, end := match[0], match[1]
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		after, _ := utf8.DecodeRuneInString(text[end:])

		return start == end || strings.Contains(text[start:end], "\n") ||
			t.IsWholeWord && (isOfWord(before) || isOfWord(after))
	})
}

// filter returns what reports whether the search looks through a file: a text file of one of its
// Origins that its Include and Exclude leave in.
func (t TextSearch) filter() func(files.File) bool {
	parse := func(rules string) files.IgnoreRules {
		lines := strings.Split(rules, ",")
		for position, line := range lines {
			lines[position] = strings.TrimSpace(line)
		}

		return files.ParseIgnoreRules("", strings.Join(lines, "\n"))
	}
	include, exclude := parse(t.Include), parse(t.Exclude)

	return func(file files.File) bool {
		_, isIncluded := include.Match(file.RelativePath, false)
		_, isExcluded := exclude.Match(file.RelativePath, false)

		return file.Format.IsText() && slices.Contains(t.Origins, file.Origin) &&
			(isIncluded || len(include) == 0) && !isExcluded
	}
}

// listFiles returns the files the search looks through, in the order it does: the mods' in load
// order, then the game's.
func (t TextSearch) listFiles(mounts *files.Mounts) []files.File {
	isSearched := t.filter()
	var ofMods, ofGame []files.File
	for position, file := range mounts.Files {
		switch {
		case !mounts.IsListed(int32(position)) || !isSearched(file):
		case file.Origin == files.OriginVanilla:
			ofGame = append(ofGame, file)
		default:
			ofMods = append(ofMods, file)
		}
	}

	return append(ofMods, ofGame...)
}

// A FileHits is one file with the hits of a search in it, in the order written.
type FileHits struct {
	files.File

	Hits []Hit `json:"hits"`

	// IsLimited is whether the search stopped at its Limit in this file. No FileHits follows it.
	IsLimited bool `json:"isLimited"`

	// Refusal is why the search did not run, in the one FileHits it then sends, and "" in any
	// other.
	Refusal string `json:"refusal"`
}

// A Hit is one place a search found.
type Hit struct {
	Range jomini.Range `json:"range"`

	// Line is the line the hit is on without the white space it opens with, and LineRange where
	// the hit is in it. A long line is trimmed around the hit, and "…" marks a trimmed start.
	Line      string       `json:"line"`
	LineRange jomini.Range `json:"lineRange"`
}

// SearchFile returns the hits of a search in one file as its text is now, and none for a file
// the search does not look through. It returns an error for a search that cannot run.
func (s *Service) SearchFile(search TextSearch, path string) (FileHits, error) {
	open, compiled, err := s.verify(search)
	if err != nil {
		return FileHits{}, err
	}

	mounts := open.LoadOrder.Mounts
	position, ok := mounts.FindFile(path)
	if !ok || !search.filter()(mounts.Files[position]) {
		return FileHits{File: files.File{Path: path}}, nil
	}

	return searchFile(open, search, compiled, mounts.Files[position]), nil
}

// Replace writes a text in place of the hits of a search at the sites given, which are those the
// Search view still shows: one hit, a file's or all of them. Only the files of the user's own mods
// change, those open in an editor too, as [workspace.Service.ApplySavedEdit] has it, and it returns
// the edit that undoes it. A file that changed on disk under unsaved text is left out. In place of
// a regular expression's hit, $1 in the text is what its first group matched. It returns an error
// where it would change nothing.
func (s *Service) Replace(search TextSearch, replacement string, shown []document.Site) (loadorder.FileEdit, error) {
	open, compiled, err := s.verify(search)
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	search.Origins = slices.DeleteFunc(slices.Clone(search.Origins), func(origin string) bool {
		mod, ok := open.LoadOrder.FindMod(origin)

		return !ok || mod.IsExternal
	})
	shownRanges := map[string][]jomini.Range{}
	for _, site := range shown {
		foldedPath := files.FoldPath(site.Path)
		shownRanges[foldedPath] = append(shownRanges[foldedPath], site.Range)
	}

	edit := loadorder.FileEdit{Label: fmt.Sprintf("Replace %s with %s", search.Text, replacement)}
	hasSkipped := false
	for _, file := range search.listFiles(open.LoadOrder.Mounts) {
		ranges, isShown := shownRanges[file.FoldedPath]
		if !isShown {
			continue
		}

		// A file that is gone has no hit.
		text, _ := open.ReadNewestText(file.Path)
		lines := jomini.NewLines(text.Text)

		var edits []jomini.Edit
		for _, match := range search.listMatches(compiled, text.Text) {
			span := jomini.Span{Start: match[0], End: match[1]}
			if !slices.Contains(ranges, jomini.ToRange(text.Text, lines, span)) {
				continue
			}

			written := replacement
			if search.IsRegexp {
				written = string(compiled.ExpandString(nil, replacement, text.Text, match))
			}

			edits = append(edits, jomini.Edit{Span: span, Text: written})
		}

		switch {
		case len(edits) == 0:
		case open.HasStaleUnsavedText(file.Path):
			hasSkipped = true
		default:
			edit.Parts = append(edit.Parts, loadorder.MakeTextEdit(file.Path, text, edits))
		}
	}

	if len(edit.Parts) == 0 && hasSkipped {
		return loadorder.FileEdit{}, errors.New("every file that has it changed on disk under unsaved text")
	}
	if len(edit.Parts) == 0 {
		return loadorder.FileEdit{}, errors.New("no file of your own mods has it")
	}

	return s.workspace.ApplySavedEdit(edit)
}

// serveSearch answers one TextSearch on a stream: a FileHits for each file that has a hit, in the
// order of listFiles, until every file is searched, the Limit is reached or the stream closes.
func (s *Service) serveSearch(conn *application.StreamConn) {
	s.working.Add(1)
	defer s.working.Done()
	// The frontend takes the close for the search's end.
	defer func() { _ = conn.Close() }()

	var search TextSearch
	if err := conn.ReceiveJSON(&search); err != nil {
		return // the app window has gone
	}

	open, compiled, err := s.verify(search)
	if err != nil {
		_ = conn.SendJSON(FileHits{Refusal: err.Error()})

		return
	}

	ctx, stop := context.WithCancel(conn.Context())
	defer stop()

	// The files are searched several at once and sent in their order: each is kept until every
	// file before it is sent.
	searched := search.listFiles(open.LoadOrder.Mounts)
	found := make([]*FileHits, len(searched))
	var mu sync.Mutex
	next, left := 0, search.Limit

	files.Each(len(searched), func(_, position int) {
		if ctx.Err() != nil {
			return
		}

		fileHits := searchFile(open, search, compiled, searched[position])

		mu.Lock()
		defer mu.Unlock()

		found[position] = &fileHits
		for ; next < len(found) && found[next] != nil && ctx.Err() == nil; next++ {
			sent := found[next]
			found[next] = &FileHits{}
			if len(sent.Hits) == 0 {
				continue
			}

			if len(sent.Hits) >= left {
				sent.Hits, sent.IsLimited = sent.Hits[:left], true
			}
			left -= len(sent.Hits)

			// It fails once the app window has closed the stream.
			if conn.SendJSON(sent) != nil || sent.IsLimited {
				stop()
			}
		}
	})
}

// verify returns the open workspace and the regular expression of a search that can run.
func (s *Service) verify(search TextSearch) (*workspace.OpenWorkspace, *regexp.Regexp, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return nil, nil, err
	}

	compiled, err := search.compile()

	return open, compiled, err
}

// searchFile returns a file's hits as its text is now. A file that cannot be read has none.
func searchFile(open *workspace.OpenWorkspace, search TextSearch, compiled *regexp.Regexp, file files.File) FileHits {
	found := FileHits{File: file}
	text, _ := open.ReadNewestText(file.Path)

	matches := search.listMatches(compiled, text.Text)
	if len(matches) == 0 {
		return found
	}

	lines := jomini.NewLines(text.Text)
	for _, match := range matches {
		found.Hits = append(found.Hits, makeHit(text.Text, lines, jomini.Span{Start: match[0], End: match[1]}))
	}

	return found
}

// makeHit returns the hit at a span of a text.
func makeHit(text string, lines jomini.Lines, span jomini.Span) Hit {
	// How much of a line stands before the hit where the line is trimmed, and how much of a line
	// a hit shows, in bytes.
	const before, shownLength = 30, 200

	found := jomini.ToRange(text, lines, span)
	lineSpan := lines.Span(found.StartLine - 1)
	line := text[lineSpan.Start:lineSpan.End]

	start, mark := len(line)-len(strings.TrimLeft(line, " \t")), ""
	if lead := span.Start - lineSpan.Start - before; lead > start {
		for start, mark = lead, "…"; !utf8.RuneStart(line[start]); start++ {
		}
	}

	end := min(len(line), max(start+shownLength, span.End-lineSpan.Start))
	for end < len(line) && !utf8.RuneStart(line[end]) {
		end++
	}

	shown, offset := mark+line[start:end], len(mark)-lineSpan.Start-start
	inLine := jomini.Span{Start: span.Start + offset, End: span.End + offset}

	return Hit{Range: found, Line: shown, LineRange: jomini.ToRange(shown, jomini.NewLines(shown), inLine)}
}
