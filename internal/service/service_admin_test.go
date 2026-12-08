package service_test

import (
	"context"
	"strings"
	"testing"
	"time"

	adminv1 "aranea-agents/api/kratos/admin/v1"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/service"
	"aranea-agents/pkg/apierror"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

func TestEncodePassword(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{"empty string", ""},
		{"simple password", "password"},
		{"chinese password", "中文密码"},
		{"special chars", "p@ss!w0rd#"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := service.EncodePassword(tt.input)
			if err != nil {
				t.Fatalf("EncodePassword(%q) unexpected error: %v", tt.input, err)
			}
			if tt.input == "" {
				if got != "" {
					t.Fatalf("empty input should produce empty hash, got %q", got)
				}
				return
			}
			// bcrypt hashes start with $2 and are ~60 chars long.
			if !strings.HasPrefix(got, "$2") {
				t.Fatalf("expected bcrypt hash prefix $2, got %q", got)
			}
			if len(got) < 50 {
				t.Fatalf("bcrypt hash too short: %d chars: %q", len(got), got)
			}
		})
	}
}

func TestEncodePassword_TooLongReturnsBadRequestNoPanic(t *testing.T) {
	tooLong := strings.Repeat("a", 73)
	got, err := service.EncodePassword(tooLong)
	if err == nil || got != "" {
		t.Fatalf("expected BadRequest error for >72-byte password, got hash=%q err=%v", got, err)
	}
	ae, ok := apierror.From(err)
	if !ok || ae.Code != apierror.CodeBadRequest {
		t.Fatalf("expected apierror BadRequest, got %v", err)
	}
}

func TestEncodePassword_NotDeterministic(t *testing.T) {
	// bcrypt is salted: same input must produce different hashes.
	first, err := service.EncodePassword("test123")
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.EncodePassword("test123")
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatalf("bcrypt should be non-deterministic: first=%q second=%q", first, second)
	}
}

func TestEncodePassword_DifferentInputs(t *testing.T) {
	a, err := service.EncodePassword("alpha")
	if err != nil {
		t.Fatal(err)
	}
	b, err := service.EncodePassword("beta")
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("different inputs should produce different hashes")
	}
}

func TestEncodePassword_VerifiableWithBcrypt(t *testing.T) {
	got, err := service.EncodePassword("hello")
	if err != nil {
		t.Fatal(err)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(got), []byte("hello")); err != nil {
		t.Fatalf("bcrypt.CompareHashAndPassword failed: %v", err)
	}
}

func TestCreateAndUpdateAdmin_PasswordBoundsAndNoPanic(t *testing.T) {
	store := &fakeAdminRW{byID: map[int64]*biz.Admin{
		7: {ID: 7, Name: "u", Access: "user"},
	}}
	revoker := &fakeRevoker{}
	svc := newAdminSvcForForceReset(store, revoker)

	// Empty password on CreateAdmin rejected (prevents empty-password account creation).
	if _, err := svc.CreateAdmin(adminCtx(), &adminv1.CreateAdminRequest{
		Admin: &adminv1.Admin{Name: "newuser", Email: "n@example.com", Password: ""},
	}); err == nil {
		t.Fatal("CreateAdmin with empty password must be rejected")
	}
	// >72-byte password on CreateAdmin returns 400 without panicking.
	if _, err := svc.CreateAdmin(adminCtx(), &adminv1.CreateAdminRequest{
		Admin: &adminv1.Admin{Name: "newuser", Email: "n@example.com", Password: strings.Repeat("x", 73)},
	}); err == nil {
		t.Fatal("CreateAdmin with >72-byte password must return 400")
	} else if ae, ok := apierror.From(err); !ok || ae.Code != apierror.CodeBadRequest {
		t.Fatalf("expected BadRequest, got %v", err)
	}

	// >72-byte password on UpdateAdmin returns 400 without panicking.
	if _, err := svc.UpdateAdmin(adminCtx(), &adminv1.UpdateAdminRequest{
		Admin:      &adminv1.Admin{Id: 7, Password: strings.Repeat("y", 80)},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"password"}},
	}); err == nil {
		t.Fatal("UpdateAdmin with >72-byte password must return 400")
	} else if ae, ok := apierror.From(err); !ok || ae.Code != apierror.CodeBadRequest {
		t.Fatalf("expected BadRequest, got %v", err)
	}

	// Valid password change in UpdateAdmin succeeds and revokes sessions (H8).
	if _, err := svc.UpdateAdmin(adminCtx(), &adminv1.UpdateAdminRequest{
		Admin:      &adminv1.Admin{Id: 7, Password: "NewStrongPassword!2026"},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"password"}},
	}); err != nil {
		t.Fatalf("UpdateAdmin valid password failed: %v", err)
	}
	if revoker.calls != 1 || revoker.userID != 7 {
		t.Fatalf("expected password change to revoke sessions, calls=%d userID=%d", revoker.calls, revoker.userID)
	}
	if store.updated == nil || !strings.HasPrefix(store.updated.Password, "$2") {
		t.Fatalf("expected bcrypt hash persisted, got %+v", store.updated)
	}
	_ = context.Background()
}

func TestConvertAdmin(t *testing.T) {
	now := time.Date(2024, 6, 15, 10, 30, 0, 0, time.UTC)
	m := &biz.Admin{
		ID:          1,
		Name:        "admin",
		Email:       "admin@example.com",
		Password:    "hashed",
		Access:      "superadmin",
		Avatar:      "https://avatar.example.com/1.png",
		WorkspaceID: "ws-tenant-a",
		CreateTime:  now,
		UpdateTime:  now,
	}
	pb := service.ConvertAdmin(m)
	if pb.Id != 1 || pb.Name != "admin" {
		t.Fatalf("id/name mismatch: id=%d name=%q", pb.Id, pb.Name)
	}
	if pb.Email != "admin@example.com" {
		t.Fatalf("email mismatch: %q", pb.Email)
	}
	if pb.Access != "superadmin" || pb.Avatar != "https://avatar.example.com/1.png" {
		t.Fatalf("access/avatar mismatch: access=%q avatar=%q", pb.Access, pb.Avatar)
	}
	if pb.WorkspaceId != "ws-tenant-a" {
		t.Fatalf("workspace_id mismatch: %q", pb.WorkspaceId)
	}
	if pb.CreateTime == nil || pb.UpdateTime == nil {
		t.Fatal("timestamps should not be nil")
	}
	if pb.CreateTime.AsTime().Unix() != now.Unix() {
		t.Fatalf("create_time mismatch: got %v, want %v", pb.CreateTime.AsTime(), now)
	}
	if pb.UpdateTime.AsTime().Unix() != now.Unix() {
		t.Fatalf("update_time mismatch: got %v, want %v", pb.UpdateTime.AsTime(), now)
	}
}

func TestConvertAdmin_PasswordNotExposed(t *testing.T) {
	m := &biz.Admin{
		ID:       1,
		Name:     "admin",
		Password: "secret_hash",
	}
	pb := service.ConvertAdmin(m)
	if pb.Password != "" {
		t.Fatalf("password should not be exposed in proto: %q", pb.Password)
	}
}

func TestConvertAdmin_EmptyAvatar(t *testing.T) {
	m := &biz.Admin{
		ID:     1,
		Name:   "admin",
		Avatar: "",
	}
	pb := service.ConvertAdmin(m)
	if pb.Avatar != "" {
		t.Fatalf("avatar should be empty: %q", pb.Avatar)
	}
}

func TestConvertAdmin_FieldsMapping(t *testing.T) {
	tests := []struct {
		name    string
		admin   *biz.Admin
		checkFn func(pb *adminv1.Admin) bool
		errMsg  string
	}{
		{
			name:    "id mapping",
			admin:   &biz.Admin{ID: 42, CreateTime: time.Now(), UpdateTime: time.Now()},
			checkFn: func(pb *adminv1.Admin) bool { return pb.Id == 42 },
			errMsg:  "id mismatch",
		},
		{
			name:    "name mapping",
			admin:   &biz.Admin{Name: "testuser", CreateTime: time.Now(), UpdateTime: time.Now()},
			checkFn: func(pb *adminv1.Admin) bool { return pb.Name == "testuser" },
			errMsg:  "name mismatch",
		},
		{
			name:    "email mapping",
			admin:   &biz.Admin{Email: "test@test.com", CreateTime: time.Now(), UpdateTime: time.Now()},
			checkFn: func(pb *adminv1.Admin) bool { return pb.Email == "test@test.com" },
			errMsg:  "email mismatch",
		},
		{
			name:    "workspace_id mapping",
			admin:   &biz.Admin{WorkspaceID: "ws-x", CreateTime: time.Now(), UpdateTime: time.Now()},
			checkFn: func(pb *adminv1.Admin) bool { return pb.WorkspaceId == "ws-x" },
			errMsg:  "workspace_id mismatch",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pb := service.ConvertAdmin(tt.admin)
			if !tt.checkFn(pb) {
				t.Fatalf(tt.errMsg+": %+v", pb)
			}
		})
	}
}
