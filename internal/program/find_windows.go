package program

// toFileName returns the name of a program's file: the name with .exe, the one ending of a program
// Windows itself can start.
func toFileName(name string) string { return name + ".exe" }
