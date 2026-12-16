package app

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestRunningJobs_Run(t *testing.T) {
	workError := errors.New("the disk is full")
	tests := []struct {
		name string
		work func(ctx context.Context, report func(description string, percent int)) error
		want []JobProgress
	}{
		{
			name: "reports_close_together",
			work: func(_ context.Context, report func(description string, percent int)) error {
				report("Reading", 1)
				report("Reading", 2)
				time.Sleep(time.Second)
				report("Reading", 3)
				report("Writing", 4)

				return nil
			},
			want: []JobProgress{
				{Percent: -1, JobState: JobRunning},
				{Description: "Reading", Percent: 1, JobState: JobRunning},
				{Description: "Reading", Percent: 3, JobState: JobRunning},
				{Description: "Writing", Percent: 4, JobState: JobRunning},
				{Description: "Writing", Percent: 4, JobState: JobDone},
			},
		},
		{
			name: "error",
			work: func(context.Context, func(description string, percent int)) error { return workError },
			want: []JobProgress{
				{Percent: -1, JobState: JobRunning},
				{Percent: -1, JobState: JobError, Error: workError.Error()},
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			app := application.New(application.Options{})
			synctest.Test(t, func(t *testing.T) {
				var got []JobProgress
				t.Cleanup(app.Event.On(EventJobChanged, func(event *application.CustomEvent) {
					job := event.Data.(JobProgress)
					got = append(got, JobProgress{
						Description: job.Description, Percent: job.Percent, JobState: job.JobState, Error: job.Error,
					})
				}))

				jobs := NewRunningJobs(app)
				_ = jobs.Run(t.Context(), JobProgress{Title: "Open"}, test.work)
				synctest.Wait()

				if !slices.Equal(got, test.want) {
					t.Errorf("Run() sent\n%+v, want\n%+v", got, test.want)
				}
				if running := jobs.list(); len(running) != 0 {
					t.Errorf("after Run(), %+v is still running", running)
				}
			})
		})
	}
}

func TestService_StopJob(t *testing.T) {
	tests := []struct {
		canStop bool
		want    error
	}{
		{canStop: true, want: context.Canceled},
		{canStop: false},
	}

	for _, test := range tests {
		jobs := NewRunningJobs(application.New(application.Options{}))
		service := NewService(nil, jobs)

		got := jobs.Run(t.Context(), JobProgress{CanStop: test.canStop},
			func(ctx context.Context, _ func(description string, percent int)) error {
				for _, job := range service.ListJobs() {
					service.StopJob(job.ID)
				}

				return ctx.Err()
			})
		if !errors.Is(got, test.want) {
			t.Errorf("a job with CanStop = %t that was stopped returned %v, want %v", test.canStop, got, test.want)
		}
	}
}
