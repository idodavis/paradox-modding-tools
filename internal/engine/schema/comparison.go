package schema

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"paradox-modding-tools/internal/engine/lang"
)

// KeyChange is one dump symbol or defined key that a game patch added, removed or changed.
type KeyChange struct {
	Database    string   `json:"database"`
	Key         string   `json:"key"`
	Status      Status   `json:"status"`
	Description string   `json:"description"`
	Differences []string `json:"differences"`
}

// Status names what a patch did to a key or game file.
type Status string

// Status constants.
const (
	StatusAdded   Status = "added"
	StatusRemoved Status = "removed"
	StatusChanged Status = "changed"
)

const (
	factSentence    = "sentence"
	factScopes      = "scopes"
	factTarget      = "target"
	factTraits      = "traits"
	factTriggers    = "triggers"
	factEffects     = "effects"
	factScope       = "scope"
	factHardcoded   = "hardcoded"
	factDescription = "description"
	factReturns     = "return type"
	factArguments   = "arguments"
)

type dumpFact struct{ label, value string }

type dumpEntry struct {
	description string
	facts       []dumpFact
}

type dumpEntryKey struct{ database, key string }

// Compare returns the Status of every key where old and current maps differ.
func Compare[K comparable, V any](
	old, current map[K]V, differs func(earlier, latest V) bool,
) map[K]Status {
	statuses := make(map[K]Status)
	for key, latest := range current {
		earlier, ok := old[key]
		switch {
		case !ok:
			statuses[key] = StatusAdded
		case differs(earlier, latest):
			statuses[key] = StatusChanged
		}
	}

	for key := range old {
		if _, ok := current[key]; !ok {
			statuses[key] = StatusRemoved
		}
	}

	return statuses
}

// CompareDumps returns what changed across dump entries between old and current versions, sorted
// by database and key.
func CompareDumps(old, current *Dumps, language *lang.Schema) []KeyChange {
	if old == nil || current == nil {
		return nil
	}

	compared := map[string]bool{
		lang.DataFunctionsDatabase: len(old.DataTypes) > 0 && len(current.DataTypes) > 0,
		lang.ScopeTypesDatabase:    len(old.Scopes) > 0 && len(current.Scopes) > 0,
		lang.ModifiersDatabase:     hasTemplateKey(old.Modifiers) == hasTemplateKey(current.Modifiers),
	}
	before, after := listDumpEntries(old, language), listDumpEntries(current, language)
	differs := func(earlier, latest dumpEntry) bool {
		return len(listDifferences(earlier, latest)) > 0
	}

	var changes []KeyChange
	for place, status := range Compare(before, after, differs) {
		if isCompared, ok := compared[place.database]; ok && !isCompared {
			continue
		}

		change := KeyChange{
			Database:    place.database,
			Key:         place.key,
			Status:      status,
			Description: after[place].description,
		}
		switch status {
		case StatusRemoved:
			change.Description = before[place].description
		case StatusChanged:
			change.Differences = listDifferences(before[place], after[place])
		}

		changes = append(changes, change)
	}

	return sortChanges(changes)
}

// CompareKeys returns added, removed and hash-changed defined keys across databases, sorted by
// database and key.
func CompareKeys(
	old, current map[string][]string, oldHashes, currentHashes map[string][]uint32,
) []KeyChange {
	differs := func(earlier, latest uint32) bool {
		return earlier != 0 && latest != 0 && earlier != latest
	}

	var changes []KeyChange
	for place, status := range Compare(listKeys(old, oldHashes), listKeys(current, currentHashes), differs) {
		changes = append(changes, KeyChange{
			Database: place.database,
			Key:      place.key,
			Status:   status,
		})
	}

	return sortChanges(changes)
}

func sortChanges(changes []KeyChange) []KeyChange {
	slices.SortFunc(changes, CompareChanges)

	return changes
}

// CompareChanges orders KeyChange values by database and then by key.
func CompareChanges(first, second KeyChange) int {
	return cmp.Or(
		strings.Compare(first.Database, second.Database),
		strings.Compare(first.Key, second.Key),
	)
}

func listKeys(keys map[string][]string, hashes map[string][]uint32) map[dumpEntryKey]uint32 {
	set := make(map[dumpEntryKey]uint32)
	for database, names := range keys {
		beside := append(slices.Clone(hashes[database]), make([]uint32, len(names))...)
		for pos, name := range names {
			set[dumpEntryKey{database: database, key: name}] = beside[pos]
		}
	}

	return set
}

func hasTemplateKey(keys map[string]bool) bool {
	for key := range keys {
		if strings.Contains(key, "$") {
			return true
		}
	}

	return false
}

func listDifferences(earlier, latest dumpEntry) []string {
	var labels []string
	for pos, f := range latest.facts {
		if pos < len(earlier.facts) && earlier.facts[pos].value != f.value {
			labels = append(labels, f.label)
		}
	}

	return labels
}

func listDumpEntries(dumps *Dumps, language *lang.Schema) map[dumpEntryKey]dumpEntry {
	entries := make(map[dumpEntryKey]dumpEntry)
	for _, sym := range dumps.Symbols {
		place := dumpEntryKey{database: findDumpDatabase(sym.Declared), key: sym.Name}
		symEntry := dumpEntry{description: firstLine(sym.Description)}
		if starKeys := language.FindStarKeys(place.database, place.key); len(starKeys) > 0 {
			place.key = starKeys[0].Key
		} else {
			symEntry.facts = []dumpFact{
				{factSentence, sym.Description},
				{factScopes, strings.Join(slices.Sorted(slices.Values(sym.Scopes)), ",")},
				{factTarget, sym.Target},
				{factTraits, sym.Traits},
			}
		}

		if _, exists := entries[place]; !exists {
			entries[place] = symEntry
		}
	}

	for key, scope := range dumps.Scopes {
		entries[dumpEntryKey{database: lang.ScopeTypesDatabase, key: key}] = dumpEntry{
			facts: []dumpFact{
				{factTriggers, strconv.FormatBool(scope.Triggers)},
				{factEffects, strconv.FormatBool(scope.Effects)},
			},
		}
	}

	for key := range dumps.Modifiers {
		entries[dumpEntryKey{database: lang.ModifiersDatabase, key: key}] = dumpEntry{}
	}

	if language != nil && language.OnActions != "" {
		for key, action := range dumps.OnActions {
			entries[dumpEntryKey{database: language.OnActions, key: key}] = dumpEntry{
				facts: []dumpFact{
					{factScope, action.Scope},
					{factHardcoded, strconv.FormatBool(action.Hardcoded)},
				},
			}
		}
	}

	for _, dataType := range dumps.DataTypes {
		for _, fn := range dataType.Functions {
			entries[dumpEntryKey{
				database: lang.DataFunctionsDatabase,
				key:      dataType.Name + "." + fn.Name,
			}] = dumpEntry{
				description: firstLine(fn.Description),
				facts: []dumpFact{
					{factDescription, fn.Description},
					{factReturns, fn.Returns},
					{factArguments, strings.Join(fn.Arguments, ", ")},
				},
			}
		}
	}

	return entries
}

func findDumpDatabase(declared string) string {
	for _, sec := range dumpSections {
		if sec.declared == declared {
			return sec.database
		}
	}

	return ""
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")

	return strings.TrimSpace(line)
}
