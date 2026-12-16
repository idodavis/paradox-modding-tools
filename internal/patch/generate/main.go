// The generate command keeps what PMT ships of each game's patches up to date. For every whole
// install of the three games that a store knows of, it builds the schema from the game's own files
// and dumps and prints each of PMT's facts that no longer holds. Where the install's version is
// newer than the last one shipped, or that version's dumps have come since, it writes the version's
// patch and its snapshot to shipped, in a folder for each game.
//
// It is run by go generate, from the patch package:
//
//	go generate ./internal/patch
package main

import (
	"errors"
	"fmt"
	"log"
	"os"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/index"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/patch"
	"paradox-modding-tools/internal/schema"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run writes the patches of each game's installs, and returns an error where one cannot be read or
// written.
func run() error {
	cacheFolder, err := os.MkdirTemp("", "pmt-generate-*")
	if err != nil {
		return err
	}
	// A temporary folder that stays is the system's to clear.
	defer func() { _ = os.RemoveAll(cacheFolder) }()

	for _, id := range []install.ID{install.CK3, install.Vic3, install.EU5} {
		game, ok := install.LookupGame(id)
		if !ok {
			return fmt.Errorf("no game %s", id)
		}

		for _, gameInstall := range install.ListInstalls(game) {
			summary, err := writePatch(game, gameInstall, cacheFolder)
			if err != nil {
				return fmt.Errorf("%s: %w", gameInstall.Folder, err)
			}

			fmt.Printf("%s %s: %s\n", game.ShortName, gameInstall.Version, summary)
		}
	}

	return nil
}

// writePatch writes the patch and the snapshot of an install's version to shipped, and returns what
// it did, in words.
func writePatch(game *install.Game, gameInstall install.Install, cacheFolder string) (string, error) {
	const shippedFolder = "shipped"

	if gameInstall.InstallState != install.InstallWhole {
		return "left out, since the store is not done with its files", nil
	}

	roots, err := install.ListInstallRoots(game, gameInstall.Folder)
	if err != nil {
		return "", err
	}

	mounts, err := files.Mount(roots)
	if err != nil {
		return "", err
	}

	updatedAt := install.ReadInstallUpdatedAt(gameInstall.Folder)
	dumps := schema.ReadDumps(install.ListDumpFolders(game, gameInstall.Folder), updatedAt)
	gameSchema, err := schema.Build(game, gameInstall.Version.String(), dumps.Files, mounts.Files, cacheFolder)
	if err != nil {
		return "", err
	}

	for _, staleFact := range gameSchema.StaleFacts {
		fmt.Printf("%s: %s\n", game.ShortName, staleFact)
	}

	if !dumps.IsCurrent {
		fmt.Printf("%s: its dumps are older than its files\n", game.ShortName)

		dumps.Files = nil
	}

	patches, err := patch.Read(shippedFolder, game.ID)
	if err != nil {
		return "", err
	}

	if !patches.NeedsSnapshot(gameInstall.Version, dumps.IsCurrent) {
		return "nothing to add", nil
	}

	var indexes []*index.Index
	for root := range mounts.Roots {
		options := index.ScanOptions{Languages: []loc.Language{loc.BaseLanguage}, CacheFolder: cacheFolder}
		indexes = append(indexes, index.Scan(gameSchema, mounts, root, options))
	}

	snapshot := patch.ToSnapshot(gameInstall.Version, dumps.Files, mounts, indexes)
	patches, err = patch.Write(shippedFolder, gameSchema, patches, snapshot)
	if err != nil {
		return "", errors.Join(errors.New("its patch is not whole on disk"), err)
	}

	last, keys := patches[len(patches)-1], 0
	for _, differences := range last.KeyDifferences {
		keys += len(differences)
	}

	return fmt.Sprintf("patch written from %s: %d keys, %d files",
		last.Base, keys, len(last.AddedFiles)+len(last.ChangedFiles)+len(last.RemovedFiles)), nil
}
