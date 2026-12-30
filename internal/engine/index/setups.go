package index

import (
	"path"
	"slices"
	"strings"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/lang"
)

// Setup records one EU5 bookmark setup folder and whether an active winning bookmark selects it.
type Setup struct {
	Folder string
	Kept   bool
}

func (i *Index) setSetups(vanilla, kept []string) {
	folders := slices.Concat(vanilla, kept)
	slices.Sort(folders)

	i.setups = nil
	for _, folder := range slices.Compact(folders) {
		i.setups = append(i.setups, Setup{
			Folder: folder,
			Kept:   slices.Contains(kept, folder),
		})
	}

	i.placeSetups()
}

func (i *Index) placeSetups() {
	i.fileSetups = make(map[int32][]string)
	for _, setup := range i.setups {
		var queue []int32
		for _, file := range i.ListLoaded(setup.Folder+"/", game.FormatScript) {
			pos, _ := i.FindFile(file.Path)
			queue = append(queue, pos)
		}

		for len(queue) > 0 {
			pos := queue[0]
			queue = queue[1:]
			if !slices.Contains(i.fileSetups[pos], setup.Folder) {
				i.fileSetups[pos] = append(i.fileSetups[pos], setup.Folder)
				queue = append(queue, i.listIncluded(pos)...)
			}
		}
	}
}

func (i *Index) listIncluded(pos int32) []int32 {
	var included []int32
	for _, occ := range i.Occurrences[pos] {
		name := i.Names.Texts[occ.Name]
		if occ.Role != RoleRefers ||
			i.Databases.Texts[occ.Database] != lang.FilesDatabase ||
			path.Ext(name) != ".txt" {
			continue
		}

		if loaded, _, ok := i.FindLoaded(name); ok {
			if filePos, found := i.FindFile(loaded.Path); found {
				included = append(included, filePos)
			}
		}
	}

	return included
}

func (i *Index) reachesSetup(schema *lang.Schema, database string, site Site, file int32) bool {
	if len(i.setups) == 0 || schema == nil || !schema.IsSetupDatabase(database) {
		return true
	}

	owners := i.fileSetups[site.File]
	if len(owners) == 0 {
		return i.IsLoaded(site.File)
	}

	if referring := i.fileSetups[file]; len(referring) > 0 {
		return slices.ContainsFunc(owners, func(folder string) bool {
			return slices.Contains(referring, folder)
		})
	}

	return slices.ContainsFunc(i.setups, func(setup Setup) bool {
		return setup.Kept && slices.Contains(owners, setup.Folder)
	})
}

func (i *Index) listReread(vanilla, kept []string) []int32 {
	before := make([]string, 0, len(i.setups))
	for _, setup := range i.setups {
		before = append(before, setup.Folder)
	}

	after := slices.Concat(vanilla, kept)
	var changed []string
	for _, folder := range slices.Concat(before, after) {
		if slices.Contains(before, folder) != slices.Contains(after, folder) {
			changed = append(changed, folder)
		}
	}

	return slices.DeleteFunc(i.ListOwnFiles(), func(pos int32) bool {
		rel := i.Files[pos].StageRelativePath()

		return !slices.ContainsFunc(changed, func(folder string) bool {
			return strings.HasPrefix(rel, folder+"/")
		})
	})
}
