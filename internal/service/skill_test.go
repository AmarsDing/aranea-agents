package service_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	v1 "aranea-agents/api/kratos/skill/v1"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/service"
	"aranea-agents/internal/skill/storage"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/loggateway"
)

// memSkillRepo is a minimal in-memory SkillRepo.
type memSkillRepo struct {
	items map[string]biz.Skill
	// dirs overrides GetSkillStorageDir per skill id (e.g. pointing at a real
	// temp dir so disk-cleanup delete paths can be exercised).
	dirs map[string]string
}

func newMemSkillRepo() *memSkillRepo {
	return &memSkillRepo{items: make(map[string]biz.Skill)}
}

func (m *memSkillRepo) SearchSkills(_ context.Context, _ biz.SkillListQuery) (biz.SkillListResult, error) {
	out := make([]biz.Skill, 0, len(m.items))
	for _, s := range m.items {
		out = append(out, s)
	}
	return biz.SkillListResult{Items: out, Total: len(out)}, nil
}

func (m *memSkillRepo) GetSkillByID(_ context.Context, id string) (biz.Skill, error) {
	s, ok := m.items[id]
	if !ok {
		return biz.Skill{}, fmt.Errorf("skill not found: %s", id)
	}
	return s, nil
}

func (m *memSkillRepo) UpdateSkillEnabled(_ context.Context, id string, enabled bool) (biz.Skill, error) {
	s, ok := m.items[id]
	if !ok {
		return biz.Skill{}, fmt.Errorf("skill not found: %s", id)
	}
	s.Enabled = enabled
	m.items[id] = s
	return s, nil
}

func (m *memSkillRepo) DeleteSkill(_ context.Context, id string) error {
	delete(m.items, id)
	return nil
}

func (m *memSkillRepo) DuplicateSkill(_ context.Context, id string) (biz.Skill, error) {
	s, ok := m.items[id]
	if !ok {
		return biz.Skill{}, fmt.Errorf("skill not found: %s", id)
	}
	newID := id + "-copy"
	s.ID = newID
	s.Name = s.Name + " (copy)"
	m.items[newID] = s
	return s, nil
}

func (m *memSkillRepo) GetSkillStorageDir(_ context.Context, id string) (string, error) {
	if d, ok := m.dirs[id]; ok {
		return d, nil
	}
	return "/tmp/skills/" + id, nil
}

func (m *memSkillRepo) SearchSkillInvocations(_ context.Context, _ biz.SkillRunQuery) (biz.SkillRunResult, error) {
	return biz.SkillRunResult{}, nil
}

func (m *memSkillRepo) ListSkillSimilaritySources(_ context.Context) ([]biz.SkillSimilaritySource, error) {
	return nil, nil
}

func (m *memSkillRepo) CreateSkillWithVersion(_ context.Context, in biz.SkillCreateInput) (biz.Skill, error) {
	s := biz.Skill{ID: "new-sk", Name: in.Name, Slug: in.Slug}
	m.items[s.ID] = s
	return s, nil
}

func (m *memSkillRepo) GetSkillBySkillKey(_ context.Context, _ string) (biz.Skill, error) {
	return biz.Skill{}, fmt.Errorf("not found")
}

func (m *memSkillRepo) UpsertSkillFromDisk(_ context.Context, in biz.SkillDiskSyncInput) (biz.Skill, biz.SkillDiskSyncOutcome, error) {
	return biz.Skill{}, biz.SkillDiskSyncOutcome{}, nil
}

func (m *memSkillRepo) ListRegisteredSlugs(_ context.Context) ([]string, error) {
	return nil, nil
}

func (m *memSkillRepo) ListEnabledPublishedSkillKeys(_ context.Context) ([]string, error) {
	return nil, nil
}

func (m *memSkillRepo) ListEnabledPublishedSkillRefs(_ context.Context) ([]biz.SkillEnabledRef, error) {
	return nil, nil
}

func (m *memSkillRepo) ListEnabledPublishedSkillCandidates(_ context.Context) ([]biz.SkillRuntimeCandidate, error) {
	return nil, nil
}

func (m *memSkillRepo) RecordSkillInvocation(_ context.Context, _ biz.SkillInvocationWrite) error {
	return nil
}

func (m *memSkillRepo) GetLatestSkillMarkdown(_ context.Context, _ string) (string, error) {
	return "", nil
}

func (m *memSkillRepo) BatchGetSkillMarkdownBySlugs(_ context.Context, _ []string) (map[string]string, error) {
	return nil, nil
}

func (m *memSkillRepo) ListSkillVersions(_ context.Context, _ biz.SkillVersionListQuery) (biz.SkillVersionListResult, error) {
	return biz.SkillVersionListResult{}, nil
}

func (m *memSkillRepo) CreateSkillVersion(_ context.Context, in biz.SkillCreateVersionInput) (biz.SkillVersionDetail, error) {
	return biz.SkillVersionDetail{ID: "v-new", SkillID: in.SkillID, ContentMarkdown: in.Body}, nil
}

func (m *memSkillRepo) RollbackSkillVersion(_ context.Context, _ string, _ string) (biz.Skill, error) {
	return biz.Skill{}, fmt.Errorf("not implemented")
}

func (m *memSkillRepo) PatchSkill(_ context.Context, id string, patch biz.SkillUpdateDraft) (biz.Skill, error) {
	s, ok := m.items[id]
	if !ok {
		return biz.Skill{}, fmt.Errorf("skill not found: %s", id)
	}
	if patch.HasName {
		s.Name = patch.Name
	}
	m.items[id] = s
	return s, nil
}

func (m *memSkillRepo) PublishSkill(_ context.Context, id string, _ string) (biz.Skill, error) {
	s, ok := m.items[id]
	if !ok {
		return biz.Skill{}, fmt.Errorf("skill not found: %s", id)
	}
	s.Status = "published"
	m.items[id] = s
	return s, nil
}

func (m *memSkillRepo) MarkSkillFilesystemMissing(_ context.Context, _ string, _ bool) error {
	return nil
}

func (m *memSkillRepo) FilesystemHealthStats(_ context.Context) (biz.SkillFilesystemHealthStats, error) {
	return biz.SkillFilesystemHealthStats{}, nil
}

func (m *memSkillRepo) AppendImportedVersion(_ context.Context, in biz.SkillImportVersionInput) (biz.Skill, error) {
	s, ok := m.items[in.SkillID]
	if !ok {
		return biz.Skill{}, fmt.Errorf("skill not found: %s", in.SkillID)
	}
	return s, nil
}

func (m *memSkillRepo) ArchiveSkill(_ context.Context, id string) error {
	s, ok := m.items[id]
	if !ok {
		return fmt.Errorf("skill not found: %s", id)
	}
	s.Status = "archived"
	s.Enabled = false
	m.items[id] = s
	return nil
}

func (m *memSkillRepo) SetSkillDerivedFrom(_ context.Context, _ string, _ []string) error {
	return nil
}

func newSkillService(t *testing.T) (*service.SkillService, *memSkillRepo, string) {
	t.Helper()
	repo := newMemSkillRepo()
	repo.items["sk1"] = biz.Skill{ID: "sk1", Name: "Test Skill", Enabled: true, Status: "active", WorkspaceID: workspace.DefaultWorkspaceID}
	root := t.TempDir()
	fs := storage.NewSkillFilesystem(func(_ context.Context) string { return root })
	return service.NewSkillService(service.SkillServiceDeps{
		UC: biz.NewSkillUsecase(repo, nil, loggateway.NewNoop()),
		FS: fs,
		Lg: loggateway.NewNoop(),
	}), repo, root
}

func adminCtx() context.Context {
	return auth.NewContext(context.Background(), &auth.Auth{UserID: 1, Access: "admin"})
}

func TestSkillService_List(t *testing.T) {
	svc, _, _ := newSkillService(t)
	ctx := context.Background()

	resp, err := svc.ListSkills(ctx, &v1.ListSkillsRequest{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(resp.GetItems()) != 1 {
		t.Errorf("expected 1 skill, got %d", len(resp.GetItems()))
	}
}

func TestSkillService_ToggleEnabled(t *testing.T) {
	svc, _, _ := newSkillService(t)
	ctx := adminCtx()

	out, err := svc.ToggleSkillEnabled(ctx, &v1.ToggleSkillEnabledRequest{Id: "sk1", Enabled: false})
	if err != nil {
		t.Fatalf("toggle: %v", err)
	}
	if out.GetEnabled() {
		t.Error("expected enabled=false")
	}
}

func TestSkillService_Delete(t *testing.T) {
	svc, repo, root := newSkillService(t)
	ctx := adminCtx()

	// 磁盘目录存在时：删除 skill 必须同步清理磁盘（否则 watcher 会把残留
	// 目录复活成 draft 记录）。
	dir := filepath.Join(root, "sk1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("# x"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo.dirs = map[string]string{"sk1": dir}

	_, err := svc.DeleteSkill(ctx, &v1.DeleteSkillRequest{Id: "sk1"})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, statErr := os.Stat(dir); !os.IsNotExist(statErr) {
		t.Error("skill disk dir should be removed")
	}
	list, _ := svc.ListSkills(ctx, &v1.ListSkillsRequest{})
	if len(list.GetItems()) != 0 {
		t.Errorf("expected 0 after delete, got %d", len(list.GetItems()))
	}
}

func TestSkillService_Delete_DiskMissingTolerated(t *testing.T) {
	svc, _, _ := newSkillService(t)
	ctx := adminCtx()

	// 默认 GetSkillStorageDir 返回不存在的 /tmp/skills/sk1：磁盘缺失不应
	// 阻塞 DB 删除（filesystem_missing 的 skill 仍须可删）。
	if _, err := svc.DeleteSkill(ctx, &v1.DeleteSkillRequest{Id: "sk1"}); err != nil {
		t.Fatalf("delete with missing disk dir: %v", err)
	}
	list, _ := svc.ListSkills(ctx, &v1.ListSkillsRequest{})
	if len(list.GetItems()) != 0 {
		t.Errorf("expected 0 after delete, got %d", len(list.GetItems()))
	}
}

func TestSkillService_DuplicateSkill(t *testing.T) {
	svc, _, _ := newSkillService(t)
	ctx := adminCtx()

	copy, err := svc.DuplicateSkill(ctx, &v1.DuplicateSkillRequest{Id: "sk1"})
	if err != nil {
		t.Fatalf("duplicate: %v", err)
	}
	if copy.GetId() == "sk1" {
		t.Error("duplicate should have a new ID")
	}
}

func TestSkillService_SharedSkillMutateGuard(t *testing.T) {
	svc, repo, _ := newSkillService(t)
	repo.items["shared-sk"] = biz.Skill{ID: "shared-sk", Name: "Builtin", Slug: "builtin", Enabled: true, Status: "published", WorkspaceID: ""}

	// Non-admin tenant caller cannot mutate shared skill (fail-closed -> NotFound).
	tenantUserCtx := auth.NewContext(workspace.WithContext(context.Background(), "ws-tenant"), &auth.Auth{UserID: 2, Access: "user"})
	if _, err := svc.UpdateSkill(tenantUserCtx, &v1.UpdateSkillRequest{Id: "shared-sk"}); !apierror.IsCode(err, apierror.CodeNotFound) {
		t.Fatalf("non-admin tenant mutating shared skill: got %v, want NotFound", err)
	}

	// Admin caller can mutate shared skill.
	name := "Builtin Updated"
	if _, err := svc.UpdateSkill(adminCtx(), &v1.UpdateSkillRequest{Id: "shared-sk", Name: &name}); err != nil {
		t.Fatalf("admin mutating shared skill must succeed, got %v", err)
	}
}

func TestSkillService_GetSkillFile_UnsafePathReturnsBadRequest(t *testing.T) {
	svc, repo, root := newSkillService(t)
	dir := filepath.Join(root, "sk1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	repo.dirs = map[string]string{"sk1": dir}
	_, err := svc.GetSkillFile(adminCtx(), &v1.GetSkillFileRequest{Id: "sk1", Path: "../secret.txt"})
	if !apierror.IsCode(err, apierror.CodeBadRequest) {
		t.Fatalf("unsafe path must return BadRequest, got %v", err)
	}
}

func TestSkillService_SkillTagMutationsRequireAdmin(t *testing.T) {
	svc, _, _ := newSkillService(t)
	tenantUserCtx := auth.NewContext(workspace.WithContext(context.Background(), "ws-tenant"), &auth.Auth{UserID: 2, Access: "user"})
	if _, err := svc.CreateSkillTag(tenantUserCtx, &v1.CreateSkillTagRequest{Name: "custom"}); err != auth.ErrForbidden {
		t.Fatalf("CreateSkillTag non-admin: got %v, want ErrForbidden", err)
	}
	if _, err := svc.RenameSkillTag(tenantUserCtx, &v1.RenameSkillTagRequest{OldName: "a", NewName: "b"}); err != auth.ErrForbidden {
		t.Fatalf("RenameSkillTag non-admin: got %v, want ErrForbidden", err)
	}
	if _, err := svc.DeleteSkillTag(tenantUserCtx, &v1.DeleteSkillTagRequest{Name: "a"}); err != auth.ErrForbidden {
		t.Fatalf("DeleteSkillTag non-admin: got %v, want ErrForbidden", err)
	}
}
