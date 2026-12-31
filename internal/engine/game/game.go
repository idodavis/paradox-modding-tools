// Package game holds the games PMT supports: each game's identity, how its mods are laid out, and
// how it is started. It also finds a game on this machine (its installs and their versions,
// user-data and dump folders, Steam Workshop folders, and the program that starts the game), reads
// and writes mod and DLC descriptors, reads the launcher's playsets, writes the load order a game
// starts with, lists the files of install and mod roots, classifies their formats, decides which
// copy the game reads at each path, and reads table rows.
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
//
// # Formats
//
// Classify gives a file its format from its extension and its folder:
//
//   - A .yml file is localization only below a localization folder.
//   - A .mod file is a descriptor only at the root, and metadata.json only in .metadata, where
//     Victoria 3 and Europa Universalis 5 keep it.
//   - A .txt file whose name starts with readme is a readme: the games' are comments only.
//   - A .txt file below a fonts folder is text: a font's license.
//   - Script written directly at a root is text, since the games never read it.
//   - An extension the table of formats does not know is text.
//
// # Stages
//
// A game may mount its files below stage folders in each root, as Europa Universalis 5 mounts
// loading_screen, main_menu and in_game, in that order. A stage folder is no part of a file's path
// for the game, so in_game/common/traits and common/traits are one folder.
//
// # Mounts
//
// Mounts decides which file the game reads at each path:
//
//   - A file below a root inside another root mounted with it belongs to the inner one, as a DLC's
//     folder sits inside the game's.
//   - Roots mounted later, as a workspace's mods are on its install, load after the roots mounted
//     before them, whose files keep their positions.
//   - In a game with stages, a mod's file outside every stage is never mounted: it is not read and
//     hides no file.
//   - Of the files at one path, the game reads the last, by root in load order and then by stage,
//     and the others are hidden.
//   - A mod's replace_path drops the game's files in exactly the folder it names, not in its
//     subfolders. No source says whether it also drops an earlier mod's files there, so those are
//     read, and IsReplacedLater tells where that is open.
//   - CompareLoadOrder orders the paths of one folder: its files before its subfolders', and names
//     byte by byte, with case.
//
// # Tables
//
// A table file, such as CK3's map_data/definition.csv, writes one row a line, with its columns
// separated by ; and a comment row opened by #. Its first column names the row.
//
// # Robustness
//
// LookupGame returns nil for an unsupported game id. Missing launcher settings, Steam manifests or
// logs return empty values with no error. ListInstallRoots returns an error only when a DLC folder
// exists and cannot be read. Walk passes over a folder below its root that cannot be read.
// ListRows passes over a row whose first column is empty. Whether the game on Linux mounts a stage
// folder written in another letter case is not known: no install writes one, so a stage is matched
// in any case, as on Windows.
package game

import (
	"paradox-modding-tools/internal/engine/jomini"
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

// Game is one game the app supports.
type Game struct {
	ID                 string            `json:"id"`
	Name               string            `json:"name"`
	ShortName          string            `json:"shortName"`
	InterfaceColor     string            `json:"interfaceColor"`
	SteamAppID         int               `json:"steamAppId"`
	Stages             []string          `json:"-"`
	Descriptor         string            `json:"descriptor,omitempty"`
	FixedModFolder     bool              `json:"fixedModFolder"`
	ThumbnailFolder    string            `json:"-"`
	Digests            string            `json:"digests"`
	Dumps              []string          `json:"-"`
	Program            []string          `json:"-"`
	DebugArgs          []string          `json:"-"`
	LauncherDescriptor bool              `json:"-"`
	SteamSharedLibrary map[string]string `json:"-"`
	DescriptorKeys     map[string]string `json:"-"`
	ModFolders         []ModFolder       `json:"modFolders"`
	Guide              Guide             `json:"guide"`
	Example            Example           `json:"example"`
	CoatColor          jomini.ColorForm  `json:"-"`
	IconDefines        string            `json:"-"`
	DecisionEffects    []string          `json:"-"`
	AlmanacKinds       []string          `json:"-"`
	BookmarkFolder     string            `json:"-"`
	SetupKey           string            `json:"-"`
	EventPainting      EventPainting     `json:"-"`
	NewDescriptor      string            `json:"-"`

	// LoadOrderFile is the file, in the user-data folder, that the game reads its mods from when it
	// starts.
	LoadOrderFile string `json:"-"`

	// EnabledModsKey is the key of the mods in LoadOrderFile, or "" where the file holds playsets.
	// A mod there is its launcher file where the game has LauncherDescriptor, else its folder.
	EnabledModsKey string `json:"-"`

	NewLoadOrder string `json:"-"` // the text of a LoadOrderFile with no mods

	PlaysetsFile string `json:"-"` // the launcher's playsets, in the user-data folder
}

// ModFolder describes one standard folder created inside a new mod.
type ModFolder struct {
	Folder string `json:"folder"`
	Holds  string `json:"holds"`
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
	Database  string   `json:"database"`
	Folder    string   `json:"folder"`
	Names     []string `json:"names"`
	EntryMode string   `json:"-"`
	Modes     bool     `json:"modes"`
}

// Guide tells a modder how a game picks which copy of a file or definition it keeps.
type Guide struct {
	Hint    string `json:"hint"`
	Files   string `json:"files"`
	Kept    string `json:"kept"`
	Changes string `json:"changes"`
}

// EventPainting describes how an event's background painting is resolved through databases.
type EventPainting struct {
	FileKey string
	Chains  []PaintingChain
}

// PaintingChain is one chain of database lookups leading to an event painting file.
type PaintingChain struct {
	Steps    []PaintingStep
	FileKey  string
	Fallback string
}

// PaintingStep is one step in a PaintingChain.
type PaintingStep struct {
	Key      string
	Database string
	Names    string
}

var descriptorKeys = map[string]string{
	"name":                   "The mod's name, as the launcher shows it.",
	"id":                     "The mod's own id. Another mod that depends on this one names it, so it stays the same when the mod is renamed.",
	"version":                "The mod's own version, not the game's.",
	"supported_version":      "The game version the mod is made for. A * stands for any number, as in 1.21.*.",
	"supported_game_version": "The game version the mod is made for. A * stands for any number, as in 1.15.*.",
	"short_description":      "A line about the mod, shown where there is little room.",
	"tags":                   "What the mod is listed under.",
	"picture":                "The mod's thumbnail, an image in the mod's folder.",
	"path":                   "The mod's folder. Only the launcher's own file has it.",
	"remote_file_id":         "The mod's id on the Steam Workshop. Steam gives it at the first upload.",
	"replace_path":           "A folder of the game whose own files the game does not read. Its subfolders are still read.",
	"replace_paths":          "The folders of the game whose own files the game does not read. Their subfolders are still read.",
	"dependencies":           "The mods this one needs, by name.",
	"relationships":          "The mods this one needs, each by its id.",
	"rel_type":               "What the other mod is to this one. dependency means this mod needs it.",
	"display_name":           "The other mod's name, shown where that mod is missing.",
	"resource_type":          "What the other one is, a mod or a DLC.",
	"game_id":                "The game the mod is for, so that no other game reads it.",
	"game_custom_data":       "What only this game reads, as replace_paths.",
}

var supportedGames = []Game{
	{
		ID:                 CK3,
		Name:               "Crusader Kings III",
		ShortName:          "CK3",
		InterfaceColor:     "#b23131",
		SteamAppID:         1158310,
		Descriptor:         "descriptor.mod",
		Dumps:              []string{"logs", "docs", "logs/data_types"},
		Program:            []string{"binaries/ck3.exe"},
		DebugArgs:          []string{"-debug_mode", "-develop"},
		LauncherDescriptor: true,
		SteamSharedLibrary: map[string]string{
			"windows": "binaries/steam_api64.dll",
			"linux":   "binaries/libsteam_api.so",
		},
		DescriptorKeys: descriptorKeys,
		ModFolders: []ModFolder{
			{Folder: "common", Holds: "Decisions, traits, buildings and most else"},
			{Folder: "events", Holds: "Event windows and their options"},
			{Folder: "localization", Holds: "The text the game shows"},
		},
		Example: Example{
			Database: "traits",
			Folder:   "common/traits",
			Names:    []string{"gregarious", "shy", "brave"},
		},
		Guide: Guide{
			Hint:    "The load order decides only files that two mods ship at the same path.",
			Files:   "A mod's replace_path makes the game skip its own files in that folder; whether it also skips the folder's subfolders is not documented.",
			Kept:    "Most definitions keep the copy read last; events keep the highest override priority, and on a tie the game logs an error and keeps one copy without saying which; a character takes its name, traits, skills, parents and birth from the copy with the highest override priority and combines the rest, and the game calls a tie an error without saying what it keeps; on_actions combine their lists.",
			Changes: "Only files at the same path.",
		},
		CoatColor:       jomini.ColorForm{Tag: "rgb", Example: []string{"255", "255", "255"}},
		IconDefines:     "NGameIcons",
		DecisionEffects: []string{"execute_decision"},
		AlmanacKinds:    []string{"good", "good_category", "building", "technology"},
		EventPainting: EventPainting{
			Chains: []PaintingChain{
				{
					Steps:   []PaintingStep{{Key: "override_background/reference", Database: "event_backgrounds"}},
					FileKey: "background/reference",
				},
				{
					Steps: []PaintingStep{
						{Key: "theme", Database: "event_themes"},
						{Key: "background/reference", Database: "event_backgrounds"},
					},
					FileKey: "background/reference",
				},
			},
		},
		LoadOrderFile:  "dlc_load.json",
		EnabledModsKey: "enabled_mods",
		NewLoadOrder:   `{"enabled_mods":[],"disabled_dlcs":[]}`,
		PlaysetsFile:   "launcher-v2.sqlite",
	},
	{
		ID:              EU5,
		Name:            "Europa Universalis V",
		ShortName:       "EU5",
		InterfaceColor:  "#a98144",
		SteamAppID:      3450310,
		Stages:          []string{"loading_screen", "main_menu", "in_game"},
		Descriptor:      ".metadata/metadata.json",
		FixedModFolder:  true,
		ThumbnailFolder: ".metadata",
		Digests:         "Europa-Universalis-5-Modding-Co-op/modding-digests",
		Dumps:           []string{"docs", "logs/data_types"},
		Program:         []string{"binaries/eu5.exe"},
		DebugArgs:       []string{"-debug_mode"},
		SteamSharedLibrary: map[string]string{
			"windows": "binaries/steam_api64.dll",
		},
		DescriptorKeys: descriptorKeys,
		ModFolders: []ModFolder{
			{Folder: "in_game/common", Holds: "Buildings, laws, advances and most else"},
			{Folder: "in_game/events", Holds: "Event windows and their options"},
			{Folder: "main_menu/localization", Holds: "The text the game shows"},
		},
		Example: Example{
			Database:  "traits",
			Folder:    "in_game/common/traits",
			Names:     []string{"righteous", "cruel", "tolerant"},
			EntryMode: "REPLACE",
			Modes:     true,
		},
		Guide: Guide{
			Hint:    "The load order decides only files that two mods ship at the same path, and GUI types and templates.",
			Files:   "A mod's files count only inside its in_game, main_menu or loading_screen folder. A mod's replace_path makes the game skip its own files in that folder, not in its subfolders.",
			Kept:    "Under common/ the first plain copy stays and mods change it with INJECT: and REPLACE:, which act after every plain copy whatever their file's name, by mode (INJECT_OR_CREATE first, REPLACE last) and then by file name; events keep the first; GUI types and templates follow the load order; coats of arms and defines keep the last.",
			Changes: "Only files at the same path and GUI types and templates.",
		},
		CoatColor:      jomini.ColorForm{Tag: "hsv360", Example: []string{"360", "100", "100"}},
		IconDefines:    "NGameIcons",
		BookmarkFolder: "common/bookmarks",
		SetupKey:       "setup_folder",
		AlmanacKinds:   []string{"good", "building", "technology"},
		EventPainting: EventPainting{
			FileKey: "image",
			Chains: []PaintingChain{
				{
					Steps: []PaintingStep{
						{Key: "illustration_tags/<number>", Database: "illustrations_database", Names: "illustration_tags"},
						{Key: "scene", Database: "scenes"},
						{Key: "ecs_illustration_image[pdxmesh=background2_mesh]/list", Database: "images", Names: "image_tags"},
					},
					FileKey: "illustration_image/texture_file",
				},
			},
		},
		NewDescriptor: "{\n\t\"name\": \"\",\n\t\"id\": \"\",\n\t\"version\": \"\",\n\t\"game_id\": \"eu5\",\n\t\"supported_game_version\": \"\",\n\t\"short_description\": \"\",\n\t\"tags\": [],\n\t\"relationships\": [],\n\t\"game_custom_data\": {\n\t\t\"replace_paths\": []\n\t}\n}\n",
		LoadOrderFile: "playsets.json",
		NewLoadOrder:  `{"file_version":"1.0.0","playsets":[]}`,
		PlaysetsFile:  "playsets.json",
	},
	{
		ID:             Vic3,
		Name:           "Victoria 3",
		ShortName:      "Vic3",
		InterfaceColor: "#69abbd",
		SteamAppID:     529340,
		Descriptor:     ".metadata/metadata.json",
		FixedModFolder: true,
		Digests:        "Victoria-3-Modding-Co-op/Modding-Digests",
		Dumps:          []string{"logs", "docs", "logs/data_types"},
		Program:        []string{"binaries/victoria3.exe"},
		DebugArgs:      []string{"-debug_mode"},
		SteamSharedLibrary: map[string]string{
			"windows": "binaries/steam_api64.dll",
			"linux":   "binaries/libsteam_api.so",
		},
		DescriptorKeys: descriptorKeys,
		ModFolders: []ModFolder{
			{Folder: "common", Holds: "Buildings, laws, goods and most else"},
			{Folder: "events", Holds: "Event windows and their options"},
			{Folder: "localization", Holds: "The text the game shows"},
		},
		Example: Example{
			Database:  "buildings",
			Folder:    "common/buildings",
			Names:     []string{"building_food_industry", "building_textile_mill", "building_furniture_manufactory"},
			EntryMode: "REPLACE",
			Modes:     true,
		},
		Guide: Guide{
			Hint:    "The load order decides only files that two mods ship at the same path.",
			Files:   "A mod's replace_path makes the game skip its own files in that folder. This is documented for CK3 and EU5, whose engine Vic3 shares; whether it also skips the folder's subfolders is not documented.",
			Kept:    "Most definitions keep the copy read last; events and GUI types keep the first; where a folder takes INJECT: and REPLACE:, the first plain copy stays and a later one is refused, so mods change it with those entry modes, which act after every plain copy whatever their file's name, by mode (INJECT_OR_CREATE first, REPLACE last) and then by file name; character DNA copies all exist.",
			Changes: "Only files at the same path.",
		},
		CoatColor:    jomini.ColorForm{Tag: "hsv360", Example: []string{"360", "100", "100"}},
		AlmanacKinds: []string{"good", "building", "production_method", "technology"},
		EventPainting: EventPainting{
			Chains: []PaintingChain{
				{
					Steps:    []PaintingStep{{Key: "event_image/video", Database: "media_aliases"}},
					FileKey:  "video",
					Fallback: "fallback",
				},
			},
		},
		NewDescriptor:  "{\n\t\"name\": \"\",\n\t\"id\": \"\",\n\t\"version\": \"\",\n\t\"game_id\": \"victoria3\",\n\t\"supported_game_version\": \"\",\n\t\"short_description\": \"\",\n\t\"tags\": [],\n\t\"relationships\": [],\n\t\"game_custom_data\": {\n\t\t\"multiplayer_synchronized\": true\n\t}\n}\n",
		LoadOrderFile:  "content_load.json",
		EnabledModsKey: "enabledMods",
		NewLoadOrder:   `{"enabledMods":[],"disabledDLC":[],"enabledUGC":[]}`,
		PlaysetsFile:   "launcher-v2.sqlite",
	},
}

// LookupGame returns the game with the given id, or nil if the app does not support it.
func LookupGame(id string) *Game {
	for i := range supportedGames {
		if supportedGames[i].ID == id {
			return &supportedGames[i]
		}
	}

	return nil
}

// ListGames returns the supported games in the order the app shows them.
func ListGames() []Game {
	list := make([]Game, len(supportedGames))
	copy(list, supportedGames)

	return list
}
