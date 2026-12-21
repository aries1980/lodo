package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/aries1980/lodo/internal/graph"
	"github.com/aries1980/lodo/internal/parse"
)

// CreatePage inserts one task list with a generated UUID. Duplicate names
// (case-insensitive) are refused.
func (c *Client) CreatePage(ctx context.Context, name string) (*graph.Page, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("sqlite tasks: create page: name is required")
	}
	id := newUUID()
	if _, err := c.db.ExecContext(ctx,
		`INSERT INTO task_lists(id, name, properties) VALUES(?, ?, '{}')`, id, name,
	); err != nil {
		var existing string
		checkErr := c.db.QueryRowContext(ctx, `SELECT id FROM task_lists WHERE name = ? COLLATE NOCASE`, name).Scan(&existing)
		if checkErr == nil {
			return nil, fmt.Errorf("sqlite tasks: page %q already exists", name)
		}
		return nil, fmt.Errorf("sqlite tasks: create page %q: %w", name, err)
	}
	return &graph.Page{Name: name, UUID: id}, nil
}

func findWritablePage(ctx context.Context, q queryer, page string) (*listRecord, error) {
	page = strings.TrimSpace(page)
	rec, err := findList(ctx, q, "", page)
	if err != nil || rec != nil {
		return rec, err
	}
	rec, err = findList(ctx, q, page, "")
	if err != nil || rec != nil {
		return rec, err
	}
	return nil, fmt.Errorf("sqlite tasks: page %q not found", page)
}

// AppendBlock appends one top-level block to a task list with max(position)+1.
func (c *Client) AppendBlock(ctx context.Context, page, content string) (*graph.Block, error) {
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("sqlite tasks: append block: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	rec, err := findWritablePage(ctx, tx, page)
	if err != nil {
		return nil, fmt.Errorf("sqlite tasks: append block: %w", err)
	}
	var next int
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(position), -1) + 1 FROM blocks WHERE list_id = ? AND parent_id IS NULL`,
		rec.ID,
	).Scan(&next); err != nil {
		return nil, fmt.Errorf("sqlite tasks: append block to %q: %w", rec.Name, err)
	}
	id := newUUID()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO blocks(id, list_id, parent_id, position, content) VALUES(?, ?, NULL, ?, ?)`,
		id, rec.ID, next, content,
	); err != nil {
		return nil, fmt.Errorf("sqlite tasks: append block to %q: %w", rec.Name, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("sqlite tasks: append block to %q: %w", rec.Name, err)
	}
	return blockFromContent(id, content), nil
}

// UpdateBlock replaces one block's content in place.
func (c *Client) UpdateBlock(ctx context.Context, uuid, content string) error {
	res, err := c.db.ExecContext(ctx, `UPDATE blocks SET content = ? WHERE id = ?`, content, uuid)
	if err != nil {
		return fmt.Errorf("sqlite tasks: update block %s: %w", uuid, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("sqlite tasks: update block %s: %w", uuid, err)
	}
	if n == 0 {
		return fmt.Errorf("sqlite tasks: update block %s: block not found", uuid)
	}
	return nil
}

// UpdateBlockIfUnchanged replaces a block's content only when the stored
// content still equals expectedContent. The check and write run in one
// transaction, so a concurrent writer cannot be overwritten between them.
func (c *Client) UpdateBlockIfUnchanged(ctx context.Context, uuid, content, expectedContent string) error {
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite tasks: update block %s: %w", uuid, err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx,
		`UPDATE blocks SET content = ? WHERE id = ? AND content = ?`,
		content, uuid, expectedContent,
	)
	if err != nil {
		return fmt.Errorf("sqlite tasks: update block %s: %w", uuid, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("sqlite tasks: update block %s: %w", uuid, err)
	}
	if n == 0 {
		var exists int
		queryErr := tx.QueryRowContext(ctx, `SELECT 1 FROM blocks WHERE id = ?`, uuid).Scan(&exists)
		if errors.Is(queryErr, sql.ErrNoRows) {
			return fmt.Errorf("sqlite tasks: update block %s: %w: block not found", uuid, graph.ErrWriteConflict)
		}
		if queryErr != nil {
			return fmt.Errorf("sqlite tasks: update block %s: %w", uuid, queryErr)
		}
		return fmt.Errorf("sqlite tasks: update block %s: %w: content changed", uuid, graph.ErrWriteConflict)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite tasks: update block %s: %w", uuid, err)
	}
	return nil
}

// DeleteBlock removes one block and, through the schema cascade, its
// descendants.
func (c *Client) DeleteBlock(ctx context.Context, uuid string) error {
	res, err := c.db.ExecContext(ctx, `DELETE FROM blocks WHERE id = ?`, uuid)
	if err != nil {
		return fmt.Errorf("sqlite tasks: delete block %s: %w", uuid, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("sqlite tasks: delete block %s: %w", uuid, err)
	}
	if n == 0 {
		return fmt.Errorf("sqlite tasks: delete block %s: block not found", uuid)
	}
	return nil
}

// DeleteBlockIfUnchanged removes one block and its descendants only when the
// stored content still equals expectedContent. The check and delete run in one
// transaction, so a concurrent writer cannot be overwritten between them.
func (c *Client) DeleteBlockIfUnchanged(ctx context.Context, uuid, expectedContent string) error {
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite tasks: delete block %s: %w", uuid, err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx,
		`DELETE FROM blocks WHERE id = ? AND content = ?`,
		uuid, expectedContent,
	)
	if err != nil {
		return fmt.Errorf("sqlite tasks: delete block %s: %w", uuid, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("sqlite tasks: delete block %s: %w", uuid, err)
	}
	if n == 0 {
		var exists int
		queryErr := tx.QueryRowContext(ctx, `SELECT 1 FROM blocks WHERE id = ?`, uuid).Scan(&exists)
		if errors.Is(queryErr, sql.ErrNoRows) {
			return fmt.Errorf("sqlite tasks: delete block %s: %w: block not found", uuid, graph.ErrWriteConflict)
		}
		if queryErr != nil {
			return fmt.Errorf("sqlite tasks: delete block %s: %w", uuid, queryErr)
		}
		return fmt.Errorf("sqlite tasks: delete block %s: %w: content changed", uuid, graph.ErrWriteConflict)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite tasks: delete block %s: %w", uuid, err)
	}
	return nil
}

// InsertBlock inserts one block as the last child of parentUUID with
// max(position)+1 among its siblings.
func (c *Client) InsertBlock(ctx context.Context, parentUUID, content string) (*graph.Block, error) {
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("sqlite tasks: insert block: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var listID string
	err = tx.QueryRowContext(ctx, `SELECT list_id FROM blocks WHERE id = ?`, parentUUID).Scan(&listID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("sqlite tasks: insert block: parent %s not found", parentUUID)
	}
	if err != nil {
		return nil, fmt.Errorf("sqlite tasks: insert block: read parent %s: %w", parentUUID, err)
	}
	var next int
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(position), -1) + 1 FROM blocks WHERE list_id = ? AND parent_id = ?`,
		listID, parentUUID,
	).Scan(&next); err != nil {
		return nil, fmt.Errorf("sqlite tasks: insert block under %s: %w", parentUUID, err)
	}
	id := newUUID()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO blocks(id, list_id, parent_id, position, content) VALUES(?, ?, ?, ?, ?)`,
		id, listID, parentUUID, next, content,
	); err != nil {
		return nil, fmt.Errorf("sqlite tasks: insert block under %s: %w", parentUUID, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("sqlite tasks: insert block under %s: %w", parentUUID, err)
	}
	return blockFromContent(id, content), nil
}

// SetBlockProperty sets or replaces one key:: value line in a block's raw
// content inside a transaction. Supported values are strings, booleans and
// numbers.
func (c *Client) SetBlockProperty(ctx context.Context, uuid, key string, value any) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return fmt.Errorf("sqlite tasks: set property on block %s: key is required", uuid)
	}
	text, ok := parse.PropValueText(value)
	if !ok {
		return fmt.Errorf("sqlite tasks: set property %s on block %s: unsupported value type %T", key, uuid, value)
	}
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite tasks: set property %s on block %s: %w", key, uuid, err)
	}
	defer func() { _ = tx.Rollback() }()
	var content string
	err = tx.QueryRowContext(ctx, `SELECT content FROM blocks WHERE id = ?`, uuid).Scan(&content)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("sqlite tasks: set property %s on block %s: block not found", key, uuid)
	}
	if err != nil {
		return fmt.Errorf("sqlite tasks: set property %s on block %s: %w", key, uuid, err)
	}
	updated := parse.SetPropLineText(content, key, text)
	if _, err := tx.ExecContext(ctx, `UPDATE blocks SET content = ? WHERE id = ?`, updated, uuid); err != nil {
		return fmt.Errorf("sqlite tasks: set property %s on block %s: %w", key, uuid, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite tasks: set property %s on block %s: %w", key, uuid, err)
	}
	return nil
}

func blockFromContent(id, content string) *graph.Block {
	props := parse.PropsFromContent(content)
	if len(props) == 0 {
		props = nil
	}
	return &graph.Block{
		UUID:      id,
		Content:   content,
		Marker:    parse.MarkerFromContent(content),
		PropsText: props,
	}
}
