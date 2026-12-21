package logseq

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/jsonx"
	"github.com/aries1980/lodo/internal/norm"
	"github.com/aries1980/lodo/internal/parse"
	"github.com/aries1980/lodo/internal/redact"
)

// DefaultTimeout bounds one API call. The app runs locally; a call that sits
// on a wall for half a minute has stopped answering.
const DefaultTimeout = 30 * time.Second

// apiClient is the Logseq HTTP API adapter (ADR 0002): a Logseq desktop
// app serving its HTTP API. One client speaks both graph flavours: file
// graphs answer with content/marker, DB graphs with title plus a Status
// property, and tolerant decoding accepts either shape. Every call is
// POST {base}/api with a {"method", "args"} body and a Bearer token.
type apiClient struct {
	base      *url.URL
	token     string
	hc        *http.Client
	flavourMu sync.RWMutex
	flavour   string
	auto      bool
}

// NewClient starts one adapter against the Logseq app's API endpoint (the
// config's logseq.api_url) using the credentials.json token. hc nil means
// the default transport with DefaultTimeout. Flavour defaults to auto
// (detect the graph shape from a response).
func NewClient(apiURL, token string, hc *http.Client) (*apiClient, error) {
	return NewClientForFlavour(apiURL, token, hc, FlavourAuto)
}

// NewClientForFlavour starts one adapter for a graph flavour. Auto accepts
// either read shape and detects an unambiguous response before writing.
func NewClientForFlavour(apiURL, token string, hc *http.Client, flavour string) (*apiClient, error) {
	u, err := url.Parse(apiURL)
	if err == nil {
		u.Scheme = strings.ToLower(u.Scheme)
	}
	if err != nil || u.Opaque != "" || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Hostname() == "" || u.User != nil {
		return nil, fmt.Errorf("logseq client: api_url must be an absolute http(s) URL")
	}
	if u.Scheme == "http" && !norm.IsLoopbackHost(u.Hostname()) {
		return nil, fmt.Errorf("logseq client: plain http is only allowed on loopback; use https with logseq.ca_file for a private CA")
	}
	if hc == nil {
		hc = &http.Client{Timeout: DefaultTimeout}
	}
	switch flavour {
	case "", FlavourAuto:
		flavour = FlavourAuto
	case FlavourFile, FlavourDB:
	default:
		return nil, fmt.Errorf("logseq client: flavour %q: want %q, %q, or %q", flavour, FlavourAuto, FlavourFile, FlavourDB)
	}
	return &apiClient{
		base:    u,
		token:   token,
		hc:      hc,
		flavour: flavour,
		auto:    flavour == FlavourAuto,
	}, nil
}

// Flavour reports the configured or detected flavour.
func (c *apiClient) Flavour() string {
	c.flavourMu.RLock()
	defer c.flavourMu.RUnlock()
	return c.flavour
}

func (c *apiClient) observeFlavour(observed string) error {
	if observed == "" || observed == FlavourAuto {
		return nil
	}
	c.flavourMu.Lock()
	defer c.flavourMu.Unlock()
	if !c.auto {
		return nil
	}
	if c.flavour == FlavourAuto {
		c.flavour = observed
		return nil
	}
	if c.flavour != observed {
		return fmt.Errorf("logseq api: mixed graph flavours: detected %q and %q", c.flavour, observed)
	}
	return nil
}

func (c *apiClient) requireFlavour(method string) (string, error) {
	flavour := c.Flavour()
	if flavour == FlavourAuto {
		return "", fmt.Errorf(
			"logseq api: %s: graph flavour is unknown; set logseq.flavour to %q or %q before writing",
			method, FlavourFile, FlavourDB)
	}
	return flavour, nil
}

// request is the one HTTP API call shape: {"method": "…", "args": […]}.
type request struct {
	Method string `json:"method"`
	Args   []any  `json:"args"`
}

// errorBody matches an app-level failure: HTTP 500 with {"error": "…"}.
type errorBody struct {
	Error string `json:"error"`
}

// uncertainCallError marks an error that arrived after a request may have
// reached the backend: a lost response or unreadable success body.
type uncertainCallError struct {
	err error
}

func (e *uncertainCallError) Error() string { return e.err.Error() }
func (e *uncertainCallError) Unwrap() error { return e.err }

func definitelyNotSent(err error) bool {
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op == "dial" {
		return true
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return true
	}
	if _, ok := errors.AsType[x509.UnknownAuthorityError](err); ok {
		return true
	}
	if _, ok := errors.AsType[x509.CertificateInvalidError](err); ok {
		return true
	}
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return true
	}
	return false
}

// call issues one POST and decodes out (which may be JSON null).
func (c *apiClient) call(ctx context.Context, method string, args []any, out any) error {
	body, err := jsonx.Marshal(request{Method: method, Args: args})
	if err != nil {
		return fmt.Errorf("logseq api: %s: %w", method, err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base.String(), bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("logseq api: %s: %w", method, redact.HTTPError(err, c.base.String(), c.token))
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)

	resp, err := c.hc.Do(req)
	if err != nil {
		cause := redact.HTTPError(err, c.base.String(), c.token)
		wrapped := fmt.Errorf("logseq api: %s: %w", method, cause)
		if tlsHint(cause) != "" {
			wrapped = fmt.Errorf("logseq api: %s: %w (%s)", method, cause, tlsHint(cause))
		}
		if definitelyNotSent(err) {
			return wrapped
		}
		return &uncertainCallError{err: wrapped}
	}
	defer func() { _ = resp.Body.Close() }() // a response body's close error is never actionable

	data, err := io.ReadAll(io.LimitReader(resp.Body, readLimit))
	if err != nil {
		return &uncertainCallError{err: fmt.Errorf("logseq api: %s: %w", method, redact.Error(err, c.token))}
	}
	if resp.StatusCode != http.StatusOK {
		apiErr := &APIError{
			StatusCode: resp.StatusCode,
			Method:     method,
			Status:     redact.Status(resp.StatusCode),
		}
		if reason := authDenialReason(data); reason != "" {
			apiErr.Message = reason
		}
		return apiErr
	}

	var apiErr errorBody
	if err := jsonx.Unmarshal(data, &apiErr); err == nil && apiErr.Error != "" {
		if reason := authDenialReason([]byte(apiErr.Error)); reason != "" {
			return fmt.Errorf("logseq api: %s: %s", method, reason)
		}
		return fmt.Errorf("logseq api: %s: server error", method)
	}
	if out == nil {
		return nil
	}
	if err := jsonx.Unmarshal(data, out); err != nil {
		return &uncertainCallError{err: fmt.Errorf("logseq api: %s: decode response: %w", method, redact.Error(err, c.token))}
	}
	return nil
}

// authDenialReason extracts only a canonical auth-denial phrase from a
// response body; the body itself never reaches an error.
func authDenialReason(data []byte) string {
	text := ""
	var parsed errorBody
	if jsonx.Unmarshal(data, &parsed) == nil && parsed.Error != "" {
		text = parsed.Error
	} else {
		if len(data) > 300 {
			data = data[:300]
		}
		text = string(data)
	}
	lower := strings.ToLower(text)
	switch {
	case strings.Contains(lower, "access denied"):
		return "Access Denied"
	case strings.Contains(lower, "unauthorized"):
		return "Unauthorized"
	case strings.Contains(lower, "forbidden"):
		return "Forbidden"
	default:
		return ""
	}
}

// callWrite is call for a mutating method: transport and success-decode
// failures become an unknown write outcome, while server-reported failures
// remain definite.
func (c *apiClient) callWrite(ctx context.Context, method string, args []any, out any, id string) error {
	err := c.call(ctx, method, args, out)
	if err == nil {
		return nil
	}
	if uncertain, ok := errors.AsType[*uncertainCallError](err); ok {
		return &graph.WriteError{
			Outcome: graph.WriteOutcomeUnknown,
			ID:      id,
			Err:     uncertain.err,
		}
	}
	return err
}

// readLimit caps one response: page trees are the big payloads and pages of
// notes stay well under it; anything bigger is not a page this app wants us
// to have.
const readLimit = 64 << 20

// tlsHint names the fix when the handshake failed on trust: the stock app
// serves plain HTTP, so an https api_url against a self-signed or
// private-CA endpoint fails here with x509 unknown authority. The hint
// points at the scheme first, then the ways to trust the endpoint.
func tlsHint(err error) string {
	const hint = "check logseq.api_url scheme (Logseq defaults to http://127.0.0.1:12315/api); " +
		"for a self-signed or private-CA endpoint set logseq.ca_file (or logseq.graphs[].ca_file) to its PEM certificate, " +
		"or install the CA in the system trust store"
	if _, ok := errors.AsType[x509.UnknownAuthorityError](err); ok {
		return hint
	}
	if _, ok := errors.AsType[x509.CertificateInvalidError](err); ok {
		return hint
	}
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return hint
	}
	return ""
}

// Ping probes whether the app answers at all by calling
// editor_get_all_pages. It also uses any unambiguous page shape to pin an
// auto-flavour client before a later write.
func (c *apiClient) Ping(ctx context.Context) error {
	var raw jsontext.Value
	if err := c.call(ctx, "logseq.Editor.get_all_pages", []any{}, &raw); err != nil {
		return err
	}
	if c.Flavour() != FlavourAuto {
		return nil
	}
	var rows []*pageDTO
	if err := jsonx.Unmarshal(raw, &rows); err == nil {
		for _, row := range rows {
			if row == nil {
				continue
			}
			if err := c.observeFlavour(pageResponseFlavour(row)); err != nil {
				return err
			}
		}
	}
	return nil
}

// Pages lists every page by calling editor_get_all_pages. The tolerant
// decode accepts file rows (name/originalName) and DB rows (title).
func (c *apiClient) Pages(ctx context.Context) ([]*Page, error) {
	var rows []*pageDTO
	if err := c.call(ctx, "logseq.Editor.get_all_pages", []any{}, &rows); err != nil {
		return nil, err
	}
	pages := make([]*Page, 0, len(rows))
	for _, r := range rows {
		if r == nil {
			continue
		}
		if err := c.observeFlavour(pageResponseFlavour(r)); err != nil {
			return nil, err
		}
		if p := normalizePage(r); p != nil {
			pages = append(pages, p)
		}
	}
	return pages, nil
}

// Page returns one page's properties by calling editor_get_page, nil when
// the page does not exist (the app answers JSON null). The page id is
// unused: the app addresses pages by name.
func (c *apiClient) Page(ctx context.Context, _, name string) (*Page, error) {
	// JSON null leaves the pointer nil, so a missing page returns nil.
	var p *pageDTO
	if err := c.call(ctx, "logseq.Editor.get_page", []any{name}, &p); err != nil {
		return nil, err
	}
	if p == nil {
		return nil, nil
	}
	if err := c.observeFlavour(pageResponseFlavour(p)); err != nil {
		return nil, err
	}
	return normalizePage(p), nil
}

// Tree returns a page's block tree by calling editor_get_page_blocks_tree.
// The app answers null for a missing page and [] for an empty one; the
// adapter returns nil for both so callers never distinguish. The tolerant
// decode accepts file rows (content/marker) and DB rows (title/Status).
// The page id is unused: the app addresses pages by name.
func (c *apiClient) Tree(ctx context.Context, _, name string) ([]*Block, error) {
	var rows []*blockDTO
	if err := c.call(ctx, "logseq.Editor.get_page_blocks_tree", []any{name}, &rows); err != nil {
		return nil, err
	}
	if err := c.observeTreeFlavours(rows); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	tree := make([]*Block, 0, len(rows))
	for _, r := range rows {
		if b := normalizeBlock(r); b != nil {
			tree = append(tree, b)
		}
	}
	if len(tree) == 0 {
		return nil, nil
	}
	canonTree(tree)
	return tree, nil
}

// canonTree unifies the payload's absent values: empty property maps and
// empty child lists become nil, so `{}` and `[]` rows decode to the same
// shape a null row does and callers never tell them apart. Iterative with
// a visited set: a corrupt or hand-built payload with a child cycle must
// not recurse forever.
func canonTree(tree []*Block) {
	stack := append([]*Block(nil), tree...)
	seen := make(map[*Block]struct{}, len(stack))
	for len(stack) > 0 {
		b := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if b == nil {
			continue
		}
		if _, ok := seen[b]; ok {
			continue
		}
		seen[b] = struct{}{}
		canonBlock(b)
		stack = append(stack, b.Children...)
	}
}

// CreatePage creates a page with no blocks yet (logseq.Editor.create_page).
// File graphs take the 3-arg form with redirect/format options; DB graphs
// take the bare name. The response is decoded tolerantly (name or title).
func (c *apiClient) CreatePage(ctx context.Context, name string) (*Page, error) {
	flavour, err := c.requireFlavour("logseq.Editor.create_page")
	if err != nil {
		return nil, err
	}
	args := []any{name}
	if flavour != FlavourDB {
		args = []any{name, nil, map[string]any{"redirect": false, "format": "markdown"}}
	}
	var raw *pageDTO
	if err := c.callWrite(ctx, "logseq.Editor.create_page", args, &raw, ""); err != nil {
		return nil, err
	}
	return normalizePage(raw), nil
}

// AppendBlock appends one top-level block to a page
// (logseq.Editor.append_block_in_page) and returns it. On DB graphs a
// marker prefix in the appended content is also upserted as the Status
// property, mirroring UpdateBlock.
func (c *apiClient) AppendBlock(ctx context.Context, page, content string) (*Block, error) {
	flavour, err := c.requireFlavour("logseq.Editor.append_block_in_page")
	if err != nil {
		return nil, err
	}
	var raw *blockDTO
	if err := c.callWrite(ctx, "logseq.Editor.append_block_in_page", []any{page, content, nil}, &raw, ""); err != nil {
		return nil, err
	}
	block := normalizeBlock(raw)
	if flavour != FlavourDB {
		return block, nil
	}
	marker := parse.MarkerFromContent(content)
	status := statusFromMarker(marker)
	if status == "" {
		return block, nil
	}
	// The block is already appended; report a failed Status sync as a
	// partial append with its assigned ID (empty when the app omitted it).
	if block == nil || block.UUID == "" {
		return block, &graph.WriteError{
			Outcome: graph.WriteOutcomePartial,
			Step:    graph.WriteStepStatus,
			Err:     errors.New("logseq api: block was appended, but DB Status sync failed: the app returned no block UUID"),
		}
	}
	if err := c.call(ctx, "logseq.Editor.upsert_block_property",
		[]any{block.UUID, "logseq.property/status", status, nil}, nil); err != nil {
		return block, &graph.WriteError{
			Outcome: graph.WriteOutcomePartial,
			ID:      block.UUID,
			Step:    graph.WriteStepStatus,
			Err:     fmt.Errorf("logseq api: block was appended, but DB Status sync failed: %w", err),
		}
	}
	return block, nil
}

// UpdateBlock replaces a block's content in place
// (logseq.Editor.update_block); the app answers an empty object. On DB
// graphs the Status property carries the task marker, so a marker prefix
// in the saved content is also upserted as Status to keep scheduling
// meaning identical across flavours.
func (c *apiClient) UpdateBlock(ctx context.Context, uuid, content string) error {
	flavour, err := c.requireFlavour("logseq.Editor.update_block")
	if err != nil {
		return err
	}
	if err := c.callWrite(ctx, "logseq.Editor.update_block", []any{uuid, content, nil}, nil, uuid); err != nil {
		return err
	}
	if flavour != FlavourDB {
		return nil
	}
	marker := parse.MarkerFromContent(content)
	status := statusFromMarker(marker)
	if status == "" {
		return nil
	}
	// The block content is already written; report a failed Status sync as a
	// partial update.
	if err := c.call(ctx, "logseq.Editor.upsert_block_property",
		[]any{uuid, "logseq.property/status", status, nil}, nil); err != nil {
		return &graph.WriteError{
			Outcome: graph.WriteOutcomePartial,
			ID:      uuid,
			Step:    graph.WriteStepStatus,
			Err:     fmt.Errorf("logseq api: block content was updated, but DB Status sync failed: %w", err),
		}
	}
	return nil
}

// DeleteBlock removes a block and its descendants
// (logseq.Editor.remove_block).
func (c *apiClient) DeleteBlock(ctx context.Context, uuid string) error {
	if _, err := c.requireFlavour("logseq.Editor.remove_block"); err != nil {
		return err
	}
	return c.callWrite(ctx, "logseq.Editor.remove_block", []any{uuid}, nil, uuid)
}

// InsertBlock inserts a block as the last child of its parent
// (logseq.Editor.insert_block) and returns it.
func (c *apiClient) InsertBlock(ctx context.Context, parentUUID, content string) (*Block, error) {
	if _, err := c.requireFlavour("logseq.Editor.insert_block"); err != nil {
		return nil, err
	}
	var raw *blockDTO
	if err := c.callWrite(ctx, "logseq.Editor.insert_block",
		[]any{parentUUID, content, map[string]any{"sibling": false}}, &raw, ""); err != nil {
		return nil, err
	}
	return normalizeBlock(raw), nil
}

// SetBlockProperty sets one block property, e.g. default:: true
// (logseq.Editor.upsert_block_property).
func (c *apiClient) SetBlockProperty(ctx context.Context, uuid, key string, value any) error {
	if _, err := c.requireFlavour("logseq.Editor.upsert_block_property"); err != nil {
		return err
	}
	return c.callWrite(ctx, "logseq.Editor.upsert_block_property", []any{uuid, key, value, nil}, nil, uuid)
}

// RepairWrite completes a known outstanding write step by block ID. The
// only supported step is the DB Status sync after content was written.
func (c *apiClient) RepairWrite(ctx context.Context, id, step, content string) error {
	if step != graph.WriteStepStatus {
		return fmt.Errorf("logseq api: repair %q: unsupported step", step)
	}
	flavour, err := c.requireFlavour("logseq.Editor.upsert_block_property")
	if err != nil {
		return err
	}
	if flavour != FlavourDB {
		return errors.New("logseq api: repair status: DB Status sync only applies to DB graphs")
	}
	if strings.TrimSpace(id) == "" {
		return errors.New("logseq api: repair status: missing block UUID")
	}
	marker := parse.MarkerFromContent(content)
	status := statusFromMarker(marker)
	if status == "" {
		return errors.New("logseq api: repair status: block has no task marker")
	}
	if err := c.callWrite(ctx, "logseq.Editor.upsert_block_property",
		[]any{id, "logseq.property/status", status, nil}, nil, id); err != nil {
		return fmt.Errorf("logseq api: DB Status sync repair failed: %w", err)
	}
	return nil
}

func (c *apiClient) observeTreeFlavours(rows []*blockDTO) error {
	stack := append([]*blockDTO(nil), rows...)
	for len(stack) > 0 {
		block := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if block == nil {
			continue
		}
		if err := c.observeFlavour(blockResponseFlavour(block)); err != nil {
			return err
		}
		stack = append(stack, block.Children...)
	}
	return nil
}
