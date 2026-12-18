package agent

import (
	"cmp"
	"slices"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/loadorder"
)

// Every text a review holds ends its lines with \n, and the zero Text is a file that is gone.

// toReviewText returns a file's text as a review holds it. Its LineEnding still says what the file
// has.
func toReviewText(text files.Text) files.Text {
	text.Text, text.ContentHash = strings.ReplaceAll(text.Text, "\r\n", "\n"), ""

	return text
}

// toFileText returns the text of a review as its file has it.
func toFileText(text files.Text) files.Text {
	text.Text = strings.ReplaceAll(text.Text, "\n", text.LineEnding)

	return text
}

func isGone(text files.Text) bool { return text.Encoding == "" }

// isSame reports whether two texts have the same lines in the same encoding. An encoding counts,
// since the games read no localization without its byte order mark.
func isSame(text, other files.Text) bool {
	return text.Text == other.Text && text.Encoding == other.Encoding
}

// merge returns a text with two changes of it made: the one to first, and the one to other. Where
// both changed the same lines, or a file is gone, it is as first has it.
func merge(text, first, other files.Text) files.Text {
	switch {
	case isSame(text, first):
		return other
	case isSame(text, other) || isGone(text) || isGone(first) || isGone(other):
		return first
	}

	hunks := files.ListHunks(text.Text, first.Text)
	ownCount := len(hunks)
	for _, hunk := range files.ListHunks(text.Text, other.Text) {
		touches := func(own files.Hunk) bool { return isTouching(own, hunk) }
		if !slices.ContainsFunc(hunks[:ownCount], touches) {
			hunks = append(hunks, hunk)
		}
	}

	// Of two that begin at one line, the one that adds before it comes first.
	slices.SortFunc(hunks, func(hunk, other files.Hunk) int {
		return cmp.Or(
			cmp.Compare(hunk.BeforeLine, other.BeforeLine), cmp.Compare(len(hunk.Removed), len(other.Removed)))
	})

	merged := first
	merged.Text = applyHunks(text.Text, hunks)
	if first.Encoding == text.Encoding {
		merged.Encoding = other.Encoding
	}
	if first.LineEnding == text.LineEnding {
		merged.LineEnding = other.LineEnding
	}

	return merged
}

// isTouching reports whether two hunks of one text change the same line of it, or both add at the
// same place.
func isTouching(hunk, other files.Hunk) bool {
	if hunk.BeforeLine == other.BeforeLine && len(hunk.Removed) == len(other.Removed) {
		return true
	}

	end, otherEnd := hunk.BeforeLine+len(hunk.Removed), other.BeforeLine+len(other.Removed)

	return end > other.BeforeLine && otherEnd > hunk.BeforeLine
}

// applyHunks returns a text with hunks of it changed, given in the order of their lines.
func applyHunks(text string, hunks []files.Hunk) string {
	lines := slices.Collect(strings.Lines(text))

	var applied strings.Builder
	next := 0
	for _, hunk := range hunks {
		applied.WriteString(strings.Join(lines[next:hunk.BeforeLine-1], ""))
		applied.WriteString(strings.Join(hunk.Added, ""))
		next = hunk.BeforeLine - 1 + len(hunk.Removed)
	}
	applied.WriteString(strings.Join(lines[next:], ""))

	return applied.String()
}

// toEditParts returns what gives a file the text of a review, where newest is the text it has, with
// its own line endings. A line that stays is left as it is written.
func toEditParts(path string, newest, want files.Text) []loadorder.EditPart {
	written := toFileText(want)
	deleting := loadorder.EditPart{Work: loadorder.WorkDelete, Path: path}
	creating := loadorder.EditPart{Work: loadorder.WorkCreate, Path: path, Text: &written}

	switch {
	case isGone(newest) && isGone(want):
		return nil
	case isGone(newest):
		return []loadorder.EditPart{creating}
	case isGone(want):
		return []loadorder.EditPart{deleting}
	case newest.Encoding != want.Encoding: // no edit of a text changes its encoding
		return []loadorder.EditPart{deleting, creating}
	}

	if newest.LineEnding == want.LineEnding {
		hunks := files.ListHunks(toReviewText(newest).Text, want.Text)
		for _, hunk := range hunks {
			for position, line := range hunk.Added {
				hunk.Added[position] = strings.ReplaceAll(line, "\n", want.LineEnding)
			}
		}
		written.Text = applyHunks(newest.Text, hunks)
	}

	return []loadorder.EditPart{{
		Work: loadorder.WorkEdit, Path: path, Edits: loadorder.CompareTexts(newest.Text, written.Text),
	}}
}
