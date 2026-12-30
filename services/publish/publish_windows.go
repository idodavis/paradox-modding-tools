package publish

import (
	"syscall"

	"paradox-modding-tools/internal/game"
)

// packBytes is the 8-byte struct packing of Steam callback structs on Windows.
const packBytes = 8

// lookupSteamSharedLibrary returns the game's Windows Steam DLL path under the install root.
func lookupSteamSharedLibrary(row *game.Game) (string, bool) {
	rel, ok := row.SteamSharedLibrary["windows"]

	return rel, ok && rel != ""
}

// loadSharedLibrary loads a Windows DLL and returns its module handle.
func loadSharedLibrary(path string) (uintptr, error) {
	handle, err := syscall.LoadLibrary(path)

	return uintptr(handle), err
}

// findSharedSymbol looks up an exported symbol in a loaded Windows DLL by name.
func findSharedSymbol(handle uintptr, name string) (uintptr, error) {
	return syscall.GetProcAddress(syscall.Handle(handle), name)
}
