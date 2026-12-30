package patch

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/lang"
	"paradox-modding-tools/internal/schema"
)

const (
	snapshotsFolder = "snapshots"
	snapshotExt     = ".gob"
)

// Snapshot stores one game version's dumps, defined keys, statement hashes and file content hashes
// for diffing against a subsequent update.
type Snapshot struct {
	Dumps   *schema.Dumps
	Defined map[string][]string
	Texts   map[string][]uint32
	Hashes  map[string]string
}

// BuildSnapshot builds a Snapshot from an install's current dumps and scanned index.
func BuildSnapshot(dumps *schema.Dumps, install *index.Index) Snapshot {
	hashes := make(map[string]string)
	for pos, file := range install.Files {
		if file.Hash != "" && install.IsLoaded(int32(pos)) {
			hashes[file.RelativePath] = file.Hash
		}
	}

	defined, texts := install.ListDefinedKeys()

	return Snapshot{
		Dumps:   dumps,
		Defined: defined,
		Texts:   texts,
		Hashes:  hashes,
	}
}

// CompareSnapshots diffs current against old to produce a local Patch from base to version.
func CompareSnapshots(
	base, version string, old, current Snapshot, language *lang.Schema,
) Patch {
	item := Patch{
		Version:     version,
		Base:        base,
		Local:       true,
		DumpChanges: schema.CompareDumps(old.Dumps, current.Dumps, language),
	}
	if old.Defined == nil {
		return item
	}

	item.DefinitionChanges = schema.CompareKeys(old.Defined, current.Defined, old.Texts, current.Texts)
	differs := func(earlier, latest string) bool { return earlier != latest }
	for rel, status := range schema.Compare(old.Hashes, current.Hashes, differs) {
		item.GameFiles = append(item.GameFiles, GameFile{RelativePath: rel, Status: status})
	}

	slices.SortFunc(item.GameFiles, CompareFiles)

	return item
}

// WriteSnapshot persists current under folder, diffing against the latest earlier snapshot to
// update local.gob and pruning snapshots of uninstalled versions once current carries fresh dumps.
func WriteSnapshot(
	folder, version string, current Snapshot, installs []string, language *lang.Schema,
) error {
	sub := filepath.Join(folder, snapshotsFolder)
	others := slices.DeleteFunc(listVersions(sub, snapshotExt), func(other string) bool {
		return other == version
	})
	if base, ok := findLatest(others, version); ok {
		old, _ := files.ReadGob[Snapshot](filepath.Join(sub, base+snapshotExt))
		local, _ := files.ReadGob[[]Patch](filepath.Join(folder, localFile))
		local = Put(local, CompareSnapshots(base, version, old, current, language))
		if err := files.WriteGob(filepath.Join(folder, localFile), local); err != nil {
			return err
		}
	}

	target := filepath.Join(sub, version+snapshotExt)
	if err := files.WriteGob(target, current); err != nil || current.Dumps == nil {
		return err
	}

	for _, other := range others {
		if !slices.Contains(installs, other) {
			// Locked snapshot files are retried on the next workspace open.
			_ = os.Remove(filepath.Join(sub, other+snapshotExt))
		}
	}

	return nil
}

func listVersions(folder, ending string) []string {
	children, _ := os.ReadDir(folder)
	versions := make([]string, len(children))
	for pos, child := range children {
		versions[pos] = strings.TrimSuffix(child.Name(), ending)
	}

	return versions
}

func findLatest(versions []string, limit string) (string, bool) {
	older := slices.DeleteFunc(slices.Clone(versions), func(ver string) bool {
		return game.CompareVersions(ver, limit) > 0
	})
	if limit == "" || len(older) == 0 {
		return "", false
	}

	return slices.MaxFunc(older, game.CompareVersions), true
}
