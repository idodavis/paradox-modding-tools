// Package patch holds what each version of a game changed. A snapshot is what PMT keeps of one game
// version to compare a later one with: its dumps, and the hashes of its files and definitions,
// never a file of the game. Compare makes the patch between two of them. Read returns a game's
// patches, those PMT ships and those Write made on this computer, and they say what became of a key
// or a file between the version a mod is made for and the installed one.
//
// Nothing here fails over a file on the user's disk: one that cannot be read is as one that is
// missing, and the next Write replaces it.
package patch

import (
	"slices"
	"strings"

	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/schema"
)

//go:generate go run ./generate

// A Patch is what one version of a game changed against its base, the version before it that PMT
// knows.
type Patch struct {
	Version install.Version `json:"version"`
	Base    install.Version `json:"base"`

	// HasDumps is whether the version's own dumps were compared. The game writes them only when it
	// is asked to, so they may come after its files.
	HasDumps bool `json:"hasDumps"`

	// KeyDifferences holds what the version did to the keys of each database, by the database's
	// key, in the order of the keys. A data function is kept in the data types, as
	// Character.GetName, and the words the game makes from every definition of a database as their
	// star key.
	KeyDifferences map[string][]KeyDifference `json:"keyDifferences"`

	// AddedFiles, ChangedFiles and RemovedFiles are relative paths, in their order.
	AddedFiles   []string `json:"addedFiles"`
	ChangedFiles []string `json:"changedFiles"`
	RemovedFiles []string `json:"removedFiles"`
}

// A KeyDifference is what a version did to one key of a database.
type KeyDifference struct {
	Key string `json:"key"`

	// Difference is DifferenceAdded or one of the constants beside it. A key that was renamed is
	// the old one, and its new one, Replacement, has no difference of its own.
	Difference  string `json:"difference"`
	Replacement string `json:"replacement,omitempty"`

	// ChangedFacts are the facts that differ in a changed key of the dumps, as scopes. Before and
	// After are what the two versions' dumps say of the key, nil where one does not list it. A
	// definition of the game's files has none of the three.
	ChangedFacts []string      `json:"changedFacts,omitempty"`
	Before       *schema.Field `json:"before,omitempty"`
	After        *schema.Field `json:"after,omitempty"`
}

// What a version did to a key or a file. The schema's Differences holds the words of each. A file
// is never renamed.
const (
	DifferenceAdded   = "added"
	DifferenceRemoved = "removed"
	DifferenceChanged = "changed"
	DifferenceRenamed = "renamed"
)

// compareKey orders the difference against a key, as a patch's lists are ordered.
func (d KeyDifference) compareKey(key string) int { return strings.Compare(d.Key, key) }

// Patches are the patches of one game, one for each version, the oldest first.
type Patches []Patch

// Lookup returns the last thing the patches did to a key of a database, with the version that did
// it, and false where none did anything. The replacement of a key renamed twice is its last one.
func (p Patches) Lookup(database, key string) (KeyDifference, install.Version, bool) {
	for position, patch := range slices.Backward(p) {
		differences := patch.KeyDifferences[database]
		found, ok := slices.BinarySearchFunc(differences, key, KeyDifference.compareKey)
		if !ok {
			continue
		}

		difference := differences[found]
		if next, _, ok := p[position+1:].Lookup(database, difference.Replacement); ok && next.Replacement != "" {
			difference.Replacement = next.Replacement
		}

		return difference, patch.Version, true
	}

	return KeyDifference{}, install.Version{}, false
}

// LookupFile returns the last thing the patches did to a file of the game, as a KeyDifference's
// Difference says it, with the version that did it, and false where none did anything.
func (p Patches) LookupFile(relativePath string) (difference string, version install.Version, ok bool) {
	for _, patch := range slices.Backward(p) {
		hasFile := func(list []string) bool {
			_, ok := slices.BinarySearch(list, relativePath)

			return ok
		}

		switch {
		case hasFile(patch.AddedFiles):
			return DifferenceAdded, patch.Version, true
		case hasFile(patch.ChangedFiles):
			return DifferenceChanged, patch.Version, true
		case hasFile(patch.RemovedFiles):
			return DifferenceRemoved, patch.Version, true
		}
	}

	return "", install.Version{}, false
}

// ListVersionRange returns the patches after the version a mod is made for, up to the installed
// one's. A mod's version that ends in a star, as 1.13.*, is the oldest known version it matches. An
// open beta's patch is compared with the release before it, so it is one of them only where the
// install is on that beta. It returns false where the range is not known: where Match does not
// judge the two versions, and where no patch reaches back to the mod's.
func (p Patches) ListVersionRange(modVersion, installVersion install.Version) (Patches, bool) {
	matches, judged := modVersion.Match(installVersion)
	if matches || !judged {
		return nil, judged
	}

	start, ok := p.findStart(modVersion, installVersion)
	if !ok {
		return nil, false
	}

	isRelease := func(patch Patch) bool { return patch.Version.String() == installVersion.String() }
	hasRelease := slices.ContainsFunc(p, isRelease)

	var list Patches
	for _, patch := range p {
		isInside := patch.Version.Compare(start) > 0 && patch.Version.Compare(installVersion) <= 0
		if isInside && (!patch.Version.IsBeta() || !hasRelease && patch.Version.IsInstalled(installVersion)) {
			list = append(list, patch)
		}
	}

	return list, true
}

// findStart returns the version that a range begins after: the oldest known one the mod's version
// matches, else the mod's own, where a patch goes from a version before it to one after. It returns
// false where there is neither.
func (p Patches) findStart(modVersion, installVersion install.Version) (install.Version, bool) {
	for _, patch := range p {
		for _, version := range []install.Version{patch.Base, patch.Version} {
			if matches, _ := modVersion.Match(version); matches && version.Compare(installVersion) <= 0 {
				return version, true
			}
		}
	}

	number, _, _ := strings.Cut(modVersion.String(), ".*")
	own := install.ParseVersion(number)

	return own, slices.ContainsFunc(p, func(patch Patch) bool {
		return patch.Base.Compare(own) <= 0 && own.Compare(patch.Version) < 0 &&
			patch.Version.Compare(installVersion) <= 0
	})
}
