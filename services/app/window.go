package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

const mainWindow = "main"

// WindowRequest is what one app window asks of another.
type WindowRequest struct {
	// To is the name of the app window that is asked.
	To string `json:"to"`

	// Asked is what is asked, which the frontend alone reads.
	Asked json.RawMessage `json:"asked"`
}

// FileDrop is what was dropped on an app window from outside PMT, and where in its page.
type FileDrop struct {
	Paths []string `json:"paths"`
	X     int      `json:"x"`
	Y     int      `json:"y"`
}

// AskWindow sends a request to the app window it is for, by [EventWindowAsked].
func (s *Service) AskWindow(request WindowRequest) error {
	if _, err := s.lookupAppWindow(request.To); err != nil {
		return err
	}

	application.Get().Event.Emit(EventWindowAsked, request)

	return nil
}

// OpenWindow opens an app window at a URL of the app, with the part of the layout it is to have, or
// nil for the part it had. Its first close sends EventWindowClosing so the frontend can answer; the
// next close, or five seconds, closes it.
func (s *Service) OpenWindow(name, url string, part *LayoutPart) error {
	s.opening.Lock()
	defer s.opening.Unlock()

	if _, err := s.lookupAppWindow(name); err == nil {
		return fmt.Errorf("an app window named %q is already open", name)
	}

	if part != nil {
		s.mu.Lock()
		s.layout.Parts[name] = *part
		s.mu.Unlock()
	}

	s.openAppWindow(name, url)
	application.Get().Event.Emit(EventLayoutChanged)

	return nil
}

// ShowWindow brings an app window to the front.
func (s *Service) ShowWindow(name string) error {
	window, err := s.lookupAppWindow(name)
	if err != nil {
		return err
	}

	window.Focus()

	return nil
}

// FocusCurrentWindow restores and focuses the active app window when a second instance starts.
//
//wails:ignore
func (s *Service) FocusCurrentWindow() {
	if window := application.Get().Window.Current(); window != nil {
		window.Restore()
		window.Focus()
	}
}

// FlashWindow flashes an app window's button in the taskbar.
func (s *Service) FlashWindow(name string) error {
	window, err := s.lookupAppWindow(name)
	if err != nil {
		return err
	}

	window.Flash(true)

	return nil
}

// CloseWindow closes an app window. Closing the main window quits the app at once.
func (s *Service) CloseWindow(name string) error {
	window, err := s.lookupAppWindow(name)
	if err != nil {
		return err
	}

	if name == mainWindow {
		// The quit waits for the main thread, which may not wait for this call.
		go application.Get().Quit()

		return nil
	}

	window.Close()

	return nil
}

// openMainWindow opens the main app window. Its close waits for the frontend, which quits the app.
func (s *Service) openMainWindow() {
	window := s.newAppWindow(application.WebviewWindowOptions{
		Name: mainWindow, Title: "Paradox Modding Tools", URL: "/", Width: 1400, Height: 900,
	})
	window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		event.Cancel()
		application.Get().Event.Emit(EventWindowClosing, mainWindow)
	})
}

func (s *Service) openAppWindow(name, url string) {
	window := s.newAppWindow(application.WebviewWindowOptions{
		Name: name, URL: url, Width: 1200, Height: 800,
	})

	var isAsked atomic.Bool
	window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		// OpenLayout has let go of one that it closes.
		if current, _ := s.lookupAppWindow(name); current != window || isAsked.Swap(true) {
			return
		}

		event.Cancel()
		s.keepPlace(window)
		application.Get().Event.Emit(EventWindowClosing, name)
		time.AfterFunc(5*time.Second, window.Close)
	})
	window.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
		s.removeAppWindow(window)
	})
}

// newAppWindow opens an app window where it was left, else where the last of its row was, else at
// the size of the options beside the one last worked in. It stands on no other's very place, and
// in the middle of a screen where its place is on none now.
func (s *Service) newAppWindow(options application.WebviewWindowOptions) *application.WebviewWindow {
	const offset = 32

	pmt := application.Get()
	s.mu.Lock()
	place := s.lookupPlace(options.Name)
	others := slices.Clone(s.windows)
	s.mu.Unlock()

	isPlaced := place.Width > 0 || len(others) > 0
	if place.Width == 0 {
		place.Width, place.Height = options.Width, options.Height
		if len(others) > 0 {
			var last application.Window = others[0]
			if current := pmt.Window.Current(); current != nil {
				last = current
			}

			x, y := last.Position()
			place.X, place.Y = x+offset, y+offset
		}
	}

	bounds := application.Rect{X: place.X, Y: place.Y, Width: place.Width, Height: place.Height}
	isOnScreen := isPlaced && slices.ContainsFunc(pmt.Screen.GetAll(), func(screen *application.Screen) bool {
		return !screen.WorkArea.Intersect(bounds).IsEmpty()
	})
	primary := pmt.Screen.GetPrimary()
	if primary != nil && !isOnScreen {
		area := primary.WorkArea
		place.Width, place.Height = min(place.Width, area.Width), min(place.Height, area.Height)
		place.X = area.X + (area.Width-place.Width)/2
		place.Y = area.Y + (area.Height-place.Height)/2
	}

	isTaken := func(window *application.WebviewWindow) bool {
		x, y := window.Position()

		return x == place.X && y == place.Y
	}
	for slices.ContainsFunc(others, isTaken) {
		place.X, place.Y = place.X+offset, place.Y+offset
	}

	if primary != nil {
		options.X, options.Y = place.X, place.Y
		options.InitialPosition = application.WindowXY
	}

	if place.Maximized {
		// Wails maximizes it on the screen of its place, and would then move it to that place.
		options.StartState = application.WindowStateMaximised
		options.InitialPosition = application.WindowCentered
	}

	options.Frameless, options.EnableFileDrop = true, true
	options.Width, options.Height = place.Width, place.Height
	window := pmt.Window.NewWithOptions(options)
	window.OnWindowEvent(events.Common.WindowFilesDropped, func(event *application.WindowEvent) {
		if target := event.Context().DropTargetDetails(); target != nil {
			drop := FileDrop{Paths: event.Context().DroppedFiles(), X: target.X, Y: target.Y}
			window.EmitEvent(EventFilesDropped, drop)
		}
	})

	s.mu.Lock()
	s.windows = append(s.windows, window)
	s.mu.Unlock()

	if isPlaced {
		place.Open = true
		s.writePlace(options.Name, place)
	}

	return window
}

// removeAppWindow forgets an app window that the user closed, with its part of the layout where it
// belongs to the workspace.
func (s *Service) removeAppWindow(window *application.WebviewWindow) {
	s.mu.Lock()
	position := slices.Index(s.windows, window)
	if position < 0 {
		s.mu.Unlock()

		return
	}

	name := window.Name()
	place := s.lookupPlace(name)
	s.windows = slices.Delete(s.windows, position, position+1)
	if isOfWorkspace(name) {
		delete(s.layout.Parts, name)
		delete(s.layout.Places, name)
	}
	s.mu.Unlock()

	place.Open = false
	s.writePlace(name, place)
	application.Get().Event.Emit(EventLayoutChanged)
}

// keepPlace keeps where an app window stands. One that is minimized or never opened stands nowhere,
// and a maximized one keeps the place it had before.
func (s *Service) keepPlace(window *application.WebviewWindow) {
	bounds := window.Bounds()
	if window.IsMinimised() || bounds.IsEmpty() {
		return
	}

	s.mu.Lock()
	place := s.lookupPlace(window.Name())
	s.mu.Unlock()

	place.Maximized = window.IsMaximised()
	if !place.Maximized {
		place.X, place.Y, place.Width, place.Height = bounds.X, bounds.Y, bounds.Width, bounds.Height
	}

	s.writePlace(window.Name(), place)
}

// lookupPlace returns the last place of an app window, or of its row. The caller holds mu.
func (s *Service) lookupPlace(name string) ScreenPlace {
	if place, ok := s.layout.Places[name]; ok {
		return place
	}

	row, _, _ := strings.Cut(name, ":")

	return s.Config.Config().AppWindows[row]
}

// writePlace writes an app window's place, as the last one of its row too. An error is logged,
// since the app window is as the user wants it either way.
func (s *Service) writePlace(name string, place ScreenPlace) {
	var layoutErr error
	if isOfWorkspace(name) {
		s.mu.Lock()
		if place.Open {
			s.layout.Places[name] = place
		}

		layoutErr = s.writeLayout()
		s.mu.Unlock()

		// The layout says whether it opens again, and not its row.
		place.Open = false
	}

	row, _, _ := strings.Cut(name, ":")
	configErr := s.Config.Update("appWindows", func(config *Config) error {
		if config.AppWindows == nil {
			config.AppWindows = map[string]ScreenPlace{}
		}

		config.AppWindows[row] = place

		return nil
	})
	if err := errors.Join(layoutErr, configErr); err != nil {
		application.Get().Logger.Error("keep an app window's place", "error", err)
	}
}

func (s *Service) lookupAppWindow(name string) (*application.WebviewWindow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	position := slices.IndexFunc(s.windows, func(window *application.WebviewWindow) bool {
		return window.Name() == name
	})
	if position < 0 {
		return nil, fmt.Errorf("no app window is named %q", name)
	}

	return s.windows[position], nil
}
