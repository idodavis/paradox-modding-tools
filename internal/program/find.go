package program

import (
	"os"
	"os/exec"

	"paradox-modding-tools/internal/files"
)

// Find returns the path of a program by its name without an ending. It looks on the PATH, and then
// in folders below the user's home, each a relative path from there. It returns false where none of
// them has it. A script that only a command line can start, as npm writes on Windows, is passed
// over.
func Find(name string, homeFolders []string) (string, bool) {
	fileName := toFileName(name)
	if path, err := exec.LookPath(fileName); err == nil {
		return path, true
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}

	for _, folder := range homeFolders {
		if path, err := exec.LookPath(files.Join(home, folder+"/"+fileName)); err == nil {
			return path, true
		}
	}

	return "", false
}
