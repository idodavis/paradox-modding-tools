package program

import (
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

func TestListInstalledShells(t *testing.T) {
	t.Parallel()

	shells := ListInstalledShells()
	if len(shells) == 0 {
		t.Fatal("ListInstalledShells() returned none, and each system has one")
	}

	for _, installed := range shells {
		shell, err := StartShell(Program{Path: installed.Path, Args: installed.Args}, 80, 25)
		if err != nil {
			t.Errorf("StartShell(%s) returned an error: %v", installed.Name, err)

			continue
		}

		// It ends only if it runs and reads what is typed.
		if _, err := io.WriteString(shell, "exit\r"); err != nil {
			t.Errorf("Write to %s returned an error: %v", installed.Name, err)
		}
		shell.Wait()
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

	// The window comes once the program has ended.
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

	// The window draws nothing, so the program comes to a stand.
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

// readUntil reads a shell's output until it has shown a text.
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
