// Package app is the service of PMT itself: its version and updates, its settings and log, its
// app windows, and PMT's folders and config.json, which every other service reads and writes
// through the one ConfigFile that main opens.
//
// The frontend reads the version, checks and applies updates, lists and installs releases, reads
// and writes settings, manages secondary app windows, checks whether the last run crashed or left
// config.json unreadable, opens folders in the file manager, and copies bug-report diagnostics.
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
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"paradox-modding-tools/internal/fetch"
	"paradox-modding-tools/internal/files"
)

// Service answers for PMT itself: releases, settings, diagnostics and app windows.
type Service struct {
	Config *ConfigFile
	Client *fetch.Client

	// Build is the app's release version, or DevBuild for a dev run.
	Build string

	// mainClosable lets the main window close without asking the frontend again.
	mainClosable atomic.Bool
	source       *releaseSource

	// updating serializes update checks and release installs.
	updating sync.Mutex
}

// EventConfigChanged is sent when config.json was updated. It carries the changed section name.
const EventConfigChanged = "app:config-changed"

// EventWindowClosing is sent when an app window waits for the frontend before closing.
const EventWindowClosing = "app:window-closing"

// EventWindowClosed is sent when a secondary app window has closed.
const EventWindowClosed = "app:window-closed"

// DevBuild is the version of a build run from source.
const DevBuild = "dev"

const mainWindow = "main"

func init() {
	application.RegisterEvent[string](EventConfigChanged)
	application.RegisterEvent[string](EventWindowClosing)
	application.RegisterEvent[string](EventWindowClosed)
}

// ServiceStartup starts the updater, empties the trash and writes the running mark.
func (s *Service) ServiceStartup(_ context.Context, _ application.ServiceOptions) error {
	if s.Client == nil && s.Config != nil {
		s.Client = fetch.New(filepath.Join(s.Config.Folders.Cache, "fetch"))
	}

	if err := s.startUpdater(); err != nil {
		return err
	}

	_ = os.RemoveAll(s.Config.Folders.Trash)

	// A mark still on disk means the previous run never shut down cleanly.
	mark := resolveMark(s.Config.Folders)
	_, err := os.Stat(mark)

	return os.WriteFile(mark, []byte(strconv.FormatBool(err == nil)), 0o644)
}

// ServiceShutdown removes the running mark so the next run knows this one closed cleanly.
func (s *Service) ServiceShutdown() error {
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

// OpenMainWindow opens the main app window as it was last left. Its close waits for the frontend's
// answer, then saves the window's size and quits the app.
//
//wails:ignore
func (s *Service) OpenMainWindow() {
	pmt := application.Get()
	lastWindow := s.Config.Config().Window
	startState := application.WindowStateNormal
	if lastWindow.Maximized {
		startState = application.WindowStateMaximised
	}

	appWindow := newAppWindow(application.WebviewWindowOptions{
		Name:       mainWindow,
		Title:      "Paradox Modding Tools",
		Width:      cmp.Or(lastWindow.Width, 1400),
		Height:     cmp.Or(lastWindow.Height, 900),
		StartState: startState,
		URL:        "/",
	})
	appWindow.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		if !s.mainClosable.Load() {
			event.Cancel()
			pmt.Event.Emit(EventWindowClosing, mainWindow)

			return
		}

		// Read before the close: a listener races Wails's own and reads 0x0.
		maximized, bounds := appWindow.IsMaximised(), appWindow.Bounds()
		_ = s.Config.Update("window", func(config *Config) error {
			config.Window.Maximized = maximized
			if !maximized {
				config.Window.Width, config.Window.Height = bounds.Width, bounds.Height
			}

			return nil
		})
	})
	appWindow.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) { pmt.Quit() })
}

// OpenWindow opens a secondary app window on a page of the app. Its first close sends
// EventWindowClosing so the frontend can answer; the next close, or five seconds, closes it.
func (s *Service) OpenWindow(name, url string) error {
	pmt := application.Get()
	if _, open := pmt.Window.Get(name); open {
		return fmt.Errorf("a window named %q is already open", name)
	}

	appWindow := newAppWindow(application.WebviewWindowOptions{
		Name: name, URL: url, Width: 1200, Height: 800,
	})

	var unhook func()
	unhook = appWindow.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		event.Cancel()
		unhook()
		pmt.Event.Emit(EventWindowClosing, name)
		time.AfterFunc(5*time.Second, appWindow.Close)
	})
	appWindow.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
		pmt.Event.Emit(EventWindowClosed, name)
	})

	return nil
}

// ShowWindow brings an app window to the front.
func (s *Service) ShowWindow(name string) error {
	appWindow, err := lookupAppWindow(name)
	if err != nil {
		return err
	}

	appWindow.Focus()

	return nil
}

// FocusCurrentWindow restores and focuses the active app window when a second instance starts.
//
//wails:ignore
func (s *Service) FocusCurrentWindow() {
	if appWindow := application.Get().Window.Current(); appWindow != nil {
		appWindow.Restore()
		appWindow.Focus()
	}
}

// FlashWindow flashes an app window's button in the taskbar.
func (s *Service) FlashWindow(name string) error {
	appWindow, err := lookupAppWindow(name)
	if err != nil {
		return err
	}

	appWindow.Flash(true)

	return nil
}

// CloseWindow closes an app window. Closing the main window quits the app at once.
func (s *Service) CloseWindow(name string) error {
	appWindow, err := lookupAppWindow(name)
	if err != nil {
		return err
	}

	if name == mainWindow {
		s.mainClosable.Store(true)
	}

	appWindow.Close()

	return nil
}

func resolveMark(folders Folders) string {
	return filepath.Join(folders.Log, "running")
}

func resolveLog(folders Folders) string {
	return filepath.Join(folders.Log, "pmt.log")
}

func newAppWindow(options application.WebviewWindowOptions) *application.WebviewWindow {
	options.Frameless = true

	return application.Get().Window.NewWithOptions(options)
}

func lookupAppWindow(name string) (application.Window, error) {
	appWindow, open := application.Get().Window.Get(name)
	if !open {
		return nil, fmt.Errorf("no window is named %q", name)
	}

	return appWindow, nil
}
