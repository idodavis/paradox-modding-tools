package editor

import (
	"fmt"
	"path/filepath"
	"strings"

	"paradox-modding-tools/internal/document"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loadorder"
	"paradox-modding-tools/services/app"
)

// An indent is what the setting app.IndentSetting keeps: what a level is indented with, tabs or
// spaces, and how many spaces.
type indent struct {
	With string `json:"with"`
	Size int    `json:"size"`
}

// Format lays a script or GUI file's text out evenly, in the file's own indentation, and in the
// setting's where no line of it is indented, and returns the edit that undoes it. It returns an
// error for a file that is not script and for one with a reading error, whose blocks PMT cannot
// tell.
func (s *Service) Format(path string) (loadorder.FileEdit, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	name := filepath.Base(path)
	tree := open.LoadOrder.FindDocument(path).Tree
	switch {
	case tree == nil:
		return loadorder.FileEdit{}, fmt.Errorf("%s is not script, so PMT does not format it", name)
	case len(tree.Errors) > 0:
		return loadorder.FileEdit{}, fmt.Errorf("%s has a reading error, so PMT cannot tell its blocks to format it", name)
	}

	indentation := tree.Indentation()
	if indentation == "" {
		indentation = "\t"
		if kept := app.ReadWorkspaceSetting[indent](s.config.Config(), open.ID, app.IndentSetting); kept.With == "spaces" {
			indentation = strings.Repeat(" ", kept.Size)
		}
	}

	edits, err := tree.Edit(jomini.EditRequest{Act: jomini.Format, Indentation: indentation})
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	return s.workspace.ApplyEdit(loadorder.FileEdit{
		Label: "Format " + name, Parts: []loadorder.EditPart{{Work: loadorder.WorkEdit, Path: path, Edits: edits}},
	})
}

// Rename gives a definition another key, in every file of the user's own mods that defines it,
// refers to it or writes a word it makes, and returns the edit that undoes it. The definition and
// askedFrom are as ListReferences takes them. It returns an error for an empty key, and where a
// Caret's CanRename is false of the definition.
func (s *Service) Rename(database, definitionKey, askedFrom, newKey string) (loadorder.FileEdit, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	return s.apply(open.LoadOrder.BuildRename(database, definitionKey, askedFrom, newKey))
}

// Override copies a definition into a mod of the user's own so that the game uses the copy, and
// returns where the copy is. copied is a Caret's Override. It returns an error where the mod
// defines the key already, and where no file name makes the copy win.
func (s *Service) Override(copied document.Occurrence, modID string) (document.Site, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return document.Site{}, err
	}

	fix, err := open.LoadOrder.BuildOverride(copied, modID)
	if err != nil {
		return document.Site{}, err
	}
	if _, err := s.workspace.ApplyEdit(fix.FileEdit); err != nil {
		return document.Site{}, err
	}

	return fix.Caret, nil
}

// Define returns a new definition of a database in a mod of the user's own as the New dialog
// shows it while its fields are typed: its key, the fields it may start with, the lines and the
// localizations it adds and where, and the fix that writes it or why it cannot be written. It
// returns an error where the open workspace has no such database or no such mod of the user's.
func (s *Service) Define(options loadorder.NewDefinitionOptions) (loadorder.NewDefinition, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return loadorder.NewDefinition{}, err
	}

	return open.LoadOrder.BuildDefinition(options)
}

// Recolor returns the text that writes a color in place of the color block at a range of a file,
// as ListColors told it, in the form the block has: its tag, its scale, and an alpha only where it
// has one. It returns "" where no color block stands there by now.
func (s *Service) Recolor(path string, at jomini.Range, color jomini.Color) (string, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return "", err
	}

	tree := open.LoadOrder.FindDocument(path).Tree
	if tree == nil {
		return "", nil
	}

	statement := tree.LocateStatement(jomini.ToOffset(tree.Text, tree.Lines, at.StartLine, at.StartColumn))
	written := tree.Statements[statement].ResolveValueSpan()
	if statement == 0 || jomini.ToRange(tree.Text, tree.Lines, written) != at {
		return "", nil
	}

	block, _ := tree.ToColorBlock(statement)
	recolored, ok := block.Recolor(color)
	if !ok {
		return "", nil
	}

	return recolored.ToText(), nil
}

// apply makes an edit the LoadOrder built, as the user's own, and returns the edit that undoes it.
// It returns the error the edit was built with, where it was.
func (s *Service) apply(edit loadorder.FileEdit, err error) (loadorder.FileEdit, error) {
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	return s.workspace.ApplyEdit(edit)
}
