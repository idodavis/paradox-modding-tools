package publish

import "syscall"

// packBytes is the 8-byte struct packing of Steam callback structs on Windows.
const packBytes = 8

// loadSharedLibrary loads a Windows DLL and returns its module handle.
func loadSharedLibrary(path string) (uintptr, error) {
	handle, err := syscall.LoadLibrary(path)

	return uintptr(handle), err
}

// findSharedSymbol looks up an exported symbol in a loaded Windows DLL by name.
func findSharedSymbol(handle uintptr, name string) (uintptr, error) {
	return syscall.GetProcAddress(syscall.Handle(handle), name)
}
