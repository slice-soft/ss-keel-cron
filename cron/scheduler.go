// Package cron runs scheduled jobs with cron expressions. Scheduler
// implements contracts.Scheduler, so core.App starts it in Listen and stops
// it on shutdown:
//
//	scheduler, err := cron.New(cron.Config{Enabled: true, Logger: log})
//	scheduler.Add(contracts.Job{Name: "cleanup", Schedule: "0 * * * *", Handler: cleanup})
//	app.RegisterScheduler(scheduler)
package cron

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	robfig "github.com/robfig/cron/v3"
	"github.com/slice-soft/ss-keel-core/contracts"
)

// ErrJobNotFound is returned by Run for a name that was never added.
var ErrJobNotFound = errors.New("ss-keel-cron: job not found")

// ErrJobRunning is returned by Run when the job is already running.
var ErrJobRunning = errors.New("ss-keel-cron: job is already running")

// Scheduler runs contracts.Job values on their cron schedule.
//
//   - A run that is still going when the next one is due is skipped, never
//     stacked.
//   - A panic in a handler is recovered and reported as a failed run.
//   - Stop waits for running jobs until its context ends, then cancels the
//     context the handlers received.
type Scheduler struct {
	cfg    Config
	cron   *robfig.Cron
	parser robfig.Parser
	events chan contracts.PanelEvent

	// ctx is the parent of every run's context; cancel aborts running jobs
	// when Stop's deadline passes.
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	jobs    map[string]*entry
	started bool
	stopped bool
}

type entry struct {
	job      contracts.Job
	id       robfig.EntryID
	running  bool
	runs     int
	failures int
	skipped  int
	lastRun  time.Time
	lastDur  time.Duration
	lastErr  string
}

// JobInfo is a snapshot of one job, for status pages and tests.
type JobInfo struct {
	Name         string
	Schedule     string
	Next         time.Time // zero before Start or when disabled
	Running      bool
	Runs         int
	Failures     int
	Skipped      int
	LastRun      time.Time
	LastDuration time.Duration
	LastError    string
}

// New creates a Scheduler. It fails only on an unknown Config.Timezone.
func New(cfg Config) (*Scheduler, error) {
	loc, err := cfg.location()
	if err != nil {
		return nil, err
	}
	fields := robfig.Minute | robfig.Hour | robfig.Dom | robfig.Month | robfig.Dow | robfig.Descriptor
	if cfg.Seconds {
		fields |= robfig.Second
	}
	parser := robfig.NewParser(fields)
	ctx, cancel := context.WithCancel(context.Background())
	return &Scheduler{
		cfg:    cfg,
		cron:   robfig.New(robfig.WithLocation(loc), robfig.WithParser(parser)),
		parser: parser,
		events: make(chan contracts.PanelEvent, 256),
		ctx:    ctx,
		cancel: cancel,
		jobs:   map[string]*entry{},
	}, nil
}

// Add registers a job. It returns an error for an empty or repeated name, a
// nil handler or an invalid expression. Jobs added after Start are scheduled
// right away.
func (s *Scheduler) Add(job contracts.Job) error {
	job.Name = strings.TrimSpace(job.Name)
	if job.Name == "" {
		return errors.New("ss-keel-cron: job name is required")
	}
	if job.Handler == nil {
		return fmt.Errorf("ss-keel-cron: job %q has no handler", job.Name)
	}
	sched, err := s.parser.Parse(strings.TrimSpace(job.Schedule))
	if err != nil {
		return fmt.Errorf("ss-keel-cron: job %q: invalid schedule %q: %w", job.Name, job.Schedule, err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, dup := s.jobs[job.Name]; dup {
		return fmt.Errorf("ss-keel-cron: job %q is already registered", job.Name)
	}
	e := &entry{job: job}
	e.id = s.cron.Schedule(sched, robfig.FuncJob(func() { s.scheduled(job.Name) }))
	s.jobs[job.Name] = e
	return nil
}

// Start begins running jobs on their schedule. It does nothing when
// Config.Enabled is false, after Stop, or when already started.
func (s *Scheduler) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started || s.stopped {
		return
	}
	if !s.cfg.Enabled {
		s.logInfo("cron disabled (cron.enabled=false): %d job(s) will not run", len(s.jobs))
		return
	}
	s.started = true
	s.cron.Start()
	s.logInfo("cron started: %d job(s)", len(s.jobs))
}

// Stop stops scheduling new runs and waits for the running ones, up to
// Config.ShutdownTimeout or until ctx ends, whichever comes first. Then it
// cancels their context and gives them a second to return. Safe to call more
// than once.
func (s *Scheduler) Stop(ctx context.Context) {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.stopped = true
	s.mu.Unlock()

	done := s.cron.Stop().Done()
	limit := time.NewTimer(s.cfg.shutdownTimeout())
	defer limit.Stop()
	select {
	case <-done:
		s.cancel()
		return
	case <-ctx.Done():
	case <-limit.C:
	}
	s.logWarn("cron: shutdown timeout reached, cancelling running jobs")
	s.cancel()
	select {
	case <-done:
	case <-time.After(cancelGrace):
	}
}

// cancelGrace is how long Stop waits for handlers to return once their
// context is cancelled, so their failure is recorded before the process exits.
var cancelGrace = time.Second

// Run runs the named job now, in the caller's goroutine, with the same
// tracing, recovery and bookkeeping as a scheduled run. It returns the
// handler's error, ErrJobNotFound or ErrJobRunning.
func (s *Scheduler) Run(ctx context.Context, name string) error {
	return s.run(ctx, name, "manual")
}

// Jobs returns a snapshot of every job, sorted by name.
func (s *Scheduler) Jobs() []JobInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]JobInfo, 0, len(s.jobs))
	for _, e := range s.jobs {
		info := JobInfo{
			Name:         e.job.Name,
			Schedule:     e.job.Schedule,
			Running:      e.running,
			Runs:         e.runs,
			Failures:     e.failures,
			Skipped:      e.skipped,
			LastRun:      e.lastRun,
			LastDuration: e.lastDur,
			LastError:    e.lastErr,
		}
		if s.started && !s.stopped {
			info.Next = s.cron.Entry(e.id).Next
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (s *Scheduler) scheduled(name string) {
	err := s.run(s.ctx, name, "schedule")
	if errors.Is(err, ErrJobRunning) {
		s.mu.Lock()
		s.jobs[name].skipped++
		s.mu.Unlock()
		s.logWarn("cron: job %s skipped, the previous run is still going", name)
		s.emit("skipped", "warn", map[string]any{"job": name})
	}
}

func (s *Scheduler) run(parent context.Context, name, trigger string) (err error) {
	s.mu.Lock()
	e, ok := s.jobs[name]
	if !ok {
		s.mu.Unlock()
		return ErrJobNotFound
	}
	if e.running {
		s.mu.Unlock()
		return ErrJobRunning
	}
	e.running = true
	job := e.job
	s.mu.Unlock()

	ctx, finishSpan := s.startSpan(parent, job, trigger)
	start := time.Now()
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
		dur := time.Since(start)
		finishSpan(err)

		s.mu.Lock()
		e.running = false
		e.runs++
		e.lastRun = start
		e.lastDur = dur
		e.lastErr = ""
		if err != nil {
			e.failures++
			e.lastErr = err.Error()
		}
		s.mu.Unlock()

		detail := map[string]any{"job": name, "trigger": trigger, "duration_ms": dur.Milliseconds()}
		if err != nil {
			detail["error"] = err.Error()
			s.emit("run", "error", detail)
			s.logWarn("cron: job %s failed after %s: %v", name, dur.Round(time.Millisecond), err)
			if s.cfg.OnError != nil {
				s.cfg.OnError(name, err)
			}
			return
		}
		s.emit("run", "info", detail)
		s.logDebug("cron: job %s done in %s", name, dur.Round(time.Millisecond))
	}()
	return job.Handler(ctx)
}

func (s *Scheduler) emit(label, level string, detail map[string]any) {
	select {
	case s.events <- contracts.PanelEvent{Timestamp: time.Now(), AddonID: "cron", Label: label, Level: level, Detail: detail}:
	default:
	}
}

func (s *Scheduler) logInfo(format string, args ...any) {
	if s.cfg.Logger != nil {
		s.cfg.Logger.Info(format, args...)
	}
}

func (s *Scheduler) logWarn(format string, args ...any) {
	if s.cfg.Logger != nil {
		s.cfg.Logger.Warn(format, args...)
	}
}

func (s *Scheduler) logDebug(format string, args ...any) {
	if s.cfg.Logger != nil {
		s.cfg.Logger.Debug(format, args...)
	}
}
