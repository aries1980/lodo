package personal

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/keep"
	"github.com/aries1980/lodo/internal/norm"
	"github.com/aries1980/lodo/internal/redact"
)

// MobileBase is the private mobile Keep API root, bound to Google's API
// origin. Custom endpoints require explicit trust and still refuse downgrade
// redirects.
const MobileBase = keep.ProductionSyncOrigin + "/notes/v1"

// DefaultTimeout bounds one API call, like the other adapters.
const DefaultTimeout = 30 * time.Second

// readLimit caps one response: a full sync of a large account is the big
// payload and stays well under it.
const readLimit = 64 << 20

// Options configures one personal Keep client.
type Options struct {
	Email          string
	MasterToken    string
	BaseURL        string
	AuthURL        string
	TrustedOrigins []string
	Label          string
	TimeMapsPage   string
	HTTPClient     *http.Client
	Now            func() time.Time
}

// Client is one personal-account Keep adapter. It holds the synced node
// graph for the lifetime of a run and serialises writes through the same
// changes endpoint.
type Client struct {
	email        string
	master       string
	deviceID     string
	baseURL      string
	label        string
	timeMapsPage string
	http         *http.Client
	auth         *authClient
	now          func() time.Time
	session      string

	authMu sync.Mutex
	token  string
	expiry time.Time

	mu      sync.Mutex
	nodes   map[string]*node
	labels  map[string]string
	version string
	synced  bool
}

// NewClient starts one personal-account adapter.
func NewClient(opts Options) (*Client, error) {
	email := strings.TrimSpace(opts.Email)
	if email == "" {
		return nil, fmt.Errorf("keep personal: email is required; set keep.sources.<name>.email or %s", "LODO_KEEP_EMAIL")
	}
	master := strings.TrimSpace(opts.MasterToken)
	if master == "" {
		return nil, fmt.Errorf("keep personal: no master token; run `lodo auth keep --source <name>` or set LODO_KEEP_TOKEN_<SOURCE>")
	}
	base := strings.TrimSpace(opts.BaseURL)
	if base == "" {
		base = MobileBase
	}
	if _, err := keep.ValidateEndpoint(base, keep.ProductionSyncOrigin, opts.TrustedOrigins); err != nil {
		return nil, fmt.Errorf("keep personal: %w", err)
	}
	hc := opts.HTTPClient
	if hc == nil {
		hc = defaultHTTPClient(DefaultTimeout)
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	auth, err := newAuthClient(hc, opts.AuthURL, now, opts.TrustedOrigins)
	if err != nil {
		return nil, fmt.Errorf("keep personal: %w", err)
	}
	deviceID := DeviceIDOf(email)
	timeMapsPage := strings.TrimSpace(opts.TimeMapsPage)
	if timeMapsPage == "" {
		timeMapsPage = "Time Maps"
	}
	return &Client{
		email:        email,
		master:       master,
		deviceID:     deviceID,
		baseURL:      strings.TrimRight(base, "/"),
		label:        strings.TrimSpace(opts.Label),
		timeMapsPage: timeMapsPage,
		http:         keep.GuardRedirects(hc),
		auth:         auth,
		now:          now,
		session:      fmt.Sprintf("s--%d--%d", now().UnixMilli(), newSort()),
		nodes:        map[string]*node{},
		labels:       map[string]string{},
	}, nil
}

// DeviceIDOf is DeviceID; it exists as a separate name so tests and auth can
// share the derivation without importing the whole client.
func DeviceIDOf(email string) string { return DeviceID(email) }

// token returns a valid OAuth token, refreshing through the master token when
// it is missing or close to expiry.
func (c *Client) accessToken(ctx context.Context) (string, error) {
	c.authMu.Lock()
	defer c.authMu.Unlock()
	if c.token != "" && c.now().Before(c.expiry.Add(-2*time.Minute)) {
		return c.token, nil
	}
	token, expiry, err := c.auth.OAuthToken(ctx, c.email, c.master, c.deviceID)
	if err != nil {
		return "", err
	}
	c.token = token
	c.expiry = expiry
	return token, nil
}

func (c *Client) invalidateToken() {
	c.authMu.Lock()
	c.token = ""
	c.expiry = time.Time{}
	c.authMu.Unlock()
}

// call issues one authenticated JSON request. A 401 refreshes the OAuth token
// once and retries; every other non-2xx response is a keep.APIError so the
// CLI's probe can name an auth denial.
func (c *Client) call(ctx context.Context, path string, in, out any) error {
	var body []byte
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("keep personal: encode %s: %w", path, redact.Error(err, c.master))
		}
		body = data
	}
	for attempt := 0; attempt < 2; attempt++ {
		token, err := c.accessToken(ctx)
		if err != nil {
			return err
		}
		secrets := []string{c.master, token}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(body))
		if err != nil {
			return fmt.Errorf("keep personal: %w", redact.HTTPError(err, c.baseURL, secrets...))
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Authorization", "OAuth "+token)
		resp, err := c.http.Do(req)
		if err != nil {
			return fmt.Errorf("keep personal: %s: %w", path, redact.HTTPError(err, c.baseURL, secrets...))
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, readLimit))
		_ = resp.Body.Close()
		if readErr != nil {
			return fmt.Errorf("keep personal: %s: read response: %w", path, redact.Error(readErr, secrets...))
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			c.invalidateToken()
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			return &keep.APIError{
				StatusCode: resp.StatusCode,
				Op:         "POST " + path,
				Status:     redact.Status(resp.StatusCode),
			}
		}
		if out == nil || len(bytes.TrimSpace(data)) == 0 {
			return nil
		}
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("keep personal: %s: decode response: %w", path, redact.Error(err, secrets...))
		}
		return nil
	}
	return fmt.Errorf("keep personal: %s: unauthorized after token refresh", path)
}

type requestHeader struct {
	ClientSessionID string        `json:"clientSessionId"`
	ClientPlatform  string        `json:"clientPlatform"`
	ClientVersion   clientVersion `json:"clientVersion"`
	Capabilities    []capability  `json:"capabilities"`
}

type clientVersion struct {
	Major    string `json:"major"`
	Minor    string `json:"minor"`
	Build    string `json:"build"`
	Revision string `json:"revision"`
}

type capability struct {
	Type string `json:"type"`
}

type changesRequest struct {
	Nodes           []map[string]json.RawMessage `json:"nodes"`
	ClientTimestamp string                       `json:"clientTimestamp"`
	RequestHeader   requestHeader                `json:"requestHeader"`
	TargetVersion   string                       `json:"targetVersion,omitempty"`
}

type changesResponse struct {
	Nodes              []map[string]json.RawMessage `json:"nodes"`
	UserInfo           *userInfo                    `json:"userInfo"`
	ToVersion          string                       `json:"toVersion"`
	Truncated          bool                         `json:"truncated"`
	ForceFullResync    bool                         `json:"forceFullResync"`
	UpgradeRecommended bool                         `json:"upgradeRecommended"`
}

type userInfo struct {
	Labels []labelNode `json:"labels"`
}

type labelNode struct {
	MainID string `json:"mainId"`
	Name   string `json:"name"`
}

func (c *Client) header() requestHeader {
	return requestHeader{
		ClientSessionID: c.session,
		ClientPlatform:  "ANDROID",
		ClientVersion:   clientVersion{Major: "9", Minor: "9", Build: "9", Revision: "9"},
		Capabilities: []capability{
			{Type: "NC"}, {Type: "PI"}, {Type: "LB"}, {Type: "AN"},
			{Type: "SH"}, {Type: "DR"}, {Type: "TR"}, {Type: "IN"},
			{Type: "SNB"}, {Type: "MI"}, {Type: "CO"},
		},
	}
}

// ensureSynced performs one full sync on first use. Later reads use the
// cached nodes until Refresh runs; writes update them from the changes
// response.
func (c *Client) ensureSynced(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.synced {
		return nil
	}
	return c.syncLocked(ctx)
}

// Refresh performs a full sync so later reads see external edits, then keeps
// the refreshed cache for the remainder of the reload or write check.
func (c *Client) Refresh(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.syncLocked(ctx)
}

func (c *Client) syncLocked(ctx context.Context) error {
	c.synced = false
	for attempt := 0; attempt < 3; attempt++ {
		c.nodes = map[string]*node{}
		c.labels = map[string]string{}
		c.version = ""
		for page := 0; page < 1000; page++ {
			req := changesRequest{
				Nodes:           []map[string]json.RawMessage{},
				ClientTimestamp: timestamp(c.now()),
				RequestHeader:   c.header(),
				TargetVersion:   c.version,
			}
			var out changesResponse
			if err := c.call(ctx, "/changes", req, &out); err != nil {
				return err
			}
			if out.ForceFullResync {
				break
			}
			if out.UpgradeRecommended {
				return fmt.Errorf("keep personal: Google asks the Keep client to upgrade; the sync protocol changed — update Lodo or report this at issue #29")
			}
			if out.UserInfo != nil {
				c.labels = map[string]string{}
				for _, l := range out.UserInfo.Labels {
					if l.MainID != "" {
						c.labels[l.MainID] = l.Name
					}
				}
			}
			for _, raw := range out.Nodes {
				if err := c.applyNode(raw); err != nil {
					return err
				}
			}
			c.version = strings.TrimSpace(out.ToVersion)
			if c.version == "" {
				return fmt.Errorf("keep personal: changes response has no toVersion")
			}
			if !out.Truncated {
				c.synced = true
				return nil
			}
		}
	}
	return fmt.Errorf("keep personal: repeated forceFullResync from Google; run `lodo auth keep --source <name>` and retry, or report issue #29")
}

func (c *Client) applyNode(raw map[string]json.RawMessage) error {
	id := rawString(raw["id"])
	if id == "" {
		return fmt.Errorf("keep personal: changes response node has no id")
	}
	existing, ok := c.nodes[id]
	if ok {
		if _, hasParent := raw["parentId"]; !hasParent {
			delete(c.nodes, id)
			return nil
		}
		return existing.apply(raw)
	}
	n, err := parseNode(raw)
	if err != nil {
		return err
	}
	if !n.isNote() && !n.isList() && !n.isItem() {
		return nil
	}
	c.nodes[id] = n
	return nil
}

const untitledNoteTitle = "Untitled"

func noteTitle(n *node) string {
	if n == nil || n.title == "" {
		return untitledNoteTitle
	}
	return n.title
}

func (c *Client) noteLabelsLocked(n *node) []string {
	if n == nil {
		return nil
	}
	var labels []string
	for _, id := range n.labelIDs() {
		if name := c.labels[id]; name != "" {
			labels = append(labels, name)
		} else {
			labels = append(labels, id)
		}
	}
	return labels
}

// noteVisibleLocked reports whether the source exposes this node as a page:
// live, top-level, not archived, and visible under the source's label filter
// (checklist notes) or the configured Time Maps page (text notes).
func (c *Client) noteVisibleLocked(n *node) bool {
	if n == nil || !n.topLevel() || (!n.isNote() && !n.isList()) {
		return false
	}
	if n.deleted() || n.trashed() || n.isArchived {
		return false
	}
	if n.isNote() {
		return c.timeMapsPage == "" || norm.ID(noteTitle(n)) == norm.ID(c.timeMapsPage)
	}
	if c.label == "" {
		return true
	}
	return keep.HasLabel(keep.Note{Labels: c.noteLabelsLocked(n)}, c.label, "")
}

func (c *Client) notesLocked() []keep.Note {
	var lists, texts []keep.Note
	for _, n := range c.nodes {
		if !c.noteVisibleLocked(n) {
			continue
		}
		note := c.noteForLocked(n)
		if note.IsList {
			lists = append(lists, note)
		} else {
			texts = append(texts, note)
		}
	}
	all := append(texts, lists...)
	slices.SortFunc(all, func(a, b keep.Note) int {
		return strings.Compare(norm.ID(a.Title), norm.ID(b.Title))
	})
	return all
}

func (c *Client) itemsLocked(note *node) []keep.Item {
	var items []*node
	for _, n := range c.nodes {
		if n.isItem() && n.parentID == note.id && !n.deleted() && !n.trashed() {
			items = append(items, n)
		}
	}
	byParent := map[string][]*node{}
	for _, n := range items {
		key := n.superListItemID
		if key != "" {
			if parent, ok := c.nodes[key]; !ok || !parent.isItem() || parent.deleted() || parent.trashed() {
				key = ""
			}
		}
		byParent[key] = append(byParent[key], n)
	}
	for key := range byParent {
		slices.SortFunc(byParent[key], func(a, b *node) int {
			if a.sortValue != b.sortValue {
				if a.sortValue > b.sortValue {
					return -1
				}
				return 1
			}
			return strings.Compare(a.id, b.id)
		})
	}
	var out []keep.Item
	seen := map[string]bool{}
	var walk func(parent string)
	walk = func(parent string) {
		for _, n := range byParent[parent] {
			if seen[n.id] {
				continue
			}
			seen[n.id] = true
			out = append(out, keep.Item{ID: n.id, Text: n.text, Checked: n.checked})
			walk(n.id)
		}
	}
	walk("")
	for _, n := range items {
		if !seen[n.id] {
			out = append(out, keep.Item{ID: n.id, Text: n.text, Checked: n.checked})
		}
	}
	return out
}

func (c *Client) textLocked(note *node) string {
	var children []*node
	for _, n := range c.nodes {
		if n.isItem() && n.parentID == note.id && !n.deleted() && !n.trashed() {
			children = append(children, n)
		}
	}
	slices.SortFunc(children, func(a, b *node) int {
		if a.sortValue != b.sortValue {
			if a.sortValue > b.sortValue {
				return -1
			}
			return 1
		}
		return strings.Compare(a.id, b.id)
	})
	for _, n := range children {
		if strings.TrimSpace(n.text) != "" {
			return n.text
		}
	}
	return note.text
}

// Ping probes whether the sync transport answers and authenticates.
func (c *Client) Ping(ctx context.Context) error {
	return c.ensureSynced(ctx)
}

// Pages lists every visible note as a page.
func (c *Client) Pages(ctx context.Context) ([]*graph.Page, error) {
	if err := c.ensureSynced(ctx); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	notes := c.notesLocked()
	out := make([]*graph.Page, 0, len(notes))
	for _, n := range notes {
		out = append(out, keep.NoteToPage(n))
	}
	return out, nil
}

// Page returns one note's page, or nil when no note carries the title.
func (c *Client) Page(ctx context.Context, uuid, name string) (*graph.Page, error) {
	if err := c.ensureSynced(ctx); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	n, err := c.findLocked(uuid, name)
	if err != nil || n == nil {
		return nil, err
	}
	return keep.NoteToPage(*n), nil
}

// Tree returns a note's block tree; nil when the note is missing or holds no
// blocks.
func (c *Client) Tree(ctx context.Context, uuid, name string) ([]*graph.Block, error) {
	if err := c.ensureSynced(ctx); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	n, err := c.findLocked(uuid, name)
	if err != nil || n == nil {
		return nil, err
	}
	tree := keep.NoteToTree(*n)
	if len(tree) == 0 {
		return nil, nil
	}
	return tree, nil
}

func (c *Client) findLocked(uuid, name string) (*keep.Note, error) {
	if strings.TrimSpace(uuid) != "" {
		n, ok := c.nodes[uuid]
		if !ok || !c.noteVisibleLocked(n) {
			return nil, nil
		}
		note := c.noteForLocked(n)
		return &note, nil
	}
	notes := c.notesLocked()
	found, err := keep.FindByTitle(notes, name)
	if err != nil {
		if err == keep.ErrNotFound {
			return nil, nil
		}
		return nil, err
	}
	return &found, nil
}

func (c *Client) noteForLocked(n *node) keep.Note {
	note := keep.Note{
		ID:     n.id,
		Title:  noteTitle(n),
		IsList: n.isList(),
		Labels: c.noteLabelsLocked(n),
	}
	if note.IsList {
		note.Items = c.itemsLocked(n)
	} else {
		note.Text = c.textLocked(n)
	}
	return note
}
