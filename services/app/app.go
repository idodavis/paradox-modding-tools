// Package app is the service of PMT itself, and holds what every other service is given: the
// config and the running jobs.
//
// The config is what PMT keeps in config.json: the installs, and the workspaces with their mods. A
// service reads it with [ConfigFile.Config] and changes it with [ConfigFile.Edit], and every change
// sends [EventConfigChanged]. The page reads the config through the service whose part it is.
//
// A job is work long enough to show how far it has come, as opening a workspace. A service runs one
// with [RunningJobs.Run], which sends [EventJobChanged] as it goes on and once it ends, so that
// every app window's status bar shows the same jobs. An app window that has just opened calls
// [Service.ListJobs] for those that are running, and [Service.StopJob] stops one. The error that
// ends a job is in its last app event, whether or not a call waits for it.
//
// A page calls [Service.VerifyConfig] once, to warn that nothing the user changes is kept.
package app

import "github.com/wailsapp/wails/v3/pkg/application"

const (
	// EventConfigChanged is sent when the config was changed and written. It carries the section
	// that changed.
	EventConfigChanged = "app:config-changed"

	// EventJobChanged is sent when a job begins, comes further or ends. It carries the job.
	EventJobChanged = "app:job-changed"
)

func init() {
	application.RegisterEvent[ConfigSection](EventConfigChanged)
	application.RegisterEvent[JobProgress](EventJobChanged)
}

// A Service answers for PMT itself.
type Service struct {
	config *ConfigFile
	jobs   *RunningJobs
}

// NewService returns a Service for the config and the jobs that the other services are given too.
func NewService(config *ConfigFile, jobs *RunningJobs) *Service {
	return &Service{config: config, jobs: jobs}
}

// VerifyConfig returns an error where config.json is there and could not be read. PMT then runs
// with an empty config and writes none.
func (s *Service) VerifyConfig() error { return s.config.readError }

// ListJobs returns the jobs that are running, the oldest first.
func (s *Service) ListJobs() []JobProgress { return s.jobs.list() }

// StopJob stops a job, which ends once its work lets go. A job that has ended, or that cannot be
// stopped, is left as it is.
func (s *Service) StopJob(id string) { s.jobs.stop(id) }
