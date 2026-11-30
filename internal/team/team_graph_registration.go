package team

import (
	"context"
	"fmt"
	"strings"
	"time"

	"aranea-agents/internal/agent"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/event"
	"aranea-agents/internal/telemetry/turntrace"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/loggateway"

	"go.opentelemetry.io/otel/trace"
)

func (c *TeamGraphRunCoordinator) RegisterTeamGraphExecution(ctx context.Context, execID, sessionID, spiritSessionID, teamID, teamKey, teamRunID, linkedGraphID string, ct *biz.CompiledTeam) error {
	if c == nil || c.graphs == nil {
		return nil
	}
	if bridge := turntrace.FromContext(ctx); bridge != nil {
		var span trace.Span
		ctx, span = bridge.StartChild(ctx, "graph.execute.register")
		defer turntrace.EndChild(span, nil)
	}
	workspaceID := ""
	projectRoot := projectRootFromContext(ctx)
	if projectRoot != "" {
		workspaceID = workspace.IDFromContext(ctx)
	}
	if projectRoot != "" {
		if strings.TrimSpace(teamKey) == "" {
			return fmt.Errorf("shared workspace team key is missing")
		}
		base, err := workspace.ResolveBase(ctx, c.workspaceRoots)
		if err != nil {
			return fmt.Errorf("resolve shared workspace base: %w", err)
		}
		projectRoot, err = workspace.ValidateProjectRootIdentity(base, workspaceID, teamKey, sessionID, projectRoot)
		if err != nil {
			return fmt.Errorf("validate shared workspace identity: %w", err)
		}
		ctx = workspace.WithProjectRoot(ctx, projectRoot)
	}
	var run biz.TeamRunRecord
	hasRun := false
	if c.teamRunReader != nil {
		var err error
		run, err = c.teamRunReader.GetTeamRunByID(ctx, teamRunID)
		if err != nil {
			return fmt.Errorf("load team run for workspace validation: %w", err)
		}
		if err := validateSharedWorkspaceMetadata(run.DefinitionSnapshotJSON, workspaceID, projectRoot); err != nil {
			return err
		}
		if strings.TrimSpace(run.TeamID) != "" && strings.TrimSpace(run.TeamID) != strings.TrimSpace(teamID) {
			return fmt.Errorf("team run team identity mismatch")
		}
		if strings.TrimSpace(run.SessionID) != "" && strings.TrimSpace(run.SessionID) != strings.TrimSpace(sessionID) {
			return fmt.Errorf("team run session identity mismatch")
		}
		hasRun = true
	}
	execID = strings.TrimSpace(execID)
	now := time.Now()
	sess := &teamGraphRunSession{
		teamRunID:       strings.TrimSpace(teamRunID),
		teamID:          strings.TrimSpace(teamID),
		teamKey:         strings.TrimSpace(teamKey),
		sessionID:       strings.TrimSpace(sessionID),
		spiritSessionID: strings.TrimSpace(spiritSessionID),
		// S-3: finalize contexts do not carry RootTaskActivityID.
		rootTaskID:     string(agent.RootTaskActivityIDFromCtx(ctx)),
		execID:         execID,
		workspaceID:    workspaceID,
		projectRoot:    projectRoot,
		emitter:        event.TraceEmitterFromContext(ctx),
		stepDedup:      newGraphStepDedup(),
		nodeStarts:     newGraphNodeStartTracker(),
		registeredAt:   now,
		status:         biz.TeamRunStatusRunning,
		lastActivityAt: now,
	}
	if hasRun {
		sess.inputPreview = strings.TrimSpace(run.InputPreview)
		sess.definitionJSON = strings.TrimSpace(run.DefinitionSnapshotJSON)
		sess.restoreAttribution(ct, c.agentKeyFn, c.lg)
	}
	if err := c.persistSession(ctx, sess, biz.TeamRunStatusRunning); err != nil {
		return err
	}
	if err := c.graphs.RegisterTeamGraphExecution(ctx, execID, sessionID, spiritSessionID, teamID, teamRunID, linkedGraphID, ct); err != nil {
		if c.sessionRepo != nil {
			if cleanupErr := c.sessionRepo.DeleteSession(ctx, execID); cleanupErr != nil {
				c.lg.Warn("failed to roll back team graph session after registration failure",
					loggateway.StepID("team.session.rollback_fail"),
					loggateway.Str("exec_id", execID),
					loggateway.Err(cleanupErr))
			}
		}
		return err
	}
	c.mu.Lock()
	c.sessions[execID] = sess
	c.mu.Unlock()
	return nil
}
