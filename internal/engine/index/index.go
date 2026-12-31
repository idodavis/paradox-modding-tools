// Package index records every definition, reference and localization entry scanned across an
// install and a workspace's mods.
//
// An install's index is scanned once and cached as gob. A mod index stands on top of the install
// index, scanning only the mods' files and resolving winning copies, firings, relations, icon
// paths and cross-file diagnostics in load order.
//
// # Robustness
//
// Unreadable files or formats without definitions yield no occurrences without halting a scan.
// ScanMods fails only when a root folder cannot be walked, ScanFiles refuses install files,
// LoadIndex returns false when a file of the cache is missing, corrupt or of another scan, and
// lookups in unknown databases return empty results.
package index

import (
	"reflect"
	"slices"
	"strings"
	"sync"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/facts"
)

// Role names what an occurrence does with its key.
type Role uint8

// Role constants.
const (
	RoleDefines Role = iota
	RoleRefers
	RoleLocalizes
)

// Occurrence is one definition, reference or localization entry stored with interned ordinals.
type Occurrence struct {
	Span        jomini.Span
	Line        int32
	Database    uint16
	Name        uint32
	Mode        uint8
	Priority    int16
	Language    uint8
	Role        Role
	Local       bool
	Own         bool
	Firing      uint8
	Relation    uint8
	Titles      bool
	Describes   bool
	Picture     lang.PictureKind
	Conditional bool
	Parent      int32
	Statement   int32
	Hash        uint32
}

// Table interns strings into compact uint32 ordinals, cloning new strings so raw file buffers are
// never pinned on the heap.
type Table struct {
	Texts    []string
	ordinals map[string]uint32
	install  map[string]uint32 // the ordinals of the install's table under a mod's
}

// Intern returns the ordinal for text, inserting a cloned copy when text is new.
func (t *Table) Intern(text string) uint32 {
	if ordinal, ok := t.Lookup(text); ok {
		return ordinal
	}

	if t.ordinals == nil {
		t.ordinals = make(map[string]uint32)
	}

	cloned := strings.Clone(text)
	ordinal := uint32(len(t.Texts))
	t.Texts = append(t.Texts, cloned)
	t.ordinals[cloned] = ordinal

	return ordinal
}

// Lookup returns the ordinal of text, or false if text was never interned.
func (t *Table) Lookup(text string) (uint32, bool) {
	if ordinal, ok := t.install[text]; ok {
		return ordinal, true
	}

	ordinal, ok := t.ordinals[text]

	return ordinal, ok
}

// Site locates one occurrence by its file index in Files and its occurrence index in that file.
type Site struct {
	File       int32 `json:"file"`
	Occurrence int32 `json:"occurrence"`
}

// Posting groups occurrences by Role and interned Database ordinal.
type Posting struct {
	Role     Role
	Database uint16
}

// Index holds the scanned occurrences, interned string tables, mounts and postings for an install
// or a mod overlay.
type Index struct {
	*game.Mounts

	Game        string
	Stamp       int64
	Unmarked    map[int32]bool
	Occurrences [][]Occurrence
	Texts       [][]string
	Caseless    []string

	Databases Table
	Names     Table
	Modes     Table
	Languages Table

	install    *Index
	unread     map[string]bool
	postings   map[Posting][]Site // of i's own files: by name ordinal, then by file
	winners    *sync.Map
	setups     []Setup
	fileSetups map[int32][]string
}

// Narrow returns a view of a mod index restricted to the install and the given mod origins, with
// its own winner cache.
func (i *Index) Narrow(origins []string) *Index {
	narrowed := *i
	narrowed.Mounts = i.Mounts.Narrow(origins)
	narrowed.winners = &sync.Map{}

	return &narrowed
}

// Arrange returns a copy of a mod index over the given roots of its mods in their order, which
// answers for the mods in loaded alone, without re-reading files from disk. It keeps the files of
// the others.
func (i *Index) Arrange(modRoots []game.Root, loaded []string) *Index {
	installFiles, installRoots := int(i.countInstallFiles()), len(i.install.Roots)
	if reflect.DeepEqual(i.Roots[installRoots:], modRoots) {
		arranged := i.Narrow(loaded)
		arranged.unread = listUnread(arranged.Mounts)
		arranged.placeSetups()

		return arranged
	}

	positions := make(map[string][]int32)
	for _, pos := range i.ListScanned() {
		origin := i.Files[pos].Origin
		positions[origin] = append(positions[origin], pos)
	}

	arranged := *i
	list := slices.Clone(i.Files[:installFiles])
	arranged.Occurrences = slices.Clone(i.Occurrences[:installFiles])
	arranged.Texts = slices.Clone(i.Texts[:installFiles])
	arranged.Unmarked = make(map[int32]bool)

	for _, root := range modRoots {
		for _, pos := range positions[root.Origin] {
			if i.Unmarked[pos] {
				arranged.Unmarked[int32(len(list))] = true
			}

			list = append(list, i.Files[pos])
			arranged.Occurrences = append(arranged.Occurrences, i.Occurrences[pos])
			arranged.Texts = append(arranged.Texts, i.Texts[pos])
		}
	}

	roots := slices.Concat(i.Roots[:installRoots], modRoots)
	arranged.Mounts = game.NewMounts(roots, list).Narrow(loaded)
	arranged.unread = listUnread(arranged.Mounts)
	arranged.placeSetups()
	arranged.buildPostings()

	return &arranged
}

// Occurrence returns the Occurrence at site.
func (i *Index) Occurrence(site Site) Occurrence {
	return i.Occurrences[site.File][site.Occurrence]
}

// File returns the mounted File containing site.
func (i *Index) File(site Site) game.File {
	return i.Files[site.File]
}

// Language returns the localization language of site's file.
func (i *Index) Language(site Site) string {
	return i.Languages.Texts[i.Occurrence(site).Language]
}

// Text returns the stored localization entry text or define value at site, or "".
func (i *Index) Text(site Site) string {
	texts := i.Texts[site.File]
	if int(site.Occurrence) >= len(texts) {
		return ""
	}

	return texts[site.Occurrence]
}

// FindMode returns the EntryMode written on a definition site, or false for a plain definition.
func (i *Index) FindMode(schema *lang.Schema, site Site) (facts.EntryMode, bool) {
	modes := lang.AllEntryModes()
	if schema != nil && len(schema.EntryModes) > 0 {
		modes = schema.EntryModes
	}

	return lang.LookupEntryMode(i.Modes.Texts[i.Occurrence(site).Mode], modes)
}

// ListOwnFiles returns the positions of the files that i has beside the install's and answers for.
func (i *Index) ListOwnFiles() []int32 {
	return slices.DeleteFunc(i.ListScanned(), func(pos int32) bool { return !i.Covers(pos) })
}

// ListScanned returns the positions of every file that i has beside the install's, those of the
// mods it does not answer for too.
func (i *Index) ListScanned() []int32 {
	var positions []int32
	for pos := i.countInstallFiles(); int(pos) < len(i.Files); pos++ {
		if i.IsListed(pos) {
			positions = append(positions, pos)
		}
	}

	return positions
}

func (i *Index) countInstallFiles() int32 {
	if i.install == nil {
		return 0
	}

	return int32(len(i.install.Files))
}
