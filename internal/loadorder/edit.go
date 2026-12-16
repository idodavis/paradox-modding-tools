package loadorder

import (
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
)

// A FileEdit is one act of the user on any number of files.
type FileEdit struct {
	// Label is what the act is called where it can be undone.
	Label string     `json:"label"`
	Parts []EditPart `json:"parts"`
}

// An EditPart is what a FileEdit does to one file or folder.
type EditPart struct {
	Work EditWork `json:"work"`
	Path string   `json:"path"`

	// NewPath is the path WorkMove moves to and WorkCopy copies to.
	NewPath string `json:"newPath"`

	// Edits are the edits of WorkEdit, worked out for the text as it is now.
	Edits jomini.Edits `json:"edits"`

	// Text is the text of WorkCreate, and nil for the one a new file at its path opens with.
	Text *files.Text `json:"text"`
}

// An EditWork is what an EditPart does. None of them writes over a file.
type EditWork string

const (
	// WorkEdit changes a text: an open one, which stays unsaved, and any other on disk.
	WorkEdit EditWork = "edit"

	// WorkCreate makes a file with the folders it goes in.
	WorkCreate EditWork = "create"

	// WorkCreateFolder makes a folder with the folders it goes in.
	WorkCreateFolder EditWork = "createFolder"

	// WorkMove moves or renames a file or a folder.
	WorkMove EditWork = "move"

	// WorkCopy copies a file or a folder, of the game or of an external mod too.
	WorkCopy EditWork = "copy"

	// WorkDelete moves a file or a folder to PMT's trash.
	WorkDelete EditWork = "delete"
)
