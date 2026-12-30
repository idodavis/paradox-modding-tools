package index

import (
	"slices"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/lang"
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
// LanguageCache overlay.
func (i *Index) ScanLanguage(schema *lang.Schema, language string) LanguageCache {
	cache := LanguageCache{Language: language, Stamp: i.Stamp}
	for pos, file := range i.Files {
		if file.Format == files.FormatLocalization && findLanguage(file) == language {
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

// ApplyLanguage overlays a cached LanguageCache onto i when its Stamp matches i.Stamp.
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
// the game's localization replace folders.
func (i *Index) FindLocalizationInLanguage(
	schema *lang.Schema, key, language string,
) (Winner, bool) {
	var locRule lang.LocalizationRule
	if schema != nil {
		locRule = schema.Localization
	}

	unreplaced := len(locRule.Above)
	var winner Winner
	best, tied := unreplaced+1, 0

	for _, site := range i.ListLocalizations(key) {
		if i.Language(site) != language || !i.IsLoaded(site.File) {
			continue
		}

		rank, replaces := locRule.FindReplaceRank(i.Files[site.File].StageRelativePath(), language)
		if !replaces {
			rank = unreplaced
		}

		switch {
		case rank < best:
			winner.Site, best, tied = site, rank, 1
		case rank == best:
			tied++
		}
	}

	switch {
	case tied == 0:
		return Winner{}, false
	case tied > 1:
		winner.Reason = lang.ReasonUnsettled
	case best < unreplaced:
		winner.Reason = lang.ReasonReplaceFolder
	}

	return winner, true
}
