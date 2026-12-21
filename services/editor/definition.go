package editor

import (
	"cmp"
	"slices"
	"strings"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/loadorder"
)

// A ListedDatabase is a database that the files of an origin define definitions of.
type ListedDatabase struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	IconName string `json:"iconName"`

	// Count is how many of its definitions the origin's files define.
	Count int `json:"count"`
}

// ListDatabases returns, by each origin asked, the databases that its files define a definition
// of, in the order of their labels.
func (s *Service) ListDatabases(origins []string) (map[string][]ListedDatabase, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return nil, err
	}

	listed := map[string][]ListedDatabase{}
	for _, origin := range origins {
		for key, count := range open.LoadOrder.CountDefinitions(origin) {
			// The localization keys are no database of the schema: Files lists their files.
			if database, ok := open.LoadOrder.Schema.Databases[key]; ok {
				listed[origin] = append(listed[origin],
					ListedDatabase{Key: key, Label: database.Label, IconName: database.IconName, Count: count})
			}
		}
		slices.SortFunc(listed[origin], func(database, other ListedDatabase) int {
			return cmp.Or(compareNames(database.Label, other.Label), cmp.Compare(database.Key, other.Key))
		})
	}

	return listed, nil
}

// A DefinitionGroup is what the game's files list some definitions of a database under: the value
// they write under the database's GroupField, or their namespace.
type DefinitionGroup struct {
	Name string `json:"name"`

	// Title is what a player reads of the definition the name is the key of, and "" where it is
	// the key of none.
	Title string `json:"title"`

	// Count is how many definitions an origin's files define in it.
	Count int `json:"count"`
}

// DefinitionOptions say which definitions of a database a DefinitionList is of.
type DefinitionOptions struct {
	Database string `json:"database"`
	Origin   string `json:"origin"`

	// GroupName is the name of the group they are listed under, and "" for those in none.
	GroupName string `json:"groupName"`

	// Limit is the most definitions it gives.
	Limit int `json:"limit"`
}

// A DefinitionList is what the explorer lists under a database, or under one of its groups, with
// the options it was asked by.
type DefinitionList struct {
	DefinitionOptions

	// Groups are the groups of a database's definitions, in the order of what the explorer names
	// each by, and none under a group.
	Groups []DefinitionGroup `json:"groups"`

	// Definitions are the first of those that are in the group asked for, or in none, in the same
	// order: each is named by its title, or by its key where it has none. Count is how many there
	// are of them.
	Definitions []loadorder.Definition `json:"definitions"`
	Count       int                    `json:"count"`
}

// ListDefinitions returns, for each of the options asked, the definitions that the files of an
// origin define.
func (s *Service) ListDefinitions(asked []DefinitionOptions) ([]DefinitionList, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return nil, err
	}

	// Several groups of one database are asked for at once, and its definitions are listed once.
	type source struct{ database, origin string }
	listed := map[source][]loadorder.Definition{}

	lists := make([]DefinitionList, len(asked))
	for position, options := range asked {
		from := source{options.Database, options.Origin}
		if _, ok := listed[from]; !ok {
			listed[from] = open.LoadOrder.List(options.Database, options.Origin)
		}

		lists[position] = makeDefinitionList(open.LoadOrder, listed[from], options)
	}

	return lists, nil
}

// ListFileDefinitions returns each place a file defines a definition at, in the order written, in
// the file's text as it is typed.
func (s *Service) ListFileDefinitions(path string) ([]document.Occurrence, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return nil, err
	}

	var defining []document.Occurrence
	for _, occurrence := range open.LoadOrder.FindDocument(path).Occurrences {
		if occurrence.Role == document.RoleDefines {
			defining = append(defining, occurrence)
		}
	}

	return defining, nil
}

// makeDefinitionList returns what the options ask for of a database's definitions.
func makeDefinitionList(loadOrder *loadorder.LoadOrder, definitions []loadorder.Definition, options DefinitionOptions) DefinitionList {
	counts := map[string]int{}
	var inGroup []loadorder.Definition
	for _, definition := range definitions {
		// One the dumps list has no copy, and so no file of an origin.
		if len(definition.Copies) == 0 {
			continue
		}

		// A definition is listed under what the copy the game uses names.
		name := definition.Copies[0].DefinitionGroup
		counts[name]++
		if name == options.GroupName {
			inGroup = append(inGroup, definition)
		}
	}
	slices.SortStableFunc(inGroup, func(definition, other loadorder.Definition) int {
		return compareNames(cmp.Or(definition.Title, definition.Key), cmp.Or(other.Title, other.Key))
	})

	made := DefinitionList{
		DefinitionOptions: options,
		Definitions:       inGroup[:min(options.Limit, len(inGroup))],
		Count:             len(inGroup),
	}
	if options.GroupName != "" {
		return made
	}

	// A group is itself a definition where the field that names it takes a database's keys.
	var groupDatabase string
	if database := loadOrder.Schema.Databases[options.Database]; database != nil && database.Fields[database.GroupField] != nil {
		groupDatabase = database.Fields[database.GroupField].Value
	}

	delete(counts, "")
	for name, count := range counts {
		named, _ := loadOrder.Lookup(groupDatabase, name, "")
		made.Groups = append(made.Groups, DefinitionGroup{Name: name, Title: named.Title, Count: count})
	}
	slices.SortFunc(made.Groups, func(listed, other DefinitionGroup) int {
		return cmp.Or(compareNames(cmp.Or(listed.Title, listed.Name), cmp.Or(other.Title, other.Name)), cmp.Compare(listed.Name, other.Name))
	})

	return made
}

// compareNames compares two names as a list of the explorer orders them, in any letter case.
func compareNames(name, other string) int {
	return cmp.Compare(strings.ToLower(name), strings.ToLower(other))
}
