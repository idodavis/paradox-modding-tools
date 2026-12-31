package patch

import (
	"bytes"
	"embed"
	"encoding/gob"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/engine/schema"
	"paradox-modding-tools/internal/files"
)

const (
	digestFile      = "digest.gob"
	shaFile         = "sha.txt"
	localFile       = "local.gob"
	dumpsFile       = "dumps-%s.gob"
	snapshotsFolder = "snapshots"
	snapshotExt     = ".gob"
)

//go:embed shipped/*.gob
var histories embed.FS

// ResolveFolder returns the folder in PMT's own that holds the patches and snapshots of row. It is
// no cache: a snapshot of a version that is no longer installed cannot be made again.
func ResolveFolder(appFolder string, row *game.Game) string {
	return filepath.Join(appFolder, "patches", row.ID)
}

// ResolveDumpsFile returns the path of a version's digest dumps inside folder.
func ResolveDumpsFile(folder, version string) string {
	return filepath.Join(folder, fmt.Sprintf(dumpsFile, version))
}

// LoadHistory decodes the embedded patch history shipped for gameID.
func LoadHistory(gameID string) ([]Patch, error) {
	content, err := histories.ReadFile("shipped/" + gameID + ".gob")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	var history []Patch
	if err := gob.NewDecoder(bytes.NewReader(content)).Decode(&history); err != nil {
		return nil, fmt.Errorf("decode shipped patches of %s: %w", gameID, err)
	}

	return history, nil
}

// Load merges cached digest patches, shipped history and local snapshot patches for gameID.
func Load(folder, gameID string) Patches {
	digest, _ := files.ReadGob[[]Patch](filepath.Join(folder, digestFile))
	history, _ := LoadHistory(gameID)
	local, _ := files.ReadGob[[]Patch](filepath.Join(folder, localFile))

	return Merge(digest, history, local)
}

// FindAsked returns when GitHub was last checked for the digest's newest commit, or zero if the
// cached digest is absent or unreadable.
func FindAsked(folder string) time.Time {
	stat, err := os.Stat(filepath.Join(folder, shaFile))
	if _, ok := files.ReadGob[[]Patch](filepath.Join(folder, digestFile)); err != nil || !ok {
		return time.Time{}
	}

	return stat.ModTime()
}

// SetAsked updates the cached digest commit timestamp to now.
func SetAsked(folder string) error {
	now := time.Now()

	return os.Chtimes(filepath.Join(folder, shaFile), now, now)
}

// IsCurrent reports whether folder already holds the digest at head and dump files for every
// matching installed version.
func IsCurrent(folder, head string, installs []string) bool {
	sha, err := os.ReadFile(filepath.Join(folder, shaFile))
	digest, ok := files.ReadGob[[]Patch](filepath.Join(folder, digestFile))
	if err != nil || string(sha) != head || !ok {
		return false
	}

	for _, item := range digest {
		for _, install := range installs {
			if game.IsInstalled(item.Version, install) && !files.IsFile(ResolveDumpsFile(folder, install)) {
				return false
			}
		}
	}

	return true
}

// WriteDigest writes a fetched digest's patches, installed-version dump caches and commit hash to
// folder, pruning stale version dump files.
func WriteDigest(
	folder, head string, patches Patches, dumps map[string]*schema.Dumps,
) error {
	keptFiles := make(map[string]bool, len(dumps))
	for install, installDumps := range dumps {
		file := ResolveDumpsFile(folder, install)
		keptFiles[file] = true
		if _, ok := files.ReadGob[*schema.Dumps](file); ok {
			continue
		}

		if err := files.WriteGob(file, installDumps); err != nil {
			return err
		}
	}

	stale, _ := filepath.Glob(ResolveDumpsFile(folder, "*"))
	for _, file := range stale {
		if !keptFiles[file] {
			// Stale dump files locked on Windows are cleaned up on a later refresh.
			_ = os.Remove(file)
		}
	}

	if err := files.WriteGob(filepath.Join(folder, digestFile), []Patch(patches)); err != nil {
		return err
	}

	return files.WriteAtomic(filepath.Join(folder, shaFile), []byte(head))
}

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
	var versions []string
	for _, child := range children {
		// A write that was cut off leaves a file with a number after the ending.
		if version, ok := strings.CutSuffix(child.Name(), ending); ok {
			versions = append(versions, version)
		}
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
