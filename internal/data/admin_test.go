package data

import (
	"context"
	"crypto/md5"
	"database/sql"
	"encoding/hex"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/conf"
	"aranea-agents/internal/data/ent"
	"aranea-agents/pkg/loggateway"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	sqlschema "entgo.io/ent/dialect/sql/schema"
	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

func openAdminTestEntClient(t *testing.T) *ent.Client {
	t.Helper()
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared&_pragma=foreign_keys(1)", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })

	drv := entsql.OpenDB(dialect.SQLite, db)
	client := ent.NewClient(ent.Driver(drv))
	t.Cleanup(func() { _ = client.Close() })

	adminTableOnly := func(next sqlschema.Creator) sqlschema.Creator {
		return sqlschema.CreateFunc(func(ctx context.Context, tables ...*sqlschema.Table) error {
			var keep []*sqlschema.Table
			for _, tbl := range tables {
				if tbl.Name == "admins" {
					keep = append(keep, tbl)
				}
			}
			return next.Create(ctx, keep...)
		})
	}
	if err := client.Schema.Create(context.Background(), sqlschema.WithHooks(adminTableOnly)); err != nil {
		t.Fatalf("create admins schema: %v", err)
	}
	return client
}

func TestAdminRepo_UpdateAdminPersistsSecurityFields(t *testing.T) {
	ctx := context.Background()
	client := openAdminTestEntClient(t)
	repo := NewAdminRepo(&Data{
		entClient: client,
		rw:        NewReadWriteClient(client, client),
	})

	created, err := repo.CreateAdmin(ctx, &biz.Admin{
		Name:      "alice",
		Email:     "alice@example.com",
		Access:    "user",
		Password:  "hash-1",
		Roles:     []string{"user"},
		Clearance: 1,
		Dept:      "eng",
		Status:    biz.AdminStatusActive,
	})
	if err != nil {
		t.Fatalf("CreateAdmin: %v", err)
	}

	// Full security-attribute update must persist Roles, Clearance, Dept, Status, and ForceReset.
	updated, err := repo.UpdateAdmin(ctx, &biz.Admin{
		ID:         created.ID,
		Name:       "alice",
		Email:      "alice@example.com",
		Access:     "admin",
		Roles:      []string{"superadmin", "secops"},
		Clearance:  4,
		Dept:       "security",
		Status:     biz.AdminStatusFrozen,
		ForceReset: true,
	})
	if err != nil {
		t.Fatalf("UpdateAdmin: %v", err)
	}
	reloaded, err := repo.FindByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	for _, got := range []*biz.Admin{updated, reloaded} {
		if !reflect.DeepEqual(got.Roles, []string{"superadmin", "secops"}) {
			t.Fatalf("Roles = %v, want [superadmin secops]", got.Roles)
		}
		if got.Clearance != 4 {
			t.Fatalf("Clearance = %d, want 4", got.Clearance)
		}
		if got.Dept != "security" {
			t.Fatalf("Dept = %q, want security", got.Dept)
		}
		if got.Status != biz.AdminStatusFrozen {
			t.Fatalf("Status = %q, want %q", got.Status, biz.AdminStatusFrozen)
		}
		if !got.ForceReset {
			t.Fatal("ForceReset = false, want true")
		}
	}

	// Partial update omitting zero-value security fields must preserve persisted values.
	_, err = repo.UpdateAdmin(ctx, &biz.Admin{
		ID:         created.ID,
		Name:       "alice-renamed",
		Email:      "alice@example.com",
		Access:     "admin",
		ForceReset: true,
	})
	if err != nil {
		t.Fatalf("partial UpdateAdmin: %v", err)
	}
	afterPartial, err := repo.FindByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("FindByID after partial: %v", err)
	}
	if afterPartial.Name != "alice-renamed" || afterPartial.Clearance != 4 ||
		afterPartial.Status != biz.AdminStatusFrozen || afterPartial.Dept != "security" ||
		!reflect.DeepEqual(afterPartial.Roles, []string{"superadmin", "secops"}) {
		t.Fatalf("partial update unexpectedly altered security attrs: %+v", afterPartial)
	}
}

func TestEnsureInitialAdminFromConfig_UsesBcrypt(t *testing.T) {
	ctx := context.Background()
	client := openAdminTestEntClient(t)
	cfg := &conf.Data{
		InitialAdmin: &conf.Data_InitialAdmin{
			Name:     "admin",
			Email:    "admin@local.invalid",
			Password: "InitialSecretPassword!",
			Access:   "admin",
		},
	}

	if err := ensureInitialAdminFromConfig(ctx, client, cfg, loggateway.NewNoop()); err != nil {
		t.Fatalf("ensureInitialAdminFromConfig: %v", err)
	}
	got, err := client.Admin.Query().Only(ctx)
	if err != nil {
		t.Fatalf("query admin: %v", err)
	}
	if !strings.HasPrefix(got.Password, "$2") {
		t.Fatalf("expected bcrypt hash prefix $2, got %q", got.Password)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(got.Password), []byte("InitialSecretPassword!")); err != nil {
		t.Fatalf("stored bcrypt hash does not verify: %v", err)
	}
}

func TestEnsureDevBypassAdminIfEnabled_UsesBcryptAndUpgradesMD5(t *testing.T) {
	t.Setenv("KRATOS_HTTP_AUTH_DISABLED", "1")
	t.Setenv("DEPLOY_ENV", "test")

	ctx := context.Background()
	client := openAdminTestEntClient(t)

	// Fresh seed uses bcrypt.
	if err := ensureDevBypassAdminIfEnabled(ctx, client, loggateway.NewNoop()); err != nil {
		t.Fatalf("fresh seed: %v", err)
	}
	first, err := client.Admin.Get(ctx, 1)
	if err != nil {
		t.Fatalf("get id=1: %v", err)
	}
	if !isBcryptPasswordMatch(first.Password, DevBypassAdminPassword) {
		t.Fatalf("fresh dev seed not valid bcrypt: %q", first.Password)
	}

	// Re-running is idempotent (does not re-hash unnecessarily).
	if err := ensureDevBypassAdminIfEnabled(ctx, client, loggateway.NewNoop()); err != nil {
		t.Fatalf("idempotent seed: %v", err)
	}
	second, err := client.Admin.Get(ctx, 1)
	if err != nil {
		t.Fatalf("get id=1 after rerun: %v", err)
	}
	if second.Password != first.Password {
		t.Fatal("idempotent rerun should keep existing valid bcrypt hash")
	}

	// Pre-existing legacy MD5 hash is upgraded to bcrypt.
	sum := md5.Sum([]byte(DevBypassAdminPassword))
	legacyMD5 := hex.EncodeToString(sum[:])
	if _, err := client.Admin.UpdateOneID(1).SetPassword(legacyMD5).Save(ctx); err != nil {
		t.Fatalf("set legacy md5: %v", err)
	}
	if err := ensureDevBypassAdminIfEnabled(ctx, client, loggateway.NewNoop()); err != nil {
		t.Fatalf("upgrade md5 seed: %v", err)
	}
	upgraded, err := client.Admin.Get(ctx, 1)
	if err != nil {
		t.Fatalf("get id=1 after upgrade: %v", err)
	}
	if !isBcryptPasswordMatch(upgraded.Password, DevBypassAdminPassword) {
		t.Fatalf("legacy MD5 was not upgraded to bcrypt: %q", upgraded.Password)
	}
}
