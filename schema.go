package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	SchemaVersionV1 = "ralph-gateway/v1"

	TrustZoneLocal   = "local"
	TrustZoneTailnet = "tailnet"

	RoleWorker      = "worker"
	RoleCoordinator = "coordinator"
	RoleObserver    = "observer"

	TailscaleTagFleet       = "tag:ralph-fleet"
	TailscaleTagWorker      = "tag:ralph-worker"
	TailscaleTagCoordinator = "tag:ralph-coordinator"
	TailscaleTagObserver    = "tag:ralph-observer"

	RolePolicyEnforcementAuthenticatedTailnet = "authenticated_tailnet"
	RolePolicyCompatibilityUntaggedUserPeer   = "authenticated_untagged_user_peer"
)

// ContractV1 is the stable, provider-neutral gateway contract that HTTP,
// MCP, WebUI, and CLI adapters should project rather than redefining local
// workload identity and lease shapes.
type ContractV1 struct {
	SchemaVersion string          `json:"schema_version"`
	TrustZones    []string        `json:"trust_zones"`
	HTTP          HTTPContractV1  `json:"http"`
	Identity      FieldContractV1 `json:"identity"`
	RolePolicy    RolePolicyV1    `json:"role_policy"`
	WorkLease     FieldContractV1 `json:"work_lease"`
	RouteDecision FieldContractV1 `json:"route_decision"`
	Supervisor    FieldContractV1 `json:"supervisor"`
	Health        FieldContractV1 `json:"health"`
	UpdatedAt     time.Time       `json:"updated_at"`
}

type HTTPContractV1 struct {
	RegisterPath        string `json:"register_path"`
	HeartbeatPath       string `json:"heartbeat_path"`
	WorkPollPath        string `json:"work_poll_path"`
	WorkStartPath       string `json:"work_start_path"`
	WorkCompletePath    string `json:"work_complete_path"`
	FleetStatePath      string `json:"fleet_state_path"`
	ReadinessPath       string `json:"readiness_path"`
	ReadinessAliasPath  string `json:"readiness_alias_path"`
	ContractPath        string `json:"contract_path"`
	SnapshotPath        string `json:"snapshot_path"`
	FailoverPath        string `json:"failover_path"`
	AgentCardPath       string `json:"agent_card_path"`
	LegacyAgentCardPath string `json:"legacy_agent_card_path"`
}

type FieldContractV1 struct {
	Required []string `json:"required,omitempty"`
	Optional []string `json:"optional,omitempty"`
}

type RolePolicyV1 struct {
	Enforcement   string             `json:"enforcement"`
	DefaultRole   string             `json:"default_role"`
	Strict        bool               `json:"strict,omitempty"`
	Compatibility []string           `json:"compatibility,omitempty"`
	Roles         []RolePolicyRoleV1 `json:"roles"`
}

type RolePolicyRoleV1 struct {
	Role         string   `json:"role"`
	RequiredTags []string `json:"required_tags"`
}

type HostV1 struct {
	HostID            string    `json:"host_id"`
	Hostname          string    `json:"hostname,omitempty"`
	TailscaleIP       string    `json:"tailscale_ip,omitempty"`
	TailscaleDeviceID string    `json:"tailscale_device_id,omitempty"`
	TrustZone         string    `json:"trust_zone"`
	BootID            string    `json:"boot_id,omitempty"`
	CapabilityHash    string    `json:"capability_hash,omitempty"`
	UpdatedAt         time.Time `json:"updated_at"`
}

type AgentInstanceV1 struct {
	AgentInstanceID string    `json:"agent_instance_id"`
	HostID          string    `json:"host_id"`
	Role            string    `json:"role,omitempty"`
	Version         string    `json:"version,omitempty"`
	Port            int       `json:"port,omitempty"`
	Providers       []string  `json:"providers,omitempty"`
	Repos           []string  `json:"repos,omitempty"`
	StartedAt       time.Time `json:"started_at,omitempty"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type WorkLeaseV1 struct {
	WorkItemID     string     `json:"work_item_id"`
	LeaseOwner     string     `json:"lease_owner"`
	LeaseEpoch     int64      `json:"lease_epoch"`
	LeaseRenewedAt *time.Time `json:"lease_renewed_at,omitempty"`
	LeaseExpiresAt *time.Time `json:"lease_expires_at,omitempty"`
}

type RouteDecisionV1 struct {
	RouteDecisionID  string             `json:"route_decision_id"`
	IdempotencyKey   string             `json:"idempotency_key"`
	WorkItemID       string             `json:"work_item_id"`
	AssignedWorkerID string             `json:"assigned_worker_id,omitempty"`
	LeaseOwner       string             `json:"lease_owner,omitempty"`
	LeaseEpoch       int64              `json:"lease_epoch,omitempty"`
	RejectedReasons  []string           `json:"rejected_reasons,omitempty"`
	FactorWeights    map[string]float64 `json:"factor_weights,omitempty"`
	CreatedAt        time.Time          `json:"created_at"`
}

type SupervisorV1 struct {
	SupervisorID string    `json:"supervisor_id"`
	Component    string    `json:"component,omitempty"`
	RepoPath     string    `json:"repo_path,omitempty"`
	Backend      string    `json:"backend,omitempty"`
	Alive        bool      `json:"alive"`
	Status       string    `json:"status,omitempty"`
	Reason       string    `json:"reason,omitempty"`
	StatePath    string    `json:"state_path,omitempty"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type SnapshotV1 struct {
	SchemaVersion  string            `json:"schema_version"`
	Hosts          []HostV1          `json:"hosts,omitempty"`
	Agents         []AgentInstanceV1 `json:"agents,omitempty"`
	WorkLeases     []WorkLeaseV1     `json:"work_leases,omitempty"`
	RouteDecisions []RouteDecisionV1 `json:"route_decisions,omitempty"`
	Supervisors    []SupervisorV1    `json:"supervisors,omitempty"`
	UpdatedAt      time.Time         `json:"updated_at"`
}

func NewContractV1(now time.Time) ContractV1 {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	return ContractV1{
		SchemaVersion: SchemaVersionV1,
		TrustZones:    []string{TrustZoneLocal, TrustZoneTailnet},
		HTTP: HTTPContractV1{
			RegisterPath:        "/api/v1/register",
			HeartbeatPath:       "/api/v1/heartbeat",
			WorkPollPath:        "/api/v1/work/poll",
			WorkStartPath:       "/api/v1/work/start",
			WorkCompletePath:    "/api/v1/work/complete",
			FleetStatePath:      "/api/v1/fleet",
			ReadinessPath:       "/readyz",
			ReadinessAliasPath:  "/api/v1/readyz",
			ContractPath:        "/api/v1/gateway/contract",
			SnapshotPath:        "/api/v1/gateway/snapshot",
			FailoverPath:        "/api/v1/gateway/failover",
			AgentCardPath:       "/.well-known/agent-card.json",
			LegacyAgentCardPath: "/.well-known/agent.json",
		},
		Identity: FieldContractV1{
			Required: []string{"host_id", "agent_instance_id", "trust_zone"},
			Optional: []string{"boot_id", "hostname", "tailscale_ip", "tailscale_device_id", "capability_hash"},
		},
		RolePolicy: RolePolicyV1{
			Enforcement: RolePolicyEnforcementAuthenticatedTailnet,
			DefaultRole: RoleWorker,
			Compatibility: []string{
				RolePolicyCompatibilityUntaggedUserPeer,
			},
			Roles: []RolePolicyRoleV1{
				{Role: RoleWorker, RequiredTags: []string{TailscaleTagFleet, TailscaleTagWorker}},
				{Role: RoleCoordinator, RequiredTags: []string{TailscaleTagFleet, TailscaleTagCoordinator}},
				{Role: RoleObserver, RequiredTags: []string{TailscaleTagFleet, TailscaleTagObserver}},
			},
		},
		WorkLease: FieldContractV1{
			Required: []string{"work_item_id", "lease_owner", "lease_epoch"},
			Optional: []string{"lease_renewed_at", "lease_expires_at"},
		},
		RouteDecision: FieldContractV1{
			Required: []string{"route_decision_id", "idempotency_key", "work_item_id"},
			Optional: []string{"assigned_worker_id", "lease_owner", "lease_epoch", "rejected_reasons", "factor_weights"},
		},
		Supervisor: FieldContractV1{
			Required: []string{"supervisor_id", "component", "backend", "alive", "updated_at"},
			Optional: []string{"repo_path", "status", "reason", "state_path"},
		},
		Health: FieldContractV1{
			Required: []string{"schema_version", "status", "ready", "checks", "updated_at"},
			Optional: []string{"host_id", "agent_instance_id", "queue_depth", "active_work", "online_workers", "ready_workers", "available_slots", "kill_switch", "supervisors"},
		},
		UpdatedAt: now.UTC(),
	}
}

func DefaultHostID(hostname, tailscaleIP string) string {
	if ip := strings.TrimSpace(tailscaleIP); ip != "" {
		return "tailnet:" + ip
	}
	if host := strings.TrimSpace(strings.ToLower(hostname)); host != "" {
		return "host:" + host
	}
	return "host:unknown"
}

func DefaultAgentInstanceID(hostID string, port int, bootID string) string {
	base := strings.TrimSpace(hostID)
	if base == "" {
		base = "host:unknown"
	}
	if port > 0 {
		base = fmt.Sprintf("%s:port:%d", base, port)
	}
	if boot := strings.TrimSpace(bootID); boot != "" {
		base = base + ":boot:" + boot
	}
	return base
}

func NormalizeTrustZone(value, tailscaleIP string) string {
	if zone := strings.TrimSpace(value); zone != "" {
		return zone
	}
	if strings.TrimSpace(tailscaleIP) != "" {
		return TrustZoneTailnet
	}
	return TrustZoneLocal
}

func CapabilityHash(providers []string, repos []string, version string) string {
	providerValues := make([]string, 0, len(providers))
	for _, provider := range providers {
		if trimmed := strings.TrimSpace(provider); trimmed != "" {
			providerValues = append(providerValues, trimmed)
		}
	}
	sort.Strings(providerValues)

	repoValues := make([]string, 0, len(repos))
	for _, repo := range repos {
		if trimmed := strings.TrimSpace(repo); trimmed != "" {
			repoValues = append(repoValues, trimmed)
		}
	}
	sort.Strings(repoValues)

	h := sha256.New()
	_, _ = fmt.Fprintf(h, "version=%s\n", strings.TrimSpace(version))
	for _, provider := range providerValues {
		_, _ = fmt.Fprintf(h, "provider=%s\n", provider)
	}
	for _, repo := range repoValues {
		_, _ = fmt.Fprintf(h, "repo=%s\n", repo)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}
