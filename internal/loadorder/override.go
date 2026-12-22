package loadorder

import (
	"cmp"
	"errors"
	"fmt"
	"path"
	"slices"
	"strconv"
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
// joins those of every copy; and else as it is written. It goes at the end of the mod's file of
// overrides, which is made where there is none, with the namespace an event needs.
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
		return Fix{}, fmt.Errorf(
			"%s defines the %s %s already", l.DescribeOrigin(origin), defining.SingularLabel, copied.Key,
		)
	}

	// A copy that wins by its priority has one above every rival's.
	written := Copy{}
	if defining.PriorityField != "" {
		highest := slices.MaxFunc(rivals, func(first, second Copy) int {
			return cmp.Compare(first.Priority, second.Priority)
		})
		written.Priority = highest.Priority + 1
	}

	lines, winnerRule, err := l.writeOverride(walked.document.Tree, statement, copied, written.Priority)
	if err != nil {
		return Fix{}, err
	}

	target, err := l.findOverrideFile(root, written, rivals, winnerRule)
	if err != nil {
		return Fix{}, err
	}

	var namespaces []string
	if defining.NeedsNamespace {
		namespaces = []string{copied.Subgroup}
	}

	editPart, applied, err := l.addLines(target, lines, namespaces)
	if err != nil {
		return Fix{}, err
	}

	label := fmt.Sprintf("Override %s in %s", copied.Key, l.DescribeOrigin(origin))

	// The file ends with the copy, so the last place its first line is written is the copy's.
	return Fix{
		FileEdit: FileEdit{Label: label, Parts: []EditPart{editPart}},
		Caret:    findLastSite(target.Path, applied, lines[0]),
	}, nil
}

// writeOverride returns the lines of the copy BuildOverride writes of a statement of a tree, with
// no indentation, and the winner rule the copy wins by: the database's, and the last copy read
// where the copy is written under an entry mode. A priority above 0 is written in the copy's
// block, over the one it writes.
func (l *LoadOrder) writeOverride(
	tree *jomini.Tree, statement int32, copied document.Occurrence, priority int32,
) (lines []string, winnerRule string, err error) {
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

	if priority > 0 {
		lines, err = writePriority(lines, defining.PriorityField, priority)
		if err != nil {
			return nil, "", err
		}
	}

	for parent := current.Parent; parent != 0; parent = tree.Statements[parent].Parent {
		lines = slices.Concat([]string{tree.TextAt(tree.Statements[parent].Key) + " = {"}, lines, []string{"}"})
	}

	return lines, winnerRule, nil
}

// writePriority returns the lines of a copy with its priority field given a priority: over the
// value the copy writes, and as its block's last statement where it writes none, which for a copy
// on one line is before the closing brace.
func writePriority(lines []string, priorityField string, priority int32) ([]string, error) {
	// The copy is the first statement of its own text.
	const copied = 1

	text := strings.Join(lines, "\n")
	tree := jomini.Parse(text)

	value := strconv.Itoa(int(priority))
	line := priorityField + " = " + value
	request := jomini.EditRequest{Act: jomini.AddLast, Statement: copied, Lines: []string{line}}
	if written, ok := tree.FindChild(copied, priorityField); ok {
		request = jomini.EditRequest{Act: jomini.ReplaceValue, Statement: written, Value: value}
	}

	edits, err := tree.Edit(request)
	if err != nil {
		return nil, err
	}

	applied, err := edits.Apply(text)
	if err != nil {
		return nil, err
	}

	var written []string
	for line := range strings.Lines(applied) {
		written = append(written, strings.TrimSpace(line))
	}

	return written, nil
}

// findOverrideFile returns the file of overrides of the mod at a root, for a copy written there
// that wins over its rivals: named for the mod, in the folder of the rival the game reads last, or
// first where the first copy wins, since a folder's files are read before its subfolders'. The
// name has the fewest z or 0 before it that put the file on the winning side of every rival, as
// the game orders copies by the winner rule, and none where the copy wins by its priority. It
// returns an error where no such name does.
func (l *LoadOrder) findOverrideFile(root int, written Copy, rivals []Copy, winnerRule string) (files.File, error) {
	// nameLimit is how many of the letter are tried at most.
	const nameLimit = 8

	bound, letter, side := slices.MinFunc(rivals, l.compareRead), "0", "before"
	if winnerRule == winnerRuleLast || winnerRule == winnerRuleLastInLoadOrder {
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
			roots := cmp.Compare(root, l.findRoot(rival.Origin))
			paths := files.CompareLoadOrder(file.PathBelowStage(), l.Mounts.Files[rival.file].PathBelowStage())
			read := cmp.Or(paths, roots)

			return orderCopies(winnerRule, written, rival, read, roots) >= 0
		}
		if !slices.ContainsFunc(rivals, loses) {
			return file, nil
		}
	}

	return files.File{}, fmt.Errorf("no file name in %s makes the copy load %s the other copies", folder, side)
}

// findLastSite returns the last place a line stands in a file's text, as where a caret goes.
func findLastSite(filePath, text, line string) document.Site {
	start := strings.LastIndex(text, line)

	return document.Site{
		Path: filePath, Range: jomini.ToRange(text, jomini.NewLines(text), jomini.Span{Start: start, End: start}),
	}
}
