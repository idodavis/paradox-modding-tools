package loadorder

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/schema"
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

	// A key of a database that takes any letter case is renamed however it is written.
	renamed := map[string]string{defining.FoldKey(definition.Key): newKey}
	after := listMade(defining, newKey)
	for position, made := range listMade(defining, definition.Key) {
		renamed[defining.FoldKey(made.key)] = after[position].key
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
			if newKey, ok := renamed[defining.FoldKey(text.Text[span.Start:span.End])]; ok {
				edits = append(edits, jomini.Edit{Span: span, Text: newKey})
			}
		}

		slices.SortFunc(edits, func(first, second jomini.Edit) int {
			return cmp.Compare(first.Span.Start, second.Span.Start)
		})
		if edits = slices.Compact(edits); len(edits) > 0 {
			edit.Parts = append(edit.Parts, MakeTextEdit(filePath, text, edits))
		}
	}

	return edit, nil
}

// A FieldValue is a value for one field of a definition's own block.
type FieldValue struct {
	// Defining is the occurrence that defines the definition, as a Copy has it.
	Defining document.Occurrence `json:"defining"`
	Field    string              `json:"field"`

	// Value is what the field is given, as script writes it, and "" for a field to take out.
	Value string `json:"value"`
}

// BuildValues returns the edit that writes each of the values: over the value the field has, as
// the block's last line where the definition does not write the field, and with the field's line
// taken out for a value of "". It returns an error for a definition its file no longer has, and
// for a field that is written as a block, which is changed in the script.
func (l *LoadOrder) BuildValues(label string, values []FieldValue) (FileEdit, error) {
	defining := make([]document.Occurrence, len(values))
	for position, value := range values {
		defining[position] = value.Defining
	}

	write := func(tree *jomini.Tree, statement int32, position int) (jomini.EditRequest, error) {
		value := values[position]
		written, isWritten := tree.FindChild(statement, value.Field)
		switch {
		case !isWritten && value.Value == "":
			return jomini.EditRequest{}, nil
		case !isWritten:
			line := value.Field + " = " + value.Value

			return jomini.EditRequest{Act: jomini.AddLast, Statement: statement, Lines: []string{line}}, nil
		case tree.Statements[written].IsBlock():
			return jomini.EditRequest{}, fmt.Errorf(
				"%s of %s is a block, which is changed in the script", value.Field, value.Defining.Key,
			)
		case value.Value == "":
			return jomini.EditRequest{Act: jomini.Remove, Statement: written}, nil
		}

		return jomini.EditRequest{Act: jomini.ReplaceValue, Statement: written, Value: value.Value}, nil
	}

	return l.editDefinitions(label, defining, write)
}

// BuildDeletion returns the edit that deletes definitions from their files, each named by the
// occurrence that defines it. It returns an error for one its file no longer has, and for one
// that is its whole file.
func (l *LoadOrder) BuildDeletion(label string, defining []document.Occurrence) (FileEdit, error) {
	return l.editDefinitions(label, defining, deleteDefinition)
}

// deleteDefinition is the request that deletes a definition's statement from its file. The file
// itself, which a definition keyed by its file is, is deleted in the explorer.
func deleteDefinition(_ *jomini.Tree, statement int32, _ int) (jomini.EditRequest, error) {
	if statement == 0 {
		return jomini.EditRequest{}, errors.New("a definition that is its whole file is deleted or moved as that file")
	}

	return jomini.EditRequest{Act: jomini.Remove, Statement: statement}, nil
}

// BuildAddition returns the edit that adds script at the end of a file of a mod of the user's
// own, which it makes where there is none. It returns an error for a file that is in no such mod.
func (l *LoadOrder) BuildAddition(label, filePath, script string) (FileEdit, error) {
	target, err := l.findOwnFile(filePath)
	if err != nil {
		return FileEdit{}, err
	}

	var lines []string
	for line := range strings.SplitSeq(strings.TrimSpace(script), "\n") {
		lines = append(lines, strings.TrimSpace(line))
	}

	added, _, err := l.addLines(target, lines, nil)
	if err != nil {
		return FileEdit{}, err
	}

	return FileEdit{Label: label, Parts: []EditPart{added}}, nil
}

// addLines returns the part of an edit that writes lines at the end of a file of a mod, which it
// makes where there is none, with the file's text once it is written. A line that declares each of
// the namespaces the file does not declare yet is written above them.
func (l *LoadOrder) addLines(target files.File, lines, namespaces []string) (EditPart, string, error) {
	text, err := l.ReadText(target.Path)
	isNew := errors.Is(err, fs.ErrNotExist)
	switch {
	case isNew:
		text = files.NewText(target.RelativePath, "")
	case err != nil:
		return EditPart{}, "", err
	}

	tree := jomini.Parse(text.Text)
	var declared, declaring []string
	for top := range tree.Children(0) {
		if statement := tree.Statements[top]; tree.TextAt(statement.Key) == l.Schema.NamespaceKey {
			declared = append(declared, tree.Unquoted(statement.Value))
		}
	}

	for _, namespace := range namespaces {
		if !slices.Contains(declared, namespace) {
			declared = append(declared, namespace)
			declaring = append(declaring, l.Schema.NamespaceKey+" = "+namespace)
		}
	}

	if len(declaring) > 0 {
		lines = slices.Concat(declaring, []string{""}, lines)
	}
	if strings.TrimSpace(text.Text) != "" {
		lines = slices.Concat([]string{""}, lines)
	}

	edits, err := tree.Edit(jomini.EditRequest{Act: jomini.AddLast, Lines: lines})
	if err != nil {
		return EditPart{}, "", err
	}

	applied, err := edits.Apply(text.Text)
	if err != nil || !isNew {
		return MakeTextEdit(target.Path, text, edits.Edits), applied, err
	}

	text.Text = applied

	return EditPart{Work: WorkCreate, Path: target.Path, Text: &text}, applied, nil
}

// findOwnFile returns the file at a path in a mod of the user's own, whether or not it is there
// yet, and an error for a path in no such mod.
func (l *LoadOrder) findOwnFile(filePath string) (files.File, error) {
	root, ok := l.Mounts.FindRoot(filePath)
	if !ok || !l.isOwnMod(root.Origin) {
		return files.File{}, fmt.Errorf("%s is in no mod of yours", filepath.Base(filePath))
	}

	target, _ := files.ToFile(root, filePath)

	return target, nil
}

// BuildMove returns the edit that moves definitions to the end of another file of a mod of the
// user's own, which it makes where there is none, with the namespace an event needs. One that is
// in that file already stays. It returns an error for a file that is in no such mod, and for a
// definition its file no longer has.
func (l *LoadOrder) BuildMove(label string, defining []document.Occurrence, newPath string) (FileEdit, error) {
	target, err := l.findOwnFile(newPath)
	if err != nil {
		return FileEdit{}, err
	}

	defining = slices.DeleteFunc(slices.Clone(defining), func(moved document.Occurrence) bool {
		return files.IsSamePath(moved.Site.Path, newPath)
	})

	var lines, namespaces []string
	move := func(tree *jomini.Tree, statement int32, position int) (jomini.EditRequest, error) {
		for line := range strings.SplitSeq(tree.TextAt(tree.Statements[statement].Span), "\n") {
			lines = append(lines, strings.TrimSpace(line))
		}
		lines = append(lines, "")

		moved := defining[position]
		if database := l.Schema.Databases[moved.Database]; database != nil && database.NeedsNamespace {
			namespaces = append(namespaces, moved.Subgroup)
		}

		return deleteDefinition(tree, statement, 0)
	}

	edit, err := l.editDefinitions(label, defining, move)
	if err != nil || len(defining) == 0 {
		return FileEdit{}, err
	}

	added, _, err := l.addLines(target, lines[:len(lines)-1], namespaces)
	if err != nil {
		return FileEdit{}, err
	}

	edit.Parts = append(edit.Parts, added)

	return edit, nil
}

// editDefinitions returns the edit of one request for each definition, a part for each file. The
// request is made from the file's tree, the definition's statement in it and the definition's
// position among those given, and one with no act changes nothing. Lines that several requests add
// to one block are added together.
func (l *LoadOrder) editDefinitions(
	label string, defining []document.Occurrence,
	request func(tree *jomini.Tree, statement int32, position int) (jomini.EditRequest, error),
) (FileEdit, error) {
	requests := map[string][]jomini.EditRequest{}
	for position, occurrence := range defining {
		walked := l.findWalked(occurrence.Site.Path)
		statement, ok := walked.findStatement(occurrence)

		// A definition keyed by its file is the whole of it, which is statement 0.
		database := l.Schema.Databases[occurrence.Database]
		if database != nil && database.KeyedBy == schema.KeyedByFile && walked.document.Tree != nil {
			statement, ok = 0, true
		}
		if !ok {
			return FileEdit{}, fmt.Errorf(
				"%s is not in %s as it is now", occurrence.Key, filepath.Base(occurrence.Site.Path),
			)
		}

		made, err := request(walked.document.Tree, statement, position)
		if err != nil {
			return FileEdit{}, err
		}
		if made.Act == 0 {
			continue
		}

		filePath, isSameBlock := occurrence.Site.Path, func(other jomini.EditRequest) bool {
			return made.Act == jomini.AddLast && other.Act == made.Act && other.Statement == made.Statement
		}
		if added := slices.IndexFunc(requests[filePath], isSameBlock); added >= 0 {
			requests[filePath][added].Lines = append(requests[filePath][added].Lines, made.Lines...)
		} else {
			requests[filePath] = append(requests[filePath], made)
		}
	}

	edit := FileEdit{Label: label}
	for _, filePath := range slices.Sorted(maps.Keys(requests)) {
		edits, err := l.findWalked(filePath).document.Tree.Edit(requests[filePath]...)
		if err != nil {
			return FileEdit{}, err
		}

		edit.Parts = append(edit.Parts, EditPart{Work: WorkEdit, Path: filePath, Edits: edits})
	}

	return edit, nil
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
