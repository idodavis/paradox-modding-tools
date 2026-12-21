package app

import (
	"cmp"
	"fmt"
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

	// EditorGroups are its editor groups, as rows of columns, and ActiveGroup the id of the one
	// the user works in. A page other than Code has none.
	EditorGroups [][]EditorGroup `json:"editorGroups"`
	ActiveGroup  int             `json:"activeGroup"`
}

// A ShownAddress is an address and the app window that is to show it, by its name.
type ShownAddress struct {
	AppWindow string `json:"appWindow"`
	Address   string `json:"address"`
}

// OpenAppWindow opens an app window, at 1,200 by 800 on its address, with the tabs given in its
// first editor group, and sends EventAppWindowsChanged. It is an error where one of its name is
// open.
func (s *Service) OpenAppWindow(appWindow AppWindow, tabs []Tab) error {
	if len(tabs) > 0 {
		editorGroup, _ := findTargetGroup(&appWindow, 0) // the active one is always found or made
		editorGroup.Tabs = append(editorGroup.Tabs, tabs...)
		trimEditorGroups(&appWindow)
	}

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

		s.app.Event.Emit(EventAppWindowsChanged)
		if err := s.writeLayout(); err != nil {
			s.app.Logger.Error("keep the workspace's layout", "error", err)
		}
	})

	s.app.Event.Emit(EventAppWindowsChanged)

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

	var appWindows []AppWindow
	for _, appWindow := range s.appWindows {
		appWindows = append(appWindows, cloneAppWindow(appWindow))
	}

	return appWindows
}

// FindPageHolder returns the name of the app window that holds a page: the page's own where it has
// one, and else the main window.
func (s *Service) FindPageHolder(page string) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, appWindow := range s.appWindows {
		if appWindow.Page == page {
			return appWindow.Name
		}
	}

	return MainWindowName
}

// ShowAddress has the app window that holds a page show an address of it, and brings that one to
// the front. That app window is told by EventAddressShown.
func (s *Service) ShowAddress(page, address string) error {
	name := s.FindPageHolder(page)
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
