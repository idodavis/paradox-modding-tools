// Package game holds the games PMT supports, loaded from internal/facts: each game's identity,
// how its mods and launcher playsets are laid out, and how it is started. It also finds a game on
// this machine: its installs and their versions, the folders an install mounts, the user-data and
// dump folders, the launcher's playsets, the Steam Workshop folders, and the program that starts
// the game.
//
// # Installs
//
//   - Installs are found in Steam's own folders and in the libraries its libraryfolders.vdf names,
//     each counted once after links are resolved.
//   - An install's version is the one in its launcher settings, else the version the game wrote to
//     its debug log, else "build" and the day or Steam build number.
//   - An install mounts its clausewitz, jomini and game folders, in that order, and then each DLC
//     under game/dlc.
//   - The user-data folder is the first that exists of the launcher's gameDataPath and the usual
//     folders for this system (Documents on Windows; XDG data, Documents and Proton prefixes on
//     Linux).
//   - Playsets are read in read-only mode from the launcher's SQLite database or JSON playsets
//     file when present.
//
// # Robustness
//
// LookupGame returns nil for an unsupported game id. Missing launcher settings, Steam manifests,
// logs, or playset files return empty values with no error. ReadPlaysetsFile returns an error only
// for malformed SQLite/JSON data or an unknown JSON file_version. ListInstallRoots returns an
// error only when a DLC folder exists and cannot be read.
package game

import (
	"sync"

	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/jomini"
)

// The ids of the supported games.
const (
	CK3  = "ck3"
	Vic3 = "vic3"
	EU5  = "eu5"
)

// ScriptRoot is the folder of an install that holds the game's own files.
const ScriptRoot = "game"

// MetadataFolder is a mod's metadata folder, which holds its metadata.json and EU5's thumbnail.
const MetadataFolder = ".metadata"

// launcherFile is the launcher's settings file, from the install's folder.
const launcherFile = "launcher/launcher-settings.json"

// PictureExtensions are the extensions a mod's thumbnail and gallery pictures may have.
var PictureExtensions = []string{".png", ".gif", ".jpg", ".jpeg", ".webp"}

// Game is one game the app supports, loaded from internal/facts.
type Game struct {
	ID                 string            `json:"id" yaml:"id"`
	Name               string            `json:"name" yaml:"name"`
	ShortName          string            `json:"shortName" yaml:"short_name"`
	InterfaceColor     string            `json:"interfaceColor" yaml:"interface_color"`
	SteamAppID         int               `json:"-" yaml:"steam"`
	Stages             []string          `json:"-" yaml:"stages"`
	Descriptor         string            `json:"descriptor,omitempty" yaml:"descriptor"`
	FixedModFolder     bool              `json:"fixedModFolder" yaml:"fixed_mod_folder"`
	ThumbnailFolder    string            `json:"-" yaml:"thumbnail_folder"`
	Digests            string            `json:"digests" yaml:"digests"`
	Playsets           string            `json:"-" yaml:"playsets"`
	Dumps              []string          `json:"-" yaml:"dumps"`
	Program            []string          `json:"-" yaml:"program"`
	DebugArgs          []string          `json:"-" yaml:"debug"`
	LauncherDescriptor bool              `json:"-" yaml:"launcher_descriptor"`
	SteamSharedLibrary map[string]string `json:"-" yaml:"steam_shared_library"`
	DescriptorKeys     map[string]string `json:"-" yaml:"descriptor_keys"`
	ModFolders         []ModFolder       `json:"-" yaml:"mod_folders"`
	Guide              Guide             `json:"guide" yaml:"guide"`
	Example            Example           `json:"example" yaml:"example"`
	CoatColor          jomini.ColorForm  `json:"-" yaml:"coat_color"`
	IconDefines        string            `json:"-" yaml:"icon_defines"`
	DecisionEffects    []string          `json:"-" yaml:"decision_effects"`
	AlmanacKinds       []string          `json:"-" yaml:"almanac_kinds"`
	BookmarkFolder     string            `json:"-" yaml:"bookmark_folder"`
	SetupKey           string            `json:"-" yaml:"setup_key"`
	EventPainting      EventPainting     `json:"-" yaml:"event_painting"`
	NewDescriptor      string            `json:"-" yaml:"new_descriptor"`
	Source             facts.Source      `json:"-" yaml:"-"`
}

// SetSource records the YAML source confidence of g.
func (g *Game) SetSource(src facts.Source) {
	g.Source.SetSource(src)
}

// ModFolder describes one standard folder created inside a new mod.
type ModFolder struct {
	Folder string `json:"folder" yaml:"folder"`
	Holds  string `json:"holds" yaml:"holds"`
}

// ModFolderPaths returns the relative folder paths created in a new mod.
func (g *Game) ModFolderPaths() []string {
	paths := make([]string, len(g.ModFolders))
	for i, folder := range g.ModFolders {
		paths[i] = folder.Folder
	}

	return paths
}

// Example names three definitions the game ships in one database for onboarding guides.
type Example struct {
	Database  string   `json:"database" yaml:"database"`
	Folder    string   `json:"folder" yaml:"path"`
	Names     []string `json:"names" yaml:"keys"`
	EntryMode string   `json:"-" yaml:"entry_mode"`
	Modes     bool     `json:"modes" yaml:"-"`
}

// Guide tells a modder how a game picks which copy of a file or definition it keeps.
type Guide struct {
	Hint    string `json:"hint" yaml:"hint"`
	Files   string `json:"files" yaml:"files"`
	Kept    string `json:"kept" yaml:"kept"`
	Changes string `json:"changes" yaml:"changes"`
}

// EventPainting describes how an event's background painting is resolved through databases.
type EventPainting struct {
	FileKey string          `yaml:"file_key"`
	Chains  []PaintingChain `yaml:"chains"`
}

// PaintingChain is one chain of database lookups leading to an event painting file.
type PaintingChain struct {
	Steps    []PaintingStep `yaml:"steps"`
	FileKey  string         `yaml:"file_key"`
	Fallback string         `yaml:"fallback"`
}

// PaintingStep is one step in a PaintingChain.
type PaintingStep struct {
	Key      string `yaml:"key"`
	Database string `yaml:"database"`
	Names    string `yaml:"names"`
}

var loadedGames = sync.OnceValue(func() map[string]*Game {
	ids := facts.Games()
	byID := make(map[string]*Game, len(ids))
	for _, id := range ids {
		rows, err := facts.Rows[Game](id, "game")
		if err != nil || len(rows) == 0 {
			continue
		}

		row := rows[0]
		row.Example.Modes = row.Example.EntryMode != ""
		byID[id] = &row
	}

	return byID
})

// LookupGame returns the game with the given id, or nil if the app does not support it.
func LookupGame(id string) *Game {
	return loadedGames()[id]
}

// ListGames returns the supported games in the order the app shows them.
func ListGames() []Game {
	byID := loadedGames()
	var list []Game
	for _, id := range []string{CK3, EU5, Vic3} {
		if g := byID[id]; g != nil {
			list = append(list, *g)
		}
	}

	return list
}
