package terminal

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"paradox-modding-tools/internal/program"
)

// systemShellVariable names a terminal that draws what xterm.js does.
var systemShellVariable = ShellVariable{
	Name: "TERM", Value: "xterm-256color",
	Help: "The terminal a program writes for, by which it picks its colors and keys",
}

// consoleBuild returns 0, as Linux has no builds of Windows.
func consoleBuild() int { return 0 }

// ListInstalledShells returns the user's own shell, then those /etc/shells lists, then sh: each
// that is on disk, once.
func (s *Service) ListInstalledShells() []InstalledShell {
	paths := []string{os.Getenv("SHELL")}

	// A system with no such file lists no shell there.
	text, _ := os.ReadFile("/etc/shells")
	for line := range strings.Lines(string(text)) {
		paths = append(paths, strings.TrimSpace(line))
	}
	if path, err := exec.LookPath("sh"); err == nil {
		paths = append(paths, path)
	}

	var shells []InstalledShell
	var stats []os.FileInfo
	for _, path := range paths {
		stat, err := os.Stat(path)
		if err != nil || stat.IsDir() || !filepath.IsAbs(path) {
			continue
		}

		// /bin/bash and /usr/bin/bash are often one file.
		if slices.ContainsFunc(stats, func(other os.FileInfo) bool { return os.SameFile(other, stat) }) {
			continue
		}

		stats = append(stats, stat)
		shells = append(shells, InstalledShell{Name: filepath.Base(path), Path: path})
	}

	return shells
}

// A console is a Linux pseudo-terminal with the program that runs on it.
type console struct {
	command *exec.Cmd
	group   program.Group

	// terminal is PMT's end of the pseudo-terminal. The program has the other.
	terminal *os.File

	// hasRead is closed once the output is read to its end.
	hasRead chan struct{}
}

// startConsole starts a command on a new pseudo-terminal, as the first of a session of its own.
func startConsole(command *exec.Cmd, columns, rows int) (*console, error) {
	terminal, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		return nil, err
	}

	made := &console{command: command, terminal: terminal, hasRead: make(chan struct{})}
	if err := made.start(columns, rows); err != nil {
		_ = terminal.Close()

		return nil, err
	}

	return made, nil
}

func (c *console) start(columns, rows int) error {
	var number int
	err := c.control(func(fd int) (err error) {
		// The program's end is locked until it is asked for.
		if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
			return err
		}
		number, err = unix.IoctlGetInt(fd, unix.TIOCGPTN)

		return err
	})
	if err != nil {
		return err
	}
	if err := c.resize(columns, rows); err != nil {
		return err
	}

	programEnd, err := os.OpenFile("/dev/pts/"+strconv.Itoa(number), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		return err
	}

	// The program has copies of its own.
	defer func() { _ = programEnd.Close() }()

	c.command.Stdin, c.command.Stdout, c.command.Stderr = programEnd, programEnd, programEnd
	c.command.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := c.command.Start(); err != nil {
		return err
	}

	// The first program of a session is the first of a process group too.
	c.group = program.MakeGroup(c.command.Process.Pid)

	return nil
}

// control runs a function with the pseudo-terminal's descriptor. File.Fd would make the file a
// blocking one, whose Close wakes no read.
func (c *console) control(run func(fd int) error) error {
	conn, err := c.terminal.SyscallConn()
	if err != nil {
		return err
	}

	var runErr error
	if err := conn.Control(func(fd uintptr) { runErr = run(int(fd)) }); err != nil {
		return err
	}

	return runErr
}

// read reads the output. Linux ends it with an error once no program has the terminal.
func (c *console) read(content []byte) (int, error) {
	count, err := c.terminal.Read(content)
	if err != nil {
		close(c.hasRead)
	}

	return count, err
}

func (c *console) write(typed []byte) (int, error) { return c.terminal.Write(typed) }

// resize changes the size, which the program hears of as SIGWINCH.
func (c *console) resize(columns, rows int) error {
	size := &unix.Winsize{Col: uint16(columns), Row: uint16(rows)}

	return c.control(func(fd int) error { return unix.IoctlSetWinsize(fd, unix.TIOCSWINSZ, size) })
}

// wait waits for the program to end and for what it wrote last to be read.
func (c *console) wait() {
	const lastRead = 100 * time.Millisecond

	// How a shell ended is no error of PMT's.
	_ = c.command.Wait()

	// A program the shell left running holds the terminal open, and its output would not end.
	_ = c.terminal.SetReadDeadline(time.Now().Add(lastRead))
	<-c.hasRead
}

// close closes the terminal, at which Linux hangs up on the programs of the session.
func (c *console) close() { _ = c.terminal.Close() }
