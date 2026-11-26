// icons.go finds the file a texture value names, by its path or as an icon
// in the folders the game's defines name, and reads the defines' values.

package index

import (
	"maps"
	"path"
	"slices"
	"strings"

	"paradox-modding-tools/internal/lang"
	"paradox-modding-tools/internal/texture"
)

// IconFolder is a folder of icons that one of the game's defines names.
type IconFolder struct {
	// Define is the define's key, as TRAIT_ICON_PATH. Database is the
	// database whose icons the folder holds, "" where that is not known.
	Define   string
	Database string
	Path     string
}

// ResolveTexture returns the file the game reads for a texture's path as
// script writes it. It returns false if the game reads no such file.
func (i *Index) ResolveTexture(rel string) (string, bool) {
	return texture.Resolve(rel, func(candidate string) (string, bool) {
		loaded, _, ok := i.FindLoaded(candidate)

		return loaded.Path, ok
	})
}

// FindIcon returns the image file a texture value names: the file at its
// path, else the icon of that name in the folders the game's icon defines
// name, the folder of the given database's icons first. A name may start
// with a slash, as EU5's texture = "/subject_types/conquistador" does. A
// folder's overrides file may name another file for an icon. It returns false
// for an empty value and where no folder has the icon.
func (i *Index) FindIcon(schema *lang.Schema, database, value string) (string, bool) {
	if value == "" {
		return "", false
	}

	if file, ok := i.ResolveTexture(value); ok {
		return file, true
	}

	var own, others []string
	for _, folder := range i.ListIconFolders(schema) {
		if folder.Database == database {
			own = append(own, folder.Path)
		} else {
			others = append(others, folder.Path)
		}
	}

	stem := strings.TrimSuffix(value, path.Ext(value))
	for _, folder := range slices.Concat(own, others) {
		if file, ok := i.ResolveTexture(folder + "/" + strings.TrimPrefix(value, "/")); ok {
			return file, true
		}

		if file, ok := i.findOverride(schema, folder, stem); ok {
			return file, true
		}
	}

	return "", false
}

// ListIconFolders returns the folders the game's icon defines name, in the
// order of the defines' keys. It returns none for a game whose defines name
// none.
func (i *Index) ListIconFolders(schema *lang.Schema) []IconFolder {
	group := i.dialect().IconDefines
	if group == "" {
		return nil
	}

	folders := map[string]IconFolder{}
	for _, site := range i.ListDefinitions(lang.DefineDatabase) {
		define := i.ToReference(site).Name
		key := schema.SplitNested(lang.DefineDatabase, define)
		_, isListed := folders[key]
		if isListed || !strings.HasSuffix(key, lang.IconPathSuffix) || schema.JoinNested(lang.DefineDatabase, group, key) != define {
			continue
		}

		if folder := strings.TrimSuffix(i.LookupDefine(schema, group, key), "/"); folder != "" {
			folders[key] = IconFolder{Define: key, Database: i.findIconDatabase(schema, key), Path: folder}
		}
	}

	var listed []IconFolder
	for _, key := range slices.Sorted(maps.Keys(folders)) {
		listed = append(listed, folders[key])
	}

	return listed
}

// LookupDefine returns the value of the define of a group, as
// GetDefine('NGameIcons', 'TRAIT_ICON_PATH') reads it. A key with no group
// names a define alone. It returns "" for a define the game lacks.
func (i *Index) LookupDefine(schema *lang.Schema, group, key string) string {
	reference := lang.Reference{Database: lang.DefineDatabase, Name: schema.JoinNested(lang.DefineDatabase, group, key)}
	winner, ok := i.FindKept(schema, reference)
	if !ok {
		return ""
	}

	return i.Text(winner.Site)
}

// findIconDatabase returns the database whose icons the folder of an icon
// define holds: the one IconDatabases gives, else the one the define's name
// leads to as written or in the singular. TRAIT_ICON_PATH leads to traits,
// and EU5's MAP_MODES_ICON_PATH to its map modes. It returns "" for none.
func (i *Index) findIconDatabase(schema *lang.Schema, key string) string {
	dialect := i.dialect()
	for _, row := range lang.IconDatabases {
		if row.Define == key && dialect.Matches(row.Games) {
			return row.Database
		}
	}

	stem := strings.TrimSuffix(key, lang.IconPathSuffix)
	for _, name := range []string{stem, lang.DescribeDefinition(strings.ToLower(stem), false)} {
		if database, ok := schema.ResolveTypeDatabase(name); ok {
			return database
		}
	}

	return ""
}

// findOverride returns the file that an icon folder's overrides file names
// for an icon written without its extension, as CK3's
// gfx/interface/icons/activity_pulse_actions/path_overrides.txt writes
// learning = "gfx/interface/icons/icon_skill_learning.dds". It returns false
// where the folder names none.
func (i *Index) findOverride(schema *lang.Schema, folder, stem string) (string, bool) {
	winner, ok := i.FindKept(schema, lang.Reference{Database: lang.ToDatabase(folder), Name: stem})
	if !ok {
		return "", false
	}

	for _, site := range i.ListReferences(winner.Site) {
		if reference := i.ToReference(site); reference.Database == lang.File {
			return i.ResolveTexture(reference.Name)
		}
	}

	return "", false
}
