package index

import (
	"cmp"
	"slices"
	"strings"

	"paradox-modding-tools/internal/lang"
)

// Winner identifies the winning copy of a key among competing copies, any merged copies, and why.
type Winner struct {
	Site   Site                 `json:"site"`
	Reason lang.WinnerReasonKey `json:"reason"`
	Cause  lang.WinnerCause     `json:"cause,omitempty"`
	Prefix string               `json:"prefix,omitempty"`
	Merged []Site               `json:"merged,omitempty"`
	Beaten []Site               `json:"beaten,omitempty"`
}

// CopyStatus reports whether one copy of a key is kept by the game and why.
type CopyStatus struct {
	Kept   bool
	Reason lang.WinnerReasonKey
}

type cachedWinner struct {
	winner Winner
	kept   bool
}

type winnerCacheKey struct {
	database uint16
	key      uint32
	setups   string
}

// FindWinner returns the winning definition among sites according to rule, along with beaten
// copies.
func (i *Index) FindWinner(sites []Site, rule lang.WinnerRule) (Winner, bool) {
	every := i.listLoadOrder(sites, rule)
	winner, ok := i.findMountedWinner(every, rule)
	winner.Beaten = slices.DeleteFunc(every, func(site Site) bool {
		return ok && i.isActing(winner, site)
	})

	return winner, ok
}

func (i *Index) findMountedWinner(every []Site, rule lang.WinnerRule) (Winner, bool) {
	ordered := slices.DeleteFunc(slices.Clone(every), func(site Site) bool {
		return i.IsUnmounted(site.File)
	})
	loaded := slices.DeleteFunc(slices.Clone(ordered), func(site Site) bool {
		return !i.IsLoaded(site.File)
	})

	winner, ok := i.resolveWinner(loaded, rule)
	if !ok || winner.Reason == lang.ReasonUnsettled || rule.KeepsEvery() {
		return winner, ok
	}

	if len(loaded) < len(ordered) {
		winner.Reason = i.resolveHiddenReason(winner, ordered, rule)
	}

	if i.isReplaceOpen(loaded, winner, rule) {
		winner.Reason, winner.Cause = lang.ReasonUnsettled, lang.CauseReplace
	}

	return winner, true
}

func (i *Index) listLoadOrder(sites []Site, rule lang.WinnerRule) []Site {
	return slices.SortedStableFunc(slices.Values(sites), func(first, second Site) int {
		if len(rule.Above) > 0 {
			r1 := findAboveRank(rule.Above, i.Files[first.File].StageRelativePath())
			r2 := findAboveRank(rule.Above, i.Files[second.File].StageRelativePath())
			if r1 != r2 {
				return cmp.Compare(r1, r2)
			}
		}

		if rule.ByLoadOrder() {
			return cmp.Or(i.CompareRoots(first.File, second.File), compareSites(first, second))
		}

		return cmp.Or(i.ComparePaths(first.File, second.File), compareSites(first, second))
	})
}

func findAboveRank(above []string, stageRel string) int {
	clean := strings.ToLower(strings.Trim(strings.ReplaceAll(stageRel, "\\", "/"), "/"))
	for idx, folder := range above {
		f := strings.ToLower(strings.Trim(strings.ReplaceAll(folder, "\\", "/"), "/"))
		if f != "" && (clean == f || strings.HasPrefix(clean, f+"/")) {
			return idx
		}
	}

	return len(above)
}

func (i *Index) resolveWinner(ordered []Site, rule lang.WinnerRule) (Winner, bool) {
	modes, priorities := make([]string, len(ordered)), make([]int, len(ordered))
	for pos, site := range ordered {
		occ := i.Occurrence(site)
		modes[pos], priorities[pos] = i.Modes.Texts[occ.Mode], int(occ.Priority)
	}

	placed, ok := rule.FindWinner(modes, priorities)
	if !ok {
		return Winner{}, false
	}

	winner := Winner{
		Site:   ordered[placed.Copy],
		Reason: placed.Reason,
		Cause:  placed.Cause,
		Prefix: placed.Prefix,
	}
	for _, pos := range placed.Merged {
		winner.Merged = append(winner.Merged, ordered[pos])
	}

	return winner, true
}

func (i *Index) resolveHiddenReason(
	winner Winner, ordered []Site, rule lang.WinnerRule,
) lang.WinnerReasonKey {
	copies := slices.DeleteFunc(slices.Clone(ordered), func(site Site) bool {
		_, ok := i.FindReplacingMod(site.File)

		return !ok && !i.IsLoaded(site.File)
	})

	if other, ok := i.resolveWinner(copies, rule); ok && other.Site != winner.Site {
		return lang.ReasonReplace
	}

	if other, ok := i.resolveWinner(ordered, rule); ok && other.Site != winner.Site {
		return lang.ReasonPath
	}

	return winner.Reason
}

func (i *Index) isReplaceOpen(loaded []Site, winner Winner, rule lang.WinnerRule) bool {
	rest := slices.DeleteFunc(slices.Clone(loaded), func(site Site) bool {
		return i.IsReplacedLater(site.File)
	})
	if len(rest) == len(loaded) {
		return false
	}

	other, ok := i.resolveWinner(rest, rule)

	return !ok || other.Site != winner.Site
}

// FindKept returns the winning non-local definition of reference.
func (i *Index) FindKept(schema *lang.Schema, reference lang.Reference) (Winner, bool) {
	return i.FindKeptLocal(schema, reference, -1)
}

// FindKeptLocal returns the winning definition of reference as seen from file (including file's
// local definitions when file >= 0), caching multi-copy non-local winners.
func (i *Index) FindKeptLocal(
	schema *lang.Schema, reference lang.Reference, file int32,
) (Winner, bool) {
	reference = i.resolveAlias(schema, reference, file)
	db, ok := schema.Databases[reference.Database]
	if !ok {
		return Winner{}, false
	}

	sites := i.listDefining(schema, db.Name, reference.Name, file)
	hasLocal := slices.ContainsFunc(sites, func(site Site) bool { return i.Occurrence(site).Local })
	if len(sites) < 2 || hasLocal {
		return i.FindWinner(sites, db.WinnerRule)
	}

	first := i.Occurrence(sites[0])
	cacheKey := winnerCacheKey{database: first.Database, key: first.Name}
	if schema.IsSetupDatabase(db.Name) {
		cacheKey.setups = strings.Join(i.fileSetups[file], " ")
	}

	if stored, found := i.winners.Load(cacheKey); found {
		cached := stored.(cachedWinner)

		return cached.winner, cached.kept
	}

	winner, ok := i.FindWinner(sites, db.WinnerRule)
	i.winners.Store(cacheKey, cachedWinner{winner: winner, kept: ok})

	return winner, ok
}

// ListKept returns one winning non-local definition per defined key in database in load order.
func (i *Index) ListKept(schema *lang.Schema, database string) []Winner {
	var winners []Winner
	listed := make(map[string]bool)
	for _, site := range i.ListDefinitions(database) {
		ref := i.ToReference(site)
		if listed[ref.Name] {
			continue
		}

		listed[ref.Name] = true
		if winner, ok := i.FindKept(schema, ref); ok {
			winners = append(winners, winner)
		}
	}

	return winners
}

// ResolveSite returns the CopyStatus of site relative to winner.
func (i *Index) ResolveSite(winner Winner, site Site) CopyStatus {
	unsettled := winner.Reason == lang.ReasonUnsettled
	switch {
	case !unsettled && site == winner.Site:
		return CopyStatus{Kept: true, Reason: winner.Reason}

	case !unsettled && slices.Contains(winner.Merged, site) && i.Occurrence(site).Mode != 0:
		return CopyStatus{Kept: true, Reason: lang.ReasonInjected}

	case !unsettled && slices.Contains(winner.Merged, site):
		return CopyStatus{Kept: true, Reason: lang.ReasonCombined}

	case unsettled && i.IsLoaded(site.File):
		return CopyStatus{Reason: lang.ReasonUnsettled}

	default:
		return CopyStatus{}
	}
}
