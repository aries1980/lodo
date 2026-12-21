package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func openTokenPromptPTY(t *testing.T) (master, slave *os.File) {
	t.Helper()
	mfd, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatalf("open /dev/ptmx: %v", err)
	}
	master = os.NewFile(uintptr(mfd), "/dev/ptmx")
	t.Cleanup(func() { _ = master.Close() })
	if err := unix.IoctlSetPointerInt(mfd, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatalf("unlock pty: %v", err)
	}
	n, err := unix.IoctlGetInt(mfd, unix.TIOCGPTN)
	if err != nil {
		t.Fatalf("pty number: %v", err)
	}
	slavePath := fmt.Sprintf("/dev/pts/%d", n)
	sfd, err := unix.Open(slavePath, unix.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatalf("open %s: %v", slavePath, err)
	}
	slave = os.NewFile(uintptr(sfd), slavePath)
	t.Cleanup(func() { _ = slave.Close() })
	return master, slave
}

func TestPromptOAuthTokenTTYHidesInput(t *testing.T) {
	master, slave := openTokenPromptPTY(t)
	old := stdin
	stdin = func() io.Reader { return slave }
	t.Cleanup(func() { stdin = old })

	const cookie = "fake-tty-oauth-cookie-secret"
	var out bytes.Buffer
	result := make(chan string, 1)
	go func() {
		result <- promptOAuthToken(&options{out: &out}, "personal", "me@gmail.com")
	}()

	deadline := time.Now().Add(2 * time.Second)
	for {
		tio, err := unix.IoctlGetTermios(int(slave.Fd()), unix.TCGETS)
		if err == nil && tio.Lflag&unix.ECHO == 0 {
			break
		}
		if time.Now().After(deadline) {
			_, _ = master.WriteString("oauth_token=" + cookie + "\n")
			t.Fatal("secret prompt did not disable terminal echo")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := master.WriteString("oauth_token=" + cookie + "\n"); err != nil {
		t.Fatalf("write pty input: %v", err)
	}
	var got string
	select {
	case got = <-result:
	case <-time.After(2 * time.Second):
		t.Fatal("secret prompt did not finish after input")
	}
	if got != cookie {
		t.Fatalf("prompt token = %q, want %q", got, cookie)
	}
	if strings.Contains(out.String(), cookie) {
		t.Fatalf("prompt output leaked the cookie: %q", out.String())
	}
	if err := unix.SetNonblock(int(master.Fd()), true); err != nil {
		t.Fatalf("set master nonblocking: %v", err)
	}
	buf := make([]byte, 4096)
	n, err := master.Read(buf)
	if err == nil && n > 0 {
		t.Fatalf("terminal echoed typed secret: %q", string(buf[:n]))
	}
	if err != nil && !errors.Is(err, syscall.EAGAIN) && !errors.Is(err, syscall.EWOULDBLOCK) {
		t.Fatalf("read pty echo: %v", err)
	}
}

func TestPromptOAuthTokenPipedInput(t *testing.T) {
	old := stdin
	stdin = func() io.Reader {
		return strings.NewReader("Cookie: SID=1; oauth_token=fake-piped-cookie; HSID=2\n")
	}
	t.Cleanup(func() { stdin = old })

	var out bytes.Buffer
	got := promptOAuthToken(&options{out: &out}, "personal", "me@gmail.com")
	if got != "fake-piped-cookie" {
		t.Fatalf("piped prompt token = %q, want fake-piped-cookie", got)
	}
	if !strings.Contains(out.String(), "Paste oauth_token:") {
		t.Fatalf("prompt missing instruction: %q", out.String())
	}
	if strings.Contains(out.String(), "fake-piped-cookie") {
		t.Fatalf("piped prompt echoed the cookie: %q", out.String())
	}
}

func TestCLIErrorsAndJSONLRedactSecretsBodiesAndEndpoints(t *testing.T) {
	const bodySecret = "fake-private-logseq-body"
	const tokenSecret = "fake-private-logseq-token"
	srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":"`+bodySecret+`"}`)
	}))
	srv.Start()

	dir := t.TempDir()
	conf, err := writeConfig(t, dir, srv.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writeCredentials(t, dir, `{"logseq":{"token":"`+tokenSecret+`"}}`); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name string
		args []string
		json bool
	}{
		{name: "text", args: []string{"check"}},
		{name: "jsonl", args: []string{"--log-format=json", "check"}, json: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out, errOut := runCLI(t, conf, tc.args...)
			if code == 0 {
				t.Fatalf("check succeeded against an erroring graph: out=%q stderr=%q", out, errOut)
			}
			all := out + errOut
			for _, bad := range []string{bodySecret, tokenSecret, srv.URL} {
				if strings.Contains(all, bad) {
					t.Fatalf("output leaked %q: out=%q stderr=%q", bad, out, errOut)
				}
			}
			if tc.json {
				for _, line := range strings.Split(strings.TrimSpace(errOut), "\n") {
					if line == "" {
						continue
					}
					var record map[string]any
					if err := json.Unmarshal([]byte(line), &record); err != nil {
						t.Fatalf("stderr line is not JSONL: %v: %q", err, line)
					}
				}
				if !strings.Contains(errOut, `"event":"logseq.retry"`) {
					t.Fatalf("stderr missing retry JSONL record: %q", errOut)
				}
			}
		})
	}
}

func TestLogseqGateErrorDoesNotNameEndpoint(t *testing.T) {
	conf, deadURL := deadSetup(t)

	code, _, errOut := runCLI(t, conf, "check")
	if code != 1 {
		t.Fatalf("exit = %d, want 1 when Logseq is down", code)
	}
	if strings.Contains(errOut, deadURL) {
		t.Fatalf("stderr leaked the endpoint %q: %q", deadURL, errOut)
	}
	if !strings.Contains(errOut, "logseq unavailable") || !strings.Contains(errOut, "HTTP API enabled") {
		t.Fatalf("stderr must carry the availability diagnostic: %q", errOut)
	}
}
