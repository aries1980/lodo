package config_test

import (
	"strings"
	"testing"

	"github.com/aries1980/lodo/internal/config"
)

func TestConfigErrorsRedactEndpointSecrets(t *testing.T) {
	t.Setenv(config.EnvKeepSyncURL, "")
	t.Setenv(config.EnvKeepAuthURL, "")
	const secret = "fake-config-endpoint-secret"
	tests := []struct {
		name string
		body string
		want string
	}{
		{
			name: "logseq userinfo",
			body: `
logseq:
  api_url: http://user:` + secret + `@logseq.example/api
scheduling: {granularity: 15m, window_days: 14, timezone: Europe/London}
calendar: {provider: google}
`,
			want: "logseq.api_url",
		},
		{
			name: "logseq remote http query",
			body: `
logseq:
  api_url: http://logseq.example/api?token=` + secret + `
scheduling: {granularity: 15m, window_days: 14, timezone: Europe/London}
calendar: {provider: google}
`,
			want: "logseq.api_url",
		},
		{
			name: "keep remote http query",
			body: `
keep:
  sync_url: http://sync.example/v1?token=` + secret + `
  sources:
    - {name: personal, backend: keep-personal}
scheduling: {granularity: 15m, window_days: 14, timezone: Europe/London}
calendar: {provider: google}
`,
			want: "keep.sync_url",
		},
		{
			name: "keep userinfo",
			body: `
keep:
  auth_url: http://user:` + secret + `@auth.example/auth
  sources:
    - {name: personal, backend: keep-personal}
scheduling: {granularity: 15m, window_days: 14, timezone: Europe/London}
calendar: {provider: google}
`,
			want: "keep.auth_url",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := config.Load(write(t, tt.body))
			if err == nil {
				t.Fatal("Load succeeded, want validation error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %q, want %q", err, tt.want)
			}
			if strings.Contains(err.Error(), secret) {
				t.Fatalf("error leaked endpoint secret: %q", err)
			}
		})
	}
}
