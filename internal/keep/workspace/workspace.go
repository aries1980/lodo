// Package workspace is the keep-workspace backend: the official Google
// Keep REST API for paid Google Workspace accounts (keep-integration.md,
// ADR 0026). It implements graph.Client over the note/item mapping shared
// in the parent keep package, but the published API does not expose
// list-item ids, labels or note updates, so real checklist notes fail
// closed and the adapter is not usable yet.
package workspace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/jsonx"
	"github.com/aries1980/lodo/internal/keep"
	"github.com/aries1980/lodo/internal/norm"
)

// KeepBase is the official Keep API root. Production points at Google;
// tests point it at an httptest fake.
const KeepBase = "https://keep.googleapis.com"

// DefaultTimeout bounds one API call, like the other adapters: a call
// that sits for half a minute has stopped answering.
const DefaultTimeout = 30 * time.Second

// readLimit caps one response: note lists are the big payload and pages
// of notes stay well under it.
const readLimit = 64 << 20

// Client is the Workspace adapter. The caller supplies an
// OAuth-authenticated *http.Client (same loopback grant as Calendar,
// plus the https://www.googleapis.com/auth/keep scope); hc nil means the
// default transport with DefaultTimeout, which only works against fakes.
type Client struct {
	hc     *http.Client
	base   string
	filter labelFilter
}

// labelFilter selects which notes belong to the source.
type labelFilter struct {
	// label is the Keep label name; empty means all untrashed notes.
	label string
}

// NewClient starts one adapter over the official Keep API. base ""
// points at Google (KeepBase); label "" selects every untrashed,
// unarchived note, otherwise only notes carrying that label. hc should
// carry the OAuth grant; nil is only useful against test fakes.
func NewClient(hc *http.Client, base, label string) (*Client, error) {
	if strings.TrimSpace(base) == "" {
		base = KeepBase
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("keep client: base %q: must be an absolute http(s) URL", base)
	}
	if hc == nil {
		hc = &http.Client{Timeout: DefaultTimeout}
	}
	return &Client{hc: hc, base: strings.TrimRight(base, "/"), filter: labelFilter{label: strings.TrimSpace(label)}}, nil
}

// wireText is a text note body.
type wireText struct {
	Text string `json:"text,omitempty"`
}

// wireItem is one checklist entry on the wire.
type wireItem struct {
	Name           string     `json:"name,omitempty"`
	Text           *wireText  `json:"text,omitempty"`
	Checked        bool       `json:"checked,omitempty"`
	ChildListItems []wireItem `json:"childListItems,omitempty"`
}

// wireList is a list note body.
type wireList struct {
	ListItems []wireItem `json:"listItems,omitempty"`
}

// wireBody is a note body: exactly one of text or list is present.
type wireBody struct {
	Text *wireText `json:"text,omitempty"`
	List *wireList `json:"list,omitempty"`
}

// wireNote is the note shape this adapter reads and writes: title plus
// the body union, the state flags, and labels decoded leniently (ids or
// name objects) so label filtering survives API shape skew.
type wireNote struct {
	Name     string    `json:"name,omitempty"`
	Title    string    `json:"title,omitempty"`
	Body     *wireBody `json:"body,omitempty"`
	Trashed  bool      `json:"trashed,omitempty"`
	Archived bool      `json:"archived,omitempty"`
	LabelIDs []string  `json:"labelIds,omitempty"`
	Labels   []any     `json:"labels,omitempty"`
}

// wireListOut is a notes.list response page.
type wireListOut struct {
	Notes         []wireNote `json:"notes,omitempty"`
	NextPageToken string     `json:"nextPageToken,omitempty"`
}

// wireLabelsOut is a labels.list response.
type wireLabelsOut struct {
	Labels []struct {
		Name  string `json:"name,omitempty"`
		Title string `json:"title,omitempty"`
	} `json:"labels,omitempty"`
	NextPageToken string `json:"nextPageToken,omitempty"`
}

// toNote validates and converts the wire shape to the protocol-neutral note.
func toNote(w wireNote) (keep.Note, error) {
	if strings.TrimSpace(w.Name) == "" {
		return keep.Note{}, fmt.Errorf("keep workspace: note %q has empty resource name", w.Title)
	}
	n := keep.Note{ID: w.Name, Title: w.Title}
	if w.Body != nil && w.Body.List != nil {
		n.IsList = true
		for i, it := range w.Body.List.ListItems {
			if len(it.ChildListItems) > 0 {
				return keep.Note{}, fmt.Errorf("keep workspace: note %q (%s) contains nested checklist items (childListItems), which are unsupported; see issue #29", w.Title, w.Name)
			}
			if strings.TrimSpace(it.Name) == "" {
				return keep.Note{}, fmt.Errorf("keep workspace: note %q (%s) checklist item %d has no item ID (the published Keep REST v1 Note schema does not expose list item IDs); see issue #29", w.Title, w.Name, i)
			}
			text := ""
			if it.Text != nil {
				text = it.Text.Text
			}
			n.Items = append(n.Items, keep.Item{ID: it.Name, Text: text, Checked: it.Checked})
		}
	} else if w.Body != nil && w.Body.Text != nil {
		n.Text = w.Body.Text.Text
	}
	for _, l := range w.Labels {
		switch t := l.(type) {
		case string:
			n.Labels = append(n.Labels, t)
		case map[string]any:
			if s, ok := t["name"].(string); ok && s != "" {
				n.Labels = append(n.Labels, s)
			} else if s, ok := t["title"].(string); ok && s != "" {
				n.Labels = append(n.Labels, s)
			}
		}
	}
	n.Labels = append(n.Labels, w.LabelIDs...)
	return n, nil
}

// call issues one JSON request and decodes out (which may be nil).
func (c *Client) call(ctx context.Context, method, path string, query url.Values, in, out any) error {
	var body io.Reader
	if in != nil {
		data, err := jsonx.Marshal(in)
		if err != nil {
			return fmt.Errorf("keep api: %s %s: %w", method, path, err)
		}
		body = bytes.NewReader(data)
	}
	u := c.base + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return fmt.Errorf("keep api: %w", err)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("keep api: %s %s: %w", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, readLimit))
	if err != nil {
		return fmt.Errorf("keep api: %s %s: %w", method, path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &keep.APIError{StatusCode: resp.StatusCode, Op: method + " " + path, Status: resp.Status, Message: snippet(data)}
	}
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := jsonx.Unmarshal(data, out); err != nil {
		return fmt.Errorf("keep api: %s %s: decode: %w (body: %s)", method, path, err, snippet(data))
	}
	return nil
}

// snippet renders a short body prefix for error messages.
func snippet(data []byte) string {
	const at = 300
	s := string(data)
	if len(s) > at {
		s = s[:at] + "…"
	}
	return strings.TrimSpace(s)
}

// labelID resolves the configured label to its id via labels.list, or ""
// when no label filter is configured. Any failed lookup or missing label is an
// actionable error rather than falling back to an empty task list.
func (c *Client) labelID(ctx context.Context) (string, error) {
	if c.filter.label == "" {
		return "", nil
	}
	var out wireLabelsOut
	if err := c.call(ctx, http.MethodGet, "/v1/labels", nil, nil, &out); err != nil {
		return "", fmt.Errorf("keep workspace: resolve label %q via /v1/labels: %w (the published Keep REST API v1 does not expose labels; see issue #29)", c.filter.label, err)
	}
	want := norm.ID(c.filter.label)
	for _, l := range out.Labels {
		if norm.ID(l.Title) == want || norm.ID(lastSegment(l.Name)) == want || norm.ID(l.Name) == want {
			if l.Name != "" {
				return l.Name, nil
			}
			return l.Title, nil
		}
	}
	return "", fmt.Errorf("keep workspace: label %q not found in /v1/labels; see issue #29", c.filter.label)
}

func lastSegment(s string) string {
	if i := strings.LastIndex(s, "/"); i >= 0 {
		return s[i+1:]
	}
	return s
}

func anyNoteHasLabels(notes []keep.Note) bool {
	for _, n := range notes {
		if len(n.Labels) > 0 {
			return true
		}
	}
	return false
}

// listNotes returns every visible note in the source: untrashed,
// unarchived, label-filtered client-side.
func (c *Client) listNotes(ctx context.Context) ([]keep.Note, error) {
	var all []wireNote
	pageToken := ""
	for {
		q := url.Values{}
		q.Set("pageSize", "100")
		if pageToken != "" {
			q.Set("pageToken", pageToken)
		}
		var out wireListOut
		if err := c.call(ctx, http.MethodGet, "/v1/notes", q, nil, &out); err != nil {
			return nil, err
		}
		all = append(all, out.Notes...)
		if out.NextPageToken == "" {
			break
		}
		pageToken = out.NextPageToken
	}
	id, err := c.labelID(ctx)
	if err != nil {
		return nil, err
	}
	var visible []keep.Note
	for _, w := range all {
		if w.Trashed || w.Archived {
			continue
		}
		n, err := toNote(w)
		if err != nil {
			return nil, err
		}
		visible = append(visible, n)
	}
	if c.filter.label != "" && len(visible) > 0 && !anyNoteHasLabels(visible) {
		return nil, fmt.Errorf("keep workspace: label filter %q cannot be verified because notes carry no label metadata (published Keep REST v1 omits labels; see issue #29)", c.filter.label)
	}
	return keep.SelectNotes(visible, c.filter.label, id), nil
}

// getNote fetches one note by name.
func (c *Client) getNote(ctx context.Context, name string) (keep.Note, error) {
	var w wireNote
	if err := c.call(ctx, http.MethodGet, "/v1/"+name, nil, nil, &w); err != nil {
		return keep.Note{}, err
	}
	return toNote(w)
}

// visibleNote fetches one note by id for a page read. A missing note and
// one that left the visible set since Pages listed it (trashed or
// archived) both read as "no page", like a title that matches nothing.
func (c *Client) visibleNote(ctx context.Context, id string) (*wireNote, error) {
	var w wireNote
	if err := c.call(ctx, http.MethodGet, "/v1/"+id, nil, nil, &w); err != nil {
		if apiErr, ok := errors.AsType[*keep.APIError](err); ok && apiErr.StatusCode == http.StatusNotFound {
			return nil, nil
		}
		return nil, err
	}
	if w.Trashed || w.Archived {
		return nil, nil
	}
	return &w, nil
}

// Ping probes whether the API answers at all.
func (c *Client) Ping(ctx context.Context) error {
	q := url.Values{}
	q.Set("pageSize", "1")
	var out wireListOut
	if err := c.call(ctx, http.MethodGet, "/v1/notes", q, nil, &out); err != nil {
		return err
	}
	return nil
}

// Pages lists every visible note as a page.
func (c *Client) Pages(ctx context.Context) ([]*graph.Page, error) {
	notes, err := c.listNotes(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*graph.Page, 0, len(notes))
	for _, n := range notes {
		out = append(out, keep.NoteToPage(n))
	}
	return out, nil
}

// Page returns one note's page, or nil when no note carries the title.
// A known note id (uuid) fetches the note directly; an empty uuid falls
// back to a title lookup over the full note list.
func (c *Client) Page(ctx context.Context, uuid, name string) (*graph.Page, error) {
	if uuid != "" {
		w, err := c.visibleNote(ctx, uuid)
		if err != nil || w == nil {
			return nil, err
		}
		n, err := toNote(*w)
		if err != nil {
			return nil, err
		}
		return keep.NoteToPage(n), nil
	}
	notes, err := c.listNotes(ctx)
	if err != nil {
		return nil, err
	}
	n, err := keep.FindByTitle(notes, name)
	if err != nil {
		if err == keep.ErrNotFound {
			return nil, nil
		}
		return nil, err
	}
	return keep.NoteToPage(n), nil
}

// Tree returns a note's block tree; nil when the note is missing or
// holds no blocks. A known note id (uuid) fetches the note directly; an
// empty uuid falls back to a title lookup over the full note list.
func (c *Client) Tree(ctx context.Context, uuid, name string) ([]*graph.Block, error) {
	if uuid != "" {
		w, err := c.visibleNote(ctx, uuid)
		if err != nil || w == nil {
			return nil, err
		}
		n, err := toNote(*w)
		if err != nil {
			return nil, err
		}
		tree := keep.NoteToTree(n)
		if len(tree) == 0 {
			return nil, nil
		}
		return tree, nil
	}
	notes, err := c.listNotes(ctx)
	if err != nil {
		return nil, err
	}
	n, err := keep.FindByTitle(notes, name)
	if err != nil {
		if err == keep.ErrNotFound {
			return nil, nil
		}
		return nil, err
	}
	full, err := c.getNote(ctx, n.ID)
	if err != nil {
		return nil, err
	}
	tree := keep.NoteToTree(full)
	if len(tree) == 0 {
		return nil, nil
	}
	return tree, nil
}

// CreatePage creates a text note titled name. Only the Time Maps
// bootstrap calls this, and the Time Maps note is always a text note.
func (c *Client) CreatePage(ctx context.Context, name string) (*graph.Page, error) {
	var w wireNote
	in := wireNote{Title: name, Body: &wireBody{Text: &wireText{}}}
	if err := c.call(ctx, http.MethodPost, "/v1/notes", nil, in, &w); err != nil {
		return nil, err
	}
	if strings.TrimSpace(w.Name) == "" {
		return nil, fmt.Errorf("keep workspace: create note %q returned no resource name", name)
	}
	n, err := toNote(w)
	if err != nil {
		return nil, err
	}
	return keep.NoteToPage(n), nil
}

func errNoteUpdateUnsupported(op string) error {
	return fmt.Errorf("keep workspace: %s: note updates are unsupported by the published Keep REST API v1 (no notes.patch endpoint); see issue #29", op)
}

// AppendBlock reports that note updates are unsupported on the published Keep
// REST API v1.
func (c *Client) AppendBlock(context.Context, string, string) (*graph.Block, error) {
	return nil, errNoteUpdateUnsupported("append block")
}

// UpdateBlock reports that note updates are unsupported on the published Keep
// REST API v1.
func (c *Client) UpdateBlock(context.Context, string, string) error {
	return errNoteUpdateUnsupported("update block")
}

// DeleteBlock reports that note updates are unsupported on the published Keep
// REST API v1.
func (c *Client) DeleteBlock(context.Context, string) error {
	return errNoteUpdateUnsupported("delete block")
}

// InsertBlock reports that note updates are unsupported on the published Keep
// REST API v1.
func (c *Client) InsertBlock(context.Context, string, string) (*graph.Block, error) {
	return nil, errNoteUpdateUnsupported("insert block")
}

// SetBlockProperty reports that note updates are unsupported on the published
// Keep REST API v1.
func (c *Client) SetBlockProperty(context.Context, string, string, any) error {
	return errNoteUpdateUnsupported("set block property")
}
