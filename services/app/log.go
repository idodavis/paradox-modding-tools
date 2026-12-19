package app

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"paradox-modding-tools/internal/files"
)

// The files of a run, in PMT's config folder: its log, and the mark that it has not ended.
const (
	logName         = "pmt.log"
	runningMarkName = "running"
)

// OpenLog returns a logger that adds to pmt.log in PMT's config folder, which it makes, and the
// log's file for the caller to close. The log starts over once it is over 4 MB.
func OpenLog(folder string) (*slog.Logger, io.Closer, error) {
	const maxSize = 4 << 20

	if err := os.MkdirAll(folder, 0o755); err != nil {
		return nil, nil, err
	}

	path := filepath.Join(folder, logName)
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if stat, err := os.Stat(path); err == nil && stat.Size() > maxSize {
		flags = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	}

	file, err := os.OpenFile(path, flags, 0o644)
	if err != nil {
		return nil, nil, err
	}

	return slog.New(slog.NewTextHandler(file, nil)), file, nil
}

// A BugReport is what a bug report needs: PMT's version, the system, each install's game and
// version, and the end of PMT's log.
type BugReport struct {
	// Text is all of it, for the user to copy.
	Text string `json:"text"`

	// Address opens a new issue of PMT's tracker with the text filled in, and of the log as much
	// of its end as an address holds.
	Address string `json:"address"`
}

// WriteLog writes an error of the frontend to PMT's log.
func (s *Service) WriteLog(text string) { s.app.Logger.Error("the frontend", "error", text) }

// HasCrashed reports whether the run before this one never closed. A dev build, which is stopped
// each time it is built again, reports none.
func (s *Service) HasCrashed() bool { return s.hasCrashed }

// DescribeBugReport returns what a bug report needs, as it is now.
func (s *Service) DescribeBugReport() BugReport {
	const (
		lineCount = 200

		// A longer address is one that a browser or GitHub may refuse, and escaping can make a
		// byte three.
		maxAddressLogSize = 2000
	)

	environment := s.app.Env.Info()
	system := environment.OS + "/" + environment.Arch
	if environment.OSInfo != nil {
		// Windows 11 still names itself Windows 10 in the registry, and says 11 in its branding.
		name := cmp.Or(environment.OSInfo.Branding, environment.OSInfo.Name)
		system = fmt.Sprintf("%s %s, %s", name, environment.OSInfo.Version, system)
	}
	if webView, ok := environment.PlatformInfo["WebView2"]; ok {
		system += fmt.Sprintf(", WebView2 %v", webView)
	}

	facts := []string{"Paradox Modding Tools " + s.version, "System: " + system}
	for _, kept := range s.config.Config().Installs {
		facts = append(facts, fmt.Sprintf("Install: %s, version %s", kept.Game, kept.Version))
	}
	facts = append(facts, "", "The end of pmt.log:")

	// A log that cannot be read leaves the report its facts.
	content, _ := os.ReadFile(filepath.Join(s.folders.Config, logName))
	lines := strings.Split(strings.TrimRight(string(content), "\n"), "\n")
	lines = lines[max(0, len(lines)-lineCount):]

	first, size := len(lines), 0
	for first > 0 && size+len(lines[first-1]) < maxAddressLogSize {
		first--
		size += len(lines[first]) + 1
	}

	describe := func(lines []string) string { return strings.Join(slices.Concat(facts, lines), "\n") + "\n" }

	return BugReport{
		Text:    describe(lines),
		Address: "https://github.com/" + repository + "/issues/new?body=" + url.QueryEscape(describe(lines[first:])),
	}
}

// setRunningMark writes the mark of a run, and reports whether the run before left its own behind.
func (s *Service) setRunningMark() bool {
	path := filepath.Join(s.folders.Config, runningMarkName)
	_, err := os.Stat(path)
	hadMark := err == nil

	if err := files.WriteContent(path, nil); err != nil {
		s.app.Logger.Error("write the mark of a run", "error", err)
	}
	s.app.Logger.Info("PMT started", "version", s.version)

	return hadMark && s.version != DevVersion
}

func (s *Service) removeRunningMark() error {
	err := os.Remove(filepath.Join(s.folders.Config, runningMarkName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	return err
}
