// The gen command writes the backup of each game's dumps that PMT ships, shipped/<game>.gob, from
// the dumps of the game's install the stores know. For each game it is given, as ck3, vic3 or eu5,
// it writes the backup again where the install's dumps are newer than it or of another version,
// and prints a line that says what it did. It refuses dumps older than the install's last update,
// which describe the version before.
//
// It is run in internal/schema/build, by go generate or as:
//
//	go run ./gen ck3 vic3 eu5
package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"paradox-modding-tools/internal/game"
	"paradox-modding-tools/internal/schema/build"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run writes the backup of each game named on the command line.
func run() error {
	if len(os.Args) < 2 {
		return errors.New("give the games whose backup to write: ck3, vic3 or eu5")
	}

	for _, id := range os.Args[1:] {
		line, err := writeBackup(game.ID(id))
		if err != nil {
			return fmt.Errorf("%s: %w", id, err)
		}

		fmt.Printf("%s: %s\n", id, line)
	}

	return nil
}

// writeBackup writes a game's backup from its first install's dumps where they are newer than the
// shipped one or of another version, and returns a line that says what it did.
func writeBackup(id game.ID) (string, error) {
	// how a game is made to write its dumps
	const makeDumps = "start the game with its debug flag (PMT's Launch does), run script_docs and " +
		"dump_data_types in its console, then run this again"

	installedGame, ok := game.LookupGame(id)
	if !ok {
		return "", errors.New("no such game: give ck3, vic3 or eu5")
	}

	installs := installedGame.ListInstalls()
	if len(installs) == 0 {
		return "skipped: no store knows an install of the game", nil
	}

	install := installs[0]
	dumps, err := build.ReadDumps(installedGame.ListDumpFolders(install.Folder))
	if err != nil {
		return "", err
	}

	if len(dumps.Definitions) == 0 || len(dumps.DataTypes) == 0 {
		return "no dumps: " + makeDumps, nil
	}

	if updatedAt := game.ReadInstallUpdatedAt(install.Folder); updatedAt.After(dumps.WrittenAt) {
		return fmt.Sprintf("the game was updated on %s, after its dumps of %s: %s", updatedAt.Format(time.DateOnly),
			dumps.WrittenAt.Format(time.DateOnly), makeDumps), nil
	}

	if install.Version.String() == "" {
		return "skipped: the install's version is not known", nil
	}

	dumps.Version = install.Version
	shipped, isShipped := build.ReadShipped(id)
	if isShipped && shipped.Version.String() == dumps.Version.String() && !dumps.WrittenAt.After(shipped.WrittenAt) {
		return "up to date, dumps of " + shipped.WrittenAt.Format(time.DateOnly), nil
	}

	if err := build.WriteShipped(filepath.Join("shipped", string(id)+".gob"), *dumps); err != nil {
		return "", err
	}

	return fmt.Sprintf("written from the dumps of %s, version %s: %d effects, triggers and event targets, %d data types",
		dumps.WrittenAt.Format(time.DateOnly), dumps.Version, len(dumps.Definitions), len(dumps.DataTypes)), nil
}
