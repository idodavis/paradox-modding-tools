package editor

import (
	"cmp"
	"slices"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/loadorder"
	"paradox-modding-tools/internal/schema"
)

// A ListedDatabase is a database that the files of an origin define definitions of.
type ListedDatabase struct {
	Key   string `json:"key"`
	Label string `json:"label"`

	// SingularLabel is what one of its definitions is called.
	SingularLabel string `json:"singularLabel"`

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
				listed[origin] = append(listed[origin], listDatabase(database, count))
			}
		}
		slices.SortFunc(listed[origin], func(database, other ListedDatabase) int {
			return cmp.Or(schema.CompareNames(database.Label, other.Label), cmp.Compare(database.Key, other.Key))
		})
	}

	return listed, nil
}

// A Subgroup is one subgroup of a database's definitions.
type Subgroup struct {
	// Key is the value its definitions write under the database's SubgroupField, or their
	// namespace.
	Key string `json:"key"`

	// Title is what a player reads of the definition the key is the key of, and "" where it is the
	// key of none.
	Title string `json:"title"`

	// Count is how many definitions an origin's files define in it.
	Count int `json:"count"`
}

// DefinitionOptions say which definitions of a database a DefinitionList is of.
type DefinitionOptions struct {
	Database string `json:"database"`
	Origin   string `json:"origin"`

	// Subgroup is the key of the subgroup they are in, and "" for those in none.
	Subgroup string `json:"subgroup"`

	// Limit is the most definitions it gives.
	Limit int `json:"limit"`
}

// A DefinitionList is what the explorer lists under a database, or under one of its subgroups,
// with the options it was asked by.
type DefinitionList struct {
	DefinitionOptions

	// Subgroups are the subgroups of a database's definitions, in the order of what the explorer
	// names each by, and none under a subgroup.
	Subgroups []Subgroup `json:"subgroups"`

	// Definitions are the first of those that are in the subgroup asked for, or in none, in the
	// same order: each is named by its title, or by its key where it has none. Count is how many
	// there are of them.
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

	// Several subgroups of one database are asked for at once, and its definitions are listed once.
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

	return open.LoadOrder.FindDocument(path).ListDefining(), nil
}

// listDatabase returns a database of the schema as a list names it, with how many of its
// definitions the list is of.
func listDatabase(database *schema.Database, count int) ListedDatabase {
	return ListedDatabase{
		Key: database.Key, Label: database.Label,
		SingularLabel: database.SingularLabel, Count: count,
	}
}

// makeDefinitionList returns what the options ask for of a database's definitions.
func makeDefinitionList(loadOrder *loadorder.LoadOrder, definitions []loadorder.Definition, options DefinitionOptions) DefinitionList {
	counts := map[string]int{}
	var inSubgroup []loadorder.Definition
	for _, definition := range definitions {
		// One the dumps list has no copy, and so no file of an origin.
		if len(definition.Copies) == 0 {
			continue
		}

		// A definition is listed under what the copy the game uses names.
		subgroup := definition.Copies[0].Subgroup
		counts[subgroup]++
		if subgroup == options.Subgroup {
			inSubgroup = append(inSubgroup, definition)
		}
	}
	slices.SortStableFunc(inSubgroup, func(definition, other loadorder.Definition) int {
		return schema.CompareNames(cmp.Or(definition.Title, definition.Key), cmp.Or(other.Title, other.Key))
	})

	made := DefinitionList{
		DefinitionOptions: options,
		Definitions:       inSubgroup[:min(options.Limit, len(inSubgroup))],
		Count:             len(inSubgroup),
	}
	if options.Subgroup != "" {
		return made
	}

	// A subgroup is itself a definition where the field that names it takes a database's keys.
	var subgroupDatabase string
	if database := loadOrder.Schema.Databases[options.Database]; database != nil && database.Fields[database.SubgroupField] != nil {
		subgroupDatabase = database.Fields[database.SubgroupField].Value
	}

	delete(counts, "")
	var named []document.Occurrence
	for key, count := range counts {
		made.Subgroups = append(made.Subgroups, Subgroup{Key: key, Count: count})
		named = append(named, document.Occurrence{Database: subgroupDatabase, Key: key})
	}
	for position, title := range loadOrder.ListTitles(named) {
		made.Subgroups[position].Title = title
	}
	slices.SortFunc(made.Subgroups, func(subgroup, other Subgroup) int {
		return cmp.Or(schema.CompareNames(cmp.Or(subgroup.Title, subgroup.Key), cmp.Or(other.Title, other.Key)), cmp.Compare(subgroup.Key, other.Key))
	})

	return made
}
