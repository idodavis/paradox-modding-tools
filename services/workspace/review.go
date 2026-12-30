package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
)

// Hunk is one run of lines an edit changed in a file.
type Hunk struct {
	Before []string `json:"before"`
	After  []string `json:"after"`
}

// Review is a file under review as the Code page lists it.
type Review struct {
	Place
	Added   int `json:"added"`
	Removed int `json:"removed"`
}

type fileReview struct {
	path     string
	baseline string
	isNew    bool
	turns    []turnText
}

type turnText struct {
	turn string
	text string
}

const (
	unsavedText = "it has unsaved text in the editor: save or revert it first"
	tabSpaces   = "  "
)

// TrackEdits starts or extends the review of a file edited by a coding agent during turn.
func (s *Service) TrackEdits(path string, edits [][]Hunk, isNew bool, turn string) error {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return err
	}

	place := ws.Locate(path)
	if err := ws.verifyWritable(place); err != nil {
		return err
	}

	review, err := ws.findReview(path)
	isTracked := err == nil
	if isTracked && review.findTurn(turn) >= 0 {
		return nil
	}

	turnBaseline, err := revertFile(path, edits, isNew)
	if err != nil && isTracked {
		return nil
	}

	if err != nil {
		return err
	}

	key := files.FoldPath(path)
	ws.state.reviewsMu.Lock()
	review, isTracked = ws.state.reviews[key]
	if !isTracked {
		review = fileReview{path: path, baseline: turnBaseline, isNew: isNew}
	}

	if review.findTurn(turn) < 0 {
		review.turns = append(review.turns, turnText{turn: turn, text: turnBaseline})
		ws.state.reviews[key] = review
	}
	ws.state.reviewsMu.Unlock()

	if !isTracked {
		if place.Root == "" && ws.state.watcher != nil {
			_ = ws.state.watcher.notifier.Add(filepath.Dir(path))
		}

		application.Get().Event.Emit(EventReviewChanged, path)
	}

	return nil
}

// ListReviews returns the files under review, sorted by path, with added and removed line counts.
func (s *Service) ListReviews() []Review {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return nil
	}

	ws.state.reviewsMu.Lock()
	listed := slices.Collect(maps.Values(ws.state.reviews))
	ws.state.reviewsMu.Unlock()

	slices.SortFunc(listed, func(first, second fileReview) int {
		return strings.Compare(first.path, second.path)
	})

	reviews := make([]Review, len(listed))
	for position, review := range listed {
		text, _ := files.ReadText(review.path)
		reviews[position] = Review{Place: ws.Locate(review.path)}
		reviews[position].Added, reviews[position].Removed = files.CountLines(
			unifyEndings(review.baseline),
			unifyEndings(text.Text),
		)
	}

	return reviews
}

// Baseline returns a reviewed file's baseline text.
func (s *Service) Baseline(path string) (string, error) {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return "", err
	}

	review, err := ws.findReview(path)

	return review.baseline, err
}

// SetBaseline replaces a file's baseline text, ending the review if it matches the file on disk.
func (s *Service) SetBaseline(path, text string) error {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return err
	}

	review, err := ws.findReview(path)
	if err != nil {
		return err
	}

	review.baseline = text
	if review.isSettled() {
		ws.endReview(path)

		return nil
	}

	ws.state.reviewsMu.Lock()
	ws.state.reviews[files.FoldPath(path)] = review
	ws.state.reviewsMu.Unlock()

	application.Get().Event.Emit(EventReviewChanged, path)

	return nil
}

// KeepFile ends a file's review and leaves the file on disk as written.
func (s *Service) KeepFile(path string) error {
	ws, err := s.OpenWorkspace()
	if err != nil {
		return err
	}

	ws.endReview(path)

	return nil
}

// UndoFile reverts an agent's edits to path back to turn (or the full baseline when turn is "").
func (s *Service) UndoFile(path, turn string) error {
	ws, err := s.FindWritable(path)
	if err != nil {
		return err
	}

	review, err := ws.findReview(path)
	if err != nil {
		return err
	}

	position := review.findTurn(turn)
	if turn != "" && position < 0 {
		return fmt.Errorf("%s was not changed in that turn", path)
	}

	text, err := ws.readSaved(path)
	if err != nil {
		return err
	}

	if position > 0 {
		turnBaseline := review.turns[position].text
		if err := s.Write(path, files.Text{Text: turnBaseline, Encoding: text.Encoding}); err != nil {
			return err
		}

		review.turns = review.turns[:position]
		ws.state.reviewsMu.Lock()
		ws.state.reviews[files.FoldPath(path)] = review
		ws.state.reviewsMu.Unlock()

		return nil
	}

	if review.isNew {
		_, err = s.Delete(path)
	} else {
		err = s.Write(path, files.Text{Text: review.baseline, Encoding: text.Encoding})
	}

	if err != nil {
		return err
	}

	ws.endReview(path)

	return nil
}

func (f fileReview) findTurn(turn string) int {
	return slices.IndexFunc(f.turns, func(entry turnText) bool {
		return turn != "" && entry.turn == turn
	})
}

func (w *Workspace) readSaved(path string) (files.Text, error) {
	text, err := files.ReadText(path)
	if err != nil {
		return files.Text{}, err
	}

	unsaved, isOpen := w.LookupBuffer(path)
	if isOpen && unifyEndings(unsaved) != unifyEndings(text.Text) {
		return files.Text{}, errors.New(unsavedText)
	}

	return text, nil
}

func (f fileReview) isSettled() bool {
	text, err := files.ReadText(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return f.isNew || f.baseline == ""
	}

	return err == nil && unifyEndings(text.Text) == unifyEndings(f.baseline)
}

func unifyEndings(text string) string {
	return strings.ReplaceAll(text, "\r\n", "\n")
}

func (w *Workspace) findReview(path string) (fileReview, error) {
	w.state.reviewsMu.Lock()
	defer w.state.reviewsMu.Unlock()

	review, ok := w.state.reviews[files.FoldPath(path)]
	if !ok {
		return fileReview{}, fmt.Errorf("%s is not under review", path)
	}

	return review, nil
}

func (w *Workspace) endReview(path string) {
	key := files.FoldPath(path)

	w.state.reviewsMu.Lock()
	_, isTracked := w.state.reviews[key]
	delete(w.state.reviews, key)
	w.state.reviewsMu.Unlock()

	if isTracked {
		application.Get().Event.Emit(EventReviewChanged, path)
	}
}

func (w *Workspace) settleReviews(changes []FileChange) {
	for _, change := range changes {
		review, err := w.findReview(change.Path)
		if err != nil {
			continue
		}

		if review.isSettled() {
			w.endReview(change.Path)

			continue
		}

		application.Get().Event.Emit(EventReviewChanged, change.Path)
	}
}

func revertFile(path string, edits [][]Hunk, isNew bool) (string, error) {
	if isNew && !files.IsFile(path) {
		return "", nil
	}

	text, err := files.ReadText(path)
	if err != nil {
		return "", err
	}

	lines, err := revertEdits(text.Text, edits)
	if err != nil {
		return "", err
	}

	return strings.Join(lines, jomini.LineEnding(text.Text)), nil
}

func revertEdits(text string, edits [][]Hunk) ([]string, error) {
	var lines []string
	if text != "" {
		lines = strings.Split(unifyEndings(text), "\n")
	}

	var err error
	for _, hunks := range slices.Backward(edits) {
		if len(hunks) == 0 {
			return nil, errors.New("the agent sent no lines for one of its edits")
		}

		for _, hunk := range slices.Backward(hunks) {
			if lines, err = revertHunk(lines, hunk); err != nil {
				return nil, err
			}
		}
	}

	return lines, nil
}

func revertHunk(lines []string, hunk Hunk) ([]string, error) {
	starts := listStarts(lines, hunk.After)
	switch {
	case len(starts) == 1:
		start, end := starts[0], starts[0]+len(hunk.After)

		return slices.Concat(lines[:start], restoreLines(hunk, lines[start:end]), lines[end:]), nil

	case len(starts) > 1:
		return nil, errors.New("its edited lines are in it more than once")

	case len(hunk.Before) > 0 && len(listStarts(lines, hunk.Before)) == 1:
		return lines, nil
	}

	return nil, errors.New("it changed since the agent's edit")
}

func listStarts(lines, run []string) []int {
	var starts []int
	for start := range lines {
		if start+len(run) <= len(lines) && slices.EqualFunc(lines[start:start+len(run)], run, isSameLine) {
			starts = append(starts, start)
		}
	}

	return starts
}

func isSameLine(fileLine, diffLine string) bool {
	return fileLine == diffLine || strings.ReplaceAll(fileLine, "\t", tabSpaces) == diffLine
}

func restoreLines(hunk Hunk, fileLines []string) []string {
	own := make(map[string]string, len(hunk.After))
	hasTabs := false
	for offset, line := range hunk.After {
		own[line] = fileLines[offset]
		hasTabs = hasTabs || fileLines[offset] != line
	}

	lines := make([]string, len(hunk.Before))
	for position, line := range hunk.Before {
		fileLine, isOwn := own[line]
		switch {
		case isOwn:
			lines[position] = fileLine

		case hasTabs:
			pairs := (len(line) - len(strings.TrimLeft(line, " "))) / len(tabSpaces)
			lines[position] = strings.Repeat("\t", pairs) + line[pairs*len(tabSpaces):]

		default:
			lines[position] = line
		}
	}

	return lines
}
