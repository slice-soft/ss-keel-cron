package cron

import (
	"fmt"
	"strings"
	"time"

	"github.com/slice-soft/ss-keel-core/contracts"
)

// Config configures the Scheduler. The keel tags map application.properties
// keys, so config.MustLoadConfig[cron.Config]() fills it.
type Config struct {
	// Enabled runs the jobs. When false, Add still validates them but Start
	// does nothing: set CRON_ENABLED=false on every replica but one so a job
	// does not run once per instance.
	Enabled bool `keel:"cron.enabled"`
	// Timezone is the IANA zone the expressions are evaluated in
	// ("America/Bogota"). Empty means UTC, so a deploy does not change when
	// jobs run depending on the host's zone.
	Timezone string `keel:"cron.timezone"`
	// Seconds switches to six-field expressions with a leading seconds field
	// ("*/10 * * * * *"). Descriptors such as "@every 30s" work either way.
	Seconds bool `keel:"cron.seconds"`
	// ShutdownTimeout caps how long Stop waits for running jobs before it
	// cancels their context. Core gives all shutdown hooks and the HTTP
	// server one shared deadline (10s), so waiting for all of it would leave
	// nothing for the hooks that run after this one. Default 5s.
	ShutdownTimeout time.Duration `keel:"cron.shutdown-timeout"`
	// DisableTracing turns off the OpenTelemetry span recorded for each run.
	DisableTracing bool `keel:"cron.disable-tracing"`

	// Logger receives run failures (Warn), skipped runs (Warn) and completed
	// runs (Debug). Optional.
	Logger contracts.Logger
	// OnError is called after a run fails or panics, for alerts. Optional.
	OnError func(job string, err error)
}

const defaultShutdownTimeout = 5 * time.Second

func (c Config) shutdownTimeout() time.Duration {
	if c.ShutdownTimeout <= 0 {
		return defaultShutdownTimeout
	}
	return c.ShutdownTimeout
}

func (c Config) location() (*time.Location, error) {
	tz := strings.TrimSpace(c.Timezone)
	if tz == "" {
		return time.UTC, nil
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, fmt.Errorf("ss-keel-cron: invalid cron.timezone %q: %w", tz, err)
	}
	return loc, nil
}
