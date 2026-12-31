package files

import "path/filepath"

// foldsCase is false, since Linux tells upper and lower case apart in a file's name.
const foldsCase = false

// resolveLinks follows the symbolic links in a path.
func resolveLinks(path string) (string, error) {
	return filepath.EvalSymlinks(path)
}
