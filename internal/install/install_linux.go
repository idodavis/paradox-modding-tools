package install

import (
	"fmt"
	"os"
	"path/filepath"

	"paradox-modding-tools/internal/files"
)

// currentSystem returns Linux.
func currentSystem() System {
	return Linux
}

// documentsFolder returns Documents in the user's own folder.
func documentsFolder() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(home, "Documents"), nil
}

// listUserFolders returns the folders on Linux that may hold the user's Paradox Interactive
// folder, in order: the XDG data folder, Documents, then the Documents folder of the game's Proton
// prefix in each library, where a game with no Linux build writes.
func listUserFolders(game *Game) []string {
	home, homeErr := os.UserHomeDir()
	xdgFolder := os.Getenv("XDG_DATA_HOME")
	if xdgFolder == "" && homeErr == nil {
		xdgFolder = filepath.Join(home, ".local", "share")
	}

	var folders []string
	if xdgFolder != "" {
		folders = append(folders, xdgFolder)
	}

	if documents, err := documentsFolder(); err == nil {
		folders = append(folders, documents)
	}

	for _, store := range stores {
		for _, library := range store.listLibraries() {
			folders = append(folders, files.Join(library, fmt.Sprintf(store.ProtonDocuments, game.SteamAppID)))
		}
	}

	return folders
}
