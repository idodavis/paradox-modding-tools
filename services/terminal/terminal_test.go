package terminal

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"paradox-modding-tools/internal/program"
)

func TestListInstalledShells(t *testing.T) {
	shells := (&Service{}).ListInstalledShells()
	if len(shells) == 0 {
		t.Fatal("ListInstalledShells() returned none, and each system has one")
	}
}

func TestPTYShell(t *testing.T) {
	shell := startTestShell(t, "copy")
	reader, _ := shell.newReaderAt(0)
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

func TestPTYShell_LastOutput(t *testing.T) {
	shell := startTestShell(t, "fail")
	shell.Wait()

	reader, _ := shell.newReaderAt(0)
	output, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("reading to the end returned an error: %v", err)
	}

	if want := "it went wrong"; !strings.Contains(string(output), want) {
		t.Errorf("the shell kept %q, want %q in it", output, want)
	}
}

func TestPTYShell_NoWindow(t *testing.T) {
	t.Parallel()

	shell := startTestShell(t, "flood")

	select {
	case <-shell.ended:
	case <-time.After(time.Minute):
		t.Error("a shell that no window shows stands still")
	}
}

func TestShellReader_Acknowledge(t *testing.T) {
	t.Parallel()

	shell := startTestShell(t, "flood")
	reader, _ := shell.newReaderAt(0)

	countOutput := func() int64 {
		shell.mu.Lock()
		defer shell.mu.Unlock()

		return shell.output.End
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

func TestShellReader_Close(t *testing.T) {
	t.Parallel()

	shell := startTestShell(t, "copy")
	reader, _ := shell.newReaderAt(0)

	ended := make(chan error)
	go func() {
		_, err := io.Copy(io.Discard, reader)
		ended <- err
	}()

	if err := reader.Close(); err != nil {
		t.Errorf("Close returned an error: %v", err)
	}

	if err := <-ended; err != nil {
		t.Errorf("reading from a closed shellReader returned an error: %v", err)
	}
}

func TestShellHelper(*testing.T) {
	act := os.Getenv("PMT_TEST_SHELL_ACT")
	if act == "" {
		return
	}

	switch act {
	case "copy":
		_, _ = io.Copy(os.Stdout, os.Stdin)

	case "fail":
		fmt.Print("half")
		fmt.Fprintln(os.Stderr, "it went wrong")
		os.Exit(3)

	case "flood":
		for number := range 100_000 {
			fmt.Println("line", number)
		}
	}

	os.Exit(0)
}

func startTestShell(t *testing.T, act string) *ptyShell {
	t.Helper()

	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("locating test executable: %v", err)
	}

	prog := program.Program{
		Path:      executable,
		Args:      []string{"-test.run=^TestShellHelper$"},
		Variables: []string{"PMT_TEST_SHELL_ACT=" + act},
	}
	shell, err := startShell(prog, 80, 25)
	if err != nil {
		t.Fatalf("starting a shell: %v", err)
	}

	t.Cleanup(func() {
		shell.Close()
		shell.Wait()
	})

	return shell
}

func readUntil(t *testing.T, reader *shellReader, text string) {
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
