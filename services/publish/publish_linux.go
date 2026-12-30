package publish

import "github.com/ebitengine/purego"

// packBytes is the 4-byte struct packing of Steam callback structs on Linux.
const packBytes = 4

// loadSharedLibrary opens a Linux shared object with dlopen and returns its handle.
func loadSharedLibrary(path string) (uintptr, error) {
	return purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
}

// findSharedSymbol looks up an exported symbol in a loaded Linux shared object with dlsym.
func findSharedSymbol(handle uintptr, name string) (uintptr, error) {
	return purego.Dlsym(handle, name)
}
