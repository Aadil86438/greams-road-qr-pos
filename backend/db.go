package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"database/sql/driver"
	"embed"
	"encoding/hex"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// Int64Array implements sql.Scanner and driver.Valuer for PostgreSQL BIGINT[] columns.
type Int64Array []int64

func (a *Int64Array) Scan(src any) error {
	if src == nil {
		*a = []int64{}
		return nil
	}
	var raw string
	switch v := src.(type) {
	case string:
		raw = v
	case []byte:
		raw = string(v)
	default:
		return fmt.Errorf("unsupported array scan type %T", src)
	}
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "{}" {
		*a = []int64{}
		return nil
	}
	raw = strings.TrimPrefix(strings.TrimSuffix(raw, "}"), "{")
	parts := strings.Split(raw, ",")
	out := make([]int64, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		n, err := strconv.ParseInt(p, 10, 64)
		if err != nil {
			return fmt.Errorf("parse array element %q: %w", p, err)
		}
		out = append(out, n)
	}
	*a = out
	return nil
}

func (a Int64Array) Value() (driver.Value, error) {
	if len(a) == 0 {
		return "{}", nil
	}
	parts := make([]string, len(a))
	for i, v := range a {
		parts[i] = strconv.FormatInt(v, 10)
	}
	return "{" + strings.Join(parts, ",") + "}", nil
}

//go:embed migrations/*.sql
var migrationFS embed.FS

// InitDatabase ensures the target database exists, opens a pooled connection,
// runs idempotent SQL migrations, and verifies readiness.
func InitDatabase(ctx context.Context, cfg Config) (*sql.DB, error) {
	if err := ensureDatabaseExists(ctx, cfg); err != nil {
		return nil, err
	}

	dsn := buildDSN(cfg, cfg.DBName)
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("open app database: %w", err)
	}

	db.SetMaxOpenConns(cfg.DBMaxOpenConns)
	db.SetMaxIdleConns(cfg.DBMaxIdleConns)
	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetConnMaxIdleTime(2 * time.Minute)

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping app database: %w", err)
	}

	if err := runMigrations(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("run migrations: %w", err)
	}

	return db, nil
}

func buildDSN(cfg Config, dbName string) string {
	parts := []string{
		fmt.Sprintf("host=%s", cfg.DBHost),
		fmt.Sprintf("port=%s", cfg.DBPort),
		fmt.Sprintf("user=%s", cfg.DBUser),
		fmt.Sprintf("dbname=%s", dbName),
		fmt.Sprintf("sslmode=%s", cfg.DBSSLMode),
	}
	if cfg.DBPassword != "" {
		parts = append(parts, fmt.Sprintf("password=%s", cfg.DBPassword))
	}
	return strings.Join(parts, " ")
}

func ensureDatabaseExists(ctx context.Context, cfg Config) error {
	maintDSN := buildDSN(cfg, cfg.DBMaintenanceDB)
	maintDB, err := sql.Open("pgx", maintDSN)
	if err != nil {
		return fmt.Errorf("open maintenance database: %w", err)
	}
	defer maintDB.Close()

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := maintDB.PingContext(pingCtx); err != nil {
		return fmt.Errorf("connect maintenance database: %w", err)
	}

	var exists bool
	err = maintDB.QueryRowContext(
		ctx,
		`SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname = $1)`,
		cfg.DBName,
	).Scan(&exists)
	if err != nil {
		return fmt.Errorf("check database existence: %w", err)
	}

	if exists {
		return nil
	}

	// CREATE DATABASE cannot run inside a transaction; quote identifier safely.
	safeIdent := `"` + strings.ReplaceAll(cfg.DBName, `"`, `""`) + `"`
	slog.Info("creating PostgreSQL database", "database", cfg.DBName)
	if _, err := maintDB.ExecContext(ctx, "CREATE DATABASE "+safeIdent); err != nil {
		return fmt.Errorf("create database %s: %w", cfg.DBName, err)
	}
	return nil
}

func runMigrations(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version VARCHAR(64) PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)
	`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		return fmt.Errorf("read embedded migrations: %w", err)
	}

	var names []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sql") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)

	for _, name := range names {
		var applied bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = $1)`, name).Scan(&applied); err != nil {
			return fmt.Errorf("check migration %s: %w", name, err)
		}
		if applied {
			continue
		}

		sqlBytes, err := migrationFS.ReadFile("migrations/" + name)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", name, err)
		}

		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration tx %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, string(sqlBytes)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("execute migration %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, name); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %s: %w", name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %s: %w", name, err)
		}
		slog.Info("applied database migration", "version", name)
	}
	return nil
}

func generateRandomHex(numBytes int) (string, error) {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
