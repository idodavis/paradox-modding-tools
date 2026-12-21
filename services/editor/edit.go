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

// Format returns the edit that lays a script or GUI file's text out evenly, in the file's own
// indentation, and in the setting's where no line of it is indented. It returns an error for a
// file that is not script and for one with a reading error, whose blocks PMT cannot tell.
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
		if kept := readSetting[indent](s.config.Config(), open, app.IndentSetting); kept.With == "spaces" {
			indentation = strings.Repeat(" ", kept.Size)
		}
	}

	edits, err := tree.Edit(jomini.EditRequest{Act: jomini.Format, Indentation: indentation})
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	return loadorder.FileEdit{
		Label: "Format " + name, Parts: []loadorder.EditPart{{Work: loadorder.WorkEdit, Path: path, Edits: edits}},
	}, nil
}

// Rename returns the edit that gives a definition another key, in every file of the user's own
// mods that defines it, refers to it or writes a word it makes. The definition and askedFrom are as
// ListReferences takes them. It returns an error for an empty key, and where a Caret's CanRename is
// false of the definition.
func (s *Service) Rename(database, definitionKey, askedFrom, newKey string) (loadorder.FileEdit, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return loadorder.FileEdit{}, err
	}

	return open.LoadOrder.BuildRename(database, definitionKey, askedFrom, newKey)
}

// Override returns the edit that copies a definition into a mod of the user's own so that the game
// uses the copy, with the caret at the copy. copied is a Caret's Override. It returns an error
// where the mod defines the key already, and where no file name makes the copy win.
func (s *Service) Override(copied document.Occurrence, modID string) (loadorder.Fix, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return loadorder.Fix{}, err
	}

	return open.LoadOrder.BuildOverride(copied, modID)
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

	for statement := int32(1); int(statement) < len(tree.Statements); statement++ {
		written := tree.Statements[statement].ResolveValueSpan()
		if jomini.ToRange(tree.Text, tree.Lines, written) != at {
			continue
		}

		block, _ := tree.ToColorBlock(statement)
		if recolored, ok := block.Recolor(color); ok {
			return recolored.ToText(), nil
		}
	}

	return "", nil
}
