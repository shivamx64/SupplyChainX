package tests

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/database"
)

func TestMigrationsUpDownUp(t *testing.T) {
	const dbName = "supplychainx_test_migrations"
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	if _, err := testAdmin.Exec(ctx, `DROP DATABASE IF EXISTS `+dbName+` WITH (FORCE)`); err != nil {
		t.Fatalf("drop migration db: %v", err)
	}
	if _, err := testAdmin.Exec(ctx, `CREATE DATABASE `+dbName); err != nil {
		t.Fatalf("create migration db: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		_, _ = testAdmin.Exec(cleanupCtx, `DROP DATABASE IF EXISTS `+dbName+` WITH (FORCE)`)
	})

	dsn, err := withDatabase(testDSN, dbName)
	if err != nil {
		t.Fatal(err)
	}

	if err := database.Migrate(dsn); err != nil {
		t.Fatalf("migrate up: %v", err)
	}
	if !tableExists(t, dsn, "users") {
		t.Fatal("users table missing after migrate up")
	}
	if !tableExists(t, dsn, "scan_stages") {
		t.Fatal("scan_stages table missing after migrate up")
	}

	if err := database.MigrateDown(dsn); err != nil {
		t.Fatalf("migrate down: %v", err)
	}
	if tableExists(t, dsn, "users") {
		t.Fatal("users table still exists after migrate down")
	}

	if err := database.Migrate(dsn); err != nil {
		t.Fatalf("migrate up again: %v", err)
	}
	if !tableExists(t, dsn, "users") {
		t.Fatal("users table missing after second migrate up")
	}
}

func tableExists(t *testing.T, dsn, table string) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	var exists bool
	if err := conn.QueryRow(ctx, fmt.Sprintf(`SELECT to_regclass('public.%s') IS NOT NULL`, table)).Scan(&exists); err != nil {
		t.Fatalf("check table %s: %v", table, err)
	}
	return exists
}
