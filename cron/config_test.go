package cron

import (
	"testing"
	"time"
)

func TestConfigLocation_DefaultsToUTC(t *testing.T) {
	loc, err := Config{}.location()
	if err != nil || loc != time.UTC {
		t.Fatalf("location() = %v, %v; want UTC", loc, err)
	}
}

func TestConfigLocation_LoadsIANAZone(t *testing.T) {
	loc, err := Config{Timezone: " America/Bogota "}.location()
	if err != nil || loc.String() != "America/Bogota" {
		t.Fatalf("location() = %v, %v", loc, err)
	}
}

func TestNew_RejectsUnknownTimezone(t *testing.T) {
	if _, err := New(Config{Timezone: "Mars/Olympus"}); err == nil {
		t.Fatal("expected an error for an unknown time zone")
	}
}

func TestConfigShutdownTimeout_Defaults(t *testing.T) {
	if got := (Config{}).shutdownTimeout(); got != 5*time.Second {
		t.Fatalf("default = %s", got)
	}
	if got := (Config{ShutdownTimeout: time.Second}).shutdownTimeout(); got != time.Second {
		t.Fatalf("configured = %s", got)
	}
}
