// starts.go keeps EU5's start setups apart: the files each start reads, and
// which copies of a name a start sets up a reference sees.

package index

import (
	"path"
	"slices"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/lang"
)

// Start is one start setup: the folder a bookmark names, and whether a
// bookmark the game keeps names it. Vanilla's setup/1337 is not kept once an
// overhaul replaces its bookmarks.
type Start struct {
	Folder string
	Kept   bool
}

// setStarts takes the starts that the game's own bookmarks and the kept
// bookmarks name, and places each file in the starts that read it.
func (i *Index) setStarts(game, kept []string) {
	folders := slices.Concat(game, kept)
	slices.Sort(folders)

	i.starts = nil
	for _, folder := range slices.Compact(folders) {
		i.starts = append(i.starts, Start{Folder: folder, Kept: slices.Contains(kept, folder)})
	}

	i.placeStarts()
}

// placeStarts places each file in the starts that read it: the loaded files
// of a start's folder, and the files they include, followed through includes.
func (i *Index) placeStarts() {
	i.fileStarts = map[int32][]string{}
	for _, start := range i.starts {
		var queue []int32
		for _, file := range i.ListLoaded(start.Folder+"/", files.FormatScript) {
			position, _ := i.FindFile(file.Path)
			queue = append(queue, position)
		}

		for len(queue) > 0 {
			position := queue[0]
			queue = queue[1:]
			if !slices.Contains(i.fileStarts[position], start.Folder) {
				i.fileStarts[position] = append(i.fileStarts[position], start.Folder)
				queue = append(queue, i.listIncluded(position)...)
			}
		}
	}
}

// listIncluded returns the loaded .txt files a file names, which in a start's
// file are its includes.
func (i *Index) listIncluded(position int32) []int32 {
	var included []int32
	for _, occurrence := range i.Occurrences[position] {
		name := i.Names.Texts[occurrence.Name]
		if occurrence.Role != RoleRefers || i.Databases.Texts[occurrence.Database] != lang.File || path.Ext(name) != ".txt" {
			continue
		}

		if loaded, _, ok := i.FindLoaded(name); ok {
			if file, ok := i.FindFile(loaded.Path); ok {
				included = append(included, file)
			}
		}
	}

	return included
}

// reaches reports whether a copy counts for a reference written in a file,
// -1 for none. A copy a start sets up counts in the starts that read it, and
// outside every start where a kept start reads it, since any of those may be
// the one played. A copy an event makes counts everywhere.
func (i *Index) reaches(database string, site Site, file int32) bool {
	if len(i.starts) == 0 || !lang.IsStartDatabase(database) {
		return true
	}

	starts := i.fileStarts[site.File]
	if len(starts) == 0 {
		return i.IsLoaded(site.File)
	}

	if referring := i.fileStarts[file]; len(referring) > 0 {
		return slices.ContainsFunc(starts, func(folder string) bool { return slices.Contains(referring, folder) })
	}

	return slices.ContainsFunc(i.starts, func(start Start) bool {
		return start.Kept && slices.Contains(starts, start.Folder)
	})
}

// listReread returns the mods' files in the folders that become or stop
// being a start when the starts change to the given ones, since the walk
// reads a start's files by the setup rows.
func (i *Index) listReread(game, kept []string) []int32 {
	before := make([]string, 0, len(i.starts))
	for _, start := range i.starts {
		before = append(before, start.Folder)
	}

	after := slices.Concat(game, kept)
	var changed []string
	for _, folder := range slices.Concat(before, after) {
		if slices.Contains(before, folder) != slices.Contains(after, folder) {
			changed = append(changed, folder)
		}
	}

	return slices.DeleteFunc(i.ListOwnFiles(), func(position int32) bool {
		rel := i.Files[position].StageRel()

		return !slices.ContainsFunc(changed, func(folder string) bool { return strings.HasPrefix(rel, folder+"/") })
	})
}
