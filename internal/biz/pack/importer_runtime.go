package pack

import "aranea-agents/internal/biz"

// buildRuntimeSettings 从 AgentPackSpec 构建 AgentRuntimeSettings。
// 以平台默认值为底，spec 只覆盖显式声明的字段——未声明的字段保持默认，
// 避免零值 struct 把 ToolsEnabled/MemoryEnabled 等开关写成 false（TS9-BUG-3）。
func (im *Importer) buildRuntimeSettings(agentID string, spec AgentPackSpec) biz.AgentRuntimeSettings {
	s := biz.DefaultAgentRuntimeSettings()
	s.AgentID = agentID

	if spec.Runtime != nil {
		// Memory
		if spec.Runtime.Memory != nil {
			m := spec.Runtime.Memory
			s.MemoryEnabled = m.Enabled
			s.L0RecentWindowTurns = m.L0RecentWindowTurns
			s.L0RecentWindowTokens = m.L0RecentWindowTokens
			s.L0SummaryThreshold = m.L0SummaryThreshold
			s.L0SummaryKeepTurns = m.L0SummaryKeepTurns
			s.L0InjectL1 = m.L0InjectL1
			s.L0InjectL3 = m.L0InjectL3
			s.L0InjectL4 = m.L0InjectL4
			s.L0SnapshotMode = m.L0SnapshotMode
			s.L0SnapshotEnabled = m.L0SnapshotEnabled
			s.L1Enabled = m.L1Enabled
			s.L1BudgetTokens = m.L1BudgetTokens
			s.L2EpisodeEnabled = m.L2EpisodeEnabled
			s.L2EpisodeMinImportance = m.L2EpisodeMinImportance
			s.L2RecallEnabled = m.L2RecallEnabled
			s.L2RecallMax = m.L2RecallMax
			s.L2RetentionDays = m.L2RetentionDays
			s.L3Enabled = m.L3Enabled
			s.L3RecallTopK = m.L3RecallTopK
			s.L3RecallMinScore = m.L3RecallMinScore
			s.L4Enabled = m.L4Enabled
			s.L4GraphInjectNeighbors = m.L4GraphInjectNeighbors
			s.L4GraphMaxNeighbors = m.L4GraphMaxNeighbors
			s.L4IdentityInject = m.L4IdentityInject
		}

		// Tools
		if spec.Runtime.Tools != nil {
			s.ToolsRetryEnabled = spec.Runtime.Tools.RetryEnabled
			s.ToolsRetryMaxAttempts = spec.Runtime.Tools.RetryMaxAttempts
			s.ToolsRetryInitialIntervalMs = spec.Runtime.Tools.RetryInitialIntervalMs
			s.ToolsStreamingEnabled = spec.Runtime.Tools.StreamingEnabled
			s.ToolsCircuitBreakerEnabled = spec.Runtime.Tools.CircuitBreakerEnabled
			s.ToolsCommandSafetyEnabled = spec.Runtime.Tools.CommandSafetyEnabled
			s.ToolsExecutionTimeoutSec = spec.Runtime.Tools.ExecutionTimeoutSec
		}

		// Evolution
		if spec.Runtime.Evolution != nil {
			s.EvolutionSelfEvolve = spec.Runtime.Evolution.SelfEvolve
			s.EvolutionSkillEvolve = spec.Runtime.Evolution.SkillEvolve
			s.EvolutionMetricsEnabled = spec.Runtime.Evolution.MetricsEnabled
			s.EvolutionSuggestionsEnabled = spec.Runtime.Evolution.SuggestionsEnabled
		}

		// Reasoning
		if spec.Runtime.Reasoning != nil {
			s.ReasoningMode = spec.Runtime.Reasoning.Mode
			s.ReasoningLevel = spec.Runtime.Reasoning.Level
		}

		// RalphLoop
		if spec.Runtime.RalphLoop != nil {
			s.RalphLoopMaxIterations = spec.Runtime.RalphLoop.MaxIterations
			s.RalphLoopCompletionPromise = spec.Runtime.RalphLoop.CompletionPromise
			s.RalphLoopVerifyCommand = spec.Runtime.RalphLoop.VerifyCommand
			s.RalphLoopVerifyTimeoutSeconds = spec.Runtime.RalphLoop.VerifyTimeoutSeconds
		}

		// Context
		if spec.Runtime.Context != nil {
			s.ContextCompactionEnabled = spec.Runtime.Context.CompactionEnabled
			s.SessionSummaryEnabled = spec.Runtime.Context.SessionSummaryEnabled
			s.IntentPassEnabled = spec.Runtime.Context.IntentPassEnabled
		}
	}

	// 顶层工具策略独立于 runtime 块生效（此前在 runtime==nil 早退中丢失，
	// 导致 pack YAML 声明的 tools_deny 从未落库）。
	if spec.ToolsProfile != "" && spec.ToolsProfile != "general" {
		s.ToolsProfile = spec.ToolsProfile
	} else if spec.DomainPath != "" {
		s.ToolsProfile = biz.InferToolsProfile(spec.DomainPath)
	} else if spec.PositionKey != "" {
		_, deptKey, posKey, _ := ParseOrgKeyPath(spec.PositionKey)
		s.ToolsProfile = biz.InferToolsProfile(biz.InferDomainPath(posKey, deptKey, spec.DisplayName))
	}
	if spec.ToolsAllow != nil {
		s.ToolsAllowJSON = sliceToJSONList(spec.ToolsAllow)
	}
	if spec.ToolsDeny != nil {
		s.ToolsDenyJSON = sliceToJSONList(spec.ToolsDeny)
	}
	if spec.ToolsParallel != nil && *spec.ToolsParallel {
		s.ToolsParallelEnabled = true
	}

	// Subagents
	if spec.SubagentsEnabled != nil {
		s.SubagentsEnabled = *spec.SubagentsEnabled
	}
	if spec.SubagentsMaxConcurrency != 0 {
		s.SubagentsMaxConcurrency = spec.SubagentsMaxConcurrency
	}
	if spec.SubagentsMaxGenerationDepth != 0 {
		s.SubagentsMaxGenerationDepth = spec.SubagentsMaxGenerationDepth
	}

	// Skills
	if spec.Skills != nil {
		s.SkillLoadMode = spec.Skills.LoadMode
		s.SkillRuntimeJSON = buildSkillRuntimeJSON(spec.Skills)
	}

	// CodeExecutor
	if spec.CodeExecutor != "" {
		s.CodeExecutorType = spec.CodeExecutor
	}

	return s
}
