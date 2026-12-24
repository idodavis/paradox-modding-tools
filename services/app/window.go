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

// An AppWindowSize is how large an app window was left, and where. The zero AppWindowSize is one
// never left.
type AppWindowSize struct {
	X           int  `json:"x"`
	Y           int  `json:"y"`
	Width       int  `json:"width"`
	Height      int  `json:"height"`
	IsMaximized bool `json:"isMaximized"`
}

// OpenMainWindow opens the main window centered, as large as it was left and 1,400 by 900 the first
// time. Closing it keeps how it was left and ends PMT, with every other app window.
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

		keepSize(wailsApp, config, window, "")
		wailsApp.Quit()
	})
}

// keepSize keeps in the config how large an app window is and where, by its WindowType, which the
// main window has none of. One that is maximized keeps the size it had before, and of one that is
// minimized nothing is kept.
func keepSize(wailsApp *application.App, config *ConfigFile, window application.Window, windowType string) {
	if window.IsMinimised() {
		return
	}

	// Wails answers these on its main thread, which may wait for an edit of the config itself.
	isMaximized := window.IsMaximised()
	x, y := window.Position()
	width, height := window.Size()

	err := config.Edit(SectionAppWindows, func(config *Config) error {
		size := config.MainWindow
		if windowType != "" {
			size = config.AppWindows[windowType]
		}

		size.IsMaximized = isMaximized
		if !isMaximized {
			size = AppWindowSize{X: x, Y: y, Width: width, Height: height}
		}

		switch {
		case windowType == "":
			config.MainWindow = size
		case config.AppWindows == nil:
			config.AppWindows = map[string]AppWindowSize{windowType: size}
		default:
			config.AppWindows[windowType] = size
		}

		return nil
	})
	if err != nil {
		wailsApp.Logger.Error("keep an app window's size", "error", err)
	}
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

// OpenAppWindow opens an app window on its address, with the tabs given opened in its active editor
// group as OpenTab opens each, the last one shown, and sends EventAppWindowsChanged. One of Code
// with no editor groups takes the main window's. It opens as the last one of its type was left, and
// 1,200 by 800 in the middle of the screen the first time, or where that place is on no screen now.
// Each open one of its type moves it 32 pixels right and down. It is an error where one of its name
// is open.
//
// An app window that the user closes gives its tabs to the one that then holds Code.
func (s *Service) OpenAppWindow(appWindow AppWindow, tabs []Tab) error {
	if len(tabs) > 0 {
		editorGroup, _ := findTargetGroup(&appWindow, 0) // the active one is always found or made
		for _, tab := range tabs {
			showTab(editorGroup, tab, len(editorGroup.Tabs))
		}
		trimEditorGroups(&appWindow)
	}

	s.mu.Lock()
	isOpen := appWindow.Name == MainWindowName || slices.ContainsFunc(s.appWindows, func(other AppWindow) bool {
		return other.Name == appWindow.Name
	})
	takesTabs := !isOpen && appWindow.Page == CodePage && len(appWindow.EditorGroups) == 0
	if takesTabs {
		appWindow.EditorGroups, appWindow.ActiveGroup = s.mainWindow.EditorGroups, s.mainWindow.ActiveGroup
		s.mainWindow.EditorGroups, s.mainWindow.ActiveGroup = nil, 0
	}
	offset := 0
	for _, other := range s.appWindows {
		if other.WindowType == appWindow.WindowType {
			offset += 32
		}
	}
	if !isOpen {
		s.appWindows = append(s.appWindows, appWindow)
	}
	layoutCount := s.layoutCount
	s.mu.Unlock()

	if isOpen {
		return fmt.Errorf("an app window named %q is already open", appWindow.Name)
	}

	window := s.app.Window.NewWithOptions(s.makeWindowOptions(appWindow, offset))
	window.RegisterHook(events.Common.WindowClosing, func(*application.WindowEvent) {
		// Wails closes every app window once PMT ends, and the layout keeps those.
		if s.app.Context().Err() != nil {
			return
		}

		keepSize(s.app, s.config, window, appWindow.WindowType)

		// One that OpenLayout closed is of a layout before the open one, which may have an app
		// window of the same name.
		s.mu.Lock()
		if s.layoutCount != layoutCount {
			s.mu.Unlock()

			return
		}
		takerName := s.removeAppWindow(appWindow.Name)
		s.mu.Unlock()

		s.app.Event.Emit(EventAppWindowsChanged)
		if takerName != "" {
			s.app.Event.Emit(EventLayoutChanged, takerName)
		}
		if err := s.writeLayout(); err != nil {
			s.app.Logger.Error("keep the workspace's layout", "error", err)
		}
	})

	s.app.Event.Emit(EventAppWindowsChanged)
	if takesTabs {
		s.app.Event.Emit(EventLayoutChanged, MainWindowName)
	}

	return s.writeLayout()
}

// makeWindowOptions returns what Wails opens an app window with, where OpenAppWindow has it open.
func (s *Service) makeWindowOptions(appWindow AppWindow, offset int) application.WebviewWindowOptions {
	kept := s.config.Config().AppWindows[appWindow.WindowType]
	place := application.Rect{
		X: kept.X, Y: kept.Y, Width: cmp.Or(kept.Width, 1200), Height: cmp.Or(kept.Height, 800),
	}

	isOnScreen := kept.Width > 0 && slices.ContainsFunc(s.app.Screen.GetAll(), func(screen *application.Screen) bool {
		return !screen.WorkArea.Intersect(place).IsEmpty()
	})
	if primary := s.app.Screen.GetPrimary(); !isOnScreen && primary != nil {
		place.X = primary.WorkArea.X + (primary.WorkArea.Width-place.Width)/2
		place.Y = primary.WorkArea.Y + (primary.WorkArea.Height-place.Height)/2
	}

	options := application.WebviewWindowOptions{
		Name: appWindow.Name, Title: appWindow.Title, Frameless: true, URL: "/#" + appWindow.Address,
		X: place.X + offset, Y: place.Y + offset, Width: place.Width, Height: place.Height,
		InitialPosition: application.WindowXY,
	}
	if kept.IsMaximized {
		// Wails maximizes it on the screen of its place, and would then move it to that place.
		options.StartState, options.InitialPosition = application.WindowStateMaximised, application.WindowCentered
	}

	return options
}

// removeAppWindow takes an app window that closed out of the layout, and gives its tabs to the one
// that then holds Code: whole from Code's own to a main window with none, and else to the active
// editor group, which goes on showing the tab it showed. It returns the name of the app window that
// got them, and "" for none. The caller holds mu.
func (s *Service) removeAppWindow(name string) string {
	position := slices.IndexFunc(s.appWindows, func(other AppWindow) bool { return other.Name == name })
	if position < 0 {
		return "" // closed twice, as by two fast clicks
	}

	closed := s.appWindows[position]
	s.appWindows = slices.Delete(s.appWindows, position, position+1)

	if closed.Page == CodePage && len(s.mainWindow.EditorGroups) == 0 {
		s.mainWindow.EditorGroups, s.mainWindow.ActiveGroup = closed.EditorGroups, closed.ActiveGroup

		return MainWindowName
	}

	var tabs []Tab
	for _, editorGroup := range listEditorGroups(&closed) {
		tabs = append(tabs, editorGroup.Tabs...)
	}
	if len(tabs) == 0 {
		return ""
	}

	taker := &s.mainWindow
	for position := range s.appWindows {
		if s.appWindows[position].Page == CodePage {
			taker = &s.appWindows[position]
		}
	}

	editorGroup, _ := findTargetGroup(taker, 0) // the active one is always found or made
	shown, hasShown := editorGroup.ActiveTab, len(editorGroup.Tabs) > 0
	for _, tab := range tabs {
		tab.IsPreview = false
		showTab(editorGroup, tab, len(editorGroup.Tabs))
	}
	if hasShown {
		editorGroup.ActiveTab = shown
	}
	trimEditorGroups(taker)

	return taker.Name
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

	return cloneAppWindows(s.appWindows)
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

// ShowAddress has an app window show an address, and brings it to the front. The app window is told
// by EventAddressShown.
func (s *Service) ShowAddress(name, address string) error {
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
