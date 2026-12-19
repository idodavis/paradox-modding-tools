package app

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// A JobProgress is a job and how far it has come.
type JobProgress struct {
	ID    string `json:"id"`
	Title string `json:"title"`

	// Description says what the job is at, and Percent how far it is with that, -1 where it cannot
	// tell.
	Description string `json:"description"`
	Percent     int    `json:"percent"`

	CanStop   bool      `json:"canStop"`
	StartedAt time.Time `json:"startedAt"`

	JobState JobState `json:"jobState"`

	// Error is what ended the job, and "" for any other JobState than JobError.
	Error string `json:"error"`
}

// A JobState is whether a job is still running, and how it ended.
type JobState string

// The states of a job.
const (
	JobRunning JobState = "running"
	JobDone    JobState = "done"
	JobStopped JobState = "stopped"
	JobError   JobState = "error"
)

// RunningJobs runs the jobs of every service. It is safe for use by several goroutines.
type RunningJobs struct {
	app *application.App

	mu   sync.Mutex
	jobs []*runningJob // guarded by mu, the oldest first
}

type runningJob struct {
	JobProgress

	cancel context.CancelFunc
	sentAt time.Time // when the job was last sent as it came further
}

// NewRunningJobs returns a RunningJobs with no job.
func NewRunningJobs(app *application.App) *RunningJobs { return &RunningJobs{app: app} }

// Run runs a job to its end, given its Title and whether it CanStop, and returns the error its work
// returned. The context the work is given is canceled once the job is stopped, and IsStopped tells
// the error of that from a failure. The work calls
// report, from any goroutine, with what it is at and how many percent of that is done, or -1. Each
// report is sent as EventJobChanged, but for percents that follow each other within a tenth of a
// second.
func (r *RunningJobs) Run(
	ctx context.Context, job JobProgress,
	work func(ctx context.Context, report func(description string, percent int)) error,
) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	job.ID, job.JobState, job.StartedAt, job.Percent = rand.Text(), JobRunning, time.Now(), -1
	running := &runningJob{JobProgress: job, cancel: cancel}

	r.mu.Lock()
	r.jobs = append(r.jobs, running)
	r.app.Event.Emit(EventJobChanged, running.JobProgress)
	r.mu.Unlock()

	err := work(ctx, func(description string, percent int) { r.report(running, description, percent) })

	r.mu.Lock()
	defer r.mu.Unlock()

	switch {
	case err == nil:
		running.JobState = JobDone
	case ctx.Err() != nil:
		running.JobState = JobStopped
	default:
		running.JobState, running.Error = JobError, err.Error()
	}

	r.jobs = slices.DeleteFunc(r.jobs, func(other *runningJob) bool { return other == running })
	r.app.Event.Emit(EventJobChanged, running.JobProgress)

	return err
}

func (r *RunningJobs) report(job *runningJob, description string, percent int) {
	const interval = time.Second / 10

	r.mu.Lock()
	defer r.mu.Unlock()

	isSent := description != job.Description || percent != job.Percent && time.Since(job.sentAt) >= interval
	job.Description, job.Percent = description, percent
	if !isSent {
		return
	}

	job.sentAt = time.Now()
	r.app.Event.Emit(EventJobChanged, job.JobProgress)
}

func (r *RunningJobs) list() []JobProgress {
	r.mu.Lock()
	defer r.mu.Unlock()

	var jobs []JobProgress
	for _, job := range r.jobs {
		jobs = append(jobs, job.JobProgress)
	}

	return jobs
}

func (r *RunningJobs) stop(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, job := range r.jobs {
		if job.ID == id && job.CanStop {
			job.cancel()
		}
	}
}

// IsStopped reports whether an error Run returned is that of a job that was stopped. A stop is the
// user's own and no failure, so a call the frontend waits for returns nil for it.
func IsStopped(err error) bool { return errors.Is(err, context.Canceled) }
