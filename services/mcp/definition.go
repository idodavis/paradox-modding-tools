package mcp

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/loadorder"
	"paradox-modding-tools/internal/match"
	"paradox-modding-tools/internal/schema"
)

// A definitionRequest names a definition: by a place where its key is written, or by its database
// and its key.
type definitionRequest struct {
	Path     string `json:"path,omitempty" jsonschema:"the absolute path of a file its key is written in"`
	Line     int    `json:"line,omitempty" jsonschema:"the line of the key in that file, counted from 1"`
	Column   int    `json:"column,omitempty" jsonschema:"the column of the key in that line, counted from 1"`
	Database string `json:"database,omitempty" jsonschema:"in place of a line and a column, its database as find_definitions gives it"`
	Key      string `json:"key,omitempty" jsonschema:"its key in that database"`
}

// lookupDefinition answers lookup_definition.
func (s *Service) lookupDefinition(request definitionRequest) (string, error) {
	asked, err := s.findAsked(request)
	if err != nil {
		return "", err
	}
	definition, err := asked.lookup()
	if err != nil {
		return "", err
	}

	lines := []string{fmt.Sprintf("%s, of the database %s", definition.Key, definition.Database)}
	if definition.Title != "" {
		lines[0] += fmt.Sprintf(", which the player reads as %q", definition.Title)
	}
	if definition.Description != "" {
		lines = append(lines, "Its description: "+definition.Description)
	}
	if field := definition.Field; field != nil {
		lines = append(lines, describeField(field)...)
	}

	if len(definition.WinnerReason) > 0 {
		lines = append(lines, document.JoinSentence(definition.WinnerReason))
	}
	for _, current := range definition.Copies {
		line := fmt.Sprintf("- %s, of %s", describeSite(current.Site), asked.loadOrder.DescribeOrigin(current.Origin))
		if current.Language != "" {
			line += ", in " + string(current.Language)
		}
		if len(definition.Copies) > 1 {
			line += ". " + asked.loadOrder.Schema.CopyStates[current.CopyState].Sentence
		}
		lines = append(lines, line)
	}

	for _, setup := range definition.Setups {
		lines = append(lines, "A history or setup file says more of it: "+describeSite(setup.Site))
	}
	for _, parent := range definition.Parents {
		lines = append(lines, fmt.Sprintf("It takes what it does not write from %s, of the database %s", parent.Key, parent.Database))
	}

	return strings.Join(lines, "\n"), nil
}

// describeField returns what the dumps say of a key, a line for each thing they do.
func describeField(field *schema.Field) []string {
	var lines []string
	if field.Description != "" {
		lines = append(lines, "The game says of it: "+field.Description)
	}
	if len(field.Scopes) > 0 {
		lines = append(lines, "It works in the scopes "+strings.Join(field.Scopes, ", "))
	}
	if len(field.OutputScopes) > 0 {
		lines = append(lines, "It leads to the scopes "+strings.Join(field.OutputScopes, ", "))
	}

	return lines
}

type referencesRequest struct {
	definitionRequest
	Limit int `json:"limit,omitempty" jsonschema:"the most places wanted; 50 if left out"`
}

// listReferences answers list_references.
func (s *Service) listReferences(request referencesRequest) (string, error) {
	asked, err := s.findAsked(request.definitionRequest)
	if err != nil {
		return "", err
	}

	references := asked.loadOrder.ListReferences(asked.database, asked.key, asked.path)
	if len(references) == 0 {
		// A key that nothing defines is no key that nothing uses.
		if _, err := asked.lookup(); err != nil {
			return "", err
		}

		return fmt.Sprintf("Nothing in the mods or the game refers to %s.", asked.key), nil
	}

	var modLines, gameLines []string
	for _, reference := range references {
		line := describeSite(reference.Site)
		if holder := reference.Definition; holder != nil {
			line += fmt.Sprintf(", in %s %s", holder.Database, holder.Key)
		}

		if reference.Origin == files.OriginVanilla {
			gameLines = append(gameLines, line)
		} else {
			modLines = append(modLines, line)
		}
	}

	return joinLines(append(modLines, gameLines...), resolveLimit(request.Limit)), nil
}

type fileDefinitionsRequest struct {
	pathRequest
	Limit int `json:"limit,omitempty" jsonschema:"the most definitions wanted; 50 if left out"`
}

// listDefinitions answers list_definitions.
func (s *Service) listDefinitions(request fileDefinitionsRequest) (string, error) {
	newest, err := s.readNewest(request.Path, "")
	if err != nil {
		return "", err
	}

	var lines []string
	depths := map[int32]int{} // by the occurrence's position
	for _, occurrence := range newest.loadOrder.FindDocument(newest.Path).Occurrences {
		if occurrence.Role == document.RoleRefers {
			continue
		}

		// None is written in another at depth 0, which is what a holder that is not there gives.
		depth := 0
		if holderDepth, ok := depths[occurrence.Holder]; ok {
			depth = holderDepth + 1
		}
		depths[occurrence.Position] = depth
		lines = append(lines, fmt.Sprintf("%sline %d: %s %s", strings.Repeat("  ", depth), occurrence.Site.Range.StartLine,
			occurrence.Database, occurrence.Key))
	}
	if len(lines) == 0 {
		return fmt.Sprintf("%s defines nothing the game keeps by a key.", newest.Path), nil
	}

	return joinLines(lines, resolveLimit(request.Limit)), nil
}

type findDefinitionsRequest struct {
	findRequest
	Database string `json:"database,omitempty" jsonschema:"the one database to search, such as traits or effects; every one if left out"`
}

// findDefinitions answers find_definitions.
func (s *Service) findDefinitions(request findDefinitionsRequest) (string, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return "", err
	}

	loadOrder := open.LoadOrder
	databases := slices.Sorted(maps.Keys(loadOrder.Schema.Databases))
	if request.Database != "" {
		if err := verifyDatabase(loadOrder, request.Database); err != nil {
			return "", err
		}
		databases = []string{request.Database}
	}

	var keys []askedKey
	for _, database := range databases {
		for _, key := range loadOrder.ListKeys(database, "") {
			keys = append(keys, askedKey{loadOrder: loadOrder, database: database, key: key})
		}
	}

	listTexts := func(asked askedKey) []string { return []string{asked.key} }
	hits := match.List(match.ParseSearch(request.Query), slices.Values(keys), listTexts, nil, len(keys))
	if len(hits) == 0 {
		return "", fmt.Errorf("no definition of the mods or the game has a key that fits %q; try fewer letters of it", request.Query)
	}

	// A trait may stand where a track is asked for, so its key is listed for both databases. One
	// found in its own is not told again for the other.
	isFound := map[askedKey]bool{}
	for _, hit := range hits {
		isFound[hit.Choice] = true
	}
	takenFor := map[string][]string{}
	for key, database := range loadOrder.Schema.Databases {
		takenFor[database.TakenAs] = append(takenFor[database.TakenAs], key)
	}
	hits = slices.DeleteFunc(hits, func(hit match.Hit[askedKey]) bool {
		return slices.ContainsFunc(takenFor[hit.Choice.database], func(database string) bool {
			return isFound[askedKey{loadOrder: loadOrder, database: database, key: hit.Choice.key}]
		})
	})

	limit := resolveLimit(request.Limit)
	lines := make([]string, len(hits))
	for position, hit := range hits[:min(limit, len(hits))] {
		definition, _ := hit.Choice.lookup() // ListKeys gave the key
		lines[position] = hit.Choice.database + " " + hit.Choice.key
		if definition.Title != "" {
			lines[position] += fmt.Sprintf(", %q", definition.Title)
		}
		if len(definition.Copies) > 0 {
			lines[position] += ": " + describeSite(definition.Copies[0].Site)
		}
	}

	return joinLines(lines, limit), nil
}

type checksRequest struct{}

// listChecks answers list_checks.
func (s *Service) listChecks(checksRequest) (string, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return "", err
	}

	checks := open.LoadOrder.Schema.Checks
	lines := make([]string, 0, len(checks))
	for _, severity := range open.LoadOrder.Schema.Severities {
		for _, id := range slices.Sorted(maps.Keys(checks)) {
			if check := checks[id]; check.Severity == severity.Key {
				lines = append(lines, fmt.Sprintf("%s (%s): %s %s", id, severity.Key, check.Description, check.Advice))
			}
		}
	}

	return strings.Join(lines, "\n"), nil
}

// An askedKey is the key of a definition an agent asks for, with the load order it is asked in.
type askedKey struct {
	loadOrder     *loadorder.LoadOrder
	database, key string

	// path is the file it is written in, and "" where the agent named none.
	path string
}

// findAsked returns the key a request names.
func (s *Service) findAsked(request definitionRequest) (askedKey, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return askedKey{}, err
	}

	asked := askedKey{loadOrder: open.LoadOrder, database: request.Database, key: request.Key}
	if request.Path != "" {
		newest, err := s.readNewest(request.Path, "")
		if err != nil {
			return askedKey{}, err
		}
		asked.loadOrder, asked.path = newest.loadOrder, newest.Path
	}

	if request.Key != "" {
		return asked, verifyDatabase(asked.loadOrder, request.Database)
	}
	if asked.path == "" || request.Line < 1 || request.Column < 1 {
		return askedKey{}, errors.New("give a path with a line and a column, or a database and a key")
	}

	occurrence, ok := asked.loadOrder.FindDocument(asked.path).FindOccurrence(request.Line, request.Column)
	if !ok {
		return askedKey{}, fmt.Errorf("no key of a definition is at line %d, column %d of %s; read_file gives its lines",
			request.Line, request.Column, asked.path)
	}
	asked.database, asked.key = occurrence.Database, occurrence.Key

	return asked, nil
}

// lookup returns the definition the key names, and an error where nothing defines it.
func (a askedKey) lookup() (loadorder.Definition, error) {
	definition, ok := a.loadOrder.Lookup(a.database, a.key, a.path)
	if !ok {
		return loadorder.Definition{}, fmt.Errorf("neither the mods nor the game define %s in %s; find_definitions finds the "+
			"keys there are", a.key, a.database)
	}

	return definition, nil
}

func verifyDatabase(loadOrder *loadorder.LoadOrder, database string) error {
	if loadOrder.Schema.Databases[database] == nil && database != schema.ValueLocalization {
		return fmt.Errorf("the game has no database %q; read_guide with the topic workspace lists them", database)
	}

	return nil
}
