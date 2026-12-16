package patch

import (
	"strings"
	"testing"

	"paradox-modding-tools/internal/install"
)

// The database and the keys that the tests of the package change.
const (
	traits   = "traits"
	oldKey   = "brave"
	newKey   = "bold"
	lastKey  = "daring"
	otherKey = "calm"
)

func TestPatches_Lookup(t *testing.T) {
	const base, last = "1.1", "1.2"
	patches := makePatches(base+" from 1.0", last+" from 1.1")
	patches[0].KeyDifferences = map[string][]KeyDifference{traits: {
		{Key: oldKey, Difference: DifferenceRenamed, Replacement: newKey},
		{Key: otherKey, Difference: DifferenceAdded},
	}}
	patches[1].KeyDifferences = map[string][]KeyDifference{traits: {
		{Key: newKey, Difference: DifferenceRenamed, Replacement: lastKey},
		{Key: otherKey, Difference: DifferenceChanged},
	}}

	tests := []struct {
		database        string
		key             string
		want            string
		wantReplacement string
		wantVersion     string
	}{
		{database: traits, key: oldKey, want: DifferenceRenamed, wantReplacement: lastKey, wantVersion: base},
		{database: traits, key: newKey, want: DifferenceRenamed, wantReplacement: lastKey, wantVersion: last},
		{database: traits, key: otherKey, want: DifferenceChanged, wantVersion: last},
		{database: traits, key: lastKey},
		{database: "events", key: otherKey},
	}

	for _, test := range tests {
		got, version, ok := patches.Lookup(test.database, test.key)
		isSame := got.Difference == test.want && got.Replacement == test.wantReplacement && version.String() == test.wantVersion
		if !isSame || ok != (test.want != "") {
			t.Errorf("Lookup(%q, %q) = %+v, %q, %t, want %q, the replacement %q and %q",
				test.database, test.key, got, version, ok, test.want, test.wantReplacement, test.wantVersion)
		}
	}
}

func TestPatches_LookupFile(t *testing.T) {
	const changedPath, gonePath = "common/changed.txt", "common/gone.txt"
	patches := makePatches("2.1 from 2.0", "2.2 from 2.1", "2.3 from 2.2")
	patches[0].AddedFiles = []string{changedPath, gonePath}
	patches[1].ChangedFiles, patches[1].RemovedFiles = []string{changedPath}, []string{gonePath}
	patches[2].AddedFiles = []string{"common/a.txt", gonePath}

	tests := []struct {
		relativePath string
		want         string
		wantVersion  string
	}{
		{relativePath: changedPath, want: DifferenceChanged, wantVersion: "2.2"},
		{relativePath: gonePath, want: DifferenceAdded, wantVersion: "2.3"},
		{relativePath: "common/kept.txt"},
	}

	for _, test := range tests {
		got, version, ok := patches.LookupFile(test.relativePath)
		if got != test.want || version.String() != test.wantVersion || ok != (test.want != "") {
			t.Errorf("LookupFile(%q) = %q, %q, %t, want %q, %q",
				test.relativePath, got, version, ok, test.want, test.wantVersion)
		}
	}
}

func TestPatches_ListVersionRange(t *testing.T) {
	// The history has a gap before 1.6, as CK3's has before 1.19.
	const installed = "1.7"
	patches := makePatches("1.4 from 1.3", "1.5 from 1.4", "1.6.1 from 1.6",
		"1.7-openbeta from 1.6.1", "1.7 from 1.6.1", "1.8-openbeta from 1.7")

	tests := []struct {
		modVersion     string
		installVersion string
		want           string
		wantOK         bool
	}{
		{modVersion: "1.3", installVersion: installed, want: "1.4 1.5 1.6.1 1.7", wantOK: true},
		{modVersion: "1.4.2", installVersion: installed, want: "1.5 1.6.1 1.7", wantOK: true},
		{modVersion: "1.6.*", installVersion: installed, want: "1.6.1 1.7", wantOK: true},
		{modVersion: "1.3.*", installVersion: "1.5", want: "1.4 1.5", wantOK: true},
		{modVersion: "1.7.*", installVersion: installed, wantOK: true},
		{modVersion: "1.5.1", installVersion: installed},
		{modVersion: "1.2", installVersion: installed},
		{modVersion: "1.9", installVersion: installed},
		{modVersion: "1.6", installVersion: "build 27086590"},
		{modVersion: "", installVersion: installed},
	}

	for _, test := range tests {
		modVersion, installVersion := install.ParseVersion(test.modVersion), install.ParseVersion(test.installVersion)
		list, ok := patches.ListVersionRange(modVersion, installVersion)
		if got := joinVersions(list); got != test.want || ok != test.wantOK {
			t.Errorf("ListVersionRange(%q, %q) = %q, %t, want %q, %t",
				test.modVersion, test.installVersion, got, ok, test.want, test.wantOK)
		}
	}
}

func TestPatches_ListVersionRangeNoRelease(t *testing.T) {
	patches := makePatches("3.1 from 3.0", "3.2-openbeta from 3.1")

	// An install on an open beta says only the number of the version to come.
	const want = "3.1 3.2-openbeta"
	list, ok := patches.ListVersionRange(install.ParseVersion("3.0"), install.ParseVersion("3.2"))
	if got := joinVersions(list); got != want || !ok {
		t.Errorf("ListVersionRange() of an install on an open beta = %q, %t, want %q, true", got, ok, want)
	}
}

// makePatches returns an empty patch for each version and its base, written as "1.1 from 1.0".
func makePatches(versions ...string) Patches {
	var patches Patches
	for _, text := range versions {
		version, base, _ := strings.Cut(text, " from ")
		patches = append(patches, Patch{Version: install.ParseVersion(version), Base: install.ParseVersion(base)})
	}

	return patches
}

// joinVersions returns the versions of patches with a space between them.
func joinVersions(patches Patches) string {
	var versions []string
	for _, patch := range patches {
		versions = append(versions, patch.Version.String())
	}

	return strings.Join(versions, " ")
}
