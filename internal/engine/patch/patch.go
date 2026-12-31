// Package patch holds what each version of a game changed, caches Modding Co-op digests and
// local version snapshots on disk, and answers what a version range did to a key or game file.
//
// Each version is compared against its base (the latest earlier non-open-beta version). When
// multiple sources cover a version, the Co-op digest wins over the shipped history, which wins
// over a local snapshot comparison, with empty sections filled from the next source.
//
// # Robustness
//
// Missing or unreadable cache files return empty patches without failing. Unparseable supported
// version masks (such as 1.13*) yield no version range, and uncovered versions report no changes.
package patch

import (
	"cmp"
	"iter"
	"slices"
	"strings"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/schema"
)

// Patch records what one game version changed against its Base version.
type Patch struct {
	Version           string             `json:"version"`
	Base              string             `json:"base"`
	Local             bool               `json:"local"`
	DumpChanges       []schema.KeyChange `json:"dumpChanges"`
	DefinitionChanges []schema.KeyChange `json:"definitionChanges"`
	KeyRenames        []KeyRename        `json:"keyRenames"`
	GameFiles         []GameFile         `json:"gameFiles"`
	Articles          []Article          `json:"articles"`
}

// KeyRename records a key that a game patch renamed to Replacement.
type KeyRename struct {
	Key         string `json:"key"`
	Replacement string `json:"replacement"`
}

// GameFile records a vanilla file added, changed or removed by a patch.
type GameFile struct {
	RelativePath string        `json:"relativePath"`
	Status       schema.Status `json:"status"`
}

// Article is one titled section of a Modding Co-op digest's patch notes.
type Article struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	HTML     string   `json:"html"`
	Breaking bool     `json:"breaking"`
	New      bool     `json:"new"`
	Folders  []string `json:"folders"`
	Keys     []string `json:"keys"`
}

// Patches is an ordered list of Patch values from oldest to newest version.
type Patches []Patch

// Merge combines digest, shipped and local patches into one Patch per version, oldest first.
func Merge(digest, shipped, local []Patch) Patches {
	var merged Patches
	for _, list := range [][]Patch{digest, shipped, local} {
		for _, item := range list {
			pos := slices.IndexFunc(merged, func(other Patch) bool {
				return other.Version == item.Version
			})
			if pos < 0 {
				merged = append(merged, item)

				continue
			}

			target := &merged[pos]
			fillPart(&target.DumpChanges, item.DumpChanges)
			fillPart(&target.DefinitionChanges, item.DefinitionChanges)
			fillPart(&target.KeyRenames, item.KeyRenames)
			fillPart(&target.GameFiles, item.GameFiles)
			fillPart(&target.Articles, item.Articles)
		}
	}

	slices.SortFunc(merged, func(first, second Patch) int {
		return game.CompareVersions(first.Version, second.Version)
	})

	return merged
}

func fillPart[T any](part *[]T, other []T) {
	if len(*part) == 0 {
		*part = other
	}
}

// Put returns patches with item replacing any existing entry of the same version.
func Put(patches []Patch, item Patch) []Patch {
	patches = slices.DeleteFunc(patches, func(other Patch) bool {
		return other.Version == item.Version
	})

	return append(patches, item)
}

// MatchVersion reports whether a mod declaring supported runs on version, and whether supported
// has a comparable numeric/wildcard form.
func MatchVersion(supported, version string) (matches, judged bool) {
	wanted, actual := strings.Split(spellWildcard(supported), "."), strings.Split(version, ".")
	notNumber := func(part string) bool { return jomini.Classify(part) != jomini.ClassNumber }
	notWanted := func(part string) bool { return part != "*" && notNumber(part) }
	judged = supported != "" &&
		!slices.ContainsFunc(wanted, notWanted) &&
		!slices.ContainsFunc(actual, notNumber)

	for pos, part := range wanted {
		switch {
		case part == "*":
			return true, judged
		case pos >= len(actual) || part != actual[pos]:
			return false, judged
		}
	}

	return len(wanted) == len(actual), judged
}

// spellWildcard returns supported with a * that ends a number, as in 1.13*, as a part of its own.
func spellWildcard(supported string) string {
	number, ok := strings.CutSuffix(supported, "*")
	if !ok || number == "" || strings.HasSuffix(number, ".") {
		return supported
	}

	return number + ".*"
}

// ResolveStart returns the base version at which a mod's patch range begins for an install at end,
// and whether supported decided it.
func (p Patches) ResolveStart(supported, base, end string) (string, bool) {
	switch matches, judged := MatchVersion(supported, end); {
	case !judged:
		return base, false
	case matches:
		return end, true
	}

	skipBetas := !p.IsBeta(end)
	beta := ""
	for _, item := range p {
		for _, ver := range []string{item.Base, item.Version} {
			num, _, _ := strings.Cut(ver, "-")
			if matches, _ := MatchVersion(supported, num); !matches || game.CompareVersions(ver, end) > 0 {
				continue
			}

			if !skipBetas || !game.IsBeta(ver) {
				return ver, true
			}

			beta = cmp.Or(beta, ver)
		}
	}

	if beta != "" {
		return p.ResolveBase(beta), true
	}

	own, _, _ := strings.Cut(spellWildcard(supported), ".*")
	for _, item := range p {
		isSpanning := item.Base != "" &&
			game.CompareVersions(item.Base, own) <= 0 &&
			game.CompareVersions(own, item.Version) < 0 &&
			game.CompareVersions(item.Version, end) <= 0
		if isSpanning {
			return item.Base, true
		}
	}

	return "", true
}

// IsBeta reports whether version is an open beta or exists in p only with an open-beta suffix.
func (p Patches) IsBeta(version string) bool {
	if game.IsBeta(version) {
		return true
	}

	isHeld := slices.ContainsFunc(p, func(item Patch) bool { return item.Version == version })

	return !isHeld && slices.ContainsFunc(p, func(item Patch) bool {
		return game.IsBeta(item.Version) && strings.HasPrefix(item.Version, version+"-")
	})
}

// ResolveBase returns the latest non-beta version in p strictly earlier than version, or "".
func (p Patches) ResolveBase(version string) string {
	base := ""
	for _, item := range p {
		if game.IsBeta(item.Version) || game.CompareVersions(item.Version, version) >= 0 {
			continue
		}

		if base == "" || game.CompareVersions(item.Version, base) > 0 {
			base = item.Version
		}
	}

	return base
}

// ListRange returns the patches strictly after start up to and including end, omitting open betas
// unless end is an open beta.
func (p Patches) ListRange(start, end string) Patches {
	if start == "" || end == "" {
		return nil
	}

	skipBetas := !p.IsBeta(end)
	var list Patches
	for _, item := range p {
		if game.CompareVersions(item.Version, start) <= 0 || game.CompareVersions(item.Version, end) > 0 {
			continue
		}

		if !skipBetas || !game.IsBeta(item.Version) {
			list = append(list, item)
		}
	}

	return list
}

// Changes yields every dump KeyChange for database across p from oldest to newest patch.
func (p Patches) Changes(database string) iter.Seq2[string, schema.KeyChange] {
	return func(yield func(string, schema.KeyChange) bool) {
		for _, item := range p {
			for _, change := range item.DumpChanges {
				if change.Database == database && !yield(item.Version, change) {
					return
				}
			}
		}
	}
}

// FindRename returns the replacement key and oldest patch version that renamed key, or false.
func (p Patches) FindRename(key string) (string, string, bool) {
	for _, item := range p {
		for _, rename := range item.KeyRenames {
			if rename.Key == key {
				return rename.Replacement, item.Version, true
			}
		}
	}

	return "", "", false
}

// FindRemoval returns the oldest patch version that removed name from dumps (and from defined keys
// when countDefined is true).
func (p Patches) FindRemoval(name string, countDefined bool) (string, bool) {
	isRemoved := func(change schema.KeyChange) bool {
		return change.Key == name && change.Status == schema.StatusRemoved
	}

	for _, item := range p {
		isDefined := countDefined && slices.ContainsFunc(item.DefinitionChanges, isRemoved)
		if isDefined || slices.ContainsFunc(item.DumpChanges, isRemoved) {
			return item.Version, true
		}
	}

	return "", false
}

// FindChange returns the newest patch version that modified the script text of name in database.
func (p Patches) FindChange(database, name string) (string, bool) {
	wanted := schema.KeyChange{Database: database, Key: name}
	for _, item := range slices.Backward(p) {
		pos, ok := slices.BinarySearchFunc(item.DefinitionChanges, wanted, schema.CompareChanges)
		if ok && item.DefinitionChanges[pos].Status == schema.StatusChanged {
			return item.Version, true
		}
	}

	return "", false
}

// FindFile returns the latest GameFile entry and patch version affecting rel, or false if none.
func (p Patches) FindFile(rel string) (GameFile, string, bool) {
	for _, item := range slices.Backward(p) {
		pos, ok := slices.BinarySearchFunc(item.GameFiles, GameFile{RelativePath: rel}, CompareFiles)
		if ok {
			return item.GameFiles[pos], item.Version, true
		}
	}

	return GameFile{}, "", false
}

// CompareFiles orders GameFile entries by RelativePath.
func CompareFiles(first, second GameFile) int {
	return strings.Compare(first.RelativePath, second.RelativePath)
}
