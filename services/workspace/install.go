package workspace

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/internal/loc"
	"paradox-modding-tools/internal/program"
	"paradox-modding-tools/internal/schema"
	"paradox-modding-tools/services/app"
)

// An Install is an install of a game: one the user added, or one a store of this computer knows.
type Install struct {
	// Install has no ID where the user has not added it.
	app.Install

	// Store is the name of the store that knows it, as Steam, and InstallState what that says of
	// its files. Both are "" for an install of no store.
	Store        string               `json:"store"`
	InstallState install.InstallState `json:"installState"`

	// IsMissing is whether its folder is gone, or holds the game no longer.
	IsMissing bool `json:"isMissing"`

	Languages []InstallLanguage `json:"languages"`
}

// An InstallLanguage is a language an install has the game's texts in.
type InstallLanguage struct {
	Language loc.Language `json:"language"`
	Label    string       `json:"label"`
}

// ListGames returns the games PMT supports, in the order it shows them.
func (s *Service) ListGames() []*install.Game { return install.ListGames() }

// ListInstalls returns the installs of every game, by game: those the user added, and then those
// the stores of this computer know that the user has not.
func (s *Service) ListInstalls() []Install {
	var installs []Install
	for _, game := range install.ListGames() {
		found := install.ListInstalls(game)
		for _, kept := range s.config.Config().Installs {
			if kept.Game != game.ID {
				continue
			}

			made := Install{Install: kept, IsMissing: install.VerifyInstall(game, kept.Folder) != nil}
			isSame := func(other install.Install) bool {
				return files.IsSamePath(other.Folder, kept.Folder)
			}
			if position := slices.IndexFunc(found, isSame); position >= 0 {
				made.Store, made.InstallState = found[position].Store, found[position].InstallState
				found = slices.DeleteFunc(found, isSame)
			}

			installs = append(installs, made)
		}

		for _, other := range found {
			installs = append(installs, Install{
				Install: app.Install{Game: game.ID, Name: game.Name, Folder: other.Folder, Version: other.Version},
				Store:   other.Store, InstallState: other.InstallState,
			})
		}
	}

	for position := range installs {
		game, _ := install.LookupGame(installs[position].Game)
		for _, language := range install.ListLanguages(game, installs[position].Folder) {
			installs[position].Languages = append(installs[position].Languages, InstallLanguage{
				Language: language, Label: language.Describe(),
			})
		}
	}

	return installs
}

// SaveInstall adds an install, where it has no ID, or changes the one that has it, and returns its
// ID. A name left empty is the game's, and the version is the one found in the folder, else the
// one given. A folder that does not hold the game is an error. The open workspace is opened again
// where its install moved.
func (s *Service) SaveInstall(saved app.Install) (string, error) {
	game, err := lookupGame(saved.Game)
	if err != nil {
		return "", err
	}
	if err := install.VerifyInstall(game, saved.Folder); err != nil {
		return "", err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	saved.Name, saved.Version = cmp.Or(saved.Name, game.Name), readVersion(game, saved)
	isNew, isMoved := saved.ID == "", false
	if isNew {
		saved.ID, saved.ScannedAt = rand.Text(), time.Time{}
	}

	err = s.config.Edit(app.SectionInstalls, func(config *app.Config) error {
		if isNew {
			config.Installs = append(config.Installs, saved)

			return nil
		}

		kept, err := config.LookupInstall(saved.ID)
		if err != nil {
			return err
		}

		isMoved = kept.Folder != saved.Folder
		saved.Game, saved.ScannedAt = kept.Game, kept.ScannedAt
		*kept = saved

		return nil
	})
	if err != nil || !isMoved {
		return saved.ID, err
	}

	return saved.ID, s.refreshInstall(saved.ID)
}

// DeleteInstall takes an install out of PMT and deletes what PMT read of it. The game stays. It is
// an error while a workspace uses the install.
func (s *Service) DeleteInstall(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	err := s.config.Edit(app.SectionInstalls, func(config *app.Config) error {
		for _, workspace := range config.Workspaces {
			if workspace.InstallID == id {
				return fmt.Errorf("the workspace %s uses this install", workspace.Name)
			}
		}

		config.Installs = slices.DeleteFunc(config.Installs, func(kept app.Install) bool { return kept.ID == id })

		return nil
	})
	if err != nil {
		return err
	}

	return deleteFolders(s.ListDeletedPaths(id))
}

// RescanInstall has every file of an install read again: now where the open workspace uses it, and
// else once a workspace on it is opened.
func (s *Service) RescanInstall(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	err := s.config.Edit(app.SectionInstalls, func(config *app.Config) error {
		kept, err := config.LookupInstall(id)
		if err == nil {
			kept.ScannedAt = time.Time{}
		}

		return err
	})
	if err != nil {
		return err
	}
	if err := os.RemoveAll(s.resolveCacheFolder(id)); err != nil {
		return err
	}

	return s.refreshInstall(id)
}

// LaunchGame starts the game of an install in debug mode and returns once the game has closed. It
// then sends EventGameClosed. A game with no known program on this system is an error.
func (s *Service) LaunchGame(installID string) error {
	kept, game, err := s.lookupInstall(installID)
	if err != nil {
		return err
	}

	path, args, ok := install.ResolveProgram(game, kept.Folder)
	if !ok {
		return fmt.Errorf("%s cannot be started on this system", game.Name)
	}

	before := readDumps(game, kept.Folder)

	// Steam names the app to a game it starts. Without that a game cannot ask Steam which DLC the
	// user owns, unless it ships a steam_appid.txt, which Europa Universalis V does not.
	_, err = program.Run(context.Background(), program.Program{
		Path: path, Args: args, Folder: filepath.Dir(path),
		Variables:  []string{"SteamAppId=" + strconv.Itoa(game.SteamAppID)},
		IsDetached: true,
	})

	// How the game ended, as by a crash, is no error of PMT's.
	if _, hasEnded := errors.AsType[*program.ExitError](err); err != nil && !hasEnded {
		return err
	}

	after := readDumps(game, kept.Folder)
	isSame := before.IsCurrent == after.IsCurrent && maps.EqualFunc(before.Files, after.Files, bytes.Equal)
	s.app.Event.Emit(EventGameClosed, ClosedGame{InstallID: installID, HasNewDumps: !isSame})

	return nil
}

// refreshInstall opens the open workspace from the disk where it uses an install. The caller holds
// mu.
func (s *Service) refreshInstall(id string) error {
	open := s.open.Load()
	if open == nil || open.InstallID != id {
		return nil
	}

	return s.openFromDisk(open.ID)
}

// lookupInstall returns the install with an id, and its game.
func (s *Service) lookupInstall(id string) (*app.Install, *install.Game, error) {
	kept, err := s.config.Config().LookupInstall(id)
	if err != nil {
		return nil, nil, err
	}

	game, err := lookupGame(kept.Game)

	return kept, game, err
}

// resolveCacheFolder returns the folder PMT keeps what it read of an install in.
func (s *Service) resolveCacheFolder(installID string) string {
	return filepath.Join(s.folders.Cache, installID)
}

func lookupGame(id install.ID) (*install.Game, error) {
	game, ok := install.LookupGame(id)
	if !ok {
		return nil, fmt.Errorf("PMT does not support the game %q", id)
	}

	return game, nil
}

// readDumps returns the dumps the game wrote for an install, as they are now.
func readDumps(game *install.Game, folder string) schema.Dumps {
	return schema.ReadDumps(install.ListDumpFolders(game, folder), install.ReadInstallUpdatedAt(folder))
}

// readVersion returns the version in an install's folder, and the one PMT has where the folder
// tells none.
func readVersion(game *install.Game, kept app.Install) install.Version {
	if version := install.ReadVersion(game, kept.Folder); version.String() != "" {
		return version
	}

	return kept.Version
}
