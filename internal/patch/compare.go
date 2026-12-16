package patch

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/schema"
)

// A Snapshot is what PMT keeps of one game version to compare a later one with.
type Snapshot struct {
	Version install.Version

	// Dumps are the dump files as the game wrote them, by name. HasDumps is whether they are the
	// version's own: until the game has written them, they are those of the last version that had
	// its own.
	Dumps    map[string][]byte
	HasDumps bool

	// FileHashes holds the hash of each file's content, by its relative path.
	FileHashes map[string]string

	// DefinitionHashes holds, by database and key, the sum of the hashes of a key's copies, which
	// is the same in whatever order they are read. A localization key's is 0.
	DefinitionHashes map[string]map[string]uint64
}

// ToSnapshot returns the snapshot of a game version from the indexes of the game's own roots, which
// mounts holds. The dumps are nil where the game has written none since it was last updated. Only
// the files the game reads count, and of the localization only the base language's, which the
// indexes must have: what a user reads the game in is no difference. A definition known in its own
// file alone is left out.
func ToSnapshot(
	version install.Version, dumps map[string][]byte, mounts *files.Mounts, indexes []*index.Index,
) *Snapshot {
	snapshot := &Snapshot{
		Version: version, Dumps: dumps, HasDumps: dumps != nil,
		FileHashes: map[string]string{}, DefinitionHashes: map[string]map[string]uint64{},
	}

	for _, rootIndex := range indexes {
		for _, file := range rootIndex.Files {
			position, ok := mounts.FindFile(file.Path)
			if !ok || !mounts.IsLoaded(position) || !index.IsScanned(file.File, []loc.Language{loc.BaseLanguage}) {
				continue
			}

			snapshot.FileHashes[file.RelativePath] = file.Hash
			for _, occurrence := range rootIndex.ListFileOccurrences(file) {
				if occurrence.Role == document.RoleRefers || occurrence.Local {
					continue
				}

				hashes := snapshot.DefinitionHashes[occurrence.Database]
				if hashes == nil {
					hashes = map[string]uint64{}
					snapshot.DefinitionHashes[occurrence.Database] = hashes
				}

				// A text the game words anew is no difference a mod has to follow.
				if occurrence.Role == document.RoleLocalizes {
					occurrence.Hash = 0
				}

				hashes[occurrence.Key] += occurrence.Hash
			}
		}
	}

	return snapshot
}

// Compare returns the patch between two versions' snapshots, by the schema of the later one. The
// dumps are compared only where the later version has its own.
func Compare(gameSchema *schema.Schema, before, after *Snapshot) Patch {
	patch := Patch{
		Version: after.Version, Base: before.Version, HasDumps: after.HasDumps,
		KeyDifferences: compareDefinitions(gameSchema, before, after),
	}
	if after.HasDumps {
		patch.KeyDifferences = joinDumps(patch.KeyDifferences, compareDumps(gameSchema, before, after))
	}

	isChanged := func(before, after string) bool { return before != after }
	for _, difference := range compareKeys(before.FileHashes, after.FileHashes, isChanged) {
		switch difference.Difference {
		case DifferenceAdded:
			patch.AddedFiles = append(patch.AddedFiles, difference.Key)
		case DifferenceChanged:
			patch.ChangedFiles = append(patch.ChangedFiles, difference.Key)
		case DifferenceRemoved:
			patch.RemovedFiles = append(patch.RemovedFiles, difference.Key)
		}
	}

	return patch
}

// compareDefinitions returns what differs in the definitions of the game's files, by database. A
// key with no hash is never changed. A database that one version has none of is left out where that
// version has its files: a release of PMT reads it that did not before, or no longer does, and the
// game did not change.
func compareDefinitions(gameSchema *schema.Schema, before, after *Snapshot) map[string][]KeyDifference {
	databases := maps.Clone(before.DefinitionHashes)
	maps.Copy(databases, after.DefinitionHashes)

	compared := map[string][]KeyDifference{}
	isChanged := func(before, after uint64) bool { return before != 0 && after != 0 && before != after }
	for database := range databases {
		beforeHashes, afterHashes := before.DefinitionHashes[database], after.DefinitionHashes[database]
		if len(beforeHashes) == 0 && before.hasFileOf(gameSchema.Databases[database]) ||
			len(afterHashes) == 0 && after.hasFileOf(gameSchema.Databases[database]) {
			continue
		}

		if differences := compareKeys(beforeHashes, afterHashes, isChanged); len(differences) > 0 {
			compared[database] = joinRenamed(differences, beforeHashes, afterHashes)
		}
	}

	return compared
}

// hasFileOf reports whether the version has a file where a database's definitions are written. It
// is true of nil, a database the schema has no more, since nothing tells where its files are.
func (s *Snapshot) hasFileOf(database *schema.Database) bool {
	if database == nil {
		return true
	}

	databasePath := "/" + cmp.Or(database.File, database.Folder) + "/"
	for relativePath := range s.FileHashes {
		if strings.Contains("/"+relativePath+"/", databasePath) {
			return true
		}
	}

	return false
}

// joinRenamed returns a database's differences with each key that was renamed as one: where a key
// gone and a key come hold the same definition, and no other key of either version holds it. What
// several keys hold, as a script value of one number, tells nothing of which became which.
func joinRenamed(differences []KeyDifference, beforeHashes, afterHashes map[string]uint64) []KeyDifference {
	beforeHolders, afterHolders := listHolders(beforeHashes), listHolders(afterHashes)

	replacements, isReplacement := map[string]string{}, map[string]bool{}
	for hash, oldKeys := range beforeHolders {
		newKeys := afterHolders[hash]
		if len(oldKeys) != 1 || len(newKeys) != 1 {
			continue
		}

		_, isKept := afterHashes[oldKeys[0]]
		_, isOld := beforeHashes[newKeys[0]]
		if !isKept && !isOld {
			replacements[oldKeys[0]], isReplacement[newKeys[0]] = newKeys[0], true
		}
	}

	var joined []KeyDifference
	for _, difference := range differences {
		if isReplacement[difference.Key] {
			continue
		}

		if replacement, ok := replacements[difference.Key]; ok {
			difference.Difference, difference.Replacement = DifferenceRenamed, replacement
		}

		joined = append(joined, difference)
	}

	return joined
}

// listHolders returns the keys that hold each definition, by its hash.
func listHolders(hashes map[string]uint64) map[uint64][]string {
	holders := map[uint64][]string{}
	for key, hash := range hashes {
		if hash != 0 {
			holders[hash] = append(holders[hash], key)
		}
	}

	return holders
}

// joinDumps returns a patch's differences with those of the dumps' lists among them. Victoria 3's
// on_actions is both a folder's database and a list: a key that differs in both has one difference,
// the definition's, with what the dumps say of it.
func joinDumps(differences, dumps map[string][]KeyDifference) map[string][]KeyDifference {
	joined := maps.Clone(differences)
	for database, list := range dumps {
		own := slices.Clone(joined[database])
		for _, difference := range list {
			position, ok := slices.BinarySearchFunc(own, difference.Key, KeyDifference.compareKey)
			if !ok {
				own = slices.Insert(own, position, difference)

				continue
			}

			both := &own[position]
			both.ChangedFacts, both.Before, both.After = difference.ChangedFacts, difference.Before, difference.After
		}

		joined[database] = own
	}

	return joined
}

// compareDumps returns what differs in the lists of the dumps, by the database of each. A list that
// one side lacks is not compared, and neither are the modifiers where one side names each and the
// other writes them with placeholders: every key of them would differ. Custom localization is
// defined in files, which tell its differences.
func compareDumps(gameSchema *schema.Schema, before, after *Snapshot) map[string][]KeyDifference {
	isDefined := func(database, key string) bool {
		_, isBefore := before.DefinitionHashes[database][key]
		_, isAfter := after.DefinitionHashes[database][key]

		return isBefore || isAfter
	}
	beforeLists := listDumpFields(gameSchema, before.Dumps, isDefined)

	compared := map[string][]KeyDifference{}
	isChanged := func(before, after *schema.Field) bool { return len(listChangedFacts(before, after)) > 0 }
	for database, afterFields := range listDumpFields(gameSchema, after.Dumps, isDefined) {
		beforeFields := beforeLists[database]
		if len(beforeFields) == 0 || len(afterFields) == 0 || database == schema.CustomLocalization ||
			database == schema.Modifiers && hasPlaceholder(beforeFields) != hasPlaceholder(afterFields) {
			continue
		}

		differences := compareKeys(beforeFields, afterFields, isChanged)
		for position, difference := range differences {
			difference.Before, difference.After = beforeFields[difference.Key], afterFields[difference.Key]
			if difference.Difference == DifferenceChanged {
				difference.ChangedFacts = listChangedFacts(difference.Before, difference.After)
			}

			differences[position] = difference
		}

		if len(differences) > 0 {
			compared[database] = differences
		}
	}

	return compared
}

// listDumpFields returns what dumps say of each key they list, by database. A data function is kept
// by its data type's key and its own, as Character.GetName. A key that a definition makes is kept
// as its star key, with no facts, so that a new scripted relation is no new trigger.
func listDumpFields(
	gameSchema *schema.Schema, dumps map[string][]byte, isDefined func(database, key string) bool,
) map[string]map[string]*schema.Field {
	lists := map[string]map[string]*schema.Field{}
	for list, database := range schema.ParseDumps(dumps) {
		fields := map[string]*schema.Field{}
		for key, definition := range database.Definitions {
			starKey, isMade := findStarKey(gameSchema, list, key, isDefined)
			switch {
			case list == schema.DataTypes:
				for functionKey, function := range definition.Fields {
					fields[key+"."+functionKey] = function
				}
			case isMade:
				fields[starKey] = &schema.Field{Key: starKey}
			default:
				fields[key] = definition
			}
		}

		lists[list] = fields
	}

	return lists
}

// findStarKey returns the star key that a key of a list of the dumps is made by, and false for one
// that no definition makes. Where several fit, it is the longest, and the first in order of those
// as long. A star key that is the definition's own key and nothing else, as a modifier's is, makes
// none.
func findStarKey(
	gameSchema *schema.Schema, list, key string, isDefined func(database, key string) bool,
) (string, bool) {
	for _, match := range gameSchema.ListStarKeyMatches(list, key) {
		if match.StarKey != schema.KeyPlace && isDefined(match.Database, match.Key) {
			return match.StarKey, true
		}
	}

	return "", false
}

// hasPlaceholder reports whether a list of modifiers writes one with a placeholder, as
// $CULTURE$_opinion.
func hasPlaceholder(modifiers map[string]*schema.Field) bool {
	for key := range modifiers {
		if strings.Contains(key, "$") {
			return true
		}
	}

	return false
}

// listChangedFacts returns the names of the facts that differ in what two versions' dumps say of a
// key.
func listChangedFacts(before, after *schema.Field) []string {
	facts := []struct {
		name   string
		isSame bool
	}{
		{"description", before.Description == after.Description},
		{"scopes", slices.Equal(before.Scopes, after.Scopes)},
		{"output scopes", slices.Equal(before.OutputScopes, after.OutputScopes)},
		{"arguments", slices.Equal(before.Arguments, after.Arguments)},
		{"value", before.Value == after.Value},
	}

	var changed []string
	for _, fact := range facts {
		if !fact.isSame {
			changed = append(changed, fact.name)
		}
	}

	return changed
}

// compareKeys returns, in their order, the keys that two maps do not hold alike: added where only
// the later map has the key, removed where only the earlier has it, and changed where isChanged
// tells its two values apart.
func compareKeys[V any](before, after map[string]V, isChanged func(before, after V) bool) []KeyDifference {
	var differences []KeyDifference
	for key, afterValue := range after {
		beforeValue, ok := before[key]
		switch {
		case !ok:
			differences = append(differences, KeyDifference{Key: key, Difference: DifferenceAdded})
		case isChanged(beforeValue, afterValue):
			differences = append(differences, KeyDifference{Key: key, Difference: DifferenceChanged})
		}
	}

	for key := range before {
		if _, ok := after[key]; !ok {
			differences = append(differences, KeyDifference{Key: key, Difference: DifferenceRemoved})
		}
	}

	slices.SortFunc(differences, func(difference, other KeyDifference) int {
		return strings.Compare(difference.Key, other.Key)
	})

	return differences
}
