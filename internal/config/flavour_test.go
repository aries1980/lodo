package config_test

import (
	"testing"

	"github.com/aries1980/lodo/internal/config"
)

func TestFlavourDefaultsToAuto(t *testing.T) {
	cfg, err := config.Load(write(t, valid))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Logseq.Flavour != config.FlavourAuto {
		t.Fatalf("Flavour = %q, want auto", cfg.Logseq.Flavour)
	}
	if got := cfg.Logseq.FlavourForGraph(""); got != config.FlavourAuto {
		t.Fatalf("FlavourForGraph = %q, want auto", got)
	}
}

func TestFlavourValidation(t *testing.T) {
	body := `
logseq:
  api_url: http://127.0.0.1:12315/api
  flavour: stonetablets
scheduling: {granularity: 15m, window_days: 14, timezone: Europe/London}
calendar: {provider: google}
`
	if _, err := config.Load(write(t, body)); err == nil {
		t.Fatal("Load accepted an unknown flavour")
	}
	body = `
logseq:
  graphs:
    - {name: work, api_url: http://127.0.0.1:12315/api, flavour: bogus}
scheduling: {granularity: 15m, window_days: 14, timezone: Europe/London}
calendar: {provider: google}
`
	if _, err := config.Load(write(t, body)); err == nil {
		t.Fatal("Load accepted an unknown per-graph flavour")
	}
}

func TestFlavourPerGraphOverride(t *testing.T) {
	body := `
logseq:
  flavour: file
  graphs:
    - {name: work, api_url: http://127.0.0.1:12315/api, flavour: db}
    - {name: family, api_url: http://127.0.0.1:12316/api}
scheduling: {granularity: 15m, window_days: 14, timezone: Europe/London}
calendar: {provider: google}
`
	cfg, err := config.Load(write(t, body))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := cfg.Logseq.FlavourForGraph("work"); got != config.FlavourDB {
		t.Fatalf("work flavour = %q, want db", got)
	}
	if got := cfg.Logseq.FlavourForGraph("FAMILY"); got != config.FlavourFile {
		t.Fatalf("family flavour = %q, want the global file", got)
	}
}
