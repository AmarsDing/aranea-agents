package main

import (
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	_ "github.com/lib/pq"
	"golang.org/x/crypto/bcrypt"
)

const (
	envResetPGDSN    = "ARANEA_PG_DSN"
	envResetPassword = "ARANEA_RESET_ADMIN_PASSWORD"
	minResetPwdBytes = 8
	maxResetPwdBytes = 72
	resetAdminSQL    = `UPDATE admins SET password = $1, token_version = token_version + 1, force_reset = TRUE, update_time = NOW() WHERE id = $2`
)

func resolveResetDSN(flagDSN, envDSN string) (string, error) {
	if dsn := strings.TrimSpace(flagDSN); dsn != "" {
		return dsn, nil
	}
	if dsn := strings.TrimSpace(envDSN); dsn != "" {
		return dsn, nil
	}
	return "", errors.New("postgres DSN is required: pass -dsn <postgres-dsn> or set ARANEA_PG_DSN")
}

func resolveResetPassword(flagPwd, envPwd string) (string, error) {
	pwd := flagPwd
	if pwd == "" {
		pwd = envPwd
	}
	if strings.TrimSpace(pwd) == "" {
		return "", fmt.Errorf("new password is required: pass -password <new-password> or set %s", envResetPassword)
	}
	if len(pwd) < minResetPwdBytes {
		return "", fmt.Errorf("new password must be at least %d bytes", minResetPwdBytes)
	}
	if len(pwd) > maxResetPwdBytes {
		return "", fmt.Errorf("new password must not exceed %d bytes (bcrypt limit)", maxResetPwdBytes)
	}
	return pwd, nil
}

func resetAdminPassword(db *sql.DB, adminID int64, hashedPassword string) error {
	res, err := db.Exec(resetAdminSQL, hashedPassword, adminID)
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	rowsAffected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("rows affected: %w", err)
	}
	if rowsAffected != 1 {
		return fmt.Errorf("expected 1 admin row updated for id=%d, got %d", adminID, rowsAffected)
	}
	return nil
}

func main() {
	var (
		flagDSN string
		flagPwd string
		flagID  int64
	)
	flag.StringVar(&flagDSN, "dsn", "", "PostgreSQL DSN (overrides ARANEA_PG_DSN)")
	flag.StringVar(&flagPwd, "password", "", "new plaintext password (8..72 bytes; required unless ARANEA_RESET_ADMIN_PASSWORD is set)")
	flag.Int64Var(&flagID, "id", 1, "target admin ID")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: reset_admin_pw -dsn <postgres-dsn> -password <new-password> [-id <admin-id>]\n")
		fmt.Fprintf(os.Stderr, "  Or set %s and %s in the environment.\n\nFlags:\n", envResetPGDSN, envResetPassword)
		flag.PrintDefaults()
	}
	flag.Parse()

	dsn, err := resolveResetDSN(flagDSN, os.Getenv(envResetPGDSN))
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n\n", err)
		flag.Usage()
		os.Exit(2)
	}
	newPassword, err := resolveResetPassword(flagPwd, os.Getenv(envResetPassword))
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n\n", err)
		flag.Usage()
		os.Exit(2)
	}

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()

	hashed, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		fmt.Fprintf(os.Stderr, "bcrypt: %v\n", err)
		os.Exit(1)
	}

	if err := resetAdminPassword(db, flagID, string(hashed)); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("updated rows: 1 (token_version incremented, force_reset=true)\n")

	var name, email string
	err = db.QueryRow("SELECT name, email FROM admins WHERE id = $1", flagID).Scan(&name, &email)
	if err != nil {
		fmt.Fprintf(os.Stderr, "verify: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("verified: name=%q email=%q\n", name, email)
}
