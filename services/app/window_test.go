package app

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/google/go-cmp/cmp"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const layoutConfig = `{"workspaces": [{"id": "a"}, {"id": "b"}]}`

func TestService_OpenLayout(t *testing.T) {
	service := makeService(t, layoutConfig)
	health := AppWindow{Name: "health", Title: "Health", WindowType: "page", Page: "health", Address: "/health"}
	publish := AppWindow{Name: "publish", Title: "Publish", WindowType: "page", Page: "publish", Address: "/publish"}

	if err := service.OpenLayout("a"); err != nil {
		t.Fatalf(`OpenLayout("a") returned an error: %v`, err)
	}
	for _, appWindow := range []AppWindow{health, publish} {
		if err := service.OpenAppWindow(appWindow, nil); err != nil {
			t.Fatalf("OpenAppWindow(%+v) returned an error: %v", appWindow, err)
		}
	}

	tests := []struct {
		workspaceID string
		want        []AppWindow
		wantErr     bool
	}{
		{workspaceID: "b"},
		{workspaceID: "a", want: []AppWindow{health, publish}},
		{workspaceID: ""},
		{workspaceID: "none", wantErr: true},
	}

	for _, test := range tests {
		err := service.OpenLayout(test.workspaceID)
		if gotErr := err != nil; gotErr != test.wantErr {
			t.Errorf("OpenLayout(%q) error = %v, want error presence = %t", test.workspaceID, err, test.wantErr)
		}
		if diff := cmp.Diff(test.want, service.ListAppWindows()); diff != "" {
			t.Errorf("after OpenLayout(%q), ListAppWindows() differs (-want +got):\n%s", test.workspaceID, diff)
		}
	}
}

func TestService_OpenLayoutBroken(t *testing.T) {
	service := makeService(t, layoutConfig)
	path := filepath.Join(service.folders.Config, "layouts", "a.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("make the folder of layouts: %v", err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
		t.Fatalf("write the layout: %v", err)
	}

	if err := service.OpenLayout("a"); err != nil {
		t.Errorf(`OpenLayout("a") of a layout that cannot be read returned an error: %v`, err)
	}
	if got := service.ListAppWindows(); len(got) != 0 {
		t.Errorf("after OpenLayout() of a layout that cannot be read, ListAppWindows() = %+v, want none", got)
	}
}

func TestService_OpenAppWindow(t *testing.T) {
	tests := []struct {
		appWindow AppWindow
		wantErr   bool
	}{
		{appWindow: AppWindow{Name: "health", Page: "health"}},
		{appWindow: AppWindow{Name: "health", Page: "publish"}, wantErr: true},
		{appWindow: AppWindow{Name: MainWindowName}, wantErr: true},
	}

	// Wails sends an app event from a goroutine of its own, which the bubble waits for.
	synctest.Test(t, func(t *testing.T) {
		service := makeService(t, layoutConfig)
		var events atomic.Int32
		t.Cleanup(service.app.Event.On(EventAppWindowsChanged, func(*application.CustomEvent) { events.Add(1) }))

		for _, test := range tests {
			err := service.OpenAppWindow(test.appWindow, nil)
			if gotErr := err != nil; gotErr != test.wantErr {
				t.Errorf("OpenAppWindow(%+v) error = %v, want error presence = %t", test.appWindow, err, test.wantErr)
			}
		}
		synctest.Wait()

		want := []AppWindow{{Name: "health", Page: "health"}}
		if diff := cmp.Diff(want, service.ListAppWindows()); diff != "" {
			t.Errorf("ListAppWindows() differs (-want +got):\n%s", diff)
		}
		if got := events.Load(); got != 1 {
			t.Errorf("EventAppWindowsChanged was sent %d times, want 1", got)
		}
	})
}

func TestService_ShowAddress(t *testing.T) {
	service := makeService(t, layoutConfig)
	application.New(application.Options{}).Window.NewWithOptions(application.WebviewWindowOptions{Name: MainWindowName})
	if err := service.OpenAppWindow(AppWindow{Name: "health", Page: "health"}, nil); err != nil {
		t.Fatalf("OpenAppWindow() returned an error: %v", err)
	}

	shown := make(chan any, 1)
	t.Cleanup(service.app.Event.On(EventAddressShown, func(event *application.CustomEvent) { shown <- event.Data }))

	tests := []struct {
		name    string
		address string
		want    ShownAddress
	}{
		{name: "health", address: "/health?mod=a", want: ShownAddress{AppWindow: "health", Address: "/health?mod=a"}},
		{name: MainWindowName, address: "/publish", want: ShownAddress{AppWindow: MainWindowName, Address: "/publish"}},
	}

	for _, test := range tests {
		if err := service.ShowAddress(test.name, test.address); err != nil {
			t.Fatalf("ShowAddress(%q, %q) returned an error: %v", test.name, test.address, err)
		}
		if got := <-shown; got != test.want {
			t.Errorf("ShowAddress(%q, %q) sent %+v, want %+v", test.name, test.address, got, test.want)
		}
	}
}
