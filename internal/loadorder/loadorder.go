// Package loadorder answers for a game and a list of mods read together: what a definition is,
// which of its copies the game uses and why, where it is referred to, what is wrong with the mods,
// and what a GUI window or a coat of arms comes to with all it is made from applied. It works every
// answer out from the indexes of the roots, and no package above it reads the rules of a game
// again.
//
// A LoadOrder changes none of what it is built from, so another order of the same mods is another
// LoadOrder over the same indexes, with nothing scanned.
//
// Nothing here fails over a file. One that cannot be read gives no text and no records.
package loadorder

import (
	"cmp"
	"slices"
	"strings"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/patch"
	"paradox-modding-tools/internal/schema"
)

// BuildOptions are what a LoadOrder is built from.
type BuildOptions struct {
	Schema *schema.Schema

	// Mounts are the game's roots and then the mods', in load order, and Indexes the index of each
	// of their roots, in the same order.
	Mounts  *files.Mounts
	Indexes []*index.Index

	// Mods are the mods, in load order.
	Mods []Mod

	// Languages are the languages a title is read in, the first that has its text. Build adds the
	// base language after them where they lack it.
	Languages []loc.Language

	// Patches are the game's patches, and InstallVersion the version that is installed.
	Patches        patch.Patches
	InstallVersion install.Version
}

// A Mod is one mod of a load order, as its descriptor and the workspace say.
type Mod struct {
	// Origin is the mod's id, which its root and its files have as their origin.
	Origin string `json:"origin"`
	Name   string `json:"name"`

	// GameVersion is the version of the game its descriptor says it is made for.
	GameVersion install.Version `json:"gameVersion"`

	// DescriptorPath is the path of its descriptor, and "" where it has none.
	DescriptorPath string `json:"descriptorPath"`

	// Dependencies are the origins of the mods it depends on, and MissingDependencies the names of
	// those the workspace does not have.
	Dependencies        []string `json:"dependencies"`
	MissingDependencies []string `json:"missingDependencies"`

	// IsExternal is whether it is someone else's, and IsIgnored whether what it and the other mods
	// do to each other is left out of a report.
	IsExternal bool `json:"isExternal"`
	IsIgnored  bool `json:"isIgnored"`
}

// A LoadOrder is a game and a list of mods, in the order the game reads them. It is safe for use by
// several goroutines.
type LoadOrder struct {
	BuildOptions

	// ranks holds where each file comes in the order the game reads files, by its position in the
	// mounts. Only a file an index has is ranked.
	ranks []int32

	// localizations is the database the localization keys are held as. No schema has one.
	localizations *schema.Database

	walked *walkedFiles
}

// Build returns the load order of the given options.
func Build(options BuildOptions) *LoadOrder {
	if !slices.Contains(options.Languages, loc.BaseLanguage) {
		options.Languages = append(slices.Clone(options.Languages), loc.BaseLanguage)
	}

	l := &LoadOrder{
		BuildOptions: options, walked: &walkedFiles{}, ranks: make([]int32, len(options.Mounts.Files)),
		localizations: &schema.Database{
			Field: schema.Field{Key: schema.ValueLocalization}, Folder: loc.LocalizationFolder,
			WinnerRule: cmp.Or(options.Schema.LocalizationWinnerRule, options.Schema.WinnerRule),
		},
	}

	var positions []int32
	for _, rootIndex := range options.Indexes {
		for _, file := range rootIndex.Files {
			if position, ok := options.Mounts.FindFile(file.Path); ok {
				positions = append(positions, position)
			}
		}
	}

	slices.SortFunc(positions, func(position, other int32) int {
		paths, roots := options.Mounts.ComparePaths(position, other), options.Mounts.CompareRoots(position, other)

		return cmp.Or(paths, roots, cmp.Compare(position, other))
	})
	for rank, position := range positions {
		l.ranks[position] = int32(rank)
	}

	return l
}

// Filter returns the load order of the game and of those mods alone whose origins are given.
func (l *LoadOrder) Filter(origins []string) *LoadOrder {
	filtered := *l
	filtered.Mounts = l.Mounts.Filter(origins)
	filtered.Mods = slices.DeleteFunc(slices.Clone(l.Mods), func(mod Mod) bool {
		return !slices.Contains(origins, mod.Origin)
	})

	return &filtered
}

// FindMod returns the mod of an origin, and false for the game and for a mod not in the load order.
func (l *LoadOrder) FindMod(origin string) (Mod, bool) {
	position := slices.IndexFunc(l.Mods, func(mod Mod) bool { return mod.Origin == origin })
	if position < 0 {
		return Mod{}, false
	}

	return l.Mods[position], true
}

// ListDependencies returns the origins of the mods that a mod depends on, and of those that each of
// them does, in load order.
func (l *LoadOrder) ListDependencies(origin string) []string {
	found := map[string]bool{}
	var add func(origin string)
	add = func(origin string) {
		mod, ok := l.FindMod(origin)
		if !ok || found[origin] {
			return
		}

		found[origin] = true
		for _, dependency := range mod.Dependencies {
			add(dependency)
		}
	}
	add(origin)

	var dependencies []string
	for _, mod := range l.Mods {
		if found[mod.Origin] && mod.Origin != origin {
			dependencies = append(dependencies, mod.Origin)
		}
	}

	return dependencies
}

// describeOrigin returns the name of a mod, and the words for the game where the origin is its.
func (l *LoadOrder) describeOrigin(origin string) string {
	if origin == files.OriginVanilla {
		return "the game"
	}

	mod, _ := l.FindMod(origin)

	return cmp.Or(mod.Name, origin)
}

// lookupDatabase returns the database of a key, where the localization keys are one too, and false
// where there is none.
func (l *LoadOrder) lookupDatabase(key string) (*schema.Database, bool) {
	if key == l.localizations.Key {
		return l.localizations, true
	}

	database, ok := l.Schema.Databases[key]

	return database, ok
}

// A Copy is one copy of a definition or of a localization key.
type Copy struct {
	document.Occurrence

	// Origin is the mod the copy is in, or files.OriginVanilla.
	Origin string `json:"origin"`

	// Language is the language of a localization's copy, and "" for any other.
	Language loc.Language `json:"language,omitempty"`

	// CopyState is what the copy is in the load order: CopyStateWinner or one of the constants
	// beside it. It is "" in a database that sets up another's definitions, where none wins.
	CopyState string `json:"copyState,omitempty"`

	// index is the index the copy is in, file the position of its file in the mounts, and
	// isReplacing whether it is a localization below a replace folder.
	index       *index.Index
	file        int32
	isReplacing bool

	// isTaken is whether the game uses the copy, alone or joined to others.
	isTaken bool

	// winnerOrigin and winnerHash are the origin and the hash of the copy the game uses in place of
	// this one, "" and 0 for one it uses or does not read.
	winnerOrigin string
	winnerHash   uint64
}

// listCopies returns the copies of a database's key in the files of the load order, in the order of
// the roots and of their files, read by the game or not.
func (l *LoadOrder) listCopies(database, key string) []Copy {
	var copies []Copy
	for _, rootIndex := range l.Indexes {
		for _, occurrence := range rootIndex.ListOccurrences(database, key, document.RoleDefines, document.RoleLocalizes) {
			if found, ok := l.makeCopy(rootIndex, occurrence); ok {
				copies = append(copies, found)
			}
		}
	}

	return copies
}

// makeCopy returns an occurrence of an index as a copy, and false where its file is none of the
// load order's.
func (l *LoadOrder) makeCopy(rootIndex *index.Index, occurrence document.Occurrence) (Copy, bool) {
	position, ok := l.Mounts.FindFile(occurrence.Site.Path)
	if !ok || !l.Mounts.Has(position) {
		return Copy{}, false
	}

	made := Copy{Occurrence: occurrence, Origin: rootIndex.Root.Origin, index: rootIndex, file: position}
	if occurrence.Role == document.RoleLocalizes {
		file, _ := rootIndex.FindOccurrenceFile(occurrence)
		made.Language, made.isReplacing = file.Language, loc.IsReplacing(file.RelativePath)
	}

	return made, true
}

// describeDatabase returns a database's key in plain words, as scripted effects for
// scripted_effects, and the words for what a path names.
func describeDatabase(key string) string {
	if key == schema.ValueFile {
		return "the files the game reads"
	}

	return strings.ReplaceAll(key, "_", " ")
}
