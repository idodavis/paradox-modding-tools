package patch

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/schema"
)

// The localization key and the two dump files that the tests of the package compare, and the lines
// that open a dump file.
const (
	textKey       = "trait_brave"
	modifiersFile = "modifiers.log"
	triggersFile  = "triggers.log"
	dumpOpening   = "Documentation:\n\n--------------------\n\n"
)

func TestToSnapshot(t *testing.T) {
	game, _ := install.LookupGame(install.CK3)
	gameFolder, dlcFolder := t.TempDir(), t.TempDir()
	const traitsPath, textPath = "common/traits/00_traits.txt", "localization/english/traits_l_english.yml"
	writeFile(t, gameFolder, traitsPath, "hidden = { }\n")
	writeFile(t, gameFolder, "common/scripted_triggers/00_triggers.txt", "is_calm = { always = yes }\n")
	writeFile(t, gameFolder, "events/feast.txt",
		"namespace = feast\nscripted_trigger is_guest = { always = yes }\nfeast.1 = { type = character_event }\n")
	writeFile(t, gameFolder, textPath, "\xEF\xBB\xBFl_english:\n trait_brave: \"Brave\"\n")
	writeFile(t, gameFolder, "localization/french/traits_l_french.yml", "\xEF\xBB\xBFl_french:\n trait_bold: \"Hardi\"\n")
	writeFile(t, dlcFolder, traitsPath, "brave = { cost = 10 }\n")

	mounts, err := files.Mount([]files.Root{{Folder: gameFolder, Origin: "game"}, {Folder: dlcFolder, Origin: "dlc"}})
	if err != nil {
		t.Fatalf("mount the game: %v", err)
	}
	gameSchema, err := schema.Build(game, "1.0", nil, mounts.Files, t.TempDir())
	if err != nil {
		t.Fatalf("build the schema: %v", err)
	}
	var indexes []*index.Index
	for root := range mounts.Roots {
		indexes = append(indexes, index.Scan(gameSchema, mounts, root, index.ScanOptions{CacheFolder: t.TempDir()}))
	}

	snapshot := ToSnapshot(install.ParseVersion("1.0"), nil, mounts, indexes)

	// Whether a key has a hash, by its database and key.
	got := map[string]map[string]bool{}
	for database, hashes := range snapshot.DefinitionHashes {
		got[database] = map[string]bool{}
		for key, hash := range hashes {
			got[database][key] = hash != 0
		}
	}
	want := map[string]map[string]bool{
		traits:                   {oldKey: true},
		"scripted_triggers":      {"is_calm": true},
		"events":                 {"feast.1": true},
		schema.ValueLocalization: {textKey: false},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("ToSnapshot() kept the definitions, each with whether it has a hash (-want +got):\n%s", diff)
	}

	wantFiles := []string{"common/scripted_triggers/00_triggers.txt", traitsPath, "events/feast.txt", textPath}
	for _, relativePath := range wantFiles {
		if snapshot.FileHashes[relativePath] == "" {
			t.Errorf("ToSnapshot() kept no hash of %s", relativePath)
		}
	}
	if len(snapshot.FileHashes) != len(wantFiles) || snapshot.HasDumps {
		t.Errorf("ToSnapshot() kept the files %v and HasDumps %t, want %q and false",
			snapshot.FileHashes, snapshot.HasDumps, wantFiles)
	}
}

func TestCompare(t *testing.T) {
	const changedPath = "changed.txt"
	before := &Snapshot{
		Version: install.ParseVersion("1.0"),
		Dumps:   map[string][]byte{triggersFile: []byte(dumpOpening + "is_adult - Is an adult\nSupported Scopes: character\n")},
		DefinitionHashes: map[string]map[string]uint64{
			traits:                   {oldKey: 1, otherKey: 2, "craven": 3},
			schema.ValueLocalization: {textKey: 0, "trait_old": 0},
		},
		FileHashes: map[string]string{"same.txt": "1", changedPath: "2", "gone.txt": "3"},
	}
	after := &Snapshot{
		Version: install.ParseVersion("1.1"),
		Dumps:   map[string][]byte{triggersFile: []byte(dumpOpening + "is_adult - Is an adult\nSupported Scopes: none\n")},
		DefinitionHashes: map[string]map[string]uint64{
			traits:                   {oldKey: 1, otherKey: 4, "wrathful": 5},
			schema.ValueLocalization: {textKey: 0, "trait_new": 0},
		},
		FileHashes: map[string]string{"same.txt": "1", changedPath: "4", "new.txt": "5"},
	}

	want := Patch{
		Version: after.Version, Base: before.Version,
		KeyDifferences: map[string][]KeyDifference{
			traits: {
				{Key: otherKey, Difference: DifferenceChanged},
				{Key: "craven", Difference: DifferenceRemoved},
				{Key: "wrathful", Difference: DifferenceAdded},
			},
			schema.ValueLocalization: {
				{Key: "trait_new", Difference: DifferenceAdded},
				{Key: "trait_old", Difference: DifferenceRemoved},
			},
		},
		AddedFiles: []string{"new.txt"}, ChangedFiles: []string{changedPath}, RemovedFiles: []string{"gone.txt"},
	}
	got := Compare(&schema.Schema{}, before, after)
	if diff := cmp.Diff(want, got, cmp.Comparer(isSameVersion)); diff != "" {
		t.Errorf("Compare() with no dumps of the version's own (-want +got):\n%s", diff)
	}

	after.HasDumps, want.HasDumps = true, true
	beforeField := schema.ParseDumps(before.Dumps)[schema.Triggers].Definitions["is_adult"]
	afterField := schema.ParseDumps(after.Dumps)[schema.Triggers].Definitions["is_adult"]
	want.KeyDifferences[schema.Triggers] = []KeyDifference{{
		Key: beforeField.Key, Difference: DifferenceChanged,
		ChangedFacts: []string{"scopes"}, Before: beforeField, After: afterField,
	}}
	got = Compare(&schema.Schema{}, before, after)
	if diff := cmp.Diff(want, got, cmp.Comparer(isSameVersion)); diff != "" {
		t.Errorf("Compare() with the version's own dumps (-want +got):\n%s", diff)
	}
}

func TestCompareDefinitions_NewDatabase(t *testing.T) {
	const geneTemplates, addedDatabase = "gene_templates", "rite_types"
	gameSchema := &schema.Schema{Databases: map[string]*schema.Database{
		geneTemplates: {Key: geneTemplates, Folder: "common/genes"},
		addedDatabase: {Key: addedDatabase, Folder: "common/religion/rite_types"},
	}}
	before := &Snapshot{
		DefinitionHashes: map[string]map[string]uint64{"read_no_more": {oldKey: 1}},
		FileHashes:       map[string]string{"common/genes/00_genes.txt": "1", "common/religion/religions/a.txt": "2"},
	}
	after := &Snapshot{
		DefinitionHashes: map[string]map[string]uint64{geneTemplates: {"nose": 1}, addedDatabase: {"latin": 2}},
		FileHashes:       map[string]string{"common/genes/00_genes.txt": "1", "common/religion/rite_types/a.txt": "3"},
	}

	want := map[string][]KeyDifference{addedDatabase: {{Key: "latin", Difference: DifferenceAdded}}}
	if diff := cmp.Diff(want, compareDefinitions(gameSchema, before, after)); diff != "" {
		t.Errorf("compareDefinitions() of a database PMT reads anew, one the game added and one PMT reads no more "+
			"(-want +got):\n%s", diff)
	}
}

func TestJoinRenamed(t *testing.T) {
	isChanged := func(before, after uint64) bool { return before != after }
	bothKeys := []KeyDifference{{Key: newKey, Difference: DifferenceAdded}, {Key: oldKey, Difference: DifferenceRemoved}}

	tests := []struct {
		name   string
		before map[string]uint64
		after  map[string]uint64
		want   []KeyDifference
	}{
		{
			name: "same_definition", before: map[string]uint64{oldKey: 1}, after: map[string]uint64{newKey: 1},
			want: []KeyDifference{{Key: oldKey, Difference: DifferenceRenamed, Replacement: newKey}},
		},
		{
			name: "another_definition", before: map[string]uint64{oldKey: 1}, after: map[string]uint64{newKey: 2},
			want: bothKeys,
		},
		{
			name: "no_hash", before: map[string]uint64{oldKey: 0}, after: map[string]uint64{newKey: 0},
			want: bothKeys,
		},
		{
			name: "held_by_a_key_that_stays", before: map[string]uint64{oldKey: 1, otherKey: 1},
			after: map[string]uint64{newKey: 1, otherKey: 1}, want: bothKeys,
		},
		{
			name: "held_by_a_key_that_changed", before: map[string]uint64{oldKey: 1, newKey: 2},
			after: map[string]uint64{newKey: 1},
			want:  []KeyDifference{{Key: newKey, Difference: DifferenceChanged}, {Key: oldKey, Difference: DifferenceRemoved}},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := joinRenamed(compareKeys(test.before, test.after, isChanged), test.before, test.after)
			if diff := cmp.Diff(test.want, got); diff != "" {
				t.Errorf("joinRenamed() of %v and %v (-want +got):\n%s", test.before, test.after, diff)
			}
		})
	}
}

func TestJoinDumps(t *testing.T) {
	const bothKey = "on_birth"
	field := &schema.Field{Key: bothKey}
	differences := map[string][]KeyDifference{schema.OnActions: {{Key: bothKey, Difference: DifferenceChanged}}}
	dumps := map[string][]KeyDifference{schema.OnActions: {
		{Key: "on_age", Difference: DifferenceRemoved, Before: field},
		{Key: bothKey, Difference: DifferenceAdded, After: field},
	}}

	want := map[string][]KeyDifference{schema.OnActions: {
		{Key: "on_age", Difference: DifferenceRemoved, Before: field},
		{Key: bothKey, Difference: DifferenceChanged, After: field},
	}}
	if diff := cmp.Diff(want, joinDumps(differences, dumps)); diff != "" {
		t.Errorf("joinDumps() of a list that is also a folder's database (-want +got):\n%s", diff)
	}
}

func TestCompareDumps(t *testing.T) {
	const relations = "scripted_relations"
	gameSchema := &schema.Schema{Databases: map[string]*schema.Database{
		relations: {Key: relations, Triggers: []string{"has_relation_" + schema.KeyPlace}},
	}}
	// The later version defines one more relation.
	definitionsBefore := map[string]map[string]uint64{relations: {"rival": 1}}
	definitionsAfter := map[string]map[string]uint64{relations: {"rival": 1, "friend": 2}}
	const oldTrigger, newTrigger = "has_relation_rival - Is a rival\n", "has_relation_friend - Is a friend\n"

	tests := []struct {
		name   string
		file   string
		before string
		after  string
		want   map[string][]string
	}{
		{
			name: "key_a_definition_makes", file: triggersFile,
			before: dumpOpening + oldTrigger,
			after:  dumpOpening + oldTrigger + "\n--------------------\n\n" + newTrigger,
		},
		{
			name: "key_no_definition_makes", file: triggersFile,
			before: dumpOpening + oldTrigger, after: dumpOpening + "has_relation_foe - Is a foe\n",
			want: map[string][]string{schema.Triggers: {"removed has_relation_%s", "added has_relation_foe"}},
		},
		{
			name: "list_one_side_lacks", file: triggersFile,
			after: dumpOpening + oldTrigger,
		},
		{
			name: "modifiers_each_by_name", file: modifiersFile,
			before: "Tag: tax, Categories: county\n", after: "Tag: levy, Categories: county\n",
			want: map[string][]string{schema.Modifiers: {"added levy", "removed tax"}},
		},
		{
			name: "modifiers_with_placeholders_on_one_side", file: modifiersFile,
			before: "Tag: norse_opinion, Categories: character\n", after: "Tag: $CULTURE$_opinion, Categories: character\n",
		},
		{
			name: "data_function", file: "data_types_common.txt",
			before: "Character.GetName\nDefinition type: Function\nReturn type: CString\n",
			after:  "Character.GetName( Arg0 )\nDefinition type: Function\nReturn type: CString\n",
			want:   map[string][]string{schema.DataTypes: {"changed Character.GetName"}},
		},
		{
			name: "custom_localization", file: "custom_localization.log",
			before: dumpOpening + "GetHeir:\nScope: character\n", after: dumpOpening + "GetRuler:\nScope: character\n",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			before := &Snapshot{Dumps: map[string][]byte{test.file: []byte(test.before)}, DefinitionHashes: definitionsBefore}
			after := &Snapshot{Dumps: map[string][]byte{test.file: []byte(test.after)}, DefinitionHashes: definitionsAfter}

			var got map[string][]string
			for database, differences := range compareDumps(gameSchema, before, after) {
				got = map[string][]string{}
				for _, difference := range differences {
					got[database] = append(got[database], difference.Difference+" "+difference.Key)
				}
			}
			if diff := cmp.Diff(test.want, got); diff != "" {
				t.Errorf("compareDumps() of %q and %q (-want +got):\n%s", test.before, test.after, diff)
			}
		})
	}
}

func TestFindStarKey(t *testing.T) {
	gameSchema := &schema.Schema{Databases: map[string]*schema.Database{
		"goods":   {Key: "goods", Modifiers: []string{"%s_cost"}},
		"laws":    {Key: "laws", Modifiers: []string{schema.KeyPlace}},
		"schools": {Key: "schools", Modifiers: []string{"%s_upgrade_cost", "b_%s_cost"}},
		"terrain": {Key: "terrain", Modifiers: []string{"a_%s_cost"}},
	}}
	// Each of these names a definition of every database.
	names := map[string]bool{"iron": true, "iron_upgrade": true, "a_iron": true, "law": true}
	isDefined := func(_, key string) bool { return names[key] }

	tests := []struct {
		list string
		key  string
		want string
	}{
		{list: schema.Modifiers, key: "iron_cost", want: "%s_cost"},
		{list: schema.Modifiers, key: "iron_upgrade_cost", want: "%s_upgrade_cost"},
		{list: schema.Modifiers, key: "a_iron_cost", want: "a_%s_cost"},
		{list: schema.Modifiers, key: "gold_cost"},
		{list: schema.Modifiers, key: "law"},
		{list: schema.Triggers, key: "iron_cost"},
	}

	for _, test := range tests {
		if got, ok := findStarKey(gameSchema, test.list, test.key, isDefined); got != test.want || ok != (test.want != "") {
			t.Errorf("findStarKey(%q, %q) = %q, %t, want %q", test.list, test.key, got, ok, test.want)
		}
	}
}

func isSameVersion(version, other install.Version) bool { return version.String() == other.String() }
