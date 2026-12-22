package loadorder

import (
	"cmp"
	"fmt"
	"path"
	"slices"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/schema"
)

// What a copy is in a load order. The schema's CopyStates holds the words of each.
const (
	CopyStateWinner  = "winner"
	CopyStateMerged  = "merged"
	CopyStateIgnored = "ignored"
	CopyStateUnknown = "unknown"

	// CopyStateNotTaken is a copy the game reads and uses another in place of, and
	// CopyStateNotLoaded one in a file it does not read.
	CopyStateNotTaken  = "not-taken"
	CopyStateNotLoaded = "not-loaded"

	// CopyStateSame is a mod's copy that is the same as one of the game's, and CopyStateSameWinner
	// one of those that wins over another mod's changed copy.
	CopyStateSame       = "same"
	CopyStateSameWinner = "same-winner"
)

// What a key is over all its copies. The schema's KeyStates holds the words of each.
const (
	KeyStatePlain    = "plain"
	KeyStateOverride = "override"
	KeyStateConflict = "conflict"
	KeyStateMerged   = "merged"
)

// The winner rules of a database, as its row writes them. The copy read first wins by any that is
// not here, and where the copies are merged the others are joined to that one.
const (
	winnerRuleLast            = "last"
	winnerRuleLastInLoadOrder = "last_in_load_order"
	winnerRuleMerged          = "merged"
)

// What an entry mode does, as its row writes it under Found and Missing.
const (
	entryModeAdded    = "added"
	entryModeReplaced = "replaced"
	entryModeCreated  = "created"
	entryModeError    = "error"
)

// resolveCopies returns the copies of one key with what each is: those the game uses, the winner
// before the ones joined to it, then those it uses another in place of, then those that do nothing,
// and those it does not read last.
//
// The plain copies come first. Of those the one with the highest priority wins, then one in a
// replace folder, then the one the database's winner rule names. Then the entry modes act on what
// the game uses by then, in the order of the schema's. Of several copies with one entry mode, the
// one read last acts.
func (l *LoadOrder) resolveCopies(database *schema.Database, copies []Copy) []Copy {
	slices.SortStableFunc(copies, func(current, other Copy) int { return l.compareCopies(database, current, other) })
	if database.SetsUp != "" {
		for position, current := range copies {
			copies[position].isTaken = l.Mounts.IsLoaded(current.file)
		}

		return copies
	}

	var taken, notTaken, ignored, notLoaded []Copy
	byEntryMode := map[string][]Copy{}
	for _, current := range copies {
		switch {
		case !l.Mounts.IsLoaded(current.file):
			current.CopyState = CopyStateNotLoaded
			notLoaded = append(notLoaded, current)
		case current.EntryMode != "" && database.TakesEntryModes == schema.EntryModesNone:
			ignored = append(ignored, current)
		case current.EntryMode != "":
			byEntryMode[current.EntryMode] = append(byEntryMode[current.EntryMode], current)
		default:
			taken = append(taken, current)
		}
	}

	hasTie := database.PriorityField != "" && len(taken) > 1 && taken[0].Priority == taken[1].Priority
	if database.WinnerRule != winnerRuleMerged && len(taken) > 1 {
		taken, notTaken = taken[:1:1], toNotTaken(taken[1:], taken[0])
	}

	taken, notTaken, notApplied := l.applyEntryModes(database, byEntryMode, taken, notTaken)
	ignored = append(ignored, notApplied...)
	for position := range ignored {
		ignored[position].CopyState = CopyStateIgnored
	}

	for position := range taken {
		taken[position].CopyState, taken[position].isTaken = CopyStateMerged, true
	}
	if len(taken) > 0 {
		taken[0].CopyState = CopyStateWinner
	}

	resolved := slices.Concat(taken, notTaken, ignored, notLoaded)
	if hasTie && taken[0].EntryMode == "" {
		setUnknown(resolved)
	}
	setSame(resolved)

	return resolved
}

// applyEntryModes returns the copies the game uses and those it uses another in place of, once the
// entry modes written for the key have acted on the given ones, and the copies whose entry mode
// found nothing to change.
func (l *LoadOrder) applyEntryModes(
	database *schema.Database, byEntryMode map[string][]Copy, taken, notTaken []Copy,
) (takenAfter, notTakenAfter, ignored []Copy) {
	for _, entryMode := range l.Schema.EntryModes {
		written := byEntryMode[entryMode.Key]
		if len(written) == 0 {
			continue
		}

		slices.SortFunc(written, l.compareRead)
		before, last := written[:len(written)-1], written[len(written)-1]
		notTaken = append(toNotTaken(before, last), notTaken...)
		switch resolveEntryMode(database, entryMode, len(taken) > 0) {
		case entryModeAdded:
			taken = append(taken, last)
		case entryModeReplaced, entryModeCreated:
			taken, notTaken = []Copy{last}, toNotTaken(slices.Concat(taken, notTaken), last)
		default:
			ignored = append(ignored, last)
		}
	}

	return taken, notTaken, ignored
}

// compareCopies orders two plain copies of a database's key, the one the game would rather use
// first.
func (l *LoadOrder) compareCopies(database *schema.Database, current, other Copy) int {
	roots := l.Mounts.CompareRoots(current.file, other.file)

	return orderCopies(database.WinnerRule, current, other, l.compareRead(current, other), roots)
}

// orderCopies orders two plain copies of a key by a winner rule, the one the game would rather use
// first, given how the game reads them, read, and how their roots stand in the load order, roots.
func orderCopies(winnerRule string, current, other Copy, read, roots int) int {
	ruled := read
	switch winnerRule {
	case winnerRuleLast:
		ruled = -read
	case winnerRuleLastInLoadOrder:
		ruled = cmp.Or(-roots, -read)
	}

	replacing := 0
	switch {
	case current.isReplacing && !other.isReplacing:
		replacing = -1
	case other.isReplacing && !current.isReplacing:
		replacing = 1
	}

	return cmp.Or(cmp.Compare(other.Priority, current.Priority), replacing, ruled)
}

// compareRead orders two copies as the game reads them.
func (l *LoadOrder) compareRead(current, other Copy) int {
	return cmp.Or(cmp.Compare(l.ranks[current.file], l.ranks[other.file]), cmp.Compare(current.Position, other.Position))
}

// resolveEntryMode returns what an entry mode does in a database, where the key it is written for
// is defined by then or is not.
func resolveEntryMode(database *schema.Database, entryMode schema.EntryMode, isDefined bool) string {
	switch {
	case !isDefined:
		return entryMode.Missing
	case database.TakesEntryModes == schema.EntryModesReplace:
		return entryModeReplaced
	}

	return entryMode.Found
}

// toNotTaken returns copies as ones the game uses another in place of, which is the winner.
func toNotTaken(copies []Copy, winner Copy) []Copy {
	notTaken := slices.Clone(copies)
	for position := range notTaken {
		notTaken[position].CopyState = CopyStateNotTaken
		notTaken[position].winnerOrigin, notTaken[position].winnerHash = winner.Origin, winner.Hash
	}

	return notTaken
}

// setUnknown sets each plain copy that has the first one's priority as not known to win or to lose.
func setUnknown(copies []Copy) {
	priority := copies[0].Priority
	for position, current := range copies {
		isRead := current.CopyState == CopyStateWinner || current.CopyState == CopyStateNotTaken
		if isRead && current.EntryMode == "" && current.Priority == priority {
			copies[position].CopyState = CopyStateUnknown
		}
	}
}

// setSame sets each copy of a mod that the game reads and that is the same as one of the game's as
// the same, and as a winner too where it wins over another mod's changed copy.
func setSame(copies []Copy) {
	isChanged := func(current Copy) bool {
		isSame := func(other Copy) bool { return other.Origin == files.OriginVanilla && other.Hash == current.Hash }

		return current.Origin != files.OriginVanilla && (current.EntryMode != "" || !slices.ContainsFunc(copies, isSame))
	}

	judged := []string{CopyStateWinner, CopyStateMerged, CopyStateNotTaken}
	for position, current := range copies {
		if current.Origin == files.OriginVanilla || isChanged(current) || !slices.Contains(judged, current.CopyState) {
			continue
		}

		copies[position].CopyState = CopyStateSame
		isChangedOther := func(other Copy) bool { return other.isConflicting() && isChanged(other) }
		if current.CopyState == CopyStateWinner && slices.ContainsFunc(copies, isChangedOther) {
			copies[position].CopyState = CopyStateSameWinner
		}
	}
}

// isConflicting reports whether a copy is a mod's that the game uses another mod's in place of,
// which is not the same. Once setSame has run, a copy that is the same as the game's is none.
func (c Copy) isConflicting() bool {
	return c.CopyState == CopyStateNotTaken && c.Origin != files.OriginVanilla && c.winnerOrigin != c.Origin &&
		c.winnerOrigin != files.OriginVanilla && c.winnerHash != c.Hash
}

// resolveKeyState returns what a key is over its resolved copies. Several mods' copies of which no
// source says the winner are a conflict too.
func resolveKeyState(copies []Copy) string {
	var unknownOrigins []string
	isMerged, hasGame, hasMod := false, false, false
	for _, current := range copies {
		isGame := current.Origin == files.OriginVanilla
		hasGame = hasGame || isGame
		hasMod = hasMod || !isGame && current.CopyState != CopyStateNotLoaded
		isMerged = isMerged || current.CopyState == CopyStateMerged
		if current.isConflicting() {
			return KeyStateConflict
		}

		if current.CopyState == CopyStateUnknown && !isGame && !slices.Contains(unknownOrigins, current.Origin) {
			unknownOrigins = append(unknownOrigins, current.Origin)
		}
	}

	switch {
	case len(unknownOrigins) > 1:
		return KeyStateConflict
	case isMerged:
		return KeyStateMerged
	case hasGame && hasMod:
		return KeyStateOverride
	}

	return KeyStatePlain
}

// describeWinner returns why the game uses the first of a key's resolved copies, and nothing for
// one copy alone and where no source says which it uses.
func (l *LoadOrder) describeWinner(database *schema.Database, copies []Copy) []document.SentencePart {
	if len(copies) < 2 || !l.Mounts.IsLoaded(copies[0].file) || copies[0].CopyState == CopyStateUnknown {
		return nil
	}

	// other is the copy the sentence says the winner stands before.
	winner, other, reason := copies[0], copies[1], database.WinnerRule
	isAdded := func(current Copy) bool { return current.EntryMode != "" && current.CopyState == CopyStateMerged }
	switch added := slices.IndexFunc(copies, isAdded); {
	case other.CopyState == CopyStateNotLoaded || other.CopyState == CopyStateIgnored:
		reason = "only-read"
	case winner.EntryMode != "":
		reason = "entry-mode"
	case added >= 0:
		reason, winner, other = "entry-mode", copies[added], winner
	case winner.Priority != other.Priority:
		reason = "priority"
	case winner.isReplacing != other.isReplacing:
		reason = "replace-folder"
	}

	folder := cmp.Or(database.Folder, path.Dir(database.File))
	winnerPath, otherPath := l.describeFiles(winner, other)

	return document.FillSentence(l.Schema.WinnerReasons[reason].Sentence, folder, winnerPath, otherPath)
}

// describeFiles returns the relative path of each of two copies' files, told apart by the line
// where both are in one file, and by the mod where two files have one path.
func (l *LoadOrder) describeFiles(current, other Copy) (currentPath, otherPath string) {
	currentPath = l.Mounts.Files[current.file].RelativePath
	otherPath = l.Mounts.Files[other.file].RelativePath
	switch {
	case current.file == other.file:
		currentPath = fmt.Sprintf("%s:%d", currentPath, current.Site.Range.StartLine)
		otherPath = fmt.Sprintf("%s:%d", otherPath, other.Site.Range.StartLine)
	case currentPath == otherPath:
		currentPath += " of " + l.DescribeOrigin(current.Origin)
		otherPath += " of " + l.DescribeOrigin(other.Origin)
	}

	return currentPath, otherPath
}
