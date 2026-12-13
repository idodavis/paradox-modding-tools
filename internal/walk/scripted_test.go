package walk

import (
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/schema"
)

func TestDefineVanilla(t *testing.T) {
	gameSchema := makeDefiningSchema()
	mounts, parse := mountTexts(t, []files.Root{{Folder: "C:/game", Origin: files.OriginVanilla}},
		map[string]map[string]string{files.OriginVanilla: {
			"common/scripted_effects/a.txt": "my_effect = { add_gold = 1 }\nother_effect = { }",
			"common/scripted_effects/b.txt": "my_effect = { add_gold = $AMOUNT$ }",
			"events/e.txt":                  "namespace = test",
			"gui/g.gui":                     "types buttons { type my_button = button { } }",
		}})

	DefineVanilla(gameSchema, mounts, parse)

	got := map[string][]string{}
	for _, database := range []string{"scripted_effects", schema.EventNamespaces, "gui.type", schema.GUIWidgetTypes} {
		for _, key := range slices.Sorted(maps.Keys(gameSchema.Databases[database].Definitions)) {
			got[database] = append(got[database], describeScripted(gameSchema.Databases[database].Definitions[key]))
		}
	}

	want := map[string][]string{
		"scripted_effects":     {"my_effect(AMOUNT)", "other_effect()"},
		schema.EventNamespaces: {"test"},
		"gui.type":             {"my_button"},
		schema.GUIWidgetTypes:  {"button", "my_button"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("DefineVanilla() definitions (-want +got):\n%s", diff)
	}
}

func TestResolveWinners(t *testing.T) {
	gameSchema := makeDefiningSchema()
	roots := []files.Root{{Folder: "C:/game", Origin: files.OriginVanilla}, {Folder: "C:/mod", Origin: "mod"}}
	texts := map[string]map[string]string{
		files.OriginVanilla: {
			"common/scripted_effects/a.txt": "my_effect = { add_gold = 1 }\nkept_effect = { }",
			"common/scripted_effects/b.txt": "hidden_effect = { }",
		},
		"mod": {
			// b.txt hides the game's, and z.txt sorts after a.txt, so its copy wins
			"common/scripted_effects/b.txt": "new_effect = { }",
			"common/scripted_effects/z.txt": "my_effect = { add_trait = $TRAIT$ }\n" +
				"pass_effect = { my_effect = { TRAIT = $WHO$ } }\nadd_gold = { }",
			"common/scripted_effects/gone.txt": "",
			"events/e.txt":                     "namespace = modded",
		},
	}
	vanilla, _ := mountTexts(t, roots[:1], texts)
	workspace, parse := mountTexts(t, roots, texts)
	DefineVanilla(gameSchema, vanilla, parse)
	mods := DefineFiles(gameSchema, workspace.Files[len(vanilla.Files):], parse)

	got := map[string]string{}
	for key, winner := range ResolveWinners(gameSchema, workspace, mods) {
		got[key] = describeScripted(winner)
	}

	want := map[string]string{
		"scripted_effects:my_effect":       "my_effect(TRAIT:traits)",
		"scripted_effects:pass_effect":     "pass_effect(WHO:traits)",
		"scripted_effects:new_effect":      "new_effect()",
		"scripted_effects:hidden_effect":   "",
		schema.EventNamespaces + ":modded": "modded",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("ResolveWinners() (-want +got):\n%s", diff)
	}

	if own := gameSchema.Databases["scripted_effects"].Definitions["my_effect"]; describeScripted(own) != "my_effect()" {
		t.Errorf("ResolveWinners() changed the game's my_effect to %q", describeScripted(own))
	}
}

func TestDefineFile(t *testing.T) {
	gameSchema := makeDefiningSchema()

	// defined is what a test reads of a file's definitions.
	type defined struct {
		Copies      []string
		Definitions []string
		Widgets     []string
	}

	tests := []struct {
		name         string
		relativePath string
		text         string
		want         defined
	}{
		{
			name:         "scripted_effect",
			relativePath: "common/scripted_effects/e.txt",
			text:         "my_effect = { add_gold = $AMOUNT$ }",
			want:         defined{Copies: []string{"scripted_effects:my_effect"}},
		},
		{
			name:         "namespace_and_inline_effect",
			relativePath: "events/e.txt",
			text:         "namespace = test\nscripted_effect inline_effect = { }\ntest.1 = { }",
			want:         defined{Definitions: []string{schema.EventNamespaces + ":test"}},
		},
		{
			name:         "widget_type",
			relativePath: "gui/g.gui",
			text:         "types buttons { type my_button = button { } }",
			want:         defined{Copies: []string{"gui.type:my_button"}, Widgets: []string{"button", "my_button"}},
		},
		{name: "trait", relativePath: "common/traits/t.txt", text: "brave = { }"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			definitions, _ := DefineFile(gameSchema, jomini.Parse(test.text), makeWalkFile(test.relativePath), nil)
			got := defined{Widgets: definitions.Widgets}
			for _, scripted := range definitions.Copies {
				got.Copies = append(got.Copies, Reference{Database: scripted.Copy.Database, Key: scripted.Copy.Key}.ToID())
			}

			for _, definition := range definitions.Definitions {
				got.Definitions = append(got.Definitions, Reference{Database: definition.Database, Key: definition.Key}.ToID())
			}

			if diff := cmp.Diff(test.want, got); diff != "" {
				t.Errorf("DefineFile(%q) (-want +got):\n%s", test.text, diff)
			}
		})
	}
}

func TestDefineFile_Summary(t *testing.T) {
	gameSchema := makeDefiningSchema()
	text := "my_effect = {\n" +
		"\tadd_trait = $TRAIT$\n" +
		"\tsave_scope_as = $SAVED$\n" +
		"\tother_effect = { TARGET = $WHO$ }\n" +
		"}"

	got, _ := DefineFile(gameSchema, jomini.Parse(text), makeWalkFile("common/scripted_effects/e.txt"), nil)

	parameter := func(value schema.Fact[schema.Expected]) *schema.Field {
		return &schema.Field{Facts: schema.Facts{Value: value}, Source: schema.SourceDefinitions, Vanilla: schema.Vanilla{Count: 1}}
	}
	traits := schema.Fact[schema.Expected]{Value: schema.Expected{ValueType: schema.ValueTypeReference, Database: "traits"}, Source: schema.SourceDumps}
	want := []schema.ScriptedCopy{{
		Copy: schema.Copy{Database: "scripted_effects", Key: "my_effect", Span: jomini.Span{End: 9}, Statement: 1},
		Definition: &schema.Definition{
			Database: "scripted_effects", Key: "my_effect",
			Field: &schema.Field{Children: map[string]*schema.Field{
				"TRAIT": parameter(traits), "SAVED": parameter(schema.Fact[schema.Expected]{}), "WHO": parameter(schema.Fact[schema.Expected]{}),
			}},
			Saves: map[string]string{"SAVED": schema.SavedScopes},
		},
		Arguments: []schema.ParameterArgument{{Callee: "other_effect", Argument: "TARGET", Parameter: "WHO"}},
	}}
	if diff := cmp.Diff(want, got.Copies); diff != "" {
		t.Errorf("DefineFile(%q) copies (-want +got):\n%s", text, diff)
	}
}

func TestResolveParameters(t *testing.T) {
	gameSchema := makeWalkSchema()
	text := "namespace = test\nscripted_effect inline_effect = { add_trait = $TRAIT$ }\n" +
		"test.1 = { immediate = { inline_effect = { TRAIT = brave } } }"
	contexts, _ := Walk(gameSchema, jomini.Parse(text), makeWalkFile("events/test.txt"), nil, nil)

	var got []string
	for _, context := range contexts {
		if context.Key == "TRAIT" {
			for _, reference := range context.References {
				got = append(got, reference.ToID())
			}
		}
	}

	if want := []string{"traits:brave"}; !slices.Equal(got, want) {
		t.Errorf("Walk(%q), what TRAIT = brave refers to = %q, want %q", text, got, want)
	}
}

func TestListSetups(t *testing.T) {
	dialect, _ := schema.LookupDialect(game.EU5)
	stages := []string{"in_game"}
	roots := []files.Root{
		{Folder: "C:/game", Origin: files.OriginVanilla, Stages: stages},
		{Folder: "C:/mod", Origin: "mod", Stages: stages},
	}
	mounts, parse := mountTexts(t, roots, map[string]map[string]string{
		files.OriginVanilla: {
			"in_game/common/bookmarks/a.txt": "start_a = { setup_folder = setup/a }\n" +
				"start_b = { setup_folder = setup/b }\nsame_a = { setup_folder = setup/a }",
			"in_game/common/bookmarks/gone.txt": "",
		},
		"mod": {
			"in_game/common/bookmarks/m.txt": "REPLACE:start_b = { setup_folder = setup/mod_b }\n" +
				"new_start = { setup_folder = setup/new }\nno_folder = { }",
		},
	})

	got := ListSetups(dialect, mounts, parse)
	if want := []string{"setup/a", "setup/mod_b", "setup/new"}; !slices.Equal(got, want) {
		t.Errorf("ListSetups() = %q, want %q", got, want)
	}
}

func TestListParameters(t *testing.T) {
	tree := jomini.Parse(`my_effect = {
	add_gold = $AMOUNT|10$
	$WHO$ = { add_trait = $TRAIT$ }
	if = { limit = { has_trait = $TRAIT|brave$ } }
	add_prestige = $AMOUNT|20$
	set_variable = $EMPTY|$
}
other = $OUTSIDE$
`)

	got := ListParameters(tree, 1)

	want := &schema.Field{Children: map[string]*schema.Field{
		"AMOUNT": {
			Facts:   schema.Facts{Default: schema.Fact[string]{Value: "10", Source: schema.SourceVanilla}},
			Source:  schema.SourceDefinitions,
			Vanilla: schema.Vanilla{Count: 2},
		},
		"WHO":   {Source: schema.SourceDefinitions, Vanilla: schema.Vanilla{Count: 1}},
		"TRAIT": {Source: schema.SourceDefinitions, Vanilla: schema.Vanilla{Count: 2}},
		"EMPTY": {
			Facts:   schema.Facts{Default: schema.Fact[string]{Source: schema.SourceVanilla}},
			Source:  schema.SourceDefinitions,
			Vanilla: schema.Vanilla{Count: 1},
		},
	}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("ListParameters of my_effect differs (-want +got):\n%s", diff)
	}
}

func TestMakeScripted(t *testing.T) {
	database := makeWalkSchema().Databases["scripted_effects"]
	tree := jomini.Parse("my = { save_scope_as = $WHO$ add_gold = $AMOUNT|1$ other = { TARGET = $AMOUNT$ } }")

	got, arguments := makeScripted(database, "my", tree, 1)
	if want := map[string]string{"WHO": schema.SavedScopes}; !cmp.Equal(got.Saves, want) {
		t.Errorf("makeScripted(my).Saves = %v, want %v", got.Saves, want)
	}

	var parameters []string
	for key, parameter := range got.Field.Children {
		parameters = append(parameters, key+"="+parameter.Default.Value)
	}

	slices.Sort(parameters)
	if want := []string{"AMOUNT=", "WHO="}; !slices.Equal(parameters, want) {
		t.Errorf("makeScripted(my) parameters = %q, want %q", parameters, want)
	}

	want := []schema.ParameterArgument{{Callee: "other", Argument: "TARGET", Parameter: "AMOUNT"}}
	if !slices.Equal(arguments, want) {
		t.Errorf("makeScripted(my) arguments = %+v, want %+v", arguments, want)
	}
}

// makeDefiningSchema returns makeWalkSchema's schema with the databases of event namespaces, GUI
// types and widget types.
func makeDefiningSchema() *schema.Schema {
	gameSchema := makeWalkSchema()
	gameSchema.Databases[schema.EventNamespaces] = makeDatabase(schema.EventNamespaces)
	gameSchema.Databases["gui.type"] = makeDatabase("gui.type")
	gameSchema.Databases["gui.type"].Declaration.Callers = []string{schema.GUIWidgetTypeCalls}
	gameSchema.Databases[schema.GUIWidgetTypes] = makeDatabase(schema.GUIWidgetTypes)

	return gameSchema
}

// mountTexts returns the mounts of roots with a file at each relative path of each root's texts,
// by the root's origin, and a parse that reads those texts. A file whose text is "" cannot be read.
func mountTexts(
	t *testing.T, roots []files.Root, texts map[string]map[string]string,
) (*files.Mounts, func(path string) (*jomini.Tree, error)) {
	t.Helper()

	var list []files.File
	byPath := map[string]string{}
	for _, root := range roots {
		for _, relativePath := range slices.Sorted(maps.Keys(texts[root.Origin])) {
			file := makeFile(t, root, relativePath)
			list = append(list, file)
			byPath[file.Path] = texts[root.Origin][relativePath]
		}
	}

	parse := func(path string) (*jomini.Tree, error) {
		if byPath[path] == "" {
			return nil, fs.ErrNotExist
		}

		return jomini.Parse(byPath[path]), nil
	}

	return files.NewMounts(roots, list), parse
}

func makeFile(t *testing.T, root files.Root, relativePath string) files.File {
	t.Helper()

	file, ok := files.ToFile(root, root.Folder+"/"+relativePath)
	if !ok {
		t.Fatalf("make the file %q below %q", relativePath, root.Folder)
	}

	return file
}

// describeScripted returns a definition's key with each of its parameters and the database the
// parameter names, as my_effect(TARGET:traits), and "" for nil.
func describeScripted(definition *schema.Definition) string {
	if definition == nil {
		return ""
	}

	if definition.Field == nil {
		return definition.Key
	}

	var parameters []string
	for _, key := range slices.Sorted(maps.Keys(definition.Field.Children)) {
		if database := definition.Field.Children[key].Value.Value.Database; database != "" {
			key += ":" + database
		}

		parameters = append(parameters, key)
	}

	return definition.Key + "(" + strings.Join(parameters, ",") + ")"
}
