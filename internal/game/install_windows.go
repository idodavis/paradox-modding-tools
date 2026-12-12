package game

import "golang.org/x/sys/windows"

// currentSystem returns Windows.
func currentSystem() system {
	return systemWindows
}

// documentsFolder returns the user's Documents folder. It asks Windows where Documents is, since
// the user or OneDrive can move it out of the user's own folder.
func documentsFolder() (string, error) {
	return windows.KnownFolderPath(windows.FOLDERID_Documents, 0)
}

// listUserFolders returns the folder on Windows that may hold the user's Paradox Interactive
// folder: Documents. It returns none where Windows does not say where Documents is.
func listUserFolders(Game) []string {
	documents, err := documentsFolder()
	if err != nil {
		return nil
	}

	return []string{documents}
}
