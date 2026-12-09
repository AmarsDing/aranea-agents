package service

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"aranea-agents/internal/agentbridge/acp"
	"aranea-agents/internal/biz/agentbridge"
)

type fakeConfigSetter struct {
	set  []string
	fail bool
}

func (f *fakeConfigSetter) SetConfigOption(_ context.Context, sessionID, configID, value string) error {
	if f.fail {
		return errors.New("boom")
	}
	f.set = append(f.set, sessionID+"|"+configID+"="+value)
	return nil
}

// 选项结构取自真实 codex-acp 的 session/new（2026-12-08 探测）：model / reasoning_effort 两项，值可能分组。
const codexConfigOptions = `[
 {"id":"model","category":"model","type":"select","currentValue":"gpt-6.2-sol",
  "options":[{"value":"gpt-6.2-sol"},{"group":"older","name":"Older","options":[{"value":"gpt-6-luna"}]}]},
 {"id":"reasoning_effort","category":"thought_level","type":"select","currentValue":"xhigh",
  "options":[{"value":"low"},{"value":"medium"},{"value":"high"}]},
 {"id":"mode","category":"mode","type":"select","options":[{"value":"agent"}]}]`

func TestApplyTaskModelUsesAdvertisedOptions(t *testing.T) {
	var opts []acp.SessionConfigOption
	if err := json.Unmarshal([]byte(codexConfigOptions), &opts); err != nil {
		t.Fatal(err)
	}
	if v := opts[0].Values(); !slices.Equal(v, []string{"gpt-6.2-sol", "gpt-6-luna"}) {
		t.Fatalf("grouped values = %v", v)
	}
	f := &fakeConfigSetter{}
	notes := applyTaskModel(context.Background(), f, "s1", opts, agentbridge.TaskModel{Model: "gpt-6-luna", Effort: "medium"})
	if !slices.Equal(f.set, []string{"s1|model=gpt-6-luna", "s1|reasoning_effort=medium"}) || len(notes) != 2 || !strings.Contains(notes[0], "gpt-6-luna") {
		t.Fatalf("set = %v notes = %v", f.set, notes)
	}
	// 适配器没列出的值不设，说明一句按默认做；没列出配置项也一样
	f = &fakeConfigSetter{}
	notes = applyTaskModel(context.Background(), f, "s1", opts, agentbridge.TaskModel{Model: "claude-x", Effort: "ultra"})
	if len(f.set) != 0 || len(notes) != 2 || !strings.Contains(notes[0], "不认模型") || !strings.Contains(notes[1], "不认思考强度") {
		t.Fatalf("unknown values: set = %v notes = %v", f.set, notes)
	}
	if notes := applyTaskModel(context.Background(), f, "s1", nil, agentbridge.TaskModel{}); notes != nil {
		t.Fatalf("no choice: %v", notes)
	}
	if notes := applyTaskModel(context.Background(), &fakeConfigSetter{fail: true}, "s1", opts, agentbridge.TaskModel{Model: "gpt-6-luna"}); len(notes) != 1 || !strings.Contains(notes[0], "没能") {
		t.Fatalf("set failure: %v", notes)
	}
}
