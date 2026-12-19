package app

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"paradox-modding-tools/internal/files"
)

// MainWindowName is the name of the main window, which no other app window has.
const MainWindowName = "main"

// An AppWindowSize is how large an app window was left. The zero AppWindowSize is one never left.
type AppWindowSize struct {
	Width       int  `json:"width"`
	Height      int  `json:"height"`
	IsMaximized bool `json:"isMaximized"`
}

// OpenMainWindow opens the main window as it was left, and 1,400 by 900 the first time. Closing it
// keeps how it was left and ends PMT, with every other app window.
func OpenMainWindow(wailsApp *application.App, config *ConfigFile, title string) {
	kept := config.Config().MainWindow
	options := application.WebviewWindowOptions{
		Name: MainWindowName, Title: title, Width: cmp.Or(kept.Width, 1400), Height: cmp.Or(kept.Height, 900),
		Frameless: true, URL: "/",
	}
	if kept.IsMaximized {
		options.StartState = application.WindowStateMaximised
	}

	window := wailsApp.Window.NewWithOptions(options)
	window.RegisterHook(events.Common.WindowClosing, func(*application.WindowEvent) {
		// Wails closes every app window once PMT ends, this one again.
		if wailsApp.Context().Err() != nil {
			return
		}

		err := config.Edit("", func(config *Config) error {
			config.MainWindow.IsMaximized = window.IsMaximised()
			if !config.MainWindow.IsMaximized {
				config.MainWindow.Width, config.MainWindow.Height = window.Size()
			}

			return nil
		})
		if err != nil {
			wailsApp.Logger.Error("keep the main window's size", "error", err)
		}

		wailsApp.Quit()
	})
}

// An AppWindow is an app window that is open beside the main one.
type AppWindow struct {
	Name  string `json:"name"`
	Title string `json:"title"`

	// WindowType is the row of the frontend's table of app windows that it was opened as.
	WindowType string `json:"windowType"`

	// Page is the page it holds, by its route's name, and Address the address it opened on.
	Page    string `json:"page"`
	Address string `json:"address"`
}

// A ShownAddress is an address and the app window that is to show it, by its name.
type ShownAddress struct {
	AppWindow string `json:"appWindow"`
	Address   string `json:"address"`
}

// A workspaceLayout is the app windows a workspace has open, as its file keeps them.
type workspaceLayout struct {
	AppWindows []AppWindow `json:"appWindows"`
}

// OpenLayout closes the app windows that are open beside the main one, and opens those the
// workspace with an id had open when it was left. From then on each one opened or closed is kept
// for that workspace. With the id "" it only closes them, as where no workspace is open. A layout
// that cannot be read starts anew. It is an error where no workspace has the id, and where one of
// the app windows does not open.
func (s *Service) OpenLayout(workspaceID string) error {
	s.mu.Lock()
	open := s.appWindows
	s.appWindows, s.layoutPath = nil, ""
	s.layoutCount++
	s.mu.Unlock()

	for _, appWindow := range open {
		if window, ok := s.app.Window.GetByName(appWindow.Name); ok {
			window.Close()
		}
	}
	if workspaceID == "" {
		s.app.Event.Emit(EventAppWindowsChanged)

		return nil
	}

	if _, err := s.config.Config().LookupWorkspace(workspaceID); err != nil {
		return err
	}

	var kept workspaceLayout
	path := filepath.Join(s.folders.Config, "layouts", workspaceID+".json")
	content, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(content, &kept)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		s.app.Logger.Error("read the workspace's layout, which starts anew", "error", err)
		kept = workspaceLayout{}
	}

	s.mu.Lock()
	s.layoutPath = path
	s.mu.Unlock()

	var errs []error
	for _, appWindow := range kept.AppWindows {
		errs = append(errs, s.OpenAppWindow(appWindow))
	}

	return errors.Join(errs...)
}

// OpenAppWindow opens an app window, at 1,200 by 800 on its address, and sends
// EventAppWindowsChanged. It is an error where one of its name is open.
func (s *Service) OpenAppWindow(appWindow AppWindow) error {
	s.mu.Lock()
	isOpen := appWindow.Name == MainWindowName || slices.ContainsFunc(s.appWindows, func(other AppWindow) bool {
		return other.Name == appWindow.Name
	})
	if !isOpen {
		s.appWindows = append(s.appWindows, appWindow)
	}
	layoutCount := s.layoutCount
	s.mu.Unlock()

	if isOpen {
		return fmt.Errorf("an app window named %q is already open", appWindow.Name)
	}

	window := s.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name: appWindow.Name, Title: appWindow.Title, Width: 1200, Height: 800, Frameless: true,
		URL: "/#" + appWindow.Address,
	})
	window.RegisterHook(events.Common.WindowClosing, func(*application.WindowEvent) {
		// Wails closes every app window once PMT ends, and the layout keeps those.
		if s.app.Context().Err() != nil {
			return
		}

		// One that OpenLayout closed is of a layout before the open one, which may have an app
		// window of the same name.
		s.mu.Lock()
		isOfOpenLayout := s.layoutCount == layoutCount
		if isOfOpenLayout {
			s.appWindows = slices.DeleteFunc(s.appWindows, func(other AppWindow) bool { return other.Name == appWindow.Name })
		}
		s.mu.Unlock()

		if !isOfOpenLayout {
			return
		}
		if err := s.writeLayout(); err != nil {
			s.app.Logger.Error("keep the workspace's layout", "error", err)
		}
	})

	return s.writeLayout()
}

// ShowAppWindow brings an app window to the front. It is an error where none has the name.
func (s *Service) ShowAppWindow(name string) error {
	window, ok := s.app.Window.GetByName(name)
	if !ok {
		return fmt.Errorf("no app window named %q is open", name)
	}

	window.UnMinimise()
	window.Show().Focus()

	return nil
}

// CloseAppWindow closes an app window, and the main one ends PMT. It is an error where none has
// the name.
func (s *Service) CloseAppWindow(name string) error {
	window, ok := s.app.Window.GetByName(name)
	if !ok {
		return fmt.Errorf("no app window named %q is open", name)
	}

	window.Close()

	return nil
}

// ListAppWindows returns the app windows that are open beside the main one, in the order they
// were opened.
func (s *Service) ListAppWindows() []AppWindow {
	s.mu.Lock()
	defer s.mu.Unlock()

	return slices.Clone(s.appWindows)
}

// ShowAddress has the app window that holds a page show an address of it, and brings that one to
// the front: the page's own where it has one, and else the main window. That app window is told by
// EventAddressShown.
func (s *Service) ShowAddress(page, address string) error {
	name := MainWindowName

	s.mu.Lock()
	for _, appWindow := range s.appWindows {
		if appWindow.Page == page {
			name = appWindow.Name
		}
	}
	s.mu.Unlock()

	s.app.Event.Emit(EventAddressShown, ShownAddress{AppWindow: name, Address: address})

	return s.ShowAppWindow(name)
}

// ShowInFileManager shows a folder in the system's file manager, and a file as its folder with
// the file selected.
func (s *Service) ShowInFileManager(path string) error {
	return s.app.Env.OpenFileManager(path, files.IsFile(path))
}

// FindDialogFolder returns the nearest folder to a path that is on disk, for a system dialog to
// open in, and "" where there is none: Windows refuses to open one in a folder that is not there.
func (s *Service) FindDialogFolder(path string) string {
	folder, _ := files.FindNearestFolder(path)

	return folder
}

// writeLayout keeps the app windows that are open for the workspace whose layout is open, and
// sends EventAppWindowsChanged.
func (s *Service) writeLayout() error {
	s.mu.Lock()
	path, kept := s.layoutPath, workspaceLayout{AppWindows: slices.Clone(s.appWindows)}
	s.mu.Unlock()

	s.app.Event.Emit(EventAppWindowsChanged)
	if path == "" {
		return nil
	}

	content, err := json.MarshalIndent(kept, "", "  ")
	if err != nil {
		return err
	}

	return files.WriteContent(path, append(content, '\n'))
}
