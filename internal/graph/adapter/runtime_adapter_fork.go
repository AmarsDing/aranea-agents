package adapter

import (
	"context"
	"maps"
	"strings"

	"aranea-agents/pkg/loggateway"

	"github.com/google/uuid"
	trpcgraph "trpc.group/trpc-go/trpc-agent-go/graph"
)

const (
	forkedFromLineageStateKey = "_forked_from_lineage_id"
	forkStatePatchKey         = "_fork_state_patch"
	parentExecutionIDStateKey = "parent_execution_id"
	forkedFromExecutionIDKey  = "_forked_from_execution_id"
	forkedFromCheckpointIDKey = "_forked_from_checkpoint_id"
)

// buildSafeInitialRuntimeState constructs the runtime state map for trpcGraphRuntime.Run,
// enforcing that CfgKeyCheckpointID is only retained when initialState[CfgKeyLineageID]
// matches the runtime's own lineageID. This prevents a newly generated lineageID from
// inheriting a stale checkpoint_id and crashing with ErrCheckpointNotFound.
func buildSafeInitialRuntimeState(lineageID string, initialState map[string]any) map[string]any {
	runtimeState := make(map[string]any, len(initialState)+1)
	for k, v := range initialState {
		runtimeState[k] = v
	}
	if _, hasCkpt := initialState[trpcgraph.CfgKeyCheckpointID]; hasCkpt {
		initLineage, _ := initialState[trpcgraph.CfgKeyLineageID].(string)
		ckptID, _ := initialState[trpcgraph.CfgKeyCheckpointID].(string)
		if initLineage == "" || initLineage != lineageID || strings.TrimSpace(ckptID) == "" {
			delete(runtimeState, trpcgraph.CfgKeyCheckpointID)
			delete(runtimeState, trpcgraph.CfgKeyCheckpointNS)
		}
	}
	delete(runtimeState, forkedFromLineageStateKey)
	delete(runtimeState, forkStatePatchKey)
	runtimeState[trpcgraph.CfgKeyLineageID] = lineageID
	return runtimeState
}

// prepareForkedRunState inspects initialState for a time-travel checkpoint fork request
// (_forked_from_lineage_id + checkpoint_id). When the source checkpoint exists in f.saver
// and still has remaining graph work (non-terminal), it forks the checkpoint into a brand-new
// lineage via PutFull (applying any _fork_state_patch and fork lineage metadata directly onto
// the forked checkpoint without mutating the source lineage) so runtime.Run resumes from that
// exact point on an isolated lineage. When the source checkpoint is already at __end__ (or
// saver/tuple is unavailable), it strips checkpoint resume keys so the forked state snapshot
// replays cleanly from the entry point.
func (f *trpcGraphBuilderFactory) prepareForkedRunState(ctx context.Context, initialState map[string]any) (string, map[string]any) {
	if len(initialState) == 0 {
		return "", initialState
	}
	srcLineageID, _ := initialState[forkedFromLineageStateKey].(string)
	srcCkptID, _ := initialState[trpcgraph.CfgKeyCheckpointID].(string)
	srcLineageID = strings.TrimSpace(srcLineageID)
	srcCkptID = strings.TrimSpace(srcCkptID)
	if srcLineageID == "" || srcCkptID == "" {
		if _, hasPatch := initialState[forkStatePatchKey]; hasPatch {
			cleaned := maps.Clone(initialState)
			delete(cleaned, forkStatePatchKey)
			return "", cleaned
		}
		return "", initialState
	}

	patch, _ := initialState[forkStatePatchKey].(map[string]any)
	runState := maps.Clone(initialState)
	delete(runState, forkedFromLineageStateKey)
	delete(runState, forkStatePatchKey)

	ckptNS, _ := runState[trpcgraph.CfgKeyCheckpointNS].(string)
	ckptNS = strings.TrimSpace(ckptNS)

	if f.saver != nil {
		srcCfg := trpcgraph.CreateCheckpointConfig(srcLineageID, srcCkptID, ckptNS)
		srcTuple, err := f.saver.GetTuple(ctx, srcCfg)
		if err != nil {
			if f.lg != nil {
				f.lg.Warn("graph fork checkpoint lookup failed, falling back to clean replay",
					loggateway.StepID("graph.fork_checkpoint_lookup"),
					loggateway.Str("source_lineage_id", srcLineageID),
					loggateway.Str("source_checkpoint_id", srcCkptID),
					loggateway.Err(err))
			}
		} else if srcTuple != nil && srcTuple.Checkpoint != nil && checkpointHasRemainingWork(srcTuple) {
			forkedCkpt := srcTuple.Checkpoint.Fork()
			if forkedCkpt != nil {
				if forkedCkpt.ChannelValues == nil {
					forkedCkpt.ChannelValues = make(map[string]any)
				}
				for k, v := range patch {
					forkedCkpt.ChannelValues[k] = v
				}
				for _, metaKey := range []string{parentExecutionIDStateKey, forkedFromExecutionIDKey, forkedFromCheckpointIDKey} {
					if v, ok := initialState[metaKey]; ok && v != nil {
						forkedCkpt.ChannelValues[metaKey] = v
					}
				}

				step := 0
				if srcTuple.Metadata != nil {
					step = srcTuple.Metadata.Step
				}
				meta := trpcgraph.NewCheckpointMetadata(trpcgraph.CheckpointSourceFork, step)
				meta.Parents = map[string]string{ckptNS: srcTuple.Checkpoint.ID}

				var pendingWrites []trpcgraph.PendingWrite
				if len(srcTuple.PendingWrites) > 0 {
					pendingWrites = make([]trpcgraph.PendingWrite, len(srcTuple.PendingWrites))
					copy(pendingWrites, srcTuple.PendingWrites)
				}

				newLineageID := uuid.New().String()
				putCfg := trpcgraph.CreateCheckpointConfig(newLineageID, "", ckptNS)
				savedCfg, putErr := f.saver.PutFull(ctx, trpcgraph.PutFullRequest{
					Config:        putCfg,
					Checkpoint:    forkedCkpt,
					Metadata:      meta,
					NewVersions:   forkedCkpt.ChannelVersions,
					PendingWrites: pendingWrites,
				})
				if putErr != nil {
					if f.lg != nil {
						f.lg.Warn("graph fork checkpoint save failed, falling back to clean replay",
							loggateway.StepID("graph.fork_checkpoint_save"),
							loggateway.Str("source_lineage_id", srcLineageID),
							loggateway.Str("source_checkpoint_id", srcCkptID),
							loggateway.Err(putErr))
					}
				} else {
					newCkptID := trpcgraph.GetCheckpointID(savedCfg)
					if newCkptID == "" {
						newCkptID = forkedCkpt.ID
					}
					runState[trpcgraph.CfgKeyLineageID] = newLineageID
					runState[trpcgraph.CfgKeyCheckpointID] = newCkptID
					runState[trpcgraph.CfgKeyCheckpointNS] = ckptNS
					return newLineageID, runState
				}
			}
		}
	}

	delete(runState, trpcgraph.CfgKeyCheckpointID)
	delete(runState, trpcgraph.CfgKeyCheckpointNS)
	delete(runState, trpcgraph.CfgKeyLineageID)
	return "", runState
}

func checkpointHasRemainingWork(tuple *trpcgraph.CheckpointTuple) bool {
	if tuple == nil || tuple.Checkpoint == nil {
		return false
	}
	if len(tuple.PendingWrites) > 0 || tuple.Checkpoint.IsInterrupted() || len(tuple.Checkpoint.PendingSends) > 0 {
		return true
	}
	for _, nodeID := range tuple.Checkpoint.NextNodes {
		if n := strings.TrimSpace(nodeID); n != "" && n != trpcgraph.End {
			return true
		}
	}
	return false
}
