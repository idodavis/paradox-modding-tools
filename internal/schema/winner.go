package schema

import (
	"cmp"
	"path"
	"slices"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/jomini"
)

// winner.go decides which copy of a key the game keeps, and says it in words.

// A Copy is one key that one statement defines in a database. Several files may each hold a copy
// of the same key.
type Copy struct {
	Database string `json:"database"`
	Key      string `json:"key"`

	// Span is the key alone, without quotes or an entry mode.
	Span jomini.Span `json:"span"`

	// Statement defines the key. It is 0, the file itself, where the file's name is the key.
	Statement int32 `json:"statement"`

	// EntryMode is the entry mode before the key, as INJECT, and "" for none.
	EntryMode string `json:"entryMode"`

	// Priority is the override priority the definition writes, as CK3's id_override_priority, and 0
	// for none.
	Priority int `json:"priority"`

	// Local is whether the key answers only in its own file, as a constant @key does.
	Local bool `json:"local"`

	// Alias is whether the key is a second key for a definition, as a trait's group is.
	Alias bool `json:"alias"`

	// Sets is whether the statement only switches a key on, as a key in parameters = { … } does.
	Sets bool `json:"sets"`
}

// IsOwn reports whether the copy is a definition in its own right: not a second key, a key only
// switched on, or a key script saves.
func (c Copy) IsOwn() bool {
	return !c.Alias && !c.Sets && !slices.Contains(savedDatabases, c.Database)
}

// A WinnerRule is the rule for which copy the game keeps where several files define one key in a
// database.
type WinnerRule struct {
	// Games are the games the rule holds for, every game if none.
	Games []game.ID

	Pick WinnerPick

	// ByLoadOrder is whether the copies are ordered by their mods' places in the load order, and
	// not by their files' names.
	ByLoadOrder bool

	// EntryModes is where a definition writes an entry mode, as REPLACE:. The zero EntryModeDepth
	// is a database that takes none.
	EntryModes EntryModeDepth

	// PriorityKey is the key under which a definition writes its override priority, as CK3's
	// id_override_priority, and "" for none.
	PriorityKey string

	// ReplacedKeys are the keys that the copy with the higher priority replaces, the rest being
	// combined. None replaces the whole definition.
	ReplacedKeys []string

	// Injection is what INJECT: does to a definition already read.
	Injection Injection

	// ConflictBlocks are the blocks that two combined copies cannot both write.
	ConflictBlocks []string
}

// MergesEvery reports whether the game merges every copy of a key into one.
func (r WinnerRule) MergesEvery() bool {
	return r.Pick == PickMerge
}

// TakesEntryModes reports whether the database's definitions take entry modes.
func (r WinnerRule) TakesEntryModes() bool {
	return r.EntryModes != 0
}

// FindWinner returns the copy the game keeps among the copies of one key, given in the order the
// game reads them by their entry modes ("" for none) and their override priorities. Every copy
// must be in a file the game reads. It returns false where there is none, or where every copy's
// entry mode has nothing to act on.
func (r WinnerRule) FindWinner(entryModes []string, priorities []int) (Winner, bool) {
	last := len(entryModes) - 1
	firstMode := slices.IndexFunc(entryModes, func(entryMode string) bool { return entryMode != "" })
	switch {
	case len(entryModes) == 0:
		return Winner{}, false
	case r.TakesEntryModes():
		return r.findEntryModeWinner(entryModes)
	case firstMode >= 0:
		return Winner{Reason: ReasonUnknown, Cause: CauseEntryModePrefix, Prefix: entryModes[firstMode]}, true
	case len(entryModes) == 1:
		return Winner{}, true
	case r.Pick == PickFirst:
		return Winner{Reason: ReasonFirst}, true
	case r.MergesEvery():
		return Winner{Merged: listPositions(len(entryModes)), Reason: ReasonMerge}, true
	case r.Pick == PickHighest:
		return r.findHighest(priorities), true
	case r.ByLoadOrder:
		return Winner{Position: last, Reason: ReasonLoadOrder}, true
	}

	return Winner{Position: last, Reason: ReasonLast}, true
}

// findEntryModeWinner returns the copy the game keeps in a database that takes entry modes. It
// returns false where no copy is left to act on and none creates one.
func (r WinnerRule) findEntryModeWinner(entryModes []string) (Winner, bool) {
	var winner Winner

	for _, position := range listEntryModeOrder(entryModes) {
		entryMode, hasMode := LookupEntryMode(entryModes[position])
		switch {
		case len(entryModes) == 1 && (!hasMode || entryMode.Creates):
			// A lone copy wins for no reason.
			winner.Merged = []int{position}

		case !hasMode && len(winner.Merged) == 0 && r.MergesEvery():
			// The first plain copy stands; later ones merge into it.
			winner.Merged, winner.Reason = []int{position}, ReasonMerge

		case !hasMode && len(winner.Merged) == 0:
			// The first plain copy stands; later ones are not read.
			winner.Merged, winner.Reason = []int{position}, ReasonFirst

		case !hasMode && r.MergesEvery():
			winner.Merged = append(winner.Merged, position)

		case !hasMode:
			// A later plain copy is not read.

		case len(winner.Merged) == 0 && !entryMode.Creates:
			// An entry mode with nothing to act on does nothing.

		case !entryMode.Replaces && r.Injection == InjectionUnknown:
			// No source says what INJECT: does, so adding leaves the winner open.
			winner.Merged = append(winner.Merged, position)
			winner.Reason, winner.Cause = ReasonUnknown, CauseInject
			winner.Prefix = cmp.Or(winner.Prefix, entryModes[position])

		case len(winner.Merged) == 0:
			// An entry mode that creates makes the definition.
			winner.Merged, winner.Reason = []int{position}, ReasonEntryMode

		case entryMode.Replaces && !entryMode.Creates && r.Injection == InjectionUnknown && restsOnInject(entryModes):
			// The game may refuse every copy INJECT: made. This one then has nothing to act on, so
			// it takes the standing copy's place and the winner stays open.
			winner = Winner{Merged: []int{position}, Reason: ReasonUnknown, Cause: CauseInject, Prefix: winner.Prefix}

		case entryMode.Replaces:
			// An entry mode that replaces takes the standing copy's place. It settles a winner
			// INJECT: left open: it creates a copy, or one stood before it whatever INJECT: does.
			winner = Winner{Merged: []int{position}, Reason: ReasonEntryMode}

		case !entryMode.Optional && !entryMode.Creates && r.Injection == InjectionReplaces:
			// Where INJECT: acts as REPLACE:, a plain INJECT: takes the standing copy's place.
			winner.Merged, winner.Reason = []int{position}, ReasonEntryMode

		default:
			// An entry mode that adds joins the standing copy.
			winner.Merged = append(winner.Merged, position)
		}
	}

	if len(winner.Merged) == 0 {
		return Winner{}, false
	}

	// Merged opens with the standing copy, so it wins.
	winner.Position = winner.Merged[0]

	return winner, true
}

// findHighest returns the first copy with the highest override priority. A tie leaves the winner
// open. Where a higher priority replaces only some keys, every copy is merged.
func (r WinnerRule) findHighest(priorities []int) Winner {
	highest := slices.Max(priorities)
	winner := Winner{Position: slices.Index(priorities, highest), Reason: ReasonPriority}
	if slices.Contains(priorities[winner.Position+1:], highest) {
		winner.Reason, winner.Cause = ReasonUnknown, CausePriorityTie
	}

	if len(r.ReplacedKeys) > 0 {
		winner.Merged = listPositions(len(priorities))
	}

	return winner
}

// Describe returns, in plain sentences, which copy the game keeps and what a mod can do about it.
func (r WinnerRule) Describe() string {
	var sentences []string

	switch {
	case r.MergesEvery():
		sentences = append(sentences, "The game keeps every copy and combines them into one.")
		if len(r.ConflictBlocks) > 0 {
			sentences = append(sentences, "Two copies cannot both write a "+JoinList(r.ConflictBlocks, "or")+
				" block; the game does not say which one it keeps.")
		}

	case r.Pick == PickHighest:
		replaced := ""
		if len(r.ReplacedKeys) > 0 {
			replaced = " for " + strings.Join(r.ReplacedKeys, ", ") + ", and combines the rest"
		}

		sentences = append(sentences, "The game keeps the copy with the highest "+r.PriorityKey+replaced+
			". If two tie, it does not say which one it keeps.")

	case r.ByLoadOrder:
		sentences = append(sentences, "The game keeps the copy from the mod that loads last, so moving a mod "+
			"in the load order changes which one it is.")

	case r.Pick == PickFirst:
		sentences = append(sentences, "The game reads the files in a folder in order of file name and keeps "+
			"the first copy it reads.")
		if !r.TakesEntryModes() {
			sentences = append(sentences, "A mod's copy wins when its file name sorts before the others.")
		}

	default:
		sentences = append(sentences, "The game reads the files in a folder in order of file name and keeps "+
			"the last copy it reads.")
		if !r.TakesEntryModes() {
			sentences = append(sentences, "A mod's copy wins when its file name sorts after the others.")
		}
	}

	if r.TakesEntryModes() {
		sentences = append(sentences, r.describeEntryModes())
	}

	return strings.Join(sentences, " ")
}

func (r WinnerRule) describeEntryModes() string {
	place := "in front of the key"
	if r.EntryModes == EntryModeInside {
		place += " inside the block that holds it"
	}

	sentence := "A mod changes a definition by writing REPLACE: " + place + " to take its place"

	switch r.Injection {
	case InjectionReplaces:
		return sentence + "; INJECT: does the same here."
	case InjectionUnknown:
		return sentence + "; the game does not say what INJECT: does here."
	}

	return sentence + ", or INJECT: to add to it."
}

// A WinnerPick is which copy of a key the game keeps.
type WinnerPick string

// The copies the game can keep: the first one it reads, the last one, the one with the highest
// override priority, or every copy merged into one.
const (
	PickFirst   WinnerPick = "first"
	PickLast    WinnerPick = "last"
	PickHighest WinnerPick = "highest"
	PickMerge   WinnerPick = "merge"
)

// An EntryModeDepth is where definitions write their entry modes. The zero EntryModeDepth is
// nowhere: the database takes none.
type EntryModeDepth uint8

// The depths an entry mode is written at.
const (
	// EntryModeTop is before the key at the top of a file, as in REPLACE:x = { … }.
	EntryModeTop EntryModeDepth = iota + 1

	// EntryModeInside is before the key inside the block that holds it, as in
	// accessory_genes = { INJECT_OR_CREATE:x = { … } }.
	EntryModeInside
)

// An Injection is what INJECT: does to a definition already read. The zero Injection adds to it.
type Injection string

// The injections that differ from adding.
const (
	// InjectionReplaces takes the read definition's place, as REPLACE: does.
	InjectionReplaces Injection = "replaces"

	// InjectionUnknown is that no source says what INJECT: does.
	InjectionUnknown Injection = "unknown"
)

// A folderWinnerRule is a rule that holds for every database below some folders, or whose name
// fits a glob.
type folderWinnerRule struct {
	// Databases are the globs a database's name may fit, as history/*. Folders are the folders the
	// rule holds for, each with every folder below it.
	Databases []string
	Folders   []string

	WinnerRule
}

// folderWinnerRules holds how definitions combine in every database below a folder, or named by a
// glob, where its declaration says nothing. The first rule that holds wins.
var folderWinnerRules = []folderWinnerRule{
	// dated history stacks (CK3 _history.info:3-13)
	{Databases: []string{"history/*"}, Games: ck3, Pick: PickMerge},
	// a text save of an EU5 start shows two copies of a location, a colony or an institution
	// merged. The game refuses a second character or dynasty in one start, which this rule leaves
	// unreported.
	{Databases: []string{"setup/*"}, Games: eu5, Pick: PickMerge},
	// the Vic3 wiki's list of folders: the first plain copy stays
	{
		Folders: []string{
			"common/acceptance_statuses", "common/achievements", "common/ai_strategies", "common/alert_groups",
			"common/alert_types", "common/amendments", "common/battle_conditions", "common/building_groups",
			"common/buildings", "common/buy_packages", "common/character_interactions", "common/character_templates",
			"common/character_traits", "common/cohesion_levels", "common/combat_unit_experience_levels",
			"common/combat_unit_groups", "common/combat_unit_types", "common/commander_orders", "common/commander_ranks",
			"common/company_charter_types", "common/company_types", "common/country_creation",
			"common/country_definitions", "common/country_formation", "common/country_ranks", "common/country_types",
			"common/culture_graphics", "common/cultures", "common/decisions", "common/decrees",
			"common/diplomatic_actions", "common/diplomatic_catalyst_categories", "common/diplomatic_catalysts",
			"common/diplomatic_plays", "common/discrimination_trait_groups", "common/discrimination_traits",
			"common/dna_data", "common/dynamic_company_names", "common/dynamic_country_map_colors",
			"common/dynamic_country_names", "common/dynamic_treaty_names", "common/ethnicities",
			"common/flag_definitions", "common/game_concepts", "common/genes", "common/geographic_regions",
			"common/goods", "common/government_types", "common/harvest_condition_types", "common/ideologies",
			"common/institutions", "common/interest_group_traits", "common/interest_groups", "common/journal_entries",
			"common/journal_entry_groups", "common/labels", "common/law_groups", "common/laws",
			"common/legitimacy_levels", "common/liberty_desire_levels", "common/military_formation_flags",
			"common/mobilization_option_groups", "common/mobilization_options", "common/modifier_type_definitions",
			"common/objective_subgoal_categories", "common/objective_subgoals", "common/objectives", "common/parties",
			"common/political_lobbies", "common/political_lobby_appeasement", "common/political_movement_categories",
			"common/political_movement_pop_support", "common/political_movements", "common/pop_needs",
			"common/pop_types", "common/power_bloc_coa_pieces", "common/power_bloc_identities",
			"common/power_bloc_map_textures", "common/power_bloc_names", "common/power_bloc_principle_groups",
			"common/power_bloc_principles", "common/prestige_goods", "common/production_method_groups",
			"common/production_methods", "common/proposal_types", "common/religions", "common/script_values",
			"common/scripted_buttons", "common/scripted_effects", "common/scripted_guis", "common/scripted_lists",
			"common/scripted_modifiers", "common/scripted_progress_bars", "common/scripted_rules",
			"common/scripted_triggers", "common/social_classes", "common/social_hierarchies", "common/state_traits",
			"common/static_modifiers", "common/strategic_regions", "common/subject_types", "common/technology",
			"common/terrain", "common/terrain_manipulators", "common/themes", "common/treaty_articles",
			"common/trigger_localization", "common/tutorial_lesson_chains", "common/tutorial_lessons",
			"common/war_goal_types", "gfx/map/army_dioramas", "gfx/map/city_data/city_building_vfx",
			"gfx/map/city_data/city_types", "gfx/map/fleet_dioramas", "gfx/map/fleet_entities", "gfx/map/front_entities",
			"gfx/portraits/accessories", "gfx/portraits/portrait_modifiers", "gui_animations", "modifier_icons", "music",
			"notifications", "sound/persistent_objects",
		},
		Games: vic3, Pick: PickFirst, EntryModes: EntryModeTop,
	},
	// the EU5 wiki's Mod structure: entry modes work in most of common's subfolders, and on_action
	// and defines have rows of their own
	{Folders: []string{"common"}, Games: eu5, Pick: PickFirst, EntryModes: EntryModeTop},
}

// ResolveWinnerRule returns how the definitions of a database combine: its declaration's first rule
// for the game, else the first folder rule that holds, else the last copy by file name wins. A
// database with no folder, as a nested one, is tried by its name only.
func (d *Dialect) ResolveWinnerRule(declaration Declaration, database string) WinnerRule {
	for _, winnerRule := range declaration.WinnerRules {
		if d.Matches(winnerRule.Games) {
			return winnerRule
		}
	}

	for _, folderRule := range folderWinnerRules {
		isNamed := slices.ContainsFunc(folderRule.Databases, func(glob string) bool {
			ok, _ := path.Match(glob, database)

			return ok
		})
		isBelow := declaration.Folder != "" && slices.ContainsFunc(folderRule.Folders, func(folder string) bool {
			return declaration.Folder == folder || strings.HasPrefix(declaration.Folder, folder+"/")
		})
		if d.Matches(folderRule.Games) && (isNamed || isBelow) {
			return folderRule.WinnerRule
		}
	}

	return WinnerRule{Pick: PickLast}
}

// An EntryMode is a word written before a definition's key and a colon, as REPLACE is in
// REPLACE:x, with what it does to a definition already read.
type EntryMode struct {
	// Prefix is the word as written, as INJECT or TRY_REPLACE.
	Prefix string

	// Replaces is whether the copy takes the place of the definition already read. An entry mode
	// that does not replace adds to it.
	Replaces bool

	// Optional is whether the copy does nothing where no definition is read, as TRY_ says.
	Optional bool

	// Creates is whether the copy makes the definition where none is read, as _OR_CREATE says.
	Creates bool
}

// entryModes are the entry modes a definition's key may start with, in the order they act (the
// Vic3 and EU5 wikis' Mod compatibility, Processing order).
var entryModes = []EntryMode{
	{Prefix: "INJECT_OR_CREATE", Creates: true},
	{Prefix: "REPLACE_OR_CREATE", Replaces: true, Creates: true},
	{Prefix: "TRY_INJECT", Optional: true},
	{Prefix: "TRY_REPLACE", Replaces: true, Optional: true},
	{Prefix: "INJECT"},
	{Prefix: "REPLACE", Replaces: true},
}

// ListEntryModes returns the entry modes, in the order they act.
func ListEntryModes() []EntryMode {
	return slices.Clone(entryModes)
}

// LookupEntryMode returns the entry mode a prefix names, and false for "" or a prefix no game
// writes.
func LookupEntryMode(prefix string) (EntryMode, bool) {
	position := slices.IndexFunc(entryModes, func(entryMode EntryMode) bool { return entryMode.Prefix == prefix })
	if position < 0 {
		return EntryMode{}, false
	}

	return entryModes[position], true
}

// SplitEntryMode splits an entry mode off a key: REPLACE:x gives REPLACE and x. A key with no entry
// mode, and any key in a game whose definitions take none, gives "" and the key.
func (d *Dialect) SplitEntryMode(key string) (string, string) {
	prefix, rest, hasColon := strings.Cut(key, ":")
	if _, ok := LookupEntryMode(prefix); hasColon && ok && d.TakesEntryModes {
		return prefix, rest
	}

	return "", key
}

// listEntryModeOrder returns the copies in the order the game applies them: plain copies first,
// then each entry mode's in the order the entry modes act. A copy with an entry mode no game
// writes is left out.
func listEntryModeOrder(written []string) []int {
	var order []int
	for position, entryMode := range written {
		if entryMode == "" {
			order = append(order, position)
		}
	}

	for _, entryMode := range entryModes {
		for position, prefix := range written {
			if prefix == entryMode.Prefix {
				order = append(order, position)
			}
		}
	}

	return order
}

// restsOnInject reports whether no copy stands whatever INJECT: does. Only a plain copy and a
// REPLACE_OR_CREATE: copy make the definition without it, and both act before TRY_REPLACE: and
// REPLACE:.
func restsOnInject(written []string) bool {
	return !slices.ContainsFunc(written, func(prefix string) bool {
		entryMode, ok := LookupEntryMode(prefix)

		return prefix == "" || ok && entryMode.Replaces && entryMode.Creates
	})
}

// A WinnerReason is why the game keeps one copy of a key, or that no source says which copy it
// keeps.
type WinnerReason string

// The reasons a copy has.
const (
	// ReasonLast and ReasonFirst are the last and the first copy by file name.
	ReasonLast  WinnerReason = "last"
	ReasonFirst WinnerReason = "first"

	// ReasonLoadOrder is the copy of the mod lowest in the load order.
	ReasonLoadOrder WinnerReason = "load-order"

	// ReasonPriority is the copy with the highest override priority.
	ReasonPriority WinnerReason = "priority"

	// ReasonEntryMode is a copy whose entry mode creates or replaces the definition.
	ReasonEntryMode WinnerReason = "entry-mode"

	// ReasonMerge is the first of copies merged into one.
	ReasonMerge WinnerReason = "merge"

	// ReasonReplacePath and ReasonSamePath are a copy that wins because the one that would is in a
	// file the game does not read: a mod's replace_path leaves it out, or a file at the same path
	// hides it.
	ReasonReplacePath WinnerReason = "replace-path"
	ReasonSamePath    WinnerReason = "same-path"

	// ReasonReplaceFolder is a localization key in a replace folder.
	ReasonReplaceFolder WinnerReason = "replace-folder"

	// ReasonInjected and ReasonCombined are copies merged into the winner, by an entry mode or by
	// their database.
	ReasonInjected WinnerReason = "injected"
	ReasonCombined WinnerReason = "combined"

	// ReasonUnknown is that no source says which copy the game keeps. The winner's Cause says why.
	ReasonUnknown WinnerReason = "unknown"
)

// A winnerReasonRow is a reason in words.
type winnerReasonRow struct {
	Label string

	// Why says, for the reason of a winner, why it wins. It is filled with {folder}, {file},
	// {winner}, {beaten} and {beatenFile}.
	Why string
}

// winnerReasons holds each reason in words, as Health shows them. Their facts are the winner
// rules'.
var winnerReasons = map[WinnerReason]winnerReasonRow{
	ReasonCombined: {Label: "Combined"},
	ReasonEntryMode: {Label: "By its entry mode", Why: "The game applies entry modes, such as REPLACE:, after every plain " +
		"copy, and the last one that creates or replaces the definition wins: {winner}'s, in {file}."},
	ReasonFirst: {Label: "First file by name", Why: "The game reads every file in {folder} in order of file name and " +
		"keeps the first copy it reads. {winner}'s file, {file}, comes before {beaten}'s {beatenFile}, so its copy " +
		"wins. Changing the load order doesn't change this."},
	ReasonInjected: {Label: "Injected"},
	ReasonLast: {Label: "Last file by name", Why: "The game reads every file in {folder} in order of file name and " +
		"keeps the copy it reads last. {winner}'s file, {file}, comes after {beaten}'s {beatenFile}, so its copy " +
		"wins. Changing the load order doesn't change this."},
	ReasonLoadOrder: {Label: "Lower in the load order", Why: "The game keeps the copy from the mod lowest in the load " +
		"order. {winner} is lower than {beaten}, so its copy wins. Moving a mod in the load order changes this."},
	ReasonMerge: {Label: "Combined"},
	ReasonPriority: {Label: "Higher override priority", Why: "The game keeps the copy with the highest override " +
		"priority, whatever the file names or the load order. {winner}'s copy has the highest, so it wins."},
	ReasonReplaceFolder: {Label: "In a replace folder"},
	ReasonReplacePath: {Label: "After a replace_path", Why: "The game's own copy would win, but a mod's replace_path " +
		"makes the game skip the game's files in that folder. Of the copies the game reads, it keeps {winner}'s."},
	ReasonSamePath: {Label: "Same path, lower in the load order", Why: "Another copy would win, but it is in a file " +
		"the game never reads: a file at the same path, lower in the load order, hides it. Of the copies the game " +
		"reads, it keeps {winner}'s."},
	ReasonUnknown: {Label: "Not documented"},
}

// Describe returns the reason's label and, for the reason of a winner, the sentence that says why
// it wins, which is "" for the others.
func (r WinnerReason) Describe() (label, why string) {
	reasonRow := winnerReasons[r]

	return reasonRow.Label, reasonRow.Why
}

// A Winner is the copy of a key the game keeps, by its position among the copies in the order the
// game reads them, and why.
type Winner struct {
	// Position is the copy the game keeps, or one in question where the reason is ReasonUnknown.
	Position int

	// Merged are the copies read into the one definition, the winner included, and none where none
	// merge.
	Merged []int

	// Reason is why the game keeps the copy, and "" for a lone copy. Cause is what leaves the
	// winner open where the reason is ReasonUnknown.
	Reason WinnerReason
	Cause  UnknownCause

	// Prefix is the entry mode's prefix that leaves the winner open, as INJECT, and "" for any
	// other cause.
	Prefix string
}

// ResolveWinner orders the copies of one key as the game reads them and finds the copy it keeps.
// locate gives each copy's file, by its position in the mounts, and the copy itself. The copies
// are ordered by their files' paths below their stages, or by their roots' places in the load
// order where the winner rule says so, then by file and by statement. The winner's positions are
// in the order returned. Every copy must be in a file the game reads. It returns false where the
// game keeps none.
func ResolveWinner[T any](
	mounts *files.Mounts, winnerRule WinnerRule, copies []T, locate func(T) (int32, Copy),
) ([]T, Winner, bool) {
	ordered := slices.SortedStableFunc(slices.Values(copies), func(first, second T) int {
		firstFile, firstCopy := locate(first)
		secondFile, secondCopy := locate(second)
		order := mounts.ComparePaths(firstFile, secondFile)
		if winnerRule.ByLoadOrder {
			order = mounts.CompareRoots(firstFile, secondFile)
		}

		return cmp.Or(order, cmp.Compare(firstFile, secondFile), cmp.Compare(firstCopy.Statement, secondCopy.Statement))
	})

	written, priorities := make([]string, len(ordered)), make([]int, len(ordered))
	for position, located := range ordered {
		_, copied := locate(located)
		written[position], priorities[position] = copied.EntryMode, copied.Priority
	}

	winner, ok := winnerRule.FindWinner(written, priorities)

	return ordered, winner, ok
}

func listPositions(count int) []int {
	positions := make([]int, count)
	for position := range positions {
		positions[position] = position
	}

	return positions
}

// A WinnerGuide tells a modder how a game picks the copy of a file or of a definition it keeps,
// and names three definitions the game ships in one database to show beside it.
type WinnerGuide struct {
	// Summary says what the load order decides.
	Summary string `json:"summary"`

	// Files says which of a mod's files the game reads.
	Files string `json:"files"`

	// Winners says which copy of a definition each database keeps.
	Winners string `json:"winners"`

	// ReorderSummary says what moving a mod in the load order changes.
	ReorderSummary string `json:"reorderSummary"`

	// ExampleDatabase is the database of the example, ExampleFolder its folder as a relative path
	// from the game's folder, and ExampleKeys three of its definitions.
	ExampleDatabase string   `json:"exampleDatabase"`
	ExampleFolder   string   `json:"exampleFolder"`
	ExampleKeys     []string `json:"exampleKeys"`

	// ExampleEntryModes is whether a mod changes these definitions by writing an entry mode before
	// the key, as in REPLACE:brave.
	ExampleEntryModes bool `json:"exampleEntryModes"`
}

// winnerGuides holds the guide of each game. Its sentences say in words the winner rules of this
// file and their sources; its examples are definitions each game's install ships.
var winnerGuides = map[game.ID]WinnerGuide{
	game.CK3: {
		Summary: "The load order decides only files that two mods ship at the same path.",
		Files: "A mod's replace_path makes the game skip its own files in that folder; whether it also skips " +
			"the folder's subfolders is not documented.",
		Winners: "Most things keep the copy read last; events keep the highest override priority, and on a tie " +
			"the game logs an error and keeps one copy without saying which; a character takes its name, traits, " +
			"skills, parents and birth from the copy with the highest override priority and combines the rest, and " +
			"the game calls a tie an error without saying what it keeps; on_actions combine their lists.",
		ReorderSummary:  "Only files at the same path.",
		ExampleDatabase: "traits",
		ExampleFolder:   "common/traits",
		ExampleKeys:     []string{"gregarious", "shy", "brave"},
	},
	game.EU5: {
		Summary: "The load order decides only files that two mods ship at the same path, and GUI types and " +
			"templates.",
		Files: "A mod's files count only inside its in_game, main_menu or loading_screen folder. A mod's " +
			"replace_path makes the game skip its own files in that folder, not in its subfolders.",
		Winners: "Under common/ the first plain copy stays and mods change it with INJECT: and REPLACE:, which act " +
			"after every plain copy whatever their file's name, by mode (INJECT_OR_CREATE first, REPLACE last) and " +
			"then by file name; events keep the first; GUI types and templates follow the load order; coats of arms " +
			"and defines keep the last.",
		ReorderSummary:  "Only files at the same path and GUI types and templates.",
		ExampleDatabase: "traits",
		ExampleFolder:   "in_game/common/traits",
		ExampleKeys:     []string{"righteous", "cruel", "tolerant"},
	},
	game.Vic3: {
		Summary: "The load order decides only files that two mods ship at the same path.",
		Files: "A mod's replace_path makes the game skip its own files in that folder. This is documented for CK3 " +
			"and EU5, whose engine Vic3 shares; whether it also skips the folder's subfolders is not documented.",
		Winners: "Most things keep the copy read last; events and GUI types keep the first; where a folder takes " +
			"INJECT: and REPLACE:, the first plain copy stays and a later one is refused, so mods change it with " +
			"those keywords, which act after every plain copy whatever their file's name, by mode (INJECT_OR_CREATE " +
			"first, REPLACE last) and then by file name; character DNA copies all exist.",
		ReorderSummary:  "Only files at the same path.",
		ExampleDatabase: "buildings",
		ExampleFolder:   "common/buildings",
		ExampleKeys:     []string{"building_food_industry", "building_textile_mill", "building_furniture_manufactory"},
	},
}

// LookupWinnerGuide returns a game's guide, with whether its example's database takes entry modes
// worked out from the winner rules. It returns false for a game PMT does not support.
func LookupWinnerGuide(id game.ID) (WinnerGuide, bool) {
	guide, hasGuide := winnerGuides[id]
	dialect, hasDialect := LookupDialect(id)
	supported, isGame := game.LookupGame(id)
	if !hasGuide || !hasDialect || !isGame {
		return WinnerGuide{}, false
	}

	_, folder := files.SplitStage(guide.ExampleFolder, supported.Stages)
	declaration, _ := dialect.FindDeclaration(folder)
	declaration.Folder = folder
	guide.ExampleEntryModes = dialect.ResolveWinnerRule(declaration, guide.ExampleDatabase).TakesEntryModes()

	return guide, true
}
