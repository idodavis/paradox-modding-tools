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
	"time"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/schema"
)

const (
	digestFile = "digest.gob"
	shaFile    = "sha.txt"
	localFile  = "local.gob"
	dumpsFile  = "dumps-%s.gob"
)

//go:embed shipped/*.gob
var histories embed.FS

// ResolveFolder returns the cache folder holding patches and snapshots for row.
func ResolveFolder(cacheFolder string, row *game.Game) string {
	return filepath.Join(cacheFolder, "patches", row.ID)
}

// ResolveDumpsFile returns the cached digest dumps path for version inside folder.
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
