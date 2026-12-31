package game

import (
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"paradox-modding-tools/internal/files"
)

// DetectedInstall is one install of a game found in a Steam library.
type DetectedInstall struct {
	Name string `json:"name"`
	Path string `json:"path"`

	// Version is "" where the game's files name none.
	Version string `json:"version"`
}

type launcherSettings struct {
	RawVersion   string   `json:"rawVersion"`
	Version      string   `json:"version"`
	GameDataPath string   `json:"gameDataPath"`
	ExePath      string   `json:"exePath"`
	ExeArgs      []string `json:"exeArgs"`
}

// DLCFolder holds each DLC's files, under the game's own folder.
const DLCFolder = "dlc"

// LauncherModFolder is the launcher's mod folder, under the user-data folder.
const LauncherModFolder = "mod"

// DebugLogRelativePath is the game's debug log, from the user-data folder.
const DebugLogRelativePath = "logs/debug.log"

var (
	installFolderRegexp = regexp.MustCompile(`"installdir"\s*"([^"]+)"`)
	vdfPathRegexp       = regexp.MustCompile(`"path"\s*"([^"]+)"`)
	gameVersionRegexp   = regexp.MustCompile(`\]: Feeding game version into checksum: (\S+)`)
	gameTimestampRegexp = regexp.MustCompile(`\]: game_timestamp: (\d{4}-\d{2}-\d{2})`)
	buildIDRegexp       = regexp.MustCompile(`"buildid"\s*"(\d+)"`)
	releaseNumberRegexp = regexp.MustCompile(`^\d+\.\d+`)
	workshopTimeRegexp  = regexp.MustCompile(`"(\d+)"\s*\{[^{}]*"timeupdated"\s*"(\d+)"`)
)

func (g *Game) manifestName() string {
	return "appmanifest_" + strconv.Itoa(g.SteamAppID) + ".acf"
}

// FindInstalls returns the game's installs in Steam's libraries, each with its version, which may
// be read under documents, the user's own Documents folder.
func (g *Game) FindInstalls(documents string) []DetectedInstall {
	var installs []DetectedInstall
	for _, library := range findSteamLibraries() {
		data, err := os.ReadFile(filepath.Join(library, "steamapps", g.manifestName()))
		if err != nil {
			continue
		}

		match := installFolderRegexp.FindSubmatch(data)
		if match == nil {
			continue
		}

		path := filepath.Join(library, "steamapps", "common", string(match[1]))
		if !files.IsFolder(path) {
			continue
		}

		installs = append(installs, DetectedInstall{
			Name:    g.Name,
			Path:    path,
			Version: g.ReadVersion(documents, path),
		})
	}

	return installs
}

// HasSteam reports whether the Steam app has a folder on this computer.
func HasSteam() bool {
	return slices.ContainsFunc(findSteamLibraries(), files.IsFolder)
}

func findSteamLibraries() []string {
	seen := map[string]bool{}
	var libraries []string

	add := func(path string) {
		if path == "" {
			return
		}

		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			path = resolved
		}

		if seen[path] {
			return
		}

		seen[path] = true
		libraries = append(libraries, path)
	}

	for _, root := range listDefaultSteamRoots() {
		add(root)

		vdf := filepath.Join(root, "steamapps", "libraryfolders.vdf")
		data, err := os.ReadFile(vdf)
		if err != nil {
			continue
		}

		for _, match := range vdfPathRegexp.FindAllSubmatch(data, -1) {
			add(filepath.FromSlash(strings.ReplaceAll(string(match[1]), `\\`, `/`)))
		}
	}

	return libraries
}

// ReadVersion returns the version that an install's launcher settings or debug log name, or "" if
// they name none. A game without launcher settings names its version only once it has run.
func (g *Game) ReadVersion(documents, installPath string) string {
	settings := readLauncherSettings(installPath)
	if settings.RawVersion != "" {
		return settings.RawVersion
	}

	version, _, _ := strings.Cut(settings.Version, " (")
	if version = strings.TrimSpace(version); version != "" {
		return version
	}

	return g.findLogged(documents, installPath, DebugLogRelativePath, gameVersionRegexp)
}

// ReadBuild returns the build of an install, such as "build 27086590", from its revision log or
// Steam manifest, or "" if neither names one.
func (g *Game) ReadBuild(documents, installPath string) string {
	const revisionLogRelativePath = "logs/code_revisions.log"

	date := g.findLogged(documents, installPath, revisionLogRelativePath, gameTimestampRegexp)
	if date != "" {
		return "build " + date
	}

	manifest, err := os.ReadFile(filepath.Join(installPath, "..", "..", g.manifestName()))
	if match := buildIDRegexp.FindSubmatch(manifest); err == nil && match != nil {
		return "build " + string(match[1])
	}

	return ""
}

func readLauncherSettings(installPath string) (settings launcherSettings) {
	if installPath == "" {
		return settings
	}

	if data, err := os.ReadFile(files.Join(installPath, launcherFile)); err == nil {
		_ = json.Unmarshal(data, &settings)
	}

	return settings
}

// FindUserDataFolder returns the folder the game keeps the user's data in, or "" if none is found.
// Without documents, which is the user's own Documents folder, it looks only elsewhere.
func (g *Game) FindUserDataFolder(documents, installPath string) string {
	var folders []string
	gameDataPath := readLauncherSettings(installPath).GameDataPath
	if expanded := expandGameDataPath(documents, gameDataPath); expanded != "" {
		folders = append(folders, expanded)
	}

	for _, folder := range listSystemUserDataFolders(documents, g.Name, g.SteamAppID) {
		if folder != "" {
			folders = append(folders, filepath.Clean(folder))
		}
	}

	return pickExistingOrFirstFolder(folders)
}

func pickExistingOrFirstFolder(folders []string) string {
	for _, folder := range folders {
		if files.IsFolder(folder) {
			return folder
		}
	}

	if len(folders) > 0 {
		return folders[0]
	}

	return ""
}

func expandGameDataPath(documents, path string) string {
	const placeholder = "%USER_DOCUMENTS%"

	path = strings.TrimSpace(path)
	if path == "" || documents == "" && strings.Contains(path, placeholder) {
		return ""
	}

	return filepath.Clean(filepath.FromSlash(strings.ReplaceAll(path, placeholder, documents)))
}

// findLogged returns what a log in the user-data folder says of the install as it is now, which a
// log from before the last update does not.
func (g *Game) findLogged(
	documents, installPath, relativePath string, regexp *regexp.Regexp,
) string {
	user := g.FindUserDataFolder(documents, installPath)
	if user == "" {
		return ""
	}

	path := files.Join(user, relativePath)
	info, err := os.Stat(path)
	if err != nil || info.ModTime().Before(ReadInstallUpdatedAt(installPath)) {
		return ""
	}

	data, err := os.ReadFile(path)
	if match := regexp.FindSubmatch(data); err == nil && match != nil {
		return string(match[1])
	}

	return ""
}

// ReadInstallUpdatedAt returns when an install was last updated: the time of the newest file in
// its binaries folder, else in the install's own folder.
func ReadInstallUpdatedAt(installPath string) time.Time {
	if installPath == "" {
		return time.Time{}
	}

	for _, dir := range []string{filepath.Join(installPath, "binaries"), installPath} {
		children, err := os.ReadDir(dir)
		if err != nil {
			continue
		}

		var newest time.Time
		for _, child := range children {
			if child.IsDir() {
				continue
			}

			info, err := child.Info()
			if err != nil {
				continue
			}

			if info.ModTime().After(newest) {
				newest = info.ModTime()
			}
		}

		if !newest.IsZero() {
			return newest
		}
	}

	return time.Time{}
}

const betaSuffix = "-openbeta"

// CompareVersions orders two versions part by part, placing an open beta before the release of the
// same number.
func CompareVersions(first, second string) int {
	firstParts := strings.Split(strings.TrimSuffix(first, betaSuffix), ".")
	secondParts := strings.Split(strings.TrimSuffix(second, betaSuffix), ".")
	for position := range max(len(firstParts), len(secondParts)) {
		firstNumber, firstErr := toVersionPart(firstParts, position)
		secondNumber, secondErr := toVersionPart(secondParts, position)
		switch {
		case firstErr != nil && secondErr != nil:
			if order := strings.Compare(firstParts[position], secondParts[position]); order != 0 {
				return order
			}

		case firstErr != nil:
			return -1

		case secondErr != nil:
			return 1

		case firstNumber != secondNumber:
			return cmp.Compare(firstNumber, secondNumber)
		}
	}

	switch {
	case IsBeta(first) == IsBeta(second):
		return 0
	case IsBeta(first):
		return -1
	}

	return 1
}

// ResolveRelease returns the first two dot-separated numbers of a version, or "" when absent.
func ResolveRelease(version string) string {
	return releaseNumberRegexp.FindString(version)
}

// IsBeta reports whether a version ends in -openbeta.
func IsBeta(version string) bool {
	return strings.HasSuffix(version, betaSuffix)
}

// IsInstalled reports whether a version matches installVersion, including open-beta suffixes.
func IsInstalled(version, installVersion string) bool {
	return version == installVersion || IsBeta(version) && strings.HasPrefix(version, installVersion+"-")
}

func toVersionPart(parts []string, position int) (int, error) {
	if position >= len(parts) {
		return 0, nil
	}

	return strconv.Atoi(parts[position])
}

// IsWorkshopFolder reports whether folder lies inside one of the Workshop roots.
func IsWorkshopFolder(roots []string, folder string) bool {
	return slices.ContainsFunc(roots, func(root string) bool { return files.IsUnder(root, folder) })
}

// ListWorkshopFolders returns the folder of each Workshop item Steam has downloaded for g.
func (g *Game) ListWorkshopFolders() []string {
	var folders []string
	for _, root := range g.ListWorkshopRoots() {
		children, _ := os.ReadDir(root)
		for _, child := range children {
			if child.IsDir() {
				folders = append(folders, filepath.Join(root, child.Name()))
			}
		}
	}

	return folders
}

// ReadWorkshopTimes returns when the author of each Workshop item published the copy that Steam has
// downloaded, by the item's id. Steam does not record when it downloaded one.
func (g *Game) ReadWorkshopTimes() map[string]time.Time {
	times := map[string]time.Time{}
	for _, root := range g.ListWorkshopRoots() {
		manifest := "appworkshop_" + filepath.Base(root) + ".acf"
		data, err := os.ReadFile(filepath.Join(root, "..", "..", manifest))
		if err != nil {
			continue
		}

		// WorkshopItemDetails has items that are not on the disk, and newer times.
		_, installed, _ := strings.Cut(string(data), `"WorkshopItemsInstalled"`)
		installed, _, _ = strings.Cut(installed, `"WorkshopItemDetails"`)
		for _, match := range workshopTimeRegexp.FindAllStringSubmatch(installed, -1) {
			if seconds, err := strconv.ParseInt(match[2], 10, 64); err == nil {
				times[match[1]] = time.Unix(seconds, 0)
			}
		}
	}

	return times
}

// ListWorkshopRoots returns the game's Workshop folder in each Steam library.
func (g *Game) ListWorkshopRoots() []string {
	appID := strconv.Itoa(g.SteamAppID)

	var roots []string
	for _, library := range findSteamLibraries() {
		roots = append(roots, filepath.Join(library, "steamapps", "workshop", "content", appID))
	}

	return roots
}

var installRoots = []string{"clausewitz", "jomini", ScriptRoot}

// ListInstallRoots returns the folders of an install the game mounts, in order: clausewitz,
// jomini, game, then each DLC.
func (g *Game) ListInstallRoots(installPath string) ([]Root, error) {
	var roots []Root
	for _, folder := range installRoots {
		if dir := filepath.Join(installPath, folder); files.IsFolder(dir) {
			roots = append(roots, Root{Folder: dir, Origin: OriginVanilla, Stages: g.Stages})
		}
	}

	dlcFolder := filepath.Join(installPath, ScriptRoot, DLCFolder)
	dlcs, err := os.ReadDir(dlcFolder)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	for _, dlc := range dlcs {
		if dlc.IsDir() {
			roots = append(roots, Root{
				Folder: filepath.Join(dlcFolder, dlc.Name()),
				Origin: OriginVanilla,
				Stages: g.Stages,
			})
		}
	}

	return roots, nil
}

// FindDumpFolders returns the candidate dump folders under an install and its user-data folder.
func (g *Game) FindDumpFolders(documents, installPath string) []string {
	var installFolders []string
	if installPath != "" {
		for _, dump := range g.Dumps {
			dir := files.Join(installPath, dump)
			if files.IsFolder(dir) {
				installFolders = append(installFolders, dir)
			}
		}
	}

	if len(installFolders) > 0 && !files.IsFile(files.Join(installPath, launcherFile)) {
		return installFolders
	}

	var folders []string
	if user := g.FindUserDataFolder(documents, installPath); user != "" {
		for _, dump := range g.Dumps {
			folders = append(folders, files.Join(user, dump))
		}
	}

	for _, folder := range installFolders {
		if !slices.Contains(folders, folder) {
			folders = append(folders, folder)
		}
	}

	return folders
}

// ResolveProgram returns the executable path and arguments that start the game on this system.
func (g *Game) ResolveProgram(installPath string) (path string, args []string, ok bool) {
	path = resolveExecutable(installPath, g.Program)

	settingsPath := files.Join(installPath, launcherFile)
	if files.IsFile(settingsPath) {
		settings := readLauncherSettings(installPath)
		if settings.ExePath != "" {
			path = files.Join(filepath.Dir(settingsPath), settings.ExePath)
		}

		args = settings.ExeArgs
	}

	return path, append(args, g.DebugArgs...), path != ""
}

// SteamSharedLibraryPath returns the path to the game's bundled Steam shared library on this
// system, or "" if the game has none for this system.
func (g *Game) SteamSharedLibraryPath(installPath string) string {
	rel := g.SteamSharedLibrary[systemKey()]
	if rel == "" {
		return ""
	}

	return files.Join(installPath, rel)
}

const checksumRelativePath = "binaries/checksum.txt"

// ReadChecksum returns the checksum written beside an install's program, or "" if absent.
func ReadChecksum(installPath string) string {
	data, err := os.ReadFile(files.Join(installPath, checksumRelativePath))
	if err != nil {
		return ""
	}

	return strings.TrimSpace(string(data))
}
