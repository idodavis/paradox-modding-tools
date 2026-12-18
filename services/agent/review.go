package agent

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/loadorder"
	"paradox-modding-tools/services/workspace"
)

// A Review is a file an agent changed, until the user has kept or undone every change of it.
type Review struct {
	Place workspace.Place `json:"place"`

	// Added and Removed count the lines that differ from the text before.
	Added   int `json:"added"`
	Removed int `json:"removed"`

	IsNew     bool `json:"isNew"`
	IsDeleted bool `json:"isDeleted"`

	// Turns are the ids of the turns that changed it, the first one first.
	Turns []string `json:"turns"`
}

// An OpenedReview is a Review with the changes themselves. Each line of its texts ends with \n, and
// a text with no Encoding is that of a file that is gone.
type OpenedReview struct {
	Review

	Before files.Text   `json:"before"`
	After  files.Text   `json:"after"`
	Hunks  []files.Hunk `json:"hunks"`
}

// A ReviewFilter says which of the changes under review are meant. The zero ReviewFilter is all of
// them.
type ReviewFilter struct {
	// Path is that of one file, and "" for every one.
	Path string `json:"path"`

	// TurnID is that of one turn, whose changes alone are meant, and "" for those of every turn.
	TurnID string `json:"turnId"`

	// Hunk is one hunk as OpenReview gave it for the same path and turn, and nil for every one.
	Hunk *files.Hunk `json:"hunk"`
}

// ListReviews returns the files under review, ordered by path. With the id of a turn, they are the
// files that turn changed, each with its changes alone.
func (s *Service) ListReviews(turnID string) ([]Review, error) {
	var reviews []Review
	err := s.reviews.run(func(*workspace.OpenWorkspace) (err error) {
		reviews, err = s.reviews.describe(turnID)

		return err
	})

	return reviews, err
}

// OpenReview returns the changes of one file: the text before them, the text after, and the hunks
// between. With the id of a turn, they are that turn's alone. A file that is not under review is an
// error.
func (s *Service) OpenReview(path, turnID string) (OpenedReview, error) {
	var opened OpenedReview
	err := s.reviews.run(func(*workspace.OpenWorkspace) error {
		found, err := s.reviews.find(ReviewFilter{Path: path, TurnID: turnID})
		if err != nil {
			return err
		}

		opened, err = s.reviews.open(found[0], turnID)

		return err
	})

	return opened, err
}

// KeepChanges ends the review of changes and leaves them in the files. It is an error where the
// filter means changes that are no longer there.
func (s *Service) KeepChanges(filter ReviewFilter) error {
	return s.reviews.run(func(*workspace.OpenWorkspace) error {
		answered, err := s.reviews.answer(filter, keepChange)
		for _, answer := range answered {
			*answer.review = answer.after
		}

		return err
	})
}

// UndoChanges takes changes back out of the files, without what the user has changed there since,
// and returns the edit that puts them back. Once that is applied their review is there again. It is
// an error where the filter means changes that are no longer there.
func (s *Service) UndoChanges(filter ReviewFilter) (loadorder.FileEdit, error) {
	var undo loadorder.FileEdit
	err := s.reviews.run(func(open *workspace.OpenWorkspace) error {
		answered, err := s.reviews.answer(filter, undoChange)
		if err != nil {
			return err
		}

		edit := loadorder.FileEdit{Label: "Undo an agent's changes"}
		for _, answer := range answered {
			newest, err := open.ReadNewestText(answer.review.Path)
			if err != nil {
				return err
			}
			want, err := s.reviews.texts.read(answer.after.Newest)
			if err != nil {
				return err
			}

			edit.Parts = append(edit.Parts, toEditParts(answer.review.Path, newest, want)...)
		}

		undo, err = s.workspace.ApplyAgentEdit(edit)
		if err != nil {
			return err
		}

		for _, answer := range answered {
			s.reviews.replace(answer.review, answer.after)
		}

		return nil
	})

	return undo, err
}

// A fileReview is what PMT knows of a file that an agent changed or may be changing. With no Turns
// it is under no review.
type fileReview struct {
	Path string

	// Newest is the hash of the text PMT last knew the file with.
	Newest string

	// Turns are the turns that changed it, the first one first.
	Turns []turnText

	// disk is what the disk had of the file when it was last read.
	disk diskFile
}

// A turnText is the text a file had before a turn changed it. What the user has changed since is in
// it too, so that it differs from the text after by the changes of the turns alone.
type turnText struct {
	TurnID string
	Before string // its hash
}

// findRange returns the positions of the texts between which the changes of a turn are, or with ""
// those of every turn, in the list of the text before each turn and the newest one.
func (f *fileReview) findRange(turnID string) (first, last int, ok bool) {
	if turnID == "" {
		return 0, len(f.Turns), len(f.Turns) > 0
	}

	position := f.findTurn(turnID)

	return position, position + 1, position >= 0
}

func (f *fileReview) findTurn(turnID string) int {
	return slices.IndexFunc(f.Turns, func(turn turnText) bool { return turn.TurnID == turnID })
}

// find returns what a filter finds under review, ordered by path. It is an error where a file that
// the filter names is not among it.
func (r *openReviews) find(filter ReviewFilter) ([]*fileReview, error) {
	var found []*fileReview
	for _, review := range r.files {
		_, _, ok := review.findRange(filter.TurnID)
		if ok && (filter.Path == "" || files.FoldPath(filter.Path) == files.FoldPath(review.Path)) {
			found = append(found, review)
		}
	}
	if filter.Path != "" && len(found) == 0 {
		return nil, fmt.Errorf("%s has no such change under review", filter.Path)
	}

	slices.SortFunc(found, func(review, other *fileReview) int { return strings.Compare(review.Path, other.Path) })

	return found, nil
}

// describe returns the Review of each file that a turn changed, or with "" of every file.
func (r *openReviews) describe(turnID string) ([]Review, error) {
	found, err := r.find(ReviewFilter{TurnID: turnID})
	if err != nil {
		return nil, err
	}

	reviews, openErrors := make([]Review, len(found)), make([]error, len(found))
	files.Each(len(found), func(_, position int) {
		opened, err := r.open(found[position], turnID)
		reviews[position], openErrors[position] = opened.Review, err
	})

	return reviews, errors.Join(openErrors...)
}

func (r *openReviews) open(review *fileReview, turnID string) (OpenedReview, error) {
	texts, err := r.readTexts(review)
	if err != nil {
		return OpenedReview{}, err
	}

	// Of a path outside the open workspace the place has the path alone.
	place, _ := r.workspace.FindPlace(review.Path)
	first, last, _ := review.findRange(turnID)
	opened := OpenedReview{Review: Review{Place: place}, Before: texts[first], After: texts[last]}
	opened.Hunks = files.ListHunks(opened.Before.Text, opened.After.Text)
	opened.Added, opened.Removed = files.CountLines(opened.Hunks)
	opened.IsNew, opened.IsDeleted = isGone(opened.Before), isGone(opened.After)
	for _, turn := range review.Turns[first:last] {
		opened.Turns = append(opened.Turns, turn.TurnID)
	}

	return opened, nil
}

// An answeredReview is a review with what it is once the user's answer to it holds.
type answeredReview struct {
	review *fileReview
	after  fileReview
}

// answer returns each review a filter finds, with the changes it means kept or undone by the
// function given, which is keepChange or undoChange.
func (r *openReviews) answer(
	filter ReviewFilter, work func(texts []files.Text, first, last int, hunk *files.Hunk) []files.Text,
) ([]answeredReview, error) {
	found, err := r.find(filter)
	if err != nil {
		return nil, err
	}

	var answered []answeredReview
	for _, review := range found {
		texts, err := r.readTexts(review)
		if err != nil {
			return nil, err
		}

		first, last, _ := review.findRange(filter.TurnID)
		hunk := filter.Hunk
		if hunk != nil {
			hunks := files.ListHunks(texts[first].Text, texts[last].Text)
			isThere := slices.ContainsFunc(hunks, func(other files.Hunk) bool { return isSameHunk(*hunk, other) })
			if !isThere {
				return nil, fmt.Errorf("that change of %s is no longer there", review.Path)
			}
			if len(hunks) == 1 {
				hunk = nil // with the only hunk, what it made or deleted goes too
			}
		}

		answer := answeredReview{review: review, after: *review}
		if err := r.writeTexts(&answer.after, work(texts, first, last, hunk)); err != nil {
			return nil, err
		}
		answered = append(answered, answer)
	}

	return answered, nil
}

func isSameHunk(hunk, other files.Hunk) bool {
	return hunk.BeforeLine == other.BeforeLine && hunk.AfterLine == other.AfterLine &&
		slices.Equal(hunk.Removed, other.Removed) && slices.Equal(hunk.Added, other.Added)
}

// undoChange returns the texts of a review as they are with the change between two of them undone,
// or one hunk of it. Every text keeps what else was changed in it.
func undoChange(texts []files.Text, first, last int, hunk *files.Hunk) []files.Text {
	after, undone := texts[last], texts[first]
	if hunk != nil {
		undone = after
		undone.Text = applyHunks(after.Text, []files.Hunk{{
			BeforeLine: hunk.AfterLine, Removed: hunk.Added, Added: hunk.Removed,
		}})
	}

	changed := slices.Clone(texts)
	for position := first + 1; position < last; position++ {
		changed[position] = merge(after, undone, texts[position])
	}
	for position := last; position < len(texts); position++ {
		changed[position] = merge(after, texts[position], undone)
	}

	return changed
}

// keepChange returns the texts of a review as they are with the change between two of them kept, or
// one hunk of it: the texts before have it too, so that no review shows it.
func keepChange(texts []files.Text, first, last int, hunk *files.Hunk) []files.Text {
	before, kept := texts[first], texts[last]
	if hunk != nil {
		kept = before
		kept.Text = applyHunks(before.Text, []files.Hunk{*hunk})
	}

	changed := slices.Clone(texts)
	for position := 0; position <= first; position++ {
		changed[position] = merge(before, texts[position], kept)
	}
	for position := first + 1; position < last; position++ {
		changed[position] = merge(before, kept, texts[position])
	}

	return changed
}
