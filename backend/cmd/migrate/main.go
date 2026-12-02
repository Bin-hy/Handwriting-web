package main

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"

	"handwriting/web/backend/migrations"
)

func main() {
	role := "all"
	if len(os.Args) > 1 {
		role = os.Args[1]
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	appliedAny := false
	if role == "all" || role == "license" {
		dsn := os.Getenv("LICENSE_DB_DSN")
		if dsn == "" {
			fatal("LICENSE_DB_DSN is required")
		}
		if err := migrate(ctx, dsn, "license"); err != nil {
			fatal("license migration: %v", err)
		}
		appliedAny = true
	}
	if role == "all" || role == "handwriting" {
		dsn := os.Getenv("HANDWRITING_DB_DSN")
		if dsn == "" {
			fatal("HANDWRITING_DB_DSN is required")
		}
		if err := migrate(ctx, dsn, "handwriting"); err != nil {
			fatal("handwriting migration: %v", err)
		}
		appliedAny = true
	}
	if !appliedAny {
		fatal("unknown role %q (use license, handwriting, or all)", role)
	}
}

func migrate(ctx context.Context, dsn, dir string) error {
	db, err := sql.Open("mysql", ensureMultiStatements(dsn))
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version VARCHAR(255) NOT NULL PRIMARY KEY,
		applied_at DATETIME(3) NOT NULL
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`); err != nil {
		return err
	}

	entries, err := fs.ReadDir(migrations.FS, dir)
	if err != nil {
		return err
	}
	var files []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sql") {
			files = append(files, entry.Name())
		}
	}
	sort.Strings(files)
	for _, name := range files {
		version := dir + "/" + name
		var exists int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, version).Scan(&exists); err != nil {
			return err
		}
		if exists > 0 {
			continue
		}
		body, err := migrations.FS.ReadFile(version)
		if err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, string(body)); err != nil {
			return fmt.Errorf("apply %s: %w", version, err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`, version, time.Now().UTC()); err != nil {
			return err
		}
		fmt.Println("applied", version)
	}
	return nil
}

func ensureMultiStatements(dsn string) string {
	if strings.Contains(dsn, "multiStatements=") {
		return dsn
	}
	if strings.Contains(dsn, "?") {
		return dsn + "&multiStatements=true"
	}
	return dsn + "?multiStatements=true"
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
