package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/AkhileshTandur/pgflight/internal/migrate"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "pgflight:", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) < 2 {
		return fmt.Errorf("usage: pgflight <check|up|status|locks> [--dir migrations] [--timeout 2m] [--allow-risk]")
	}
	command := os.Args[1]
	if command != "check" && command != "up" && command != "status" && command != "locks" {
		return fmt.Errorf("unknown command %q", command)
	}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	dir := flags.String("dir", "migrations", "goose SQL migration directory")
	timeout := flags.Duration("timeout", 2*time.Minute, "operation deadline")
	lockTimeout := flags.Duration("lock-timeout", 500*time.Millisecond, "maximum PostgreSQL lock wait")
	allow := flags.Bool("allow-risk", false, "allow static risk findings; timeouts and live checks remain enforced")
	if err := flags.Parse(os.Args[2:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	if *timeout <= 0 || *lockTimeout < time.Millisecond {
		return fmt.Errorf("timeouts must be positive; lock timeout must be >=1ms")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if command == "check" {
		findings, err := migrate.CheckDir(*dir)
		if err != nil {
			return err
		}
		if err := enc.Encode(findings); err != nil {
			return err
		}
		if len(findings) > 0 && !*allow {
			return fmt.Errorf("migration risks found; review before using --allow-risk")
		}
		return nil
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}
	db, err := migrate.Open(ctx, dsn, *lockTimeout, *timeout)
	if err != nil {
		return err
	}
	defer db.Close()
	switch command {
	case "locks":
		rows, err := migrate.Locks(ctx, db)
		if err != nil {
			return err
		}
		return enc.Encode(rows)
	case "status":
		p, err := migrate.Provider(db, *dir)
		if err != nil {
			return err
		}
		rows, err := p.Status(ctx)
		if err != nil {
			return err
		}
		return enc.Encode(rows)
	case "up":
		results, err := migrate.Up(ctx, db, *dir, *allow)
		if err != nil {
			return err
		}
		return enc.Encode(results)
	}
	return nil
}
