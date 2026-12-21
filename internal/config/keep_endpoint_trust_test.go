package config_test

import (
	"strings"
	"testing"

	"github.com/aries1980/lodo/internal/config"
)

func keepOnlyConfig(extra string) string {
	return `
keep:
` + extra + `
  sources:
    - name: personal
      backend: keep-personal
scheduling:
  granularity: 15m
  window_days: 14
  timezone: Europe/London
calendar:
  provider: google
`
}

func TestKeepEnvOverridesValidated(t *testing.T) {
	t.Setenv(config.EnvKeepSyncURL, "")
	t.Setenv(config.EnvKeepAuthURL, "")

	base := keepOnlyConfig("  sync_url: https://file-sync.example\n  auth_url: https://file-auth.example\n")

	t.Run("valid env overrides win and normalize", func(t *testing.T) {
		t.Setenv(config.EnvKeepSyncURL, " https://env-sync.example/base ")
		t.Setenv(config.EnvKeepAuthURL, " http://127.0.0.1:18080/auth ")
		cfg, err := config.Load(write(t, base))
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.Keep.SyncURL != "https://env-sync.example/base" {
			t.Fatalf("SyncURL = %q, want env value", cfg.Keep.SyncURL)
		}
		if cfg.Keep.AuthURL != "http://127.0.0.1:18080/auth" {
			t.Fatalf("AuthURL = %q, want env value", cfg.Keep.AuthURL)
		}
	})

	cases := []struct {
		name   string
		env    string
		value  string
		field  string
		wantIn string
	}{
		{"bad sync env relative", config.EnvKeepSyncURL, "sync.example/no-scheme", "keep.sync_url", "absolute"},
		{"bad sync env remote http", config.EnvKeepSyncURL, "http://sync.example", "keep.sync_url", "https"},
		{"bad auth env relative", config.EnvKeepAuthURL, "auth.example/no-scheme", "keep.auth_url", "absolute"},
		{"bad auth env remote http", config.EnvKeepAuthURL, "http://auth.example/auth", "keep.auth_url", "https"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(tc.env, tc.value)
			_, err := config.Load(write(t, base))
			if err == nil {
				t.Fatal("Load succeeded, want validation error")
			}
			if !strings.Contains(err.Error(), tc.field) || !strings.Contains(err.Error(), tc.wantIn) {
				t.Fatalf("error %q: want %q mentioning %q", err, tc.field, tc.wantIn)
			}
		})
	}
}

func TestKeepFileRemoteHTTPRejected(t *testing.T) {
	t.Setenv(config.EnvKeepSyncURL, "")
	t.Setenv(config.EnvKeepAuthURL, "")
	for _, tc := range []struct {
		name  string
		extra string
		field string
	}{
		{"sync", "  sync_url: http://sync.example\n", "keep.sync_url"},
		{"auth", "  auth_url: http://auth.example/auth\n", "keep.auth_url"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := config.Load(write(t, keepOnlyConfig(tc.extra)))
			if err == nil || !strings.Contains(err.Error(), tc.field) || !strings.Contains(err.Error(), "https") {
				t.Fatalf("error = %v, want %s https refusal", err, tc.field)
			}
		})
	}
}

func TestKeepTrustedOriginsFileAndEnv(t *testing.T) {
	path := credTestPath(t)
	writeCreds(t, path, 0o600, `{"keep":{"trusted_origins":["https://proxy.example/"],"sources":{"personal":{"token":"tok","email":"me@gmail.com"}}}}`)

	file, err := config.ReadFileCredentials(path)
	if err != nil {
		t.Fatalf("ReadFileCredentials: %v", err)
	}
	origins, err := file.KeepTrustedOrigins()
	if err != nil {
		t.Fatalf("KeepTrustedOrigins: %v", err)
	}
	if len(origins) != 1 || origins[0] != "https://proxy.example" {
		t.Fatalf("file origins = %#v, want normalized https://proxy.example", origins)
	}

	t.Setenv("LODO_KEEP_TRUSTED_ORIGINS", " http://127.0.0.1:9876 , https://other.example ")
	env, err := config.ReadCredentials(path)
	if err != nil {
		t.Fatalf("ReadCredentials: %v", err)
	}
	origins, err = env.KeepTrustedOrigins()
	if err != nil {
		t.Fatalf("KeepTrustedOrigins env: %v", err)
	}
	if len(origins) != 2 || origins[0] != "http://127.0.0.1:9876" || origins[1] != "https://other.example" {
		t.Fatalf("env origins = %#v, want env override list", origins)
	}

	t.Setenv("LODO_KEEP_TRUSTED_ORIGINS", "not-an-origin")
	bad, err := config.ReadCredentials(path)
	if err != nil {
		t.Fatalf("ReadCredentials bad trust: %v", err)
	}
	if _, err := bad.KeepTrustedOrigins(); err == nil {
		t.Fatal("KeepTrustedOrigins accepted a non-origin")
	}
}
