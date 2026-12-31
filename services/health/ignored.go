package health

import (
	"fmt"
	"slices"

	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

const checkIgnoredPair = "ignored-pair"

// AddIgnoredPair records that conflicts between first and second are ignored in the open workspace.
func (s *Service) AddIgnoredPair(first, second string) error {
	return s.updatePairs(first, second, func(pairs [][2]string, pair [2]string) ([][2]string, error) {
		if slices.Contains(pairs, pair) {
			return pairs, nil
		}

		return append(pairs, pair), nil
	})
}

// RemoveIgnoredPair stops ignoring conflicts between first and second in the open workspace.
func (s *Service) RemoveIgnoredPair(first, second string) error {
	return s.updatePairs(first, second, func(pairs [][2]string, pair [2]string) ([][2]string, error) {
		if !slices.Contains(pairs, pair) {
			return nil, fmt.Errorf("the conflicts between %s and %s are not ignored", first, second)
		}

		return slices.DeleteFunc(pairs, func(other [2]string) bool {
			return other == pair
		}), nil
	})
}

func (s *Service) updatePairs(
	first, second string,
	change func(pairs [][2]string, pair [2]string) ([][2]string, error),
) error {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return err
	}

	if _, ok := findPair(ws.Order, first, second); !ok {
		return fmt.Errorf("%s and %s are not two mods of the workspace", first, second)
	}

	pair := [2]string{min(first, second), max(first, second)}

	return s.Workspace.UpdateRecord(ws.ID, func(record *app.Workspace) error {
		pairs, err := change(record.IgnoredPairs, pair)
		if err == nil {
			record.IgnoredPairs = pairs
		}

		return err
	})
}

func findPair(mods []workspace.Mod, first, second string) ([]string, bool) {
	var ids []string
	for _, mod := range mods {
		if mod.ID == first || mod.ID == second {
			ids = append(ids, mod.ID)
		}
	}

	return ids, len(ids) == 2
}

func listPairDiagnostics(
	ws *workspace.Workspace,
	modIndex *index.Index,
	diagnostics []Diagnostic,
	pairs [][2]string,
) []Diagnostic {
	loaded := ws.ListLoaded()
	var pairDiagnostics []Diagnostic
	for _, pair := range pairs {
		ids, ok := findPair(loaded, pair[0], pair[1])
		if !ok {
			continue
		}

		if ordered := listMods(modIndex, ids); len(ordered) == 2 {
			ids = ordered
		}

		count := 0
		for _, diag := range diagnostics {
			if slices.Contains(diag.Pairs, [2]string(ids)) {
				count++
			}
		}

		firstTitle := ws.DescribeMod(ids[0])
		secondTitle := ws.DescribeMod(ids[1])
		countText := lang.DescribeCount(count)
		diagFacts := lang.DescribeReference(lang.Reference{Name: firstTitle})
		diagFacts["other"] = secondTitle
		diagFacts["count"] = countText
		diag := makeDiagnostic(
			modIndex,
			checkIgnoredPair,
			diagFacts,
			nil,
			firstTitle,
			secondTitle,
			countText,
		)
		diag.Origin, diag.Mods = ids[0], ids
		pairDiagnostics = append(pairDiagnostics, diag)
	}

	return pairDiagnostics
}
