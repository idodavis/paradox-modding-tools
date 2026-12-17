// Package facts holds what PMT knows of the games by hand, as YAML: a file for each game, named for
// the game's ID, shared.yaml for what the three share, and pmt.yaml for what PMT says of its own
// work. It imports nothing of the app. Each package decodes the sections it owns: install the game,
// under the key game, schema the databases and fields, under schema, and the service visual how a
// coat of arms is drawn, under coats, and the formats of a DDS, under dds_formats.
package facts

import (
	"embed"
	"fmt"

	"go.yaml.in/yaml/v4"
)

// Files holds the YAML files as they were when the app was built.
//
//go:embed *.yaml
var Files embed.FS

// Decode decodes files of facts into one struct, each over the ones before it. The struct has a
// field for every section of the files, a yaml.Node for one that another package owns. It returns
// an error for a file that is not YAML and for a key the struct does not name.
func Decode(sections any, names ...string) error {
	for _, name := range names {
		content, err := Files.ReadFile(name)
		if err != nil {
			return err
		}

		if err := yaml.Load(content, sections, yaml.WithKnownFields()); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}

	return nil
}
