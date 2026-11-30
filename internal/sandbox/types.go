// Package sandbox provides pooled, use-and-destroy isolated execution
// environments (M82). A Manager hands out exclusive Leases over pre-warmed
// containers; every Lease is destroyed on Release/TTL/idle/reconcile and is
// never recycled into the pool (ADR-82-2).
package sandbox

import (
	"errors"
	"fmt"
	"time"
)

// NetworkMode is the egress stance of a sandbox profile.
type NetworkMode string

const (
	NetworkNone   NetworkMode = "none"
	NetworkEgress NetworkMode = "egress" // P2: CONNECT proxy + domain allowlist
	NetworkFull   NetworkMode = "full"
)

// Profile is a static spec portrait for a class of sandboxes.
type Profile struct {
	Name           string
	Image          string
	CPUs           float64 // docker --cpus (default 0.5)
	MemoryBytes    int64   // container memory limit (default 256 MiB)
	PidsLimit      int64   // docker --pids-limit (default 256)
	User           string  // docker --user; game-web is forced to 1000:1000
	Network        NetworkMode
	ReadOnlyRootfs bool   // default true
	TmpSize        string // tmpfs size for /tmp (default 128m)

	// RequiresConfirmation marks high-risk profiles (P2-4): Acquire rejects
	// with ErrConfirmationRequired unless AcquireReq.Confirmed is true.
	// normalize force-sets this on NetworkFull profiles (fail-closed).
	RequiresConfirmation bool

	// EgressNetwork / EgressProxy are resolved from Config.Egress by
	// ConfigFromProto for NetworkEgress profiles (P2-1): the per-sandbox
	// egress network name PREFIX (review 2026-08-26 #3: each instance gets a
	// dedicated internal network "<prefix>-<sandboxID>" shared only with the
	// proxy) and the CONNECT proxy URL injected as HTTP(S)_PROXY.
	// Empty for none/full.
	EgressNetwork string
	EgressProxy   string
}

func (p Profile) withDefaults() Profile {
	if p.Name == GameWebProfileName {
		p.User = GameWebUser
	}
	if p.CPUs <= 0 {
		p.CPUs = 0.5
	}
	if p.MemoryBytes <= 0 {
		p.MemoryBytes = 256 * 1024 * 1024
	}
	if p.PidsLimit <= 0 {
		p.PidsLimit = 256
	}
	if p.Network == "" {
		p.Network = NetworkNone
	}
	if p.TmpSize == "" {
		p.TmpSize = "128m"
	}
	return p
}

// LeaseState is the lifecycle state of a sandbox entry.
type LeaseState string

const (
	StateReady      LeaseState = "ready"      // warm-pool instance, unattributed
	StateLeased     LeaseState = "leased"     // exclusively held by a consumer
	StateDestroying LeaseState = "destroying" // terminal; teardown in flight
)

// AcquireReq is the input for Manager.Acquire.
type AcquireReq struct {
	Profile   string        // profile name; empty = default profile
	AgentKey  string        // attribution (required for quota)
	SessionID string        // attribution
	RunID     string        // optional: team run attribution (P2 quota)
	TTL       time.Duration // 0 = default; capped at TTL.Max
	// Confirmed must be true when acquiring a profile marked
	// RequiresConfirmation (P2-4); set only by callers that passed a
	// confirmation chain. Fail-closed: no in-tree consumer sets it yet.
	Confirmed bool
}

// LeaseView is a read-only snapshot of a live sandbox.
type LeaseView struct {
	SandboxID  string
	Profile    string
	AgentKey   string
	SessionID  string
	RunID      string
	State      LeaseState
	CreatedAt  time.Time
	Deadline   time.Time
	LastExecAt time.Time
	ExecCount  int64
}

// ExecSpec describes one command execution inside a sandbox.
type ExecSpec struct {
	Argv    []string      // executed directly (no shell wrapping by the engine)
	Stdin   string        // streamed to the process stdin
	Timeout time.Duration // 0 = engine default (30s)
	// StdoutLimit caps how many stdout bytes are retained in ExecResult.Stdout
	// (0 = StdoutLimitDefault; <0 = unlimited). Excess output is drained and
	// discarded so the process never blocks on a full pipe, while host memory
	// stays bounded regardless of in-sandbox output size.
	StdoutLimit int64
	// StderrLimit caps how many stderr bytes are retained in ExecResult.Stderr
	// (0 = StderrLimitDefault; <0 = unlimited). Unlike StdoutLimit the default
	// is CAPPED (review 2026-10-21 §2.1: stderr was the one remaining unbounded
	// buffer — the stdout gap was closed by StdoutLimit, stderr was missed).
	// Truncation is marked in-band with a "[stderr truncated at N bytes]" tail
	// note (per executor.go artifact-collect precedent) plus the
	// ExecResult.StderrTruncated flag for metrics.
	StderrLimit int64
}

// StreamLimitDefault caps retained stdout/stderr (256 KiB, aligned with the
// sandbox_fs readHardMaxBytes ceiling). The process output is still drained.
const StreamLimitDefault = 256 * 1024

// StderrLimitDefault is the fallback stderr retention cap.
const StderrLimitDefault = StreamLimitDefault

// StdoutLimitDefault is the fallback stdout retention cap.
const StdoutLimitDefault = StreamLimitDefault

// Enforcement grades on ExecResult (诚实分级 review 2026-10-21 §2.4).
// EnforcementFull marks execution that ran under the engine's isolation
// boundary (the docker sandbox). Less-isolated execution (local fallback)
// is graded "partial" by the codeexecutor 适配层 on ITS Result/Output — the
// framework CodeExecutionResult has no metadata slot, so the honest signal
// lands on the internal Result + an "[enforcement:partial]" tail note.
const EnforcementFull = "full"

// ExecResult is the outcome of one Exec.
type ExecResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
	TimedOut bool
	OOM      bool
	// StdoutTruncated reports stdout output capped by StdoutLimit.
	StdoutTruncated bool
	// StderrTruncated reports stderr output capped by StderrLimit.
	StderrTruncated bool
	// Enforcement is the isolation grade the command actually ran under
	// ("full" for every engine-issued execution; see note on EnforcementFull).
	Enforcement string
}

// Destroy reasons (metric label values).
const (
	ReasonRelease   = "release"
	ReasonTTL       = "ttl"
	ReasonIdle      = "idle"
	ReasonPoolEvict = "pool_evict"
	ReasonReconcile = "reconcile"
	ReasonForce     = "force"
)

// Quota scopes (metric label values).
const (
	QuotaScopeGlobal = "global"
	QuotaScopeAgent  = "agent"
	QuotaScopeRun    = "run"
)

var (
	// ErrNotFound is returned when the sandbox id is unknown (or already destroyed).
	ErrNotFound = errors.New("sandbox: not found")
	// ErrDisabled is returned when the sandbox subsystem is disabled or the engine is unavailable.
	ErrDisabled = errors.New("sandbox: disabled")
	// ErrProfileUnknown is returned for an unconfigured profile name.
	ErrProfileUnknown = errors.New("sandbox: unknown profile")
	// ErrProfileMismatch is returned when a cached lease belongs to another profile.
	ErrProfileMismatch = errors.New("sandbox: lease profile mismatch")
	// ErrConfirmationRequired is returned when acquiring a profile marked
	// RequiresConfirmation without AcquireReq.Confirmed (P2-4 fail-closed).
	ErrConfirmationRequired = errors.New("sandbox: profile requires confirmation")
	// ErrNotRegular is returned by Lease.ReadFile when the path is not a
	// regular file (e.g. a directory).
	ErrNotRegular = errors.New("sandbox: not a regular file")
	// ErrTooLarge is returned by UntarFiles when the cumulative payload
	// exceeds the caller's byte budget.
	ErrTooLarge = errors.New("sandbox: payload exceeds byte budget")
)

// ReadFileMaxBytesDefault caps Lease.ReadFile when the caller passes
// maxBytes<=0 (matches the sandbox_fs read tool's hard ceiling).
const ReadFileMaxBytesDefault = 256 * 1024

// QuotaError reports a quota rejection at one scope.
type QuotaError struct {
	Scope string
	Limit int
}

func (e *QuotaError) Error() string {
	return fmt.Sprintf("sandbox: %s quota exceeded (limit %d)", e.Scope, e.Limit)
}

// IsQuotaError reports whether err is a QuotaError.
func IsQuotaError(err error) bool {
	var qe *QuotaError
	return errors.As(err, &qe)
}
