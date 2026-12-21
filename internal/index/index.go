// Package index keeps what a scan found in one root: every key its files define, refer to or
// localize, with where each is written, and the findings of each file. Scan makes the index of a
// root and keeps it in a cache, so that the next scan walks only the files that changed.
//
// After some files of a root changed, ScanFiles makes an index of those alone, and Filter gives the
// root's first index without them. The two together are the root's, so that a change costs what
// changed, however large the root is.
//
// An index knows its own root alone. Which of several copies the game uses, and what a reference
// finds, rest on the load order, and are for the package above to say.
//
// Nothing here fails over what it reads. A file that cannot be read has no occurrences, and a cache
// that cannot be read is made again.
package index

import (
	"cmp"
	"fmt"
	"slices"
	"sort"
	"strings"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/schema"
)

// An Index is what a scan found in one root. Nothing changes it once it is made, so it is safe for
// use by several goroutines.
type Index struct {
	Root files.Root

	// Files are the files the scan read, in the order of their relative paths.
	Files []File

	// Occurrences are the occurrences of the files, file by file, and each file's in the order
	// the walk gives them. Those of a file Filter left out are there still, and in no answer.
	Occurrences []keptOccurrence

	// Texts holds once each text the occurrences are written with, and the folded keys of the
	// databases in anyCase. The first is "".
	Texts []string

	// textPositions holds where each text is in Texts.
	textPositions map[string]uint32

	// anyCase holds the databases whose keys are written in any letter case, by their position in
	// Texts.
	anyCase map[uint32]*schema.Database

	// byKey holds the positions of the occurrences in the order of their folded keys' positions in
	// Texts, and keyStarts where those of each key start in it, with its length last.
	byKey, keyStarts []int32

	// byDatabase holds the positions of the occurrences that define, by their database's position
	// in Texts.
	byDatabase map[uint32][]int32
}

// A File is one file of an index.
type File struct {
	files.File

	Findings []document.Finding

	// Language is the language a localization file is for, and "" for any other file.
	Language loc.Language

	// UnknownCounts holds how many of the file's records have each cause of not being known, by
	// the cause's id.
	UnknownCounts map[string]int

	// Start and End are where the file's occurrences are in the index's, the end left out.
	Start, End int32
}

// A keptOccurrence is an occurrence as an index keeps it. A game has millions, so each text of one
// is its position in the index's Texts, and its path is its file's.
type keptOccurrence struct {
	Texts [textCount]uint32

	StartLine, StartColumn, EndLine, EndColumn int32

	Holder, Priority     int32
	Own, Optional, Local bool
	Hash                 uint64
}

// parameterSeparator stands between an occurrence's parameters in their one text. Neither a
// parameter's key nor its default can hold it.
const parameterSeparator = "$"

// Where each text of an occurrence is in a keptOccurrence's Texts.
const (
	textDatabase = iota
	textKey
	textRole

	// textField is a reference's field. A defining occurrence has none, and its definition group
	// stands there: a text more would make each of the millions eight bytes longer.
	textField

	textParameters
	textEntryMode
	textDate
	textCount
)

// newIndex returns an index of a root with no files.
func newIndex(root files.Root) *Index {
	return &Index{Root: root, Texts: []string{""}, textPositions: map[string]uint32{"": 0}}
}

// Filter returns the index with only those of its files that fit, and the index itself where every
// one does. It shares the rest with the original.
func (i *Index) Filter(fits func(file File) bool) *Index {
	isLeftOut := func(file File) bool { return !fits(file) }
	if !slices.ContainsFunc(i.Files, isLeftOut) {
		return i
	}

	filtered := *i
	filtered.Files = slices.DeleteFunc(slices.Clone(i.Files), isLeftOut)

	return &filtered
}

// ListOccurrences returns each occurrence of a key of a database that has one of the given roles,
// and each of any role where none is given, in the order of the files. Where the database takes its
// keys in any letter case, so does it.
func (i *Index) ListOccurrences(database, key string, roles ...string) []document.Occurrence {
	databaseText, hasDatabase := i.textPositions[database]
	if folding, ok := i.anyCase[databaseText]; ok {
		key = folding.FoldKey(key)
	}

	keyText, hasKey := i.textPositions[key]
	if !hasKey || !hasDatabase {
		return nil
	}

	var list []document.Occurrence
	for _, position := range i.byKey[i.keyStarts[keyText]:i.keyStarts[keyText+1]] {
		kept := i.Occurrences[position]
		isRole := len(roles) == 0 || slices.Contains(roles, i.Texts[kept.Texts[textRole]])
		if kept.Texts[textDatabase] != databaseText || !isRole {
			continue
		}

		if file, ok := i.findFileAt(position); ok {
			list = append(list, i.makeOccurrence(file, position))
		}
	}

	return list
}

// ListDatabases returns the key of each database a file the scan read defines in, in no order.
func (i *Index) ListDatabases() []string {
	keys := make([]string, 0, len(i.byDatabase))
	for databaseText := range i.byDatabase {
		keys = append(keys, i.Texts[databaseText])
	}

	return keys
}

// ListDefinitions returns each occurrence that defines a key of a database, in the order of the
// files.
func (i *Index) ListDefinitions(database string) []document.Occurrence {
	databaseText, ok := i.textPositions[database]
	if !ok {
		return nil
	}

	var list []document.Occurrence
	for _, position := range i.byDatabase[databaseText] {
		if file, ok := i.findFileAt(position); ok {
			list = append(list, i.makeOccurrence(file, position))
		}
	}

	return list
}

// ListLocalizationKeys returns each localization key of the index's files that begins with a
// text, in the order of the files, a key once for each file that gives it a text.
func (i *Index) ListLocalizationKeys(start string) []string {
	localizes, ok := i.textPositions[document.RoleLocalizes]
	if !ok {
		return nil
	}

	var keys []string
	for _, file := range i.Files {
		if file.Language == "" {
			continue
		}

		for _, kept := range i.Occurrences[file.Start:file.End] {
			if key := i.Texts[kept.Texts[textKey]]; kept.Texts[textRole] == localizes && strings.HasPrefix(key, start) {
				keys = append(keys, key)
			}
		}
	}

	return keys
}

// ListFileOccurrences returns each occurrence of one of the index's files, in the order the walk
// gives them, so that an occurrence's Holder is a position in the list.
func (i *Index) ListFileOccurrences(file File) []document.Occurrence {
	var list []document.Occurrence
	for position := file.Start; position < file.End; position++ {
		list = append(list, i.makeOccurrence(file, position))
	}

	return list
}

// ListHeld returns each occurrence written in the definition that an occurrence of the index
// defines, at any depth, in the order the walk gives them.
func (i *Index) ListHeld(defining document.Occurrence) []document.Occurrence {
	file, ok := i.FindOccurrenceFile(defining)
	if !ok {
		return nil
	}

	var list []document.Occurrence
	for position := file.Start + defining.Position + 1; position < file.End; position++ {
		if i.Occurrences[position].Holder < defining.Position {
			break
		}

		list = append(list, i.makeOccurrence(file, position))
	}

	return list
}

// FindHolder returns the occurrence that defines the definition an occurrence of the index is
// written in, and false for one written in none.
func (i *Index) FindHolder(occurrence document.Occurrence) (document.Occurrence, bool) {
	file, ok := i.FindOccurrenceFile(occurrence)
	if !ok || occurrence.Holder < 0 {
		return document.Occurrence{}, false
	}

	return i.makeOccurrence(file, file.Start+occurrence.Holder), true
}

// FindOccurrenceFile returns the file of the index an occurrence is written in, and false for one
// of another index.
func (i *Index) FindOccurrenceFile(occurrence document.Occurrence) (File, bool) {
	relativePath, ok := files.ToRelativePath(i.Root.Folder, occurrence.Site.Path)
	if !ok {
		return File{}, false
	}

	return i.FindFile(relativePath)
}

// FindFile returns the index's file at a relative path, and false where the scan read none there.
func (i *Index) FindFile(relativePath string) (File, bool) {
	position, ok := slices.BinarySearchFunc(i.Files, relativePath, func(file File, relativePath string) int {
		return strings.Compare(file.RelativePath, relativePath)
	})
	if !ok {
		return File{}, false
	}

	return i.Files[position], true
}

// findFileAt returns the file the occurrence at a position is in, and false where Filter left that
// file out.
func (i *Index) findFileAt(position int32) (File, bool) {
	found := sort.Search(len(i.Files), func(other int) bool { return i.Files[other].End > position })
	if found == len(i.Files) || i.Files[found].Start > position {
		return File{}, false
	}

	return i.Files[found], true
}

// makeOccurrence returns the occurrence at a position, which is in the given file, as the walk
// gave it.
func (i *Index) makeOccurrence(file File, position int32) document.Occurrence {
	kept := i.Occurrences[position]

	// A text that is no date, as "" is, gives the zero date.
	date, _ := jomini.ParseGameDate(i.Texts[kept.Texts[textDate]])

	var parameters []string
	if written := i.Texts[kept.Texts[textParameters]]; written != "" {
		parameters = strings.Split(written, parameterSeparator)
	}

	role := i.Texts[kept.Texts[textRole]]
	field, definitionGroup := i.Texts[kept.Texts[textField]], ""
	if role == document.RoleDefines {
		field, definitionGroup = "", field
	}

	return document.Occurrence{
		Database: i.Texts[kept.Texts[textDatabase]],
		Key:      i.Texts[kept.Texts[textKey]],
		Role:     role,
		Site: document.Site{Path: file.Path, Range: jomini.Range{
			StartLine: int(kept.StartLine), StartColumn: int(kept.StartColumn),
			EndLine: int(kept.EndLine), EndColumn: int(kept.EndColumn),
		}},
		Position:        position - file.Start,
		Holder:          kept.Holder,
		Field:           field,
		Own:             kept.Own,
		Optional:        kept.Optional,
		Parameters:      parameters,
		EntryMode:       i.Texts[kept.Texts[textEntryMode]],
		Priority:        kept.Priority,
		Hash:            kept.Hash,
		Local:           kept.Local,
		Date:            date,
		DefinitionGroup: definitionGroup,
	}
}

// keepOccurrence adds an occurrence of the index's last file.
func (i *Index) keepOccurrence(occurrence document.Occurrence) {
	date := ""
	if occurrence.Date != (jomini.GameDate{}) {
		date = fmt.Sprintf("%d.%d.%d", occurrence.Date.Year, occurrence.Date.Month, occurrence.Date.Day)
	}

	written := occurrence.Site.Range
	i.Occurrences = append(i.Occurrences, keptOccurrence{
		Texts: [textCount]uint32{
			textDatabase:   i.intern(occurrence.Database),
			textKey:        i.intern(occurrence.Key),
			textRole:       i.intern(occurrence.Role),
			textField:      i.intern(cmp.Or(occurrence.Field, occurrence.DefinitionGroup)),
			textParameters: i.intern(strings.Join(occurrence.Parameters, parameterSeparator)),
			textEntryMode:  i.intern(occurrence.EntryMode),
			textDate:       i.intern(date),
		},
		StartLine: int32(written.StartLine), StartColumn: int32(written.StartColumn),
		EndLine: int32(written.EndLine), EndColumn: int32(written.EndColumn),
		Holder: occurrence.Holder, Priority: occurrence.Priority, Hash: occurrence.Hash,
		Own: occurrence.Own, Optional: occurrence.Optional, Local: occurrence.Local,
	})
}

// intern returns the position of a text in Texts, where it is added if it is new.
func (i *Index) intern(text string) uint32 {
	position, ok := i.textPositions[text]
	if !ok {
		position = uint32(len(i.Texts))
		i.Texts = append(i.Texts, text)
		i.textPositions[text] = position
	}

	return position
}

// sortOccurrences fills what the index is asked by from its texts, its occurrences and the schema,
// none of which a cache holds.
func (i *Index) sortOccurrences(gameSchema *schema.Schema) {
	if i.textPositions == nil {
		i.textPositions = make(map[string]uint32, len(i.Texts))
		for position, text := range i.Texts {
			i.textPositions[text] = uint32(position)
		}
	}

	folded := i.foldKeys(gameSchema)
	findKeyText := func(kept *keptOccurrence) uint32 {
		// A key of one of those databases may be a key of another too, which is not folded there.
		keyText := kept.Texts[textKey]
		if folded[keyText] != 0 && i.anyCase[kept.Texts[textDatabase]] != nil {
			return folded[keyText]
		}

		return keyText
	}

	i.keyStarts = make([]int32, len(i.Texts)+1)
	for position := range i.Occurrences {
		i.keyStarts[findKeyText(&i.Occurrences[position])+1]++
	}

	for text := range i.Texts {
		i.keyStarts[text+1] += i.keyStarts[text]
	}

	// next holds where the next occurrence of each key goes.
	next := slices.Clone(i.keyStarts)
	i.byKey, i.byDatabase = make([]int32, len(i.Occurrences)), map[uint32][]int32{}
	defines := i.textPositions[document.RoleDefines]
	for position := range i.Occurrences {
		kept := &i.Occurrences[position]
		keyText, databaseText := findKeyText(kept), kept.Texts[textDatabase]
		i.byKey[next[keyText]] = int32(position)
		next[keyText]++

		if kept.Texts[textRole] == defines {
			i.byDatabase[databaseText] = append(i.byDatabase[databaseText], int32(position))
		}
	}
}

// foldKeys fills anyCase, and returns the position in Texts of the folded form of each key of those
// databases, by the key's own position, with 0 for any other text.
func (i *Index) foldKeys(gameSchema *schema.Schema) []uint32 {
	i.anyCase = map[uint32]*schema.Database{}
	folded := make([]uint32, len(i.Texts))
	for key, database := range gameSchema.Databases {
		databaseText, ok := i.textPositions[key]
		if !ok || !database.AnyCase {
			continue
		}

		i.anyCase[databaseText] = database
		for position := range i.Occurrences {
			kept := &i.Occurrences[position]
			if keyText := kept.Texts[textKey]; kept.Texts[textDatabase] == databaseText && folded[keyText] == 0 {
				folded[keyText] = i.intern(database.FoldKey(i.Texts[keyText]))
			}
		}
	}

	return folded
}
