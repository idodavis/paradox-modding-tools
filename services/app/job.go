package app

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Job is long work of a service that runs or has failed.
type Job struct {
	// ID tells the jobs of one kind apart, and is "" for a kind with one job at a time.
	ID    string  `json:"id"`
	Kind  JobKind `json:"kind"`
	Title string  `json:"title"`

	// Step is what the job is at, or "".
	Step string `json:"step"`

	// Percent is how far the step has come, or -1 where that is not known.
	Percent int `json:"percent"`

	// Error is why the job failed, or "" while it runs.
	Error string `json:"error"`
}

// JobKind is what a job does.
type JobKind string

// The kinds of jobs.
const (
	JobScan    JobKind = "scan"
	JobWiki    JobKind = "wiki"
	JobGit     JobKind = "git"
	JobDigest  JobKind = "digest"
	JobRelease JobKind = "release"
	JobUpload  JobKind = "upload"
)

// Jobs holds the jobs of every service. Its zero value holds none, and it is safe for use by
// several goroutines.
type Jobs struct {
	mu        sync.Mutex
	jobs      []*Job // guarded by mu, the oldest first
	isChanged bool   // guarded by mu, true until EventJobsChanged tells of it
}

// Run runs a job to its end and returns the error of its work. The work reports its step and
// percent, which is -1 where it is not known. A job that failed stays until it runs again, or
// [Service.DismissJob] or [Service.OpenLayout] drops it, but one that was canceled goes.
func (j *Jobs) Run(job Job, work func(report func(step string, percent int)) error) error {
	job.Percent = -1
	j.dismiss(job.Kind, job.ID)
	j.change(func() { j.jobs = append(j.jobs, &job) })

	err := work(func(step string, percent int) {
		j.change(func() { job.Step, job.Percent = step, percent })
	})
	j.change(func() {
		if err != nil && !errors.Is(err, context.Canceled) {
			job.Error = err.Error()

			return
		}

		j.jobs = slices.DeleteFunc(j.jobs, func(other *Job) bool { return other == &job })
	})

	return err
}

func (j *Jobs) dismiss(kind JobKind, id string) {
	j.change(func() {
		j.jobs = slices.DeleteFunc(j.jobs, func(job *Job) bool {
			return job.Error != "" && job.Kind == kind && job.ID == id
		})
	})
}

// change makes a change, and sends one event for all the changes of a tenth of a second.
func (j *Jobs) change(apply func()) {
	j.mu.Lock()
	defer j.mu.Unlock()

	apply()
	if j.isChanged {
		return
	}

	j.isChanged = true
	time.AfterFunc(time.Second/10, func() {
		j.mu.Lock()
		j.isChanged = false
		j.mu.Unlock()
		application.Get().Event.Emit(EventJobsChanged)
	})
}

// DismissJob drops a failed job. One that runs stays.
func (s *Service) DismissJob(kind JobKind, id string) {
	s.Jobs.dismiss(kind, id)
}

// ListJobs returns the jobs that run and those that failed, the oldest first.
func (s *Service) ListJobs() []Job {
	s.Jobs.mu.Lock()
	defer s.Jobs.mu.Unlock()

	jobs := make([]Job, len(s.Jobs.jobs))
	for i, job := range s.Jobs.jobs {
		jobs[i] = *job
	}

	return jobs
}
