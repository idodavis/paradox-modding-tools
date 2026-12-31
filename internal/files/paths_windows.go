package files

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// foldsCase is true, as git init sets core.ignorecase on Windows.
const foldsCase = true

// resolveLinks asks Windows for the final path, since Go follows no junction. A folder on a mapped
// network drive keeps the drive's letter.
func resolveLinks(path string) (string, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}

	const shares = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE
	handle, err := windows.CreateFile(
		name, 0, shares, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0,
	)
	if err != nil {
		return "", err
	}
	defer func() { _ = windows.CloseHandle(handle) }()

	final := make([]uint16, windows.MAX_LONG_PATH)
	length, err := windows.GetFinalPathNameByHandle(handle, &final[0], uint32(len(final)), 0)
	if err != nil {
		return "", err
	}

	resolved := windows.UTF16ToString(final[:length])
	if strings.HasPrefix(resolved, `\\?\UNC\`) {
		return filepath.Clean(path), nil
	}

	return strings.TrimPrefix(resolved, `\\?\`), nil
}
