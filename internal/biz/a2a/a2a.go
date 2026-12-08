// Package a2a implements agent-to-agent card management, invocation, and gateway workflows.
package a2a

import (
	"aranea-agents/pkg/apierror"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"strings"
	"sync"
	"time"
)

// Capability describes one callable capability on an agent.
type Capability struct {
	Name             string
	Description      string
	InputSchemaJSON  string
	OutputSchemaJSON string
}

// AgentCard is the public A2A profile of an agent.
type AgentCard struct {
	AgentID      string
	DisplayName  string
	Workspace    string
	Enabled      bool
	Capabilities []Capability
	UpdatedAt    string
	Source       string
	EndpointURL  string
	RemoteURL    string
}

// Invocation records one call from one agent to another.
type Invocation struct {
	ID              string
	CallerAgentID   string
	CalleeAgentID   string
	CallerSessionID string
	Capability      string
	PayloadJSON     string
	Status          string // pending | running | success | error | timeout
	ResultJSON      string
	ErrorMessage    string
	DurationMs      int
	TimeoutSeconds  int
}

// AuditEntry is one row in the audit log.
type AuditEntry struct {
	ID            string
	InvokeID      string
	CallerAgentID string
	CalleeAgentID string
	Capability    string
	Status        string
	DurationMs    int
	Workspace     string
	CreatedAt     string
}

// RemoteAgent registers an external A2A service in a workspace catalog.
type RemoteAgent struct {
	ID              string
	Workspace       string
	DisplayName     string
	RemoteURL       string
	AgentCardURL    string
	AuthType        string
	AuthConfigJSON  string
	Enabled         bool
	DiscoveredCard  AgentCard
	OrgID           string // federation org association; "" = workspace-level remote agent (non-federated)
	LastHealthAt    string
	LastHealthOK    bool
	LastHealthError string
	CreatedAt       string
	UpdatedAt       string
}

// RegisterRemoteAgentInput is the create payload for remote registry entries.
type RegisterRemoteAgentInput struct {
	Workspace      string
	RemoteURL      string
	AgentCardURL   string
	DisplayName    string
	AuthType       string
	AuthConfigJSON string
	Enabled        bool
	OrgID          string // optional: associate with a federation org
}

// UpdateRemoteAgentInput patches mutable metadata on a registered remote agent.
type UpdateRemoteAgentInput struct {
	ID          string
	DisplayName *string
	Workspace   *string
	Enabled     *bool
	OrgID       *string
}

// RemoteAgentUpdater is an optional narrow port satisfied by repos that support
// in-place updates of remote agent metadata without widening RemoteAgentRepo.
// Stability:evolving
type RemoteAgentUpdater interface {
	UpdateRemoteAgent(ctx context.Context, agent RemoteAgent) (RemoteAgent, error)
}

// RemoteCardDiscoverInput fetches a remote AgentCard without persisting.
type RemoteCardDiscoverInput struct {
	RemoteURL      string
	AuthType       string
	AuthConfigJSON string
}

// GatewayEntry is a federated discover row for the A2A gateway catalog.
type GatewayEntry struct {
	Card        AgentCard
	Source      string
	RegistryID  string
	EndpointURL string
	RemoteURL   string
	Healthy     bool
}

// GatewayDiscoverInput filters gateway catalog rows.
type GatewayDiscoverInput struct {
	Workspace   string
	Capability  string
	CheckHealth bool
}

// CardRepo handles agent card persistence and queries.
// Stability:stable
type CardRepo interface {
	UpsertAgentCard(ctx context.Context, card AgentCard) (AgentCard, error)
	GetAgentCard(ctx context.Context, agentID string) (AgentCard, error)
	ListEnabledCards(ctx context.Context, workspace, capability string) ([]AgentCard, error)
}

// InvocationRepo handles A2A invocation persistence.
// Stability:stable
type InvocationRepo interface {
	CreateInvocation(ctx context.Context, inv Invocation) (Invocation, error)
	UpdateInvocation(ctx context.Context, inv Invocation) error
}

// AuditRepo handles A2A audit logging.
// Stability:stable
type AuditRepo interface {
	InsertAudit(ctx context.Context, entry AuditEntry) error
	ListAudit(ctx context.Context, callerID, calleeID string, limit, offset int) ([]AuditEntry, int, error)
}

// RemoteAgentRepo handles remote agent CRUD and discovery.
// Stability:evolving
type RemoteAgentRepo interface {
	CreateRemoteAgent(ctx context.Context, agent RemoteAgent) (RemoteAgent, error)
	ListRemoteAgents(ctx context.Context, workspace string) ([]RemoteAgent, error)
	DeleteRemoteAgent(ctx context.Context, id string) error
	GetRemoteAgent(ctx context.Context, id string) (RemoteAgent, error)
	DiscoverRemoteCard(ctx context.Context, input RemoteCardDiscoverInput) (AgentCard, error)
	UpdateRemoteAgentHealth(ctx context.Context, id string, ok bool, errMsg string) error
	MapEndpointEnabled(ctx context.Context, agentIDs []string) (map[string]bool, error)
}

// Repo is a convenience aggregate for Wire binding.
// Deprecated: consumers should depend on individual sub-interfaces.
type Repo interface {
	CardRepo
	InvocationRepo
	AuditRepo
	RemoteAgentRepo
}

// RetryPolicy configures retry behavior for A2A remote invocations.
type RetryPolicy struct {
	MaxRetries     int           // Maximum retry attempts (default 2)
	InitialBackoff time.Duration // Initial backoff duration (default 500ms)
	MaxBackoff     time.Duration // Maximum backoff cap (default 5s)
}

// Default retry policy constants.
const (
	defaultMaxRetries             = 2
	defaultInitialBackoff         = 500 * time.Millisecond
	defaultMaxBackoff             = 5 * time.Second
	DefaultRemoteInvokeTimeoutSec = 30 // Default timeout for remote A2A invocations in seconds
)

// DefaultRetryPolicy returns a sensible default retry policy.
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{
		MaxRetries:     defaultMaxRetries,
		InitialBackoff: defaultInitialBackoff,
		MaxBackoff:     defaultMaxBackoff,
	}
}

// Source constants.
const (
	SourceLocal  = "local"
	SourceRemote = "remote"
)

// AuthType constants for remote agent authentication.
// Must stay in sync with the runtime client field names
// (internal/a2a/remote_client.go a2aAuthConfig).
const (
	AuthTypeNone   = "none"
	AuthTypeBearer = "bearer"
	AuthTypeAPIKey = "api_key"
	AuthTypeMTLS   = "mtls"
)

var validAuthTypes = map[string]bool{
	AuthTypeNone:   true,
	AuthTypeBearer: true,
	AuthTypeAPIKey: true,
	AuthTypeMTLS:   true,
}

// ValidateAuthConfig checks that authType is valid and authConfigJSON matches the type.
func ValidateAuthConfig(authType, authConfigJSON string) error {
	at := strings.TrimSpace(authType)
	if at == "" {
		at = AuthTypeNone
	}
	if !validAuthTypes[at] {
		return apierror.BadRequest("A2A", "invalid auth_type: %s", at)
	}
	cfg := strings.TrimSpace(authConfigJSON)
	switch at {
	case AuthTypeNone:
		// No config needed; ignore any provided config silently.
		return nil
	case AuthTypeBearer, AuthTypeAPIKey:
		// Runtime (apiKeyClientOptions) accepts "api_key" with "token" fallback;
		// "header_name" is optional.
		var m map[string]interface{}
		if err := json.Unmarshal([]byte(cfg), &m); err != nil {
			return apierror.BadRequest("A2A", "auth_config_json must be valid JSON for %s auth", at)
		}
		if !hasNonEmptyString(m, "api_key") && !hasNonEmptyString(m, "token") {
			return apierror.BadRequest("A2A", "%s auth_config_json must contain 'api_key' or 'token' field", at)
		}
	case AuthTypeMTLS:
		var m map[string]interface{}
		if err := json.Unmarshal([]byte(cfg), &m); err != nil {
			return apierror.BadRequest("A2A", "auth_config_json must be valid JSON for mtls auth")
		}
		if !hasNonEmptyString(m, "cert_file") {
			return apierror.BadRequest("A2A", "mtls auth_config_json must contain 'cert_file' field")
		}
		if !hasNonEmptyString(m, "key_file") {
			return apierror.BadRequest("A2A", "mtls auth_config_json must contain 'key_file' field")
		}
	}
	return nil
}

// hasNonEmptyString reports whether m[key] exists and is a non-blank string.
func hasNonEmptyString(m map[string]interface{}, key string) bool {
	v, ok := m[key]
	if !ok {
		return false
	}
	s, ok := v.(string)
	return ok && strings.TrimSpace(s) != ""
}

// AgentLookup provides read-only access to agent metadata for workspace resolution.
// Stability:evolving
type AgentLookup interface {
	GetAgentByID(ctx context.Context, id string) (AgentMeta, error)
}

// AgentMeta is a minimal agent metadata subset needed by A2A.
type AgentMeta struct {
	DisplayName string
	Workspace   string
}

// Usecase implements A2A card management and invocation logic.
type Usecase struct {
	cardRepo       CardRepo
	invocationRepo InvocationRepo
	auditRepo      AuditRepo
	remoteRepo     RemoteAgentRepo
	agents         AgentLookup
}

// NewUsecase constructs an A2AUsecase.
func NewUsecase(card CardRepo, invocation InvocationRepo, audit AuditRepo, remote RemoteAgentRepo, agents AgentLookup) *Usecase {
	return &Usecase{cardRepo: card, invocationRepo: invocation, auditRepo: audit, remoteRepo: remote, agents: agents}
}

// NewID generates a random A2A entity ID.
// Returns an error if crypto/rand fails (extremely rare on healthy systems).
func NewID() (string, error) {
	buf := make([]byte, 10)
	if _, err := rand.Read(buf); err != nil {
		return "", apierror.Internal(apierror.DomainA2A, "crypto/rand.Read failed: %v", err)
	}
	return "a2a-" + hex.EncodeToString(buf), nil
}

// UpdateAgentCard sets or updates the A2A card for an agent.
func (u *Usecase) UpdateAgentCard(ctx context.Context, card AgentCard) (AgentCard, error) {
	if strings.TrimSpace(card.AgentID) == "" {
		return AgentCard{}, apierror.BadRequest("A2A", "agent_id is required")
	}
	// Fill workspace/displayName from agent metadata when not provided.
	if u.agents != nil && (strings.TrimSpace(card.Workspace) == "" || strings.TrimSpace(card.DisplayName) == "") {
		if meta, err := u.agents.GetAgentByID(ctx, card.AgentID); err == nil {
			if strings.TrimSpace(card.DisplayName) == "" {
				card.DisplayName = strings.TrimSpace(meta.DisplayName)
			}
			if strings.TrimSpace(card.Workspace) == "" {
				card.Workspace = strings.TrimSpace(meta.Workspace)
			}
		}
	}
	return u.cardRepo.UpsertAgentCard(ctx, card)
}

// GetAgentCard returns the A2A card for one agent.
func (u *Usecase) GetAgentCard(ctx context.Context, agentID string) (AgentCard, error) {
	if strings.TrimSpace(agentID) == "" {
		return AgentCard{}, apierror.BadRequest("A2A", "agent_id is required")
	}
	return u.cardRepo.GetAgentCard(ctx, agentID)
}

// Discover returns A2A-enabled agents in a workspace, optionally filtered by capability.
func (u *Usecase) Discover(ctx context.Context, workspace, capability string) ([]AgentCard, error) {
	workspace = strings.TrimSpace(workspace)
	capability = strings.TrimSpace(capability)
	local, err := u.cardRepo.ListEnabledCards(ctx, workspace, capability)
	if err != nil {
		return nil, err
	}
	remote, err := u.remoteRepo.ListRemoteAgents(ctx, workspace)
	if err != nil {
		return nil, err
	}
	out := make([]AgentCard, 0, len(local)+len(remote))
	for _, c := range local {
		c.Source = SourceLocal
		out = append(out, c)
	}
	for _, r := range remote {
		if !r.Enabled {
			continue
		}
		card := r.DiscoveredCard
		if card.AgentID == "" {
			card.AgentID = r.ID
		}
		if card.DisplayName == "" {
			card.DisplayName = r.DisplayName
		}
		if card.Workspace == "" {
			card.Workspace = r.Workspace
		}
		card.Enabled = true
		card.Source = SourceRemote
		card.RemoteURL = r.RemoteURL
		if capability != "" {
			found := false
			for _, c := range card.Capabilities {
				if c.Name == capability {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		out = append(out, card)
	}
	return out, nil
}

// ensureRemoteRepo checks that the remote repo is available.
func (u *Usecase) ensureRemoteRepo() error {
	if u == nil || u.remoteRepo == nil {
		return apierror.Internal("A2A", "a2a repo not configured")
	}
	return nil
}

// GetRemoteAgent returns one remote registry entry by id.
func (u *Usecase) GetRemoteAgent(ctx context.Context, id string) (RemoteAgent, error) {
	if err := u.ensureRemoteRepo(); err != nil {
		return RemoteAgent{}, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return RemoteAgent{}, apierror.BadRequest("A2A", "id is required")
	}
	agent, err := u.remoteRepo.GetRemoteAgent(ctx, id)
	if err != nil {
		return RemoteAgent{}, err
	}
	return agent, nil
}

// StartInvocation records a new invocation and returns it in status=pending.
func (u *Usecase) StartInvocation(ctx context.Context, inv Invocation) (Invocation, error) {
	inv.CallerAgentID = strings.TrimSpace(inv.CallerAgentID)
	inv.CalleeAgentID = strings.TrimSpace(inv.CalleeAgentID)
	inv.Capability = strings.TrimSpace(inv.Capability)
	if inv.CalleeAgentID == "" {
		return Invocation{}, apierror.BadRequest("A2A", "callee_agent_id is required")
	}
	if inv.Capability == "" {
		return Invocation{}, apierror.BadRequest("A2A", "capability is required")
	}
	if inv.PayloadJSON == "" {
		inv.PayloadJSON = "{}"
	}
	if inv.ID == "" {
		id, err := NewID()
		if err != nil {
			return Invocation{}, err
		}
		inv.ID = id
	}
	if inv.Status == "" {
		inv.Status = "pending"
	}
	if inv.TimeoutSeconds <= 0 {
		inv.TimeoutSeconds = DefaultRemoteInvokeTimeoutSec
	}
	return u.invocationRepo.CreateInvocation(ctx, inv)
}

// FinishInvocation updates an invocation with the result.
func (u *Usecase) FinishInvocation(ctx context.Context, inv Invocation) error {
	return u.invocationRepo.UpdateInvocation(ctx, inv)
}

// AppendAudit writes one audit log record.
func (u *Usecase) AppendAudit(ctx context.Context, entry AuditEntry) error {
	if entry.ID == "" {
		id, err := NewID()
		if err != nil {
			return err
		}
		entry.ID = id
	}
	return u.auditRepo.InsertAudit(ctx, entry)
}

// ListAudit returns audit log records with bounded pagination.
func (u *Usecase) ListAudit(ctx context.Context, callerID, calleeID string, limit, offset int) ([]AuditEntry, int, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > maxAuditQueryLimit {
		limit = maxAuditQueryLimit
	}
	if offset < 0 {
		offset = 0
	}
	return u.auditRepo.ListAudit(ctx, callerID, calleeID, limit, offset)
}

// MapEndpointEnabled batch-loads a2a_agent_cards.enabled for catalog agent ids.
func (u *Usecase) MapEndpointEnabled(ctx context.Context, agentIDs []string) (map[string]bool, error) {
	if err := u.ensureRemoteRepo(); err != nil {
		return map[string]bool{}, nil
	}
	return u.remoteRepo.MapEndpointEnabled(ctx, agentIDs)
}

// RegisterRemoteAgent validates input, discovers the remote card, and persists.
func (u *Usecase) RegisterRemoteAgent(ctx context.Context, in RegisterRemoteAgentInput) (RemoteAgent, error) {
	if err := u.ensureRemoteRepo(); err != nil {
		return RemoteAgent{}, err
	}
	remoteURL := strings.TrimSpace(in.RemoteURL)
	if remoteURL == "" {
		return RemoteAgent{}, apierror.BadRequest("A2A", "remote_url is required")
	}
	if err := ValidateAuthConfig(in.AuthType, in.AuthConfigJSON); err != nil {
		return RemoteAgent{}, err
	}
	card, err := u.remoteRepo.DiscoverRemoteCard(ctx, RemoteCardDiscoverInput{
		RemoteURL:      remoteURL,
		AuthType:       in.AuthType,
		AuthConfigJSON: in.AuthConfigJSON,
	})
	if err != nil {
		return RemoteAgent{}, err
	}
	display := strings.TrimSpace(in.DisplayName)
	if display == "" {
		display = card.DisplayName
	}
	ws := strings.TrimSpace(in.Workspace)
	if ws == "" {
		ws = strings.TrimSpace(card.Workspace)
	}
	agentCardURL := strings.TrimSpace(in.AgentCardURL)
	if agentCardURL == "" {
		agentCardURL = remoteURL
	}
	authType := strings.TrimSpace(in.AuthType)
	if authType == "" {
		authType = AuthTypeNone
	}
	return u.remoteRepo.CreateRemoteAgent(ctx, RemoteAgent{
		Workspace:      ws,
		DisplayName:    display,
		RemoteURL:      remoteURL,
		AgentCardURL:   agentCardURL,
		AuthType:       authType,
		AuthConfigJSON: strings.TrimSpace(in.AuthConfigJSON),
		Enabled:        in.Enabled,
		DiscoveredCard: card,
		OrgID:          strings.TrimSpace(in.OrgID),
	})
}

// UpdateRemoteAgent updates mutable metadata (display name, workspace, enabled, org_id).
func (u *Usecase) UpdateRemoteAgent(ctx context.Context, in UpdateRemoteAgentInput) (RemoteAgent, error) {
	if err := u.ensureRemoteRepo(); err != nil {
		return RemoteAgent{}, err
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return RemoteAgent{}, apierror.BadRequest("A2A", "id is required")
	}
	updater, ok := u.remoteRepo.(RemoteAgentUpdater)
	if !ok {
		return RemoteAgent{}, apierror.Internal("A2A", "remote agent update not supported by repo")
	}
	existing, err := u.remoteRepo.GetRemoteAgent(ctx, id)
	if err != nil {
		return RemoteAgent{}, err
	}
	if in.DisplayName != nil {
		existing.DisplayName = strings.TrimSpace(*in.DisplayName)
	}
	if in.Workspace != nil {
		existing.Workspace = strings.TrimSpace(*in.Workspace)
	}
	if in.Enabled != nil {
		existing.Enabled = *in.Enabled
	}
	if in.OrgID != nil {
		existing.OrgID = strings.TrimSpace(*in.OrgID)
	}
	return updater.UpdateRemoteAgent(ctx, existing)
}

// ProbeRemoteAgent actively probes one remote agent, refreshes its cached card
// on success, and persists health status either way. Returns the updated row.
func (u *Usecase) ProbeRemoteAgent(ctx context.Context, id string) (RemoteAgent, error) {
	if err := u.ensureRemoteRepo(); err != nil {
		return RemoteAgent{}, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return RemoteAgent{}, apierror.BadRequest("A2A", "id is required")
	}
	existing, err := u.remoteRepo.GetRemoteAgent(ctx, id)
	if err != nil {
		return RemoteAgent{}, err
	}
	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	card, probeErr := u.remoteRepo.DiscoverRemoteCard(probeCtx, RemoteCardDiscoverInput{
		RemoteURL:      existing.RemoteURL,
		AuthType:       existing.AuthType,
		AuthConfigJSON: existing.AuthConfigJSON,
	})
	persistCtx, persistCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer persistCancel()
	if probeErr == nil {
		if writer, ok := u.remoteRepo.(RemoteAgentCardWriter); ok {
			_ = writer.UpdateRemoteAgentCard(persistCtx, id, card)
		}
		_ = u.remoteRepo.UpdateRemoteAgentHealth(persistCtx, id, true, "")
		existing.DiscoveredCard = card
		existing.LastHealthOK = true
		existing.LastHealthError = ""
		existing.LastHealthAt = time.Now().UTC().Format(time.RFC3339)
	} else {
		_ = u.remoteRepo.UpdateRemoteAgentHealth(persistCtx, id, false, probeErr.Error())
		existing.LastHealthOK = false
		existing.LastHealthError = probeErr.Error()
		existing.LastHealthAt = time.Now().UTC().Format(time.RFC3339)
	}
	if refreshed, err := u.remoteRepo.GetRemoteAgent(persistCtx, id); err == nil {
		return refreshed, nil
	}
	return existing, nil
}

// ListRemoteAgents returns registry entries for a workspace.
func (u *Usecase) ListRemoteAgents(ctx context.Context, workspace string) ([]RemoteAgent, error) {
	if err := u.ensureRemoteRepo(); err != nil {
		return nil, err
	}
	return u.remoteRepo.ListRemoteAgents(ctx, strings.TrimSpace(workspace))
}

// DeleteRemoteAgent removes a remote registry entry.
func (u *Usecase) DeleteRemoteAgent(ctx context.Context, id string) error {
	if err := u.ensureRemoteRepo(); err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return apierror.BadRequest("A2A", "id is required")
	}
	return u.remoteRepo.DeleteRemoteAgent(ctx, id)
}

// DiscoverRemoteAgent fetches AgentCard metadata from a remote URL.
func (u *Usecase) DiscoverRemoteAgent(ctx context.Context, in RemoteCardDiscoverInput) (AgentCard, error) {
	if err := u.ensureRemoteRepo(); err != nil {
		return AgentCard{}, err
	}
	if strings.TrimSpace(in.RemoteURL) == "" {
		return AgentCard{}, apierror.BadRequest("A2A", "remote_url is required")
	}
	if err := ValidateAuthConfig(in.AuthType, in.AuthConfigJSON); err != nil {
		return AgentCard{}, err
	}
	return u.remoteRepo.DiscoverRemoteCard(ctx, in)
}

// PersistRemoteHealth stores the latest gateway health probe result for a remote registry entry.
func (u *Usecase) PersistRemoteHealth(ctx context.Context, id string, ok bool, errMsg string) error {
	if err := u.ensureRemoteRepo(); err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return apierror.BadRequest("A2A", "id is required")
	}
	return u.remoteRepo.UpdateRemoteAgentHealth(ctx, id, ok, errMsg)
}

// GatewayDiscover aggregates local enabled endpoints and remote registry entries.
func (u *Usecase) GatewayDiscover(ctx context.Context, in GatewayDiscoverInput, publicBaseURL string) ([]GatewayEntry, error) {
	if err := u.ensureRemoteRepo(); err != nil {
		return nil, nil
	}
	in.Workspace = strings.TrimSpace(in.Workspace)
	in.Capability = strings.TrimSpace(in.Capability)
	publicBaseURL = strings.TrimRight(strings.TrimSpace(publicBaseURL), "/")
	local, err := u.cardRepo.ListEnabledCards(ctx, in.Workspace, in.Capability)
	if err != nil {
		return nil, err
	}
	endpointEnabled, _ := u.remoteRepo.MapEndpointEnabled(ctx, AgentIDsFromCards(local))

	out := make([]GatewayEntry, 0, len(local)+8)
	for _, card := range local {
		entry := GatewayEntry{
			Card:    card,
			Source:  SourceLocal,
			Healthy: true,
		}
		if endpointEnabled[card.AgentID] && publicBaseURL != "" {
			entry.EndpointURL = publicBaseURL + "/" + card.AgentID
		}
		out = append(out, entry)
	}

	remote, err := u.remoteRepo.ListRemoteAgents(ctx, in.Workspace)
	if err != nil {
		return out, nil
	}

	type remoteCandidate struct {
		remote RemoteAgent
		card   AgentCard
	}
	candidates := make([]remoteCandidate, 0, len(remote))
	for _, r := range remote {
		if !r.Enabled {
			continue
		}
		card := r.DiscoveredCard
		if card.AgentID == "" {
			card.AgentID = r.ID
		}
		if card.DisplayName == "" {
			card.DisplayName = r.DisplayName
		}
		if card.Workspace == "" {
			card.Workspace = r.Workspace
		}
		card.Enabled = true
		if in.Capability != "" {
			found := false
			for _, c := range card.Capabilities {
				if c.Name == in.Capability {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		candidates = append(candidates, remoteCandidate{remote: r, card: card})
	}

	remoteEntries := make([]GatewayEntry, len(candidates))
	if in.CheckHealth && len(candidates) > 0 {
		sem := make(chan struct{}, 5)
		var wg sync.WaitGroup
		for idx, cand := range candidates {
			wg.Add(1)
			go func(i int, c remoteCandidate) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				healthCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
				_, probeErr := u.remoteRepo.DiscoverRemoteCard(healthCtx, RemoteCardDiscoverInput{
					RemoteURL:      c.remote.RemoteURL,
					AuthType:       c.remote.AuthType,
					AuthConfigJSON: c.remote.AuthConfigJSON,
				})
				cancel()
				healthy := probeErr == nil
				errMsg := ""
				if probeErr != nil {
					errMsg = probeErr.Error()
				}
				persistCtx, persistCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				_ = u.remoteRepo.UpdateRemoteAgentHealth(persistCtx, c.remote.ID, healthy, errMsg)
				persistCancel()
				remoteEntries[i] = GatewayEntry{
					Card:       c.card,
					Source:     SourceRemote,
					RegistryID: c.remote.ID,
					RemoteURL:  c.remote.RemoteURL,
					Healthy:    healthy,
				}
			}(idx, cand)
		}
		wg.Wait()
	} else {
		for i, c := range candidates {
			healthy := true
			if c.remote.LastHealthAt != "" {
				healthy = c.remote.LastHealthOK
			}
			remoteEntries[i] = GatewayEntry{
				Card:       c.card,
				Source:     SourceRemote,
				RegistryID: c.remote.ID,
				RemoteURL:  c.remote.RemoteURL,
				Healthy:    healthy,
			}
		}
	}
	out = append(out, remoteEntries...)
	return out, nil
}

// AgentIDsFromCards extracts non-empty agent ids from cards.
func AgentIDsFromCards(cards []AgentCard) []string {
	ids := make([]string, 0, len(cards))
	for _, c := range cards {
		if id := strings.TrimSpace(c.AgentID); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}
