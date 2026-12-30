package program

import (
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

// An InstalledShell is a shell this computer has, with the arguments it is started with.
type InstalledShell struct {
	Name string   `json:"name"`
	Path string   `json:"path"`
	Args []string `json:"args"`
}

// ListInstalledShells returns the shells this computer has, the one PMT would pick first.
func ListInstalledShells() []InstalledShell { return listInstalledShells() }

// A ShellVariable is an environment variable every shell is given over PMT's own.
type ShellVariable struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	Help  string `json:"help"`
}

// ListShellVariables returns the environment variables every shell is given on this system.
func ListShellVariables() []ShellVariable {
	trueColor := ShellVariable{Name: "COLORTERM", Value: "truecolor", Help: "Full colors, from the theme's terminal colors"}

	return []ShellVariable{trueColor, systemShellVariable}
}

// ConsoleBuild returns the build of Windows whose pseudo-terminal a shell runs under, which the
// terminal that draws it must know. It is 0 on Linux.
func ConsoleBuild() int { return consoleBuild() }

// A Shell is a program running under a pseudo-terminal. It keeps the newest of its output, 4 MB at
// least, for each window that comes to show it. Several goroutines may use it at once.
type Shell struct {
	console *console

	// programEnded is closed once the program has ended, and ended once its output is read to its
	// end too.
	programEnded chan struct{}
	ended        chan struct{}

	// mu guards the fields below, and changed is told of each change that a goroutine waits for.
	mu      sync.Mutex
	changed *sync.Cond

	columns, rows int
	output        outputTail
	readers       map[*Reader]bool

	isClosed bool
	hasEnded bool // its output is read to its end
}

// StartShell starts a program under a new pseudo-terminal of a size in characters. It is given the
// variables of every shell, and the program's own over them. Its Input, OnOutput, OnError and
// IsDetached are not looked at.
func StartShell(program Program, columns, rows int) (*Shell, error) {
	const outputLimit = 4 << 20

	command := exec.Command(program.Path, program.Args...)
	if command.Err != nil {
		return nil, command.Err
	}

	command.Dir = program.Folder
	command.Env = os.Environ()
	for _, variable := range ListShellVariables() {
		command.Env = append(command.Env, variable.Name+"="+variable.Value)
	}
	command.Env = append(command.Env, program.Variables...)

	shell := &Shell{
		programEnded: make(chan struct{}), ended: make(chan struct{}),
		columns: max(columns, 1), rows: max(rows, 1),
		output: outputTail{limit: outputLimit}, readers: map[*Reader]bool{},
	}
	shell.changed = sync.NewCond(&shell.mu)

	var err error
	if shell.console, err = startConsole(command, shell.columns, shell.rows); err != nil {
		return nil, err
	}

	go shell.receive()
	go func() {
		shell.console.wait()
		close(shell.programEnded)
		shell.Close()
	}()

	return shell, nil
}

// Write sends the program what was typed. It returns an error once the shell has ended.
func (s *Shell) Write(typed []byte) (int, error) { return s.console.write(typed) }

// Resize changes the size of the shell's pseudo-terminal, in characters. It does nothing for the
// size it has, for one without a column or a row, and once the shell is closed.
func (s *Shell) Resize(columns, rows int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	isSame := columns == s.columns && rows == s.rows
	if s.isClosed || isSame || columns < 1 || rows < 1 {
		return nil
	}

	if err := s.console.resize(columns, rows); err != nil {
		return err
	}
	s.columns, s.rows = columns, rows

	return nil
}

// Close ends the program and those it runs in the pseudo-terminal, by force where they have not
// ended in two seconds. What they wrote last can still be read. A second call does nothing.
func (s *Shell) Close() {
	s.mu.Lock()
	wasClosed := s.isClosed
	s.isClosed = true
	s.changed.Broadcast()
	s.mu.Unlock()

	if wasClosed {
		return
	}

	// Closing the console may wait for its output to be read, which takes mu. No Resize reaches a
	// closed console, since each holds mu and asks first.
	s.console.close()

	select {
	case <-s.programEnded:
		s.console.programGroup.leave()
	case <-time.After(stopDelay):
		s.console.programGroup.end() // as Git Bash, which misses a close while it starts
	}
}

// Wait waits until the program has ended and its output is read to its end.
func (s *Shell) Wait() { <-s.ended }

// receive reads the program's output to its end. The program waits while nothing is read.
func (s *Shell) receive() {
	defer close(s.ended)

	chunk := make([]byte, 32<<10)
	for {
		count, err := s.console.read(chunk)

		s.mu.Lock()
		_, _ = s.output.Write(chunk[:count]) // it returns no error
		s.hasEnded = err != nil
		s.changed.Broadcast()
		for !s.hasEnded && !s.isClosed && s.hasReaderBehind() {
			s.changed.Wait()
		}
		s.mu.Unlock()

		if err != nil {
			return
		}
	}
}

// hasReaderBehind reports whether a window has drawn too little of the output for more to be read.
// The caller holds mu.
func (s *Shell) hasReaderBehind() bool {
	const behindLimit = 512 << 10

	for reader := range s.readers {
		if s.output.end-reader.drawn > behindLimit {
			return true
		}
	}

	return false
}

// A Reader reads a shell's output for one window, from the oldest the shell keeps. The shell's
// program waits while the window has not drawn enough of what there is, until the Reader is closed.
type Reader struct {
	shell *Shell

	// position is how much of all the shell wrote has been read, and drawn how much of it the
	// window has drawn, in bytes. The shell's mu guards them.
	position int64
	drawn    int64

	isClosed bool
}

// NewReader returns a Reader of the shell's output, which the caller must close.
func (s *Shell) NewReader() *Reader {
	reader, _ := s.NewReaderAt(0)

	return reader
}

// NewReaderAt returns a Reader that starts at a position in all the shell wrote, or at the oldest
// output it keeps where that is later, and the position. The caller must close the Reader.
func (s *Shell) NewReaderAt(position int64) (*Reader, int64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	position = max(position, s.output.start())
	reader := &Reader{shell: s, position: position, drawn: position}
	s.readers[reader] = true

	return reader, position
}

// Read fills content with the output that comes next, waiting until there is some. It returns
// io.EOF once the shell has ended and all is read, and once the Reader is closed.
func (r *Reader) Read(content []byte) (int, error) {
	shell := r.shell
	shell.mu.Lock()
	defer shell.mu.Unlock()

	for !r.isClosed && !shell.hasEnded && r.position == shell.output.end {
		shell.changed.Wait()
	}
	if r.isClosed || r.position == shell.output.end {
		return 0, io.EOF
	}

	// A shell that is closing waits for no window, and may have dropped what was not read.
	oldest := shell.output.start()
	r.position = max(r.position, oldest)
	count := copy(content, shell.output.content[r.position-oldest:])
	r.position += int64(count)

	return count, nil
}

// Acknowledge says that the window has drawn a number of bytes more of what was read.
func (r *Reader) Acknowledge(count int) {
	r.shell.mu.Lock()
	defer r.shell.mu.Unlock()

	r.drawn += int64(count)
	r.shell.changed.Broadcast()
}

// Close ends the reading, and a Read that is waiting.
func (r *Reader) Close() error {
	r.shell.mu.Lock()
	defer r.shell.mu.Unlock()

	r.isClosed = true
	delete(r.shell.readers, r)
	r.shell.changed.Broadcast()

	return nil
}
