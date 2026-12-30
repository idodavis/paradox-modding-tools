package lang

import (
	"cmp"
	"slices"
	"strings"
	"sync"

	"paradox-modding-tools/internal/facts"
)

// Policy names which copy of a key the game keeps when several files define it.
type Policy string

// Policy constants matching facts YAML overlay rules.
const (
	PolicyLast     Policy = "last"
	PolicyFirst    Policy = "first"
	PolicyLastMod  Policy = "last_mod"
	PolicyPriority Policy = "priority"
	PolicyJoined   Policy = "joined"
	PolicyAll      Policy = "all"
)

// EntryMode describes one entry-mode prefix (such as REPLACE or INJECT) from facts YAML.
type EntryMode struct {
	Word    string       `yaml:"word"`
	Adds    bool         `yaml:"adds"`
	Missing string       `yaml:"missing"`
	Order   int          `yaml:"order"`
	Source  facts.Source `yaml:"-"`
}

// SetSource attaches src to m.
func (m *EntryMode) SetSource(src facts.Source) {
	m.Source.SetSource(src)
}

// Replaces reports whether m replaces an existing definition rather than adding to it.
func (m EntryMode) Replaces() bool {
	return !m.Adds
}

// Creates reports whether m creates a definition when none is loaded yet.
func (m EntryMode) Creates() bool {
	return m.Missing == "create"
}

// Optional reports whether m quietly does nothing when no definition is loaded yet.
func (m EntryMode) Optional() bool {
	return m.Missing == "nothing"
}

// WinnerRule states how one database resolves competing copies of a key.
type WinnerRule struct {
	Keep        Policy
	Above       []string
	PriorityKey string
	Joined      []string
	Once        []string
	Modes       []EntryMode
	ModesKnown  bool
	AnyCase     bool
	Source      facts.Source
}

// ByLoadOrder reports whether copies are ordered by mod load order rather than file name.
func (w WinnerRule) ByLoadOrder() bool {
	return w.Keep == PolicyLastMod
}

// KeepsEvery reports whether the database merges or keeps every copy of a key.
func (w WinnerRule) KeepsEvery() bool {
	return w.Keep == PolicyJoined || w.Keep == PolicyAll
}

// WinnerReasonKey identifies why a copy won or merged, corresponding to pmt.yaml winner_reasons.
type WinnerReasonKey string

// WinnerReasonKey constants.
const (
	ReasonLast            WinnerReasonKey = "last"
	ReasonFirst           WinnerReasonKey = "first"
	ReasonLastInLoadOrder WinnerReasonKey = "last_in_load_order"
	ReasonPriority        WinnerReasonKey = "priority"
	ReasonEntryMode       WinnerReasonKey = "entry-mode"
	ReasonMerged          WinnerReasonKey = "merged"
	ReasonReplace         WinnerReasonKey = "only-read"
	ReasonPath            WinnerReasonKey = "only-read"
	ReasonReplaceFolder   WinnerReasonKey = "replace-folder"
	ReasonInjected        WinnerReasonKey = "injected"
	ReasonCombined        WinnerReasonKey = "combined"
	ReasonUnsettled       WinnerReasonKey = "unsettled"
)

// LookupWinnerReasonLabel returns the short display label for reason from pmt.yaml.
func LookupWinnerReasonLabel(reason WinnerReasonKey) string {
	if row, ok := facts.LookupWinnerReason(string(reason)); ok && row.Label != "" {
		return row.Label
	}

	switch reason {
	case ReasonInjected:
		return "Injected"

	case ReasonCombined:
		return "Merged"

	case ReasonUnsettled:
		return "Not known"
	}

	return ""
}

// WinnerCause names what leaves the choice of a winner unsettled.
type WinnerCause string

// WinnerCause constants.
const (
	CausePriority WinnerCause = "priority"
	CauseKeyword  WinnerCause = "keyword"
	CauseInject   WinnerCause = "inject"
	CauseReplace  WinnerCause = "replace"
)

// Winner identifies the winning copy by position among loaded copies, any merged copies, and why.
type Winner struct {
	Copy   int
	Merged []int
	Reason WinnerReasonKey
	Cause  WinnerCause
	Prefix string
}

// LocalizationRule decodes the localization section of facts YAML.
type LocalizationRule struct {
	Keep            Policy       `yaml:"keep"`
	LogsRepeatedKey bool         `yaml:"logs_repeated_key"`
	Above           []string     `yaml:"above"`
	Source          facts.Source `yaml:"-"`
}

// SetSource attaches src to r.
func (r *LocalizationRule) SetSource(src facts.Source) {
	r.Source.SetSource(src)
}

// FindReplaceRank returns the priority rank (0 highest) if stageRel lies under one of the game's
// localization replace folders for language, or false if it does not.
func (r LocalizationRule) FindReplaceRank(stageRel, language string) (int, bool) {
	clean := strings.ToLower(cleanRelPath(stageRel))
	langLower := strings.ToLower(language)
	for rank, pattern := range r.Above {
		folder := strings.ToLower(strings.ReplaceAll(pattern, "%s", langLower))
		if isUnderFolder(clean, folder) {
			return rank, true
		}
	}

	return 0, false
}

var loadAllEntryModes = sync.OnceValue(func() []EntryMode {
	var all []EntryMode
	seen := make(map[string]bool)
	for _, id := range facts.Games() {
		rows, _ := facts.Rows[EntryMode](id, "modes")
		for _, row := range rows {
			if row.Word != "" && !seen[row.Word] {
				seen[row.Word] = true
				all = append(all, row)
			}
		}
	}

	slices.SortFunc(all, func(a, b EntryMode) int { return cmp.Compare(a.Order, b.Order) })

	return all
})

// AllEntryModes returns the union of entry modes declared across all supported games in execution
// order.
func AllEntryModes() []EntryMode {
	return loadAllEntryModes()
}

// LookupEntryMode looks up prefix in modes, returning false for "" or an unlisted prefix.
func LookupEntryMode(prefix string, modes []EntryMode) (EntryMode, bool) {
	if prefix == "" {
		return EntryMode{}, false
	}

	for _, mode := range modes {
		if mode.Word == prefix {
			return mode, true
		}
	}

	return EntryMode{}, false
}

// SplitEntryMode splits a leading entry-mode prefix off key when modes lists that prefix.
func SplitEntryMode(key string, modes []EntryMode) (mode, name string) {
	if len(modes) == 0 {
		return "", key
	}

	prefix, rest, ok := strings.Cut(key, ":")
	if !ok || rest == "" {
		return "", key
	}

	if _, found := LookupEntryMode(prefix, modes); found {
		return prefix, rest
	}

	return "", key
}

// FindWinner returns the copy the game keeps among copies given in load order by their entry modes
// and override priorities.
func (w WinnerRule) FindWinner(modes []string, priorities []int) (Winner, bool) {
	last := len(modes) - 1
	firstMode := slices.IndexFunc(modes, func(mode string) bool { return mode != "" })
	switch {
	case len(modes) == 0:
		return Winner{}, false

	case len(w.Modes) > 0:
		return w.findModeWinner(modes)

	case firstMode >= 0:
		return Winner{Reason: ReasonUnsettled, Cause: CauseKeyword, Prefix: modes[firstMode]}, true

	case len(modes) == 1:
		return Winner{}, true

	case w.Keep == PolicyFirst:
		return Winner{Reason: ReasonFirst}, true

	case w.KeepsEvery():
		return Winner{Reason: ReasonMerged, Merged: listPositions(len(modes))}, true

	case w.Keep == PolicyPriority:
		return w.findHighest(priorities), true

	case w.Keep == PolicyLastMod:
		return Winner{Copy: last, Reason: ReasonLastInLoadOrder}, true
	}

	return Winner{Copy: last, Reason: ReasonLast}, true
}

func (w WinnerRule) findModeWinner(modes []string) (Winner, bool) {
	var winner Winner
	for _, position := range w.listModeOrder(modes) {
		if modes[position] == "" {
			w.applyPlainStep(&winner, position)
		} else {
			w.applyModeStep(&winner, modes, position)
		}
	}

	switch {
	case len(winner.Merged) == 0:
		return Winner{}, false

	case len(modes) == 1:
		return Winner{Merged: winner.Merged}, true
	}

	winner.Copy = winner.Merged[0]

	return winner, true
}

func (w WinnerRule) applyPlainStep(winner *Winner, position int) {
	switch {
	case w.KeepsEvery():
		winner.Merged, winner.Reason = append(winner.Merged, position), ReasonMerged

	case w.Keep == PolicyLast:
		winner.Merged, winner.Reason = []int{position}, ReasonLast

	case w.Keep == PolicyLastMod:
		winner.Merged, winner.Reason = []int{position}, ReasonLastInLoadOrder

	case len(winner.Merged) == 0:
		winner.Merged, winner.Reason = []int{position}, ReasonFirst
	}
}

func (w WinnerRule) applyModeStep(winner *Winner, modes []string, position int) {
	mode, isListed := LookupEntryMode(modes[position], w.Modes)
	if !isListed {
		mode, _ = LookupEntryMode(modes[position], AllEntryModes())
	}

	switch {
	case len(winner.Merged) == 0 && !mode.Creates():

	case !isListed:
		// No source says what the game does with a mode the database does not list.
		winner.Merged = append(winner.Merged, position)
		winner.Reason, winner.Cause = ReasonUnsettled, CauseInject
		winner.Prefix = cmp.Or(winner.Prefix, modes[position])

	case len(winner.Merged) == 0:
		winner.Merged, winner.Reason = []int{position}, ReasonEntryMode

	case mode.Replaces() && !mode.Creates() && winner.Cause == CauseInject && w.restsOnInject(modes):
		*winner = Winner{
			Reason: ReasonUnsettled,
			Cause:  CauseInject,
			Prefix: winner.Prefix,
			Merged: []int{position},
		}

	case mode.Replaces():
		*winner = Winner{Reason: ReasonEntryMode, Merged: []int{position}}

	default:
		winner.Merged = append(winner.Merged, position)
	}
}

func (w WinnerRule) listModeOrder(modes []string) []int {
	var order []int
	for position, mode := range modes {
		if mode == "" {
			order = append(order, position)
		}
	}

	for _, entry := range AllEntryModes() {
		for position, mode := range modes {
			if mode == entry.Word {
				order = append(order, position)
			}
		}
	}

	return order
}

func (w WinnerRule) restsOnInject(modes []string) bool {
	return !slices.ContainsFunc(modes, func(prefix string) bool {
		mode, ok := LookupEntryMode(prefix, w.Modes)

		return prefix == "" || (ok && mode.Replaces() && mode.Creates())
	})
}

func (w WinnerRule) findHighest(priorities []int) Winner {
	highest := slices.Max(priorities)
	winner := Winner{Copy: slices.Index(priorities, highest), Reason: ReasonPriority}
	if slices.Contains(priorities[winner.Copy+1:], highest) {
		winner.Reason, winner.Cause = ReasonUnsettled, CausePriority
	}

	if len(w.Joined) > 0 {
		winner.Merged = listPositions(len(priorities))
	}

	return winner
}

func listPositions(count int) []int {
	positions := make([]int, count)
	for i := range positions {
		positions[i] = i
	}

	return positions
}

// Describe returns a plain-English summary of which copy the game keeps under w.
func (w WinnerRule) Describe() string {
	var sentences []string
	switch {
	case w.KeepsEvery():
		sentences = append(sentences, "The game keeps every copy and combines them into one.")
		if len(w.Once) > 0 {
			sentences = append(sentences, "Two copies cannot both write a "+
				strings.Join(w.Once, " or ")+" block; the game does not say which one it keeps.")
		}

	case w.Keep == PolicyPriority:
		joined := ""
		if len(w.Joined) > 0 {
			joined = ", combining " + strings.Join(w.Joined, ", ")
		}

		sentences = append(sentences, "The game keeps the copy with the highest "+
			w.PriorityKey+joined+". If two tie, it does not say which one it keeps.")

	case w.Keep == PolicyLastMod:
		sentences = append(sentences, "The game keeps the copy from the mod that loads last, "+
			"so moving a mod in the load order changes which one it is.")

	case w.Keep == PolicyFirst:
		sentences = append(sentences, "The game reads the files in a folder in order of file "+
			"name and keeps the first copy it reads.")
		if len(w.Modes) == 0 {
			sentences = append(sentences, "A mod's copy wins when its file name sorts before the others.")
		}

	default:
		sentences = append(sentences, "The game reads the files in a folder in order of file "+
			"name and keeps the last copy it reads.")
		if len(w.Modes) == 0 {
			sentences = append(sentences, "A mod's copy wins when its file name sorts after the others.")
		}
	}

	if len(w.Modes) > 0 {
		sentences = append(sentences, w.describeModes())
	}

	return strings.Join(sentences, " ")
}

func (w WinnerRule) describeModes() string {
	sentence := "A mod changes an entry by writing REPLACE: in front of the key to take its place"
	inject, isListed := LookupEntryMode("INJECT", w.Modes)
	switch {
	case !isListed:
		return sentence + "; the game does not say what INJECT: does here."

	case inject.Replaces():
		return sentence + "; INJECT: does the same here."
	}

	return sentence + ", or INJECT: to add to it."
}
