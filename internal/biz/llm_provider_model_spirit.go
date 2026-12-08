package biz

import (
	"context"
	"strings"

	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/loggateway"
)

// spiritModelAligner is the optional narrow interface asserted against
// LlmProviderModelUsecase.agentRefs (satisfied in production by *data.agentRepo
// / AgentRepository) so first-time model onboarding can heal an orphan seed
// model on __spirit__ without widening the required constructor contract.
type spiritModelAligner interface {
	GetAgentByAgentKey(ctx context.Context, agentKey string) (Agent, error)
	UpdateAgent(ctx context.Context, a Agent) (Agent, error)
}

// maybeAlignOrphanSpiritModel checks whether out is an enabled chat-capable model
// and, if the platform __spirit__ agent currently has an empty or unregistered
// orphan (provider, model) pair, updates __spirit__ to use out before catalog
// change hooks flush runtime caches. Existing valid user-selected models are
// never overwritten.
func (u *LlmProviderModelUsecase) maybeAlignOrphanSpiritModel(ctx context.Context, out ProviderModel) {
	if u == nil || !isEnabledChatProviderModel(out) {
		return
	}
	aligner, ok := u.agentRefs.(spiritModelAligner)
	if !ok || aligner == nil {
		return
	}

	u.spiritAlignMu.Lock()
	defer u.spiritAlignMu.Unlock()

	sysCtx := workspace.WithSystemWorkspace(ctx)
	spirit, err := aligner.GetAgentByAgentKey(sysCtx, SpiritAgentKey)
	if err != nil || strings.TrimSpace(spirit.ID) == "" {
		return
	}

	curProvider := strings.TrimSpace(spirit.Provider)
	curModel := strings.TrimSpace(spirit.Model)
	needsAlign := curProvider == "" || curModel == ""
	if !needsAlign && u.validator != nil {
		valid, valErr := u.validator.ValidateProviderPair(sysCtx, curProvider, curModel)
		if valErr == nil && !valid {
			needsAlign = true
		}
	}
	if !needsAlign {
		return
	}

	spirit.Provider = strings.TrimSpace(out.Provider)
	spirit.Model = strings.TrimSpace(out.Model)
	if _, updErr := aligner.UpdateAgent(sysCtx, spirit); updErr != nil {
		if u.lg != nil {
			u.lg.Warn("failed to auto-align __spirit__ orphan model",
				loggateway.StepID("llm_provider_model.spirit_align"),
				loggateway.Str("model_id", out.ID),
				loggateway.Err(updErr))
		}
		return
	}
	if u.lg != nil {
		u.lg.Info("auto-aligned __spirit__ orphan model to enabled chat model",
			loggateway.StepID("llm_provider_model.spirit_align"),
			loggateway.Str("previous_provider", curProvider),
			loggateway.Str("previous_model", curModel),
			loggateway.Str("provider", spirit.Provider),
			loggateway.Str("model", spirit.Model))
	}
}

// maybeRealignDisabledSpiritModel checks whether disabling out leaves __spirit__
// pointing at the newly disabled (provider, model) pair, and if so re-aligns
// __spirit__ to the first available enabled chat-capable model in the catalog
// before catalog change hooks run.
func (u *LlmProviderModelUsecase) maybeRealignDisabledSpiritModel(ctx context.Context, out ProviderModel) {
	if u == nil || out.Enabled || u.reader == nil {
		return
	}
	aligner, ok := u.agentRefs.(spiritModelAligner)
	if !ok || aligner == nil {
		return
	}

	disabledProvider := strings.TrimSpace(out.Provider)
	disabledModel := strings.TrimSpace(out.Model)
	if disabledProvider == "" || disabledModel == "" {
		return
	}

	u.spiritAlignMu.Lock()
	defer u.spiritAlignMu.Unlock()

	sysCtx := workspace.WithSystemWorkspace(ctx)
	spirit, err := aligner.GetAgentByAgentKey(sysCtx, SpiritAgentKey)
	if err != nil || strings.TrimSpace(spirit.ID) == "" {
		return
	}

	curProvider := strings.TrimSpace(spirit.Provider)
	curModel := strings.TrimSpace(spirit.Model)
	if curProvider != disabledProvider || curModel != disabledModel {
		return
	}

	models, err := u.reader.ListProviderModels(sysCtx)
	if err != nil {
		if u.lg != nil {
			u.lg.Warn("failed to list models while re-aligning disabled __spirit__ model",
				loggateway.StepID("llm_provider_model.spirit_realign"),
				loggateway.Str("model_id", out.ID),
				loggateway.Err(err))
		}
		return
	}

	var candidate *ProviderModel
	for i := range models {
		m := models[i]
		if !isEnabledChatProviderModel(m) {
			continue
		}
		if strings.TrimSpace(m.Provider) == disabledProvider && strings.TrimSpace(m.Model) == disabledModel {
			continue
		}
		candidate = &m
		break
	}
	if candidate == nil {
		return
	}

	spirit.Provider = strings.TrimSpace(candidate.Provider)
	spirit.Model = strings.TrimSpace(candidate.Model)
	if _, updErr := aligner.UpdateAgent(sysCtx, spirit); updErr != nil {
		if u.lg != nil {
			u.lg.Warn("failed to re-align __spirit__ after disabling active model",
				loggateway.StepID("llm_provider_model.spirit_realign"),
				loggateway.Str("model_id", out.ID),
				loggateway.Err(updErr))
		}
		return
	}
	if u.lg != nil {
		u.lg.Info("re-aligned __spirit__ after disabling active model",
			loggateway.StepID("llm_provider_model.spirit_realign"),
			loggateway.Str("previous_provider", curProvider),
			loggateway.Str("previous_model", curModel),
			loggateway.Str("provider", spirit.Provider),
			loggateway.Str("model", spirit.Model))
	}
}
