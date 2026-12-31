package editor

import (
	"cmp"
	"slices"
	"strings"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/services/workspace"
)

// OriginDatabases holds the databases that a mod or the game defines something in.
type OriginDatabases struct {
	Origin string          `json:"origin"`
	Count  int             `json:"count"`
	Groups []DatabaseGroup `json:"groups"` // in the game's order
}

// DatabaseGroup is one group of an origin's databases, with the count of all their definitions.
type DatabaseGroup struct {
	Name      string           `json:"name"`
	Icon      string           `json:"icon"`
	Color     facts.Color      `json:"color"`
	Count     int              `json:"count"`
	Databases []ListedDatabase `json:"databases"` // by label
}

// ListedDatabase is one database of a group, with the count of an origin's definitions in it.
type ListedDatabase struct {
	Name  string      `json:"name"`
	Label string      `json:"label"` // in the plural
	Icon  string      `json:"icon"`
	Color facts.Color `json:"color"`
	Count int         `json:"count"`
}

// Subgroup is one subgroup of a database, with the count of an origin's definitions in it.
type Subgroup struct {
	Value string `json:"value"` // as the definitions write it
	Title string `json:"title"`
	Count int    `json:"count"`
}

// DefinitionList holds the subgroups of a database and the first definitions of one of them.
type DefinitionList struct {
	Subgroups   []Subgroup        `json:"subgroups"` // by title
	Definitions []WorkspaceSymbol `json:"definitions"`
	Count       int               `json:"count"` // of the definitions there are, listed or not
}

// ListDatabases returns, for each mod in load order and then for the game, the databases it has
// definitions in, by their groups. A key that is written twice counts twice.
func (s *Service) ListDatabases() ([]OriginDatabases, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, err
	}

	loaded, err := facts.LoadGame(ws.Game.ID)
	if err != nil {
		return nil, err
	}

	grouped := make(map[string][]ListedDatabase)
	counts := make(map[string]map[string]int) // by database, then by origin
	fallback, _ := loaded.Databases.Lookup("*")
	for name, db := range ws.Schema.Databases {
		row, _ := loaded.Databases.Lookup(name)
		if len(db.Files) == 0 && row.Group == "" {
			continue
		}

		counts[name] = make(map[string]int)
		for _, site := range ws.Index.ListDefinitions(name) {
			counts[name][ws.Index.File(site).Origin]++
		}

		groupName := cmp.Or(row.Group, fallback.Group)
		group, _ := loaded.Groups.Lookup(groupName)
		grouped[groupName] = append(grouped[groupName], ListedDatabase{
			Name:  name,
			Label: lang.TitleWord(ws.Schema.DescribeDefinition(name, true)),
			Icon:  cmp.Or(row.Icon, group.Icon),
			Color: cmp.Or(row.Color, group.Color),
		})
	}

	for _, databases := range grouped {
		slices.SortFunc(databases, func(first, second ListedDatabase) int {
			return cmp.Or(
				strings.Compare(strings.ToLower(first.Label), strings.ToLower(second.Label)),
				strings.Compare(first.Name, second.Name),
			)
		})
	}

	origins := make([]OriginDatabases, 0, len(ws.Order)+1)
	for _, mod := range ws.Order {
		origins = append(origins, OriginDatabases{Origin: mod.ID})
	}

	origins = append(origins, OriginDatabases{Origin: game.OriginVanilla})
	for position := range origins {
		origin := &origins[position]
		for _, row := range loaded.Groups {
			group := DatabaseGroup{Name: row.Name, Icon: row.Item.Icon, Color: row.Item.Color}
			for _, database := range grouped[row.Name] {
				database.Count = counts[database.Name][origin.Origin]
				if database.Count > 0 {
					group.Databases = append(group.Databases, database)
					group.Count += database.Count
				}
			}

			if group.Count > 0 {
				origin.Groups = append(origin.Groups, group)
				origin.Count += group.Count
			}
		}
	}

	return origins, nil
}

// ListDefinitions returns the subgroups of an origin's definitions in database, and up to limit of
// the definitions in subgroup, by title or by key where there is none. Where subgroup is "" these
// are the definitions in no subgroup, which are all of them in a database that has none.
func (s *Service) ListDefinitions(
	origin, database, subgroup string, limit int,
) (DefinitionList, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return DefinitionList{}, err
	}

	var list DefinitionList
	var asked []index.Site
	positions := make(map[string]int)
	for _, site := range ws.Index.ListDefinitions(database) {
		if ws.Index.File(site).Origin != origin {
			continue
		}

		value := ws.FindSubgroup(site)
		if value == subgroup {
			asked = append(asked, site)
		}

		if value == "" {
			continue
		}

		position, isListed := positions[value]
		if !isListed {
			position = len(list.Subgroups)
			positions[value] = position
			title := ws.DescribeSubgroup(site, value)
			list.Subgroups = append(list.Subgroups, Subgroup{Value: value, Title: title})
		}

		list.Subgroups[position].Count++
	}

	slices.SortFunc(list.Subgroups, func(first, second Subgroup) int {
		return cmp.Or(
			strings.Compare(strings.ToLower(first.Title), strings.ToLower(second.Title)),
			strings.Compare(first.Value, second.Value),
		)
	})

	titles := ws.Titles()
	sortByTitle(ws, asked, titles)
	list.Count = len(asked)
	for _, site := range asked[:min(max(limit, 0), len(asked))] {
		symbol := makeSymbol(ws, site, titles[site])
		matches := matchReference(ws, ws.Index.ToReference(site))
		if located := locateSites(ws, []index.Site{site}, matches, false); len(located) > 0 {
			// An open file gives every copy of a key written twice, and this one is the nearest.
			line := symbol.Site.Line
			symbol.Site = slices.MinFunc(located, func(first, second workspace.Site) int {
				return cmp.Compare(max(first.Line-line, line-first.Line), max(second.Line-line, line-second.Line))
			})
		}

		list.Definitions = append(list.Definitions, symbol)
	}

	return list, nil
}

// sortByTitle sorts sites by title, or by key where they have none, and then by key.
func sortByTitle(ws *workspace.Workspace, sites []index.Site, titles map[index.Site]string) {
	shown := make(map[index.Site]string, len(sites))
	for _, site := range sites {
		shown[site] = strings.ToLower(cmp.Or(titles[site], ws.Index.ToReference(site).Name))
	}

	slices.SortStableFunc(sites, func(first, second index.Site) int {
		return cmp.Or(
			strings.Compare(shown[first], shown[second]),
			strings.Compare(ws.Index.ToReference(first).Name, ws.Index.ToReference(second).Name),
		)
	})
}
