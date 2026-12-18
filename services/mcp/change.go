package mcp

import (
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loadorder"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/services/workspace"
)

type editRequest struct {
	Path  string `json:"path,omitempty" jsonschema:"the file's absolute path"`
	Key   string `json:"key,omitempty" jsonschema:"the key of the definition or the localization, as list_definitions gives it"`
	Text  string `json:"text,omitempty" jsonschema:"its new text whole, from its key, or the word before that as in template x { }, to its closing brace or quote; left out, it is taken out of the file"`
	Token string `json:"token,omitempty" jsonschema:"the token of the change to make, with which the rest is left out"`
}

// applyEdit answers apply_edit.
func (s *Service) applyEdit(request editRequest) (string, error) {
	if request.Token != "" {
		return s.makeEdit(request.Token)
	}

	newest, err := s.readNewest(request.Path, "")
	if err != nil {
		return "", err
	}

	spans := findWritten(newest, request.Key)
	if len(spans) != 1 {
		return "", fmt.Errorf("%s has %d definitions with the key %q, and this takes one; list_definitions lists them",
			newest.Path, len(spans), request.Key)
	}

	text := strings.ReplaceAll(strings.TrimSpace(request.Text), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\n", newest.text.LineEnding)
	label, span := "Replace "+request.Key, spans[0]
	if text == "" {
		label = "Remove " + request.Key
		span = jomini.ToWholeLines(newest.text.Text, jomini.NewLines(newest.text.Text), span)
	}

	return s.offerEdit(loadorder.FileEdit{Label: label, Parts: []loadorder.EditPart{{
		Work: loadorder.WorkEdit, Path: newest.Path, Edits: jomini.Edits{
			Hash: jomini.HashText(newest.text.Text), Edits: []jomini.Edit{{Span: span, Text: text}},
		},
	}}})
}

// findWritten returns where a file writes the definitions of a key, or its localizations, each from
// its key to its end, and from the lead before its key where one says what is defined.
func findWritten(newest newestFile, key string) []jomini.Span {
	var spans []jomini.Span
	if newest.Format == files.FormatLocalization {
		_, localizations, _ := loc.Parse(newest.text.Text, newest.RelativePath)
		for _, localization := range localizations {
			if localization.Key == key {
				spans = append(spans, localization.Span)
			}
		}

		return spans
	}

	tree := jomini.Parse(newest.text.Text)
	var find func(records []document.Record)
	find = func(records []document.Record) {
		for _, record := range records {
			defined := record.Reference
			statement, ok := tree.LookupStatementAt(record.Site.Range)
			if ok && defined != nil && defined.Role == document.RoleDefines && defined.Key == key {
				span := tree.Statements[statement].Span
				if _, ok := newest.loadOrder.Schema.FindLead(tree, statement); ok {
					lead, _ := tree.FindLead(statement) // the schema's is this one
					span.Start = tree.Statements[lead].Span.Start
				}
				spans = append(spans, span)
			}

			find(record.Records)
		}
	}
	find(newest.loadOrder.FindDocument(newest.Path).Records)

	return spans
}

type fixRequest struct {
	Path  string `json:"path,omitempty" jsonschema:"the file's absolute path"`
	Line  int    `json:"line,omitempty" jsonschema:"the line of the problem to fix; left out, every fix the file has is listed"`
	Token string `json:"token,omitempty" jsonschema:"the token of the change to make, with which the rest is left out"`
}

// applyFix answers apply_fix.
func (s *Service) applyFix(request fixRequest) (string, error) {
	if request.Token != "" {
		return s.makeEdit(request.Token)
	}

	newest, err := s.readNewest(request.Path, "")
	if err != nil {
		return "", err
	}

	var lines []string
	for _, finding := range newest.loadOrder.JudgeFile(newest.Path) {
		fix, ok := newest.loadOrder.FindFix(finding)
		if !ok {
			continue
		}

		isAsked := func(site document.Site) bool { return site.Range.StartLine == request.Line && site.Path == newest.Path }
		if slices.ContainsFunc(finding.Sites, isAsked) {
			return s.offerEdit(fix.FileEdit)
		}

		line := fmt.Sprintf("%s The fix: %s.", describeFinding(finding, newest.Path), fix.Label)
		if fix.IsGuess {
			line += " It is a guess at what was meant."
		}
		lines = append(lines, line)
	}

	switch {
	case request.Line > 0:
		return "", fmt.Errorf("PMT has no fix for a problem on line %d of %s; without a line this lists the fixes there are",
			request.Line, newest.Path)
	case len(lines) == 0:
		return fmt.Sprintf("PMT has no fix for a problem of %s.", newest.Path), nil
	}

	return strings.Join(lines, "\n"), nil
}

type missingTextsRequest struct {
	Mod      string `json:"mod,omitempty" jsonschema:"the mod's id, as read_guide gives it with the topic workspace"`
	Language string `json:"language,omitempty" jsonschema:"the language to write, such as french"`
	Token    string `json:"token,omitempty" jsonschema:"the token of the change to make, with which the rest is left out"`
}

// writeMissingTexts answers write_missing_texts.
func (s *Service) writeMissingTexts(request missingTextsRequest) (string, error) {
	if request.Token != "" {
		return s.makeEdit(request.Token)
	}

	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return "", err
	}
	if !slices.ContainsFunc(open.Mods, func(mod workspace.Mod) bool { return mod.ID == request.Mod && !mod.IsExternal }) {
		return "", fmt.Errorf("the user has no mod of their own with the id %q; read_guide with the topic workspace lists "+
			"the mods", request.Mod)
	}

	languages := install.ListLanguages(open.LoadOrder.Game, open.Install.Folder)
	if !slices.Contains(languages, loc.Language(request.Language)) {
		return "", fmt.Errorf("the game has no language %q; it has %v", request.Language, languages)
	}

	edit, err := open.LoadOrder.BuildMissingTexts(request.Mod, loc.Language(request.Language))
	if err != nil {
		return "", err
	}
	if len(edit.Parts) == 0 {
		return fmt.Sprintf("The mod lacks no key in the language %s.", request.Language), nil
	}

	return s.offerEdit(edit)
}

// An offeredEdit is an edit an agent was told of and has not made.
type offeredEdit struct {
	token string
	edit  loadorder.FileEdit
}

// offerEdit returns what an edit would change, with the token that makes it. Those offered last are
// held, and an older one has to be asked for again.
func (s *Service) offerEdit(edit loadorder.FileEdit) (string, error) {
	const limit = 50

	if err := s.verifyEdit(edit); err != nil {
		return "", err
	}
	described, err := s.describeEdit(edit)
	if err != nil {
		return "", err
	}

	offered := offeredEdit{token: rand.Text(), edit: edit}
	s.mu.Lock()
	s.offered = append(s.offered, offered)
	s.offered = slices.Clone(s.offered[max(len(s.offered)-limit, 0):])
	s.mu.Unlock()

	return fmt.Sprintf("%s\n\nNothing has changed yet. To make this change, call the tool again with the token %s.",
		described, offered.token), nil
}

// makeEdit makes the edit offered with a token, once, and returns what it changed.
func (s *Service) makeEdit(token string) (string, error) {
	s.mu.Lock()
	position := slices.IndexFunc(s.offered, func(offered offeredEdit) bool { return offered.token == token })
	if position < 0 {
		s.mu.Unlock()

		return "", errors.New("no change waits for this token, which makes it once; call the tool without a token for a new one")
	}
	edit := s.offered[position].edit
	s.offered = slices.Delete(s.offered, position, position+1)
	s.mu.Unlock()

	if err := s.verifyEdit(edit); err != nil {
		return "", err
	}
	if _, err := s.workspace.ApplyAgentEdit(edit); err != nil {
		return "", fmt.Errorf("%w; call the tool without a token to see the change as it would be now", err)
	}

	paths := make([]string, len(edit.Parts))
	for position, editPart := range edit.Parts {
		paths[position] = editPart.Path
	}

	return "Changed " + strings.Join(paths, ", "), nil
}

// verifyEdit returns an error where an edit changes a file that may not be changed, or one with
// text the user has not saved.
func (s *Service) verifyEdit(edit loadorder.FileEdit) error {
	for _, editPart := range edit.Parts {
		if err := s.workspace.VerifyWritable(editPart.Path); err != nil {
			return err
		}
		if s.isUnsaved(editPart.Path) {
			return fmt.Errorf("%s has changes the user has not saved; ask them to save or discard them first", editPart.Path)
		}
	}

	return nil
}

// describeEdit returns the lines an edit takes out of each file and those it adds. The tools offer
// edits that change a text or make a file.
func (s *Service) describeEdit(edit loadorder.FileEdit) (string, error) {
	// The missing localization of a large mod is thousands of lines.
	const limit = 200

	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return "", err
	}

	lines := []string{edit.Label + ":"}
	for _, editPart := range edit.Parts {
		var before, after string
		if editPart.Work == loadorder.WorkCreate {
			after = editPart.Text.Text
		} else {
			text, err := open.ReadNewestText(editPart.Path)
			if err != nil {
				return "", err
			}
			before = text.Text
			if after, err = editPart.Edits.Apply(before); err != nil {
				return "", err
			}
		}

		for _, hunk := range files.ListHunks(before, after) {
			lines = append(lines, fmt.Sprintf("%s, line %d", editPart.Path, hunk.BeforeLine))
			for _, removed := range hunk.Removed {
				lines = append(lines, "- "+strings.TrimRight(removed, "\r\n"))
			}
			for _, added := range hunk.Added {
				lines = append(lines, "+ "+strings.TrimRight(added, "\r\n"))
			}
		}
	}
	if len(lines) > limit {
		lines = append(lines[:limit], fmt.Sprintf("and %d lines more", len(lines)-limit))
	}

	return strings.Join(lines, "\n"), nil
}
