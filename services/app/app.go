// Package app is the service of PMT itself: its version and updates, its settings and log, its
// app windows and their layout, and PMT's folders and config.json, which every other service reads
// and writes through the one ConfigFile that main opens.
//
// The frontend reads the version, checks and applies updates, lists and installs releases, reads
// and writes settings, opens, shows and closes app windows, checks whether the last run crashed or
// left config.json unreadable, opens folders in the file manager, and copies bug-report
// diagnostics.
//
// A setting has one value for the app, and a workspace may have its own, which stands over it.
// [Service.WriteSetting] and [Service.ResetSettings] take the workspace, or "" for the app.
//
// [Service.OpenLayout] opens what a workspace had open when it was left. Each app window changes
// its own tabs and hands them in with [Service.SetLayoutPart], and [Service.Layout] says what every
// app window has open, which [EventLayoutChanged] makes stale. What one app window asks of another
// goes by [Service.AskWindow].
//
// [Service.ListJobs] lists the long work of every service, which [EventJobsChanged] makes stale.
// [Service.DismissJob] drops a job that failed.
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

// EventFilesDropped is sent when files from outside PMT were dropped on an app window. It carries
// the [FileDrop] to every app window, and its sender is the name of the one they were dropped on.
const EventFilesDropped = "app:files-dropped"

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
	application.RegisterEvent[FileDrop](EventFilesDropped)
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

// ListSettings returns every setting, in the order Settings shows them.
func (s *Service) ListSettings() []Setting {
	return settings
}

// ReadSettings returns every setting's value in a workspace by key: its own, else the app's, else
// the default. No workspace is "", which gives the app's values.
func (s *Service) ReadSettings(workspaceID string) map[string]string {
	config := s.Config.Config()
	values := make(map[string]string, len(settings))
	for _, setting := range settings {
		values[setting.Key] = config.readSetting(workspaceID, setting)
	}

	return values
}

// WriteSetting sets a setting for one workspace alone, or for the app where workspaceID is "".
func (s *Service) WriteSetting(workspaceID, key, value string) error {
	setting, ok := findSetting(key)
	if !ok {
		return fmt.Errorf("there is no setting %q", key)
	}

	if workspaceID != "" && setting.AppOnly {
		return fmt.Errorf("%s cannot be set for one workspace", setting.Label)
	}

	return s.changeSettings(workspaceID, func(values map[string]string) {
		if workspaceID == "" && value == setting.Default {
			delete(values, key)

			return
		}

		values[key] = value
	})
}

// ResetSettings takes back what was set for one workspace alone, or for the app where workspaceID
// is "".
func (s *Service) ResetSettings(workspaceID string, keys []string) error {
	return s.changeSettings(workspaceID, func(values map[string]string) {
		for _, key := range keys {
			delete(values, key)
		}
	})
}

func (s *Service) changeSettings(workspaceID string, change func(values map[string]string)) error {
	return s.Config.Update("settings", func(config *Config) error {
		values := &config.Settings
		if workspaceID != "" {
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

		change(*values)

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

// ShowDataFolder opens the folder of config.json, the layouts and the patch history.
func (s *Service) ShowDataFolder() error {
	return s.ShowFolder(s.Config.Folders.App)
}

// ShowLogFolder opens the folder of pmt.log and the caches, with the log selected.
func (s *Service) ShowLogFolder() error {
	return s.ShowFolder(resolveLog(s.Config.Folders))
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
