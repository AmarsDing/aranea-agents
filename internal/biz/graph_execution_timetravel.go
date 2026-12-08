package biz

import (
	"context"
	"maps"
	"sort"
	"strings"

	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"

	"github.com/google/uuid"
)

// GraphForkInput describes a time-travel inspection, state-edit, or checkpoint fork/replay request.
type GraphForkInput struct {
	SourceExecutionID string
	CheckpointID      string
	Namespace         string
	StepIndex         int
	EditState         map[string]any
	Replay            bool
	NewExecutionID    string
}

// GraphForkResult captures the resolved checkpoint/step snapshot, optional edited
// checkpoint ID, and optional newly forked execution started from that state.
type GraphForkResult struct {
	ExecutionID      string
	SourceExecID     string
	StepIndex        int
	NodeID           string
	CheckpointID     string
	EditedCheckpoint string
	StateSnapshot    map[string]any
	ForkedExecution  *GraphExecution
	FromCheckpoint   bool
}

// ResolveCheckpointForStep loads the persisted checkpoint state matching checkpointID
// (when provided) or stepIndex (via ListCheckpoints + TimeTravelGetState). Returns
// (nil, "", nil) when no persisted checkpoint exists for this execution so callers can
// fall back to step output snapshots.
func (uc *GraphExecutionUsecase) ResolveCheckpointForStep(
	ctx context.Context,
	executionID string,
	stepIndex int,
	checkpointID string,
	namespace string,
) (*GraphCheckpointState, string, error) {
	if uc == nil {
		return nil, "", nil
	}
	exec, err := uc.loadExecution(ctx, executionID)
	if err != nil {
		return nil, "", err
	}
	snap := exec.Snapshot()
	if snap.GraphID == "" || snap.LineageID == "" {
		return nil, "", nil
	}
	// Resolve directly by checkpointID if requested.
	if cid := strings.TrimSpace(checkpointID); cid != "" {
		st, err := uc.TimeTravelGetState(ctx, executionID, cid, namespace)
		if err != nil {
			return nil, "", err
		}
		if st == nil {
			return nil, "", apierror.NotFound("GRAPH", "checkpoint not found: "+cid)
		}
		return st, resolveCheckpointNodeID(st, snap, stepIndex, true), nil
	}
	if stepIndex < 0 {
		return nil, "", apierror.BadRequest("GRAPH", "step index must be >= 0")
	}

	limit := stepIndex + 20
	if limit < 50 {
		limit = 50
	}
	list, err := uc.ListCheckpoints(ctx, executionID, namespace, limit)
	if err != nil {
		// Checkpoint saver unavailable or unconfigured — caller falls back to step snapshot.
		if uc.lg != nil {
			uc.lg.Debug("graph time-travel checkpoint list unavailable, falling back to step snapshot",
				loggateway.Str("execution_id", executionID),
				loggateway.Err(err))
		}
		return nil, "", nil
	}
	if len(list) == 0 {
		return nil, "", nil
	}

	matched, ok := matchCheckpointForStep(list, stepIndex)
	if !ok {
		return nil, "", nil
	}
	st, err := uc.TimeTravelGetState(ctx, executionID, matched.Ref.CheckpointID, matched.Ref.Namespace)
	if err != nil || st == nil {
		return nil, "", err
	}
	return st, resolveCheckpointNodeID(st, snap, stepIndex, false), nil
}

// ForkFromCheckpoint resolves a real persisted checkpoint (falling back to step snapshot
// only when checkpoint saver has no checkpoint), optionally applies state edits via
// TimeTravelEditState, and optionally forks/replays a new execution from that state.
func (uc *GraphExecutionUsecase) ForkFromCheckpoint(ctx context.Context, in GraphForkInput) (*GraphForkResult, error) {
	if strings.TrimSpace(in.SourceExecutionID) == "" {
		return nil, apierror.BadRequest("GRAPH", "execution_id is required")
	}
	if strings.TrimSpace(in.CheckpointID) == "" && in.StepIndex < 0 {
		return nil, apierror.BadRequest("GRAPH", "step index must be >= 0")
	}

	exec, err := uc.loadExecution(ctx, in.SourceExecutionID)
	if err != nil {
		return nil, err
	}
	snap := exec.Snapshot()

	res := &GraphForkResult{
		ExecutionID:  snap.ID,
		SourceExecID: snap.ID,
		StepIndex:    in.StepIndex,
	}

	ckpt, nodeID, err := uc.ResolveCheckpointForStep(ctx, in.SourceExecutionID, in.StepIndex, in.CheckpointID, in.Namespace)
	if err != nil {
		return nil, err
	}

	var baseState map[string]any
	if ckpt != nil {
		res.FromCheckpoint = true
		res.CheckpointID = ckpt.Ref.CheckpointID
		res.NodeID = nodeID
		if ckpt.Step >= 0 && strings.TrimSpace(in.CheckpointID) != "" {
			res.StepIndex = ckpt.Step
		}
		baseState = cloneStateMap(ckpt.State)
	} else {
		if in.StepIndex < 0 || in.StepIndex >= len(snap.Steps) {
			return nil, apierror.NotFound("GRAPH", "step index out of range")
		}
		step := snap.Steps[in.StepIndex]
		res.NodeID = step.NodeID
		baseState = cloneStateMap(step.OutputState)
	}

	if len(in.EditState) > 0 {
		if !in.Replay && res.FromCheckpoint && ckpt != nil {
			edited, editErr := uc.TimeTravelEditState(ctx, in.SourceExecutionID, ckpt.Ref.CheckpointID, ckpt.Ref.Namespace, in.EditState)
			if editErr != nil {
				return nil, editErr
			}
			if edited != nil {
				res.EditedCheckpoint = edited.Ref.CheckpointID
				if reloaded, rerr := uc.TimeTravelGetState(ctx, in.SourceExecutionID, edited.Ref.CheckpointID, edited.Ref.Namespace); rerr == nil && reloaded != nil && reloaded.State != nil {
					baseState = cloneStateMap(reloaded.State)
				}
			}
		}
		if baseState == nil {
			baseState = make(map[string]any, len(in.EditState))
		}
		maps.Copy(baseState, in.EditState)
	}
	res.StateSnapshot = baseState

	if in.Replay {
		newExecID := strings.TrimSpace(in.NewExecutionID)
		if newExecID == "" {
			newExecID = uuid.NewString()
		}
		replayState := cloneStateMap(baseState)
		if replayState == nil {
			replayState = map[string]any{}
		}
		replayState["_forked_from_execution_id"] = snap.ID
		replayState["parent_execution_id"] = snap.ID
		if len(in.EditState) > 0 {
			replayState["_fork_state_patch"] = cloneStateMap(in.EditState)
		} else {
			delete(replayState, "_fork_state_patch")
		}
		if ckptID := firstNonEmptyStr(res.EditedCheckpoint, res.CheckpointID); ckptID != "" {
			replayState["_forked_from_checkpoint_id"] = ckptID
			if strings.TrimSpace(snap.LineageID) != "" {
				replayState["_forked_from_lineage_id"] = strings.TrimSpace(snap.LineageID)
			}
			replayState["checkpoint_id"] = ckptID
			ckptNS := strings.TrimSpace(in.Namespace)
			if ckptNS == "" && ckpt != nil {
				ckptNS = strings.TrimSpace(ckpt.Ref.Namespace)
			}
			replayState["checkpoint_ns"] = ckptNS
		} else {
			delete(replayState, "checkpoint_id")
			delete(replayState, "checkpoint_ns")
			delete(replayState, "_forked_from_lineage_id")
		}
		forked, execErr := uc.ExecuteGraph(ctx, snap.GraphID, snap.SessionID, newExecID, replayState)
		if execErr != nil {
			return nil, execErr
		}
		res.ForkedExecution = forked
		res.ExecutionID = forked.ID
	}

	return res, nil
}

func matchCheckpointForStep(list GraphCheckpointList, stepIndex int) (GraphCheckpointInfo, bool) {
	for _, cp := range list {
		if cp.Step == stepIndex {
			return cp, true
		}
	}
	// If checkpoints are ordered newest-first (typical saver order), sort chronologically
	// by step/timestamp and fall back to positional indexing.
	ordered := append(GraphCheckpointList(nil), list...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].Step != ordered[j].Step {
			return ordered[i].Step < ordered[j].Step
		}
		return ordered[i].Timestamp.Before(ordered[j].Timestamp)
	})
	if stepIndex >= 0 && stepIndex < len(ordered) {
		return ordered[stepIndex], true
	}
	return GraphCheckpointInfo{}, false
}

func resolveCheckpointNodeID(st *GraphCheckpointState, snap *GraphExecution, stepIndex int, byCheckpointID bool) string {
	if byCheckpointID {
		if st != nil && len(st.NextNodes) > 0 && strings.TrimSpace(st.NextNodes[0]) != "" {
			return st.NextNodes[0]
		}
		if st != nil && snap != nil && st.Step >= 0 {
			if nodeID := stepNodeIDForIndex(snap.Steps, st.Step); nodeID != "" {
				return nodeID
			}
		}
		if snap != nil && snap.CurrentNode != "" {
			return snap.CurrentNode
		}
		return ""
	}
	if snap != nil && stepIndex >= 0 {
		if nodeID := stepNodeIDForIndex(snap.Steps, stepIndex); nodeID != "" {
			return nodeID
		}
	}
	if st != nil && len(st.NextNodes) > 0 && strings.TrimSpace(st.NextNodes[0]) != "" {
		return st.NextNodes[0]
	}
	if snap != nil {
		return snap.CurrentNode
	}
	return ""
}

func stepNodeIDForIndex(steps []GraphStepSnapshot, stepIdx int) string {
	if stepIdx < 0 {
		return ""
	}
	for _, s := range steps {
		if s.StepIndex == stepIdx && s.NodeID != "" {
			return s.NodeID
		}
	}
	if stepIdx < len(steps) && steps[stepIdx].NodeID != "" {
		return steps[stepIdx].NodeID
	}
	return ""
}

func cloneStateMap(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	out := make(map[string]any, len(src))
	maps.Copy(out, src)
	return out
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
