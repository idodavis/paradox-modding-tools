package build

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/schema"
)

func TestSchema(t *testing.T) {
	built := buildInstall(t)
	traits := built.Databases["traits"]
	if traits == nil {
		t.Fatalf("Schema() made no database of traits")
	}

	tests := []struct {
		key  string
		want schema.Facts
	}{
		{
			key: "cost",
			want: schema.Facts{
				Value:       docFact(schema.Expected{ValueType: schema.ValueTypeNumber}),
				Description: schema.Fact[string]{Value: "How much the trait costs", Source: schema.SourceDocFiles},
			},
		},
		{
			key:  "icon",
			want: schema.Facts{Value: schema.Fact[schema.Expected]{Value: schema.Expected{ValueType: schema.ValueTypeText}, Source: schema.SourceVanilla}},
		},
	}

	for _, test := range tests {
		field := traits.Field.Children[test.key]
		if field == nil {
			t.Errorf("Schema() made no field %s of the traits", test.key)

			continue
		}

		if diff := cmp.Diff(test.want, field.Facts); diff != "" {
			t.Errorf("Schema() gave the traits' %s (-want +got):\n%s", test.key, diff)
		}
	}
}

func TestSchema_Install(t *testing.T) {
	built := buildInstall(t)

	// What Schema says of the install as a whole: its databases of events and of traits, the doc
	// file that describes the traits, and where the dumps came from.
	type answer struct {
		Events, TraitsDocFile, TraitsDescription string
		Holder                                   schema.DumpsHolder
		Version                                  string
	}

	traits := built.Databases["traits"]
	got := answer{
		Events: built.Events, TraitsDocFile: traits.DocFile, TraitsDescription: traits.Field.Description.Value,
		Holder: built.Dumps.Holder, Version: built.Dumps.Version.String(),
	}
	want := answer{
		Events: "events", TraitsDocFile: "game/common/traits/_traits.info",
		TraitsDescription: "The traits a character can have.", Holder: schema.DumpsShipped, Version: "1.21.1",
	}
	if got != want {
		t.Errorf("Schema() = %+v, want %+v", got, want)
	}
}

// buildInstall builds the schema of a small CK3 install written in a folder of the test's own. Its
// launcher names a folder of the test's own for the dumps, which holds none, so the shipped backup
// is read.
func buildInstall(t *testing.T) *schema.Schema {
	t.Helper()

	installFolder, userDataFolder := t.TempDir(), t.TempDir()
	launcher, err := json.Marshal(map[string]string{"gameDataPath": userDataFolder})
	if err != nil {
		t.Fatalf("write the launcher file: %v", err)
	}

	scriptFolder := filepath.Join(installFolder, "game")
	writeFile(t, filepath.Join(installFolder, "launcher", "launcher-settings.json"), string(launcher), time.Time{})
	writeFile(t, filepath.Join(scriptFolder, "common", "traits", "00_traits.txt"),
		"brave = {\n\tcost = 10\n\ticon = brave.dds\n}\ncraven = {\n\tcost = 5\n}\n", time.Time{})
	writeFile(t, filepath.Join(scriptFolder, "common", "traits", "_traits.info"),
		"# The traits a character can have.\n\nbrave = {\n\t# How much the trait costs\n\tcost = 10\n}\n", time.Time{})
	writeFile(t, filepath.Join(scriptFolder, "events", "test_events.txt"), "namespace = test\ntest.1 = {\n}\n", time.Time{})

	ck3, _ := game.LookupGame(game.CK3)
	roots, err := ck3.ListInstallRoots(installFolder)
	if err != nil {
		t.Fatalf("list the install's roots: %v", err)
	}

	mounts, err := files.Mount(roots)
	if err != nil {
		t.Fatalf("mount the install: %v", err)
	}

	built, _, err := Schema(ck3, installFolder, game.ParseVersion("1.21.1"), mounts, nil)
	if err != nil {
		t.Fatalf("Schema() returned an error: %v", err)
	}

	return built
}
