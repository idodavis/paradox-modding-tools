// Package loc reads and writes the games' localization files. It parses a
// file into its entries, decides which language the file is for, splits an
// entry's text into its markup and gives the plain text a player sees.
//
// It knows no game and no index: what a key names, and which entry of a
// key the game keeps, are the index's. Its spans, line index and diagnostics
// are jomini's, so a localization file and a script file share their offsets.
//
// # The format
//
// A file is read one line at a time, and a line ends at \n, \r\n or a lone
// \r. A line is one of these:
//
//   - A blank line, or a comment that starts with #.
//   - The header: l_, the language in the letters a to z and underscores,
//     and a colon, as in l_english:. It is read in any case, with blanks
//     before and after it and a comment after those. The first header gives
//     the file's language, and a later one is passed over.
//   - A message: a key, a colon, an optional version, blanks and the text in
//     quotes. A key is letters and numbers of any script and the characters
//     _ . ' -, and a version is the digits 0 to 9. The text runs to the last
//     quote on the line, so a quote inside it needs no escape.
//
// A file of two messages, the second with no version:
//
//	l_english:
//	 my_key:0 "My text"
//	 my_quote: "He said "hi" twice"
//
// # The language
//
// A file's language is the first of these that names one, in lower case:
//
//   - the header;
//   - the _l_<language>.yml ending of the file's name, in any case, as in
//     events_l_english.yml;
//   - the first folder after the last localization folder that is not
//     replace, as in localization/replace/english/events.yml.
//
// A localisation folder, spelled the British way, is no localization folder,
// since the games never read it.
//
// # Markup
//
// A message's text is plain text with these markups in it:
//
//   - $key$, another message's text or a value the game fills in. A | after
//     the key gives its format, as in $VALUE|+=0$.
//   - [call], a data call, which may hold brackets of its own.
//   - #format, a text format, which #! ends. A # that ends the text ends a
//     format too and shows nothing: CK3 ships 6 such English texts, Vic3 2.
//   - @icon!, an icon.
//   - \n, a line break.
//
// A format's name runs to the first blank outside its calls and keys, and the
// calls and keys inside it are markup of their own:
//
//	#tooltippable;tooltip:[GetPlayer.GetTooltipTag],liberal_tt Liberal#!
//
// # Robustness
//
// Parse never fails. It keeps every entry it could read, and reports each
// diagnostic as a jomini.Diagnostic with one of these codes:
//
//   - line-above-header: a line above the header, which is not read.
//   - malformed-line: a line that is no header, comment or entry.
//   - unclosed-string: an entry with no closing quote, whose text runs to the
//     end of its line.
//
// Segments reads a marker that opens nothing as plain text, as the $ of
// cost $5 or a [ ] with only blanks inside. ListMarkupDiagnostics reports two
// mistakes in the plain text with the code unknown-text-markup: a [ that
// starts a data call and is never closed on its line, and a format ended with
// #. or #, where the game ends one with #!.
package loc

import (
	"cmp"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/facts"
)

// Entry is one localization entry of a localization file.
type Entry struct {
	Key  string `json:"key"`
	Text string `json:"text"`

	// Version is the number after the key's colon, or 0.
	Version int `json:"version"`

	// Span runs from the key to the closing quote, or the line's end if none.
	// TextSpan excludes the quotes.
	Span     jomini.Span `json:"span"`
	KeySpan  jomini.Span `json:"keySpan"`
	TextSpan jomini.Span `json:"textSpan"`

	Segments []Segment `json:"segments"`
}

// File is one parsed localization file.
type File struct {
	// Language is in lower case, as english. It is "" if neither the header
	// nor the path names one.
	Language string `json:"language"`

	Entries     []Entry             `json:"entries"`
	Diagnostics []jomini.Diagnostic `json:"diagnostics"`
	Lines       jomini.Lines        `json:"-"`
}

// Language is one localization language.
type Language struct {
	Folder string `json:"folder"`
	Label  string `json:"label"`

	// Base is set for the game's base language.
	Base bool `json:"base"`
}

// BaseLanguage is the language every other language is measured against.
const BaseLanguage = "english"

// languageSuffix matches a name ending in _l_<language>.yml, in any case.
var languageSuffix = regexp.MustCompile(`(?i)^(.*_l_)([a-z_]+)(\.yml)$`)

var loadLanguageLabels = sync.OnceValue(func() map[string]string {
	rows := facts.ListLabels("language.")
	labels := make(map[string]string, len(rows))
	for _, row := range rows {
		labels[row.Name] = row.Item.Label
	}

	return labels
})

// Parse parses a localization file's text. It keeps the entries it can read
// and reports the rest as Diagnostics. The language is the header's, else the
// file name's, else the folder's. A text with no path is a part of a file, which needs no header.
func Parse(text, path string) *File {
	file := &File{Lines: jomini.NewLines(text)}
	header := ""

	for line := range file.Lines.CountLines() {
		span := file.Lines.LineSpan(line)
		content := text[span.Start:span.End]

		body := strings.TrimSpace(content)
		if body == "" || strings.HasPrefix(body, "#") {
			continue
		}

		if language, ok := parseHeader(content); ok {
			header = cmp.Or(header, language)

			continue
		}

		entry, ok := ParseEntry(content, span.Start)

		switch {
		case header == "" && path != "":
			file.Diagnostics = append(file.Diagnostics,
				jomini.MakeDiagnostic("line-above-header", span, facts.Source{}))

		case !ok:
			file.Diagnostics = append(file.Diagnostics,
				jomini.MakeDiagnostic("malformed-line", span, facts.Source{}))

		// An entry with no closing quote ends where its text does.
		case entry.Span.End == entry.TextSpan.End:
			unclosed := jomini.Span{Start: entry.TextSpan.Start - 1, End: span.End}
			file.Entries = append(file.Entries, entry)
			file.Diagnostics = append(file.Diagnostics,
				jomini.MakeDiagnostic("unclosed-string", unclosed, facts.Source{}))

		default:
			file.Entries = append(file.Entries, entry)
		}
	}

	file.Language = cmp.Or(header, FindSuffixLanguage(path), FindFolderLanguage(path))

	return file
}

// IsLocalization reports whether the first line of a text that is no comment is a header or an
// entry.
func IsLocalization(text string) bool {
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}

		_, isHeader := parseHeader(line)
		_, isEntry := ParseEntry(line, 0)

		return isHeader || isEntry
	}

	return false
}

// parseHeader returns the language a header line names, as english for
// l_english:, or false if the line is no header.
func parseHeader(line string) (string, bool) {
	start := skip(line, 0, isBlank)
	end := skip(line, start, isLanguageRune)

	language, ok := strings.CutPrefix(strings.ToLower(line[start:end]), "l_")
	if !ok || language == "" || !strings.HasPrefix(line[end:], ":") {
		return "", false
	}

	// Only blanks and a comment may follow the colon.
	rest := line[skip(line, end+1, isBlank):]
	if rest != "" && rest[0] != '#' {
		return "", false
	}

	return language, true
}

// skip returns the offset of the first rune at or after an offset that the
// test rejects, or the line's length.
func skip(line string, offset int, accept func(rune) bool) int {
	return len(line) - len(strings.TrimLeftFunc(line[offset:], accept))
}

func isBlank(r rune) bool { return r == ' ' || r == '\t' }

func isLanguageRune(r rune) bool { return r == '_' || 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' }

// ParseEntry parses one localization entry line with its markup. Spans are
// offset by base, where the line starts in its file. It returns false if the
// line is no entry.
func ParseEntry(line string, base int) (Entry, bool) {
	start := skip(line, 0, isBlank)
	colon := skip(line, start, isKeyRune)
	if colon == start || !strings.HasPrefix(line[colon:], ":") {
		return Entry{}, false
	}

	digits := line[colon+1 : skip(line, colon+1, isDigit)]
	opening := skip(line, colon+1+len(digits), isBlank)
	if !strings.HasPrefix(line[opening:], `"`) {
		return Entry{}, false
	}

	// The text runs to the last quote, or to the line's end if that is the
	// opening one.
	closing := strings.LastIndexByte(line, '"')
	if closing == opening {
		closing = len(line)
	}

	version, _ := strconv.Atoi(digits)
	text, textStart := line[opening+1:closing], base+opening+1

	return Entry{
		Key:      line[start:colon],
		Text:     text,
		Version:  version,
		Span:     jomini.Span{Start: base + start, End: base + min(closing+1, len(line))},
		KeySpan:  jomini.Span{Start: base + start, End: base + colon},
		TextSpan: jomini.Span{Start: textStart, End: base + closing},
		Segments: Segments(text, textStart),
	}, true
}

func isKeyRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || strings.ContainsRune("_.'-", r)
}

func isDigit(r rune) bool { return '0' <= r && r <= '9' }

// FindSuffixLanguage returns the language in a file name's _l_<language>.yml
// ending, as english for events_l_english.yml, or "" for none.
func FindSuffixLanguage(filePath string) string {
	match := languageSuffix.FindStringSubmatch(filepath.Base(filePath))
	if match == nil {
		return ""
	}

	return strings.ToLower(match[2])
}

// FindFolderLanguage returns the language folder in a path, or "". A path
// ending in a slash counts its last part.
func FindFolderLanguage(filePath string) string {
	folders := strings.Split(filepath.ToSlash(filePath), "/")
	folders = folders[:len(folders)-1]

	if position, ok := findLanguageFolder(folders); ok {
		return strings.ToLower(folders[position])
	}

	return ""
}

// findLanguageFolder returns the position of the first folder after the last
// localization folder that is not replace, in any case, or false.
func findLanguageFolder(folders []string) (int, bool) {
	root := -1

	for i, folder := range folders {
		if strings.EqualFold(folder, "localization") {
			root = i
		}
	}

	for i := root + 1; root >= 0 && i < len(folders); i++ {
		if !strings.EqualFold(folders[i], "replace") {
			return i, true
		}
	}

	return 0, false
}

// MisspelledFolders maps a folder name the games never read, localisation, to
// the one they do.
var MisspelledFolders = map[string]string{"localisation": "localization"}

// ToLanguageRelativePath returns the relative path of the file with the same
// entries in a language, setting it in the language folder and the
// _l_<language>.yml ending where the path has them.
func ToLanguageRelativePath(rel, language string) string {
	folders := strings.Split(rel, "/")
	last := len(folders) - 1

	if position, ok := findLanguageFolder(folders[:last]); ok {
		folders[position] = language
	}

	if match := languageSuffix.FindStringSubmatch(folders[last]); match != nil {
		folders[last] = match[1] + language + match[3]
	}

	return strings.Join(folders, "/")
}

// ToLanguageFile returns a file name for a stem and language, as
// events_l_english.yml.
func ToLanguageFile(stem, language string) string {
	return stem + "_" + ToLanguageKey(language) + ".yml"
}

// Encode returns a localization file's text for one language.
func Encode(language string, entries []Entry) string {
	return ToLanguageKey(language) + ":\n" + EncodeEntries(entries, "\n")
}

// EncodeEntries returns a line for each entry, as ` my_key:0 "My text"`,
// each ended by the given ending.
func EncodeEntries(entries []Entry, ending string) string {
	var text strings.Builder

	for _, entry := range entries {
		fmt.Fprintf(&text, " %s:%d \"%s\"%s", entry.Key, entry.Version, entry.Text, ending)
	}

	return text.String()
}

// EncodeAddition returns the text that adds entries to the end of a localization text of one
// language, in its own line ending. An empty text gets the language's header first.
func EncodeAddition(text, language string, entries []Entry) string {
	ending := jomini.LineEnding(text)
	switch {
	case strings.TrimSpace(text) == "":
		return Encode(language, entries)

	case strings.HasSuffix(text, "\n"):
		return EncodeEntries(entries, ending)
	}

	return ending + EncodeEntries(entries, ending)
}

// ToLanguageKey returns the key a language's header writes, as l_english for
// english.
func ToLanguageKey(language string) string {
	return "l_" + language
}

// DescribeLanguage returns a language's English name, as Simplified Chinese
// for simp_chinese, or the folder if it is unknown.
func DescribeLanguage(folder string) string {
	if label, ok := loadLanguageLabels()[folder]; ok {
		return label
	}

	return folder
}

// IsLanguage reports whether a folder holds a language, not something such as
// jomini that the games keep beside them.
func IsLanguage(folder string) bool {
	_, ok := loadLanguageLabels()[folder]

	return ok
}
