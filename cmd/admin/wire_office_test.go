package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/office"
	loggateway "aranea-agents/pkg/loggateway"
)

type stubOfficeLLMCaller struct {
	mu      sync.Mutex
	calls   int
	lastReq biz.LLMCallRequest
	reply   string
	err     error
}

func (s *stubOfficeLLMCaller) Call(_ context.Context, req biz.LLMCallRequest) (string, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	s.lastReq = req
	if s.err != nil {
		return "", 0, s.err
	}
	return s.reply, 42, nil
}

func (s *stubOfficeLLMCaller) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

type stubOfficeCatalogRepo struct {
	models []biz.ProviderModel
}

func (r stubOfficeCatalogRepo) ListProviderModels(context.Context) ([]biz.ProviderModel, error) {
	return append([]biz.ProviderModel(nil), r.models...), nil
}
func (r stubOfficeCatalogRepo) SearchProviderModels(context.Context, biz.ProviderModelListQuery) (biz.ProviderModelListResult, error) {
	return biz.ProviderModelListResult{Items: r.models, Total: len(r.models)}, nil
}
func (r stubOfficeCatalogRepo) GetProviderModel(context.Context, string) (biz.ProviderModel, error) {
	return biz.ProviderModel{}, biz.ErrProviderModelNotFound
}
func (r stubOfficeCatalogRepo) GetProviderModelByProviderAndModel(context.Context, string, string) (biz.ProviderModel, error) {
	return biz.ProviderModel{}, biz.ErrProviderModelNotFound
}
func (r stubOfficeCatalogRepo) CreateProviderModel(_ context.Context, m biz.ProviderModel) (biz.ProviderModel, error) {
	return m, nil
}
func (r stubOfficeCatalogRepo) UpdateProviderModel(_ context.Context, m biz.ProviderModel) (biz.ProviderModel, error) {
	return m, nil
}
func (r stubOfficeCatalogRepo) DeleteProviderModel(context.Context, string) error { return nil }
func (r stubOfficeCatalogRepo) UpdateProviderModelStatus(context.Context, string, string) error {
	return nil
}
func (r stubOfficeCatalogRepo) ValidateProviderPair(context.Context, string, string) (bool, error) {
	return true, nil
}
func (r stubOfficeCatalogRepo) UpsertModelPricingRule(context.Context, biz.ModelPricingRule) error {
	return nil
}

type stubOfficeMailMsgRepo struct {
	office.MailMessageRepo
	msgs map[string]*office.MailMessage
}

func (r stubOfficeMailMsgRepo) GetMailMessage(_ context.Context, id, userID string) (*office.MailMessage, error) {
	m, ok := r.msgs[id]
	if !ok || m.UserID != userID {
		return nil, office.ErrMailMessageNotFound
	}
	cp := *m
	return &cp, nil
}

func TestOfficeMailAICompleter_WiringOrdersDLPAndFallback(t *testing.T) {
	ctx := context.Background()
	msgRepo := stubOfficeMailMsgRepo{
		msgs: map[string]*office.MailMessage{
			"m-pub": {
				ID:             "m-pub",
				UserID:         "u-1",
				Subject:        "Partnership Proposal",
				Sender:         "partner@example.com",
				Body:           "Would love to discuss Q4 integration.",
				Classification: 1,
			},
			"m-l3": {
				ID:             "m-l3",
				UserID:         "u-1",
				Subject:        "Urgent Security Audit Report",
				Sender:         "ciso@example.com",
				Body:           "Confidential findings.",
				Classification: 3,
			},
		},
	}

	enabledCat := biz.NewLlmProviderModelUsecase(
		stubOfficeCatalogRepo{models: []biz.ProviderModel{
			{ID: "pm-1", Provider: "openrouter", Model: "gpt-4.1-mini", Enabled: true},
		}},
		stubOfficeCatalogRepo{}, stubOfficeCatalogRepo{}, stubOfficeCatalogRepo{},
		nil, biz.NewCredentialCrypto(nil, loggateway.NewNoop()), nil, nil, loggateway.NewNoop(),
	)

	// Verify both registration orders (mailUC -> catalog -> llm AND llm -> mailUC -> catalog).
	for _, reverseOrder := range []bool{false, true} {
		var bridge adminOptionalRuntimeBridge
		mailUC := office.NewMailMessageUsecase(msgRepo, nil, nil, nil, loggateway.NewNoop())
		caller := &stubOfficeLLMCaller{reply: `{"quadrant":"Q2","reason":"strategic partnership"}`}

		if !reverseOrder {
			bridge.registerCatalog(enabledCat)
			bridge.registerMailMessageUsecase(mailUC)
			bridge.registerLLMClients(caller, nil, loggateway.NewNoop())
		} else {
			bridge.registerLLMClients(caller, nil, loggateway.NewNoop())
			bridge.registerMailMessageUsecase(mailUC)
			bridge.registerCatalog(enabledCat)
		}

		// 1. Public mail hits real LLM via ResolveLLM -> source="llm".
		triage, err := mailUC.ClassifyMessageQuadrant(ctx, "u-1", "m-pub")
		if err != nil {
			t.Fatalf("order=%v ClassifyMessageQuadrant error: %v", reverseOrder, err)
		}
		if triage.Source != "llm" || triage.Quadrant != office.MailQuadrantImportant || caller.callCount() != 1 {
			t.Fatalf("order=%v expected llm Q2 (calls=1), got %+v calls=%d", reverseOrder, triage, caller.callCount())
		}
		if caller.lastReq.Provider != "openrouter" || caller.lastReq.Model != "gpt-4.1-mini" {
			t.Fatalf("order=%v unexpected resolved provider/model: %+v", reverseOrder, caller.lastReq)
		}

		// 2. Classification >= 3 is blocked by DLP -> 0 additional LLM calls, heuristic/template.
		secretTriage, err := mailUC.ClassifyMessageQuadrant(ctx, "u-1", "m-l3")
		if err != nil {
			t.Fatalf("order=%v secret triage error: %v", reverseOrder, err)
		}
		if secretTriage.Source != "heuristic" || caller.callCount() != 1 {
			t.Fatalf("order=%v expected DLP block (calls still 1), got %+v calls=%d", reverseOrder, secretTriage, caller.callCount())
		}
		secretDraft, err := mailUC.GenerateReplyDraft(ctx, "u-1", "m-l3", "线下跟进")
		if err != nil || secretDraft.Source != "template" || caller.callCount() != 1 {
			t.Fatalf("order=%v expected DLP template draft (calls still 1), got %+v calls=%d err=%v", reverseOrder, secretDraft, caller.callCount(), err)
		}
	}

	// 3. Empty catalog (no available LLM) returns explicit error from CompleteMailPrompt and falls back cleanly.
	emptyCat := biz.NewLlmProviderModelUsecase(
		stubOfficeCatalogRepo{}, stubOfficeCatalogRepo{}, stubOfficeCatalogRepo{}, stubOfficeCatalogRepo{},
		nil, biz.NewCredentialCrypto(nil, loggateway.NewNoop()), nil, nil, loggateway.NewNoop(),
	)
	callerNoModel := &stubOfficeLLMCaller{reply: `{"quadrant":"Q1","reason":"unused"}`}
	completerNoModel := &officeMailAICompleter{
		llm:     callerNoModel,
		catalog: emptyCat,
		lg:      loggateway.NewNoop(),
	}
	if _, err := completerNoModel.CompleteMailPrompt(ctx, "sys", "user"); err == nil {
		t.Fatal("expected error from CompleteMailPrompt when no LLM model is available")
	}
	var bridgeNoModel adminOptionalRuntimeBridge
	mailUCFallback := office.NewMailMessageUsecase(msgRepo, nil, nil, nil, loggateway.NewNoop())
	bridgeNoModel.registerMailMessageUsecase(mailUCFallback)
	bridgeNoModel.registerCatalog(emptyCat)
	bridgeNoModel.registerLLMClients(callerNoModel, nil, loggateway.NewNoop())

	fbTriage, err := mailUCFallback.ClassifyMessageQuadrant(ctx, "u-1", "m-pub")
	if err != nil || fbTriage.Source != "heuristic" || callerNoModel.callCount() != 0 {
		t.Fatalf("expected heuristic fallback when no model available, got %+v calls=%d err=%v", fbTriage, callerNoModel.callCount(), err)
	}

	// 4. LLM runtime error smoothly falls back to template/heuristic.
	callerErr := &stubOfficeLLMCaller{err: errors.New("upstream 503")}
	var bridgeErr adminOptionalRuntimeBridge
	mailUCErr := office.NewMailMessageUsecase(msgRepo, nil, nil, nil, loggateway.NewNoop())
	bridgeErr.registerCatalog(enabledCat)
	bridgeErr.registerMailMessageUsecase(mailUCErr)
	bridgeErr.registerLLMClients(callerErr, nil, loggateway.NewNoop())

	fbDraft, err := mailUCErr.GenerateReplyDraft(ctx, "u-1", "m-pub", "收到，明天对齐。")
	if err != nil || fbDraft.Source != "template" || !strings.Contains(fbDraft.Body, "收到，明天对齐。") || callerErr.callCount() != 1 {
		t.Fatalf("expected template fallback on LLM error, got %+v calls=%d err=%v", fbDraft, callerErr.callCount(), err)
	}

	// 5. LearningLoopUsecase bridge wiring works regardless of registration order.
	propStore := &stubAdminProposalStore{}
	learningUC := biz.NewLearningLoopUsecase(nil, nil, propStore, nil, loggateway.NewNoop())
	callerLL := &stubOfficeLLMCaller{reply: `{"title":"改进工具调用规范","content":"调用前先检查参数完整性。"}`}
	var bridgeLL adminOptionalRuntimeBridge
	bridgeLL.registerLearningLoopUsecase(learningUC)
	bridgeLL.registerLLMClients(callerLL, nil, loggateway.NewNoop())
	bridgeLL.registerCatalog(enabledCat)

	props, err := learningUC.GenerateProposals(ctx, "ag-any", []biz.Pattern{{
		ID:          "pat-bridge",
		AgentID:     "ag-any",
		Kind:        "tool_call",
		Description: "高频工具调用",
		Frequency:   4,
		Confidence:  0.75,
	}})
	if err != nil || len(props) != 1 || props[0].Title != "改进工具调用规范" || callerLL.callCount() != 1 {
		t.Fatalf("expected bridged LearningLoopUsecase to draft via LLM, got props=%+v calls=%d err=%v", props, callerLL.callCount(), err)
	}
}

type stubAdminProposalStore struct {
	biz.ProposalReadWriter
}

func (s *stubAdminProposalStore) Create(_ context.Context, p biz.KnowledgeProposal) (biz.KnowledgeProposal, error) {
	return p, nil
}
