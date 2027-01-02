package runner

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/diagnostics"
	"github.com/trueforge-org/dexafix/pkg/shared/workerapi"
)

func runnerDiagnosticCodes(b *diagnostics.Buffer) []diagnostics.Code {
	events := b.Snapshot()
	out := make([]diagnostics.Code, len(events))
	for i, e := range events {
		out[i] = e.Code
	}
	return out
}

func TestRunnerRecordsLifecycleAndSuccessWithoutPerPollNoise(t *testing.T) {
	f, c := newFault(t, "demo.import")
	b := diagnostics.NewBuffer()
	started := make(chan struct{})
	release := make(chan struct{})
	_, stop := startRunner(t, c, Options{Diagnostics: b}, "demo.import", func(context.Context, *Job) (any, error) {
		close(started)
		<-release
		return map[string]int{"n": 5}, nil
	})
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("the handler never started")
	}
	close(release)
	if got := f.completion(t); got.Outcome != models.OutcomeOK {
		t.Fatalf("completion: %+v", got)
	}
	waitUntil(t, "another job poll after the job finished", func() bool { return f.hitCount("lease") >= 2 })
	stop()

	events := b.Snapshot()
	want := []diagnostics.Code{diagnostics.CodeStopped, diagnostics.CodeJobSucceeded, diagnostics.CodeStarted}
	if got := runnerDiagnosticCodes(b); !slices.Equal(got, want) {
		t.Fatalf("runner events %v, want %v", got, want)
	}
	for _, e := range events {
		if !e.ValidFor(diagnostics.ServiceWorker) {
			t.Errorf("invalid worker event: %+v", e)
		}
	}
	if events[1].DurationMS == 0 {
		t.Errorf("the job outcome has no duration: %+v", events[1])
	}
}

func TestRunnerRecordsFailedJobsAndMissingHandlers(t *testing.T) {
	t.Run("a handler that fails", func(t *testing.T) {
		f, c := newFault(t, "demo.import")
		b := diagnostics.NewBuffer()
		started := make(chan struct{})
		release := make(chan struct{})
		_, stop := startRunner(t, c, Options{Diagnostics: b}, "demo.import", func(context.Context, *Job) (any, error) {
			close(started)
			<-release
			return nil, Permanent(errors.New("wrong password"))
		})
		select {
		case <-started:
		case <-time.After(10 * time.Second):
			t.Fatal("the handler never started")
		}
		close(release)
		if got := f.completion(t); got.Outcome != models.OutcomeFail {
			t.Fatalf("completion: %+v", got)
		}
		stop()

		want := []diagnostics.Code{diagnostics.CodeStopped, diagnostics.CodeJobFailed, diagnostics.CodeStarted}
		if got := runnerDiagnosticCodes(b); !slices.Equal(got, want) {
			t.Fatalf("runner events %v, want %v", got, want)
		}
		if e := b.Snapshot()[1]; e.DurationMS == 0 || !e.ValidFor(diagnostics.ServiceWorker) {
			t.Errorf("bad failed-job event: %+v", e)
		}
	})

	t.Run("a job without a handler", func(t *testing.T) {
		f, c := newFault(t, "demo.import")
		f.lease.Job.Kind = "other.kind"
		b := diagnostics.NewBuffer()
		_, stop := startRunner(t, c, Options{Diagnostics: b}, "demo.import", func(context.Context, *Job) (any, error) {
			t.Error("the handler must not run for another kind")
			return nil, nil
		})
		if got := f.completion(t); got.Outcome != models.OutcomeFail {
			t.Fatalf("completion: %+v", got)
		}
		stop()

		want := []diagnostics.Code{diagnostics.CodeStopped, diagnostics.CodeJobFailed, diagnostics.CodeStarted}
		if got := runnerDiagnosticCodes(b); !slices.Equal(got, want) {
			t.Fatalf("runner events %v, want %v", got, want)
		}
		if e := b.Snapshot()[1]; e.DurationMS == 0 || !e.ValidFor(diagnostics.ServiceWorker) {
			t.Errorf("bad failed-job event: %+v", e)
		}
	})
}

func TestRunnerDiagnosticsAreOptionalAndBoundJobDurations(t *testing.T) {
	r := New(nil, Options{})
	r.record(diagnostics.CodeStarted, 0)
	r.recordJob(time.Now().Add(-time.Millisecond), diagnostics.CodeJobSucceeded)

	b := diagnostics.NewBuffer()
	r = New(nil, Options{Diagnostics: b})
	r.recordJob(time.Now().Add(-time.Millisecond), diagnostics.CodeJobSucceeded)
	r.record(diagnostics.CodeJobFailed, diagnostics.Retention+time.Hour)

	events := b.Snapshot()
	if len(events) != 2 || events[0].Code != diagnostics.CodeJobFailed ||
		events[0].DurationMS != diagnostics.Retention.Milliseconds() ||
		events[1].Code != diagnostics.CodeJobSucceeded || events[1].DurationMS == 0 {
		t.Fatalf("events: %+v", events)
	}
	for _, e := range events {
		if !e.ValidFor(diagnostics.ServiceWorker) {
			t.Errorf("invalid worker event: %+v", e)
		}
	}
}

func TestRunnerDiagnosticsHandleConcurrentJobs(t *testing.T) {
	f, c := newFault(t, "demo.import")
	b := diagnostics.NewBuffer()
	r := New(c, Options{ID: "w1", Diagnostics: b})

	started := make(chan string, 2)
	release := make(chan struct{})
	r.Handle("demo.import", func(_ context.Context, j *Job) (any, error) {
		started <- j.ID
		<-release
		if j.ID == "ok" {
			return map[string]int{"n": 1}, nil
		}
		return nil, Permanent(errors.New("expected failure"))
	})

	lease := func(id string) *workerapi.Lease {
		return &workerapi.Lease{
			Job:            workerapi.Job{ID: id, Kind: "demo.import", UserID: 7, Attempt: 1, MaxAttempts: 3},
			Token:          "lease-token",
			TimeoutSeconds: 30,
			LeaseSeconds:   3,
		}
	}
	done := make(chan struct{}, 2)
	for _, id := range []string{"ok", "bad"} {
		go func(id string) {
			r.execute(context.Background(), lease(id))
			done <- struct{}{}
		}(id)
	}
	seen := map[string]bool{}
	for range 2 {
		select {
		case id := <-started:
			seen[id] = true
		case <-time.After(10 * time.Second):
			t.Fatal("the two jobs did not start together")
		}
	}
	if !seen["ok"] || !seen["bad"] {
		t.Fatalf("started jobs: %v", seen)
	}
	close(release)
	for range 2 {
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("a job did not finish")
		}
	}

	outcomes := map[string]int{}
	for range 2 {
		outcomes[f.completion(t).Outcome]++
	}
	if outcomes[models.OutcomeOK] != 1 || outcomes[models.OutcomeFail] != 1 {
		t.Fatalf("outcomes: %v", outcomes)
	}

	events := b.Snapshot()
	if len(events) != 2 {
		t.Fatalf("expected one event per job, got %+v", events)
	}
	counts := map[diagnostics.Code]int{}
	for _, e := range events {
		if !e.ValidFor(diagnostics.ServiceWorker) || e.DurationMS == 0 {
			t.Errorf("invalid job event: %+v", e)
		}
		counts[e.Code]++
	}
	if counts[diagnostics.CodeJobSucceeded] != 1 || counts[diagnostics.CodeJobFailed] != 1 {
		t.Fatalf("job events: %v", counts)
	}
}
