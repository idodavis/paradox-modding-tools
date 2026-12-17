package program

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRun(t *testing.T) {
	program := makeTestProgram("copy")
	program.Input = []byte("one\ntwo\n")

	output, err := Run(t.Context(), program)
	if err != nil {
		t.Fatalf("Run(copy) returned an error: %v", err)
	}
	if got, want := string(output), "one\ntwo\n"; got != want {
		t.Errorf("Run(copy) = %q, want %q", got, want)
	}
}

func TestRun_Lines(t *testing.T) {
	var lines, errorLines []string
	program := makeTestProgram("lines")
	program.OnOutput = func(line []byte) { lines = append(lines, string(line)) }
	program.OnError = func(line []byte) { errorLines = append(errorLines, string(line)) }

	output, err := Run(t.Context(), program)
	if err != nil {
		t.Fatalf("Run(lines) returned an error: %v", err)
	}
	if len(output) > 0 {
		t.Errorf("Run(lines) = %q, want nothing beside OnOutput", output)
	}
	if want := []string{"one", "two", "unfinished"}; !slices.Equal(lines, want) {
		t.Errorf("Run(lines) gave OnOutput %q, want %q", lines, want)
	}
	if want := []string{"a warning"}; !slices.Equal(errorLines, want) {
		t.Errorf("Run(lines) gave OnError %q, want %q", errorLines, want)
	}
}

func TestRun_Failure(t *testing.T) {
	output, err := Run(t.Context(), makeTestProgram("fail"))

	exitErr, ok := errors.AsType[*ExitError](err)
	if !ok {
		t.Fatalf("Run(fail) returned the error %v, want an ExitError", err)
	}
	if want := (ExitError{Path: exitErr.Path, ExitCode: 3, Text: "it went wrong"}); *exitErr != want {
		t.Errorf("Run(fail) returned the error %+v, want %+v", *exitErr, want)
	}
	if got, want := string(output), "half"; got != want {
		t.Errorf("Run(fail) = %q, want %q", got, want)
	}
}

func TestRun_MissingProgram(t *testing.T) {
	if _, err := Run(t.Context(), Program{Path: "pmt-no-such-program"}); err == nil {
		t.Error("Run of a missing program returned no error")
	}
}

func TestRun_AlreadyStopped(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := Run(ctx, makeTestProgram("copy")); !errors.Is(err, ErrStopped) {
		t.Errorf("Run with a ctx that is done returned the error %v, want ErrStopped", err)
	}
}

func TestRun_LeftRunning(t *testing.T) {
	t.Parallel()

	listener := listenToChild(t)
	if _, err := Run(t.Context(), makeTestProgram("leave", listener.Addr().String())); err != nil {
		t.Fatalf("Run(leave) returned an error: %v", err)
	}

	child := acceptChild(t, listener)
	if hasEnded(child) {
		t.Error("the program that Run's left running has ended, want it running")
	}
	if _, err := child.Write([]byte("end")); err != nil {
		t.Errorf("ending the child: %v", err)
	}
}

func TestProcess(t *testing.T) {
	lines := make(chan string, 1)
	program := makeTestProgram("copy")
	program.OnOutput = func(line []byte) { lines <- string(line) }

	process, err := Start(t.Context(), program)
	if err != nil {
		t.Fatalf("Start(copy) returned an error: %v", err)
	}

	for _, want := range []string{"first", "second"} {
		if _, err := io.WriteString(process, want+"\n"); err != nil {
			t.Fatalf("Write(%q) returned an error: %v", want, err)
		}
		if got := <-lines; got != want {
			t.Errorf("the program wrote %q, want %q", got, want)
		}
	}

	process.Stop()
	if err := process.Wait(); !errors.Is(err, ErrStopped) {
		t.Errorf("Wait after Stop returned the error %v, want ErrStopped", err)
	}
	if _, err := io.WriteString(process, "late\n"); err == nil {
		t.Error("Write to a program that has ended returned no error")
	}
}

func TestProcess_StopWhileWriting(t *testing.T) {
	t.Parallel()

	process, err := Start(t.Context(), makeTestProgram("hang"))
	if err != nil {
		t.Fatalf("Start(hang) returned an error: %v", err)
	}

	wrote := make(chan error)
	go func() {
		_, err := process.Write(make([]byte, 8<<20))
		wrote <- err
	}()

	process.Stop()
	if err := <-wrote; err == nil {
		t.Error("Write to a program that reads nothing returned no error once it was stopped")
	}
}

func TestProcess_StopChild(t *testing.T) {
	t.Parallel()

	listener := listenToChild(t)
	process, err := Start(t.Context(), makeTestProgram("parent", listener.Addr().String()))
	if err != nil {
		t.Fatalf("Start(parent) returned an error: %v", err)
	}

	child := acceptChild(t, listener)
	process.Stop()
	if !hasEnded(child) {
		t.Error("the program that the stopped one started runs on")
	}
}

func TestOutputTail(t *testing.T) {
	tail := outputTail{limit: 8}
	for _, text := range []string{"first\n", "second\n", "third\n"} {
		if _, err := io.WriteString(&tail, text); err != nil {
			t.Fatalf("Write(%q) returned an error: %v", text, err)
		}
	}

	if got, want := string(tail.content), "third\n"; got != want {
		t.Errorf("the tail holds %q, want %q", got, want)
	}
	if got, want := tail.start(), int64(len("first\nsecond\n")); got != want {
		t.Errorf("start() = %d, want %d", got, want)
	}
}

func TestProgramForTests(*testing.T) {
	// This is the program the other tests start, and does nothing in a run of the tests.
	act, address := os.Getenv("PMT_TEST_ACT"), os.Getenv("PMT_TEST_ADDRESS")
	if act == "" {
		return
	}

	switch act {
	case "copy":
		_, _ = io.Copy(os.Stdout, os.Stdin)
	case "lines":
		fmt.Print("one\r\n\ntwo\nunfinished")
		fmt.Fprintln(os.Stderr, "a warning")
	case "fail":
		fmt.Print("half")
		fmt.Fprintln(os.Stderr, "it went wrong")
		os.Exit(3)
	case "hang":
		time.Sleep(time.Minute)
	case "parent":
		runChild(address)
	case "leave":
		go runChild(address)
		time.Sleep(time.Second) // until it runs
	case "child":
		connection, err := net.Dial("tcp", address)
		if err != nil {
			os.Exit(1)
		}

		// The test sees the connection end with this program, or ends it by writing.
		_, _ = connection.Read(make([]byte, 1))
	case "flood":
		for number := range 100_000 {
			fmt.Println("line", number)
		}
	}

	os.Exit(0)
}

// makeTestProgram returns the test's own program, which does one act of TestProgramForTests.
func makeTestProgram(act string, address ...string) Program {
	executable, err := os.Executable()
	if err != nil {
		panic(err)
	}

	variables := []string{"PMT_TEST_ACT=" + act, "PMT_TEST_ADDRESS=" + strings.Join(address, "")}

	return Program{Path: executable, Args: []string{"-test.run=^TestProgramForTests$"}, Variables: variables}
}

// runChild runs a program in the group of this one, as a program that knows nothing of PMT does.
func runChild(address string) {
	program := makeTestProgram("child", address)
	program.IsDetached = true
	_, _ = Run(context.Background(), program)
}

// listenToChild returns what a program connects to that the one under test has started.
func listenToChild(t *testing.T) net.Listener {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listening to the child: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	return listener
}

func acceptChild(t *testing.T, listener net.Listener) net.Conn {
	t.Helper()

	connection, err := listener.Accept()
	if err != nil {
		t.Fatalf("hearing from the child: %v", err)
	}
	t.Cleanup(func() { _ = connection.Close() })

	return connection
}

// hasEnded reports whether the program at the other end of a connection ends within half a second.
func hasEnded(connection net.Conn) bool {
	_ = connection.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	_, err := connection.Read(make([]byte, 1))

	return err != nil && !errors.Is(err, os.ErrDeadlineExceeded)
}
