// The generate command refreshes the embedded console dump backups in shipped/<game>.gob and
// appends new version diffs to ../patch/shipped/<game>.gob.
//
// Set PMT_TEST_INSTALL_<GAME> to each game's install root and PMT_TEST_DOCUMENTS to the Documents
// folder the games write in, and run 'go generate' in internal/engine/schema.
package main

import (
	"bytes"
	"encoding/gob"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/engine/index"
	"paradox-modding-tools/internal/engine/lang"
	"paradox-modding-tools/internal/engine/patch"
	"paradox-modding-tools/internal/engine/schema"
	"paradox-modding-tools/internal/files"
)

const makeDumps = "start the game with its debug flag and run script_docs and dump_data_types " +
	"in its console, then run this again"

const (
	dumpsFolder   = "shipped"
	historyFolder = "../patch/shipped"
	stateFolder   = "gen/state"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	for _, id := range os.Args[1:] {
		line, err := refresh(id)
		if err != nil {
			return fmt.Errorf("%s: %w", id, err)
		}

		fmt.Printf("%s: %s\n", id, line)
	}

	return nil
}

func lookupInstall(id string) (*game.Game, string, string, error) {
	row := game.LookupGame(id)
	if row == nil {
		return nil, "", "", errors.New("no such game")
	}

	variable := "PMT_TEST_INSTALL_" + strings.ToUpper(id)

	return row, variable, os.Getenv(variable), nil
}

func refresh(id string) (string, error) {
	const documentsVariable = "PMT_TEST_DOCUMENTS"

	row, variable, install, err := lookupInstall(id)
	documents := os.Getenv(documentsVariable)
	switch {
	case err != nil:
		return "", err
	case install == "":
		return "skipped: " + variable + " is not set", nil
	case documents == "":
		return "skipped: " + documentsVariable + " is not set", nil
	}

	dumpFolders := row.FindDumpFolders(documents, install)
	dumps, err := schema.ReadDumps(dumpFolders)
	if err != nil || len(dumps.Symbols) == 0 || len(dumps.DataTypes) == 0 {
		return "no dumps: " + makeDumps, nil
	}

	if updated := game.ReadInstallUpdatedAt(install); updated.After(dumps.WrittenAt) {
		return fmt.Sprintf("the game was updated on %s, after its dumps of %s: %s",
			updated.Format(time.DateOnly), dumps.WrittenAt.Format(time.DateOnly), makeDumps), nil
	}

	dumps.Version = row.ReadVersion(documents, install)
	if dumps.Version == "" {
		return "skipped: the install's version is not known", nil
	}

	shipped, _ := schema.LoadShipped(id)
	if shipped != nil && shipped.Version == dumps.Version && !dumps.WrittenAt.After(shipped.WrittenAt) {
		return "up to date, dumps of " + shipped.WrittenAt.Format(time.DateOnly), nil
	}

	return rebuild(row, install, dumpFolders, dumps, shipped)
}

func rebuild(
	row *game.Game, install string, dumpFolders []string, dumps, shipped *schema.Dumps,
) (string, error) {
	language, mounts, err := buildSchema(row, install, dumps.Version, dumpFolders)
	if err != nil {
		return "", err
	}

	history, err := patch.LoadHistory(row.ID)
	if err != nil {
		return "", err
	}

	stateFile := filepath.Join(stateFolder, row.ID+".gob")
	old, ok := files.ReadGob[patch.Snapshot](stateFile)
	if !ok && files.IsFile(stateFile) {
		return "", fmt.Errorf("cannot read %s; delete it to start the state again", stateFile)
	}

	current := patch.BuildSnapshot(dumps, index.Scan(language, mounts, func(string, int) {}))
	was := "none"
	if shipped != nil {
		was = fmt.Sprintf("version %q, dumps of %s", shipped.Version, shipped.WrittenAt.Format(time.DateOnly))
	}

	line := fmt.Sprintf("rebuilt from dumps of %s, version %s (was %s): %d symbols, %d data types",
		dumps.WrittenAt.Format(time.DateOnly), dumps.Version, was, len(dumps.Symbols), len(dumps.DataTypes))
	if shipped != nil && shipped.Version != "" && shipped.Version != dumps.Version {
		old.Dumps = shipped
		gamePatch := patch.CompareSnapshots(shipped.Version, dumps.Version, old, current, language)
		history = patch.Put(history, gamePatch)
		line += fmt.Sprintf("; patch of %s: %d symbols, %d defined keys, %d files",
			gamePatch.Version, len(gamePatch.DumpChanges), len(gamePatch.DefinitionChanges), len(gamePatch.GameFiles))
	}

	dumps.Folders, current.Dumps = nil, nil

	return line, errors.Join(
		writeRawGob(filepath.Join(dumpsFolder, row.ID+".gob"), dumps),
		writeRawGob(filepath.Join(historyFolder, row.ID+".gob"), history),
		files.WriteGob(stateFile, current),
	)
}

func buildSchema(
	row *game.Game, install, version string, dumpFolders []string,
) (*lang.Schema, *game.Mounts, error) {
	roots, err := row.ListInstallRoots(install)
	if err != nil {
		return nil, nil, err
	}

	mounts, err := game.Mount(roots)
	if err != nil {
		return nil, nil, err
	}

	language, _, err := schema.Build(row.ID, dumpFolders, nil, install, version, mounts.Files, index.ParseFile)

	return language, mounts, err
}

func writeRawGob(file string, value any) error {
	var encoded bytes.Buffer
	if err := gob.NewEncoder(&encoded).Encode(value); err != nil {
		return err
	}

	return files.WriteAtomic(file, encoded.Bytes())
}
