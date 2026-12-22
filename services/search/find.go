package search

import (
	"cmp"
	"slices"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loadorder"
	"paradox-modding-tools/internal/match"
	"paradox-modding-tools/services/workspace"
)

// DefinitionHits are what a typed text finds among the load order's definitions and localization
// keys, the best first. A hit's ranges are its title's, then its key's.
type DefinitionHits struct {
	Definitions []match.Hit[loadorder.Definition] `json:"definitions"`

	// Texts are the localization keys, each with its text as its Title and, as its TextOf, the
	// definition whose title or description the text is.
	Texts []match.Hit[loadorder.Definition] `json:"texts"`
}

// SearchDefinitions returns up to a limit of the definitions that fit what was typed by their key
// or their title, and as many of the localization keys that fit by their key or their text.
// Nothing typed finds nothing.
func (s *Service) SearchDefinitions(typed string, limit int) (DefinitionHits, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil || strings.TrimSpace(typed) == "" {
		return DefinitionHits{}, err
	}

	definitions, texts := open.LoadOrder.Find(match.ParseSearch(typed), limit)

	return DefinitionHits{Definitions: definitions, Texts: texts}, nil
}

// ListReferenceHits returns the files that refer to a definition, each with a hit at each of its
// references, in the order of the load order: what the Search view lists in place of a search's
// hits. askedFrom is the path of the file the key is written in, whose own definitions stand
// before every other, and "" for none.
func (s *Service) ListReferenceHits(database, definitionKey, askedFrom string) ([]FileHits, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return nil, err
	}

	mounts := open.LoadOrder.Mounts
	var found []FileHits
	var text files.Text
	var lines jomini.Lines
	for _, reference := range open.LoadOrder.ListReferences(database, definitionKey, askedFrom) {
		path := reference.Site.Path
		if last := len(found) - 1; last < 0 || found[last].Path != path {
			position, ok := mounts.FindFile(path)
			if !ok {
				continue
			}

			// A file that is gone has no text, and the span below is then outside it.
			text, _ = open.ReadNewestText(path)
			lines = jomini.NewLines(text.Text)
			found = append(found, FileHits{File: mounts.Files[position]})
		}

		span := jomini.ToSpan(text.Text, lines, reference.Site.Range)
		if last := &found[len(found)-1]; span.End <= len(text.Text) {
			last.Hits = append(last.Hits, makeHit(text.Text, lines, span))
		}
	}

	return found, nil
}

// SearchFiles returns up to a limit of the files of the given origins whose relative path fits
// what was typed, the best first, and of two that fit alike the one of the mod that loads later,
// so a mod's before the game's and the agent folder's last. A hit's ranges are its relative
// path's. A folder given keeps it to the files below that folder, and "" to none.
func (s *Service) SearchFiles(typed string, origins []string, folder string, limit int) ([]match.Hit[files.File], error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return nil, err
	}

	search := match.ParseSearch(typed)
	fits := func(file files.File) bool {
		return slices.Contains(origins, file.Origin) && (folder == "" || files.IsUnder(folder, file.Path))
	}
	found := open.LoadOrder.Mounts.SearchFiles(search, fits, limit)
	if !slices.Contains(origins, workspace.OriginAgentFolder) {
		return found, nil
	}

	// An agent folder that is not made yet has no files.
	agentMounts, err := files.Mount([]files.Root{open.AgentRoot()})
	if err != nil {
		return found, nil
	}

	found = append(found, agentMounts.SearchFiles(search, fits, limit)...)
	slices.SortStableFunc(found, func(hit, other match.Hit[files.File]) int { return cmp.Compare(other.Fit, hit.Fit) })

	return found[:min(len(found), limit)], nil
}
