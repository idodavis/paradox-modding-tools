package editor

import (
	"cmp"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/files"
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

	// Definitions are the first of the subgroup, where those of every subgroup were asked for.
	Definitions []WorkspaceSymbol `json:"definitions"`
}

// DefinitionsID names the definitions of an origin in one subgroup of a database. Subgroup is ""
// for those in none, which are all of them in a database that has none.
type DefinitionsID struct {
	Origin   string `json:"origin"`
	Database string `json:"database"`
	Subgroup string `json:"subgroup"`

	// EverySubgroup asks for the definitions of each subgroup too.
	EverySubgroup bool `json:"everySubgroup"`
	Limit         int  `json:"limit"` // of the definitions that each list holds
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

// ListDefinitions returns, for each of asked, the subgroups of the database, and the first of the
// definitions by title, or by key where there is none.
func (s *Service) ListDefinitions(asked []DefinitionsID) ([]DefinitionList, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, err
	}

	lists := make([]DefinitionList, len(asked))
	var group errgroup.Group
	group.SetLimit(files.Workers)
	for position, id := range asked {
		group.Go(func() error {
			lists[position] = buildDefinitionList(ws, id)

			return nil
		})
	}

	return lists, group.Wait()
}

func buildDefinitionList(ws *workspace.Workspace, id DefinitionsID) DefinitionList {
	grouped := make(map[string][]index.Site) // by subgroup
	for _, site := range ws.Index.ListDefinitions(id.Database) {
		if ws.Index.File(site).Origin == id.Origin {
			value := ws.FindSubgroup(site)
			grouped[value] = append(grouped[value], site)
		}
	}

	list := DefinitionList{
		Definitions: listSymbols(ws, grouped[id.Subgroup], id.Limit),
		Count:       len(grouped[id.Subgroup]),
	}
	for value, sites := range grouped {
		if value == "" {
			continue
		}

		subgroup := Subgroup{
			Value: value, Title: ws.DescribeSubgroup(sites[0], value), Count: len(sites),
		}
		if id.EverySubgroup {
			subgroup.Definitions = listSymbols(ws, sites, id.Limit)
		}

		list.Subgroups = append(list.Subgroups, subgroup)
	}

	slices.SortFunc(list.Subgroups, func(first, second Subgroup) int {
		return cmp.Or(
			strings.Compare(strings.ToLower(first.Title), strings.ToLower(second.Title)),
			strings.Compare(first.Value, second.Value),
		)
	})

	return list
}

// listSymbols returns up to limit of the definitions at sites, by title, or by key where they have
// none. It reads each file once.
func listSymbols(ws *workspace.Workspace, sites []index.Site, limit int) []WorkspaceSymbol {
	titles := ws.Titles()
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

	symbols := make([]WorkspaceSymbol, min(max(limit, 0), len(sites)))
	byFile := make(map[int32][]int) // the positions of a file's sites
	for position, site := range sites[:len(symbols)] {
		symbols[position] = makeSymbol(ws, site, titles[site])
		byFile[site.File] = append(byFile[site.File], position)
	}

	for _, positions := range byFile {
		place := ws.Locate(ws.Index.File(sites[positions[0]]).Path)
		source, err := ws.LoadSource(place.Path)
		lines := jomini.NewLines(source)
		_, isOpen := ws.LookupBuffer(place.Path)
		for _, position := range positions {
			occurrence := ws.Index.Occurrence(sites[position])
			symbol := &symbols[position]
			symbol.Site = workspace.Site{Place: place, Line: int(occurrence.Line) + 1}
			switch {
			case isOpen:
				symbol.Site = locateInBuffer(ws, sites[position], symbol.Site)

			case err == nil && occurrence.Span.End <= len(source):
				symbol.Site = workspace.LocateSpan(place, source, lines, occurrence.Span)
			}
		}
	}

	return symbols
}

// locateInBuffer returns where the definition at site is in the unsaved text of an open file, or
// saved where the text has it no more. Of a key that is written twice it is the nearest to saved.
func locateInBuffer(ws *workspace.Workspace, site index.Site, saved workspace.Site) workspace.Site {
	matches := matchReference(ws, ws.Index.ToReference(site))
	located := listBufferSites(ws, saved.Place.Path, matches, false)
	if len(located) == 0 {
		return saved
	}

	return slices.MinFunc(located, func(first, second workspace.Site) int {
		return cmp.Compare(
			max(first.Line-saved.Line, saved.Line-first.Line),
			max(second.Line-saved.Line, saved.Line-second.Line),
		)
	})
}
