// Package sqlite implements the task backend seam (internal/graph, ADR 0026)
// over a local SQLite database (ADR 0028). Each task list row is a Page and
// each block row is a Block whose content is raw markdown, so hierarchy,
// properties, markers and Time Maps behave like Logseq. The task database is
// separate from the disposable Schedule state in internal/store.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"uuid"

	_ "modernc.org/sqlite"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/jsonx"
	"github.com/aries1980/lodo/internal/parse"
)

// Backend is the run.Source.Backend id for a SQLite task source.
const Backend = "sqlite"

// schemaVersion is the PRAGMA user_version this package creates and reads.
const schemaVersion = 1

const uuidDefaultExpr = `(lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', abs(random()) % 4 + 1, 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6))))`

const schema = `
CREATE TABLE IF NOT EXISTS task_lists (
  id TEXT PRIMARY KEY DEFAULT ` + uuidDefaultExpr + `,
  name TEXT NOT NULL UNIQUE COLLATE NOCASE,
  properties TEXT NOT NULL DEFAULT '{}'
);
CREATE TABLE IF NOT EXISTS blocks (
  seq INTEGER PRIMARY KEY AUTOINCREMENT,
  id TEXT NOT NULL UNIQUE DEFAULT ` + uuidDefaultExpr + `,
  list_id TEXT NOT NULL REFERENCES task_lists(id) ON DELETE CASCADE,
  parent_id TEXT REFERENCES blocks(id) ON DELETE CASCADE,
  position INTEGER NOT NULL DEFAULT 0,
  content TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS blocks_list_parent_position
  ON blocks(list_id, parent_id, position);`

// Client wraps one task database file.
type Client struct {
	db   *sql.DB
	path string
}

// Open creates the parent directory if needed, opens the SQLite file at path,
// creates the schema when user_version is 0, and refuses a future schema
// version with a clear error.
func Open(path string) (*Client, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("sqlite tasks: no path")
	}
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("sqlite tasks directory %s: %w", dir, err)
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("sqlite tasks %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	c := &Client{db: db, path: path}
	if err := c.configure(); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := c.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return c, nil
}

func (c *Client) configure() error {
	for _, pragma := range []string{"PRAGMA foreign_keys = ON", "PRAGMA busy_timeout = 5000"} {
		if _, err := c.db.Exec(pragma); err != nil {
			return fmt.Errorf("sqlite tasks %s: %s: %w", c.path, pragma, err)
		}
	}
	return nil
}

func (c *Client) migrate() error {
	var version int
	if err := c.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return fmt.Errorf("sqlite tasks %s: read schema version: %w", c.path, err)
	}
	switch {
	case version > schemaVersion:
		return fmt.Errorf("sqlite tasks %s: schema version %d is newer than supported %d; upgrade lodo before opening this database", c.path, version, schemaVersion)
	case version == schemaVersion:
		return nil
	case version == 0:
		if _, err := c.db.Exec(schema); err != nil {
			return fmt.Errorf("sqlite tasks %s: create schema: %w", c.path, err)
		}
		if _, err := c.db.Exec(fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
			return fmt.Errorf("sqlite tasks %s: set schema version: %w", c.path, err)
		}
		return nil
	default:
		return fmt.Errorf("sqlite tasks %s: unsupported schema version %d", c.path, version)
	}
}

// Close releases the database file.
func (c *Client) Close() error {
	return c.db.Close()
}

// Path returns the database file path this client opened.
func (c *Client) Path() string { return c.path }

// Ping checks that the database answers and the task list table is readable.
func (c *Client) Ping(ctx context.Context) error {
	var one int
	if err := c.db.QueryRowContext(ctx, `SELECT 1 FROM task_lists LIMIT 1`).Scan(&one); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("sqlite tasks %s: ping: %w", c.path, err)
	}
	return nil
}

type queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type listRecord struct {
	ID         string
	Name       string
	Properties map[string]any
}

func decodeProperties(raw string) (map[string]any, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	var props map[string]any
	if err := jsonx.Unmarshal([]byte(raw), &props); err != nil {
		return nil, fmt.Errorf("decode properties: %w", err)
	}
	if len(props) == 0 {
		return nil, nil
	}
	return props, nil
}

func findList(ctx context.Context, q queryer, uuid, name string) (*listRecord, error) {
	if uid := strings.TrimSpace(uuid); uid != "" {
		var rec listRecord
		var raw string
		err := q.QueryRowContext(ctx, `SELECT id, name, properties FROM task_lists WHERE id = ?`, uid).Scan(&rec.ID, &rec.Name, &raw)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("sqlite tasks: read page %s: %w", uid, err)
		}
		props, err := decodeProperties(raw)
		if err != nil {
			return nil, fmt.Errorf("sqlite tasks: page %s: %w", rec.Name, err)
		}
		rec.Properties = props
		return &rec, nil
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil
	}
	rows, err := q.QueryContext(ctx, `SELECT id, name, properties FROM task_lists WHERE name = ? COLLATE NOCASE`, name)
	if err != nil {
		return nil, fmt.Errorf("sqlite tasks: find page %q: %w", name, err)
	}
	defer func() { _ = rows.Close() }()
	var found *listRecord
	count := 0
	for rows.Next() {
		var rec listRecord
		var raw string
		if err := rows.Scan(&rec.ID, &rec.Name, &raw); err != nil {
			return nil, fmt.Errorf("sqlite tasks: scan page %q: %w", name, err)
		}
		count++
		if count > 1 {
			continue
		}
		props, err := decodeProperties(raw)
		if err != nil {
			return nil, fmt.Errorf("sqlite tasks: page %s: %w", rec.Name, err)
		}
		rec.Properties = props
		found = &rec
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite tasks: find page %q: %w", name, err)
	}
	if count > 1 {
		return nil, fmt.Errorf("sqlite tasks: %d task lists match name %q; names must be unique case-insensitively", count, name)
	}
	return found, nil
}

// Pages lists every task list as a graph Page.
func (c *Client) Pages(ctx context.Context) ([]*graph.Page, error) {
	rows, err := c.db.QueryContext(ctx, `SELECT id, name, properties FROM task_lists ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, fmt.Errorf("sqlite tasks: list pages: %w", err)
	}
	defer func() { _ = rows.Close() }()
	pages := make([]*graph.Page, 0)
	for rows.Next() {
		var id, name, raw string
		if err := rows.Scan(&id, &name, &raw); err != nil {
			return nil, fmt.Errorf("sqlite tasks: scan page: %w", err)
		}
		props, err := decodeProperties(raw)
		if err != nil {
			return nil, fmt.Errorf("sqlite tasks: page %s: %w", name, err)
		}
		pages = append(pages, &graph.Page{Name: name, UUID: id, Properties: props})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite tasks: list pages: %w", err)
	}
	return pages, nil
}

// Page returns one task list, or nil when it does not exist.
func (c *Client) Page(ctx context.Context, uuid, name string) (*graph.Page, error) {
	rec, err := findList(ctx, c.db, uuid, name)
	if err != nil || rec == nil {
		return nil, err
	}
	return &graph.Page{Name: rec.Name, UUID: rec.ID, Properties: rec.Properties}, nil
}

type blockRow struct {
	seq      int64
	id       string
	parentID string
	position int
	content  string
}

// Tree returns a task list's block tree with children nested in position, seq
// order. Missing or cross-list parents and parent cycles are errors.
func (c *Client) Tree(ctx context.Context, uuid, name string) ([]*graph.Block, error) {
	rec, err := findList(ctx, c.db, uuid, name)
	if err != nil || rec == nil {
		return nil, err
	}
	rows, err := c.db.QueryContext(ctx,
		`SELECT seq, id, parent_id, position, content FROM blocks WHERE list_id = ? ORDER BY position, seq`,
		rec.ID,
	)
	if err != nil {
		return nil, fmt.Errorf("sqlite tasks: read blocks of %q: %w", rec.Name, err)
	}
	defer func() { _ = rows.Close() }()
	var list []blockRow
	byID := map[string]blockRow{}
	for rows.Next() {
		var r blockRow
		var parent sql.NullString
		if err := rows.Scan(&r.seq, &r.id, &parent, &r.position, &r.content); err != nil {
			return nil, fmt.Errorf("sqlite tasks: scan block of %q: %w", rec.Name, err)
		}
		if parent.Valid {
			r.parentID = parent.String
		}
		list = append(list, r)
		byID[r.id] = r
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite tasks: read blocks of %q: %w", rec.Name, err)
	}
	_ = rows.Close()
	if len(list) == 0 {
		return nil, nil
	}
	for _, r := range list {
		if r.parentID == "" {
			continue
		}
		if _, ok := byID[r.parentID]; !ok {
			var otherList string
			err := c.db.QueryRowContext(ctx, `SELECT list_id FROM blocks WHERE id = ?`, r.parentID).Scan(&otherList)
			switch {
			case err == nil && otherList != rec.ID:
				return nil, fmt.Errorf("sqlite tasks: block %s references parent %s in another task list", r.id, r.parentID)
			case err == nil:
				return nil, fmt.Errorf("sqlite tasks: block %s references missing parent %s", r.id, r.parentID)
			case errors.Is(err, sql.ErrNoRows):
				return nil, fmt.Errorf("sqlite tasks: block %s references missing parent %s", r.id, r.parentID)
			default:
				return nil, fmt.Errorf("sqlite tasks: check parent of block %s: %w", r.id, err)
			}
		}
	}
	if err := checkParentCycles(list, byID); err != nil {
		return nil, err
	}
	blocks := make(map[string]*graph.Block, len(list))
	for _, r := range list {
		props := parse.PropsFromContent(r.content)
		if len(props) == 0 {
			props = nil
		}
		blocks[r.id] = &graph.Block{
			UUID:      r.id,
			Content:   r.content,
			Marker:    parse.MarkerFromContent(r.content),
			PropsText: props,
		}
	}
	var roots []*graph.Block
	for _, r := range list {
		b := blocks[r.id]
		if r.parentID == "" {
			roots = append(roots, b)
			continue
		}
		parent := blocks[r.parentID]
		parent.Children = append(parent.Children, b)
	}
	if len(roots) == 0 {
		return nil, nil
	}
	return roots, nil
}

func checkParentCycles(rows []blockRow, byID map[string]blockRow) error {
	state := make(map[string]uint8, len(rows))
	for _, r := range rows {
		if state[r.id] == 2 {
			continue
		}
		var path []string
		cur := r.id
		for cur != "" {
			if state[cur] == 1 {
				start := 0
				for i, id := range path {
					if id == cur {
						start = i
						break
					}
				}
				cycle := append(append([]string(nil), path[start:]...), cur)
				return fmt.Errorf("sqlite tasks: block parent cycle: %s", strings.Join(cycle, " -> "))
			}
			if state[cur] == 2 {
				break
			}
			state[cur] = 1
			path = append(path, cur)
			cur = byID[cur].parentID
		}
		for _, id := range path {
			state[id] = 2
		}
	}
	return nil
}

func newUUID() string {
	return uuid.NewV4().String()
}
