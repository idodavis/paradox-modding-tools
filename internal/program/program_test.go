package program

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestFind(t *testing.T) {
	home, onPath := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PATH", onPath)

	homeFolder := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(homeFolder, 0o755); err != nil {
		t.Fatalf("make the folder at home: %v", err)
	}
	for _, path := range []string{
		filepath.Join(homeFolder, toFileName("claude")), filepath.Join(homeFolder, toFileName("codex")),
		filepath.Join(onPath, toFileName("codex")), filepath.Join(onPath, "npm.cmd"),
	} {
		if err := os.WriteFile(path, nil, 0o755); err != nil {
			t.Fatalf("write the program %s: %v", path, err)
		}
	}

	tests := []struct {
		name   string
		want   string
		wantOK bool
	}{
		{name: "codex", want: filepath.Join(onPath, toFileName("codex")), wantOK: true},
		{name: "claude", want: filepath.Join(homeFolder, toFileName("claude")), wantOK: true},
		{name: "npm"},
	}

	for _, test := range tests {
		got, ok := Find(test.name, []string{"missing", ".local/bin"})
		if got != test.want || ok != test.wantOK {
			t.Errorf("Find(%q) = %q, %t, want %q, %t", test.name, got, ok, test.want, test.wantOK)
		}
	}
}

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

func TestListInstalledShells(t *testing.T) {
	shells := ListInstalledShells()
	if len(shells) == 0 {
		t.Fatal("ListInstalledShells() returned none, and each system has one")
	}
}

func TestShell(t *testing.T) {
	shell := startTestShell(t, "copy")
	reader := shell.NewReader()
	if _, err := io.WriteString(shell, "größe\r"); err != nil {
		t.Fatalf("Write returned an error: %v", err)
	}
	readUntil(t, reader, "größe")

	if err := shell.Resize(100, 30); err != nil {
		t.Errorf("Resize(100, 30) returned an error: %v", err)
	}

	shell.Close()
	shell.Wait()
	if _, err := io.ReadAll(reader); err != nil {
		t.Errorf("reading to the end returned an error: %v", err)
	}
	if err := shell.Resize(90, 20); err != nil {
		t.Errorf("Resize of a closed shell returned an error: %v", err)
	}
	if _, err := io.WriteString(shell, "late\r"); err == nil {
		t.Error("Write to a closed shell returned no error")
	}
}

func TestShell_LastOutput(t *testing.T) {
	shell := startTestShell(t, "fail")
	shell.Wait()

	output, err := io.ReadAll(shell.NewReader())
	if err != nil {
		t.Fatalf("reading to the end returned an error: %v", err)
	}
	if want := "it went wrong"; !strings.Contains(string(output), want) {
		t.Errorf("the shell kept %q, want %q in it", output, want)
	}
}

func TestShell_NoWindow(t *testing.T) {
	t.Parallel()

	shell := startTestShell(t, "flood")

	select {
	case <-shell.ended:
	case <-time.After(time.Minute):
		t.Error("a shell that no window shows stands still")
	}
}

func TestReader_Acknowledge(t *testing.T) {
	t.Parallel()

	shell := startTestShell(t, "flood")
	reader := shell.NewReader()

	countOutput := func() int64 {
		shell.mu.Lock()
		defer shell.mu.Unlock()

		return shell.output.end
	}
	for deadline := time.Now().Add(20 * time.Second); countOutput() <= 512<<10 && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}

	before := countOutput()
	time.Sleep(200 * time.Millisecond)
	if after := countOutput(); after != before || after > 1<<20 {
		t.Errorf("a shell whose window draws nothing wrote %d bytes and then %d, want it to wait", before, after)
	}

	chunk := make([]byte, 64<<10)
	for {
		count, err := reader.Read(chunk)
		if errors.Is(err, io.EOF) {
			break
		}

		reader.Acknowledge(count)
	}
	shell.Wait()
}

func TestReader_Close(t *testing.T) {
	t.Parallel()

	shell := startTestShell(t, "copy")
	reader := shell.NewReader()

	ended := make(chan error)
	go func() {
		_, err := io.Copy(io.Discard, reader)
		ended <- err
	}()

	if err := reader.Close(); err != nil {
		t.Errorf("Close returned an error: %v", err)
	}
	if err := <-ended; err != nil {
		t.Errorf("reading from a closed Reader returned an error: %v", err)
	}
}

func TestProgramForTests(*testing.T) {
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
		time.Sleep(time.Second)
	case "child":
		connection, err := net.Dial("tcp", address)
		if err != nil {
			os.Exit(1)
		}

		_, _ = connection.Read(make([]byte, 1))
	case "flood":
		for number := range 100_000 {
			fmt.Println("line", number)
		}
	}

	os.Exit(0)
}

func makeTestProgram(act string, address ...string) Program {
	executable, err := os.Executable()
	if err != nil {
		panic(err)
	}

	variables := []string{"PMT_TEST_ACT=" + act, "PMT_TEST_ADDRESS=" + strings.Join(address, "")}

	return Program{Path: executable, Args: []string{"-test.run=^TestProgramForTests$"}, Variables: variables}
}

func runChild(address string) {
	program := makeTestProgram("child", address)
	program.IsDetached = true
	_, _ = Run(context.Background(), program)
}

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

func hasEnded(connection net.Conn) bool {
	_ = connection.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	_, err := connection.Read(make([]byte, 1))

	return err != nil && !errors.Is(err, os.ErrDeadlineExceeded)
}

func startTestShell(t *testing.T, act string) *Shell {
	t.Helper()

	shell, err := StartShell(makeTestProgram(act), 80, 25)
	if err != nil {
		t.Fatalf("starting a shell: %v", err)
	}
	t.Cleanup(func() {
		shell.Close()
		shell.Wait()
	})

	return shell
}

func readUntil(t *testing.T, reader *Reader, text string) {
	t.Helper()

	var output strings.Builder
	chunk := make([]byte, 4<<10)
	for !strings.Contains(output.String(), text) {
		count, err := reader.Read(chunk)
		if err != nil {
			t.Fatalf("reading until %q: %v, after %q", text, err, output.String())
		}

		output.Write(chunk[:count])
		reader.Acknowledge(count)
	}
}
