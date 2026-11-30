package cron

import "github.com/slice-soft/ss-keel-core/contracts"

// Compile-time assertions.
var (
	_ contracts.Scheduler    = (*Scheduler)(nil)
	_ contracts.Addon        = (*Scheduler)(nil)
	_ contracts.Debuggable   = (*Scheduler)(nil)
	_ contracts.Manifestable = (*Scheduler)(nil)
)

// ID implements contracts.Addon.
func (s *Scheduler) ID() string { return "cron" }

// PanelID implements contracts.Debuggable.
func (s *Scheduler) PanelID() string { return "cron" }

// PanelLabel implements contracts.Debuggable.
func (s *Scheduler) PanelLabel() string { return "Jobs (cron)" }

// PanelEvents implements contracts.Debuggable: one event per run, failed run
// and skipped run.
func (s *Scheduler) PanelEvents() <-chan contracts.PanelEvent { return s.events }

// Manifest implements contracts.Manifestable.
func (s *Scheduler) Manifest() contracts.AddonManifest {
	return contracts.AddonManifest{
		ID:           "cron",
		Version:      "1.0.0",
		Capabilities: []string{"scheduler"},
		EnvVars: []contracts.EnvVar{
			{Key: "CRON_ENABLED", ConfigKey: "cron.enabled", Description: "Run scheduled jobs on this instance", Default: "true", Source: "cron"},
			{Key: "CRON_TIMEZONE", ConfigKey: "cron.timezone", Description: "IANA time zone for cron expressions (empty: UTC)", Source: "cron"},
		},
	}
}

// RegisterWithPanel registers the scheduler with the DevPanel registry so its
// runs appear in the Addons tab.
func (s *Scheduler) RegisterWithPanel(r contracts.PanelRegistry) {
	r.RegisterAddon(s)
}
