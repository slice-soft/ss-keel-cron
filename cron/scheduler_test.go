package cron

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slice-soft/ss-keel-core/contracts"
)

type testLogger struct {
	mu    sync.Mutex
	lines []string
}

func (l *testLogger) add(level, format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, level+" "+fmt.Sprintf(format, args...))
}
func (l *testLogger) Info(format string, args ...any)  { l.add("INFO", format, args...) }
func (l *testLogger) Warn(format string, args ...any)  { l.add("WARN", format, args...) }
func (l *testLogger) Error(format string, args ...any) { l.add("ERROR", format, args...) }
func (l *testLogger) Debug(format string, args ...any) { l.add("DEBUG", format, args...) }

func (l *testLogger) contains(s string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, line := range l.lines {
		if strings.Contains(line, s) {
			return true
		}
	}
	return false
}

func newTestScheduler(t *testing.T, cfg Config) *Scheduler {
	t.Helper()
	s, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		s.Stop(ctx)
	})
	return s
}

func noop(context.Context) error { return nil }

func TestAdd_Validates(t *testing.T) {
	s := newTestScheduler(t, Config{})
	cases := []struct {
		name string
		job  contracts.Job
		want string
	}{
		{"empty name", contracts.Job{Name: " ", Schedule: "* * * * *", Handler: noop}, "name is required"},
		{"nil handler", contracts.Job{Name: "a", Schedule: "* * * * *"}, "no handler"},
		{"bad expression", contracts.Job{Name: "a", Schedule: "61 * * * *", Handler: noop}, "invalid schedule"},
		{"seconds field without cron.seconds", contracts.Job{Name: "a", Schedule: "*/5 * * * * *", Handler: noop}, "invalid schedule"},
	}
	for _, c := range cases {
		if err := s.Add(c.job); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Add() = %v, want an error containing %q", c.name, err, c.want)
		}
	}
	if err := s.Add(contracts.Job{Name: "a", Schedule: "@every 1h", Handler: noop}); err != nil {
		t.Fatalf("descriptor: %v", err)
	}
	if err := s.Add(contracts.Job{Name: "a", Schedule: "0 * * * *", Handler: noop}); err == nil {
		t.Fatal("expected an error for a repeated name")
	}
}

func TestAdd_AcceptsSecondsWhenConfigured(t *testing.T) {
	s := newTestScheduler(t, Config{Seconds: true})
	if err := s.Add(contracts.Job{Name: "a", Schedule: "*/5 * * * * *", Handler: noop}); err != nil {
		t.Fatalf("Add: %v", err)
	}
}

func TestRun_RecordsSuccessAndFailure(t *testing.T) {
	var failed []string
	log := &testLogger{}
	s := newTestScheduler(t, Config{Logger: log, OnError: func(job string, err error) { failed = append(failed, job+": "+err.Error()) }})
	boom := errors.New("boom")
	_ = s.Add(contracts.Job{Name: "ok", Schedule: "@hourly", Handler: noop})
	_ = s.Add(contracts.Job{Name: "bad", Schedule: "@hourly", Handler: func(context.Context) error { return boom }})

	if err := s.Run(context.Background(), "ok"); err != nil {
		t.Fatalf("Run(ok) = %v", err)
	}
	if err := s.Run(context.Background(), "bad"); !errors.Is(err, boom) {
		t.Fatalf("Run(bad) = %v, want boom", err)
	}
	if err := s.Run(context.Background(), "missing"); !errors.Is(err, ErrJobNotFound) {
		t.Fatalf("Run(missing) = %v", err)
	}

	jobs := s.Jobs()
	if len(jobs) != 2 || jobs[0].Name != "bad" || jobs[1].Name != "ok" {
		t.Fatalf("Jobs() = %+v", jobs)
	}
	if jobs[0].Runs != 1 || jobs[0].Failures != 1 || jobs[0].LastError != "boom" {
		t.Fatalf("bad job stats: %+v", jobs[0])
	}
	if jobs[1].Runs != 1 || jobs[1].Failures != 0 || jobs[1].LastRun.IsZero() {
		t.Fatalf("ok job stats: %+v", jobs[1])
	}
	if len(failed) != 1 || failed[0] != "bad: boom" {
		t.Fatalf("OnError calls: %v", failed)
	}
	if !log.contains("WARN cron: job bad failed") || log.contains("ERROR") {
		t.Fatalf("a failed run must log Warn, never Error (Error exits): %v", log.lines)
	}

	levels := map[string]int{}
	for len(s.events) > 0 {
		e := <-s.events
		if e.AddonID != "cron" || e.Label != "run" {
			t.Fatalf("unexpected event %+v", e)
		}
		levels[e.Level]++
	}
	if levels["info"] != 1 || levels["error"] != 1 {
		t.Fatalf("panel events by level: %v", levels)
	}
}

func TestRun_RecoversPanic(t *testing.T) {
	s := newTestScheduler(t, Config{})
	_ = s.Add(contracts.Job{Name: "p", Schedule: "@hourly", Handler: func(context.Context) error {
		var m map[string]int
		m["x"] = 1
		return nil
	}})
	err := s.Run(context.Background(), "p")
	if err == nil || !strings.Contains(err.Error(), "panic") {
		t.Fatalf("Run() = %v, want a panic error", err)
	}
	if got := s.Jobs()[0]; got.Running || got.Failures != 1 {
		t.Fatalf("after a panic: %+v", got)
	}
}

func TestOverlappingRunIsSkipped(t *testing.T) {
	log := &testLogger{}
	s := newTestScheduler(t, Config{Logger: log})
	release := make(chan struct{})
	started := make(chan struct{})
	_ = s.Add(contracts.Job{Name: "slow", Schedule: "@hourly", Handler: func(context.Context) error {
		close(started)
		<-release
		return nil
	}})
	go func() { _ = s.Run(context.Background(), "slow") }()
	<-started

	if err := s.Run(context.Background(), "slow"); !errors.Is(err, ErrJobRunning) {
		t.Fatalf("second Run() = %v, want ErrJobRunning", err)
	}
	s.scheduled("slow") // the schedule firing while the job runs
	close(release)

	deadline := time.Now().Add(time.Second)
	for s.Jobs()[0].Running && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	got := s.Jobs()[0]
	if got.Runs != 1 || got.Skipped != 1 {
		t.Fatalf("runs=%d skipped=%d, want 1 and 1", got.Runs, got.Skipped)
	}
	if !log.contains("skipped") {
		t.Fatal("a skipped run must be logged")
	}
}

func TestStart_RunsJobsOnSchedule(t *testing.T) {
	s := newTestScheduler(t, Config{Enabled: true, Seconds: true})
	var runs atomic.Int32
	_ = s.Add(contracts.Job{Name: "tick", Schedule: "* * * * * *", Handler: func(context.Context) error {
		runs.Add(1)
		return nil
	}})
	s.Start()
	s.Start() // idempotent

	if next := s.Jobs()[0].Next; next.IsZero() {
		t.Fatal("Jobs() reports no next run after Start")
	}
	deadline := time.Now().Add(3 * time.Second)
	for runs.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if runs.Load() == 0 {
		t.Fatal("the job never ran")
	}
}

func TestAdd_AfterStartIsScheduled(t *testing.T) {
	s := newTestScheduler(t, Config{Enabled: true, Seconds: true})
	s.Start()
	ran := make(chan struct{}, 1)
	_ = s.Add(contracts.Job{Name: "late", Schedule: "* * * * * *", Handler: func(context.Context) error {
		select {
		case ran <- struct{}{}:
		default:
		}
		return nil
	}})
	select {
	case <-ran:
	case <-time.After(3 * time.Second):
		t.Fatal("a job added after Start never ran")
	}
}

func TestStart_DisabledRunsNothing(t *testing.T) {
	log := &testLogger{}
	s := newTestScheduler(t, Config{Enabled: false, Seconds: true, Logger: log})
	var runs atomic.Int32
	_ = s.Add(contracts.Job{Name: "tick", Schedule: "* * * * * *", Handler: func(context.Context) error {
		runs.Add(1)
		return nil
	}})
	s.Start()
	time.Sleep(1300 * time.Millisecond)
	if runs.Load() != 0 {
		t.Fatalf("disabled scheduler ran the job %d times", runs.Load())
	}
	if !log.contains("cron disabled") {
		t.Fatal("Start must say the jobs will not run")
	}
	if !s.Jobs()[0].Next.IsZero() {
		t.Fatal("a disabled scheduler reports a next run")
	}
}

func TestStop_WaitsForRunningJob(t *testing.T) {
	s := newTestScheduler(t, Config{Enabled: true, Seconds: true})
	started := make(chan struct{})
	var finished atomic.Bool
	var once sync.Once
	_ = s.Add(contracts.Job{Name: "work", Schedule: "* * * * * *", Handler: func(ctx context.Context) error {
		once.Do(func() { close(started) })
		time.Sleep(200 * time.Millisecond)
		finished.Store(ctx.Err() == nil)
		return nil
	}})
	s.Start()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("job never started")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	s.Stop(ctx)
	if !finished.Load() {
		t.Fatal("Stop returned before the running job finished, or cancelled it early")
	}
	s.Stop(ctx) // idempotent
}

func TestStop_CancelsJobsPastTheDeadline(t *testing.T) {
	s := newTestScheduler(t, Config{Enabled: true, Seconds: true})
	started := make(chan struct{})
	cancelled := make(chan struct{})
	var once sync.Once
	_ = s.Add(contracts.Job{Name: "stuck", Schedule: "* * * * * *", Handler: func(ctx context.Context) error {
		once.Do(func() { close(started) })
		<-ctx.Done()
		close(cancelled)
		return ctx.Err()
	}})
	s.Start()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("job never started")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	begin := time.Now()
	s.Stop(ctx)
	if time.Since(begin) > time.Second {
		t.Fatal("Stop did not return at its deadline")
	}
	select {
	case <-cancelled:
	default:
		t.Fatal("Stop returned before the cancelled job returned")
	}
	if got := s.Jobs()[0]; got.Failures != 1 || !strings.Contains(got.LastError, "context canceled") {
		t.Fatalf("the cancelled run was not recorded: %+v", got)
	}
}

func TestStop_ShutdownTimeoutCapsTheWait(t *testing.T) {
	s := newTestScheduler(t, Config{Enabled: true, Seconds: true, ShutdownTimeout: 100 * time.Millisecond})
	started := make(chan struct{})
	var once sync.Once
	_ = s.Add(contracts.Job{Name: "stuck", Schedule: "* * * * * *", Handler: func(ctx context.Context) error {
		once.Do(func() { close(started) })
		<-ctx.Done()
		return ctx.Err()
	}})
	s.Start()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("job never started")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	begin := time.Now()
	s.Stop(ctx)
	if took := time.Since(begin); took > time.Second {
		t.Fatalf("Stop took %s with a 100ms shutdown timeout and a 10s context", took)
	}
}

func TestStart_AfterStopDoesNothing(t *testing.T) {
	s := newTestScheduler(t, Config{Enabled: true})
	s.Stop(context.Background())
	s.Start()
	if s.started {
		t.Fatal("Start after Stop restarted the scheduler")
	}
}
