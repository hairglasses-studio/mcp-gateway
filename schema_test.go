package gateway

import (
	"slices"
	"testing"
	"time"
)

func TestNewContractV1_AdvertisesGatewayFields(t *testing.T) {
	now := time.Date(2026, 5, 20, 0, 0, 0, 0, time.UTC)
	contract := NewContractV1(now)

	if contract.SchemaVersion != SchemaVersionV1 {
		t.Fatalf("schema version = %q, want %q", contract.SchemaVersion, SchemaVersionV1)
	}
	if contract.HTTP.ContractPath != "/api/v1/gateway/contract" {
		t.Fatalf("contract path = %q", contract.HTTP.ContractPath)
	}
	if contract.HTTP.SnapshotPath != "/api/v1/gateway/snapshot" {
		t.Fatalf("snapshot path = %q", contract.HTTP.SnapshotPath)
	}
	if contract.HTTP.FailoverPath != "/api/v1/gateway/failover" {
		t.Fatalf("failover path = %q", contract.HTTP.FailoverPath)
	}
	if contract.HTTP.ReadinessPath != "/readyz" || contract.HTTP.ReadinessAliasPath != "/api/v1/readyz" {
		t.Fatalf("readiness paths = %q/%q", contract.HTTP.ReadinessPath, contract.HTTP.ReadinessAliasPath)
	}
	if !slices.Contains(contract.Identity.Required, "host_id") {
		t.Fatalf("identity required fields missing host_id: %#v", contract.Identity.Required)
	}
	if contract.RolePolicy.Enforcement != RolePolicyEnforcementAuthenticatedTailnet {
		t.Fatalf("role policy enforcement = %q, want %q", contract.RolePolicy.Enforcement, RolePolicyEnforcementAuthenticatedTailnet)
	}
	if contract.RolePolicy.DefaultRole != RoleWorker {
		t.Fatalf("default role = %q, want %q", contract.RolePolicy.DefaultRole, RoleWorker)
	}
	if !slices.Contains(contract.RolePolicy.Compatibility, RolePolicyCompatibilityUntaggedUserPeer) {
		t.Fatalf("role policy compatibility = %#v, want %q", contract.RolePolicy.Compatibility, RolePolicyCompatibilityUntaggedUserPeer)
	}
	workerRole, ok := rolePolicyRole(contract.RolePolicy, RoleWorker)
	if !ok {
		t.Fatalf("role policy missing worker role: %#v", contract.RolePolicy.Roles)
	}
	if !slices.Contains(workerRole.RequiredTags, TailscaleTagFleet) || !slices.Contains(workerRole.RequiredTags, TailscaleTagWorker) {
		t.Fatalf("worker required tags = %#v, want %q and %q", workerRole.RequiredTags, TailscaleTagFleet, TailscaleTagWorker)
	}
	if !slices.Contains(contract.WorkLease.Required, "lease_epoch") {
		t.Fatalf("work lease required fields missing lease_epoch: %#v", contract.WorkLease.Required)
	}
	if !slices.Contains(contract.RouteDecision.Required, "route_decision_id") {
		t.Fatalf("route decision required fields missing route_decision_id: %#v", contract.RouteDecision.Required)
	}
	if !slices.Contains(contract.Supervisor.Required, "supervisor_id") {
		t.Fatalf("supervisor required fields missing supervisor_id: %#v", contract.Supervisor.Required)
	}
	if !slices.Contains(contract.Health.Optional, "supervisors") {
		t.Fatalf("health optional fields missing supervisors: %#v", contract.Health.Optional)
	}
	if !contract.UpdatedAt.Equal(now) {
		t.Fatalf("updated_at = %s, want %s", contract.UpdatedAt, now)
	}
}

func rolePolicyRole(policy RolePolicyV1, role string) (RolePolicyRoleV1, bool) {
	for _, candidate := range policy.Roles {
		if candidate.Role == role {
			return candidate, true
		}
	}
	return RolePolicyRoleV1{}, false
}

func TestGatewayIdentityHelpers(t *testing.T) {
	if got := DefaultHostID("ArchGlasses", ""); got != "host:archglasses" {
		t.Fatalf("host id = %q", got)
	}
	if got := DefaultHostID("ignored", "100.64.0.1"); got != "tailnet:100.64.0.1" {
		t.Fatalf("tailnet host id = %q", got)
	}
	if got := DefaultAgentInstanceID("tailnet:100.64.0.1", 9473, "boot-a"); got != "tailnet:100.64.0.1:port:9473:boot:boot-a" {
		t.Fatalf("agent instance id = %q", got)
	}
	if got := NormalizeTrustZone("", "100.64.0.1"); got != TrustZoneTailnet {
		t.Fatalf("trust zone = %q", got)
	}
	if got := NormalizeTrustZone("lab", "100.64.0.1"); got != "lab" {
		t.Fatalf("explicit trust zone = %q", got)
	}
}

func TestCapabilityHash_StableAcrossInputOrder(t *testing.T) {
	left := CapabilityHash([]string{"codex", "claude"}, []string{"/b", "/a"}, "v1")
	right := CapabilityHash([]string{"claude", "codex"}, []string{"/a", "/b"}, "v1")
	if left != right {
		t.Fatalf("hash not stable across order: %q != %q", left, right)
	}
	if left == CapabilityHash([]string{"claude", "codex"}, []string{"/a", "/b"}, "v2") {
		t.Fatalf("hash should change when version changes")
	}
}
