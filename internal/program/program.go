// Package program starts every other program PMT runs: git, npm, an agent, the game, PMT's own
// second copy and the shells of the terminal. Run runs one to its end, Start keeps one running to
// write to, and StartShell runs one under a pseudo-terminal. None shows a console window.
//
// A program that cannot be started is an error of Go's os/exec, one that fails is an ExitError, and
// one that was stopped is ErrStopped.
package program

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// A Program is a program to start, and how it runs.
type Program struct {
	// Path is the program's path, or its name alone where it is on the PATH.
	Path string
	Args []string

	// Folder is the folder it starts in, and PMT's own where it is "".
	Folder string

	// Variables are the environment variables it is given over PMT's own, each as NAME=value.
	Variables []string

	// Input is all it is given to read by Run. One that Start starts is written to by its Process.
	Input []byte

	// OnOutput and OnError are given each line it writes to its output and as an error, without its
	// line ending, and a blank line is left out. The program waits while they work. One may be
	// called while the other works.
	OnOutput func(line []byte)
	OnError  func(line []byte)

	// IsDetached is whether the program is no part of PMT, as the game: it shows its own window,
	// and nothing it writes is read.
	IsDetached bool

	// EndsChildren is whether the programs it started end when it ends by itself. They run on
	// otherwise. Those of a program that is stopped always end.
	EndsChildren bool
}

// ErrStopped is the error of a program that was stopped before it ended by itself.
var ErrStopped = errors.New("stopped")

// An ExitError is the error of a program that ended with another code than 0.
type ExitError struct {
	Path     string
	ExitCode int // -1 for a program the system ended

	// Text is the last it wrote as an error, and may be "".
	Text string
}

func (e *ExitError) Error() string {
	if e.Text != "" {
		return e.Text
	}

	return fmt.Sprintf("%s ended with code %d", filepath.Base(e.Path), e.ExitCode)
}

// Run runs a program to its end and returns its output, which is empty where OnOutput is given it.
// The output is returned with the error of a program that fails. The program is stopped once ctx is
// done.
func Run(ctx context.Context, program Program) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, ErrStopped
	}

	var output bytes.Buffer
	command := exec.Command(program.Path, program.Args...)
	if !program.IsDetached {
		command.Stdin = bytes.NewReader(program.Input)
		command.Stdout = &output
	}

	process, err := startProcess(ctx, program, command, nil)
	if err != nil {
		return nil, err
	}

	err = process.Wait()

	return output.Bytes(), err
}

// Start starts a program and returns it running. The program is stopped once ctx is done.
func Start(ctx context.Context, program Program) (*Process, error) {
	if ctx.Err() != nil {
		return nil, ErrStopped
	}

	command := exec.Command(program.Path, program.Args...)
	input, err := command.StdinPipe()
	if err != nil {
		return nil, err
	}

	return startProcess(ctx, program, command, input)
}

// A Process is a program that Start started. Several goroutines may use it at once.
type Process struct {
	command      *exec.Cmd
	programGroup programGroup
	input        io.WriteCloser // nil for a program of Run's
	cancel       context.CancelFunc
	endsChildren bool

	outputLines lineWriter
	errorLines  lineWriter
	errorTail   outputTail

	// ended is closed once the program has ended and all it wrote is read. err is set before.
	ended chan struct{}
	err   error
}

// stopDelay is how long a program that was asked to end may take, and how long the output of one
// that has ended is read on while another program it started holds it open.
const stopDelay = 2 * time.Second

func startProcess(
	ctx context.Context, program Program, command *exec.Cmd, input io.WriteCloser,
) (*Process, error) {
	const errorLimit = 64 << 10

	process := &Process{
		command: command, input: input, ended: make(chan struct{}),
		endsChildren: program.EndsChildren,
		outputLines:  lineWriter{give: program.OnOutput},
		errorLines:   lineWriter{give: program.OnError},
		errorTail:    outputTail{limit: errorLimit},
	}

	command.Dir = program.Folder
	command.Env = append(os.Environ(), program.Variables...)
	command.WaitDelay = stopDelay
	if program.OnOutput != nil {
		command.Stdout = &process.outputLines
	}

	var err error
	if program.IsDetached {
		err = command.Start()
	} else {
		command.Stderr = io.MultiWriter(&process.errorTail, &process.errorLines)
		process.programGroup, err = startGroup(command)
	}
	if err != nil {
		return nil, err
	}

	ctx, process.cancel = context.WithCancel(ctx)
	go process.await(ctx)

	return process, nil
}

// Write sends the program input. It returns an error once the program has ended.
func (p *Process) Write(content []byte) (int, error) { return p.input.Write(content) }

// Wait waits for the program to end and returns its error, if any.
func (p *Process) Wait() error {
	<-p.ended

	return p.err
}

// Stop ends the program and every program it started, and returns once they have ended. The program
// is asked first, and is ended where it has not done so in two seconds.
func (p *Process) Stop() {
	p.cancel()
	<-p.ended
}

// await waits for the program to end, or stops it once ctx is done.
func (p *Process) await(ctx context.Context) {
	defer close(p.ended)
	defer p.cancel()

	var waitErr error
	waited := make(chan struct{})
	go func() {
		defer close(waited)

		waitErr = p.command.Wait()
	}()

	select {
	case <-waited:
		if p.endsChildren {
			p.programGroup.end()
		} else {
			p.programGroup.leave()
		}

		p.err = p.toError(waitErr)
	case <-ctx.Done():
		p.stop(waited)
		p.err = ErrStopped
	}

	p.outputLines.close()
	p.errorLines.close()
}

func (p *Process) stop(waited <-chan struct{}) {
	isAsked := p.programGroup.ask()
	if p.input != nil {
		// On Windows it may wait for a Write until the program ends, and it fails for one that has.
		go func() { _ = p.input.Close() }()
		isAsked = true
	}

	if isAsked {
		select {
		case <-waited:
		case <-time.After(stopDelay):
		}
	}

	// The group holds no detached program. Ending one that has ended is an error that says so.
	p.programGroup.end()
	_ = p.command.Process.Kill()
	<-waited
}

func (p *Process) toError(waitErr error) error {
	if errors.Is(waitErr, exec.ErrWaitDelay) {
		return nil // it ended well, and one it started runs on
	}

	if exitErr, ok := errors.AsType[*exec.ExitError](waitErr); ok {
		text := strings.TrimSpace(string(p.errorTail.content))

		return &ExitError{Path: p.command.Path, ExitCode: exitErr.ExitCode(), Text: text}
	}

	return waitErr
}

// A lineWriter gives each line written to it to a function, and passes over all where that is nil.
type lineWriter struct {
	give func(line []byte)
	rest []byte // the line that has not ended yet
}

func (w *lineWriter) Write(content []byte) (int, error) {
	count := len(content)
	if w.give == nil {
		return count, nil
	}

	for {
		line, rest, hasEnded := bytes.Cut(content, []byte("\n"))
		w.rest = append(w.rest, line...)
		if !hasEnded {
			return count, nil
		}

		w.close()
		content = rest
	}
}

// close ends the line that has not ended, and gives it.
func (w *lineWriter) close() {
	line := bytes.TrimSuffix(w.rest, []byte("\r"))

	// The function may keep the line it is given, so the next has memory of its own.
	w.rest = nil
	if len(bytes.TrimSpace(line)) > 0 {
		w.give(line)
	}
}

// An outputTail holds the newest of what a program has written: a limit of bytes at least, and
// twice that at most, so that what it drops is dropped a limit at a time.
type outputTail struct {
	limit   int
	content []byte
	end     int64 // how many bytes were written in all
}

func (t *outputTail) Write(content []byte) (int, error) {
	t.content = append(t.content, content...)
	t.end += int64(len(content))
	if len(t.content) > 2*t.limit {
		newest := t.content[len(t.content)-t.limit:]

		// What is left begins with a line, so that it begins in no character or color's code.
		if _, lines, ok := bytes.Cut(newest, []byte("\n")); ok {
			newest = lines
		}
		t.content = bytes.Clone(newest)
	}

	return len(content), nil
}

// start returns how many bytes were written before the oldest it holds.
func (t *outputTail) start() int64 { return t.end - int64(len(t.content)) }
