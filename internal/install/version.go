package install

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// A Version is a game's version, as 1.14.4, read once into its parts. An open beta's ends in
// -openbeta, as 1.14.4-openbeta. Any text is one: a version that is not numbers, as a build, is
// ordered by its text and is not judged. It marshals to and from its text, so JSON, config.json and
// gob hold a string and nothing outside this package works a version out. The zero Version is the
// empty text.
//
// Versions are not comparable with ==. Two are written the same where their String is.
type Version struct {
	text         string
	versionParts []versionPart
	isBeta       bool
}

// betaSuffix ends the version of an open beta, which is how the Modding Co-ops' digests name its
// folder.
const betaSuffix = "-openbeta"

// anyVersionPart is the part a descriptor writes for every version that opens with the parts before
// it, as in 1.15.*.
const anyVersionPart = "*"

// ParseVersion reads a version's text into its parts. A * right after a number is a part of its
// own, since a mod's author may leave out the dot: 1.13* is read as 1.13.* is.
func ParseVersion(text string) Version {
	if text == "" {
		return Version{}
	}

	trimmed, isBeta := strings.CutSuffix(text, betaSuffix)
	var versionParts []versionPart
	for versionPartText := range strings.SplitSeq(trimmed, ".") {
		before, hasAny := strings.CutSuffix(versionPartText, anyVersionPart)
		if number := parseVersionPart(before); hasAny && number.isNumber {
			versionParts = append(versionParts, number)
			versionPartText = anyVersionPart
		}

		versionParts = append(versionParts, parseVersionPart(versionPartText))
	}

	return Version{text: text, versionParts: versionParts, isBeta: isBeta}
}

// String returns the version's text.
func (v Version) String() string {
	return v.text
}

// Compare returns -1 where v comes before the other version, 1 where it comes after, and 0 where
// the two are ordered as one. Versions are ordered part by part, numbers as numbers, and a missing
// part counts as 0, so 1.20 and 1.20.0 are one. A part that is not a number, as the X of the wiki's
// 1.15.X, comes before any number, and before another such by its text. An open beta comes after
// the versions of lower numbers and before the version of its own number.
func (v Version) Compare(other Version) int {
	versionParts, otherParts := v.listVersionParts(), other.listVersionParts()
	for position := range max(len(versionParts), len(otherParts)) {
		ownPart, otherPart := versionPartAt(versionParts, position), versionPartAt(otherParts, position)
		switch {
		case !ownPart.isNumber && !otherPart.isNumber:
			if order := strings.Compare(ownPart.text, otherPart.text); order != 0 {
				return order
			}

		case !ownPart.isNumber:
			return -1

		case !otherPart.isNumber:
			return 1

		case ownPart.number != otherPart.number:
			return cmp.Compare(ownPart.number, otherPart.number)
		}
	}

	switch {
	case v.isBeta == other.isBeta:
		return 0
	case v.isBeta:
		return -1
	}

	return 1
}

// FirstTwoNumbers returns the two numbers the version starts with, as they are written: 1.15 for
// 1.15.1, for 1.15.X and for 1.15.*. It returns "" for a version that does not start with two
// numbers.
func (v Version) FirstTwoNumbers() string {
	versionParts := v.listVersionParts()
	if len(versionParts) < 2 || !versionParts[0].isNumber || !versionParts[1].isNumber {
		return ""
	}

	return versionParts[0].text + "." + versionParts[1].text
}

// ToDescriptorVersion returns the version that a descriptor gives for a mod made for v and for
// every other version with its first two numbers: 1.15.* for 1.15.1. It returns the zero Version
// for a version with no first two numbers.
func (v Version) ToDescriptorVersion() Version {
	numbers := v.FirstTwoNumbers()
	if numbers == "" {
		return Version{}
	}

	return ParseVersion(numbers + "." + anyVersionPart)
}

// IsHotfix reports whether a part after the version's first two numbers is other than 0, as in
// 1.15.1 and 1.15.X, which the wiki writes up on its page for 1.15.X. It is false for a version
// with no first two numbers.
func (v Version) IsHotfix() bool {
	if v.FirstTwoNumbers() == "" {
		return false
	}

	return slices.ContainsFunc(v.versionParts[2:], func(hotfixPart versionPart) bool {
		return !hotfixPart.isNumber || hotfixPart.number != 0
	})
}

// IsBeta reports whether the version is an open beta.
func (v Version) IsBeta() bool {
	return v.isBeta
}

// IsInstalled reports whether an install on the given version is on v. An install on an open beta
// says only its number, so one on 1.14.4 is on 1.14.4-openbeta.
func (v Version) IsInstalled(installVersion Version) bool {
	return v.text == installVersion.text || v.isBeta && v.text == installVersion.text+betaSuffix
}

// Match reports whether a mod made for v runs on a game on the given version: a * in v matches the
// rest, and otherwise the two have as many parts, each the same number or the same text, and are
// both open betas or neither. judged is false where that cannot be known: where either version is
// an open beta, where v has a part that is neither * nor a number, as 1.X or the empty text, or
// where the given version has a part that is no number, as a build. matches is given even then.
func (v Version) Match(version Version) (matches, judged bool) {
	wanted, actual := v.listVersionParts(), version.listVersionParts()
	isOther := func(wantedPart versionPart) bool {
		return wantedPart.text != anyVersionPart && !wantedPart.isNumber
	}
	isNoNumber := func(actualPart versionPart) bool { return !actualPart.isNumber }
	judged = !v.isBeta && !version.isBeta && !slices.ContainsFunc(wanted, isOther) &&
		!slices.ContainsFunc(actual, isNoNumber)

	for position, wantedPart := range wanted {
		switch {
		case wantedPart.text == anyVersionPart:
			return true, judged
		case position >= len(actual) || !wantedPart.isSame(actual[position]):
			return false, judged
		}
	}

	return len(wanted) == len(actual) && v.isBeta == version.isBeta, judged
}

// MarshalText returns the version's text.
func (v Version) MarshalText() ([]byte, error) {
	return []byte(v.text), nil
}

// UnmarshalText reads a version from its text.
func (v *Version) UnmarshalText(text []byte) error {
	*v = ParseVersion(string(text))

	return nil
}

// GobEncode returns the version's text. Gob reads no MarshalText of its own.
func (v Version) GobEncode() ([]byte, error) {
	return v.MarshalText()
}

// GobDecode reads a version from its text.
func (v *Version) GobDecode(text []byte) error {
	return v.UnmarshalText(text)
}

// listVersionParts returns the version's parts. The empty text has one part, which is empty.
func (v Version) listVersionParts() []versionPart {
	if v.versionParts == nil {
		return []versionPart{{}}
	}

	return v.versionParts
}

// A versionPart is one part of a version between its dots, the last without -openbeta. It is a
// number where it is digits alone, with no sign.
type versionPart struct {
	text     string
	number   int
	isNumber bool
}

func parseVersionPart(text string) versionPart {
	isDigits := text != "" && strings.Trim(text, "0123456789") == ""
	number, err := strconv.Atoi(text)

	return versionPart{text: text, number: number, isNumber: isDigits && err == nil}
}

func (p versionPart) isSame(other versionPart) bool {
	if p.isNumber && other.isNumber {
		return p.number == other.number
	}

	return p.text == other.text
}

// versionPartAt returns a version's part at a position, and the number 0 past its last part.
func versionPartAt(versionParts []versionPart, position int) versionPart {
	if position < len(versionParts) {
		return versionParts[position]
	}

	return versionPart{isNumber: true}
}
