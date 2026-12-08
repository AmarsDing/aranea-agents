package service

import (
	"encoding/json"
	nethttp "net/http"
	"strings"

	kratoshttp "github.com/go-kratos/kratos/v2/transport/http"
)

type sessionSummaryItemHTTP struct {
	ID              string `json:"id"`
	FromTurn        int    `json:"from_turn"`
	ToTurn          int    `json:"to_turn"`
	TokenEstimate   int    `json:"token_estimate"`
	SummaryMarkdown string `json:"summary_markdown"`
	CreatedAt       string `json:"created_at"`
}

type listSessionSummariesHTTPResponse struct {
	SessionID string                   `json:"session_id"`
	Items     []sessionSummaryItemHTTP `json:"items"`
}

// ListSessionSummariesHTTP serves GET /v1/sessions/{session_id}/summaries so
// the chat toolbar context-compression popover can display persisted rolling
// summaries on demand.
func (s *SessionService) ListSessionSummariesHTTP() kratoshttp.HandlerFunc {
	return func(ctx kratoshttp.Context) error {
		sessionID := strings.TrimSpace(ctx.Vars().Get("session_id"))
		w := ctx.Response()
		if sessionID == "" {
			w.WriteHeader(nethttp.StatusBadRequest)
			return nil
		}
		reqCtx := ctx.Request().Context()
		if err := s.assertSessionAccess(reqCtx, sessionID); err != nil {
			w.WriteHeader(nethttp.StatusForbidden)
			return nil
		}
		rows, err := s.uc.ListSessionSummaries(reqCtx, sessionID)
		if err != nil {
			w.WriteHeader(nethttp.StatusInternalServerError)
			return nil
		}
		items := make([]sessionSummaryItemHTTP, 0, len(rows))
		for _, r := range rows {
			items = append(items, sessionSummaryItemHTTP{
				ID:              r.ID,
				FromTurn:        r.FromTurn,
				ToTurn:          r.ToTurn,
				TokenEstimate:   r.TokenEstimate,
				SummaryMarkdown: r.SummaryMarkdown,
				CreatedAt:       r.CreatedAt,
			})
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(nethttp.StatusOK)
		return json.NewEncoder(w).Encode(listSessionSummariesHTTPResponse{
			SessionID: sessionID,
			Items:     items,
		})
	}
}
