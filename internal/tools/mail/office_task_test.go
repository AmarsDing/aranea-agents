package mail

import (
	"context"
	"testing"

	"aranea-agents/internal/biz/decision"
)

type fakeTaskSvc struct {
	fakeService
	tasks   []TaskView
	created *TaskView
	updated *TaskView
}

func (f *fakeTaskSvc) ListMyTasks(_ context.Context, sessionID, status, source string, limit int) ([]TaskView, error) {
	if sessionID == "" {
		panic("missing sessionID")
	}
	_ = status
	_ = source
	_ = limit
	return f.tasks, nil
}

func (f *fakeTaskSvc) CreateMyTask(_ context.Context, _ string, in CreateTaskInput) (*TaskView, error) {
	v := TaskView{
		ID:     "otk_1",
		Title:  in.Title,
		Body:   in.Body,
		Source: in.Source,
		Status: "open",
	}
	f.created = &v
	return &v, nil
}

func (f *fakeTaskSvc) UpdateMyTaskStatus(_ context.Context, _, taskID, status string) (*TaskView, error) {
	v := TaskView{
		ID:     taskID,
		Title:  "Existing",
		Status: status,
	}
	f.updated = &v
	return &v, nil
}

func TestOfficeTaskToolset(t *testing.T) {
	// Plain Service without TaskService returns nil cleanly.
	if got := NewOfficeTaskToolset(&fakeService{}); got != nil {
		t.Fatalf("expected nil when svc does not implement TaskService, got %v", got)
	}

	svc := &fakeTaskSvc{
		tasks: []TaskView{{ID: "otk_0", Title: "審批调仓", Status: "open", Source: "manual"}},
	}
	ts := NewOfficeTaskToolset(svc)
	if len(ts) != 3 {
		t.Fatalf("expected 3 office task tools, got %d", len(ts))
	}

	ctx := decision.WithGateSessionID(context.Background(), "sess_u1")

	listRes, err := ts[0].Call(ctx, []byte(`{"status":"active"}`))
	if err != nil {
		t.Fatalf("office_task_list failed: %v", err)
	}
	m := listRes.(map[string]any)
	if m["count"].(int) != 1 {
		t.Fatalf("unexpected count: %v", m["count"])
	}

	_, err = ts[1].Call(ctx, []byte(`{"title":"复盘Q4","source":"manual"}`))
	if err != nil || svc.created == nil || svc.created.Title != "复盘Q4" {
		t.Fatalf("office_task_create failed: err=%v created=%+v", err, svc.created)
	}

	_, err = ts[2].Call(ctx, []byte(`{"task_id":"otk_0","status":"done"}`))
	if err != nil || svc.updated == nil || svc.updated.Status != "done" {
		t.Fatalf("office_task_update failed: err=%v updated=%+v", err, svc.updated)
	}
}
