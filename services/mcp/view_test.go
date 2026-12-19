package mcp

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
	"paradox-modding-tools/services/app"
)

func TestService_describeView(t *testing.T) {
	service, home := makeService(t, nil)
	client := connect(t, service)

	if got, isError := callTool(t, client, home, "describe_view", nil); !isError {
		t.Errorf("describe_view before any view is sent = %q, want an error", got)
	}

	tests := []struct {
		chip Chip
		want string
	}{
		{want: "The user is looking at /health?mod=feasts, in the app window main."},
		{
			chip: Chip{Label: "00_traits.txt", Path: "~/feasts/00_traits.txt"},
			want: "The user is looking at /health?mod=feasts, in the app window main.\n" +
				"The page offers a prompt the file ~/feasts/00_traits.txt",
		},
		{
			chip: Chip{Label: "00_traits.txt", Path: "~/feasts/00_traits.txt", StartLine: 3, EndLine: 9},
			want: "The user is looking at /health?mod=feasts, in the app window main.\n" +
				"The page offers a prompt lines 3 to 9 of the file ~/feasts/00_traits.txt",
		},
		{
			chip: Chip{Label: "the event", Text: "feast.1"},
			want: "The user is looking at /health?mod=feasts, in the app window main.\n" +
				"The page offers a prompt the event: feast.1",
		},
	}

	for _, test := range tests {
		service.SetView(View{AppWindow: app.MainWindowName, Address: "/health?mod=feasts", Chip: test.chip})

		if got, isError := callTool(t, client, home, "describe_view", nil); got != test.want || isError {
			t.Errorf("describe_view with the chip %+v = %q, an error: %t, want %q", test.chip, got, isError, test.want)
		}
	}
}

func TestService_show(t *testing.T) {
	service, home := makeService(t, nil)
	client := connect(t, service)
	service.app.Window.NewWithOptions(application.WebviewWindowOptions{Name: app.MainWindowName})

	shown := make(chan any, 1)
	t.Cleanup(service.app.Event.On(app.EventAddressShown, func(event *application.CustomEvent) { shown <- event.Data }))

	if got, isError := callTool(t, client, home, "show", map[string]any{"address": "/health"}); !isError {
		t.Errorf("show before the pages are sent = %q, want an error", got)
	}

	service.SetPages([]Page{
		{Name: "home", Title: "Home"},
		{Name: "health", Title: "Health", Holds: []string{"mod", "check"}},
	})

	tests := []struct {
		address string
		want    string
		wantErr bool
	}{
		{address: "/health?mod=feasts", want: "PMT shows Health."},
		{address: "/home", want: "PMT shows Home."},
		{address: "/feasts", want: `PMT has no page "feasts"; its pages are home, health`, wantErr: true},
		{address: "/home?mod=feasts", want: "the address of Home holds nothing after the page", wantErr: true},
		{address: "/health?file=a.txt", want: `the address of Health holds no "file"; it holds mod, check`, wantErr: true},
	}

	for _, test := range tests {
		got, isError := callTool(t, client, home, "show", map[string]any{"address": test.address})
		if got != test.want || isError != test.wantErr {
			t.Errorf("show of %q = %q, an error: %t, want %q, an error: %t", test.address, got, isError, test.want,
				test.wantErr)
		}
		if isError {
			continue
		}

		want := app.ShownAddress{AppWindow: app.MainWindowName, Address: test.address}
		if got := <-shown; got != want {
			t.Errorf("show of %q sent %+v, want %+v", test.address, got, want)
		}
	}
}
