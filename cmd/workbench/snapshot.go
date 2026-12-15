package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

func snapshotCommand(args []string) error {
	fs := flag.NewFlagSet("snapshot", flag.ContinueOnError)
	from := fs.String("db", "", "existing SQLite database")
	to := fs.String("out", "", "new snapshot path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *from == "" || *to == "" || fs.NArg() != 0 {
		return errors.New("usage: workbench snapshot -db EXISTING -out NEW")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return sqliteSnapshot(ctx, *from, *to)
}

func sqliteReadOnly(path string) (*sql.DB, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	uri := url.URL{Scheme: "file", Path: filepath.ToSlash(path), RawQuery: "mode=ro&_pragma=busy_timeout%285000%29"}
	return sql.Open("sqlite", uri.String())
}

func sqliteSnapshot(ctx context.Context, from, to string) error {
	info, err := os.Stat(from)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("source must be a nonempty database file")
	}
	if _, err := os.Lstat(to); !os.IsNotExist(err) {
		if err != nil {
			return err
		}
		return errors.New("destination already exists")
	}
	dir, err := os.MkdirTemp(filepath.Dir(to), ".workbench-snapshot-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	candidate := filepath.Join(dir, "snapshot.sqlite")
	db, err := sqliteReadOnly(from)
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", candidate); err != nil {
		return fmt.Errorf("create snapshot: %w", err)
	}
	verified, err := sqliteReadOnly(candidate)
	if err != nil {
		return err
	}
	var result string
	verifyErr := verified.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&result)
	verified.Close()
	if verifyErr != nil {
		return fmt.Errorf("verify snapshot: %w", verifyErr)
	}
	if result != "ok" {
		return errors.New("snapshot failed SQLite integrity check")
	}
	if err := os.Chmod(candidate, 0600); err != nil {
		return err
	}
	f, err := os.OpenFile(candidate, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Atomically publish a complete file without overwriting a racing destination.
	return os.Link(candidate, to)
}
