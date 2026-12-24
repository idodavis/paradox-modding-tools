// Package install finds a game on this computer: its installs in the stores that keep them, each
// install's version and state, the folders an install mounts, its languages, its user data and dump
// folders, its Workshop folders and the program that starts it. It reads a game's version once into
// its parts, which give its order and whether a mod made for one version runs on another. A game
// itself, as its Steam app ID and its program, is a Game, decoded from the game's file in facts.
//
// It knows what a game and its launcher ask of a mod too: the descriptor, read and edited as the
// game writes it, and the folders and files a new mod is made of. It writes none of them to disk.
// It reads the launcher's playsets, and changes none.
//
// # Robustness
//
// Nothing here fails over what it reads from disk. A launcher file that is missing or is not JSON
// is read as empty, and so is a launcher's database that cannot be read. A library list, a manifest
// or a log that cannot be read is passed over, and so is an install folder a manifest names that is
// not on disk. ListInstallRoots returns an error only for a DLC folder that exists and cannot be
// read. Any text is a version.
package install

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v4"

	"paradox-modding-tools/internal/facts"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/loc"
)

// An ID is PMT's own name for a game, and the name of the game's file in facts.
type ID string

// The games PMT supports.
const (
	CK3  ID = "ck3"
	Vic3 ID = "vic3"
	EU5  ID = "eu5"
)

// A System is an operating system PMT is released for.
type System string

// The systems PMT is released for.
const (
	Windows System = "windows"
	Linux   System = "linux"
)

// A Game is one game PMT supports, as the key game of its file in facts says it: what it is
// called, how its mods are laid out and how it is started.
type Game struct {
	ID ID `json:"id" yaml:"-"`

	// Name is the game's full name, which is also its folder under Documents/Paradox Interactive.
	Name string `json:"name"`

	ShortName string `json:"shortName" yaml:"short_name"`

	// InterfaceColor is a color of the game's own interface, as #rrggbb, that marks its files.
	InterfaceColor string `json:"interfaceColor" yaml:"interface_color"`

	// Stages are the folders the game mounts in turn below each root, as EU5's main_menu and
	// in_game. The game's folder and each mod's hold them.
	Stages []string `json:"-"`

	// Descriptor is the file that describes a mod, as a relative path from the mod's folder.
	Descriptor string `json:"descriptor,omitempty"`

	// DescriptorDescription is whether a descriptor holds a line about the mod. One written as
	// script has no key for it.
	DescriptorDescription bool `json:"descriptorDescription" yaml:"-"`

	// DescriptorKeys holds what each key of a descriptor means, in a sentence.
	DescriptorKeys map[string]string `json:"-" yaml:"descriptor_keys"`

	// NewDescriptor is the text of a new mod's descriptor before its name and version are filled
	// in, and "" for a game whose descriptor needs nothing else.
	NewDescriptor string `json:"-" yaml:"new_descriptor"`

	// LauncherDescriptor is whether the launcher finds a mod by a second descriptor in its own mod
	// folder, which names the mod's folder.
	LauncherDescriptor bool `json:"-" yaml:"launcher_descriptor"`

	// FixedModFolder is whether the launcher loads local mods only from its own mod folder.
	FixedModFolder bool `json:"fixedModFolder" yaml:"fixed_mod_folder"`

	// ThumbnailFolder is where a new mod's thumbnail is written, as a relative path from the mod's
	// folder. It is "" for the mod's folder itself.
	ThumbnailFolder string `json:"-" yaml:"thumbnail_folder"`

	SteamAppID int `json:"-" yaml:"steam_app_id"`

	// Digests is the GitHub repository, as owner/name, where the game's Modding Co-op publishes its
	// digest of each patch. It is "" for a game whose community publishes none.
	Digests string `json:"digests"`

	// SteamSharedLibrary is the game's own copy of Steam's shared library, as a relative path from
	// the install's folder, by system. A system that is not listed has none.
	SteamSharedLibrary map[System]string `json:"-" yaml:"steam_shared_library"`

	// ModFolders are the folders a new mod is made with.
	ModFolders []ModFolder `json:"modFolders" yaml:"mod_folders"`

	// Playsets is the file the launcher keeps its playsets in, as a relative path from the user
	// data folder.
	Playsets string `json:"-"`

	// Example is what How a mod works shows of the game.
	Example ExampleDefinitions `json:"example"`

	// Executables are the game's program, as a relative path from the install's folder, by system.
	// Where a system is not listed, the launcher file names the program, or there is none.
	Executables map[System]string `json:"-"`

	// DebugArgs start the game in debug mode, where it reloads changed script while it runs.
	DebugArgs []string `json:"-" yaml:"debug_args"`
}

// A ModFolder is one folder a new mod is made with, as a relative path from the mod's folder, and
// what a mod puts in it, in a few words.
type ModFolder struct {
	Folder string `json:"folder"`
	Holds  string `json:"holds"`
}

// ExampleDefinitions are three definitions the game has in one folder, to show how a mod's copy of
// one stands against the game's.
type ExampleDefinitions struct {
	Folder string   `json:"folder"`
	Keys   []string `json:"keys"`

	// EntryMode is the entry mode a mod writes before the key of a definition it replaces there,
	// and "" where the game takes none.
	EntryMode string `json:"entryMode" yaml:"entry_mode"`
}

// games holds each game PMT supports, by its ID. Nothing writes to it after the app has started.
var games = func() map[ID]*Game {
	decoded, err := decodeGames()
	if err != nil {
		panic(err)
	}

	return decoded
}()

// ListGames returns the games PMT supports, in the order PMT shows them, which is by name.
func ListGames() []*Game { return []*Game{games[CK3], games[EU5], games[Vic3]} }

// LookupGame returns the game of an ID, and whether PMT supports one.
func LookupGame(id ID) (*Game, bool) {
	game, ok := games[id]

	return game, ok
}

// decodeGames returns each game as the key game of its file in facts says it, over that of
// shared.yaml. It returns an error for a file that is not YAML and for a key of a game that Game
// does not name.
func decodeGames() (map[ID]*Game, error) {
	decoded := map[ID]*Game{}
	for _, id := range []ID{CK3, Vic3, EU5} {
		sections := struct {
			Game          *Game
			Schema, Coats yaml.Node
		}{Game: &Game{ID: id}}

		if err := facts.Decode(&sections, "shared.yaml", string(id)+".yaml"); err != nil {
			return nil, err
		}

		sections.Game.DescriptorDescription = isJSON(sections.Game.Descriptor)
		decoded[id] = sections.Game
	}

	return decoded, nil
}

// An Install is one copy of a game on this computer, as a store found it.
type Install struct {
	// Store is the name of the store that found the install, as Steam.
	Store string `json:"store"`

	Folder  string  `json:"folder"`
	Version Version `json:"version"`

	InstallState InstallState `json:"installState"`
}

// An InstallState is what a store says of an install's files.
type InstallState string

// The states of an install. The zero InstallState is that of a folder no store found.
const (
	InstallWhole        InstallState = "whole"
	InstallMissingFiles InstallState = "missingFiles"
	InstallUpdating     InstallState = "updating"
)

// GameFolder is the folder of an install that holds the game's own files.
const GameFolder = "game"

// DLCFolder holds each DLC's files, below the game's own folder.
const DLCFolder = "dlc"

// LauncherModFolder is the launcher's mod folder, below the user data folder.
const LauncherModFolder = "mod"

// DebugLog is the game's debug log, as a relative path from the user data folder.
const DebugLog = "logs/debug.log"

// ListInstalls returns the game's installs that the stores know of: each folder the game's
// manifest in a library names, where it is on disk, in the order of the stores and of their
// libraries, each with its version and its state.
func ListInstalls(game *Game) []Install {
	var installs []Install
	for _, store := range stores {
		for _, library := range store.listLibraries() {
			manifest, err := os.ReadFile(store.makeManifestPath(library, game))
			if err != nil {
				continue
			}

			installFolder, ok := findValue(manifest, "installdir")
			folder := filepath.Join(files.Join(library, store.InstallFolder), installFolder)
			if !ok || !files.IsFolder(folder) {
				continue
			}

			installs = append(installs, Install{
				Store: store.Name, Folder: folder, Version: ReadVersion(game, folder), InstallState: readInstallState(manifest),
			})
		}
	}

	return installs
}

// VerifyInstall returns an error unless a folder holds an install of the game: the game's folder
// game, and the game's program where the game names one for this system. The error says what the
// folder lacks.
func VerifyInstall(game *Game, folder string) error {
	var missing []string
	if !files.IsFolder(files.Join(folder, GameFolder)) {
		missing = append(missing, fmt.Sprintf("%q folder", GameFolder))
	}

	executable := game.Executables[currentSystem()]
	if executable != "" && !files.IsFile(files.Join(folder, executable)) {
		missing = append(missing, executable)
	}

	if len(missing) == 0 {
		return nil
	}

	return fmt.Errorf("%s is not an install of %s: it has no %s", folder, game.Name, strings.Join(missing, " and no "))
}

// loggedVersion finds the version in the game's debug log, and buildDay the day the game was built
// in its revision log.
var (
	loggedVersion = regexp.MustCompile(`\]: Feeding game version into checksum: (\S+)`)
	buildDay      = regexp.MustCompile(`\]: game_timestamp: (\d{4}-\d{2}-\d{2})`)
)

// ReadVersion returns an install's version: its launcher's, else the one the game logged, else
// "build" and the day the game was built or the store's build number. A log written before the
// install was last updated is passed over, since it is of the version before. It returns the
// empty version where nothing tells one.
func ReadVersion(game *Game, installFolder string) Version {
	const revisionLog = "logs/code_revisions.log"

	settings := readLauncher(installFolder)
	if settings.Version != "" {
		return ParseVersion(settings.Version)
	}

	namedVersion, _, _ := strings.Cut(settings.NamedVersion, " (")
	if namedVersion = strings.TrimSpace(namedVersion); namedVersion != "" {
		return ParseVersion(namedVersion)
	}

	if userDataFolder := resolveUserDataFolder(game, settings.UserDataFolder); userDataFolder != "" {
		updatedAt := ReadInstallUpdatedAt(installFolder)
		if version, ok := findLogMatch(files.Join(userDataFolder, DebugLog), updatedAt, loggedVersion); ok {
			return ParseVersion(version)
		}

		if day, ok := findLogMatch(files.Join(userDataFolder, revisionLog), updatedAt, buildDay); ok {
			return ParseVersion("build " + day)
		}
	}

	for _, store := range stores {
		manifest, err := os.ReadFile(store.makeManifestPath(store.resolveLibrary(installFolder), game))
		if buildID, ok := findValue(manifest, "buildid"); err == nil && ok {
			return ParseVersion("build " + buildID)
		}
	}

	return Version{}
}

// ResolveUserDataFolder returns the folder the game keeps the user's data in for an install: the
// first that exists of the folder its launcher names and the usual folders of this system, else
// the first of them. It returns "" where there is no folder it could be.
func ResolveUserDataFolder(game *Game, installFolder string) string {
	return resolveUserDataFolder(game, readLauncher(installFolder).UserDataFolder)
}

// ListInstallRoots returns the folders of an install the game mounts, in order: the engine's two,
// the game's own, then each DLC's. It returns an error only where the DLC folder exists and cannot
// be read.
func ListInstallRoots(game *Game, installFolder string) ([]files.Root, error) {
	var roots []files.Root
	for _, relativePath := range []string{"clausewitz", "jomini", GameFolder} {
		if folder := filepath.Join(installFolder, relativePath); files.IsFolder(folder) {
			roots = append(roots, files.Root{Folder: folder, Origin: files.OriginVanilla, Stages: game.Stages})
		}
	}

	dlcFolder := filepath.Join(installFolder, GameFolder, DLCFolder)
	dlcs, err := os.ReadDir(dlcFolder)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	for _, dlc := range dlcs {
		if dlc.IsDir() {
			folder := filepath.Join(dlcFolder, dlc.Name())
			roots = append(roots, files.Root{Folder: folder, Origin: files.OriginVanilla, Stages: game.Stages})
		}
	}

	return roots, nil
}

// ListLanguages returns the languages an install's game is localized in, in the order the game
// lists them: its own list stands over the engine's, as it is mounted after it. It returns the base
// language alone where neither can be read.
func ListLanguages(game *Game, installFolder string) []loc.Language {
	// A DLC folder that cannot be read leaves no roots, and so no list.
	roots, _ := ListInstallRoots(game, installFolder)
	for _, root := range slices.Backward(roots) {
		for _, stage := range append([]string{""}, root.Stages...) {
			path := filepath.Join(root.Folder, stage, loc.LocalizationFolder, loc.LanguagesFile)
			text, err := files.ReadText(path)
			if languages := loc.ListLanguages(text.Text); err == nil && len(languages) > 0 {
				return languages
			}
		}
	}

	return []loc.Language{loc.BaseLanguage}
}

// ListDumpFolders returns the folders the game writes its dump files to for an install, or none
// where the game has no user data folder.
func ListDumpFolders(game *Game, installFolder string) []string {
	userDataFolder := ResolveUserDataFolder(game, installFolder)
	if userDataFolder == "" {
		return nil
	}

	return []string{
		files.Join(userDataFolder, "logs"), files.Join(userDataFolder, "docs"), files.Join(userDataFolder, "logs/data_types"),
	}
}

// ResolveProgram returns the program that starts the game from an install, and its arguments.
// The program the launcher file names wins over the game's own, and the launcher's arguments come
// before the flags for debug mode. It returns false where no program is known.
func ResolveProgram(game *Game, installFolder string) (path string, args []string, ok bool) {
	if executable := game.Executables[currentSystem()]; executable != "" {
		path = files.Join(installFolder, executable)
	}

	settings := readLauncher(installFolder)
	if settings.Executable != "" {
		path = files.Join(filepath.Dir(files.Join(installFolder, launcherFile)), settings.Executable)
	}

	return path, append(settings.Arguments, game.DebugArgs...), path != ""
}

// FindSteamSharedLibrary returns the game's own copy of Steam's shared library in an install, and
// false where the game has none for this system.
func FindSteamSharedLibrary(game *Game, installFolder string) (string, bool) {
	relativePath, ok := game.SteamSharedLibrary[currentSystem()]
	if !ok {
		return "", false
	}

	return files.Join(installFolder, relativePath), true
}

// ListWorkshopFolders returns the game's Workshop folder in each library of each store. It reads
// the stores' library lists on each call.
func ListWorkshopFolders(game *Game) []string {
	var folders []string
	for _, store := range stores {
		for _, library := range store.listLibraries() {
			folders = append(folders, filepath.Join(files.Join(library, store.Workshop), strconv.Itoa(game.SteamAppID)))
		}
	}

	return folders
}

// ListModFolders returns each folder this computer keeps a mod of the game in: those of the
// launcher's mod folder for an install, then each Workshop item a store has downloaded, then each
// folder elsewhere that a descriptor of the launcher's names. A folder is listed whether or not it
// holds a mod.
func ListModFolders(game *Game, installFolder string) []string {
	parentFolders := ListWorkshopFolders(game)
	userDataFolder := ResolveUserDataFolder(game, installFolder)
	if userDataFolder != "" {
		parentFolders = slices.Insert(parentFolders, 0, filepath.Join(userDataFolder, LauncherModFolder))
	}

	var folders []string
	for _, parentFolder := range parentFolders {
		children, err := os.ReadDir(parentFolder)
		if err != nil {
			continue
		}

		for _, child := range children {
			if child.IsDir() {
				folders = append(folders, filepath.Join(parentFolder, child.Name()))
			}
		}
	}

	launcherFolders, _ := listLauncherFolders(game, userDataFolder)
	for _, named := range launcherFolders {
		isListed := slices.ContainsFunc(folders, func(folder string) bool {
			return files.IsSamePath(folder, named)
		})
		if !isListed {
			folders = append(folders, named)
		}
	}

	return folders
}

// ListLauncherDescriptors returns the path of each descriptor in the launcher's mod folder, by the
// folded path of the mod's folder it names.
func ListLauncherDescriptors(game *Game, installFolder string) map[string]string {
	folders, descriptorPaths := listLauncherFolders(game, ResolveUserDataFolder(game, installFolder))
	byFolder := map[string]string{}
	for position, folder := range folders {
		byFolder[files.FoldPath(folder)] = descriptorPaths[position]
	}

	return byFolder
}

// listLauncherFolders returns the folder each descriptor in the launcher's mod folder names, for a
// game whose launcher finds a mod by one, and at the same position the descriptor's own path. A
// descriptor names the folder whole or from the user data folder.
func listLauncherFolders(game *Game, userDataFolder string) (folders, descriptorPaths []string) {
	if !game.LauncherDescriptor || userDataFolder == "" {
		return nil, nil
	}

	launcherFolder := filepath.Join(userDataFolder, LauncherModFolder)
	children, _ := os.ReadDir(launcherFolder) // one that cannot be read has no descriptors

	for _, child := range children {
		if child.IsDir() || filepath.Ext(child.Name()) != filepath.Ext(game.Descriptor) {
			continue
		}

		descriptorPath := filepath.Join(launcherFolder, child.Name())
		text, err := files.ReadText(descriptorPath)
		if err != nil {
			continue
		}

		folder, _ := jomini.Parse(text.Text).File().FindChildValue("path")
		if folder == "" {
			continue
		}

		if folder = filepath.FromSlash(folder); !filepath.IsAbs(folder) {
			folder = filepath.Join(userDataFolder, folder)
		}
		folders = append(folders, filepath.Clean(folder))
		descriptorPaths = append(descriptorPaths, descriptorPath)
	}

	return folders, descriptorPaths
}

func resolveUserDataFolder(game *Game, launcherFolder string) string {
	var folders []string
	if launcherFolder = expandLauncherFolder(launcherFolder); launcherFolder != "" {
		folders = append(folders, launcherFolder)
	}

	for _, userFolder := range listUserFolders(game) {
		folders = append(folders, filepath.Join(userFolder, "Paradox Interactive", game.Name))
	}

	if position := slices.IndexFunc(folders, files.IsFolder); position >= 0 {
		return folders[position]
	}

	if len(folders) == 0 {
		return ""
	}

	return folders[0]
}

// A store is a program that installs games and keeps them in libraries, folders that each hold
// many games.
type store struct {
	Name string

	// Folders are where the store itself may be installed, by system. Its own folder is its first
	// library, and the LibraryList there names the others.
	Folders map[System][]environmentFolder

	// LibraryList is the file of a library that names the store's other libraries.
	LibraryList string

	// Manifest is the file of a library that names a game's folder below InstallFolder and says
	// the state of its files, with the game's Steam app ID in place of %d.
	Manifest      string
	InstallFolder string

	// Workshop is the folder of a library that holds each game's Workshop items, in a folder named
	// for the game's Steam app ID.
	Workshop string

	// ProtonDocuments is the Documents folder Proton makes in a library for a game it runs, with
	// the game's Steam app ID in place of %d.
	ProtonDocuments string
}

// An environmentFolder is a folder below the one an environment variable names.
type environmentFolder struct {
	Variable     string
	RelativePath string
}

// stores are the stores PMT finds installs in, in the order it looks. Steam's folders on Windows
// are where its installer puts it, and on Linux those of Lutris's list that a package, a Flatpak
// or a Snap installs it in (lutris/util/steam/config.py:15-30, at 7c2a925). The files of its
// libraries were read on the three games' installs.
var stores = []store{
	{
		Name: "Steam",
		Folders: map[System][]environmentFolder{
			Windows: {
				{Variable: "ProgramFiles(x86)", RelativePath: "Steam"},
				{Variable: "ProgramFiles", RelativePath: "Steam"},
			},
			Linux: {
				{Variable: "HOME", RelativePath: ".steam/steam"}, // usually a link to .local/share/Steam
				{Variable: "HOME", RelativePath: ".local/share/Steam"},
				{Variable: "HOME", RelativePath: ".var/app/com.valvesoftware.Steam/.local/share/Steam"},
				{Variable: "HOME", RelativePath: "snap/steam/common/.local/share/Steam"},
			},
		},
		LibraryList:     "steamapps/libraryfolders.vdf",
		Manifest:        "steamapps/appmanifest_%d.acf",
		InstallFolder:   "steamapps/common",
		Workshop:        "steamapps/workshop/content",
		ProtonDocuments: "steamapps/compatdata/%d/pfx/drive_c/users/steamuser/Documents",
	},
}

// listLibraries returns the store's libraries on this system: its own folders, then each library
// their library lists name, each once after links are resolved.
func (s store) listLibraries() []string {
	listed := map[string]bool{}
	var libraries []string
	add := func(folder string) {
		if resolved, err := filepath.EvalSymlinks(folder); err == nil {
			folder = resolved
		}

		if !listed[folder] {
			listed[folder] = true
			libraries = append(libraries, folder)
		}
	}

	for _, storeFolder := range s.listFolders() {
		add(storeFolder)

		content, err := os.ReadFile(files.Join(storeFolder, s.LibraryList))
		if err != nil {
			continue
		}

		for _, library := range listValues(content, "path") {
			// The list writes each backslash twice.
			add(filepath.FromSlash(strings.ReplaceAll(library, `\\`, "/")))
		}
	}

	return libraries
}

// listFolders returns the folders the store may be installed in on this system, leaving out each
// whose environment variable is not set.
func (s store) listFolders() []string {
	var folders []string
	for _, folder := range s.Folders[currentSystem()] {
		if variableFolder := os.Getenv(folder.Variable); variableFolder != "" {
			folders = append(folders, files.Join(variableFolder, folder.RelativePath))
		}
	}

	return folders
}

func (s store) makeManifestPath(library string, game *Game) string {
	return files.Join(library, fmt.Sprintf(s.Manifest, game.SteamAppID))
}

// resolveLibrary returns the library an install's folder is in, were it the store's: the folder
// that holds the store's InstallFolder above it.
func (s store) resolveLibrary(installFolder string) string {
	library := filepath.Dir(filepath.Clean(installFolder))
	for range strings.SplitSeq(s.InstallFolder, "/") {
		library = filepath.Dir(library)
	}

	return library
}

// launcherSettings is what PMT reads of an install's launcher file.
type launcherSettings struct {
	// Version is the bare version, as 1.12.5. NamedVersion may add the name of its update, as
	// 1.13.11 (Chamomile).
	Version      string `json:"rawVersion"`
	NamedVersion string `json:"version"`

	// UserDataFolder is the user data folder. It may hold %USER_DOCUMENTS%.
	UserDataFolder string `json:"gameDataPath"`

	// Executable is the game's program, as a relative path from the launcher file's folder.
	Executable string   `json:"exePath"`
	Arguments  []string `json:"exeArgs"`
}

// launcherFile is the launcher's file, as a relative path from the install's folder.
const launcherFile = "launcher/launcher-settings.json"

// readLauncher returns what an install's launcher file says, empty where the file is missing or
// is not JSON, as for a game with no launcher.
func readLauncher(installFolder string) launcherSettings {
	var settings launcherSettings
	if installFolder == "" {
		return settings
	}

	content, err := os.ReadFile(files.Join(installFolder, launcherFile))
	if err != nil {
		return settings
	}

	// A field of another type than PMT reads is left empty, and the rest are read.
	_ = json.Unmarshal(content, &settings)

	return settings
}

// ReadInstallUpdatedAt returns when an install was last updated: when the newest file in its
// binaries folder was written, else the newest file in the install's own folder. It returns the
// zero time where neither holds a file.
func ReadInstallUpdatedAt(installFolder string) time.Time {
	if installFolder == "" {
		return time.Time{}
	}

	// A folder's own time is no use: replacing a file in place leaves it unchanged.
	for _, folder := range []string{filepath.Join(installFolder, "binaries"), installFolder} {
		children, err := os.ReadDir(folder)
		if err != nil {
			continue
		}

		var newest time.Time
		for _, child := range children {
			if stat, err := child.Info(); err == nil && !child.IsDir() && stat.ModTime().After(newest) {
				newest = stat.ModTime()
			}
		}

		if !newest.IsZero() {
			return newest
		}
	}

	return time.Time{}
}

// IsInWorkshop reports whether a folder is below one of the given Workshop folders, once its
// links are resolved, as the libraries' are. A caller that asks of many folders lists the
// Workshop folders once, since listing them reads the stores' library lists.
func IsInWorkshop(workshopFolders []string, folder string) bool {
	if resolved, err := filepath.EvalSymlinks(folder); err == nil {
		folder = resolved
	}

	return slices.ContainsFunc(workshopFolders, func(workshopFolder string) bool {
		return files.IsUnder(workshopFolder, folder)
	})
}

// expandLauncherFolder returns the user data folder a launcher names as a path of this system,
// with %USER_DOCUMENTS% replaced by the user's Documents folder.
func expandLauncherFolder(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}

	if strings.Contains(path, "%USER_DOCUMENTS%") {
		// Where the system does not say where Documents is, the folder is read without it, and is
		// not on disk.
		documents, _ := documentsFolder()
		path = strings.ReplaceAll(path, "%USER_DOCUMENTS%", documents)
	}

	return filepath.Clean(filepath.FromSlash(path))
}

// findLogMatch returns what a regular expression's first group matches in a game's log, and false
// where the log is missing, was written before the install was last updated, or has no match.
func findLogMatch(path string, updatedAt time.Time, logRegexp *regexp.Regexp) (string, bool) {
	stat, err := os.Stat(path)
	if err != nil || stat.ModTime().Before(updatedAt) {
		return "", false
	}

	content, err := os.ReadFile(path)
	match := logRegexp.FindSubmatch(content)
	if err != nil || match == nil {
		return "", false
	}

	return string(match[1]), true
}

// manifestStates are the flags of a manifest's StateFlags that tell an install's state, as Lutris
// names them (lutris/util/steam/appmanifest.py:12-34, at 7c2a925). They are asked in order, so an
// update is told before missing files. A manifest with none of them is whole where it has Fully
// Installed (4), and missing files where it has not.
var manifestStates = []struct {
	Flag         int
	InstallState InstallState
}{
	{Flag: 2, InstallState: InstallUpdating},       // Update Required
	{Flag: 256, InstallState: InstallUpdating},     // Update Running
	{Flag: 512, InstallState: InstallUpdating},     // Update Paused
	{Flag: 1024, InstallState: InstallUpdating},    // Update Started
	{Flag: 32, InstallState: InstallMissingFiles},  // Files Missing
	{Flag: 128, InstallState: InstallMissingFiles}, // Files Corrupt
}

func readInstallState(manifest []byte) InstallState {
	const fullyInstalled = 4

	value, _ := findValue(manifest, "StateFlags")

	// A manifest with no StateFlags, or with one that is not a number, sets no flag.
	flags, _ := strconv.Atoi(value)
	for _, manifestState := range manifestStates {
		if flags&manifestState.Flag != 0 {
			return manifestState.InstallState
		}
	}

	if flags&fullyInstalled != 0 {
		return InstallWhole
	}

	return InstallMissingFiles
}

// findValue returns the first value of a key in one of a store's files, and false where it writes
// none.
func findValue(content []byte, key string) (string, bool) {
	values := listValues(content, key)
	if len(values) == 0 {
		return "", false
	}

	return values[0], true
}

// listValues returns each value of a key in one of a store's files, which write a key and its value
// each in quotes, as "installdir" "Crusader Kings III".
func listValues(content []byte, key string) []string {
	keyRegexp := regexp.MustCompile(`"` + regexp.QuoteMeta(key) + `"\s*"([^"]+)"`)

	var values []string
	for _, match := range keyRegexp.FindAllSubmatch(content, -1) {
		values = append(values, string(match[1]))
	}

	return values
}
