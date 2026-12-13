package build

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/schema"
)

func TestParseDumps(t *testing.T) {
	tests := []struct {
		name     string
		contents map[string][]byte
		want     *Dumps
	}{
		{
			name: "effects",
			contents: map[string][]byte{"effects.log": []byte("Effect Documentation:\n--------------------\n\n" +
				"add_gold - Adds gold to a character\nadd_gold = 10\nSupported Scopes: character\n\n" +
				"--------------------\n\nevery_vassal - Iterate through all vassals\nSupported Scopes: character\n" +
				"Supported Targets: character\n")},
			want: makeDumps(func(dumps *Dumps) {
				dumps.Definitions = []DumpDefinition{
					{
						Key: "add_gold", Database: schema.DumpEffects, Scopes: []string{"character"},
						Text: "Adds gold to a character\nadd_gold = 10", Path: "effects.log", Line: 4,
					},
					{
						Key: "every_vassal", Database: schema.DumpEffects, Scopes: []string{"character"}, Target: "character",
						Text: "Iterate through all vassals", Path: "effects.log", Line: 10,
					},
				}
			}),
		},
		{
			name: "trigger_with_two_targets",
			contents: map[string][]byte{"triggers.log": []byte("Trigger Documentation:\n--------------------\n\n" +
				"has_trait - Does the character have the trait\nTraits: class CTraitDatabase key\n" +
				"Supported Scopes: character, none\nSupported Targets: character, landed_title\n")},
			want: makeDumps(func(dumps *Dumps) {
				dumps.Definitions = []DumpDefinition{{
					Key: "has_trait", Database: schema.DumpTriggers, Scopes: []string{"character"},
					Text: "Does the character have the trait", Path: "triggers.log", Line: 4, Traits: "class CTraitDatabase key",
				}}
			}),
		},
		{
			name: "event_targets_under_headings",
			contents: map[string][]byte{"event_targets.log": []byte("# Event Target Documentation\n## scope\n" +
				"Use a saved scope\nRequires Data: yes\nGlobal Link: yes\n## root\nThe root\nWild Card: yes\n")},
			want: makeDumps(func(dumps *Dumps) {
				dumps.Definitions = []DumpDefinition{
					{
						Key: "scope", Database: schema.DumpEventTargets, Text: "Use a saved scope", Path: "event_targets.log",
						Line: 2, Prefixed: true,
					},
					{Key: "root", Database: schema.DumpEventTargets, Text: "The root", Path: "event_targets.log", Line: 6, Wild: true},
				}
			}),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if diff := cmp.Diff(test.want, ParseDumps(test.contents), compareVersions); diff != "" {
				t.Errorf("ParseDumps() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestParseDumps_Tables(t *testing.T) {
	tests := []struct {
		name     string
		contents map[string][]byte
		want     *Dumps
	}{
		{
			name: "modifiers_on_actions_scope_types_and_custom_localizations",
			contents: map[string][]byte{
				"modifiers.log": []byte("Printing Modifier Definitions\n" +
					"Tag: stress_gain_mult, Categories: character\nmonthly_income:\n"),
				"on_actions.log":          []byte("On Actions:\n--------------------\n\non_birth:\nExpected Scope: character\nFrom Code: Yes\n"),
				"event_scopes.log":        []byte("character:\nEvaluate Triggers: yes\nExecute Effects: no\n"),
				"custom_localization.log": []byte("Custom Localization:\n--------------------\n\nGetTitle:\nFor Scope: character\n"),
			},
			want: makeDumps(func(dumps *Dumps) {
				dumps.Modifiers = map[string]bool{"stress_gain_mult": true, "monthly_income": true}
				dumps.OnActions = map[string]OnAction{"on_birth": {Scope: "character", Hardcoded: true}}
				dumps.ScopeTypes = map[string]ScopeType{"character": {Triggers: true}}
				dumps.CustomLocalizations = map[string]bool{"GetTitle": true}
			}),
		},
		{
			name: "data_types",
			contents: map[string][]byte{"data_types_common.txt": []byte("Character.GetName( Arg0 )\n" +
				"Definition type: Function\nReturn type: CString\nDescription: The name\n-------------------\n" +
				"GetPlayer\nDefinition type: Global function\nReturn type: Character\n-------------------\n" +
				"Character.Self\nDefinition type: Function\nReturn type: [unregistered]\n")},
			want: makeDumps(func(dumps *Dumps) {
				dumps.DataTypes = map[string]schema.DataType{
					"Character": {Key: "Character", Functions: map[string]schema.DataFunction{
						"GetName": {Key: "GetName", Returns: "CString", Arguments: []string{"Arg0"}, Description: "The name"},
						"Self":    {Key: "Self", Returns: "Character"},
					}},
					schema.GlobalDataType: {Key: schema.GlobalDataType, Functions: map[string]schema.DataFunction{
						"GetPlayer": {Key: "GetPlayer", Returns: "Character"},
					}},
				}
			}),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if diff := cmp.Diff(test.want, ParseDumps(test.contents), compareVersions); diff != "" {
				t.Errorf("ParseDumps() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestResolveDumps(t *testing.T) {
	installedAt := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	version := game.ParseVersion("1.21.1")
	digest := makeDumps(func(dumps *Dumps) { dumps.Version = version })

	// What resolveDumps answers: the holder, whether the dumps are stale, their version, and
	// whether they are current.
	type answer struct {
		Holder  schema.DumpsHolder
		Stale   bool
		Version string
		Current bool
	}

	tests := []struct {
		name      string
		dumpsAt   time.Time
		digest    *Dumps
		want      answer
		wantLabel string
	}{
		{
			name: "dumps_newer_than_the_install", dumpsAt: installedAt.Add(time.Hour),
			want:      answer{Holder: schema.DumpsInstall, Version: "1.21.1", Current: true},
			wantLabel: "The game's own documentation",
		},
		{
			name: "dumps_older_than_the_install", dumpsAt: installedAt.Add(-time.Hour),
			want:      answer{Holder: schema.DumpsInstall, Stale: true},
			wantLabel: "The game's documentation, older than the game",
		},
		{
			name: "dumps_older_than_the_install_and_a_digest", dumpsAt: installedAt.Add(-time.Hour), digest: digest,
			want:      answer{Holder: schema.DumpsDigest, Version: "1.21.1", Current: true},
			wantLabel: "The Modding Co-op's copy of the game's documentation",
		},
		{
			name:      "no_dumps",
			want:      answer{Holder: schema.DumpsShipped, Version: "1.21.1", Current: true},
			wantLabel: "PMT's copy of the game's documentation",
		},
	}

	dialect, _ := schema.LookupDialect(game.CK3)
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			installFolder, dumpsFolder := t.TempDir(), t.TempDir()
			writeFile(t, filepath.Join(installFolder, "binaries", "ck3.exe"), "", installedAt)
			if !test.dumpsAt.IsZero() {
				writeFile(t, filepath.Join(dumpsFolder, "effects.log"), "Effects:\n--------------------\n\nx - X\n", test.dumpsAt)
			}

			_, dumpsState, err := resolveDumps(dialect, []string{dumpsFolder}, installFolder, version, test.digest)
			if err != nil {
				t.Fatalf("resolveDumps() returned an error: %v", err)
			}

			got := answer{
				Holder: dumpsState.Holder, Stale: dumpsState.Stale, Version: dumpsState.Version.String(),
				Current: dumpsState.Current,
			}
			if got != test.want {
				t.Errorf("resolveDumps() = %+v, want %+v", got, test.want)
			}

			if label := DescribeDumps(dumpsState); label != test.wantLabel {
				t.Errorf("DescribeDumps(%+v) = %q, want %q", dumpsState, label, test.wantLabel)
			}
		})
	}
}

// compareVersions compares two versions by their text, which cmp cannot read.
var compareVersions = cmp.Comparer(func(first, second game.Version) bool { return first.String() == second.String() })

// makeDumps returns dumps with nothing in them, as ParseDumps starts them, filled by the given
// function.
func makeDumps(fill func(dumps *Dumps)) *Dumps {
	dumps := newDumps()
	fill(dumps)

	return dumps
}

func writeFile(t *testing.T, path, text string, writtenAt time.Time) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("make the folder of %s: %v", path, err)
	}

	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}

	if !writtenAt.IsZero() {
		if err := os.Chtimes(path, writtenAt, writtenAt); err != nil {
			t.Fatalf("set the time of %s: %v", path, err)
		}
	}
}
