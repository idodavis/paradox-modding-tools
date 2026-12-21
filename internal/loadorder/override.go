package loadorder

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/schema"
)

// FindOverridable returns the definition around an offset of a file's text that BuildOverride
// copies into a mod: the innermost one of the database the file is a file of, as a law is and the
// policy inside it is not. It returns false in a file of a mod of the user's own, where the load
// order has no such mod, and where the game joins every copy of the database's definitions.
func (l *LoadOrder) FindOverridable(filePath string, offset int) (document.Occurrence, bool) {
	database, ok := l.findOverridableDatabase(filePath)
	if !ok {
		return document.Occurrence{}, false
	}

	var found document.Occurrence
	walked, isFound := l.findWalked(filePath), false
	for _, occurrence := range walked.document.Occurrences {
		if occurrence.Role != document.RoleDefines || occurrence.Database != database.Key {
			continue
		}

		statement, ok := walked.findStatement(occurrence)
		if ok && walked.document.Tree.Statements[statement].Span.Contains(offset) {
			found, isFound = occurrence, true
		}
	}

	return found, isFound
}

// findOverridableDatabase returns the database whose definitions in a file can be copied into a
// mod, and false for a file FindOverridable finds nothing in.
func (l *LoadOrder) findOverridableDatabase(filePath string) (*schema.Database, bool) {
	scanned, ok := l.findScanned(filePath)
	hasOwnMod := slices.ContainsFunc(l.Mods, func(mod Mod) bool { return !mod.IsExternal })
	if !ok || !hasOwnMod || l.isOwnMod(scanned.Origin) {
		return nil, false
	}

	database, ok := l.Schema.FindOwnDatabase(scanned.PathBelowStage())

	return database, ok && database.SetsUp == "" && database.WinnerRule != winnerRuleMerged
}

// BuildOverride returns the edit that copies a definition into a mod of the user's own so that the
// game uses the copy, with the caret at the copy. copied is as FindOverridable returns it.
//
// The copy is the least its database's rows ask for: under the entry mode that replaces where the
// database takes entry modes, inside the blocks it is written in; with a priority above every
// other copy's where the database has a priority field, without the dated blocks where the game
// joins those of every copy; and else as it is written. It goes at the
// end of the mod's file of overrides, which is made where there is none, with the namespace an
// event needs.
//
// It returns an error where the mod defines the key already, and where no file name makes the
// copy win.
func (l *LoadOrder) BuildOverride(copied document.Occurrence, origin string) (Fix, error) {
	root := l.findRoot(origin)
	defining := l.Schema.Databases[copied.Database]
	walked := l.findWalked(copied.Site.Path)
	statement, ok := walked.findStatement(copied)
	rivals := slices.DeleteFunc(l.listCopies(copied.Database, copied.Key), func(current Copy) bool {
		return !l.Mounts.IsLoaded(current.file)
	})
	switch {
	case !l.isOwnMod(origin) || root < 0:
		return Fix{}, fmt.Errorf("the load order has no mod %q to write to", origin)
	case !ok || defining == nil || len(rivals) == 0:
		return Fix{}, errors.New("nothing here can be copied into a mod")
	case slices.ContainsFunc(rivals, func(current Copy) bool { return current.Origin == origin }):
		return Fix{}, fmt.Errorf("%s defines the %s %s already", l.DescribeOrigin(origin), defining.SingularLabel, copied.Key)
	}

	lines, winnerRule := l.writeOverride(walked.document.Tree, statement, copied, rivals)
	target, err := l.findOverrideFile(root, rivals, winnerRule, defining.PriorityField != "")
	if err != nil {
		return Fix{}, err
	}

	namespace := ""
	if defining.NeedsNamespace {
		namespace = l.Schema.NamespaceKey + " = " + copied.DefinitionGroup
	}

	editPart, applied, err := l.addOverride(target, lines, namespace)
	if err != nil {
		return Fix{}, err
	}

	// The file ends with the copy, so the last place its first line is written is the copy's.
	start := strings.LastIndex(applied, lines[0])
	caret := jomini.ToRange(applied, jomini.NewLines(applied), jomini.Span{Start: start, End: start})
	label := fmt.Sprintf("Override %s in %s", copied.Key, l.DescribeOrigin(origin))

	return Fix{
		FileEdit: FileEdit{Label: label, Parts: []EditPart{editPart}},
		Caret:    document.Site{Path: target.Path, Range: caret},
	}, nil
}

// writeOverride returns the lines of the copy BuildOverride writes of a statement of a tree, with
// no indentation, and the winner rule the copy wins by: the database's, and the last copy read
// where the copy is written under an entry mode.
func (l *LoadOrder) writeOverride(
	tree *jomini.Tree, statement int32, copied document.Occurrence, rivals []Copy,
) (lines []string, winnerRule string) {
	defining := l.Schema.Databases[copied.Database]
	current := tree.Statements[statement]
	key := strings.TrimPrefix(tree.TextAt(current.Key), copied.EntryMode+":")
	winnerRule = defining.WinnerRule
	// REPLACE alone replaces a definition and makes none, and the game applies it after the others.
	isReplacing := func(entryMode schema.EntryMode) bool {
		return entryMode.Found == entryModeReplaced && entryMode.Missing == entryModeError
	}
	replacing := slices.IndexFunc(l.Schema.EntryModes, isReplacing)
	if defining.TakesEntryModes != "" && defining.TakesEntryModes != schema.EntryModesNone && replacing >= 0 {
		// Of several copies with one entry mode, the one read last acts.
		key, winnerRule = l.Schema.EntryModes[replacing].Key+":"+key, winnerRuleLast
	}

	// A dated block is left out where the game joins it to the other copies' whatever the priority.
	isJoined := func(offset int) bool {
		for child := range tree.Children(statement) {
			dated := tree.Statements[child]
			if dated.KeyClass == jomini.TokenDate && dated.IsBlock() && dated.Span.Contains(offset) {
				return defining.PriorityJoinsDated
			}
		}

		return false
	}

	offset := current.Key.Start
	for line := range strings.SplitAfterSeq(tree.Text[offset:current.Span.End], "\n") {
		if !isJoined(offset + len(line) - len(strings.TrimLeft(line, " \t"))) {
			lines = append(lines, strings.TrimSpace(line))
		}

		offset += len(line)
	}
	lines[0] = key + strings.TrimPrefix(lines[0], tree.TextAt(current.Key))

	if defining.PriorityField != "" {
		highest := slices.MaxFunc(rivals, func(first, second Copy) int { return cmp.Compare(first.Priority, second.Priority) })
		lines = slices.DeleteFunc(lines, func(line string) bool { return strings.HasPrefix(line, defining.PriorityField) })
		lines = slices.Insert(lines, 1, fmt.Sprintf("%s = %d", defining.PriorityField, highest.Priority+1))
	}

	for parent := current.Parent; parent != 0; parent = tree.Statements[parent].Parent {
		lines = slices.Concat([]string{tree.TextAt(tree.Statements[parent].Key) + " = {"}, lines, []string{"}"})
	}

	return lines, winnerRule
}

// addOverride returns the part of an edit that writes a copy's lines at the end of a mod's file of
// overrides, which it makes where there is none, with the file's text once it is written. A
// namespace line the file does not have yet is written above the copy.
func (l *LoadOrder) addOverride(target files.File, lines []string, namespace string) (EditPart, string, error) {
	text, err := l.ReadText(target.Path)
	isNew := errors.Is(err, fs.ErrNotExist)
	switch {
	case isNew:
		text = files.NewText(target.RelativePath, "")
	case err != nil:
		return EditPart{}, "", err
	}

	if namespace != "" && !strings.Contains(text.Text, namespace) {
		lines = slices.Concat([]string{namespace, ""}, lines)
	}
	if strings.TrimSpace(text.Text) != "" {
		lines = slices.Concat([]string{""}, lines)
	}

	edits, err := jomini.Parse(text.Text).Edit(jomini.EditRequest{Act: jomini.AddLast, Lines: lines})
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

// findOverrideFile returns the file of overrides of the mod at a root, for a copy that wins over
// its rivals: named for the mod, in the folder of the rival the game reads last, or first where
// the first copy wins, since a folder's files are read before its subfolders'. The name has the
// fewest z or 0 before it that put the file on the winning side of every rival, and none where the
// copy wins by its priority. It returns an error where no such name does.
func (l *LoadOrder) findOverrideFile(root int, rivals []Copy, winnerRule string, hasPriority bool) (files.File, error) {
	// nameLimit is how many of the letter are tried at most.
	const nameLimit = 8

	isLast := winnerRule == winnerRuleLast || winnerRule == winnerRuleLastInLoadOrder
	bound, letter, side := slices.MinFunc(rivals, l.compareRead), "0", "before"
	if isLast {
		bound, letter, side = slices.MaxFunc(rivals, l.compareRead), "z", "after"
	}

	modRoot, boundPath := l.Mounts.Roots[root], l.Mounts.Files[bound.file].RelativePath
	folder, name := path.Dir(boundPath), nameFromFolder(modRoot)+"_overrides"+path.Ext(boundPath)
	for count := range nameLimit + 1 {
		if count == 1 {
			name = "_" + name
		}
		if count > 0 {
			name = letter + name
		}

		file, _ := files.ToFile(modRoot, files.Join(modRoot.Folder, path.Join(folder, name)))
		loses := func(rival Copy) bool {
			rivalRoot := l.findRoot(rival.Origin)
			read := cmp.Or(
				files.CompareLoadOrder(file.PathBelowStage(), l.Mounts.Files[rival.file].PathBelowStage()),
				cmp.Compare(root, rivalRoot),
			)
			switch {
			case hasPriority:
				return false
			case winnerRule == winnerRuleLastInLoadOrder:
				return cmp.Or(cmp.Compare(root, rivalRoot), read) <= 0
			case isLast:
				return read <= 0
			}

			return read >= 0
		}
		if !slices.ContainsFunc(rivals, loses) {
			return file, nil
		}
	}

	return files.File{}, fmt.Errorf("no file name in %s makes the copy load %s the other copies", folder, side)
}
