package personal

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// node is one mobile-API node, decoded into the fields Lodo reads and writes
// while retaining the original JSON so unknown fields (labels, collaborators,
// attachments, reminders) survive a write-back unchanged.
type node struct {
	raw map[string]json.RawMessage

	id              string
	kind            string
	typ             string
	parentID        string
	hasParent       bool
	serverID        string
	baseVersion     string
	sortValue       int64
	text            string
	title           string
	color           string
	checked         bool
	superListItemID string
	isArchived      bool
	isPinned        bool
	timestamps      nodeTimestamps
	labels          []labelRef
}

type labelRef struct {
	LabelID string `json:"labelId"`
	Deleted string `json:"deleted,omitempty"`
}

type nodeTimestamps struct {
	Kind       string `json:"kind,omitempty"`
	Created    string `json:"created,omitempty"`
	Updated    string `json:"updated,omitempty"`
	UserEdited string `json:"userEdited,omitempty"`
	Deleted    string `json:"deleted,omitempty"`
	Trashed    string `json:"trashed,omitempty"`
}

type nodeSettings struct {
	NewListItemPlacement   string `json:"newListItemPlacement"`
	GraveyardState         string `json:"graveyardState"`
	CheckedListItemsPolicy string `json:"checkedListItemsPolicy"`
}

func parseNode(raw map[string]json.RawMessage) (*node, error) {
	n := &node{raw: raw}
	if err := n.reparse(); err != nil {
		return nil, err
	}
	if n.id == "" {
		return nil, fmt.Errorf("keep personal: node has no id")
	}
	return n, nil
}

func (n *node) reparse() error {
	n.id = rawString(n.raw["id"])
	n.kind = rawString(n.raw["kind"])
	n.typ = rawString(n.raw["type"])
	n.parentID = rawString(n.raw["parentId"])
	_, n.hasParent = n.raw["parentId"]
	n.serverID = rawScalar(n.raw["serverId"])
	n.baseVersion = rawScalar(n.raw["baseVersion"])
	n.sortValue = rawInt(n.raw["sortValue"])
	n.text = rawString(n.raw["text"])
	n.title = rawString(n.raw["title"])
	n.color = rawString(n.raw["color"])
	n.checked = rawBool(n.raw["checked"])
	n.superListItemID = rawString(n.raw["superListItemId"])
	n.isArchived = rawBool(n.raw["isArchived"])
	n.isPinned = rawBool(n.raw["isPinned"])
	n.timestamps = nodeTimestamps{}
	if raw := n.raw["timestamps"]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &n.timestamps); err != nil {
			return fmt.Errorf("keep personal: node %s timestamps: %w", n.id, err)
		}
	}
	n.labels = nil
	if raw := n.raw["labelIds"]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &n.labels); err != nil {
			return fmt.Errorf("keep personal: node %s labels: %w", n.id, err)
		}
	}
	return nil
}

func (n *node) apply(raw map[string]json.RawMessage) error {
	for k, v := range raw {
		n.raw[k] = v
	}
	return n.reparse()
}

func cloneRaw(raw map[string]json.RawMessage) map[string]json.RawMessage {
	if raw == nil {
		return nil
	}
	out := make(map[string]json.RawMessage, len(raw))
	for k, v := range raw {
		out[k] = append(json.RawMessage(nil), v...)
	}
	return out
}

// clone returns an independent staged copy of a node. Writes mutate the copy
// and only apply it to the cache after the server acknowledges the change.
func (n *node) clone() (*node, error) {
	if n == nil {
		return nil, nil
	}
	return parseNode(cloneRaw(n.raw))
}

func (n *node) setText(v string) {
	n.text = v
	n.set("text", v)
}

func (n *node) setChecked(v bool) {
	n.checked = v
	n.set("checked", v)
}

func (n *node) setSuperListItemID(v string) {
	n.superListItemID = v
	n.set("superListItemId", v)
}

func (n *node) setTimestamps(v nodeTimestamps) {
	n.timestamps = v
	n.set("timestamps", v)
}

func (n *node) set(key string, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	n.raw[key] = data
}

func (n *node) deleted() bool {
	return nonZeroTime(n.timestamps.Deleted)
}

func (n *node) trashed() bool {
	return nonZeroTime(n.timestamps.Trashed)
}

func (n *node) isList() bool   { return n.typ == "LIST" }
func (n *node) isNote() bool   { return n.typ == "NOTE" }
func (n *node) isItem() bool   { return n.typ == "LIST_ITEM" }
func (n *node) topLevel() bool { return n.parentID == "root" || n.parentID == "" }

func (n *node) labelIDs() []string {
	var out []string
	for _, l := range n.labels {
		if nonZeroTime(l.Deleted) {
			continue
		}
		if l.LabelID != "" {
			out = append(out, l.LabelID)
		}
	}
	return out
}

func rawString(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	return rawScalar(raw)
}

func rawScalar(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	return strings.Trim(strings.TrimSpace(string(raw)), `"`)
}

func rawInt(raw json.RawMessage) int64 {
	s := rawScalar(raw)
	if s == "" {
		return 0
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return int64(f)
	}
	return 0
}

func rawBool(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	return s == "true" || s == `"true"`
}

func nonZeroTime(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" || s == "null" {
		return false
	}
	return !strings.HasPrefix(s, "1970-01-01T00:00:00")
}

func timestamp(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000000Z")
}

func newID(now time.Time) string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%x.0000000000000000", now.UnixMilli())
	}
	return fmt.Sprintf("%x.%016x", now.UnixMilli(), binary.BigEndian.Uint64(b[:]))
}

func newSort() int64 {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return time.Now().UnixNano() % 9_000_000_000
	}
	v := binary.BigEndian.Uint64(b[:]) % 9_000_000_000
	return int64(v) + 1_000_000_000
}

func defaultTimestamps(now time.Time) nodeTimestamps {
	ts := timestamp(now)
	return nodeTimestamps{Kind: "notes#timestamps", Created: ts, Updated: ts, UserEdited: ts}
}

func defaultSettings() nodeSettings {
	return nodeSettings{
		NewListItemPlacement:   "BOTTOM",
		GraveyardState:         "COLLAPSED",
		CheckedListItemsPolicy: "GRAVEYARD",
	}
}

func newNoteNode(id, title string, now time.Time) (*node, error) {
	settings := defaultSettings()
	raw, err := json.Marshal(map[string]any{
		"id":               id,
		"kind":             "notes#node",
		"type":             "NOTE",
		"parentId":         "root",
		"sortValue":        newSort(),
		"text":             "",
		"timestamps":       defaultTimestamps(now),
		"nodeSettings":     settings,
		"annotationsGroup": map[string]any{"kind": "notes#annotationsGroup"},
		"title":            title,
		"color":            "DEFAULT",
		"isArchived":       false,
		"isPinned":         false,
		"collaborators":    []any{},
		"labelIds":         []any{},
	})
	if err != nil {
		return nil, err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return parseNode(m)
}

func newItemNode(id, parentID, parentServerID, text string, checked bool, sortValue int64, now time.Time) (*node, error) {
	settings := defaultSettings()
	m := map[string]any{
		"id":               id,
		"kind":             "notes#node",
		"type":             "LIST_ITEM",
		"parentId":         parentID,
		"sortValue":        sortValue,
		"text":             text,
		"checked":          checked,
		"superListItemId":  "",
		"timestamps":       defaultTimestamps(now),
		"nodeSettings":     settings,
		"annotationsGroup": map[string]any{"kind": "notes#annotationsGroup"},
	}
	if parentServerID != "" {
		m["parentServerId"] = parentServerID
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return parseNode(out)
}
