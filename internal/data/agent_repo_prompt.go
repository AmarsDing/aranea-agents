package data

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/shared"
	"aranea-agents/internal/data/ent"
	"aranea-agents/internal/data/ent/agentpromptfile"
	"aranea-agents/pkg/apierror"
)

func promptFileID(agentID, name string) string {
	trimmed := strings.TrimSpace(name)
	stem := sanitizePromptFileID(trimmed)
	needsHash := stem == ""
	if !needsHash {
		for _, r := range strings.ToLower(trimmed) {
			if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '_') {
				needsHash = true
				break
			}
		}
	}
	if needsHash {
		sum := sha256.Sum256([]byte(trimmed))
		hexSuffix := hex.EncodeToString(sum[:4])
		if stem == "" {
			return fmt.Sprintf("%s_%s", agentID, hexSuffix)
		}
		return fmt.Sprintf("%s_%s_%s", agentID, stem, hexSuffix)
	}
	return fmt.Sprintf("%s_%s", agentID, stem)
}

func (r *agentRepo) ListAgentPromptFiles(ctx context.Context, agentID string) ([]biz.AgentPromptFile, error) {
	rows, err := r.data.RW().Read(ctx).AgentPromptFile.Query().
		Where(agentpromptfile.AgentIDEQ(agentID)).
		Order(agentpromptfile.BySortOrder(), agentpromptfile.ByFileName()).
		All(ctx)
	if err != nil {
		return nil, entErrToBizErr(err, "AGENT")
	}
	out := make([]biz.AgentPromptFile, 0, len(rows))
	for _, row := range rows {
		out = append(out, entPromptToBiz(row))
	}
	return out, nil
}

// ListAgentPromptFilesByAgentIDs fetches prompt files for many agents in a
// single query (batch-hydrate path), keyed by agent ID and per-agent ordered
// exactly like ListAgentPromptFiles.
func (r *agentRepo) ListAgentPromptFilesByAgentIDs(ctx context.Context, agentIDs []string) (map[string][]biz.AgentPromptFile, error) {
	out := make(map[string][]biz.AgentPromptFile, len(agentIDs))
	if len(agentIDs) == 0 {
		return out, nil
	}
	rows, err := r.data.RW().Read(ctx).AgentPromptFile.Query().
		Where(agentpromptfile.AgentIDIn(agentIDs...)).
		Order(agentpromptfile.ByAgentID(), agentpromptfile.BySortOrder(), agentpromptfile.ByFileName()).
		All(ctx)
	if err != nil {
		return nil, entErrToBizErr(err, "AGENT")
	}
	for _, row := range rows {
		out[row.AgentID] = append(out[row.AgentID], entPromptToBiz(row))
	}
	return out, nil
}

func (r *agentRepo) ReplaceAgentPromptFiles(ctx context.Context, agentID string, files []biz.AgentPromptFile) ([]biz.AgentPromptFile, error) {
	if agentID == "" {
		return nil, apierror.BadRequest("AGENT", "agent id is required")
	}
	err := r.data.ExecInTx(ctx, func(txCtx context.Context) error {
		if _, err := r.data.RW().Write(txCtx).AgentPromptFile.Delete().Where(agentpromptfile.AgentIDEQ(agentID)).Exec(txCtx); err != nil {
			return entErrToBizErr(err, "AGENT")
		}
		now := nowRFC3339()
		builders := make([]*ent.AgentPromptFileCreate, 0, len(files))
		seenIDs := make(map[string]struct{}, len(files))
		prefix := agentID + "_"
		for i, file := range files {
			if strings.TrimSpace(file.Name) == "" {
				continue
			}
			id := strings.TrimSpace(file.ID)
			// Only trust caller-supplied IDs scoped to this agent; foreign or
			// duplicate IDs are regenerated so callers cannot collide with
			// another agent's prompt file primary keys.
			if id == "" || !strings.HasPrefix(id, prefix) {
				id = promptFileID(agentID, file.Name)
			}
			if _, dup := seenIDs[id]; dup {
				id = fmt.Sprintf("%s_%d", promptFileID(agentID, file.Name), i+1)
			}
			seenIDs[id] = struct{}{}
			sortOrder := file.SortOrder
			if sortOrder == 0 {
				sortOrder = (i + 1) * 10
			}
			builders = append(builders, r.data.RW().Write(txCtx).AgentPromptFile.Create().
				SetID(id).
				SetAgentID(agentID).
				SetFileName(strings.TrimSpace(file.Name)).
				SetBody(file.Body).
				SetSortOrder(sortOrder).
				SetCreatedAt(now).
				SetUpdatedAt(now))
		}
		if len(builders) > 0 {
			if _, err := r.data.RW().Write(txCtx).AgentPromptFile.CreateBulk(builders...).Save(txCtx); err != nil {
				return entErrToBizErr(err, "AGENT")
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out, err := r.ListAgentPromptFiles(ctx, agentID)
	return out, err
}

func (r *agentRepo) CreateAgentPromptFile(ctx context.Context, f biz.AgentPromptFile) (biz.AgentPromptFile, error) {
	if f.AgentID == "" || strings.TrimSpace(f.Name) == "" {
		return biz.AgentPromptFile{}, apierror.BadRequest("AGENT", "agent_id and name are required")
	}
	id := strings.TrimSpace(f.ID)
	if id == "" || !strings.HasPrefix(id, f.AgentID+"_") {
		id = promptFileID(f.AgentID, f.Name)
	}
	now := nowRFC3339()
	created, err := r.data.RW().Write(ctx).AgentPromptFile.Create().
		SetID(id).
		SetAgentID(f.AgentID).
		SetFileName(strings.TrimSpace(f.Name)).
		SetBody(f.Body).
		SetSortOrder(f.SortOrder).
		SetCreatedAt(now).
		SetUpdatedAt(now).
		Save(ctx)
	if err != nil {
		return biz.AgentPromptFile{}, entErrToBizErr(err, "AGENT")
	}
	return entPromptToBiz(created), nil
}

func (r *agentRepo) UpdateAgentPromptFile(ctx context.Context, f biz.AgentPromptFile) (biz.AgentPromptFile, error) {
	if f.ID == "" || f.AgentID == "" {
		return biz.AgentPromptFile{}, apierror.BadRequest("AGENT", "id and agent_id are required")
	}
	// 文件 id 必须属于路径里的 agent：否则可以借自己的 agent 改写别人（含内置）的提示文件
	update := r.data.RW().Write(ctx).AgentPromptFile.UpdateOneID(f.ID).
		Where(agentpromptfile.AgentIDEQ(f.AgentID)).
		SetBody(f.Body).
		SetUpdatedAt(nowRFC3339())
	if strings.TrimSpace(f.Name) != "" {
		update = update.SetFileName(strings.TrimSpace(f.Name))
	}
	if f.SortOrder > 0 {
		update = update.SetSortOrder(f.SortOrder)
	}
	updated, err := update.Save(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return biz.AgentPromptFile{}, shared.ErrNotFound
		}
		return biz.AgentPromptFile{}, entErrToBizErr(err, "AGENT")
	}
	return entPromptToBiz(updated), nil
}

func (r *agentRepo) DeleteAgentPromptFile(ctx context.Context, agentID, id string) error {
	if agentID == "" || id == "" {
		return apierror.BadRequest("AGENT", "agent_id and id are required")
	}
	n, err := r.data.RW().Write(ctx).AgentPromptFile.Delete().
		Where(agentpromptfile.IDEQ(id), agentpromptfile.AgentIDEQ(agentID)).
		Exec(ctx)
	if err != nil {
		return entErrToBizErr(err, "AGENT")
	}
	if n == 0 {
		return shared.ErrNotFound
	}
	return nil
}
