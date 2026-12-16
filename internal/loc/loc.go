// Package loc reads and writes the games' localization files. It parses a file into its
// localizations, decides which language the file is for, splits a localization's text into its
// segments, and gives the plain text a player reads of them.
//
// It knows no game and no index: what a key names, and which copy of a key the game keeps, are
// the index's. Its spans and parse errors are jomini's, so a localization file and a script file
// count their offsets alike.
//
// # The format
//
// A file is read one line at a time, and a line ends at \n, \r\n or a lone \r. A line is one of
// these:
//
//   - A blank line, or a comment that starts with #.
//   - The header: l_, the language in the letters a to z and underscores, and a colon, as in
//     l_english:. It is read in any case, with blanks before and after it and a comment after
//     those. The first header gives the file's language, and a later one is passed over.
//   - A localization: a key, a colon, an optional version, blanks and the text in quotes. A key is
//     letters and numbers of any script and the characters _ . ' -, and a version is the digits 0
//     to 9. The text runs to the last quote on the line, so a quote inside it needs no escape.
//
// A file of two localizations, the second with no version:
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
//   - the _l_<language>.yml ending of the file's name, in any case, as in events_l_english.yml;
//   - the first folder after the last localization folder that is not replace, as in
//     localization/replace/english/events.yml.
//
// A localisation folder, spelled the British way, is no localization folder, since the games never
// read it. The base language, which every other is held against, is English.
//
// # Segments
//
// A localization's text is plain text with these segments in it:
//
//   - $key$, another localization's text or a value the game fills in. A | after the key gives its
//     format, as in $VALUE|+=0$.
//   - [data call], which may hold brackets of its own.
//   - #format, a text format, which #! ends. A # that ends the text ends a format too and shows
//     nothing: CK3 ships 6 such English texts, Vic3 2.
//   - @icon!, an icon.
//   - \n, a line break.
//
// A format's name runs to the first white space outside its data calls and keys, and the data
// calls and keys inside it are segments of their own:
//
//	#tooltippable;tooltip:[GetPlayer.GetTooltipTag],liberal_tt Liberal#!
//
// A marker that opens nothing is plain text, as the $ of cost $5 is, or a [ ] with only white
// space inside.
//
// # Robustness
//
// Parse never fails. It keeps every localization it could read, and gives each place where the
// text breaks the format as a jomini.ParseError, with no sentence:
//
//   - LineAboveHeader, unexpected: a line above the header, which is not read.
//   - UnknownLine, unexpected: a line that is no header, comment or localization, which is not
//     read.
//   - QuoteNotClosed, missing: a localization with no closing quote, whose text runs to the end of
//     its line.
//   - DataCallNotClosed, missing: a [ in the plain text that starts a data call and is never closed
//     on its line.
//   - WrongFormatEnd, unexpected: a format ended with #. or #, where the game ends one with #!.
package loc

import (
	"cmp"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"paradox-modding-tools/internal/jomini"
)

// The ways a localization file breaks the format. The package comment says what each is.
const (
	LineAboveHeader   jomini.ParseErrorID = "loc-line-above-header"
	UnknownLine       jomini.ParseErrorID = "loc-unknown-line"
	QuoteNotClosed    jomini.ParseErrorID = "loc-quote-not-closed"
	DataCallNotClosed jomini.ParseErrorID = "loc-data-call-not-closed"
	WrongFormatEnd    jomini.ParseErrorID = "loc-wrong-format-end"
)

// A Localization is one line of a localization file: its key, its version and its text.
type Localization struct {
	Key string `json:"key"`

	// Version is the number after the key's colon, and 0 where none is written.
	Version int `json:"version"`

	Text string `json:"text"`

	// Span runs from the key to the closing quote, or to the end of the line where there is none.
	// TextSpan leaves the quotes out.
	Span     jomini.Span `json:"span"`
	KeySpan  jomini.Span `json:"keySpan"`
	TextSpan jomini.Span `json:"textSpan"`

	Segments []Segment `json:"segments"`
}

// A Language is one of the languages a game is localized in, as english, which is also the name
// of its folder.
type Language string

// BaseLanguage is the language every other language is held against.
const BaseLanguage Language = "english"

// languageLabels holds the English name of each language a game ships. Its rows are the language
// folders of the three installs' localization folders: CK3 has nine of them, and Vic3 and EU5 all
// eleven.
var languageLabels = map[Language]string{
	"braz_por":     "Brazilian Portuguese",
	"english":      "English",
	"french":       "French",
	"german":       "German",
	"japanese":     "Japanese",
	"korean":       "Korean",
	"polish":       "Polish",
	"russian":      "Russian",
	"simp_chinese": "Simplified Chinese",
	"spanish":      "Spanish",
	"turkish":      "Turkish",
}

// LookupLanguageLabel returns a language's English name, as Simplified Chinese for simp_chinese,
// and false for a folder that holds no language a game ships, as jomini.
func LookupLanguageLabel(language Language) (string, bool) {
	label, ok := languageLabels[language]

	return label, ok
}

// Describe returns the language's English name, or the language itself where no game ships it.
func (l Language) Describe() string {
	if label, ok := LookupLanguageLabel(l); ok {
		return label
	}

	return string(l)
}

// LanguagesFile is the file a game lists its languages in, in its localization folder.
const LanguagesFile = "languages.yml"

// ListLanguages returns the languages the text of a game's LanguagesFile lists, in its order: each
// has a header there, with the languages' names in it below.
func ListLanguages(text string) []Language {
	var languages []Language
	lines := jomini.NewLines(text)
	for number := range lines.Count() {
		span := lines.Span(number)
		if language, ok := parseHeader(text[span.Start:span.End]); ok && !slices.Contains(languages, language) {
			languages = append(languages, language)
		}
	}

	return languages
}

// Parse parses a localization file's text, given its path. It returns the file's language, "" where
// neither the header nor the path names one, the localizations it could read, and each place where
// the text breaks the format.
func Parse(text, path string) (Language, []Localization, []jomini.ParseError) {
	var header Language
	var localizations []Localization
	var errors []jomini.ParseError
	lines := jomini.NewLines(text)
	for number := range lines.Count() {
		span := lines.Span(number)
		line := text[span.Start:span.End]
		if body := strings.TrimSpace(line); body == "" || body[0] == '#' {
			continue
		}

		if language, ok := parseHeader(line); ok {
			header = cmp.Or(header, language)

			continue
		}

		localization, ok := ParseLocalization(line, span.Start)
		switch {
		case header == "":
			errors = append(errors, jomini.ParseError{ID: LineAboveHeader, Damage: jomini.DamageUnexpected, Span: span})

			continue

		case !ok:
			errors = append(errors, jomini.ParseError{ID: UnknownLine, Damage: jomini.DamageUnexpected, Span: span})

			continue

		// A localization with no closing quote ends where its text does.
		case localization.Span.End == localization.TextSpan.End:
			quoted := jomini.Span{Start: localization.TextSpan.Start - 1, End: span.End}
			errors = append(errors, jomini.ParseError{ID: QuoteNotClosed, Damage: jomini.DamageMissing, Span: quoted})
		}

		localizations = append(localizations, localization)
		errors = append(errors, listSegmentErrors(localization.Segments)...)
	}

	language, _ := ResolveLanguage(header, path)

	return language, localizations, errors
}

// parseHeader returns the language a header line names, as english for l_english:, and false
// where the line is no header.
func parseHeader(line string) (Language, bool) {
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

	return Language(language), true
}

// ParseLocalization parses one line of a file as a localization, with its segments. The base is
// where the line starts in its file, and the spans are the file's. It returns false where the line
// is no localization.
func ParseLocalization(line string, base int) (Localization, bool) {
	start := skip(line, 0, isBlank)
	colon := skip(line, start, isKeyRune)
	if colon == start || !strings.HasPrefix(line[colon:], ":") {
		return Localization{}, false
	}

	digits := line[colon+1 : skip(line, colon+1, isDigit)]
	opening := skip(line, colon+1+len(digits), isBlank)
	if !strings.HasPrefix(line[opening:], `"`) {
		return Localization{}, false
	}

	// The text runs to the last quote, or to the end of the line where that is the opening one.
	closing := strings.LastIndexByte(line, '"')
	if closing == opening {
		closing = len(line)
	}

	version, _ := strconv.Atoi(digits) // a version too long for an int is read as none
	text, textStart := line[opening+1:closing], base+opening+1

	return Localization{
		Key:      line[start:colon],
		Version:  version,
		Text:     text,
		Span:     jomini.Span{Start: base + start, End: base + min(closing+1, len(line))},
		KeySpan:  jomini.Span{Start: base + start, End: base + colon},
		TextSpan: jomini.Span{Start: textStart, End: base + closing},
		Segments: ParseSegments(text, textStart),
	}, true
}

// ToText returns the text of a new localization file for a language: its header, then a line for
// each localization.
func ToText(language Language, localizations []Localization) string {
	return ToLanguageKey(language) + ":\n" + joinLocalizations(localizations, "\n")
}

// ToAddedText returns the text that adds localizations at the end of a text, each line ended by
// the given line ending. It starts with a line ending unless the text is empty or ends in \n.
func ToAddedText(text, ending string, localizations []Localization) string {
	if text == "" || strings.HasSuffix(text, "\n") {
		return joinLocalizations(localizations, ending)
	}

	return ending + joinLocalizations(localizations, ending)
}

// joinLocalizations returns a line for each localization, as ` my_key:0 "My text"`.
func joinLocalizations(localizations []Localization, ending string) string {
	var text strings.Builder
	for _, localization := range localizations {
		// A strings.Builder's Write never returns an error, so Fprintf's is dropped.
		_, _ = fmt.Fprintf(&text, " %s:%d \"%s\"%s", localization.Key, localization.Version, localization.Text, ending)
	}

	return text.String()
}

// LocalizationFolder is the folder the games read localization files below, and MisspelledFolder
// the same spelled the British way, which they never read. A key of a file below replaceFolder
// stands over every other copy of the key.
const (
	LocalizationFolder = "localization"
	MisspelledFolder   = "localisation"
	replaceFolder      = "replace"
)

// IsReplacing reports whether a localization file is below a replace folder, as
// localization/english/replace/events.yml and localization/replace/english/events.yml are.
func IsReplacing(path string) bool {
	_, below, isBelow := strings.Cut(strings.ToLower(filepath.ToSlash(path)), LocalizationFolder+"/")

	return isBelow && slices.Contains(strings.Split(filepath.ToSlash(filepath.Dir(below)), "/"), replaceFolder)
}

// languageSuffix holds a file name that ends in _l_<language>.yml, in any case.
var languageSuffix = regexp.MustCompile(`(?i)^(.*_l_)([a-z_]+)(\.yml)$`)

// ResolveLanguage returns the language of a file: the header's where it names one, else the one
// the path names, and false where neither does.
func ResolveLanguage(header Language, path string) (Language, bool) {
	if header != "" {
		return header, true
	}

	if language, ok := FindSuffixLanguage(path); ok {
		return language, true
	}

	return FindFolderLanguage(path)
}

// FindSuffixLanguage returns the language in a file name's _l_<language>.yml ending, as english
// for events_l_english.yml, and false where the name has none.
func FindSuffixLanguage(path string) (Language, bool) {
	match := languageSuffix.FindStringSubmatch(filepath.Base(path))
	if match == nil {
		return "", false
	}

	return Language(strings.ToLower(match[2])), true
}

// FindFolderLanguage returns the language folder of a path, and false where it has none. A path
// that ends in a slash counts its last folder.
func FindFolderLanguage(path string) (Language, bool) {
	folders := strings.Split(filepath.ToSlash(path), "/")
	position, ok := findLanguageFolder(folders[:len(folders)-1])
	if !ok {
		return "", false
	}

	return Language(strings.ToLower(folders[position])), true
}

// ToLanguageRelativePath returns the relative path of the file that holds the same localizations
// in another language: the language set as the language folder and in the _l_<language>.yml
// ending, where the path has them.
func ToLanguageRelativePath(relativePath string, language Language) string {
	folders := strings.Split(relativePath, "/")
	last := len(folders) - 1
	if position, ok := findLanguageFolder(folders[:last]); ok {
		folders[position] = string(language)
	}

	if match := languageSuffix.FindStringSubmatch(folders[last]); match != nil {
		folders[last] = match[1] + string(language) + match[3]
	}

	return strings.Join(folders, "/")
}

// ToLanguageFile returns the file name of a stem in a language, as events_l_english.yml.
func ToLanguageFile(stem string, language Language) string {
	return stem + "_" + ToLanguageKey(language) + ".yml"
}

// ToLanguageKey returns the key a language's header writes, as l_english for english.
func ToLanguageKey(language Language) string {
	return "l_" + string(language)
}

// findLanguageFolder returns the position of the first folder after the last localization folder,
// in any case, that is not replace, and false where there is none.
func findLanguageFolder(folders []string) (int, bool) {
	root := -1
	for i, folder := range folders {
		if strings.EqualFold(folder, LocalizationFolder) {
			root = i
		}
	}

	for i := root + 1; root >= 0 && i < len(folders); i++ {
		if !strings.EqualFold(folders[i], replaceFolder) {
			return i, true
		}
	}

	return 0, false
}

// skip returns the offset of the first letter at or after an offset that the test refuses, or the
// length of the line.
func skip(line string, offset int, accept func(rune) bool) int {
	return len(line) - len(strings.TrimLeftFunc(line[offset:], accept))
}

func isBlank(letter rune) bool { return letter == ' ' || letter == '\t' }

func isLanguageRune(letter rune) bool {
	return letter == '_' || 'a' <= letter && letter <= 'z' || 'A' <= letter && letter <= 'Z'
}

func isKeyRune(letter rune) bool {
	return unicode.IsLetter(letter) || unicode.IsNumber(letter) || strings.ContainsRune("_.'-", letter)
}

func isDigit(letter rune) bool { return '0' <= letter && letter <= '9' }
