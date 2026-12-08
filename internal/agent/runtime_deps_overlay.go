package agent

import "sync"

var (
	processRuntimeDepsMu       sync.RWMutex
	processRuntimeDepsDefaults *TRPCBuilderDeps
)

// SetProcessRuntimeDepsDefaults registers the composition-root runtime extension
// dependencies (Memory V2 stores, cross-modal visual recall, multimodal artifact
// loader, TeamCompletionChecker, toolspill Deps, CircuitBreakerRegistry, etc.)
// so every live agent build path (chat, team, graph, openai-compat) receives
// them even when constructing its own per-turn TRPCBuilderDeps struct.
// Passing nil clears the defaults (useful in tests).
func SetProcessRuntimeDepsDefaults(d *TRPCBuilderDeps) {
	processRuntimeDepsMu.Lock()
	defer processRuntimeDepsMu.Unlock()
	if d == nil {
		processRuntimeDepsDefaults = nil
		return
	}
	cp := *d
	processRuntimeDepsDefaults = &cp
}

// ApplyProcessRuntimeDefaults backfills nil process-wide optional extension
// fields on d from the composition-root defaults registered via
// SetProcessRuntimeDepsDefaults. Explicitly populated fields on d are never
// overwritten.
func (d *TRPCBuilderDeps) ApplyProcessRuntimeDefaults() {
	if d == nil {
		return
	}
	processRuntimeDepsMu.RLock()
	def := processRuntimeDepsDefaults
	processRuntimeDepsMu.RUnlock()
	if def == nil {
		return
	}
	if d.CrossModalRecall == nil {
		d.CrossModalRecall = def.CrossModalRecall
	}
	if d.MultimodalArtifactLoader == nil {
		d.MultimodalArtifactLoader = def.MultimodalArtifactLoader
	}
	if d.L4GraphTraverser == nil {
		d.L4GraphTraverser = def.L4GraphTraverser
	}
	if d.EntityFactBridge == nil {
		d.EntityFactBridge = def.EntityFactBridge
	}
	if d.MemorySceneStore == nil {
		d.MemorySceneStore = def.MemorySceneStore
	}
	if d.MemoryEvidence == nil {
		d.MemoryEvidence = def.MemoryEvidence
	}
	if d.MultimodalExactMatcher == nil {
		d.MultimodalExactMatcher = def.MultimodalExactMatcher
	}
	if d.MemoryProfileCardReader == nil {
		d.MemoryProfileCardReader = def.MemoryProfileCardReader
	}
	if d.MemoryFactInjectCounter == nil {
		d.MemoryFactInjectCounter = def.MemoryFactInjectCounter
	}
	if d.KnowledgeUsecase == nil {
		d.KnowledgeUsecase = def.KnowledgeUsecase
	}
	if d.TeamCompletionChecker == nil {
		d.TeamCompletionChecker = def.TeamCompletionChecker
	}
	if d.Spill == nil {
		d.Spill = def.Spill
	}
	if d.CircuitBreakerRegistry == nil {
		d.CircuitBreakerRegistry = def.CircuitBreakerRegistry
	}
}
