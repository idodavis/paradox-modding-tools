package index

import (
	"maps"
	"path"
	"slices"
	"strings"

	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/texture"
)

// IconFolder describes an icon folder declared by a game's _ICON_PATH define.
type IconFolder struct {
	Database string
	Path     string
}

// ResolveTexture resolves a script texture relative path to the winning file path on disk.
func (i *Index) ResolveTexture(rel string) (string, bool) {
	return texture.Resolve(rel, func(probe string) (string, bool) {
		loaded, _, ok := i.FindLoaded(probe)

		return loaded.Path, ok
	})
}

// FindIcon resolves value as a direct texture path or as an icon name inside the game's icon
// define folders (prioritizing database's own icon folder and checking path_overrides files).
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

// ListIconFolders returns all icon folders declared by the game's _ICON_PATH defines in key order.
func (i *Index) ListIconFolders(schema *lang.Schema) []IconFolder {
	if schema == nil {
		return nil
	}

	group := schema.GameRow().IconDefines
	if group == "" {
		return nil
	}

	folders := make(map[string]IconFolder)
	for _, site := range i.ListDefinitions(lang.DefinesDatabase) {
		define := i.ToReference(site).Name
		key := schema.SplitNested(lang.DefinesDatabase, define)
		_, isListed := folders[key]
		if isListed || !strings.HasSuffix(key, lang.IconPathSuffix) ||
			schema.JoinNested(lang.DefinesDatabase, group, key) != define {
			continue
		}

		if folder := strings.TrimSuffix(i.LookupDefine(schema, group, key), "/"); folder != "" {
			folders[key] = IconFolder{
				Database: findIconDatabase(schema, key),
				Path:     folder,
			}
		}
	}

	var listed []IconFolder
	for _, key := range slices.Sorted(maps.Keys(folders)) {
		listed = append(listed, folders[key])
	}

	return listed
}

var iconDefineDatabases = map[string]string{
	"PERK_ICON_PATH":           "lifestyle_perks",
	"REGIMENTYPE_ICON_PATH":    "men_at_arms_types",
	"STATICMODIFIER_ICON_PATH": "common_modifiers",
	"SORT_BUTTON_ICON_PATH":    "sort_keys",
}

func findIconDatabase(schema *lang.Schema, key string) string {
	if dbName, ok := iconDefineDatabases[key]; ok {
		return dbName
	}

	stem := strings.TrimSuffix(key, lang.IconPathSuffix)
	for _, name := range []string{stem, lang.DescribeDefinition(strings.ToLower(stem), false)} {
		if dbName, ok := schema.ResolveTypeDatabase(name); ok {
			return dbName
		}
	}

	return ""
}

func (i *Index) findOverride(schema *lang.Schema, folder, stem string) (string, bool) {
	matches, top := lang.RankDatabases(schema.Databases, folder, true)
	if top == 0 {
		return "", false
	}

	winner, ok := i.FindKept(schema, lang.Reference{Database: matches[0], Name: stem})
	if !ok {
		return "", false
	}

	for _, site := range i.ListReferences(winner.Site) {
		if ref := i.ToReference(site); ref.Database == lang.FilesDatabase {
			return i.ResolveTexture(ref.Name)
		}
	}

	return "", false
}
