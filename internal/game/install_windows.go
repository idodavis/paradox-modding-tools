package game

import (
	"os"
	"path/filepath"

	"paradox-modding-tools/internal/files"
)

// systemKey names this operating system in facts tables such as steam_shared_library.
func systemKey() string { return "windows" }

// listDefaultSteamRoots returns the standard Windows Program Files Steam folders.
func listDefaultSteamRoots() []string {
	var roots []string
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
		if base := os.Getenv(env); base != "" {
			roots = append(roots, filepath.Join(base, "Steam"))
		}
	}

	return roots
}

// listSystemUserDataFolders returns the Windows Documents Paradox Interactive folder for gameName.
func listSystemUserDataFolders(gameName string, _ int) []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}

	return []string{filepath.Join(home, "Documents", "Paradox Interactive", gameName)}
}

// resolveExecutable returns the Windows game executable path below installPath, or "" when none is
// listed.
func resolveExecutable(installPath string, paths []string) string {
	for _, rel := range paths {
		if rel != "" {
			return files.Join(installPath, rel)
		}
	}

	return ""
}
