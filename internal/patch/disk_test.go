package patch

import (
	"path/filepath"
	"slices"
	"testing"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/schema"
)

func TestReadShipped(t *testing.T) {
	for _, id := range []install.ID{install.CK3, install.Vic3, install.EU5} {
		patches, err := Read(t.TempDir(), id)
		if err != nil {
			t.Fatalf("Read(%q) returned an error: %v", id, err)
		}
		snapshot, err := ReadSnapshot(t.TempDir(), id)
		if err != nil {
			t.Fatalf("ReadSnapshot(%q) returned an error: %v", id, err)
		}

		last := patches[len(patches)-1]
		if last.Version.String() != snapshot.Version.String() || last.HasDumps != snapshot.HasDumps {
			t.Errorf("Read(%q) ends at %s, with dumps %t, want the snapshot's %s, %t",
				id, last.Version, last.HasDumps, snapshot.Version, snapshot.HasDumps)
		}
		for database, list := range schema.ParseDumps(snapshot.Dumps) {
			if len(list.Definitions) == 0 {
				t.Errorf("the snapshot of %q has dumps that list none of %s", id, database)
			}
		}

		for position, patch := range patches {
			isAfter := position == 0 || patch.Version.Compare(patches[position-1].Version) > 0
			if !isAfter || patch.Version.Compare(patch.Base) <= 0 {
				t.Errorf("Read(%q) has the patch %s from %s at %d, want each after its base and the one before it",
					id, patch.Version, patch.Base, position)
			}
			for database, differences := range patch.KeyDifferences {
				if !slices.IsSortedFunc(differences, func(a, b KeyDifference) int { return a.compareKey(b.Key) }) {
					t.Errorf("Read(%q) has the keys of %s in the patch %s out of order", id, database, patch.Version)
				}
			}
		}
	}
}

func TestReadBroken(t *testing.T) {
	folder := t.TempDir()
	want, err := Read(folder, install.Vic3)
	if err != nil {
		t.Fatalf("read the shipped patches: %v", err)
	}

	writeFile(t, folder, "vic3/"+patchesFile, "broken")
	writeFile(t, folder, "vic3/"+snapshotFile, "broken")

	got, err := Read(folder, install.Vic3)
	if err != nil || joinVersions(got) != joinVersions(want) {
		t.Errorf("Read() of a file that is broken = %q, %v, want the shipped %q", joinVersions(got), err, joinVersions(want))
	}
	if snapshot, err := ReadSnapshot(folder, install.Vic3); err != nil || len(snapshot.FileHashes) == 0 {
		t.Errorf("ReadSnapshot() of a file that is broken = %+v, %v, want the shipped one", snapshot, err)
	}
}

func TestPatches_NeedsSnapshot(t *testing.T) {
	const last = "4.1"
	tests := []struct {
		lastHasDumps bool
		version      string
		hasDumps     bool
		want         bool
	}{
		{version: "4.0", hasDumps: true},
		{version: last},
		{version: last, hasDumps: true, want: true},
		{lastHasDumps: true, version: last, hasDumps: true},
		{lastHasDumps: true, version: "4.1.1", want: true},
		{lastHasDumps: true, version: "build 27086590", hasDumps: true},
	}

	for _, test := range tests {
		patches := makePatches("4.1 from 4.0")
		patches[0].HasDumps = test.lastHasDumps
		if got := patches.NeedsSnapshot(install.ParseVersion(test.version), test.hasDumps); got != test.want {
			t.Errorf("NeedsSnapshot(%q, %t) where the dumps of %s were compared: %t = %t, want %t",
				test.version, test.hasDumps, last, test.lastHasDumps, got, test.want)
		}
	}
}

func TestWrite(t *testing.T) {
	const newTrigger = "is_bold"
	folder := t.TempDir()
	gameSchema := &schema.Schema{Game: install.Vic3}
	shippedSnapshot, err := ReadSnapshot(folder, install.Vic3)
	if err != nil {
		t.Fatalf("read the shipped snapshot: %v", err)
	}
	patches, err := Read(folder, install.Vic3)
	if err != nil {
		t.Fatalf("read the shipped patches: %v", err)
	}

	// Both versions come after every one PMT ships. The files of the last come first, and its dumps
	// after them, with one trigger more.
	const nextVersion, lastVersion = "99.0", "99.1"
	shippedVersions := joinVersions(patches)
	newDumps := map[string][]byte{triggersFile: append(slices.Clone(shippedSnapshot.Dumps[triggersFile]),
		"\n--------------------\n\n"+newTrigger+" - Is bold\nSupported Scopes: character\n"...)}
	tests := []struct {
		version     string
		dumps       map[string][]byte
		want        string
		wantBase    string
		wantTrigger bool
	}{
		{version: nextVersion, want: " 99.0", wantBase: shippedSnapshot.Version.String()},
		{version: lastVersion, want: " 99.0 99.1", wantBase: nextVersion},
		{version: lastVersion, dumps: newDumps, want: " 99.0 99.1", wantBase: nextVersion, wantTrigger: true},
	}

	for _, test := range tests {
		snapshot := &Snapshot{
			Version: install.ParseVersion(test.version), Dumps: test.dumps, HasDumps: test.dumps != nil,
			FileHashes: shippedSnapshot.FileHashes, DefinitionHashes: shippedSnapshot.DefinitionHashes,
		}
		patches, err = Write(folder, gameSchema, patches, snapshot)
		if err != nil {
			t.Fatalf("Write() of %s returned an error: %v", test.version, err)
		}

		read, err := Read(folder, install.Vic3)
		if err != nil {
			t.Fatalf("Read() after the Write() of %s returned an error: %v", test.version, err)
		}
		for name, got := range map[string]Patches{"Write()": patches, "Read() after it": read} {
			last := got[len(got)-1]
			_, _, hasTrigger := got.Lookup(schema.Triggers, newTrigger)
			isSame := joinVersions(got) == shippedVersions+test.want && last.Base.String() == test.wantBase
			if !isSame || hasTrigger != test.wantTrigger {
				t.Errorf("%s, of %s = %q, the last from %s, with the new trigger: %t, want %q, %s, %t", name, test.version,
					joinVersions(got), last.Base, hasTrigger, shippedVersions+test.want, test.wantBase, test.wantTrigger)
			}
		}

		kept, err := ReadSnapshot(folder, install.Vic3)
		if err != nil {
			t.Fatalf("ReadSnapshot() after the Write() of %s returned an error: %v", test.version, err)
		}
		if kept.Version.String() != test.version || len(kept.Dumps[triggersFile]) == 0 || kept.HasDumps != (test.dumps != nil) {
			t.Errorf("ReadSnapshot() after the Write() of %s = %s with %d bytes of triggers, its own: %t",
				test.version, kept.Version, len(kept.Dumps[triggersFile]), kept.HasDumps)
		}
	}
}

func writeFile(t *testing.T, folder, relativePath, text string) {
	t.Helper()

	if err := files.WriteContent(filepath.Join(folder, relativePath), []byte(text)); err != nil {
		t.Fatalf("write %s: %v", relativePath, err)
	}
}
