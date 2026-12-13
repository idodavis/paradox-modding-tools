package build

import (
	"bytes"
	"embed"
	"encoding/gob"
	"slices"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/game"
)

// shipped.go holds the backup of each game's dumps that PMT ships, read where an install's own dump
// files are missing.

// shipped holds each game's backup as gen wrote it: what the dumps declare, as gob.
//
//go:embed shipped/*.gob
var shipped embed.FS

// ReadShipped returns the backup of a game's dumps. It returns false where PMT ships none for the
// game, or it cannot be decoded.
func ReadShipped(id game.ID) (*Dumps, bool) {
	content, err := shipped.ReadFile("shipped/" + string(id) + ".gob")
	if err != nil {
		return nil, false
	}

	dumps := &Dumps{}
	if err := gob.NewDecoder(bytes.NewReader(content)).Decode(dumps); err != nil {
		return nil, false
	}

	return dumps, true
}

// WriteShipped writes dumps to a file as a game's backup. A definition's path and line and the
// folders read are this machine's, so the backup carries none of them.
func WriteShipped(path string, dumps Dumps) error {
	dumps.Folders = nil
	dumps.Definitions = slices.Clone(dumps.Definitions)
	for position := range dumps.Definitions {
		dumps.Definitions[position].Path, dumps.Definitions[position].Line = "", 0
	}

	var content bytes.Buffer
	if err := gob.NewEncoder(&content).Encode(dumps); err != nil {
		return err
	}

	return files.WriteContent(path, content.Bytes())
}
