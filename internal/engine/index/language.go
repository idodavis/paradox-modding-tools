package index

import (
	"slices"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/facts"
)

// LanguageCache holds scanned install localization occurrences and texts for one non-English
// language, keyed to the install index's Stamp.
type LanguageCache struct {
	Language    string
	Stamp       int64
	Added       [4][]string
	Positions   []int32
	Occurrences [][]Occurrence
	Texts       [][]string
}

// ScanLanguage scans the install's localization files for language into i and returns a cacheable
// LanguageCache overlay. Call it before ScanMods, whose index shares the names of i.
func (i *Index) ScanLanguage(schema *lang.Schema, language string) LanguageCache {
	cache := LanguageCache{Language: language, Stamp: i.Stamp}
	for pos, file := range i.Files {
		if file.Format == game.FormatLocalization && findLanguage(file) == language {
			cache.Positions = append(cache.Positions, int32(pos))
		}
	}

	tables := i.listTables()
	var counts [4]int
	for pos, table := range tables {
		counts[pos] = len(table.Texts)
	}

	i.scanFiles(schema, cache.Positions, func(int) {})
	i.buildPostings()

	for pos, table := range tables {
		cache.Added[pos] = slices.Clone(table.Texts[counts[pos]:])
	}

	for _, pos := range cache.Positions {
		cache.Occurrences = append(cache.Occurrences, i.Occurrences[pos])
		cache.Texts = append(cache.Texts, i.Texts[pos])
	}

	return cache
}

// ApplyLanguage overlays a cached LanguageCache onto i when its Stamp matches i.Stamp. Call it
// before ScanMods, as ScanLanguage.
func (i *Index) ApplyLanguage(cache LanguageCache) bool {
	if cache.Stamp != i.Stamp {
		return false
	}

	for pos, table := range i.listTables() {
		for _, text := range cache.Added[pos] {
			table.Intern(text)
		}
	}

	for order, pos := range cache.Positions {
		i.Occurrences[pos] = cache.Occurrences[order]
		i.Texts[pos] = cache.Texts[order]
	}

	i.buildPostings()

	return true
}

// FindLocalization returns the winning localization entry for key in the first language of
// languages that defines it.
func (i *Index) FindLocalization(
	schema *lang.Schema, key string, languages []string,
) (Winner, bool) {
	for _, language := range languages {
		if winner, ok := i.FindLocalizationInLanguage(schema, key, language); ok {
			return winner, true
		}
	}

	return Winner{}, false
}

// FindLocalizationInLanguage returns the winning localization entry for key in language, honoring
// the game's localization replace folders and (when backed by a dump source) its keep policy.
func (i *Index) FindLocalizationInLanguage(
	schema *lang.Schema, key, language string,
) (Winner, bool) {
	var locRule facts.Localization
	if schema != nil {
		locRule = schema.Localization
	}

	unreplaced := len(locRule.ReplaceFolders)
	best := unreplaced + 1
	var bestSites []Site

	for _, site := range i.ListLocalizations(key) {
		if i.Language(site) != language || !i.IsLoaded(site.File) {
			continue
		}

		rank, replaces := lang.FindLocalizationReplaceRank(
			locRule, i.Files[site.File].StageRelativePath(), language,
		)
		if !replaces {
			rank = unreplaced
		}

		switch {
		case rank < best:
			bestSites, best = []Site{site}, rank
		case rank == best:
			bestSites = append(bestSites, site)
		}
	}

	if len(bestSites) == 0 {
		return Winner{}, false
	}

	winner := Winner{Site: bestSites[0]}
	switch {
	case len(bestSites) > 1 && locRule.Source.Certainty == facts.CertaintyCertain && locRule.Keep != "":
		rule := lang.WinnerRule{Keep: lang.Policy(locRule.Keep)}
		bestSites = i.listLoadOrder(bestSites, rule)
		res, ok := rule.FindWinner(make([]string, len(bestSites)), make([]int, len(bestSites)))
		if ok {
			winner.Site, winner.Reason = bestSites[res.Copy], res.Reason
		} else {
			winner.Reason = lang.ReasonUnsettled
		}

	case len(bestSites) > 1:
		winner.Reason = lang.ReasonUnsettled

	case best < unreplaced:
		winner.Reason = lang.ReasonReplaceFolder
	}

	return winner, true
}
