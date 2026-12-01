package cli

import (
	"bytes"
	"context"
	"testing"

	"github.com/aries1980/lodo/internal/config"
)

func TestAuthKeepStoresPerSourceToken(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)

	oldExchange, oldVerify := keepExchangeToken, keepVerifyMasterToken
	defer func() {
		keepExchangeToken = oldExchange
		keepVerifyMasterToken = oldVerify
	}()
	keepExchangeToken = func(context.Context, string, string, string) (string, error) {
		return "master-token", nil
	}
	keepVerifyMasterToken = func(context.Context, string, string, string) error { return nil }

	var out bytes.Buffer
	opts := &options{out: &out, errOut: &out}
	if err := runAuthKeep(context.Background(), opts, "personal", "me@gmail.com", "", "oauth-cookie"); err != nil {
		t.Fatalf("runAuthKeep: %v", err)
	}

	path, err := config.DefaultCredentialsPath()
	if err != nil {
		t.Fatal(err)
	}
	creds, err := config.ReadFileCredentials(path)
	if err != nil {
		t.Fatal(err)
	}
	got := creds.Keep.Sources["personal"]
	if got.Token != "master-token" || got.Email != "me@gmail.com" {
		t.Fatalf("stored source = %+v", got)
	}
}

func TestNormalizeOAuthToken(t *testing.T) {
	cases := map[string]string{
		"oauth2_4/abc-def":                                    "oauth2_4/abc-def",
		"oauth_token=oauth2_4/abc-def":                        "oauth2_4/abc-def",
		"Cookie: SID=1; oauth_token=oauth2_4/abc-def; HSID=2": "oauth2_4/abc-def",
		`"oauth2_4/abc-def"`:                                  "oauth2_4/abc-def",
		"":                                                    "",
	}
	for in, want := range cases {
		if got := normalizeOAuthToken(in); got != want {
			t.Errorf("normalizeOAuthToken(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAuthKeepMasterTokenSkipsExchange(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)

	oldExchange, oldVerify := keepExchangeToken, keepVerifyMasterToken
	defer func() {
		keepExchangeToken = oldExchange
		keepVerifyMasterToken = oldVerify
	}()
	exchanged := false
	keepExchangeToken = func(context.Context, string, string, string) (string, error) {
		exchanged = true
		return "", nil
	}
	keepVerifyMasterToken = func(context.Context, string, string, string) error { return nil }

	opts := &options{out: &bytes.Buffer{}, errOut: &bytes.Buffer{}}
	if err := runAuthKeep(context.Background(), opts, "personal", "me@gmail.com", "master-token", ""); err != nil {
		t.Fatalf("runAuthKeep: %v", err)
	}
	if exchanged {
		t.Fatal("master-token path must not exchange an oauth_token")
	}
}
