package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"aranea-agents/internal/biz/channellockdown"
	"aranea-agents/internal/biz/discussion"
	"aranea-agents/internal/biz/fleet"
	"aranea-agents/internal/biz/sessionimport"
	"aranea-agents/internal/biz/sourceauto"
	"aranea-agents/pkg/apierror"
)

func (e *ExtensionsEndpoints) handleMCPHubSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeExtError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if _, _, ok := e.requireAuthenticatedAdmin(w, r); !ok {
		return
	}
	hub := ActiveMCPHub()
	if hub == nil {
		writeExtError(w, http.StatusServiceUnavailable, "mcp hub not initialized")
		return
	}
	var in struct {
		Query  string `json:"query"`
		Server string `json:"server"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&in); err != nil {
		writeExtError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	writeExtJSON(w, http.StatusOK, hub.SearchToolsContext(r.Context(), in.Query, in.Server))
}

func (e *ExtensionsEndpoints) handleCheckpoints(w http.ResponseWriter, r *http.Request) {
	_, wsID, ok := e.requireAuthenticatedAdmin(w, r)
	if !ok {
		return
	}
	if e.fleetUC == nil {
		writeExtJSON(w, http.StatusOK, map[string]any{"items": []fleet.WorktreeCheckpoint{}})
		return
	}
	switch r.Method {
	case http.MethodGet:
		items, err := e.fleetUC.ListCheckpoints(r.Context())
		if err != nil {
			writeExtError(w, http.StatusInternalServerError, "failed to list checkpoints")
			return
		}
		writeExtJSON(w, http.StatusOK, map[string]any{"items": filterCheckpointsByWorkspace(items, wsID)})
	case http.MethodPost:
		var in struct {
			WorkspaceID string `json:"workspace_id"` // Fleet Git worktree ID (e.g. "ws-main")
			Status      string `json:"status"`
			Comment     string `json:"comment"`
			Agent       string `json:"agent"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&in); err != nil {
			writeExtError(w, http.StatusBadRequest, "invalid json payload")
			return
		}
		worktreeID := strings.TrimSpace(in.WorkspaceID)
		if worktreeID == "" {
			writeExtError(w, http.StatusBadRequest, "workspace_id (worktree id) is required")
			return
		}
		cp, err := e.fleetUC.SetCheckpointForTenant(r.Context(), wsID, worktreeID, in.Status, in.Comment, "", in.Agent)
		if err != nil {
			if ae, ok := apierror.From(err); ok {
				switch ae.Code {
				case apierror.CodeBadRequest:
					writeExtError(w, http.StatusBadRequest, ae.Message)
				case apierror.CodeForbidden:
					writeExtError(w, http.StatusForbidden, ae.Message)
				default:
					writeExtError(w, http.StatusInternalServerError, "failed to save checkpoint")
				}
				return
			}
			writeExtError(w, http.StatusInternalServerError, "failed to save checkpoint")
			return
		}
		writeExtJSON(w, http.StatusOK, cp)
	default:
		writeExtError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (e *ExtensionsEndpoints) handleQuotaPace(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeExtError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if _, _, ok := e.requireAuthenticatedAdmin(w, r); !ok {
		return
	}
	var in struct {
		Items []struct {
			AgentID      string  `json:"agent_id"`
			Label        string  `json:"label"`
			UsedPercent  float64 `json:"used_percent"`
			WindowHours  float64 `json:"window_hours"`
			RemainingHrs float64 `json:"remaining_hours"`
		} `json:"items"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		writeExtError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	now := time.Now().UTC()
	snaps := make([]fleet.AgentQuotaSnapshot, 0, len(in.Items))
	for _, it := range in.Items {
		snaps = append(snaps, fleet.AgentQuotaSnapshot{
			AgentID: it.AgentID,
			Window: fleet.QuotaWindow{
				Label:        it.Label,
				UsedPercent:  it.UsedPercent,
				WindowLength: time.Duration(it.WindowHours * float64(time.Hour)),
				ResetsAt:     now.Add(time.Duration(it.RemainingHrs * float64(time.Hour))),
			},
		})
	}
	ranked := fleet.RankAgentsByQuota(snaps, now)
	writeExtJSON(w, http.StatusOK, map[string]any{"ranked": ranked})
}

func (e *ExtensionsEndpoints) handleDiscussionRecommend(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeExtError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if _, _, ok := e.requireAuthenticatedAdmin(w, r); !ok {
		return
	}
	var in struct {
		Topic   string              `json:"topic"`
		Members []discussion.Member `json:"members"`
		Summary string              `json:"summary"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		writeExtError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	fmtKind, reason := discussion.RecommendFormat(in.Topic)
	aliases := discussion.AnonymousAliases(in.Members)
	resp := map[string]any{
		"format":            fmtKind,
		"reason":            reason,
		"anonymous_aliases": aliases,
	}
	if strings.TrimSpace(in.Summary) != "" {
		resp["coding_task_brief"] = discussion.BuildCodingTaskBriefFromConclusion(in.Topic, fmtKind, in.Summary)
	}
	writeExtJSON(w, http.StatusOK, resp)
}

func (e *ExtensionsEndpoints) handleHandoffPreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeExtError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if _, _, ok := e.requireAuthenticatedAdmin(w, r); !ok {
		return
	}
	var in struct {
		FromAgent   string                      `json:"from_agent"`
		ToAgent     string                      `json:"to_agent"`
		Permission  string                      `json:"permission"`
		TargetPerms []string                    `json:"target_perms"`
		WorkDir     string                      `json:"work_dir"`
		Branch      string                      `json:"branch"`
		UserNote    string                      `json:"user_note"`
		Turns       []sessionimport.VisibleTurn `json:"turns"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&in); err != nil {
		writeExtError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	bundle := sessionimport.BuildHandoffBundle(in.FromAgent, in.ToAgent, in.Permission, in.TargetPerms, in.WorkDir, in.Branch, in.UserNote, in.Turns)
	writeExtJSON(w, http.StatusOK, bundle)
}

func (e *ExtensionsEndpoints) handleSourceAutoSimulate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeExtError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if _, _, ok := e.requireAuthenticatedAdmin(w, r); !ok {
		return
	}
	var in struct {
		HasBaseline      *bool                 `json:"has_baseline"`
		Baseline         sourceauto.IssueFacts `json:"baseline"`
		Current          sourceauto.IssueFacts `json:"current"`
		Cycle            int                   `json:"cycle"`
		PR               sourceauto.PRState    `json:"pr"`
		OutboundQuestion string                `json:"outbound_question"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		writeExtError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	hasBaseline := true
	if in.HasBaseline != nil {
		hasBaseline = *in.HasBaseline
	}
	reconcile := sourceauto.ReconcileFacts(in.Baseline, in.Current)
	handoff := sourceauto.DecidePostHandoff(sourceauto.ReworkInput{
		HasBaseline: hasBaseline,
		Baseline:    in.Baseline,
		Current:     in.Current,
		Cycle:       in.Cycle,
		PR:          in.PR,
		Now:         time.Now().UTC(),
	})
	sanitizedQ := ""
	if strings.TrimSpace(in.OutboundQuestion) != "" {
		sanitizedQ = sourceauto.SanitizeOutboundQuestion(in.OutboundQuestion, false, nil)
	}
	writeExtJSON(w, http.StatusOK, map[string]any{
		"reconcile":          reconcile,
		"post_handoff":       handoff,
		"sanitized_question": sanitizedQ,
	})
}

func (e *ExtensionsEndpoints) handleLockdownVerify(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeExtError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if _, _, ok := e.requireAuthenticatedAdmin(w, r); !ok {
		return
	}
	var in struct {
		Agent      string `json:"agent"`
		Platform   string `json:"platform"`
		SampleText string `json:"sample_text"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		writeExtError(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	caps := channellockdown.CapabilitiesFor(in.Agent)
	sanitized, redacted := channellockdown.SanitizeOutboundReply(in.Platform, in.SampleText, "", nil)
	writeExtJSON(w, http.StatusOK, map[string]any{
		"agent":            in.Agent,
		"capabilities":     caps,
		"sanitized_output": sanitized,
		"redacted":         redacted,
	})
}
