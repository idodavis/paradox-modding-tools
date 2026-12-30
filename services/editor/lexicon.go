package editor

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/lang"
	"paradox-modding-tools/internal/patch"
	"paradox-modding-tools/internal/schema"
	"paradox-modding-tools/services/workspace"
)

// LexiconRow is one dump-declared or scripted symbol row in the script lexicon.
type LexiconRow struct {
	Database    string        `json:"database"`
	Key         string        `json:"key"`
	Description string        `json:"description"`
	Example     string        `json:"example"`
	Scopes      []string      `json:"scopes,omitempty"`
	Target      string        `json:"target,omitempty"`
	Status      schema.Status `json:"status"`
	Version     string        `json:"version"`
	Defined     *Site         `json:"defined,omitempty"`
}

const beforeAllVersions = "0"

// ListLexiconDatabases returns the lexicon's database tabs resolved for the open workspace's game.
func (s *Service) ListLexiconDatabases() []LexiconDatabase {
	tabs := slices.Clone(lexiconDatabases)
	if ws, err := s.Workspace.OpenWorkspace(); err == nil {
		for position, tab := range tabs {
			tabs[position] = tab.resolve(ws.Schema)
		}
	}

	return tabs
}

// BuildLexicon returns the rows of a lexicon database tab sorted by key, optionally narrowed to
// changes in (start, end].
func (s *Service) BuildLexicon(id, start, end string) ([]LexiconRow, error) {
	ws, lexDB, err := s.loadLexiconDatabase(id)
	if err != nil {
		return nil, err
	}

	rows := listLexiconRows(ws, lexDB)
	if start != "" {
		rows = listChangedLexiconRows(rows, lexDB, ws.Patches.ListRange(start, end))
	}

	slices.SortFunc(rows, func(first, second LexiconRow) int {
		return cmp.Or(
			strings.Compare(strings.ToLower(first.Key), strings.ToLower(second.Key)),
			strings.Compare(first.Key, second.Key),
		)
	})

	return rows, nil
}

// DescribeLexiconKey returns the HoverCard of one lexicon key with its patch history and mod
// references.
func (s *Service) DescribeLexiconKey(id, key string) (HoverCard, error) {
	ws, lexDB, err := s.loadLexiconDatabase(id)
	if err != nil {
		return HoverCard{}, err
	}

	hoverCard := HoverCard{Title: key, Stale: ws.Schema.Dumps.Stale}
	if lexDB.Database == lang.DataFunctionsDatabase {
		typeName, functionName, _ := strings.Cut(key, ".")
		if fn, ok := ws.Schema.DataTypes[typeName].Functions[functionName]; ok {
			describeFunctionFacts(&hoverCard, fn)
		}
	} else if sym := ws.Schema.LookupSymbol(lexDB.Database, key); sym != nil {
		describeSymbolFacts(&hoverCard, lexDB, sym)
		if slices.Contains(lang.SymbolDatabases, lexDB.Database) && sym.Target != "" {
			hoverCard.add(rowTarget, lang.WithArticle(lang.ToPhrase(sym.Target)))
		}
	}

	lastDescription := ""
	allPatches := ws.Patches.ListRange(beforeAllVersions, ws.Schema.Version)
	for version, change := range allPatches.Changes(lexDB.Database) {
		if change.Key == key {
			hoverCard.History = append(hoverCard.History, HoverCardRow{
				Label: version,
				Text:  describePatchChange(change),
			})
			lastDescription = change.Description
		}
	}

	switch {
	case hoverCard.Kind == "" && len(hoverCard.History) == 0:
		return HoverCard{}, fmt.Errorf("%q is not a key of the %s lexicon", key, lexDB.ID)

	case hoverCard.Kind == "":
		hoverCard.Kind = lang.ToPhrase(lexDB.ID)
		hoverCard.Description = lastDescription
	}

	if lexDB.Database != "" {
		refs := listOwnReferences(ws, lexDB.Database, key)
		hoverCard.Sites = ResolveSites(ws, ws.Index, refs, nil)
	}

	return hoverCard, nil
}

func describePatchChange(change schema.KeyChange) string {
	switch change.Status {
	case schema.StatusAdded:
		return "Added."

	case schema.StatusRemoved:
		return "Removed."
	}

	return "Changed: " + strings.Join(change.Differences, ", ") + "."
}

func (s *Service) loadLexiconDatabase(id string) (*workspace.Workspace, LexiconDatabase, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, LexiconDatabase{}, err
	}

	position := slices.IndexFunc(lexiconDatabases, func(tab LexiconDatabase) bool {
		return tab.ID == id || tab.Database == id
	})
	if position < 0 {
		return nil, LexiconDatabase{}, fmt.Errorf("%q is not a lexicon database", id)
	}

	return ws, lexiconDatabases[position].resolve(ws.Schema), nil
}

func (d LexiconDatabase) resolve(language *lang.Schema) LexiconDatabase {
	if d.OnActions {
		d.Database = language.OnActions
	}

	return d
}

func listLexiconRows(ws *workspace.Workspace, lexDB LexiconDatabase) []LexiconRow {
	var rows []LexiconRow
	if lexDB.Database == lang.DataFunctionsDatabase {
		for _, dataType := range ws.Schema.DataTypes {
			for _, fn := range dataType.Functions {
				rows = append(rows, LexiconRow{
					Database:    lexDB.ID,
					Key:         dataType.Name + "." + fn.Name,
					Description: fn.Description,
					Target:      lang.ReturnType(fn),
				})
			}
		}

		return rows
	}

	for _, key := range ws.Schema.ListKeys(lexDB.Database) {
		sym := ws.Schema.LookupSymbol(lexDB.Database, key)
		if sym == nil {
			continue
		}

		rows = append(rows, LexiconRow{
			Database:    lexDB.ID,
			Key:         key,
			Description: sym.Description,
			Example:     sym.Example,
			Scopes:      sym.Scopes,
			Target:      sym.Target,
		})
	}

	if lexDB.Database == "" {
		return rows
	}

	return slices.Concat(rows, listScriptedLexiconRows(ws, lexDB))
}

func listScriptedLexiconRows(ws *workspace.Workspace, lexDB LexiconDatabase) []LexiconRow {
	var rows []LexiconRow
	for _, called := range ws.Schema.CallableDatabases {
		owner := ws.Schema.Databases[called]
		if callableDumpDatabase(owner) != lexDB.Database {
			continue
		}

		for _, winner := range ws.Index.ListKept(ws.Schema, called) {
			rows = append(
				rows,
				makeScriptedLexiconRow(ws, lexDB.ID, ws.Index.ToReference(winner.Site), winner.Site),
			)
		}
	}

	return rows
}

func makeScriptedLexiconRow(
	ws *workspace.Workspace,
	lexID string,
	reference lang.Reference,
	kept index.Site,
) LexiconRow {
	example := ""
	if tree, statement, err := ws.FindStatement(kept); err == nil {
		var parameters []string
		for _, key := range listDeclared(lang.ListParameters(tree, statement)) {
			parameters = append(parameters, key+" = …")
		}

		if len(parameters) > 0 {
			example = reference.Name + " = { " + strings.Join(parameters, " ") + " }"
		}
	}

	defined := ToSite(ws, ws.Index, kept)

	return LexiconRow{
		Database: lexID,
		Key:      reference.Name,
		Example:  example,
		Defined:  &defined,
	}
}

func listChangedLexiconRows(
	rows []LexiconRow,
	lexDB LexiconDatabase,
	patches patch.Patches,
) []LexiconRow {
	latest := map[string]LexiconRow{}
	for version, change := range patches.Changes(lexDB.Database) {
		latest[change.Key] = LexiconRow{
			Database:    lexDB.ID,
			Key:         change.Key,
			Description: change.Description,
			Status:      change.Status,
			Version:     version,
		}
	}

	var changed []LexiconRow
	for _, row := range rows {
		if change, ok := latest[row.Key]; ok {
			row.Status, row.Version = change.Status, change.Version
			changed = append(changed, row)
			delete(latest, row.Key)
		}
	}

	return slices.AppendSeq(changed, maps.Values(latest))
}

func listOwnReferences(ws *workspace.Workspace, database, key string) []index.Site {
	refs := slices.Clone(ws.Index.ListReferencesTo(ws.Schema, database, key))

	return slices.DeleteFunc(refs, func(site index.Site) bool {
		return ws.Index.File(site).Origin == files.OriginVanilla
	})
}
