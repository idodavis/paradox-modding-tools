package mcp

import (
	"strings"
	"testing"

	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/schema"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

func TestService_readGuide(t *testing.T) {
	service, home := makeService(t, nil)
	client := connect(t, service)

	if got, isError := callTool(t, client, home, "read_guide", map[string]any{"topic": "workflow"}); got != workflowGuide || isError {
		t.Errorf("read_guide of the workflow = %q, an error: %t, want the guide", got, isError)
	}

	const want = `the guide has no topic "cooking"; it has workflow, rules, workspace and pages`
	if got, isError := callTool(t, client, home, "read_guide", map[string]any{"topic": "cooking"}); got != want || !isError {
		t.Errorf("read_guide of cooking = %q, an error: %t, want the error %q", got, isError, want)
	}

	if got, isError := callTool(t, client, home, "read_guide", map[string]any{"topic": "pages"}); !isError {
		t.Errorf("read_guide of the pages before any is sent = %q, want an error", got)
	}

	service.SetPages([]Page{
		{Name: "home", Title: "Home", Help: "Where a workspace stands."},
		{Name: "health", Title: "Health", Holds: []string{"mod", "check"}, Help: "What is wrong with the mods."},
	})

	const wantPages = "# Home, at /home\n\nWhere a workspace stands.\n\n" +
		"# Health, at /health\n\nWhat is wrong with the mods.\n\nIts address holds: mod, check\n\n" +
		"show brings a page to the front by its address: the page after the slash, and what its address holds after a " +
		"question mark, as in /health?mod=my_mod. describe_view gives the address the user is at."
	if got, isError := callTool(t, client, home, "read_guide", map[string]any{"topic": "pages"}); got != wantPages || isError {
		t.Errorf("read_guide of the pages = %q, an error: %t, want %q", got, isError, wantPages)
	}
}

func TestDescribeRules(t *testing.T) {
	gameSchema := &schema.Schema{
		WinnerRule: "last",
		WinnerReasons: map[string]schema.Label{
			"last":   {Sentence: "The game reads {} and uses the copy it reads last. {} comes after {}."},
			"merged": {Sentence: "The game joins the copies in {} into one."},
		},
		Databases: map[string]*schema.Database{
			"effects":      {WinnerRule: "last"},
			"events":       {Folder: "events", WinnerRule: "last", TakesEntryModes: schema.EntryModesNone},
			"laws":         {Folder: "common/laws", WinnerRule: "last", TakesEntryModes: schema.EntryModesAll},
			"traits":       {Folder: "common/traits", WinnerRule: "last", TakesEntryModes: schema.EntryModesReplace},
			"trait_groups": {Folder: "common/traits", WinnerRule: "merged", TakesEntryModes: schema.EntryModesReplace},
		},
		EntryModes: []schema.EntryMode{{Key: "INJECT", Found: "added", Missing: "error"}},
	}

	const want = `A file of a mod stands in place of the game's file at the same path. Where several files define one key, the folder says which copy the game uses.

The game reads each folder below and uses the copy it reads last:
common/laws, events, localization, traits in common/traits

The game joins the copies in each folder below into one:
trait_groups in common/traits

A definition's key may have an entry mode before it, as in REPLACE:my_key = { }. Each does one thing to a definition that is there and another where there is none:
- INJECT: added, and error where there is none

In these folders every entry mode replaces the definition whole:
common/traits

These folders take no entry mode:
events`
	if got := describeRules(gameSchema); got != want {
		t.Errorf("describeRules(%+v) = %q, want %q", gameSchema, got, want)
	}
}

func TestService_describeWorkspace(t *testing.T) {
	service, home := makeService(t, map[string]string{"common/traits/typed.txt": "a = { }\n"})
	err := service.config.Edit(app.SectionSettings, func(config *app.Config) error {
		config.Settings = map[app.SettingKey]any{app.TipsSetting: true}

		return nil
	})
	if err != nil {
		t.Fatalf("write the config: %v", err)
	}

	typedPath := writeFile(t, home, "feasts/common/traits/typed.txt", "a = { }\n")
	opened, err := service.workspace.OpenText(typedPath)
	if err != nil {
		t.Fatalf("OpenText() returned an error: %v", err)
	}
	typed := []workspace.TextEdit{{Range: jomini.ToLineRange(1), Text: "# typed\n"}}
	if _, err := service.workspace.EditText(typedPath, opened.Version, typed); err != nil {
		t.Fatalf("EditText() returned an error: %v", err)
	}

	answered, isError := callTool(t, connect(t, service), home, "read_guide", map[string]any{"topic": "workspace"})
	if isError {
		t.Fatalf("read_guide of the workspace is an error: %s", answered)
	}

	// The databases after this are those of the game's schema.
	const want = `The game: Crusader Kings III 1.0.0, in ~/ck3
The agent folder, for your own files: ~/agents
The language the user reads the game in: english
The user is new to modding: explain the game's terms when you use them.

The mods, in load order:
- Feasts, with the id feasts, in ~/feasts
- Other, with the id other, in ~/other, an external mod, which is read only

The files with changes the user has not saved:
~/feasts/common/traits/typed.txt
`
	if got, _, _ := strings.Cut(answered, "\nThe databases of"); got != want {
		t.Errorf("read_guide of the workspace begins %q, want %q", got, want)
	}
}
