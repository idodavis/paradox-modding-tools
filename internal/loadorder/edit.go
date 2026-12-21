package loadorder

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
)

// A FileEdit is one act of the user on any number of files.
type FileEdit struct {
	// Label is what the act is called where it can be undone.
	Label string     `json:"label"`
	Parts []EditPart `json:"parts"`
}

// An EditPart is what a FileEdit does to one file or folder.
type EditPart struct {
	Work EditWork `json:"work"`
	Path string   `json:"path"`

	// NewPath is the path WorkMove moves to and WorkCopy copies to.
	NewPath string `json:"newPath"`

	// Edits are the edits of WorkEdit, worked out for the text as it is now.
	Edits jomini.Edits `json:"edits"`

	// Text is the text of WorkCreate, and nil for the one a new file at its path opens with.
	Text *files.Text `json:"text"`
}

// An EditWork is what an EditPart does. None of them writes over a file.
type EditWork string

const (
	// WorkEdit changes a text: an open one, which stays unsaved, and any other on disk.
	WorkEdit EditWork = "edit"

	// WorkCreate makes a file with the folders it goes in.
	WorkCreate EditWork = "create"

	// WorkCreateFolder makes a folder with the folders it goes in.
	WorkCreateFolder EditWork = "createFolder"

	// WorkMove moves or renames a file or a folder.
	WorkMove EditWork = "move"

	// WorkCopy copies a file or a folder, of the game or of an external mod too.
	WorkCopy EditWork = "copy"

	// WorkDelete moves a file or a folder to PMT's trash.
	WorkDelete EditWork = "delete"
)

// CanRename reports whether BuildRename can write a definition's new key at every copy: it has a
// copy, and each is in a mod of the user's own.
func (l *LoadOrder) CanRename(definition Definition) bool {
	return len(definition.Copies) > 0 && !slices.ContainsFunc(definition.Copies, func(current Copy) bool {
		return !l.isOwnMod(current.Origin)
	})
}

// BuildRename returns the edit that writes a new key for a definition: at each of its copies, at
// each place that refers to it, and in each word it makes, as has_relation_rival of the scripted
// relation rival. askedFrom is as Lookup takes it. A place in a file of the game or of an external
// mod is left as it is written. It returns an error for an empty key, and for a definition
// CanRename reports false of.
func (l *LoadOrder) BuildRename(database, key, askedFrom, newKey string) (FileEdit, error) {
	definition, _ := l.findDefinition(database, key, askedFrom)
	defining := l.Schema.Databases[definition.Database]
	switch {
	case strings.TrimSpace(newKey) == "":
		return FileEdit{}, errors.New("a name cannot be empty")
	case defining == nil || !l.CanRename(definition):
		return FileEdit{}, errors.New("nothing here can be renamed")
	}

	renamed := map[string]string{definition.Key: newKey}
	after := listMade(defining, newKey)
	for position, made := range listMade(defining, definition.Key) {
		renamed[made.Key] = after[position].Key
	}

	sites := map[string][]jomini.Range{}
	for _, current := range definition.Copies {
		sites[current.Site.Path] = append(sites[current.Site.Path], current.Site.Range)
	}
	for _, reference := range l.ListReferences(database, key, askedFrom) {
		if l.isOwnMod(reference.Origin) {
			sites[reference.Site.Path] = append(sites[reference.Site.Path], reference.Site.Range)
		}
	}

	edit := FileEdit{Label: fmt.Sprintf("Rename %s to %s", definition.Key, newKey)}
	for _, filePath := range slices.Sorted(maps.Keys(sites)) {
		text, err := l.ReadText(filePath)
		if err != nil {
			return FileEdit{}, err
		}

		var edits []jomini.Edit
		lines := jomini.NewLines(text.Text)
		for _, written := range sites[filePath] {
			span := jomini.ToSpan(text.Text, lines, written)
			if newWord, ok := renamed[text.Text[span.Start:span.End]]; ok {
				edits = append(edits, jomini.Edit{Span: span, Text: newWord})
			}
		}

		slices.SortFunc(edits, func(first, second jomini.Edit) int { return cmp.Compare(first.Span.Start, second.Span.Start) })
		if edits = slices.Compact(edits); len(edits) > 0 {
			edit.Parts = append(edit.Parts, MakeTextEdit(filePath, text, edits))
		}
	}

	return edit, nil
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

// CompareTexts returns the edits that turn a text into another. They change only the lines that
// differ, so that an editor of the text keeps its place.
func CompareTexts(before, after string) jomini.Edits {
	edits := jomini.Edits{Hash: jomini.HashText(before)}
	lines := jomini.NewLines(before)
	for _, hunk := range files.ListHunks(before, after) {
		start := len(before)
		if hunk.BeforeLine <= lines.Count() {
			start = lines.Span(hunk.BeforeLine - 1).Start
		}

		edits.Edits = append(edits.Edits, jomini.Edit{
			Span: jomini.Span{Start: start, End: start + len(strings.Join(hunk.Removed, ""))},
			Text: strings.Join(hunk.Added, ""),
		})
	}

	return edits
}
