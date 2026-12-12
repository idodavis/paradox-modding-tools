// Package game holds the games PMT supports, Crusader Kings III, Victoria 3 and Europa Universalis
// V: what each is called, how its mods are laid out and how it is started. It finds a game on this
// computer: its installs in the stores that keep them, each install's version and state, the
// folders an install mounts, its user data and dump folders, its Workshop folders and the program
// that starts it. It reads a game's version once into its parts, which give its order and whether
// a mod made for one version runs on another.
//
// # Robustness
//
// Nothing here fails over what it reads from disk. A launcher file that is missing or is not JSON
// is read as empty. A library list, a manifest or a log that cannot be read is passed over, and so
// is an install folder a manifest names that is not on disk. ListInstallRoots returns an error only
// for a DLC folder that exists and cannot be read. Any text is a version.
package game

import "slices"

// An ID is PMT's own name for a game.
type ID string

// The games PMT supports.
const (
	CK3  ID = "ck3"
	Vic3 ID = "vic3"
	EU5  ID = "eu5"
)

// A Game is one game PMT supports: what it is called, how its mods are laid out and how it is
// started.
type Game struct {
	ID ID `json:"id"`

	// Name is the game's full name, which is also its folder under Documents/Paradox Interactive.
	Name string `json:"name"`

	ShortName string `json:"shortName"`

	// Stages are the folders the game mounts in turn below each root, as EU5's main_menu and
	// in_game. The game's folder and each mod's hold them.
	Stages []string `json:"-"`

	// Descriptor is the file that describes a mod, as a relative path from the mod's folder.
	Descriptor string `json:"descriptor,omitempty"`

	// FixedModFolder is whether the launcher loads local mods only from its own mod folder.
	FixedModFolder bool `json:"fixedModFolder"`

	// ThumbnailFolder is where a new mod's thumbnail is written, as a relative path from the mod's
	// folder. It is "" for the mod's folder itself.
	ThumbnailFolder string `json:"-"`

	SteamAppID int `json:"-"`

	// Digests is the GitHub repository, as owner/name, where the game's Modding Co-op publishes its
	// digest of each patch. It is "" for a game whose community publishes none.
	Digests string `json:"digests"`

	// steamSharedLibrary is the game's own copy of Steam's shared library, as a relative path from
	// the install's folder, by system. A system that is not listed has none.
	steamSharedLibrary map[system]string

	// ModFolders are the folders a new mod is made with.
	ModFolders []string `json:"-"`

	// executables are the game's program, as a relative path from the install's folder, by system.
	// Where a system is not listed, the launcher file names the program, or there is none.
	executables map[system]string

	// debugArgs start the game in debug mode, where it reloads changed script while it runs.
	debugArgs []string
}

// A system is an operating system PMT is released for.
type system int

// The systems PMT is released for.
const (
	systemWindows system = iota + 1
	systemLinux
)

// GameFolder is the folder of an install that holds the game's own files.
const GameFolder = "game"

// MetadataFolder is a mod's metadata folder, which holds Victoria 3's and Europa Universalis V's
// descriptor, and Europa Universalis V's thumbnail.
const MetadataFolder = ".metadata"

// steamSharedLibraryBySystem is where Crusader Kings III and Victoria 3 keep their copy of Steam's
// shared library.
var steamSharedLibraryBySystem = map[system]string{
	systemWindows: "binaries/steam_api64.dll",
	systemLinux:   "binaries/libsteam_api.so",
}

// games holds the games PMT supports, in the order PMT shows them. Each game's names and Steam app
// ID are in Steam's manifest of it, its descriptor in the mods of its Workshop folder, its stages,
// programs, launcher file and copy of Steam's shared library in its install's folder, and its
// digests on GitHub.
var games = []Game{
	{
		ID:                 CK3,
		Name:               "Crusader Kings III",
		ShortName:          "CK3",
		Descriptor:         "descriptor.mod",
		SteamAppID:         1158310,
		steamSharedLibrary: steamSharedLibraryBySystem,
		ModFolders:         []string{"common", "events", "localization"},
		executables:        map[system]string{systemWindows: "binaries/ck3.exe"},
		debugArgs:          []string{"-debug_mode", "-develop"},
	},
	{
		ID:              EU5,
		Name:            "Europa Universalis V",
		ShortName:       "EU5",
		Stages:          []string{"loading_screen", "main_menu", "in_game"},
		Descriptor:      MetadataFolder + "/metadata.json",
		FixedModFolder:  true,
		ThumbnailFolder: MetadataFolder,
		SteamAppID:      3450310,
		Digests:         "Europa-Universalis-5-Modding-Co-op/modding-digests",
		steamSharedLibrary: map[system]string{
			systemWindows: "binaries/steam_api64.dll", // on Linux it runs under Proton
		},
		ModFolders:  []string{"in_game/common", "in_game/events", "main_menu/localization"},
		executables: map[system]string{systemWindows: "binaries/eu5.exe"},
		debugArgs:   []string{"-debug_mode"},
	},
	{
		ID:                 Vic3,
		Name:               "Victoria 3",
		ShortName:          "Vic3",
		Descriptor:         MetadataFolder + "/metadata.json",
		FixedModFolder:     true,
		SteamAppID:         529340,
		Digests:            "Victoria-3-Modding-Co-op/Modding-Digests",
		steamSharedLibrary: steamSharedLibraryBySystem,
		ModFolders:         []string{"common", "events", "localization"},
		executables:        map[system]string{systemWindows: "binaries/victoria3.exe"},
		debugArgs:          []string{"-debug_mode"},
	},
}

// LookupGame returns the game an ID names, and false for an ID PMT does not support.
func LookupGame(id ID) (Game, bool) {
	position := slices.IndexFunc(games, func(game Game) bool { return game.ID == id })
	if position < 0 {
		return Game{}, false
	}

	return games[position], true
}

// ListGames returns the games PMT supports, in the order PMT shows them.
func ListGames() []Game {
	return slices.Clone(games)
}
