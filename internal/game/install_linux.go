package game

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"paradox-modding-tools/internal/files"
)

// systemKey names this operating system in facts tables such as steam_shared_library.
func systemKey() string { return "linux" }

// listDefaultSteamRoots returns the standard Linux Steam folders across native and Flatpak
// installs.
func listDefaultSteamRoots() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}

	return []string{
		filepath.Join(home, ".steam", "steam"),
		filepath.Join(home, ".local", "share", "Steam"),
		filepath.Join(home, ".var", "app", "com.valvesoftware.Steam", ".local", "share", "Steam"),
	}
}

// listSystemUserDataFolders returns the Linux Paradox Interactive folders across XDG data,
// Documents, and Proton prefixes.
func listSystemUserDataFolders(gameName string, steamAppID int) []string {
	var folders []string
	home, homeErr := os.UserHomeDir()
	xdg := os.Getenv("XDG_DATA_HOME")
	if xdg == "" && homeErr == nil {
		xdg = filepath.Join(home, ".local", "share")
	}

	if xdg != "" {
		folders = append(folders, filepath.Join(xdg, "Paradox Interactive", gameName))
	}

	if homeErr == nil {
		folders = append(folders, filepath.Join(home, "Documents", "Paradox Interactive", gameName))
	}

	appID := strconv.Itoa(steamAppID)
	for _, steam := range findSteamLibraries() {
		folders = append(folders, filepath.Join(
			steam, "steamapps", "compatdata", appID,
			"pfx", "drive_c", "users", "steamuser",
			"Documents", "Paradox Interactive", gameName,
		))
	}

	return folders
}

// resolveExecutable returns the Linux game executable path below installPath when one exists
// without ".exe", or "" otherwise.
func resolveExecutable(installPath string, paths []string) string {
	for _, rel := range paths {
		noExt := files.Join(installPath, strings.TrimSuffix(rel, ".exe"))
		if files.IsFile(noExt) {
			return noExt
		}
	}

	return ""
}
