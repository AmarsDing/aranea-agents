package service

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"aranea-agents/internal/biz/automation"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/auth"

	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"github.com/google/uuid"
)

func (s *ControlPlaneService) RegisterRoutes(srv *khttp.Server) {
	srv.Route("/").GET("/v1/control-plane/threads/{session_id}", func(ctx khttp.Context) error {
		s.threadHTTP(ctx.Response(), ctx.Request(), ctx.Vars().Get("session_id"))
		return nil
	})
	srv.Route("/").GET("/v1/control-plane/executions/{execution_id}/events", func(ctx khttp.Context) error {
		s.executionEventsHTTP(ctx.Response(), ctx.Request(), ctx.Vars().Get("execution_id"))
		return nil
	})
	srv.Route("/").GET("/v1/control-plane/devices", func(ctx khttp.Context) error {
		s.listDevicesHTTP(ctx.Response(), ctx.Request())
		return nil
	})
	srv.Route("/").POST("/v1/control-plane/devices", func(ctx khttp.Context) error {
		s.createDeviceHTTP(ctx.Response(), ctx.Request())
		return nil
	})
	srv.Route("/").DELETE("/v1/control-plane/devices/{id}", func(ctx khttp.Context) error {
		s.revokeDeviceHTTP(ctx.Response(), ctx.Request(), ctx.Vars().Get("id"))
		return nil
	})
	srv.Route("/").GET("/oauth/authorize", func(ctx khttp.Context) error {
		s.authorizeHTTP(ctx.Response(), ctx.Request())
		return nil
	})
	auth.RegisterNoAuthPath("/oauth/token")
	auth.RegisterNoAuthPath("/mcp")
	srv.Route("/").POST("/oauth/token", func(ctx khttp.Context) error {
		s.tokenHTTP(ctx.Response(), ctx.Request())
		return nil
	})
	srv.Route("/").GET("/mcp", func(ctx khttp.Context) error {
		s.mcpHTTP(ctx.Response(), ctx.Request())
		return nil
	})
	srv.Route("/").POST("/mcp", func(ctx khttp.Context) error {
		s.mcpHTTP(ctx.Response(), ctx.Request())
		return nil
	})
	srv.Route("/").DELETE("/mcp", func(ctx khttp.Context) error {
		s.mcpHTTP(ctx.Response(), ctx.Request())
		return nil
	})
}

func (s *ControlPlaneService) threadHTTP(w http.ResponseWriter, r *http.Request, sessionID string) {
	executionLimit, err := controlPlaneIntParam(r, "execution_limit", 100)
	if err != nil {
		writeControlPlaneError(w, err)
		return
	}
	approvalLimit, err := controlPlaneIntParam(r, "approval_limit", 100)
	if err != nil {
		writeControlPlaneError(w, err)
		return
	}
	view, err := s.Thread(r.Context(), sessionID, executionLimit, approvalLimit)
	if err != nil {
		writeControlPlaneError(w, err)
		return
	}
	writeControlPlaneJSON(w, http.StatusOK, view)
}

func (s *ControlPlaneService) executionEventsHTTP(w http.ResponseWriter, r *http.Request, executionID string) {
	afterSeq, err := controlPlaneInt64Param(r, "after_seq", 0)
	if err != nil {
		writeControlPlaneError(w, err)
		return
	}
	limit, err := controlPlaneIntParam(r, "limit", 100)
	if err != nil {
		writeControlPlaneError(w, err)
		return
	}
	events, err := s.ExecutionEvents(r.Context(), executionID, afterSeq, limit)
	if err != nil {
		writeControlPlaneError(w, err)
		return
	}
	writeControlPlaneJSON(w, http.StatusOK, map[string]any{"execution_id": executionID, "events": events, "after_seq": afterSeq})
}

type deviceDTO struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspace_id"`
	Name        string    `json:"name"`
	CreatedBy   int64     `json:"created_by"`
	Scopes      []string  `json:"scopes"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
	ExpiresAt   time.Time `json:"expires_at"`
	ActivatedAt *time.Time `json:"activated_at,omitempty"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
}

func deviceView(device automation.Device) deviceDTO {
	return deviceDTO{ID: device.ID, WorkspaceID: device.WorkspaceID, Name: device.Name, CreatedBy: device.CreatedBy,
		Scopes: device.Scopes, Status: device.Status, CreatedAt: device.CreatedAt, ExpiresAt: device.ExpiresAt,
		ActivatedAt: device.ActivatedAt, RevokedAt: device.RevokedAt}
}

func (s *ControlPlaneService) listDevicesHTTP(w http.ResponseWriter, r *http.Request) {
	principal, err := requireControlPlanePermission(r.Context(), "coding.manage")
	if err != nil {
		writeControlPlaneError(w, err)
		return
	}
	limit, err := controlPlaneIntParam(r, "limit", 100)
	if err != nil {
		writeControlPlaneError(w, err)
		return
	}
	if s.devices == nil {
		writeControlPlaneError(w, apierror.Unavailable(controlPlaneDomain, "automation store unavailable"))
		return
	}
	devices, err := s.devices.ListDevices(r.Context(), principal.EffectiveWorkspaceID(), limit)
	if err != nil {
		writeControlPlaneError(w, err)
		return
	}
	out := make([]deviceDTO, 0, len(devices))
	for _, device := range devices {
		out = append(out, deviceView(device))
	}
	writeControlPlaneJSON(w, http.StatusOK, map[string]any{"devices": out})
}

func (s *ControlPlaneService) createDeviceHTTP(w http.ResponseWriter, r *http.Request) {
	principal, err := requireControlPlanePermission(r.Context(), "coding.manage")
	if err != nil {
		writeControlPlaneError(w, err)
		return
	}
	if s.devices == nil {
		writeControlPlaneError(w, apierror.Unavailable(controlPlaneDomain, "automation store unavailable"))
		return
	}
	var req struct {
		Name   string   `json:"name"`
		Scopes []string `json:"scopes"`
	}
	if err := decodeControlPlaneJSON(r, &req); err != nil {
		writeControlPlaneError(w, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len([]rune(req.Name)) > 100 {
		writeControlPlaneError(w, apierror.BadRequest(controlPlaneDomain, "name must be 1-100 characters"))
		return
	}
	scopes, err := automation.NormalizeScopes(req.Scopes)
	if err != nil {
		writeControlPlaneError(w, apierror.BadRequest(controlPlaneDomain, err.Error()))
		return
	}
	for _, scope := range scopes {
		if (scope == automation.ScopeDispatch || scope == automation.ScopeApprove) && !principal.HasPermission(scope) {
			writeControlPlaneError(w, apierror.Forbidden(controlPlaneDomain, scope+" required"))
			return
		}
	}
	pairingCode, err := newAutomationSecret()
	if err != nil {
		writeControlPlaneError(w, err)
		return
	}
	now := time.Now().UTC()
	device := automation.Device{ID: uuid.NewString(), WorkspaceID: principal.EffectiveWorkspaceID(), Name: req.Name,
		CreatedBy: principal.UserID, Scopes: scopes, TokenVersion: principal.TokenVersion, Status: automation.StatusPairing,
		CreatedAt: now, ExpiresAt: now.Add(controlPlaneTokenTTL)}
	if err := s.devices.CreateDevice(r.Context(), device, automation.PairingCode{CodeHash: hashAutomationSecret(pairingCode),
		DeviceID: device.ID, WorkspaceID: device.WorkspaceID, CreatedBy: device.CreatedBy, ExpiresAt: now.Add(controlPlanePairingTTL)}); err != nil {
		writeControlPlaneError(w, err)
		return
	}
	writeControlPlaneJSON(w, http.StatusCreated, map[string]any{"device": deviceView(device), "pairing_code": pairingCode,
		"pairing_expires_at": now.Add(controlPlanePairingTTL)})
}

func (s *ControlPlaneService) revokeDeviceHTTP(w http.ResponseWriter, r *http.Request, deviceID string) {
	principal, err := requireControlPlanePermission(r.Context(), "coding.manage")
	if err != nil {
		writeControlPlaneError(w, err)
		return
	}
	if s.devices == nil {
		writeControlPlaneError(w, apierror.Unavailable(controlPlaneDomain, "automation store unavailable"))
		return
	}
	changed, err := s.devices.RevokeDevice(r.Context(), principal.EffectiveWorkspaceID(), strings.TrimSpace(deviceID), principal.UserID)
	if err != nil {
		writeControlPlaneError(w, err)
		return
	}
	if !changed {
		writeControlPlaneError(w, apierror.NotFound(controlPlaneDomain, "device not found"))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func newAutomationSecret() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", apierror.Internal(controlPlaneDomain, "failed to generate automation credential")
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func hashAutomationSecret(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

func controlPlaneIntParam(r *http.Request, name string, fallback int) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 0 {
		return 0, apierror.BadRequest(controlPlaneDomain, name+" must be a non-negative integer")
	}
	return value, nil
}

func controlPlaneInt64Param(r *http.Request, name string, fallback int64) (int64, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value < 0 {
		return 0, apierror.BadRequest(controlPlaneDomain, name+" must be a non-negative integer")
	}
	return value, nil
}

func decodeControlPlaneJSON(r *http.Request, dst any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return apierror.BadRequest(controlPlaneDomain, "invalid JSON body")
	}
	return nil
}

func writeControlPlaneJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeControlPlaneError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	code := "INTERNAL"
	message := "internal error"
	if apiErr, ok := apierror.From(err); ok {
		code = string(apiErr.Code)
		message = apiErr.Message
		switch apiErr.Code {
		case apierror.CodeBadRequest:
			status = http.StatusBadRequest
		case apierror.CodeUnauthorized:
			status = http.StatusUnauthorized
		case apierror.CodeForbidden:
			status = http.StatusForbidden
		case apierror.CodeNotFound:
			status = http.StatusNotFound
		case apierror.CodeConflict:
			status = http.StatusConflict
		case apierror.CodeUnavailable:
			status = http.StatusServiceUnavailable
		case apierror.CodeRateLimit:
			status = http.StatusTooManyRequests
		case apierror.CodeInternal:
			message = "internal error"
		}
	} else if errors.Is(err, automation.ErrInvalidCode) || errors.Is(err, automation.ErrNotFound) {
		status = http.StatusUnauthorized
		code = "INVALID_GRANT"
		message = "invalid, expired or already used code"
	}
	writeControlPlaneJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}
