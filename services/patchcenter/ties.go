package patchcenter

import (
	"slices"
	"strings"

	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/lang"
)

// Tie connects a patch article to a workspace mod whose files or keys the article touches.
type Tie struct {
	ModID    string `json:"modId"`
	Version  string `json:"version"`
	ID       string `json:"id"`
	Title    string `json:"title"`
	Breaking bool   `json:"breaking"`
	New      bool   `json:"new"`
	Count    int    `json:"count"`
}

var symbolDatabases = []string{lang.EffectsDatabase, lang.TriggersDatabase}

// ListTies returns the patch articles touching each mod of the open workspace across the mod's
// applicable patch range.
func (s *Service) ListTies() ([]Tie, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, err
	}

	modIndex := ws.Index
	relsByMod := make(map[string][]string)
	for _, position := range modIndex.ListOwnFiles() {
		file := modIndex.Files[position]
		relsByMod[file.Origin] = append(
			relsByMod[file.Origin], strings.ToLower(file.StageRelativePath()),
		)
	}

	keyCounts := make(map[string]map[string]int)
	ties := []Tie{}
	for _, mod := range ws.Order {
		for _, gamePatch := range ws.ListModPatches(mod.ID) {
			for _, article := range gamePatch.Articles {
				count := countMatchingFiles(relsByMod[mod.ID], article.Folders)
				for _, key := range article.Keys {
					count += countKeyOccurrences(ws.Schema, modIndex, keyCounts, key)[mod.ID]
				}

				if count > 0 {
					ties = append(ties, Tie{
						ModID:    mod.ID,
						Version:  gamePatch.Version,
						ID:       article.ID,
						Title:    article.Title,
						Breaking: article.Breaking,
						New:      article.New,
						Count:    count,
					})
				}
			}
		}
	}

	return ties, nil
}

func countKeyOccurrences(
	schema *lang.Schema,
	modIndex *index.Index,
	cached map[string]map[string]int,
	key string,
) map[string]int {
	if counts, ok := cached[key]; ok {
		return counts
	}

	counts := make(map[string]int)
	for _, database := range slices.Concat(modIndex.ListDatabases(key), symbolDatabases) {
		defs := modIndex.ResolveLocal(
			schema, lang.Reference{Database: database, Name: key}, -1,
		)
		refs := modIndex.ListReferencesTo(schema, database, key)
		for _, site := range slices.Concat(defs, refs) {
			counts[modIndex.Files[site.File].Origin]++
		}
	}

	cached[key] = counts

	return counts
}

func countMatchingFiles(rels, folders []string) int {
	count := 0
	for _, rel := range rels {
		matches := slices.ContainsFunc(folders, func(folder string) bool {
			return strings.HasPrefix(rel, folder+"/")
		})
		if matches {
			count++
		}
	}

	return count
}
