// Package facts holds what PMT knows of the games by hand, as YAML: a file for each game, named for
// the game's ID, and shared.yaml for what the three share. It holds no logic and imports nothing of
// the app. Each package decodes the part of a file it owns: install the game, under the key game,
// and schema the databases and fields, under the key schema.
package facts

import "embed"

// Files holds the YAML files as they were when the app was built.
//
//go:embed *.yaml
var Files embed.FS
