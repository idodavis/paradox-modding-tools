package editor

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loadorder"
	"paradox-modding-tools/internal/schema"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

// A Hint is words an editor shows after a place in the code.
type Hint struct {
	Line   int    `json:"line"`
	Column int    `json:"column"`
	Text   string `json:"text"`
}

// A FileColor is a color a file writes, with the range of the block that writes it.
type FileColor struct {
	Range jomini.Range `json:"range"`
	Color jomini.Color `json:"color"`
}

// ListTokens returns the words of a file that begin on the lines from first to last, as an editor
// counts them, each with what it is, the way an editor takes semantic tokens: five numbers a word.
// They are how many lines it is below the word before it, how many columns it begins after that
// word, or after the start of its line where that is another, its length, the place of what it is
// among ListCategories, and 0. A file that is no script, GUI or localization file has none.
func (s *Service) ListTokens(path string, first, last int) ([]uint32, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return nil, err
	}

	tokens := open.LoadOrder.FindDocument(path).ListTokens(first, last)
	numbers := make([]uint32, 0, 5*len(tokens))
	before := jomini.Range{StartLine: 1, StartColumn: 1}
	for _, token := range tokens {
		at := token.Range
		if at.StartLine != before.StartLine {
			before.StartColumn = 1
		}

		numbers = append(numbers,
			uint32(at.StartLine-before.StartLine), uint32(at.StartColumn-before.StartColumn),
			uint32(at.EndColumn-at.StartColumn), uint32(token.Category-1), 0)
		before = at
	}

	return numbers, nil
}

// ListCategories returns what a word of ListTokens may be, in the order its numbers count them
// from 0, each a document.Category. They are numbers, since JSON writes a list of a type that is a
// byte as one text.
func (s *Service) ListCategories() []int {
	// CategoryIcon is the last of them.
	categories := make([]int, document.CategoryIcon)
	for position := range categories {
		categories[position] = position + 1
	}

	return categories
}

// ListHints returns what an editor shows beside the code of a script or GUI file, for the lines
// from first to last: after each localization key, its text, unless Settings turns those off, and
// after each date given to a key that takes one, the date in words, by the calendar of the file's
// mod.
func (s *Service) ListHints(path string, first, last int) ([]Hint, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return nil, err
	}

	walked := open.LoadOrder.FindDocument(path)
	if walked.Tree == nil {
		return nil, nil
	}

	hints := listDateHints(walked.Records, first, last, findCalendar(open, path))
	if !readSetting[bool](s.config.Config(), open, app.TextHintsSetting) {
		return hints, nil
	}

	for _, occurrence := range walked.Occurrences {
		at := occurrence.Site.Range
		isText := occurrence.Database == schema.ValueLocalization && occurrence.Role == document.RoleRefers
		if !isText || at.EndLine < first || at.EndLine > last {
			continue
		}

		// The hint stands after the quote that closes the key.
		end := jomini.ToOffset(walked.Tree.Text, walked.Tree.Lines, at.EndLine, at.EndColumn)
		if strings.HasPrefix(walked.Tree.Text[end:], `"`) {
			at.EndColumn++
		}

		if text := describeText(open.LoadOrder, occurrence); text != "" {
			hints = append(hints, Hint{Line: at.EndLine, Column: at.EndColumn, Text: text})
		}
	}

	return hints, nil
}

// ListFolds returns the range of each block of a script or GUI file that spans lines.
func (s *Service) ListFolds(path string) ([]jomini.Range, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return nil, err
	}

	tree := open.LoadOrder.FindDocument(path).Tree
	if tree == nil {
		return nil, nil
	}

	var folds []jomini.Range
	for _, block := range tree.ListFolds() {
		folds = append(folds, jomini.ToRange(tree.Text, tree.Lines, block))
	}

	return folds, nil
}

// ListColors returns each color a script or GUI file writes as a block, as rgb { 255 0 0 }.
func (s *Service) ListColors(path string) ([]FileColor, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return nil, err
	}

	tree := open.LoadOrder.FindDocument(path).Tree
	if tree == nil {
		return nil, nil
	}

	var colors []FileColor
	for statement := int32(1); int(statement) < len(tree.Statements); statement++ {
		if color, ok := tree.ToColor(statement); ok {
			written := tree.Statements[statement].ResolveValueSpan()
			colors = append(colors, FileColor{Range: jomini.ToRange(tree.Text, tree.Lines, written), Color: color})
		}
	}

	return colors, nil
}

// listDateHints returns a hint after each date given to a key that takes one, among the records
// and those in them that reach the lines from first to last.
func listDateHints(records []document.Record, first, last int, calendar app.Mod) []Hint {
	var hints []Hint
	for _, record := range records {
		at := record.Site.Range
		if at.EndLine < first || at.StartLine > last {
			continue
		}

		if date, ok := findDate(record); ok {
			hints = append(hints, Hint{Line: at.EndLine, Column: at.EndColumn, Text: describeDate(calendar, date)})
		}

		hints = append(hints, listDateHints(record.Records, first, last, calendar)...)
	}

	return hints
}

// findCalendar returns the mod of a file, whose calendar the file's dates are said in, and the
// zero Mod for a file of the game.
func findCalendar(open *workspace.OpenWorkspace, path string) app.Mod {
	root, _ := open.LoadOrder.Mounts.FindRoot(path)
	position := slices.IndexFunc(open.Mods, func(mod workspace.Mod) bool { return mod.ID == root.Origin })
	if position < 0 {
		return app.Mod{}
	}

	return open.Mods[position].Mod
}

// findDate returns the date a record's plain value writes where its key takes one, and false for
// any other value and for a date no calendar has.
func findDate(record document.Record) (jomini.GameDate, bool) {
	date, ok := jomini.ParseGameDate(record.Value)

	return date, ok && date.IsValid() && record.Field != nil && record.Field.Value == schema.ValueDate
}

// describeDate returns a date in words, as 15 September 1066, with the months and the era of a
// mod's calendar where it has them. A day that is not written is left out.
func describeDate(calendar app.Mod, date jomini.GameDate) string {
	var words []string
	if date.Day > 0 {
		words = append(words, strconv.Itoa(date.Day))
	}

	month := time.Month(date.Month).String()
	if len(calendar.Months) == 12 {
		month = calendar.Months[date.Month-1]
	}

	words = append(words, month, strconv.Itoa(date.Year))

	// The era is the last that has begun by the date's year.
	era := app.Era{}
	for _, other := range calendar.Eras {
		if other.Year <= date.Year && (era.Name == "" || other.Year > era.Year) {
			era = other
		}
	}

	if era.Name != "" {
		words = append(words, era.Name)
	}

	return strings.Join(words, " ")
}

// describeText returns what a hint says of a reference to a localization key: its text in quotes,
// cut where it is long, and "no text yet" where no language has one. It is "" where only another
// language than the workspace's has it, and for a key that need not have a text.
func describeText(loadOrder *loadorder.LoadOrder, reference document.Occurrence) string {
	const shownLength = 60

	localization, ok := loadOrder.Lookup(reference.Database, reference.Key, reference.Site.Path)
	switch {
	case !ok && reference.Optional, ok && localization.Title == "":
		return ""
	case !ok:
		return "no text yet"
	}

	text := localization.Title
	if letters := []rune(text); len(letters) > shownLength {
		text = string(letters[:shownLength]) + "…"
	}

	return `"` + text + `"`
}
