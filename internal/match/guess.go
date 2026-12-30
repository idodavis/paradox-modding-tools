package match

import (
	"iter"
	"strings"
	"unicode"
)

// FindGuess returns the key that a misspelled one was most likely meant to be, and false where none
// is near enough or several are equally near. Letters added, left out, replaced and swapped with
// the next are edits, and case is none.
//
// How many edits a key may be away grows with the length of the words that differ, since the words
// two keys share tell nothing of how near they are: STATE_ESTONIA and STATE_ISTRIA differ in three
// letters of seven. Two keys with other digits are never one misspelled, as two characters are not.
func FindGuess(key string, keys iter.Seq[string]) (string, bool) {
	const maxEdits = 3

	folded := foldCase(key)
	guess, minEdits, isShared := "", maxEdits, false
	for other := range keys {
		edits, ok := countEdits(folded, foldCase(other), minEdits)
		if !ok || other == key || other == guess {
			continue
		}

		isShared = guess != "" && edits == minEdits
		guess, minEdits = other, edits
	}

	// Judged last: where the nearest key cannot be meant, one further away is no better.
	if guess == "" || isShared || !isEditedKey(folded, foldCase(guess), minEdits) {
		return "", false
	}

	return guess, true
}

// countEdits returns how many edits make one text of another, and false where it takes more than a
// limit.
func countEdits(text, other string, limit int) (int, bool) {
	for edits := range limit + 1 {
		if isEditOf(text, other, edits) {
			return edits, true
		}
	}

	return 0, false
}

// isEditOf reports whether a number of edits is enough to make one text of another.
func isEditOf(text, other string, edits int) bool {
	if max(len(text)-len(other), len(other)-len(text)) > edits {
		return false
	}

	for text != "" && other != "" && text[0] == other[0] {
		text, other = text[1:], other[1:]
	}

	switch {
	case text == "" || other == "":
		return len(text)+len(other) <= edits
	case edits == 0:
		return false
	}

	isReordered := len(text) > 1 && len(other) > 1 && text[0] == other[1] && text[1] == other[0]

	return isReordered && isEditOf(text[2:], other[2:], edits-1) || isEditOf(text[1:], other[1:], edits-1) ||
		isEditOf(text[1:], other, edits-1) || isEditOf(text, other[1:], edits-1)
}

// isEditedKey reports whether a key may be another one misspelled by a number of edits: their
// digits are the same, and the key's own words are long enough for that many.
func isEditedKey(key, other string, edits int) bool {
	const lettersPerEdit = 4

	toNumbers := func(text string) string {
		return strings.Map(func(letter rune) rune {
			if unicode.IsDigit(letter) {
				return letter
			}

			return -1
		}, text)
	}

	return toNumbers(key) == toNumbers(other) && edits*lettersPerEdit <= countOwnLetters(key, other)
}

// countOwnLetters returns the length of a key's words, without those it begins and ends with as the
// other does.
func countOwnLetters(key, other string) int {
	letters, others := strings.FieldsFunc(key, isSeparator), strings.FieldsFunc(other, isSeparator)
	for len(letters) > 0 && len(others) > 0 && letters[0] == others[0] {
		letters, others = letters[1:], others[1:]
	}
	for len(letters) > 0 && len(others) > 0 && letters[len(letters)-1] == others[len(others)-1] {
		letters, others = letters[:len(letters)-1], others[:len(others)-1]
	}

	return len(strings.Join(letters, ""))
}
