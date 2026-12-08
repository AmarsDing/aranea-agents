package main

import (
	"errors"
	"strings"
	"testing"

	"aranea-agents/internal/conf"
)

// TestRedactConfigError_RedactsYAMLValueEcho guards against YAML unmarshal
// errors echoing secret values (yaml.v3 includes the offending scalar in
// type-mismatch errors, e.g. cannot unmarshal !!str `sk-...` into int).
func TestRedactConfigError_RedactsYAMLValueEcho(t *testing.T) {
	raw := errors.New("yaml: unmarshal errors:\n  line 12: cannot unmarshal !!str `sk-1234567890abcdef` into int")
	err := redactConfigError("scan config", raw)
	if err == nil {
		t.Fatal("expected non-nil error")
	}
	if strings.Contains(err.Error(), "sk-1234567890abcdef") {
		t.Fatalf("secret leaked into error: %q", err.Error())
	}
	if !strings.HasPrefix(err.Error(), "scan config: ") {
		t.Fatalf("expected op prefix, got %q", err.Error())
	}
}

// TestRedactConfigError_PassthroughNonSecret keeps ordinary parse errors
// intact (only the op prefix is added).
func TestRedactConfigError_PassthroughNonSecret(t *testing.T) {
	raw := errors.New("yaml: line 3: did not find expected key")
	err := redactConfigError("load config", raw)
	if !strings.Contains(err.Error(), "did not find expected key") {
		t.Fatalf("expected original message preserved, got %q", err.Error())
	}
}

// TestRedactConfigError_RedactsDSN covers startup errors that embed a
// database DSN with password (wire/DI construction failures).
func TestRedactConfigError_RedactsDSN(t *testing.T) {
	raw := errors.New(`failed to open database: dial postgres://admin:s3cr3tpassw0rd@db.internal:5432/aranea`)
	err := redactConfigError("wire app", raw)
	if strings.Contains(err.Error(), "s3cr3tpassw0rd") {
		t.Fatalf("DSN password leaked into error: %q", err.Error())
	}
}

func TestRedactConfigError_Nil(t *testing.T) {
	if got := redactConfigError("load config", nil); got != nil {
		t.Fatalf("expected nil for nil input, got %v", got)
	}
}

func TestApplyEnvOverrides(t *testing.T) {
	t.Run("overrides existing config fields", func(t *testing.T) {
		t.Setenv("ARANEA_PG_DSN", "postgres://prod:secret@db.internal:5432/aranea")
		t.Setenv("ARANEA_INITIAL_ADMIN_PASSWORD", "ProdInitialPass!2026")
		bc := &conf.Bootstrap{
			Data: &conf.Data{
				Postgres:     &conf.Data_Postgres{Source: "postgres://local"},
				InitialAdmin: &conf.Data_InitialAdmin{Name: "admin", Password: "changeme"},
			},
		}
		applyEnvOverrides(bc)
		if bc.Data.Postgres.Source != "postgres://prod:secret@db.internal:5432/aranea" {
			t.Fatalf("Postgres.Source = %q", bc.Data.Postgres.Source)
		}
		if bc.Data.InitialAdmin.Password != "ProdInitialPass!2026" {
			t.Fatalf("InitialAdmin.Password = %q", bc.Data.InitialAdmin.Password)
		}
		if bc.Data.InitialAdmin.Name != "admin" {
			t.Fatalf("InitialAdmin.Name unexpectedly mutated: %q", bc.Data.InitialAdmin.Name)
		}
	})

	t.Run("allocates missing nested structs", func(t *testing.T) {
		t.Setenv("ARANEA_PG_DSN", "postgres://fresh")
		t.Setenv("ARANEA_INITIAL_ADMIN_PASSWORD", "FreshPass!1")
		bc := &conf.Bootstrap{}
		applyEnvOverrides(bc)
		if bc.Data == nil || bc.Data.Postgres == nil || bc.Data.Postgres.Source != "postgres://fresh" {
			t.Fatalf("unexpected postgres config: %+v", bc.Data)
		}
		if bc.Data.InitialAdmin == nil || bc.Data.InitialAdmin.Password != "FreshPass!1" {
			t.Fatalf("unexpected initial admin config: %+v", bc.Data)
		}
		if bc.Data.InitialAdmin.Name != "admin" || bc.Data.InitialAdmin.Access != "admin" || bc.Data.InitialAdmin.Email != "admin@local.invalid" {
			t.Fatalf("expected default Name/Access/Email populated, got %+v", bc.Data.InitialAdmin)
		}
	})

	t.Run("empty or whitespace env leaves YAML intact", func(t *testing.T) {
		t.Setenv("ARANEA_PG_DSN", "   ")
		t.Setenv("ARANEA_INITIAL_ADMIN_PASSWORD", "  ")
		bc := &conf.Bootstrap{
			Data: &conf.Data{
				Postgres:     &conf.Data_Postgres{Source: "postgres://yaml"},
				InitialAdmin: &conf.Data_InitialAdmin{Password: "yamlpass"},
			},
		}
		applyEnvOverrides(bc)
		if bc.Data.Postgres.Source != "postgres://yaml" || bc.Data.InitialAdmin.Password != "yamlpass" {
			t.Fatalf("whitespace env overwrote YAML config: %+v", bc.Data)
		}
	})
}
