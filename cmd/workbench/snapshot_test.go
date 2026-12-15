package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"team-workbench-bot/internal/core"
)

func TestSnapshotRestoresTicketsAndAuditFromWAL(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	from, to := filepath.Join(dir, "live.db"), filepath.Join(dir, "rehearsal.db")
	projects := []core.Project{{ID: "ops", Name: "Ops", Membership: "list", Members: []string{"owner"}}}
	active, err := core.Open(from, projects, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer active.DB.Close()
	if _, err := active.DB.Exec("PRAGMA journal_mode=WAL; PRAGMA wal_autocheckpoint=0"); err != nil {
		t.Fatal(err)
	}
	create := func(title string) {
		t.Helper()
		fields := core.Fields{Title: title, Description: "synthetic", Priority: "P2", Due: "不限", Acceptance: "read"}
		d, err := active.Begin(ctx, "owner", "ops", core.Source{}, fields, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := active.Confirm(ctx, "owner", d.ID, 0, d.Revision); err != nil {
			t.Fatal(err)
		}
	}
	create("before backup")
	if info, err := os.Stat(from + "-wal"); err != nil || info.Size() == 0 {
		t.Fatal("expected live WAL", err)
	}
	if err := sqliteSnapshot(ctx, from, to); err != nil {
		t.Fatal(err)
	}
	create("later write")
	if err := sqliteSnapshot(ctx, from, to); err == nil {
		t.Fatal("overwrote previous backup")
	}
	restore, err := core.Open(to, projects, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer restore.DB.Close()
	list, err := restore.List(ctx, "owner", "ops")
	if err != nil || len(list) != 1 {
		t.Fatalf("restored tickets: %v %v", list, err)
	}
	row, log, err := restore.Get(ctx, "owner", list[0].ID)
	if err != nil || row.Fields.Title != "before backup" || len(log) != 1 || log[0].Kind != "create" {
		t.Fatalf("restored ticket/audit: %v %v %v", row, log, err)
	}
	if info, err := os.Stat(to); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("snapshot permissions: %v %v", info, err)
	}
}

func TestInvalidSnapshotNeverPublishes(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "not-sqlite"), filepath.Join(dir, "never.db")
	if err := os.WriteFile(from, []byte("Not SQLite"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, filename := range []string{from, from + "-missing"} {
		if sqliteSnapshot(context.Background(), filename, to) == nil {
			t.Fatal("invalid source accepted")
		}
		if _, err := os.Stat(to); !os.IsNotExist(err) {
			t.Fatal("partial snapshot published", err)
		}
	}
}
