// Package loadorder answers for a game and a list of mods read together: what a definition is,
// which of its copies the game uses and why, where it is referred to, what is wrong with the mods
// and which edit fixes it, what a GUI window or a coat of arms comes to with all it is made from
// applied, and the hover card of a word of a file. It works every answer out from the indexes of
// the roots, and no package above it reads the rules of a game again. It writes no file: an edit
// is for its caller to apply.
//
// A LoadOrder changes none of what it is built from, so another order of the same mods is another
// LoadOrder over the same indexes, with nothing scanned. Refresh gives the one that holds after
// files changed on disk or in an editor, and reads those files alone. An open file counts as it is
// typed, saved or not, in every answer.
//
// Nothing here fails over a file. One that cannot be read gives no text and no records.
package loadorder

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
	"paradox-modding-tools/internal/patch"
	"paradox-modding-tools/internal/schema"
)

// BuildOptions are what a LoadOrder is built from.
type BuildOptions struct {
	Game   *install.Game
	Schema *schema.Schema

	// Mounts are the game's roots and then the mods', in load order, and Indexes the indexes of
	// their files. A root has one for its scan and one for each Refresh since, with no file in two.
	Mounts  *files.Mounts
	Indexes []*index.Index

	// Documents are the documents of the open files, by folded path.
	Documents map[string]*document.Document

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
	// mounts. Only a file that an index may have is ranked.
	ranks []int32

	// localizations is the database the localization keys are held as. No schema has one.
	localizations *schema.Database

	walked *walkedFiles

	// fieldUses are those BuildDefinition has read, kept until the load order changes.
	fieldUses *keptFieldUses
}

// Build returns the load order of the given options.
func Build(options BuildOptions) *LoadOrder {
	if !slices.Contains(options.Languages, loc.BaseLanguage) {
		options.Languages = append(slices.Clone(options.Languages), loc.BaseLanguage)
	}

	localizations := &schema.Database{
		Field: schema.Field{Key: schema.ValueLocalization}, Folder: loc.LocalizationFolder,
		WinnerRule: cmp.Or(options.Schema.LocalizationWinnerRule, options.Schema.WinnerRule),
	}
	localizations.FillLabels()

	return &LoadOrder{
		BuildOptions: options, walked: &walkedFiles{byPath: map[string]*document.Document{}},
		ranks: rankFiles(options.Mounts), localizations: localizations, fieldUses: &keptFieldUses{},
	}
}

// Refresh returns the load order after changes on disk, with the given documents as those of the
// open files. It reads the files that changed on disk and no other. A change of a mod's descriptor
// that changes its root or its Mod is for Build.
func (l *LoadOrder) Refresh(changes []files.FileChange, documents map[string]*document.Document) *LoadOrder {
	refreshed := *l
	refreshed.Documents = documents

	changed := map[string]bool{}
	if len(changes) > 0 {
		mounts, changedFiles := l.Mounts.Refresh(changes)
		refreshed.Mounts = mounts
		isRanked := true
		for _, file := range changedFiles {
			changed[file.FoldedPath] = true
			_, isOnDisk := mounts.FindFile(file.Path)
			before, ok := l.Mounts.FindFile(file.Path)
			isRanked = isRanked && isOnDisk && ok && l.Mounts.Files[before].RelativePath == file.RelativePath
		}

		// A file whose content alone changed is read where it was.
		if !isRanked {
			refreshed.ranks = rankFiles(mounts)
		}
	}

	for _, open := range []map[string]*document.Document{l.Documents, documents} {
		for foldedPath := range open {
			if l.Documents[foldedPath] != documents[foldedPath] {
				changed[foldedPath] = true
			}
		}
	}

	refreshed.readChanged(changed)

	return &refreshed
}

// ReplaceTexts returns the load order as it would be with the given texts in files, each under its
// path. A file need not be there yet, and the zero Text is one that is gone. Nothing is written or
// read.
func (l *LoadOrder) ReplaceTexts(texts map[string]files.Text) *LoadOrder {
	replaced := *l
	replaced.Mounts, replaced.Documents = l.Mounts.Copy(), map[string]*document.Document{}
	maps.Copy(replaced.Documents, l.Documents)

	changed, isRanked := map[string]bool{}, true
	for path, text := range texts {
		foldedPath := files.FoldPath(path)
		delete(replaced.Documents, foldedPath)
		root, hasRoot := l.Mounts.FindRoot(path)
		if !hasRoot {
			continue
		}

		changed[foldedPath] = true
		_, isListed := l.Mounts.FindFile(path)
		if text == (files.Text{}) {
			replaced.Mounts.Remove(foldedPath)
			isRanked = isRanked && !isListed

			continue
		}

		file, _ := files.ToFile(root, path)
		if !isListed {
			replaced.Mounts.Add(file)
			isRanked = false
		}
		replaced.Documents[foldedPath] = document.Walk(l.Schema, file, text)
	}

	if !isRanked {
		replaced.ranks = rankFiles(replaced.Mounts)
	}
	replaced.readChanged(changed)

	return &replaced
}

// ReadText returns the text of a file: an open file's as it is typed, and any other's from the
// disk.
func (l *LoadOrder) ReadText(filePath string) (files.Text, error) {
	if open, ok := l.Documents[files.FoldPath(filePath)]; ok {
		return open.Text, nil
	}

	return files.ReadText(filePath)
}

// ReadSnippets returns the line of code each site begins on, as it is written, for a list that
// shows a site without its file open. A site of a file that cannot be read, as one gone since the
// site was found, has "".
func (l *LoadOrder) ReadSnippets(sites []document.Site) []string {
	reader := lineReader{loadOrder: l, byPath: map[string]textLines{}}
	snippets := make([]string, len(sites))
	for position, site := range sites {
		snippets[position], _ = reader.readLine(site.Path, site.Range.StartLine)
	}

	return snippets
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

// DescribeOrigin returns the name of a mod, and the words for the game where the origin is its.
func (l *LoadOrder) DescribeOrigin(origin string) string {
	if origin == files.OriginVanilla {
		return "the game"
	}

	mod, _ := l.FindMod(origin)

	return cmp.Or(mod.Name, origin)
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

// readChanged has the load order, which is still being made, answer for the files at the folded
// paths that changed as they are now.
func (l *LoadOrder) readChanged(changed map[string]bool) {
	l.Indexes = l.refreshIndexes(changed)
	l.walked = l.walked.filter(func(filePath string) bool { return !changed[files.FoldPath(filePath)] })
	l.fieldUses = &keptFieldUses{}
}

// refreshIndexes returns the indexes without the files at the folded paths that changed, and then
// an index of those files as they are now for each root that has any.
func (l *LoadOrder) refreshIndexes(changed map[string]bool) []*index.Index {
	var indexes []*index.Index
	for _, rootIndex := range l.Indexes {
		kept := rootIndex.Filter(func(file index.File) bool { return !changed[file.FoldedPath] })
		if len(kept.Files) > 0 {
			indexes = append(indexes, kept)
		}
	}

	byFolder := map[string][]files.File{}
	for foldedPath := range changed {
		position, ok := l.Mounts.FindFile(foldedPath)
		if ok && index.IsScanned(l.Mounts.Files[position], l.Languages) {
			root, _ := l.Mounts.FindRoot(foldedPath)
			byFolder[root.Folder] = append(byFolder[root.Folder], l.Mounts.Files[position])
		}
	}

	for _, root := range l.Mounts.Roots {
		if list := byFolder[root.Folder]; len(list) > 0 {
			indexes = append(indexes, index.ScanFiles(l.Schema, root, list, l.Documents))
		}
	}

	return indexes
}

// A scannedFile is a file with the index that has it.
type scannedFile struct {
	index.File
	index *index.Index
}

// listScanned returns the scanned files of a mod, in the order of their relative paths.
func (l *LoadOrder) listScanned(origin string) []scannedFile {
	var list []scannedFile
	for _, rootIndex := range l.Indexes {
		if rootIndex.Root.Origin != origin {
			continue
		}

		for _, file := range rootIndex.Files {
			list = append(list, scannedFile{File: file, index: rootIndex})
		}
	}

	slices.SortFunc(list, func(file, other scannedFile) int { return strings.Compare(file.RelativePath, other.RelativePath) })

	return list
}

// findScanned returns the scanned file at a path, and false where no index has one.
func (l *LoadOrder) findScanned(filePath string) (scannedFile, bool) {
	for _, rootIndex := range l.Indexes {
		relativePath, isBelow := files.ToRelativePath(rootIndex.Root.Folder, filePath)
		if file, ok := rootIndex.FindFile(relativePath); ok && isBelow {
			return scannedFile{File: file, index: rootIndex}, true
		}
	}

	return scannedFile{}, false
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

// isOwnMod reports whether an origin is a mod of the user's own, whose files PMT may change.
func (l *LoadOrder) isOwnMod(origin string) bool {
	mod, ok := l.FindMod(origin)

	return ok && !mod.IsExternal
}

// findRoot returns the position of an origin's root in the mounts, and -1 where they have none.
func (l *LoadOrder) findRoot(origin string) int {
	return slices.IndexFunc(l.Mounts.Roots, func(root files.Root) bool { return root.Origin == origin })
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

// rankFiles returns where each file that an index may have comes in the order the game reads files,
// by its position in the mounts.
func rankFiles(mounts *files.Mounts) []int32 {
	var positions []int32
	for position, file := range mounts.Files {
		if mounts.IsListed(int32(position)) && index.IsScanned(file, nil) {
			positions = append(positions, int32(position))
		}
	}

	slices.SortFunc(positions, func(position, other int32) int {
		paths, roots := mounts.ComparePaths(position, other), mounts.CompareRoots(position, other)

		return cmp.Or(paths, roots, cmp.Compare(position, other))
	})

	ranks := make([]int32, len(mounts.Files))
	for rank, position := range positions {
		ranks[position] = int32(rank)
	}

	return ranks
}

// describeDatabase returns a database's label, the words for what a path names, and the key itself
// where the schema has no database of it.
func (l *LoadOrder) describeDatabase(key string) string {
	if key == schema.ValueFile {
		return "the files the game reads"
	}

	if database, ok := l.lookupDatabase(key); ok {
		return database.Label
	}

	return key
}
