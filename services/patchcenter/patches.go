package patchcenter

import (
	"errors"
	"slices"

	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/patch"
	"paradox-modding-tools/services/wiki"
)

// ListedPatch pairs one game version in Patch Center with its wiki patch notes, release series,
// install status and matching own mods.
type ListedPatch struct {
	wiki.PatchNotes

	Release   string   `json:"release"`
	Known     bool     `json:"known"`
	Beta      bool     `json:"beta"`
	Installed bool     `json:"installed"`
	Mods      []string `json:"mods"`
}

// ListPatches returns every game version covered by the workspace's patches or the wiki's patch
// notes, newest first.
func (s *Service) ListPatches() ([]ListedPatch, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, err
	}

	var patchNotes []wiki.PatchNotes
	if s.Wiki != nil {
		patchNotes, err = s.Wiki.ListPatchNotes()
		if err != nil && !errors.Is(err, wiki.ErrNoListing) {
			return nil, err
		}
	}

	patches := ws.Patches
	paired := make(map[string]bool)
	var listed []ListedPatch
	for _, gamePatch := range patches {
		notesVersion := wiki.ResolvePatchNotes(gamePatch.Version)
		paired[notesVersion] = true

		item := ListedPatch{Known: true}
		position := slices.IndexFunc(patchNotes, func(entry wiki.PatchNotes) bool {
			return entry.Version == notesVersion
		})
		if position >= 0 {
			item.PatchNotes = patchNotes[position]
		}

		item.Version = gamePatch.Version
		listed = append(listed, item)
	}

	for _, entry := range patchNotes {
		if !paired[entry.Version] {
			listed = append(listed, ListedPatch{PatchNotes: entry})
		}
	}

	for position := range listed {
		item := &listed[position]
		item.Release = game.ResolveRelease(item.Version)
		item.Beta = patches.IsBeta(item.Version)
		item.Mods = []string{}
		item.Installed = game.IsInstalled(item.Version, ws.Schema.Version)
		for _, mod := range ws.Order {
			matches, _ := patch.MatchVersion(mod.Descriptor.SupportedVersion, item.Version)
			if matches && !mod.External {
				item.Mods = append(item.Mods, mod.ID)
			}
		}
	}

	slices.SortFunc(listed, func(first, second ListedPatch) int {
		return game.CompareVersions(second.Version, first.Version)
	})

	return listed, nil
}

// FindPatch returns the Patch for version in the open workspace, or a zero Patch when version's
// changes are unknown.
func (s *Service) FindPatch(version string) (patch.Patch, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return patch.Patch{}, err
	}

	position := slices.IndexFunc(ws.Patches, func(gamePatch patch.Patch) bool {
		return gamePatch.Version == version
	})
	if position < 0 {
		return patch.Patch{}, nil
	}

	return ws.Patches[position], nil
}
