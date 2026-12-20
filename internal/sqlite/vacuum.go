package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
)

// VacuumResult reports one database's file size before and after VACUUM.
type VacuumResult struct {
	Path        string
	BeforeBytes int64
	AfterBytes  int64
}

// Vacuum runs SQLite VACUUM on an existing database file and reports its
// before and after file sizes. A missing file is an error and is never
// created; a corrupt file is reported without replacing it.
func Vacuum(ctx context.Context, path string) (VacuumResult, error) {
	if strings.TrimSpace(path) == "" {
		return VacuumResult{}, fmt.Errorf("sqlite tasks: no path")
	}
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return VacuumResult{}, fmt.Errorf("sqlite tasks %s: database file not found", path)
		}
		return VacuumResult{}, fmt.Errorf("sqlite tasks %s: %w", path, err)
	}
	if info.IsDir() {
		return VacuumResult{}, fmt.Errorf("sqlite tasks %s: path is a directory", path)
	}
	before := info.Size()

	db, err := sql.Open("sqlite", path)
	if err != nil {
		return VacuumResult{}, fmt.Errorf("sqlite tasks %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, "PRAGMA busy_timeout = 5000"); err != nil {
		_ = db.Close()
		return VacuumResult{}, fmt.Errorf("sqlite tasks %s: vacuum: %w", path, err)
	}
	if _, err := db.ExecContext(ctx, "VACUUM"); err != nil {
		_ = db.Close()
		return VacuumResult{}, fmt.Errorf("sqlite tasks %s: vacuum: %w", path, err)
	}
	if err := db.Close(); err != nil {
		return VacuumResult{}, fmt.Errorf("sqlite tasks %s: close after vacuum: %w", path, err)
	}
	afterInfo, err := os.Stat(path)
	if err != nil {
		return VacuumResult{}, fmt.Errorf("sqlite tasks %s: stat after vacuum: %w", path, err)
	}
	return VacuumResult{Path: path, BeforeBytes: before, AfterBytes: afterInfo.Size()}, nil
}
