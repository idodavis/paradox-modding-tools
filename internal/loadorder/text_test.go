package loadorder

import (
	"path/filepath"
	"testing"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
)

func TestLoadOrder_fillTexts(t *testing.T) {
	l := makeLoadOrder(t, install.CK3,
		map[string]string{
			traitsPath: "brave = { icon = brave.dds }\ncraven = { icon = \"gfx/own.dds\" }\ncalm = { }\n",
			eventsPath: "namespace = feast\nfeast.1 = {\n\ttitle = feast.1.t\n\tdesc = feast.1.desc\n" +
				"\toption = { name = feast.1.a }\n}\n",
			"gfx/interface/icons/traits/brave.dds":  "",
			"gfx/interface/icons/traits/craven.dds": "",
			"gfx/interface/icons/traits/calm.dds":   "",
			"gfx/own.dds":                           "",
			localizationPath: "l_english:\n trait_brave: \"Brave\"\n trait_brave_desc: \"#bold Never#! runs.\"\n" +
				" trait_craven: \"Craven\"\n trait_calm: \"\"\n feast.1.t: \"The $trait_brave$ Feast\"\n feast.1.desc: \"[host.GetName] eats.\"\n" +
				" feast.1.a: \"Good.\"\n",
		},
		map[string]string{"localization/english/z_l_english.yml": "l_english:\n trait_craven: \"Coward\"\n"},
	)

	tests := []struct {
		database    string
		key         string
		title       string
		description string
		icon        string
	}{
		{
			database: "traits", key: "brave", title: "Brave", description: "Never runs.",
			icon: "gfx/interface/icons/traits/brave.dds",
		},
		{database: "traits", key: "craven", title: "Coward", icon: "gfx/own.dds"},
		{database: "traits", key: "calm", icon: "gfx/interface/icons/traits/calm.dds"},
		{database: "events", key: "feast.1", title: "The Brave Feast", description: "[host.GetName] eats."},
	}

	for _, test := range tests {
		definition, _ := l.Lookup(test.database, test.key, "")
		if definition.Title != test.title || definition.Description != test.description {
			t.Errorf("Lookup(%q) is titled %q and described %q, want %q and %q",
				test.key, definition.Title, definition.Description, test.title, test.description)
		}

		icon := ""
		if test.icon != "" {
			icon = filepath.ToSlash(filepath.Join(l.Mounts.Roots[0].Folder, test.icon))
		}

		if got := files.FoldPath(definition.Icon); got != files.FoldPath(icon) {
			t.Errorf("Lookup(%q) has the icon %q, want %q", test.key, got, icon)
		}
	}
}

func TestTextReader_findFirst(t *testing.T) {
	l := makeLoadOrder(t, install.CK3, map[string]string{
		localizationPath: "l_english:\n plain: \"Plain\"\n circle: \"A $circle$\"\n empty: \"\"\n named: \"$gone$ $plain$\"\n",
	})

	tests := []struct {
		keys []string
		key  string
		text string
	}{
		{keys: []string{"", "gone", "plain"}, key: "plain", text: "Plain"},
		{keys: []string{"circle"}, key: "circle", text: "A $circle$"},
		{keys: []string{"empty", "plain"}, key: "empty"},
		{keys: []string{"named"}, key: "named", text: "$gone$ Plain"},
		{keys: []string{"gone"}},
	}

	for _, test := range tests {
		if key, text := newTextReader(l).findFirst(test.keys); key != test.key || text != test.text {
			t.Errorf("findFirst(%q) = %q, %q, want %q, %q", test.keys, key, text, test.key, test.text)
		}
	}
}
