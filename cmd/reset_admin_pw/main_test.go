package main

import (
	"strings"
	"testing"
)

func TestResolveResetDSN(t *testing.T) {
	t.Run("flag wins over env", func(t *testing.T) {
		got, err := resolveResetDSN("postgres://flag", "postgres://env")
		if err != nil || got != "postgres://flag" {
			t.Fatalf("got=%q err=%v", got, err)
		}
	})

	t.Run("env used when flag empty", func(t *testing.T) {
		got, err := resolveResetDSN("   ", "postgres://env")
		if err != nil || got != "postgres://env" {
			t.Fatalf("got=%q err=%v", got, err)
		}
	})

	t.Run("missing both returns error", func(t *testing.T) {
		if _, err := resolveResetDSN("", "   "); err == nil {
			t.Fatal("expected error when both flag and env are empty")
		}
	})
}

func TestResolveResetPassword(t *testing.T) {
	t.Run("flag wins over env", func(t *testing.T) {
		got, err := resolveResetPassword("flag-password-1", "env-password-1")
		if err != nil || got != "flag-password-1" {
			t.Fatalf("got=%q err=%v", got, err)
		}
	})
	t.Run("env used when flag empty", func(t *testing.T) {
		got, err := resolveResetPassword("", "env-password-1")
		if err != nil || got != "env-password-1" {
			t.Fatalf("got=%q err=%v", got, err)
		}
	})
	t.Run("missing both returns error instead of default changeme", func(t *testing.T) {
		if _, err := resolveResetPassword("", ""); err == nil {
			t.Fatal("expected error when password is not provided")
		}
	})
	t.Run("rejects too short and too long passwords", func(t *testing.T) {
		if _, err := resolveResetPassword("short", ""); err == nil {
			t.Fatal("expected error for password < 8 bytes")
		}
		if _, err := resolveResetPassword(strings.Repeat("a", 73), ""); err == nil {
			t.Fatal("expected error for password > 72 bytes")
		}
	})
}

func TestResetAdminSQLPreservesIdentityAndRevokesSessions(t *testing.T) {
	low := strings.ToLower(resetAdminSQL)
	if strings.Contains(low, "name") || strings.Contains(low, "email") {
		t.Fatalf("reset SQL must never overwrite name or email: %s", resetAdminSQL)
	}
	for _, required := range []string{"password = $1", "token_version = token_version + 1", "force_reset = true", "update_time = now()", "where id = $2"} {
		if !strings.Contains(low, required) {
			t.Fatalf("reset SQL missing %q: %s", required, resetAdminSQL)
		}
	}
}
