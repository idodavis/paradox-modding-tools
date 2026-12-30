package schema

import (
	"bytes"
	"embed"
	"encoding/gob"
)

//go:embed shipped/*.gob
var shipped embed.FS

// LoadShipped returns the embedded dump backup for gameID, or false if none is shipped or
// decoding fails.
func LoadShipped(gameID string) (*Dumps, bool) {
	data, err := shipped.ReadFile("shipped/" + gameID + ".gob")
	if err != nil {
		return nil, false
	}

	dumps := &Dumps{}
	if err := gob.NewDecoder(bytes.NewReader(data)).Decode(dumps); err != nil {
		return nil, false
	}

	return dumps, true
}
