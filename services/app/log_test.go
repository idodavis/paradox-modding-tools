package app

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenLog(t *testing.T) {
	tests := []struct {
		name string
		size int

		// wantKept is how many bytes of the log stand before the new line.
		wantKept int
	}{
		{name: "added_to", size: 10, wantKept: 10},
		{name: "started_over", size: 4<<20 + 1, wantKept: 0},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			folder := filepath.Join(t.TempDir(), "pmt")
			if err := os.MkdirAll(folder, 0o755); err != nil {
				t.Fatalf("make the folder: %v", err)
			}
			path := filepath.Join(folder, logName)
			if err := os.WriteFile(path, []byte(strings.Repeat("a", test.size)), 0o644); err != nil {
				t.Fatalf("write the log: %v", err)
			}

			logger, file, err := OpenLog(folder)
			if err != nil {
				t.Fatalf("OpenLog() returned an error: %v", err)
			}
			logger.Info("started")
			if err := file.Close(); err != nil {
				t.Fatalf("close the log: %v", err)
			}

			content, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read the log: %v", err)
			}
			// A line begins with its time, which differs by run.
			kept, line, _ := strings.Cut(string(content), "time=")
			_, line, _ = strings.Cut(line, " ")
			if len(kept) != test.wantKept || line != "level=INFO msg=started\n" {
				t.Errorf("after OpenLog() of a log of %d bytes and one line, %d bytes stand before the line %q, want %d before %q",
					test.size, len(kept), line, test.wantKept, "level=INFO msg=started\n")
			}
		})
	}
}

func TestService_HasCrashed(t *testing.T) {
	tests := []struct {
		version string
		hadMark bool
		want    bool
	}{
		{version: "1.0.0", hadMark: true, want: true},
		{version: "1.0.0", hadMark: false, want: false},
		{version: DevVersion, hadMark: true, want: false},
	}

	for _, test := range tests {
		service := makeService(t, "{}")
		service.version = test.version
		if test.hadMark {
			if err := os.WriteFile(filepath.Join(service.folders.Config, runningMarkName), nil, 0o644); err != nil {
				t.Fatalf("write the mark of a run: %v", err)
			}
		}

		service.hasCrashed = service.setRunningMark()
		if got := service.HasCrashed(); got != test.want {
			t.Errorf("HasCrashed() of version %q, with a mark left = %t, is %t, want %t", test.version, test.hadMark, got, test.want)
		}
	}
}

func TestService_DescribeBugReport(t *testing.T) {
	service := makeService(t, `{"installs":[{"id":"a","game":"ck3","version":"1.18.0"}]}`)

	var written strings.Builder
	for number := range 300 {
		fmt.Fprintf(&written, "line %03d %s\n", number+1, strings.Repeat("=", 40))
	}
	if err := os.WriteFile(filepath.Join(service.folders.Config, logName), []byte(written.String()), 0o644); err != nil {
		t.Fatalf("write the log: %v", err)
	}

	got := service.DescribeBugReport()

	// The line of the system differs by computer, so what follows it is compared.
	lines := strings.Split(written.String(), "\n")
	want := "Install: ck3, version 1.18.0\n\nThe end of pmt.log:\n" + strings.Join(lines[100:], "\n")
	_, system, _ := strings.Cut(got.Text, "\nSystem: ")
	if _, text, _ := strings.Cut(system, "\n"); !strings.HasPrefix(got.Text, "Paradox Modding Tools dev\n") ||
		text != want {
		t.Errorf("DescribeBugReport().Text = %q, want it to end %q", got.Text, want)
	}

	address, err := url.Parse(got.Address)
	if err != nil {
		t.Fatalf("DescribeBugReport().Address = %q, which is no address: %v", got.Address, err)
	}
	body := address.Query().Get("body")
	want = "Install: ck3, version 1.18.0\n\nThe end of pmt.log:\n" + strings.Join(lines[260:], "\n")
	_, system, _ = strings.Cut(body, "\nSystem: ")
	if _, text, _ := strings.Cut(system, "\n"); text != want {
		t.Errorf("DescribeBugReport().Address fills in %q, want it to end %q", body, want)
	}
}
