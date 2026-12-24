// Package app is the service of PMT itself, and holds what every other service is given: the
// config and the running jobs.
//
// The config is what PMT keeps in config.json: the installs, and the workspaces with their mods. A
// service reads it with [ConfigFile.Config] and changes it with [ConfigFile.Edit], and every change
// sends [EventConfigChanged]. The frontend reads the config through the service whose part it is.
//
// A job is work long enough to show how far it has come, as opening a workspace. A service runs one
// with [RunningJobs.Run], which sends [EventJobChanged] as it goes on and once it ends, so that
// every app window's status bar shows the same jobs. An app window that has just opened calls
// [Service.ListJobs] for those that are running, and [Service.StopJob] stops one. The error that
// ends a job is in its last app event, whether or not a call waits for it.
//
// The frontend's frame asks the rest:
//
//   - Settings draws the catalog from [Service.ListSettings], and changes a setting with
//     [Service.SaveSetting] and [Service.ResetSettings]. A service reads one with [ReadSetting].
//   - The top bar opens a page in an app window of its own with [Service.OpenAppWindow], and
//     [Service.ShowAppWindow], [Service.CloseAppWindow] and [Service.ListAppWindows] serve its tabs
//     and the status bar. [EventAppWindowsChanged] says that one opened or closed. The router
//     asks [Service.FindPageHolder] which app window holds a page, and [Service.ShowAddress] has
//     that one show an address, or the Wiki's own one, which hears it as [EventAddressShown].
//   - Code draws its editor groups and tabs from [Service.LookupAppWindow], and changes them with
//     [Service.OpenTab], [Service.ShowTab], [Service.ShowTabView], [Service.CloseTabs],
//     [Service.MoveTab] and [Service.SplitEditorGroup]. A failed change changes nothing.
//     [EventLayoutChanged] names the app window whose tabs changed,
//     and [EventRangeShown] the range a file's editor is to show.
//
// The workspace service has the layout follow the open workspace, and the frontend calls none of
// this: [Service.OpenLayout] opens the app windows a workspace had as it opens and closes them as
// it closes, [Service.FollowFiles] is for the files an edit or the disk moved or deleted,
// [Service.ShowFile] for unsaved text that no tab shows, and [Service.ListClosingFiles] for the
// files that closing tabs leaves in none.
//
// The frame asks these too:
//
//   - The status bar reads [Service.Version], and Releases lists [Service.ListReleases]. The main
//     window calls [Service.FindUpdate] at its start and every six hours, and
//     [Service.InstallRelease] installs one as a job.
//   - The palette ranks its rows with [Service.ListMatches].
//   - The frontend writes its own errors to PMT's log with [Service.WriteLog]. Once, at its start,
//     it calls [Service.VerifyConfig], to warn that nothing the user changes is kept, and
//     [Service.HasCrashed], to offer [Service.DescribeBugReport].
//
// The service opens no workspace and reads no game. What fails with no call waiting for it, as the
// daily clearing of the cache folder, is written to PMT's log.
package app

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"paradox-modding-tools/internal/fetch"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/match"
)

const (
	// EventConfigChanged is sent when the config was changed and written. It carries the section
	// that changed.
	EventConfigChanged = "app:config-changed"

	// EventJobChanged is sent when a job begins, comes further or ends. It carries the job.
	EventJobChanged = "app:job-changed"

	// EventAppWindowsChanged is sent when an app window was opened or closed. It carries no data.
	EventAppWindowsChanged = "app:app-windows-changed"

	// EventAddressShown is sent when an app window is to show an address. It carries the address
	// and the name of that app window, and every other one leaves it alone.
	EventAddressShown = "app:address-shown"

	// EventLayoutChanged is sent when the editor groups or the tabs of an app window changed. It
	// carries that app window's name.
	EventLayoutChanged = "app:layout-changed"

	// EventRangeShown is sent when the editor of a file's tab is to show a range. It carries the
	// range with its file, its editor group and its app window, and every other one leaves it be.
	EventRangeShown = "app:range-shown"
)

func init() {
	application.RegisterEvent[string](EventLayoutChanged)
	application.RegisterEvent[ShownRange](EventRangeShown)
	application.RegisterEvent[ConfigSection](EventConfigChanged)
	application.RegisterEvent[JobProgress](EventJobChanged)
	application.RegisterEvent[application.Void](EventAppWindowsChanged)
	application.RegisterEvent[ShownAddress](EventAddressShown)
}

// DevVersion is the version of a build that is no release.
const DevVersion = "dev"

// A Service answers for PMT itself.
type Service struct {
	app     *application.App
	config  *ConfigFile
	jobs    *RunningJobs
	folders Folders
	client  *fetch.Client

	// version is the release that runs, or DevVersion. publicKey is what a release's signature is
	// verified with, in base64, and "" where releases are checked against their sum alone.
	version   string
	publicKey string

	// hasCrashed is set by ServiceStartup, before any call reads it.
	hasCrashed bool

	source   *releaseSource // nil in a dev build, and used with updating held
	updating sync.Mutex     // held by the one check or install that runs

	clearing sync.WaitGroup

	mu         sync.Mutex
	mainWindow AppWindow   // the main one, for its editor groups, guarded by mu
	appWindows []AppWindow // those open beside the main one, guarded by mu
	layoutPath string      // where they are kept, and "" for nowhere, guarded by mu

	// layoutCount is how many layouts were opened, by which an app window that closes knows
	// whether its own is still the open one. mu guards it.
	layoutCount int

	layoutWriting sync.Mutex // held by the one write of the layout's file that runs
}

// NewService returns a Service for the config and the jobs that the other services are given too.
// The folders are PMT's own, the client asks for the releases, and the version and the public key
// are those of the build.
func NewService(
	wailsApp *application.App, config *ConfigFile, jobs *RunningJobs, folders Folders, client *fetch.Client,
	version, publicKey string,
) *Service {
	return &Service{
		app: wailsApp, config: config, jobs: jobs, folders: folders, client: client,
		version: version, publicKey: publicKey,
		// The frontend asks for the main window's name before any layout is opened.
		mainWindow: AppWindow{Name: MainWindowName},
	}
}

// ServiceStartup sets the mark of a run, points the updater at PMT's releases, and starts
// clearing the cache folder of what was not used, once now and then once a day until ctx is
// canceled. An updater that cannot start is no error here, since that would keep PMT from starting.
// Once PMT ends, it keeps where the app windows are, the first opened last, since the next one of
// a type opens there.
func (s *Service) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	s.hasCrashed = s.setRunningMark()

	if err := s.startUpdater(); err != nil {
		s.app.Logger.Error("PMT looks for no newer release", "error", err)
	}

	s.clearing.Go(func() { s.clearUnused(ctx) })

	// Wails closes the app windows as PMT ends, and runs no hook of theirs then.
	s.app.OnShutdown(func() {
		for _, appWindow := range slices.Backward(s.ListAppWindows()) {
			if window, ok := s.app.Window.GetByName(appWindow.Name); ok {
				keepSize(s.app, s.config, window, appWindow.WindowType)
			}
		}
	})

	return nil
}

// ServiceShutdown waits until the cache folder is no longer cleared, and removes the mark of a run.
func (s *Service) ServiceShutdown() error {
	s.clearing.Wait()

	return s.removeRunningMark()
}

// Version returns the release of PMT that runs, or DevVersion.
func (s *Service) Version() string { return s.version }

// VerifyConfig returns an error where config.json is there and could not be read. PMT then runs
// with an empty config and writes none.
func (s *Service) VerifyConfig() error { return s.config.readError }

// ListJobs returns the jobs that are running, the oldest first.
func (s *Service) ListJobs() []JobProgress { return s.jobs.list() }

// StopJob stops a job, which ends once its work lets go. A job that has ended, or that cannot be
// stopped, is left as it is.
func (s *Service) StopJob(id string) { s.jobs.stop(id) }

// ListMatches returns up to a limit of the choices that fit what was typed, the best first, each as
// its position among the choices with where the typed text fits it. A choice is the texts it is
// found by: its label, then any others. Choices that fit equally well stay in the order given, and
// so do all of them where nothing is typed.
func (s *Service) ListMatches(typed string, choices [][]string, limit int) []match.Hit[int] {
	positions := func(yield func(int) bool) {
		for position, texts := range choices {
			if len(texts) > 0 && !yield(position) {
				return
			}
		}
	}

	return match.List(match.ParseSearch(typed), positions, func(position int) []string { return choices[position] }, nil, limit)
}

func (s *Service) clearUnused(ctx context.Context) {
	const (
		interval  = 24 * time.Hour
		unusedFor = 30 * interval
	)

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		if err := files.ClearUnused(s.folders.Cache, unusedFor); err != nil {
			s.app.Logger.Error("clear the cache folder", "error", err)
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
