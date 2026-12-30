// Package editor is the Code page's language service.
//
// It gives the frontend hover cards ([Service.Hover]), completions ([Service.Complete]),
// diagnostics ([Service.Judge], [Service.SetText], [Service.ListNewDiagnostics]), navigation and
// renaming ([Service.Definition], [Service.References], [Service.PrepareRename], [Service.Rename],
// [Service.ListDocumentSymbols], [Service.FindSymbols]), semantic tokens ([Service.Tokens],
// [Service.ColorText], [Service.ListLegend]), formatting and quick fixes ([Service.Format],
// [Service.DescribeIndentation], [Service.ListFixes], [Service.BuildOverride],
// [Service.DraftFile]), editor details ([Service.ListFolds], [Service.ListHints],
// [Service.ListColorSites], [Service.PresentColor], [Service.Signature]) and the script lexicon
// ([Service.ListLexiconDatabases], [Service.BuildLexicon], [Service.DescribeLexiconKey]).
//
// Every range is in Monaco's form: 1-based lines and UTF-16 columns with an exclusive end. The
// service mutates no files on disk; edits are returned for the caller to apply, and buffer updates
// live on the open workspace. Calls fail when no workspace is open or a requested file cannot be
// read.
package editor

import (
	"cmp"
	"path"
	"strings"
	"sync"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/lang"
	"paradox-modding-tools/services/workspace"
)

// Service answers editor questions over the open workspace and caches judged file diagnostics.
type Service struct {
	Workspace *workspace.Service

	mu     sync.Mutex
	index  *index.Index
	order  *workspace.Mod // the first mod of the load order the files were judged in
	judged map[string]judgedFile
}

// Edit is one change to a file's text in Monaco's range form.
type Edit struct {
	Range jomini.Range `json:"range"`
	Text  string       `json:"text"`
}

// Site is one spot in a file that an answer points at.
type Site struct {
	Place workspace.Place `json:"place"`

	// Line counts from 1. Range and Text stay empty when the answer did not read the file.
	Line  int          `json:"line"`
	Range jomini.Range `json:"range"`
	Text  string       `json:"text,omitempty"`

	// Kept reports whether the game keeps the definition, and Reason why.
	Kept   bool                 `json:"kept"`
	Reason lang.WinnerReasonKey `json:"reason,omitempty"`

	// Label is the winner reason in words, or why the file is hidden.
	Label   string   `json:"label,omitempty"`
	Defines []string `json:"defines,omitempty"`

	// Holder is the enclosing definition key for a nested copy in a database that keeps every copy.
	Holder string `json:"holder,omitempty"`
}

var hidingLabels = map[files.Hiding]string{
	files.HidingShadowed:  "The copy of this file in {mod} replaces it",
	files.HidingDropped:   "A replace_path in {mod} drops this folder",
	files.HidingUnmounted: "The game reads no file in this folder",
}

// ToSite converts an occurrence handle in modIndex into a Site without reading its file.
func ToSite(ws *workspace.Workspace, modIndex *index.Index, site index.Site) Site {
	return Site{
		Place: ws.Locate(modIndex.File(site).Path),
		Line:  int(modIndex.Occurrence(site).Line) + 1,
	}
}

// ResolveSites converts a key's definition occurrences into Sites and resolves whether winner keeps
// each copy and why.
func ResolveSites(
	ws *workspace.Workspace,
	modIndex *index.Index,
	definitions []index.Site,
	winner *index.Winner,
) []Site {
	sites := make([]Site, len(definitions))
	for position, definition := range definitions {
		site := ToSite(ws, modIndex, definition)
		site.Holder = findHolder(ws, modIndex, definition)
		if winner != nil {
			resolved := modIndex.ResolveSite(*winner, definition)
			site.Kept, site.Reason = resolved.Kept, resolved.Reason
		}

		label := cmp.Or(hidingLabels[site.Place.Hiding], lang.LookupWinnerReasonLabel(site.Reason))
		site.Label = strings.ReplaceAll(label, "{mod}", ws.DescribeMod(site.Place.Hider))
		sites[position] = site
	}

	return sites
}

func findHolder(ws *workspace.Workspace, modIndex *index.Index, definition index.Site) string {
	database := ws.Schema.Databases[modIndex.ToReference(definition).Database]
	holder, nested := modIndex.FindDefinition(definition)
	if database == nil || !database.WinnerRule.KeepsEvery() || !nested {
		return ""
	}

	return modIndex.ToReference(holder).Name
}

// LocateSite returns the Site of an occurrence with its name's range and the text of its line.
func LocateSite(ws *workspace.Workspace, modIndex *index.Index, handle index.Site) Site {
	site := ToSite(ws, modIndex, handle)
	span := modIndex.Occurrence(handle).Span
	if source, err := ws.LoadSource(site.Place.Path); err == nil && span.End <= len(source) {
		site = LocateSpan(site.Place, source, jomini.NewLines(source), span)
	}

	return site
}

// LocateSpan returns the Site of span in text with its Monaco range and the text of its line.
func LocateSpan(place workspace.Place, text string, lines jomini.Lines, span jomini.Span) Site {
	line := lines.ToPosition(span.Start).Line
	row := lines.LineSpan(line)

	return Site{
		Place: place,
		Line:  line + 1,
		Range: jomini.ToRange(text, lines, span),
		Text:  text[row.Start:row.End],
	}
}

// ToEdits converts byte-span jomini edits over text into Monaco range edits.
func ToEdits(text string, lines jomini.Lines, edits []jomini.Edit) []Edit {
	converted := make([]Edit, len(edits))
	for position, edit := range edits {
		converted[position] = Edit{
			Range: jomini.ToRange(text, lines, edit.Span),
			Text:  edit.Text,
		}
	}

	return converted
}

// SetText updates the open editor buffer for filePath and returns its diagnostics.
func (s *Service) SetText(filePath, text string) ([]jomini.Diagnostic, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, err
	}

	ws.SetText(filePath, text)

	return s.Judge(filePath)
}

// CloseFile drops filePath's open editor buffer from the workspace.
func (s *Service) CloseFile(filePath string) {
	if ws, err := s.Workspace.OpenWorkspace(); err == nil {
		ws.CloseBuffer(filePath)
	}
}

func (s *Service) loadDocument(filePath string) (*workspace.Workspace, lang.Document, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, lang.Document{}, err
	}

	document, err := ws.WalkDocument(filePath)

	return ws, document, err
}

func (s *Service) loadTree(filePath string) (*workspace.Workspace, *jomini.Tree, error) {
	ws, err := s.Workspace.OpenWorkspace()
	if err != nil {
		return nil, nil, err
	}

	tree, err := ws.LoadTree(filePath)

	return ws, tree, err
}

// DatabaseFolder returns the primary script folder of database, or "" for single-file or dynamic
// databases.
func DatabaseFolder(database *lang.Database) string {
	if database == nil {
		return ""
	}

	for _, src := range database.Rule.Sources {
		if src.Before != "" {
			continue
		}

		for _, pattern := range src.Files {
			folder := trimGlobFolder(pattern)
			if folder != "" {
				return folder
			}
		}
	}

	return ""
}

func trimGlobFolder(pattern string) string {
	clean := strings.Trim(strings.ReplaceAll(pattern, "\\", "/"), "/")
	if clean == "" {
		return ""
	}

	prefix, _, hasStar := strings.Cut(clean, "*")
	if hasStar {
		return strings.TrimSuffix(prefix, "/")
	}

	if path.Ext(clean) != "" {
		return ""
	}

	return clean
}
