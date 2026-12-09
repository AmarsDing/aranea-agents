package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"strings"
	"time"
)

// pruneCategories are the only categories prune ever touches: shadow pairs
// and their outcome labels. Other decision records are audit data with their
// own lifetime.
const pruneCategories = `('memory_shadow', 'jev_shadow', 'jev_outcome')`

// runPrune counts (and with -apply deletes) shadow and outcome records older
// than the retention window (plan G4). Without -apply it only reports.
func runPrune(args []string) error {
	fs := flag.NewFlagSet("prune", flag.ExitOnError)
	var w recordWindow
	w.bind(fs)
	days := fs.Int("older-than-days", 180, "Retention window in days")
	apply := fs.Bool("apply", false, "Actually delete (default: dry run, count only)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(w.dsn) == "" {
		return fmt.Errorf("postgres DSN required (-dsn or ARANEA_PG_DSN)")
	}
	if *days < 30 {
		return fmt.Errorf("-older-than-days must be at least 30")
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -*days).Format(time.RFC3339)
	db, err := sql.Open("postgres", w.dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	var n int64
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM decision_records WHERE category IN `+pruneCategories+` AND created_at <> '' AND created_at::timestamptz < $1::timestamptz`, cutoff).Scan(&n); err != nil {
		return err
	}
	if !*apply {
		fmt.Printf("dry run: %d shadow/outcome records created before %s would be deleted (rerun with -apply)\n", n, cutoff)
		return nil
	}
	res, err := db.ExecContext(ctx, `DELETE FROM decision_records WHERE category IN `+pruneCategories+` AND created_at <> '' AND created_at::timestamptz < $1::timestamptz`, cutoff)
	if err != nil {
		return err
	}
	deleted, _ := res.RowsAffected()
	fmt.Printf("deleted %d shadow/outcome records created before %s\n", deleted, cutoff)
	return nil
}
