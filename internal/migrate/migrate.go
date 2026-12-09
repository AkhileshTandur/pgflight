package migrate

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

func Open(ctx context.Context, dsn string, lockTimeout, statementTimeout time.Duration) (*sql.DB, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("invalid DATABASE_URL")
	}
	cfg.ConnectTimeout = 5 * time.Second
	cfg.RuntimeParams["application_name"] = "pgflight"
	cfg.RuntimeParams["lock_timeout"] = fmt.Sprint(lockTimeout.Milliseconds())
	cfg.RuntimeParams["statement_timeout"] = fmt.Sprint(statementTimeout.Milliseconds())
	cfg.RuntimeParams["idle_in_transaction_session_timeout"] = "60000"
	db := stdlib.OpenDB(*cfg)
	db.SetMaxOpenConns(4)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func Provider(db *sql.DB, dir string) (*goose.Provider, error) {
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return nil, err
	}
	return goose.NewProvider(goose.DialectPostgres, db, os.DirFS(dir), goose.WithSessionLocker(locker), goose.WithDisableGlobalRegistry(true))
}

type Wait struct {
	PID        int     `json:"pid"`
	Relation   string  `json:"relation"`
	Mode       string  `json:"mode"`
	AgeSeconds float64 `json:"age_seconds"`
	Blockers   string  `json:"blockers"`
}

func Locks(ctx context.Context, db *sql.DB) ([]Wait, error) {
	rows, err := db.QueryContext(ctx, "SELECT pid, relation_name, mode, wait_seconds, blockers::text FROM public.pgflight_lock_waits()")
	if err != nil {
		return nil, fmt.Errorf("lock telemetry unavailable (install pgflight extension): %w", err)
	}
	defer rows.Close()
	result := []Wait{}
	for rows.Next() {
		var w Wait
		if err := rows.Scan(&w.PID, &w.Relation, &w.Mode, &w.AgeSeconds, &w.Blockers); err != nil {
			return nil, err
		}
		result = append(result, w)
	}
	return result, rows.Err()
}

func Up(ctx context.Context, db *sql.DB, dir string, allow bool) ([]*goose.MigrationResult, error) {
	var recovery bool
	if err := db.QueryRowContext(ctx, "SELECT pg_is_in_recovery()").Scan(&recovery); err != nil {
		return nil, err
	}
	if recovery {
		return nil, fmt.Errorf("refusing migrations on a standby")
	}
	p, err := Provider(db, dir)
	if err != nil {
		return nil, err
	}
	statuses, err := p.Status(ctx)
	if err != nil {
		return nil, err
	}
	for _, s := range statuses {
		if s.State != goose.StatePending {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, s.Source.Path))
		if err != nil {
			return nil, err
		}
		findings := CheckSQL(s.Source.Path, string(data))
		if len(findings) > 0 && !allow {
			return nil, fmt.Errorf("unsafe migration: %v", findings)
		}
	}
	waits, err := Locks(ctx, db)
	if err != nil {
		return nil, err
	}
	if len(waits) > 0 {
		return nil, fmt.Errorf("preflight refused: %d existing lock waits", len(waits))
	}
	// Server-enforced lock_timeout is the final guard against races after preflight.
	// Do not blindly retry: a disconnect can leave the commit outcome unknown.
	return p.Up(ctx)
}
