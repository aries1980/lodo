package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/aries1980/lodo/internal/logseq"
	"github.com/aries1980/lodo/internal/run"
)

func TestCheckLogseqAvailableNamesDBFlavour(t *testing.T) {
	c := &pingClient{pingErr: errors.New("logseq api: boom")}
	sources := []run.Source{
		{Name: "work", Client: c, APIURL: "http://127.0.0.1:12315/api", Backend: logseq.BackendDB},
	}
	err := checkLogseqAvailable(t.Context(), sources, nil)
	if err == nil {
		t.Fatal("check succeeded against a down DB graph")
	}
	if !strings.Contains(err.Error(), "DB graph") {
		t.Fatalf("error = %q, want the DB flavour named", err.Error())
	}
}

func TestProbeRetryMessageNamesDBFlavour(t *testing.T) {
	a := logseqProbeAttempt{
		Source:  run.Source{Name: "work", APIURL: "http://127.0.0.1:12315/api", Backend: logseq.BackendDB},
		Attempt: 1, Attempts: 3,
	}
	if msg := logseqProbeRetryMessage(a); !strings.Contains(msg, "(db)") {
		t.Fatalf("message = %q, want the db marker", msg)
	}
}
