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
	"sync"
	"weak"

	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/jomini"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/services/workspace"
)

// Service answers editor questions over the open workspace and caches judged file diagnostics.
type Service struct {
	Workspace *workspace.Service

	mu     sync.Mutex
	index  weak.Pointer[index.Index] // held weakly, so that a closed workspace is let go
	order  *workspace.Mod            // the first mod of the load order the files were judged in
	judged map[string]judgedFile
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

func locateSite(ws *workspace.Workspace, modIndex *index.Index, handle index.Site) workspace.Site {
	site := workspace.ToSite(ws, modIndex, handle)
	span := modIndex.Occurrence(handle).Span
	if source, err := ws.LoadSource(site.Place.Path); err == nil && span.End <= len(source) {
		site = workspace.LocateSpan(site.Place, source, jomini.NewLines(source), span)
	}

	return site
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
