package lang

import (
	"math"
	"strconv"
	"strings"
	"unicode"

	"paradox-modding-tools/internal/facts"
)

// TermLabel returns the user-facing singular label for a language term from pmt.yaml, falling back
// to ToPhrase(key).
func TermLabel(key string) string {
	if row, ok := facts.LookupLabel("term." + key); ok && row.Label != "" {
		return row.Label
	}

	return ToPhrase(key)
}

// TermPlural returns the user-facing plural label for a language term from pmt.yaml, falling back
// to TermLabel(key).
func TermPlural(key string) string {
	if row, ok := facts.LookupLabel("term." + key); ok && row.Plural != "" {
		return row.Plural
	}

	return TermLabel(key)
}

// TitleWord returns text with its first Unicode letter upper-cased.
func TitleWord(text string) string {
	for i, r := range text {
		return string(unicode.ToUpper(r)) + text[i+len(string(r)):]
	}

	return ""
}

// ToPhrase converts CamelCase or snake_case identifiers into lower-case space-separated words.
func ToPhrase(text string) string {
	var words strings.Builder
	var previous rune
	for _, r := range text {
		if unicode.IsUpper(r) && (unicode.IsLower(previous) || unicode.IsDigit(previous)) {
			words.WriteByte(' ')
		}

		if r == '_' || r == '/' || r == '.' {
			r = ' '
		}

		words.WriteRune(unicode.ToLower(r))
		previous = r
	}

	return strings.Join(strings.Fields(words.String()), " ")
}

// nounEndings holds the endings of nouns in the plural and the singular, the longer ones first.
var nounEndings = []struct{ Plural, Singular string }{
	{"alias", "alias"},
	{"arms", "arms"},
	{"goods", "goods"},
	{"belli", "belli"},
	{"criteria", "criteria"},
	{"data", "data"},
	{"phases", "phase"},
	{"ouses", "ouse"},
	{"eases", "ease"},
	{"ays", "ay"},
	{"eys", "ey"},
	{"oys", "oy"},
	{"uys", "uy"},
	{"ies", "y"},
	{"ses", "s"},
	{"xes", "x"},
	{"ches", "ch"},
	{"shes", "sh"},
	{"us", "us"},
	{"ss", "ss"},
	{"s", ""},
}

// DescribeDefinition returns what a definition of database is called, reading label and plural from
// databases.yaml when set, else deriving a singular or plural noun from database's folder words.
func (s *Schema) DescribeDefinition(database string, plural bool) string {
	if s == nil {
		return DescribeDefinition(database, plural)
	}

	db := s.Databases[database]
	if db == nil {
		return DescribeDefinition(database, plural)
	}

	if !plural && db.Facts.Label != "" {
		return db.Facts.Label
	}

	if plural && db.Facts.Plural != "" {
		return db.Facts.Plural
	}

	if plural && db.Facts.Label != "" {
		return toPlural(db.Facts.Label)
	}

	return DescribeDefinition(database, plural)
}

// DescribeCall returns the noun and the name of a call that nothing defines, written as key:
// "iterator" for every_vasal, "effect" for add_golds. It returns false where reference is no call.
func (s *Schema) DescribeCall(reference Reference, key string) (noun, name string, ok bool) {
	if _, list, matched := s.MatchIterator(key); matched && list == reference.Name {
		return TermLabel(string(SymbolIterator)), key, true
	}

	switch reference.Caller {
	case CallEffect:
		return TermLabel(string(SymbolEffect)), reference.Name, true
	case CallTrigger:
		return TermLabel(string(SymbolTrigger)), reference.Name, true
	case CallModifier:
		return TermLabel(string(SymbolModifier)), reference.Name, true
	}

	return "", "", false
}

// DescribeDefinition returns what a definition of database is called, as "scripted effect", or
// several of them where plural is set.
func DescribeDefinition(database string, plural bool) string {
	switch database {
	case "", AnyCall:
		if plural {
			return TermPlural("definition")
		}

		return TermLabel("definition")

	case LocalizationDatabase:
		if plural {
			return TermPlural("localization_key")
		}

		return TermLabel("localization_key")

	case FilesDatabase:
		if plural {
			return TermPlural("file")
		}

		return TermLabel("file")
	}

	noun := ToPhrase(database)
	for _, ending := range nounEndings {
		if stem, ok := strings.CutSuffix(noun, ending.Plural); ok {
			if plural {
				return noun
			}

			return stem + ending.Singular
		}
	}

	if plural {
		return toPlural(noun)
	}

	return noun
}

func toPlural(noun string) string {
	for _, ending := range nounEndings {
		if stem, ok := strings.CutSuffix(noun, ending.Singular); ok {
			return stem + ending.Plural
		}
	}

	return noun
}

// WithArticle returns phrase after "a" or "an".
func WithArticle(phrase string) string {
	if strings.ContainsAny(phrase[:min(len(phrase), 1)], "aeioAEIO") {
		return "an " + phrase
	}

	return "a " + phrase
}

// JoinList joins items with commas and a final conjunction such as "and" or "or".
func JoinList(items []string, conjunction string) string {
	switch len(items) {
	case 0:
		return ""

	case 1:
		return items[0]

	case 2:
		return items[0] + " " + conjunction + " " + items[1]
	}

	return strings.Join(items[:len(items)-1], ", ") + " " + conjunction + " " + items[len(items)-1]
}

// ToRoman formats small positive integers (such as building or principle levels) in Roman numerals.
func ToRoman(number int) string {
	numerals := []struct {
		value  int
		symbol string
	}{
		{1000, "M"}, {900, "CM"}, {500, "D"}, {400, "CD"},
		{100, "C"}, {90, "XC"}, {50, "L"}, {40, "XL"},
		{10, "X"}, {9, "IX"}, {5, "V"}, {4, "IV"}, {1, "I"},
	}
	var out strings.Builder
	for _, numeral := range numerals {
		for number >= numeral.value {
			out.WriteString(numeral.symbol)
			number -= numeral.value
		}
	}

	return out.String()
}

func groupDigits(text string) string {
	digits := strings.TrimLeft(text, "+-")
	sign := text[:len(text)-len(digits)]
	whole, _, _ := strings.Cut(digits, ".")
	decimals := digits[len(whole):]
	for pos := len(whole) - 3; pos > 0; pos -= 3 {
		whole = whole[:pos] + "," + whole[pos:]
	}

	return sign + whole + decimals
}

// DescribeCount formats an integer with thousands commas, such as 1,350.
func DescribeCount(count int) string {
	return groupDigits(strconv.Itoa(count))
}

// DescribeNumber formats a number rounded to two decimal places with thousands commas.
func DescribeNumber(number float64) string {
	return RoundNumber(number, 2)
}

// RoundNumber formats a number rounded to decimals places, trimming trailing zeros, with thousands
// commas.
func RoundNumber(number float64, decimals int) string {
	text := strconv.FormatFloat(number, 'f', decimals, 64)
	if rounded, _ := strconv.ParseFloat(text, 64); rounded == 0 && number != 0 {
		text = strconv.FormatFloat(number, 'f', -1, 64)
	}

	if strings.Contains(text, ".") {
		text = strings.TrimRight(strings.TrimRight(text, "0"), ".")
	}

	return groupDigits(text)
}

// DescribeExactNumber formats a number without rounding, with thousands commas.
func DescribeExactNumber(number float64) string {
	return groupDigits(strconv.FormatFloat(number, 'f', -1, 64))
}

// Plural formats count with its singular or plural noun, such as 1 file or 1,350 files.
func Plural(count int, noun, nouns string) string {
	if count == 1 {
		return DescribeCount(count) + " " + noun
	}

	return DescribeCount(count) + " " + nouns
}

// DescribeDays formats a count of days, converting exact whole years or 30-day months.
func DescribeDays(days float64) string {
	const monthDays, yearDays = 30, 365

	switch {
	case days > 0 && math.Mod(days, yearDays) == 0:
		return DescribeAmount(days/yearDays, "year")

	case days > 0 && math.Mod(days, monthDays) == 0:
		return DescribeAmount(days/monthDays, "month")
	}

	return DescribeAmount(days, "day")
}

// DescribeAmount formats a number with its unit, such as 1 month or 2.5 months.
func DescribeAmount(number float64, unit string) string {
	if number != 1 {
		unit += "s"
	}

	return DescribeNumber(number) + " " + unit
}
