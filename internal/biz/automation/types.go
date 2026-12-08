package automation

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"
)

const (
	ScopeRead     = "controlplane.read"
	ScopeWrite    = "controlplane.write"
	ScopeDispatch = "coding.dispatch"
	ScopeApprove  = "approval.review"

	StatusPairing = "pairing"
	StatusActive  = "active"
	StatusRevoked = "revoked"
)

var (
	ErrNotFound   = errors.New("automation record not found")
	ErrInvalidCode = errors.New("automation code invalid, expired or already used")
)

type Device struct {
	ID          string
	WorkspaceID string
	Name        string
	CreatedBy   int64
	TokenHash   []byte
	Scopes      []string
	TokenVersion int64
	Status      string
	CreatedAt   time.Time
	ExpiresAt   time.Time
	ActivatedAt *time.Time
	RevokedAt   *time.Time
	RevokedBy   *int64
}

type PairingCode struct {
	CodeHash  []byte
	DeviceID  string
	WorkspaceID string
	CreatedBy int64
	ExpiresAt time.Time
}

type AuthorizationCode struct {
	CodeHash     []byte
	DeviceID     string
	ClientID     string
	RedirectURI  string
	Challenge    string
	Scopes       []string
	ExpiresAt    time.Time
}

// DeviceRepo is the persistence port for scoped automation devices and one-time codes.
type DeviceRepo interface {
	CreateDevice(ctx context.Context, device Device, pairing PairingCode) error
	GetDevice(ctx context.Context, id string) (Device, error)
	ListDevices(ctx context.Context, workspaceID string, limit int) ([]Device, error)
	ActivateDevice(ctx context.Context, deviceID string, tokenHash []byte, expiresAt time.Time) (bool, error)
	GetActiveByTokenHash(ctx context.Context, tokenHash []byte) (Device, error)
	RevokeDevice(ctx context.Context, workspaceID, deviceID string, actorID int64) (bool, error)
	ConsumePairingCode(ctx context.Context, codeHash []byte) (string, error)
	CreateAuthorizationCode(ctx context.Context, code AuthorizationCode) error
	ConsumeAuthorizationCode(ctx context.Context, codeHash []byte) (AuthorizationCode, error)
}

// NormalizeScopes validates and canonicalizes requested automation scopes.
func NormalizeScopes(scopes []string) ([]string, error) {
	allowed := map[string]bool{ScopeRead: true, ScopeWrite: true, ScopeDispatch: true, ScopeApprove: true}
	seen := map[string]bool{}
	out := make([]string, 0, len(scopes))
	for _, scope := range scopes {
		scope = strings.TrimSpace(scope)
		if !allowed[scope] {
			return nil, errors.New("unknown automation scope")
		}
		if !seen[scope] {
			seen[scope] = true
			out = append(out, scope)
		}
	}
	if len(out) == 0 {
		out = append(out, ScopeRead)
	}
	if (seen[ScopeDispatch] || seen[ScopeApprove]) && !seen[ScopeWrite] {
		return nil, errors.New("write scope is required for dispatch or approval")
	}
	sort.Strings(out)
	return out, nil
}
