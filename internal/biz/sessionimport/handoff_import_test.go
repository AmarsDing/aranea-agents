package sessionimport

import "testing"

func TestMapPermissionFallbackNeverEscalatesPrivilege(t *testing.T) {
	// Unknown requested mode must NOT escalate to "full" even if targetSupported starts with "full".
	if got := MapPermissionFallback("custom_unknown", []string{"full", "auto_edit", "manual"}); got != "manual" {
		t.Fatalf("expected manual fallback for unknown mode, got %q", got)
	}
	// If targetSupported only has higher-privilege modes ("full", "auto_edit"), NEVER escalate from read_only.
	if got := MapPermissionFallback("read_only", []string{"full", "auto_edit"}); got != "read_only" {
		t.Fatalf("expected read_only safe default without privilege escalation, got %q", got)
	}
	if got := MapPermissionFallback("plan", []string{"full"}); got != "read_only" {
		t.Fatalf("expected read_only safe default without privilege escalation from plan, got %q", got)
	}
	if got := MapPermissionFallback("unknown", []string{"unknown_only"}); got != "read_only" {
		t.Fatalf("expected read_only safe default when no known mode exists, got %q", got)
	}
}
