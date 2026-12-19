package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/wailsapp/wails/v3/pkg/application"
	"paradox-modding-tools/internal/fetch"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/internal/match"
)

func TestService_ServiceStartup(t *testing.T) {
	service := makeService(t, "{}")
	unused := filepath.Join(service.folders.Cache, "unused.gob")
	if err := files.WriteGob(unused, "kept"); err != nil {
		t.Fatalf("write the cache: %v", err)
	}

	synctest.Test(t, func(t *testing.T) {
		// The cache is as old as the fake clock says it is now.
		if err := os.Chtimes(unused, time.Now(), time.Now()); err != nil {
			t.Fatalf("set the time of the cache: %v", err)
		}

		ctx, cancel := context.WithCancel(t.Context())
		if err := service.ServiceStartup(ctx, application.ServiceOptions{}); err != nil {
			t.Fatalf("ServiceStartup() returned an error: %v", err)
		}
		synctest.Wait()

		if !files.IsFile(filepath.Join(service.folders.Config, runningMarkName)) {
			t.Error("after ServiceStartup() the mark of a run is not there")
		}
		if !files.IsFile(unused) {
			t.Error("at the start, a cache that was just written is gone")
		}

		time.Sleep(60 * 24 * time.Hour)
		synctest.Wait()

		if files.IsFile(unused) {
			t.Error("60 days on, a cache that nothing read is still there")
		}

		cancel()
		if err := service.ServiceShutdown(); err != nil {
			t.Errorf("ServiceShutdown() returned an error: %v", err)
		}
		if files.IsFile(filepath.Join(service.folders.Config, runningMarkName)) {
			t.Error("after ServiceShutdown() the mark of a run is still there")
		}
	})
}

func TestService_ListMatches(t *testing.T) {
	service := makeService(t, "{}")
	choices := [][]string{{"Open Settings", "preferences"}, {}, {"Reset the layout"}, {"Show the log"}}

	tests := []struct {
		typed string
		limit int
		want  []match.Hit[int]
	}{
		{
			typed: "set", limit: 10,
			want: []match.Hit[int]{
				{Choice: 0, Fit: match.FitPrefix, Ranges: [][]jomini.Range{{toRange(6, 9)}, nil}},
				{Choice: 2, Fit: match.FitInside, Ranges: [][]jomini.Range{{toRange(3, 6)}}},
			},
		},
		{
			typed: "", limit: 2,
			want: []match.Hit[int]{
				{Choice: 0, Fit: match.FitWhole, Ranges: [][]jomini.Range{nil, nil}},
				{Choice: 2, Fit: match.FitWhole, Ranges: [][]jomini.Range{nil}},
			},
		},
		{typed: "zebra", limit: 10, want: []match.Hit[int]{}},
	}

	for _, test := range tests {
		got := service.ListMatches(test.typed, choices, test.limit)
		if diff := cmp.Diff(test.want, got); diff != "" {
			t.Errorf("ListMatches(%q, %q, %d) mismatch (-want +got):\n%s", test.typed, choices, test.limit, diff)
		}
	}
}

// makeService returns a Service of a dev build, whose config.json has the given content. Its
// folders are below the config's own.
func makeService(t *testing.T, content string) *Service {
	t.Helper()

	wailsApp := application.New(application.Options{})
	path := writeConfig(t, content)
	folders := Folders{Config: filepath.Dir(path), Cache: filepath.Join(filepath.Dir(path), "cache")}
	client := fetch.New(filepath.Join(folders.Cache, "fetch"))

	return NewService(wailsApp, OpenConfig(wailsApp, path), NewRunningJobs(wailsApp), folders, client, DevVersion, "")
}

func toRange(startColumn, endColumn int) jomini.Range {
	return jomini.Range{StartLine: 1, StartColumn: startColumn, EndLine: 1, EndColumn: endColumn}
}
