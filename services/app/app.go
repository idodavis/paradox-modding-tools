// Package app is the service of PMT itself: its version and updates, its settings and log, its
// app windows and their layout, and PMT's folders and config.json, which every other service reads
// and writes through the one ConfigFile that main opens.
//
// The frontend reads the version, checks and applies updates, lists and installs releases, reads
// and writes settings, opens, shows and closes app windows, checks whether the last run crashed or
// left config.json unreadable, opens folders in the file manager, and copies bug-report
// diagnostics.
//
// [Service.OpenLayout] opens what a workspace had open when it was left. Each app window changes
// its own tabs and hands them in with [Service.SetLayoutPart], and [Service.Layout] says what every
// app window has open, which [EventLayoutChanged] makes stale. What one app window asks of another
// goes by [Service.AskWindow].
//
// [Service.ListJobs] lists the long work of every service, which [EventJobsChanged] makes stale.
//
// [Service.ApplyUpdate] and [Service.InstallRelease] only download a release. The frontend asks
// about unsaved text before [Service.RestartToInstall].
//
// The service opens no workspace and reads no game. Errors from writing or clearing the running
// mark on startup or shutdown are returned to Wails or treated as a clean shutdown when missing.
package app

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"paradox-modding-tools/internal/fetch"
	"paradox-modding-tools/internal/files"
)

// Service answers for PMT itself: releases, settings, diagnostics and app windows.
type Service struct {
	Config *ConfigFile
	Client *fetch.Client
	Jobs   *Jobs

	// Build is the app's release version, or DevBuild for a dev run.
	Build string

	source *releaseSource

	// updating serializes update checks and release installs.
	updating sync.Mutex

	// downloaded is the version that a restart installs, or "". It is guarded by updating.
	downloaded string

	// opening serializes what opens app windows.
	opening sync.Mutex

	mu      sync.Mutex
	layout  Layout                       // guarded by mu, with no AppWindows
	windows []*application.WebviewWindow // guarded by mu, in the order they opened
}

// EventConfigChanged is sent when config.json was updated. It carries the changed section name.
const EventConfigChanged = "app:config-changed"

// EventWindowClosing is sent when an app window waits for the frontend before closing.
const EventWindowClosing = "app:window-closing"

// EventWindowAsked is sent when one app window asks something of another. It carries the
// [WindowRequest] to every app window, and those it is not for leave it.
const EventWindowAsked = "app:window-asked"

// EventLayoutChanged is sent when an app window opened or closed, or the tabs of one changed. It
// carries no data.
const EventLayoutChanged = "app:layout-changed"

// EventJobsChanged is sent when a job started, came further, failed or ended, at most ten times a
// second. It carries no data.
const EventJobsChanged = "app:jobs-changed"

// DevBuild is the version of a build run from source.
const DevBuild = "dev"

func init() {
	application.RegisterEvent[string](EventConfigChanged)
	application.RegisterEvent[string](EventWindowClosing)
	application.RegisterEvent[WindowRequest](EventWindowAsked)
	application.RegisterEvent[application.Void](EventLayoutChanged)
	application.RegisterEvent[application.Void](EventJobsChanged)
}

// ServiceStartup opens the main app window, starts the updater, empties the trash and writes the
// running mark.
func (s *Service) ServiceStartup(_ context.Context, _ application.ServiceOptions) error {
	if err := s.startUpdater(); err != nil {
		return err
	}

	s.layout = s.readLayout("")
	s.openMainWindow()
	_ = os.RemoveAll(s.Config.Folders.Trash)

	// A mark still on disk means the previous run never shut down cleanly.
	mark := resolveMark(s.Config.Folders)
	_, err := os.Stat(mark)

	return os.WriteFile(mark, []byte(strconv.FormatBool(err == nil)), 0o644)
}

// ServiceShutdown keeps the places of the open app windows, and removes the running mark so the
// next run knows this one closed cleanly.
func (s *Service) ServiceShutdown() error {
	s.mu.Lock()
	windows := slices.Clone(s.windows)
	s.mu.Unlock()

	for _, window := range windows {
		s.keepPlace(window)
	}

	return os.Remove(resolveMark(s.Config.Folders))
}

// OpenConfig finds PMT's folders and loads config.json.
func OpenConfig() (*ConfigFile, error) {
	folders, err := ResolveFolders()
	if err != nil {
		return nil, err
	}

	return openConfig(folders), nil
}

// OpenLog opens pmt.log and returns the logger the services write through. A log over 4 MB starts
// over.
func OpenLog(config *ConfigFile, version string) (*slog.Logger, error) {
	path := resolveLog(config.Folders)
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if stat, err := os.Stat(path); err == nil && stat.Size() > 4<<20 {
		flags |= os.O_TRUNC
	}

	file, err := os.OpenFile(path, flags, 0o644)
	if err != nil {
		return nil, err
	}

	logger := slog.New(slog.NewTextHandler(file, nil))
	logger.Info("started", "version", version)

	return logger, nil
}

// Version returns the running release of PMT, or DevBuild.
func (s *Service) Version() string {
	return s.Build
}

// ListSettings returns the catalog of settings.
func (s *Service) ListSettings() []Setting {
	return Catalog
}

// ReadSettings returns every setting's value by key, falling back to the catalog's default.
func (s *Service) ReadSettings(workspaceID string) map[string]string {
	config := s.Config.Config()
	values := make(map[string]string, len(Catalog))
	for _, setting := range Catalog {
		values[setting.Key] = config.readSetting(workspaceID, setting)
	}

	return values
}

// WriteSetting sets one setting, in the workspace's record when kept per workspace.
func (s *Service) WriteSetting(workspaceID, key, value string) error {
	row := slices.IndexFunc(Catalog, func(setting Setting) bool { return setting.Key == key })
	if row < 0 {
		return fmt.Errorf("the catalog has no setting %q", key)
	}

	setting := Catalog[row]

	return s.Config.Update("settings", func(config *Config) error {
		values := &config.Settings
		if setting.Workspace {
			position := slices.IndexFunc(config.Workspaces, func(record Workspace) bool {
				return record.ID == workspaceID
			})
			if position < 0 {
				return fmt.Errorf("the workspace %s is not recorded", workspaceID)
			}

			values = &config.Workspaces[position].Settings
		}

		if *values == nil {
			*values = map[string]string{}
		}

		(*values)[key] = value

		return nil
	})
}

// CrashedLastRun reports whether the last run ended without a clean shutdown. A dev build always
// reports false.
func (s *Service) CrashedLastRun() bool {
	if s.Build == DevBuild {
		return false
	}

	mark, err := os.ReadFile(resolveMark(s.Config.Folders))
	if err != nil {
		return false
	}

	crashed, _ := strconv.ParseBool(string(mark))

	return crashed
}

// ConfigError returns why config.json could not be read, or "" if it could.
func (s *Service) ConfigError() string {
	if s.Config.readError == nil {
		return ""
	}

	return s.Config.readError.Error()
}

// BuildDiagnostics returns what a bug report needs: the version, the system, the installs and the
// end of the log.
func (s *Service) BuildDiagnostics() string {
	var report strings.Builder
	env := application.Get().Env.Info()
	system := env.OS + "/" + env.Arch
	if env.OSInfo != nil {
		// Windows 11 still names itself Windows 10 in the registry.
		brand := cmp.Or(env.OSInfo.Branding, env.OSInfo.Name)
		system = fmt.Sprintf("%s %s, %s", brand, env.OSInfo.Version, system)
	}

	if webview, ok := env.PlatformInfo["WebView2"]; ok {
		system += fmt.Sprintf(", WebView2 %v", webview)
	}

	fmt.Fprintf(&report, "Paradox Modding Tools %s\nSystem: %s\n", s.Build, system)
	for _, install := range s.Config.Config().Installs {
		fmt.Fprintf(&report, "Install: %s, version %s\n", install.Game, install.Version)
	}

	text, _ := os.ReadFile(resolveLog(s.Config.Folders))
	lines := strings.Split(strings.TrimRight(string(text), "\n"), "\n")
	tail := lines[max(0, len(lines)-200):]
	fmt.Fprintf(&report, "\npmt.log, its last 200 lines:\n%s\n", strings.Join(tail, "\n"))

	return report.String()
}

// ShowFolder opens a folder in the file manager, or a file's folder with the file selected.
func (s *Service) ShowFolder(path string) error {
	stat, err := os.Stat(path)
	if err != nil {
		return err
	}

	return application.Get().Env.OpenFileManager(path, !stat.IsDir())
}

// FindDialogFolder returns the folder that a system dialog opens in to replace a path, or "" to
// leave it to the system.
func (s *Service) FindDialogFolder(path string) string {
	return files.FindNearestFolder(path)
}

func resolveMark(folders Folders) string {
	return filepath.Join(folders.Log, "running")
}

func resolveLog(folders Folders) string {
	return filepath.Join(folders.Log, "pmt.log")
}
