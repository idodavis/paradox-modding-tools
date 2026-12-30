package editor

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/engine/patch"
	"paradox-modding-tools/internal/engine/schema"
	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/services/workspace"
)

// LexiconDatabase is one database tab of the script lexicon.
type LexiconDatabase struct {
	ID        lang.SymbolKind `json:"id"`
	Label     string          `json:"label"`
	Database  string          `json:"database"`
	OnActions bool            `json:"-"`
}

var lexiconDatabases = []LexiconDatabase{
	{ID: lang.SymbolEffect, Database: lang.EffectsDatabase},
	{ID: lang.SymbolTrigger, Database: lang.TriggersDatabase},
	{ID: lang.SymbolEventTarget, Database: lang.EventTargetsDatabase},
	{ID: lang.SymbolScopeType, Database: lang.ScopeTypesDatabase},
	{ID: lang.SymbolModifier, Database: lang.ModifiersDatabase},
	{ID: lang.SymbolOnAction, OnActions: true},
	{ID: lang.SymbolDataFunction, Database: lang.DataFunctionsDatabase},
}

// LexiconRow is one dump-declared or scripted symbol row in the script lexicon.
type LexiconRow struct {
	Database    string          `json:"database"`
	Kind        lang.SymbolKind `json:"kind"`
	Key         string          `json:"key"`
	Description string          `json:"description"`
	Example     string          `json:"example"`
	Scopes      []string        `json:"scopes,omitempty"`
	Target      string          `json:"target,omitempty"`
	Status      schema.Status   `json:"status"`
	Version     string          `json:"version"`
	Defined     *workspace.Site `json:"defined,omitempty"`
}

const beforeAllVersions = "0"

// ListLexiconDatabases returns the lexicon's database tabs resolved for the open workspace's game.
func (s *Service) ListLexiconDatabases() []LexiconDatabase {
	tabs := slices.Clone(lexiconDatabases)
	var language *lang.Schema
	if ws, err := s.Workspace.OpenWorkspace(); err == nil {
		language = ws.Schema
	}

	for position, tab := range tabs {
		if language != nil {
			tab = tab.resolve(language)
		}

		tab.Label = lang.TitleWord(lang.TermPlural(string(tab.ID)))
		tabs[position] = tab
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
		describeSymbolFacts(&hoverCard, ws.Schema, lexDB, sym)
		if slices.Contains(lang.SymbolDatabases, lexDB.Database) && sym.Target != "" {
			hoverCard.add(factTarget, lang.WithArticle(lang.ToPhrase(sym.Target)))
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
		hoverCard.Kind = lang.TermLabel(string(lexDB.ID))
		hoverCard.Description = lastDescription
	}

	if lexDB.Database != "" {
		refs := listOwnReferences(ws, lexDB.Database, key)
		hoverCard.Sites = workspace.ResolveSites(ws, ws.Index, refs, nil)
	}

	return hoverCard, nil
}

func describePatchChange(change schema.KeyChange) string {
	row, _ := facts.LookupLabel("difference." + string(change.Status))
	if change.Status != schema.StatusChanged {
		return row.Label
	}

	return row.Label + ": " + strings.Join(change.Differences, ", ") + "."
}

func (s *Service) loadLexiconDatabase(id string) (*workspace.Workspace, LexiconDatabase, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, LexiconDatabase{}, err
	}

	position := slices.IndexFunc(lexiconDatabases, func(tab LexiconDatabase) bool {
		resolved := tab.resolve(ws.Schema)

		return string(resolved.ID) == id || resolved.Database == id
	})
	if position < 0 {
		return nil, LexiconDatabase{}, fmt.Errorf("%q is not a lexicon database", id)
	}

	resolved := lexiconDatabases[position].resolve(ws.Schema)
	resolved.Label = lang.TitleWord(lang.TermPlural(string(resolved.ID)))

	return ws, resolved, nil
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
					Database:    lexDB.Database,
					Kind:        lexDB.ID,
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
			Database:    lexDB.Database,
			Kind:        lexDB.ID,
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
				makeScriptedLexiconRow(ws, lexDB, ws.Index.ToReference(winner.Site), winner.Site),
			)
		}
	}

	return rows
}

func makeScriptedLexiconRow(
	ws *workspace.Workspace,
	lexDB LexiconDatabase,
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

	defined := workspace.ToSite(ws, ws.Index, kept)

	return LexiconRow{
		Database: lexDB.Database,
		Kind:     lexDB.ID,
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
			Database:    lexDB.Database,
			Kind:        lexDB.ID,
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
		return ws.Index.File(site).Origin == game.OriginVanilla
	})
}
