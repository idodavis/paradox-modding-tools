package loadorder

import (
	"fmt"
	"slices"
	"testing"

	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/schema"
)

func TestLoadOrder_Lookup(t *testing.T) {
	l := makeLoadOrder(t, install.CK3, map[string]string{
		"common/scripted_relations/a.txt": "rival = { }",
		"common/traits/a.txt":             "brave = { group = courage }",
		eventsPath:                        "namespace = a\nscripted_trigger is_ready = { always = yes }\na.1 = { }",
		"events/other.txt":                "namespace = b\nb.1 = { }",
	})

	tests := []struct {
		database  string
		key       string
		askedFrom string
		want      string
	}{
		{database: "traits", key: "brave", want: "traits brave"},
		{database: "traits", key: "courage", want: "trait_groups courage"},
		{database: "traits", key: "craven"},
		{database: "missing", key: "brave"},
		{database: "scripted_triggers", key: "is_ready"},
		{database: "scripted_triggers", key: "is_ready", askedFrom: eventsPath, want: "scripted_triggers is_ready"},
	}

	for _, test := range tests {
		askedFrom := ""
		if loaded, _, ok := l.Mounts.FindLoaded(test.askedFrom); ok {
			askedFrom = loaded.Path
		}

		got := ""
		if definition, ok := l.Lookup(test.database, test.key, askedFrom); ok {
			got = definition.Database + " " + definition.Key
		}

		if got != test.want {
			t.Errorf("Lookup(%q, %q, %q) = %q, want %q", test.database, test.key, test.askedFrom, got, test.want)
		}
	}
}

func TestLoadOrder_LookupMade(t *testing.T) {
	l := makeLoadOrder(t, install.CK3, map[string]string{
		"common/scripted_lists/a.txt":   "princely_state = { base = country }",
		"common/scripted_effects/a.txt": "greet = { every_princely_state = { } }",
	})

	definition, ok := l.Lookup(schema.Effects, "every_princely_state", "")
	if !ok || definition.Database != "scripted_lists" || definition.Key != "princely_state" {
		t.Errorf("Lookup(%q) = %s %s, %t, want the list that makes it", "every_princely_state",
			definition.Database, definition.Key, ok)
	}

	references := l.ListReferences("scripted_lists", "princely_state", "")
	if len(references) != 1 || references[0].Definition == nil || references[0].Definition.Key != "greet" {
		t.Errorf("ListReferences() of a list = %+v, want the one in greet", references)
	}
}

func TestLoadOrder_LookupTexts(t *testing.T) {
	const database, want = "alias", "policies"
	l := makeLoadOrder(t, install.EU5, map[string]string{
		"main_menu/common/game_concepts/a.txt":           "policy = { alias = { policies } }",
		"main_menu/localization/english/a_l_english.yml": "l_english:\n a: \"[Policies_with_icon|e]\"\n b: \"[policies|e]\"\n",
	})

	for _, key := range []string{want, "Policies_with_icon"} {
		definition, ok := l.Lookup("game_concepts", key, "")
		if !ok || definition.Database != database || definition.Key != want {
			t.Errorf("Lookup(%q) = %s %s, %t, want %s %s", key, definition.Database, definition.Key, ok, database, want)
		}
	}

	if references := l.ListReferences(database, want, ""); len(references) != 2 {
		t.Errorf("ListReferences(%q) = %+v, want the two texts", want, references)
	}
}

func TestLoadOrder_LookupAnyCase(t *testing.T) {
	const relativePath, written = "events/a.txt", "x90a080"
	l := makeLoadOrder(t, install.Vic3,
		map[string]string{"map_data/province_terrains.txt": "x90A080 = \"plains\"\nxB031E0 = \"hills\"\n"},
		map[string]string{
			"map_data/province_terrains.txt": "x90a080 = \"desert\"\nxB031E0 = \"hills\"\n",
			relativePath:                     "namespace = a\na.1 = { immediate = { p:x90A080 = { } p:xb031e0 = { } } }",
		},
	)

	definition, ok := l.Lookup("map_data", "X90A080", "")
	if !ok || definition.Key != written || len(definition.Copies) != 2 {
		t.Errorf("Lookup(%q) = %s with %d copies, %t, want %s with two",
			"X90A080", definition.Key, len(definition.Copies), ok, written)
	}
	if references := l.ListReferences("map_data", written, ""); len(references) != 1 {
		t.Errorf("ListReferences(%q) = %+v, want the one in the event", written, references)
	}
	if list := l.List("map_data", ""); len(list) != 2 {
		t.Errorf("List(%q) = %+v, want two provinces", "map_data", list)
	}

	for _, finding := range l.JudgeFile(findFirst(t, l, relativePath).Path) {
		if finding.Check == "unresolved-reference" {
			t.Errorf("JudgeFile(%q) finds %+v, want each province known", relativePath, finding)
		}
	}
}

func TestLoadOrder_LookupRepeatedKey(t *testing.T) {
	vanilla := map[string]string{"common/on_action/a.txt": "on_birth = { effect = { } }\non_death = { effect = { } }"}
	mod := map[string]string{"common/on_action/b.txt": "on_birth = { effect = { } }\non_death = { events = { a.1 } }"}
	l := makeLoadOrder(t, install.CK3, vanilla, mod)

	tests := []struct {
		key         string
		want        string
		repeatedKey string
	}{
		{key: "on_birth", want: KeyStateConflict, repeatedKey: "effect"},
		{key: "on_death", want: KeyStateMerged},
	}

	for _, test := range tests {
		got, _ := l.Lookup("on_action", test.key, "")
		if got.KeyState != test.want || got.repeatedKey != test.repeatedKey {
			t.Errorf("Lookup(%q) = %q for %q, want %q for %q",
				test.key, got.KeyState, got.repeatedKey, test.want, test.repeatedKey)
		}
	}
}

func TestLoadOrder_LookupParents(t *testing.T) {
	l := makeLoadOrder(t, install.CK3, map[string]string{"gui/a.gui": "template frame { using = corners }\n" +
		"template corners { alpha = 1 }\ntypes shared {\n\ttype plain_button = button { using = frame }\n" +
		"\ttype own_button = plain_button { }\n\ttype button = button { }\n}"})

	tests := []struct {
		database string
		key      string
		want     string
	}{
		{database: schema.GUITypes, key: "own_button", want: "own_button(plain_button(button frame(corners)))"},
		{database: schema.GUITemplates, key: "frame", want: "frame(corners)"},
		{database: schema.GUITypes, key: "button", want: "button"},
	}

	for _, test := range tests {
		definition, _ := l.Lookup(test.database, test.key, "")
		if got := joinParents(&definition); got != test.want {
			t.Errorf("Lookup(%q) has the parents %s, want %s", test.key, got, test.want)
		}
	}
}

func TestLoadOrder_LookupSetups(t *testing.T) {
	l := makeLoadOrder(t, install.EU5, map[string]string{
		"in_game/setup/countries/a.txt":       "SWE = { color = map_SWE }",
		"main_menu/common/bookmarks/a.txt":    "age = { setup_folder = \"setup/1337\" }\nlate = { setup_folder = \"setup/1658\" }",
		"main_menu/setup/1337/core.txt":       "countries = { countries = { SWE = { rank = 1 } } }",
		"main_menu/setup/1658/core.txt":       "include = \"setup/1337/core\"",
		"main_menu/setup/unused/leftover.txt": "countries = { countries = { SWE = { rank = 2 } } }",
	})

	definition, _ := l.Lookup("countries", "SWE", "")
	var got []string
	for _, setup := range definition.Setups {
		file := l.Mounts.Files[setup.file]
		got = append(got, fmt.Sprintf("%s %q", file.RelativePath, setup.ReadBy))
	}

	want := []string{`main_menu/setup/1337/core.txt ["age" "late"]`, `main_menu/setup/unused/leftover.txt []`}
	if !slices.Equal(got, want) {
		t.Errorf("Lookup(%q) has the setups %q, want %q", "SWE", got, want)
	}
}

func TestLoadOrder_List(t *testing.T) {
	l := makeLoadOrder(t, install.CK3,
		map[string]string{
			"common/scripted_triggers/a.txt": "is_brave = { always = yes }",
			eventsPath:                       "scripted_trigger is_ready = { always = yes }",
		},
		map[string]string{"common/scripted_triggers/b.txt": "is_brave = { always = no }\nis_calm = { always = yes }"},
	)

	var got []string
	for _, definition := range l.List("scripted_triggers", "") {
		got = append(got, fmt.Sprintf("%s %s %d", definition.Key, definition.KeyState, len(definition.Copies)))
	}

	want := []string{"is_brave override 2", "is_calm plain 1"}
	if !slices.Equal(got, want) {
		t.Errorf("List(%q) = %q, want %q", "scripted_triggers", got, want)
	}

	// The facts name the keywords of script, which no file defines.
	isKeyword := func(definition Definition) bool { return definition.Key == "AND" && definition.Field != nil }
	if list := l.List(schema.Triggers, ""); !slices.ContainsFunc(list, isKeyword) {
		t.Errorf("List(%q) has no %q with its field", schema.Triggers, "AND")
	}
}

func TestLoadOrder_ListKeys(t *testing.T) {
	l := makeLoadOrder(t, install.CK3,
		map[string]string{
			"common/scripted_lists/a.txt":    "princely_state = { base = country }",
			"common/scripted_triggers/a.txt": "is_brave = { always = yes }",
			traitsPath:                       "brave = { }",
			eventsPath:                       "scripted_trigger is_ready = { always = yes }",
		},
		map[string]string{traitsPath: "calm = { group = courage }"},
	)
	events, _, _ := l.Mounts.FindLoaded(eventsPath)

	tests := []struct {
		database  string
		askedFrom string
		want      []string
	}{
		{database: "traits", want: []string{"calm", "courage"}},
		{database: "scripted_triggers", want: []string{"is_brave"}},
		{database: "scripted_triggers", askedFrom: events.Path, want: []string{"is_brave", "is_ready"}},
		{database: ""},
	}

	for _, test := range tests {
		if got := l.ListKeys(test.database, test.askedFrom); !slices.Equal(got, test.want) {
			t.Errorf("ListKeys(%q, %q) = %q, want %q", test.database, test.askedFrom, got, test.want)
		}
	}

	// One the facts name, one a trigger is named by, and one a list makes.
	triggers := l.ListKeys(schema.Triggers, "")
	for _, key := range []string{"AND", "is_brave", "any_princely_state"} {
		if !slices.Contains(triggers, key) {
			t.Errorf("ListKeys(%q) has no %q", schema.Triggers, key)
		}
	}
}

func TestLoadOrder_ListReferences(t *testing.T) {
	l := makeLoadOrder(t, install.CK3,
		map[string]string{
			traitsPath: "brave = { }\ncraven = { opposites = { brave } }",
			eventsPath: "scripted_trigger is_ready = { always = yes }\na.1 = { trigger = { is_ready = yes } }",
			"events/other.txt": "scripted_trigger is_ready = { always = no }\n" +
				"b.1 = { trigger = { is_ready = yes } }",
		},
		map[string]string{"common/traits/z.txt": "calm = { opposites = { brave } }"},
	)

	tests := []struct {
		database  string
		key       string
		askedFrom string
		want      []string
	}{
		{database: "traits", key: "brave", want: []string{"vanilla craven", "first calm"}},
		{database: "scripted_triggers", key: "is_ready", askedFrom: eventsPath, want: []string{"vanilla a.1"}},
	}

	for _, test := range tests {
		loaded, _, _ := l.Mounts.FindLoaded(test.askedFrom)
		var got []string
		for _, reference := range l.ListReferences(test.database, test.key, loaded.Path) {
			got = append(got, reference.Origin+" "+reference.Definition.Key)
		}

		if !slices.Equal(got, test.want) {
			t.Errorf("ListReferences(%q, %q) = %q, want %q", test.database, test.key, got, test.want)
		}
	}
}

// joinParents returns the key of a definition with those of its parents in brackets.
func joinParents(definition *Definition) string {
	if len(definition.Parents) == 0 {
		return definition.Key
	}

	joined := definition.Key + "("
	for position, parent := range definition.Parents {
		if position > 0 {
			joined += " "
		}

		joined += joinParents(parent)
	}

	return joined + ")"
}
