package facts

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestCapSeverity(t *testing.T) {
	tests := []struct {
		checkSeverity Severity
		src           Source
		want          Severity
	}{
		{SeverityCritical, Source{Kind: SourceFacts, Certainty: CertaintyCertain}, SeverityCritical},
		{SeverityError, Source{Kind: SourceFacts, Certainty: CertaintyLikely}, SeverityWarning},
		{SeverityError, Source{Kind: SourceFacts, Certainty: CertaintyPossible}, SeverityInfo},
		{SeverityCritical, Source{Kind: SourceDumps, Certainty: CertaintyCertain}, SeverityCritical},
		{SeverityError, Source{Kind: SourceDocs, Certainty: CertaintyLikely}, SeverityWarning},
		{SeverityWarning, Source{Kind: SourceCounted, Certainty: CertaintyPossible}, SeverityInfo},
		{SeverityWarning, Source{Kind: SourceDemoted, Certainty: CertaintyPossible}, SeverityInfo},
		{SeverityWarning, Source{}, SeverityWarning},
	}

	for _, test := range tests {
		if got := CapSeverity(test.checkSeverity, test.src); got != test.want {
			t.Errorf("CapSeverity(%q, %+v) = %q, want %q", test.checkSeverity, test.src, got, test.want)
		}
	}
}

func TestLoadEmbeddedFacts(t *testing.T) {
	games := Games()
	if !slices.Equal(games, []string{"ck3", "eu5", "vic3"}) {
		t.Fatalf("Games() = %v, want [ck3 eu5 vic3]", games)
	}

	for _, id := range games {
		loaded, err := LoadGame(id)
		if err != nil {
			t.Fatalf("LoadGame(%q): %v", id, err)
		}

		if len(loaded.Databases) == 0 || len(loaded.Groups) == 0 {
			t.Errorf("%s: no databases or no groups loaded", id)
		}

		if len(loaded.Script.Conditionals) == 0 || len(loaded.Script.Effects) == 0 {
			t.Errorf("%s: script sections empty", id)
		}

		if len(loaded.Types.Blocks) == 0 {
			t.Errorf("%s: types blocks empty", id)
		}
	}

	if _, err := LoadGame("unknown"); err == nil {
		t.Error("LoadGame(unknown) = nil, want error")
	}

	pmt, err := LoadPMT()
	if err != nil {
		t.Fatalf("LoadPMT: %v", err)
	}

	if len(pmt.Checks) == 0 || len(pmt.Labels) == 0 {
		t.Fatalf("LoadPMT returned %d checks, %d labels", len(pmt.Checks), len(pmt.Labels))
	}

	if check, ok := LookupCheck("unclosed-block"); !ok || check.Label == "" || check.Message == "" {
		t.Errorf("LookupCheck(unclosed-block) = %+v, %v", check, ok)
	}

	if len(ListLabels("language.")) == 0 {
		t.Error("ListLabels(language.) is empty")
	}
}

func TestFormatSegments(t *testing.T) {
	template := "No {} is named {code} in {mod}."
	if got := CountPlaceholders(template); got != 3 {
		t.Errorf("CountPlaceholders(%q) = %d, want 3", template, got)
	}

	got := FormatSegments(template, "trait", "brave", "My Mod")
	want := []SentenceSegment{
		{Text: "No "},
		{Text: "trait"},
		{Text: " is named "},
		{Text: "brave", Style: "code"},
		{Text: " in "},
		{Text: "My Mod", Style: "mod"},
		{Text: "."},
	}
	if !slices.Equal(got, want) {
		t.Errorf("FormatSegments(%q) = %+v, want %+v", template, got, want)
	}

	sentence := "No trait is named brave in My Mod."
	if got := FormatSentence(template, "trait", "brave", "My Mod"); got != sentence {
		t.Errorf("FormatSentence(%q) = %q, want %q", template, got, sentence)
	}
}

func TestLoadGameMergesLayers(t *testing.T) {
	fsys := fstest.MapFS{
		"shared/script.yaml": {Data: []byte(
			"iterators:\r\n  every_*:\r\n    accepts: effect block\r\n    fields:\r\n      limit: trigger block\r\n    source: observed\r\n",
		)},
		"shared/types.yaml": {Data: []byte(
			"blocks:\r\n  weight block:\r\n    fields:\r\n      base: number\r\n    source: docs\r\n",
		)},
		"shared/databases.yaml": {Data: []byte(
			"databases:\r\n  events:\r\n    files: events/**\r\n    keep: last\r\n",
		)},
		"shared/load_order.yaml": {Data: []byte(
			"load_order:\r\n  keep: last\r\n  source: wiki\r\n",
		)},
		"ck3/script.yaml": {Data: []byte(
			"iterators:\r\n  every_*:\r\n    fields:\r\n      even_if_dead: boolean\r\n",
		)},
		"ck3/databases.yaml": {Data: []byte(
			"databases:\r\n  events:\r\n    keep: first\r\n",
		)},
		"ck3/load_order.yaml": {Data: []byte(
			"load_order:\r\n  entry_modes_in: common\r\n  source: dump\r\n" +
				"entry_modes:\r\n  INJECT:\r\n    does: add\r\n    when_missing: error\r\n    source: wiki\r\n" +
				"  REPLACE:\r\n    does: replace\r\n    when_missing: error\r\n    source: wiki\r\n" +
				"localization:\r\n  keep: last mod\r\n  replace_folders: [localization/*/replace]\r\n  source: dump\r\n",
		)},
	}

	loaded, err := newStore(fsys).loadGame("ck3")
	if err != nil {
		t.Fatalf("loadGame: %v", err)
	}

	ev, ok := loaded.Script.Iterators.Lookup("every_*")
	if !ok || len(ev.Fields) != 2 || ev.Fields[0].Name != "limit" || ev.Fields[1].Name != "even_if_dead" {
		t.Errorf("every_* merged fields = %+v", ev.Fields)
	}

	db, ok := loaded.Databases.Lookup("events")
	if !ok || db.Keep.Policy != "first" || !slices.Equal([]string(db.Files), []string{"events/**"}) {
		t.Errorf("events database = %+v", db)
	}

	lo := loaded.LoadOrder
	if lo.LoadOrder.Keep != "last" || lo.LoadOrder.EntryModesIn != "common" ||
		lo.LoadOrder.Source.Certainty != CertaintyCertain {
		t.Errorf("load_order = %+v", lo.LoadOrder)
	}

	if len(lo.EntryModes) != 2 || lo.EntryModes[0].Item.Word != "INJECT" || lo.EntryModes[0].Item.Order != 1 ||
		lo.EntryModes[1].Item.Word != "REPLACE" || lo.EntryModes[1].Item.Order != 2 {
		t.Errorf("entry_modes order = %+v", lo.EntryModes)
	}

	if lo.Localization.Keep != "last mod" || lo.Localization.Source.Certainty != CertaintyCertain {
		t.Errorf("localization = %+v", lo.Localization)
	}
}

func TestLoadGameRejectsInvalidFacts(t *testing.T) {
	base := map[string]string{
		"shared/script.yaml":     "effects:\n  add_gold:\n    accepts: number\n    source: dump\n",
		"shared/types.yaml":      "blocks:\n  shared_blk:\n    fields:\n      a: number\n    source: docs\nenums:\n  coat_color: [color1]\n",
		"shared/databases.yaml":  "databases:\n  events:\n    files: events/**\n",
		"shared/load_order.yaml": "load_order:\n  keep: last\n  source: wiki\n",
		"ck3/script.yaml":        "{}\n",
	}

	tests := []struct {
		name  string
		file  string
		body  string
		extra map[string]string
		want  string
		line  string
	}{
		{
			name: "unknown_section",
			file: "ck3/script.yaml",
			body: "bogus:\n  x: {}\n",
			line: "line 1:",
			want: "bogus",
		},
		{
			name: "duplicate_key",
			file: "ck3/script.yaml",
			body: "effects:\n  foo:\n    accepts: number\n    source: dump\n  foo:\n    accepts: number\n    source: dump\n",
			line: "line 5:",
			want: "duplicate",
		},
		{
			name: "missing_source",
			file: "ck3/script.yaml",
			body: "effects:\n  foo:\n    accepts: number\n",
			line: ":2:",
			want: "missing \"source\"",
		},
		{
			name: "description_outside_script",
			file: "ck3/databases.yaml",
			body: "databases:\n  traits:\n    description: not allowed\n",
			line: "line 3:",
			want: "description",
		},
		{
			name: "unknown_block_in_game",
			file: "ck3/databases.yaml",
			body: "databases:\n  events:\n    fields:\n      portrait: no_such_block\n    source: docs\n",
			line: ":4:",
			want: "no_such_block",
		},
		{
			name:  "unknown_block_in_shared",
			file:  "shared/databases.yaml",
			body:  "databases:\n  events:\n    fields:\n      bad: missing_block\n    source: docs\n",
			extra: map[string]string{"ck3/databases.yaml": "databases:\n  events:\n    title_key: '*.t'\n"},
			line:  ":4:",
			want:  "missing_block",
		},
		{
			name: "relation_field_with_spaces",
			file: "ck3/databases.yaml",
			body: "databases:\n  buildings:\n    relations:\n      bad field: part of\n",
			line: ":4:",
			want: "spaces",
		},
		{
			name: "unknown_relation",
			file: "ck3/databases.yaml",
			body: "databases:\n  buildings:\n    relations:\n      next_building: invents\n",
			line: "line 4:",
			want: "unknown relation",
		},
		{
			name: "unknown_relation_in_mapping",
			file: "ck3/databases.yaml",
			body: "databases:\n  buildings:\n    relations:\n      cost:\n        amount: count\n        relation: bogus\n",
			line: "line 6:",
			want: "unknown relation",
		},
		{
			name: "unclosed_picture",
			file: "ck3/databases.yaml",
			body: "databases:\n  traits:\n    picture: gfx/{icon\n",
			line: "line 3:",
			want: "unclosed",
		},
		{
			name: "unclosed_picture_in_list",
			file: "ck3/databases.yaml",
			body: "databases:\n  traits:\n    picture:\n      - gfx/ok.dds\n      - gfx/{bad\n",
			line: "line 5:",
			want: "unclosed",
		},
		{
			name: "or_in_key_rule",
			file: "ck3/databases.yaml",
			body: "databases:\n  traits:\n    key: file name or value\n",
			line: "line 3:",
			want: "key or value",
		},
		{
			name: "wildcard_beside_letters",
			file: "ck3/script.yaml",
			body: "effects:\n  x:\n    accepts: block\n    fields:\n      foo_*: number\n    source: dump\n",
			line: "line 5:",
			want: "wildcard",
		},
		{
			name: "second_list_of_keys",
			file: "ck3/script.yaml",
			body: "effects:\n  x:\n    accepts: list of keys from a or list of keys from b\n    source: dump\n",
			line: "line 3:",
			want: "list of keys from",
		},
		{
			name: "second_document",
			file: "ck3/script.yaml",
			body: "effects:\n  x:\n    accepts: number\n    source: dump\n---\neffects: {}\n",
			line: "line 5:",
			want: "document",
		},
		{
			name: "unexpected_file",
			file: "ck3/extra.yaml",
			body: "x: 1\n",
			want: "unexpected file",
		},
		{
			name: "block_named_as_builtin",
			file: "ck3/types.yaml",
			body: "blocks:\n  trigger block:\n    fields:\n      a: number\n    source: docs\n",
			line: ":2:",
			want: "built-in",
		},
		{
			name: "block_named_as_enum",
			file: "ck3/types.yaml",
			body: "blocks:\n  coat_color:\n    fields:\n      a: number\n    source: docs\n",
			line: ":2:",
			want: "enum",
		},
		{
			name: "enum_named_as_block",
			file: "ck3/types.yaml",
			body: "enums:\n  shared_blk: [a]\n",
			line: ":2:",
			want: "block",
		},
		{
			name: "localization_without_source",
			file: "ck3/load_order.yaml",
			body: "localization:\n  requires_replace_folder: true\n",
			line: ":1:",
			want: "missing \"source\"",
		},
		{
			name: "unknown_kind",
			file: "ck3/databases.yaml",
			body: "databases:\n  traits:\n    kind: spaceship\n",
			line: "line 3:",
			want: "spaceship",
		},
		{
			name: "unknown_group",
			file: "ck3/databases.yaml",
			body: "databases:\n  traits:\n    group: Persons\n",
			line: ":2:",
			want: "Persons",
		},
		{
			name: "source_without_type",
			file: "ck3/databases.yaml",
			body: "databases:\n  traits:\n    source: docs\n",
			line: ":2:",
			want: "without",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fsys := fstest.MapFS{}
			for _, layer := range []map[string]string{base, test.extra, {test.file: test.body}} {
				for file, body := range layer {
					fsys[file] = &fstest.MapFile{Data: []byte(body)}
				}
			}

			_, err := newStore(fsys).loadGame("ck3")
			if err == nil {
				t.Fatalf("loadGame(ck3) = nil error, want %q", test.want)
			}

			got := err.Error()
			for _, part := range []string{test.file, test.line, test.want} {
				if !strings.Contains(got, part) {
					t.Errorf("loadGame(ck3) error = %q, want %q in it", got, part)
				}
			}

			if strings.Count(got, "line ") > 1 {
				t.Errorf("loadGame(ck3) error = %q, want one line named", got)
			}
		})
	}
}

func TestLoadPMTRejectsUnknownTopic(t *testing.T) {
	fsys := fstest.MapFS{
		"pmt.yaml": {Data: []byte(
			"checks:\n  bad-check:\n    label: Bad\n    description: Desc\n    message: Msg\n    advice: Adv\n    severity: error\n    topic: missing\nlabels:\n  topic.syntax:\n    label: Syntax\n",
		)},
	}
	_, err := newStore(fsys).loadPMT()
	if err == nil || !strings.Contains(err.Error(), "pmt.yaml:2:") || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("loadPMT() error = %v, want pmt.yaml:2 unknown topic", err)
	}
}
