package terminal

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/program"
)

// systemShellVariable is the fix Claude Code documents for what a Windows console leaves on its
// screen.
var systemShellVariable = ShellVariable{
	Name: "CLAUDE_CODE_ALT_SCREEN_FULL_REPAINT", Value: "1",
	Help: "Claude Code draws its whole screen again at each change, which a Windows console needs",
}

// consoleBuild returns the build of this Windows.
func consoleBuild() int { return int(windows.RtlGetVersion().BuildNumber) }

// ListInstalledShells returns PowerShell 7, Windows PowerShell, Git Bash, and WSL where it has a
// distribution to start, each where it is installed.
func (s *Service) ListInstalledShells() []InstalledShell {
	var shells []InstalledShell
	add := func(name string, args []string, paths ...string) {
		for _, path := range paths {
			if files.IsFile(path) {
				shells = append(shells, InstalledShell{Name: name, Path: path, Args: args})

				return
			}
		}
	}

	// Windows always has this folder, and no shell is found in "".
	system, _ := windows.GetSystemDirectory()

	add("PowerShell 7", nil, listPowerShellPaths()...)
	add("Windows PowerShell", nil, filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe"))

	// As a login shell it reads the user's profile, with their prompt.
	add("Git Bash", []string{"--login", "-i"}, listGitBashPaths()...)

	// Without a distribution, wsl.exe only offers to install one.
	const distributions = `Software\Microsoft\Windows\CurrentVersion\Lxss`
	if readRegistry(registry.CURRENT_USER, distributions, "DefaultDistribution") != "" {
		add("WSL", nil, filepath.Join(system, "wsl.exe"))
	}

	return shells
}

// listPowerShellPaths returns where PowerShell 7 may be: on the PATH, then where its installer put
// each version.
func listPowerShellPaths() []string {
	const installedVersions = `SOFTWARE\Microsoft\PowerShellCore\InstalledVersions`

	var paths []string
	if path, err := exec.LookPath("pwsh"); err == nil {
		paths = append(paths, path)
	}

	key, err := registry.OpenKey(registry.LOCAL_MACHINE, installedVersions, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return paths // it was installed by no installer
	}

	defer func() { _ = key.Close() }()

	// A list that cannot be read is an empty one.
	versions, _ := key.ReadSubKeyNames(-1)
	for _, version := range versions {
		folder := readRegistry(registry.LOCAL_MACHINE, installedVersions+`\`+version, "InstallDir")
		paths = append(paths, filepath.Join(folder, "pwsh.exe"))
	}

	return paths
}

// listGitBashPaths returns where Git Bash may be: beside the git on the PATH, then where Git for
// Windows was installed for all users or for this one.
func listGitBashPaths() []string {
	const installedGit = `SOFTWARE\GitForWindows`

	var folders []string
	if git, err := exec.LookPath("git"); err == nil {
		folders = append(folders, filepath.Dir(filepath.Dir(git))) // git.exe is in cmd or bin
	}
	for _, root := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
		folders = append(folders, readRegistry(root, installedGit, "InstallPath"))
	}

	paths := make([]string, len(folders))
	for position, folder := range folders {
		paths[position] = filepath.Join(folder, "bin", "bash.exe")
	}

	return paths
}

// readRegistry returns a text of Windows' registry, or "" where there is none.
func readRegistry(root registry.Key, path, name string) string {
	key, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}

	defer func() { _ = key.Close() }()

	// A name that is missing gives "".
	text, _, _ := key.GetStringValue(name)

	return text
}

// A console is a Windows pseudo console with the program that runs under it.
type console struct {
	handle  windows.Handle
	process windows.Handle
	group   program.Group

	// input and output are PMT's ends of the console's two pipes.
	input  *os.File
	output *os.File
}

// startConsole starts a command under a new pseudo console that reads and writes UTF-8.
func startConsole(command *exec.Cmd, columns, rows int) (*console, error) {
	consoleInput, input, err := os.Pipe()
	if err != nil {
		return nil, err
	}

	// The console has copies of its own of the ends it is given.
	defer func() { _ = consoleInput.Close() }()

	output, consoleOutput, err := os.Pipe()
	if err != nil {
		return nil, errors.Join(err, input.Close())
	}

	defer func() { _ = consoleOutput.Close() }()

	made := &console{input: input, output: output}
	size := windows.Coord{X: int16(columns), Y: int16(rows)}
	err = windows.CreatePseudoConsole(
		size, windows.Handle(consoleInput.Fd()), windows.Handle(consoleOutput.Fd()), 0, &made.handle,
	)
	if err != nil {
		return nil, errors.Join(err, input.Close(), output.Close())
	}

	process, err := startInConsole(command, made.handle)
	if err != nil {
		// Nothing reads the output yet, and the console would wait for it.
		_ = output.Close()
		made.close()

		return nil, err
	}

	made.process = process.Process
	made.group = program.MakeGroup(process.Process)
	setUTF8(process)

	return made, nil
}

// startInConsole starts a command attached to a pseudo console, which Go's os/exec cannot.
func startInConsole(command *exec.Cmd, console windows.Handle) (windows.ProcessInformation, error) {
	var process windows.ProcessInformation

	attributes, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return process, err
	}

	defer attributes.Delete()

	// This attribute's value is the handle itself, and not the address of one.
	value := *(*unsafe.Pointer)(unsafe.Pointer(&console))
	err = attributes.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, value, unsafe.Sizeof(console))
	if err != nil {
		return process, err
	}

	// With the flag and no handles the program writes to its console. Without it, it would write to
	// whatever PMT itself was given to write to.
	startup := &windows.StartupInfoEx{ProcThreadAttributeList: attributes.List()}
	startup.Cb = uint32(unsafe.Sizeof(*startup))
	startup.Flags = windows.STARTF_USESTDHANDLES

	args := append([]string{command.Path}, command.Args[1:]...)
	commandLine, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(args))
	if err != nil {
		return process, err
	}

	var folder *uint16 // nil for PMT's own
	if command.Dir != "" {
		if folder, err = windows.UTF16PtrFromString(command.Dir); err != nil {
			return process, err
		}
	}

	environment, err := encodeEnvironment(command.Environ())
	if err != nil {
		return process, err
	}

	const flags = windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT
	err = windows.CreateProcess(
		nil, commandLine, nil, nil, false, flags, &environment[0], folder, &startup.StartupInfo, &process,
	)
	if err != nil {
		return process, err
	}

	return process, windows.CloseHandle(process.Thread)
}

// encodeEnvironment returns environment variables as CreateProcess takes them: each with a zero
// after it, and one more at the end.
func encodeEnvironment(variables []string) ([]uint16, error) {
	var block []uint16
	for _, variable := range variables {
		text, err := windows.UTF16FromString(variable)
		if err != nil {
			return nil, err
		}

		block = append(block, text...)
	}

	return append(block, 0), nil
}

// consoleMu has PMT attach to one console at a time, since Windows allows no more.
var consoleMu sync.Mutex

// setUTF8 makes UTF-8 the encoding of a program's console, which else has the system's old one and
// prints git's output wrong. PMT attaches to the console for that, so nothing may close the console
// meanwhile. A development build has a console of its own, and can attach to no other.
func setUTF8(process windows.ProcessInformation) {
	const utf8, attachTime, attachDelay = 65001, 2 * time.Second, 5 // the delay in ms

	kernel := windows.NewLazySystemDLL("kernel32.dll")
	attachConsole, freeConsole := kernel.NewProc("AttachConsole"), kernel.NewProc("FreeConsole")

	consoleMu.Lock()
	defer consoleMu.Unlock()

	// A program has no console to attach to until it runs.
	for start := time.Now(); time.Since(start) < attachTime; {
		isAttached, _, err := attachConsole.Call(uintptr(process.ProcessId))
		if isAttached != 0 {
			// Where it cannot be set, the console stays as it was.
			_ = windows.SetConsoleOutputCP(utf8)
			_ = windows.SetConsoleCP(utf8)
			_, _, _ = freeConsole.Call()

			return
		}

		hasOwnConsole := errors.Is(err, windows.ERROR_ACCESS_DENIED)
		waited, _ := windows.WaitForSingleObject(process.Process, attachDelay)
		if hasOwnConsole || waited == windows.WAIT_OBJECT_0 {
			return
		}
	}
}

// read reads the output. The pipe is closed once it has ended.
func (c *console) read(content []byte) (int, error) {
	count, err := c.output.Read(content)
	if err != nil {
		_ = c.output.Close()
	}

	return count, err
}

func (c *console) write(typed []byte) (int, error) { return c.input.Write(typed) }

// resize changes the size, at which the console draws its whole screen again.
func (c *console) resize(columns, rows int) error {
	return windows.ResizePseudoConsole(c.handle, windows.Coord{X: int16(columns), Y: int16(rows)})
}

// wait waits for the program to end.
func (c *console) wait() {
	// It can fail only for a handle that is none.
	_, _ = windows.WaitForSingleObject(c.process, windows.INFINITE)
	_ = windows.CloseHandle(c.process)
}

// close closes the console, which ends each program attached to it. On an older Windows it returns
// once the last of the output is read.
func (c *console) close() {
	windows.ClosePseudoConsole(c.handle)
	_ = c.input.Close()
}
