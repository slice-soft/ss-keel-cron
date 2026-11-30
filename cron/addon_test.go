package cron

import (
	"testing"

	"github.com/slice-soft/ss-keel-core/contracts"
)

type registry struct{ got []contracts.Debuggable }

func (r *registry) RegisterAddon(d contracts.Debuggable) { r.got = append(r.got, d) }

func TestAddonIdentity(t *testing.T) {
	s := newTestScheduler(t, Config{})
	if s.ID() != "cron" || s.PanelID() != "cron" || s.PanelLabel() == "" || s.PanelEvents() == nil {
		t.Fatal("addon identity is incomplete")
	}
	m := s.Manifest()
	if m.ID != "cron" || len(m.Capabilities) != 1 || m.Capabilities[0] != "scheduler" || len(m.EnvVars) != 2 {
		t.Fatalf("manifest = %+v", m)
	}
	r := &registry{}
	s.RegisterWithPanel(r)
	if len(r.got) != 1 || r.got[0] != s {
		t.Fatal("RegisterWithPanel did not register the scheduler")
	}
}
