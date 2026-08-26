package domain

import (
	"strings"
	"testing"
	"time"
)

func TestProjectStateMachineAllowsOnlyDeclaredTransitions(t *testing.T) {
	tests := []struct {
		name string
		from ProjectStatus
		to   ProjectStatus
		want bool
	}{
		{name: "planned becomes active", from: ProjectPlanned, to: ProjectActive, want: true},
		{name: "planned cannot close", from: ProjectPlanned, to: ProjectClosed, want: false},
		{name: "active can pause", from: ProjectActive, to: ProjectOnHold, want: true},
		{name: "active can start closing", from: ProjectActive, to: ProjectClosing, want: true},
		{name: "active cannot close immediately", from: ProjectActive, to: ProjectClosed, want: false},
		{name: "paused can resume", from: ProjectOnHold, to: ProjectActive, want: true},
		{name: "paused can start closing", from: ProjectOnHold, to: ProjectClosing, want: true},
		{name: "closing can finish", from: ProjectClosing, to: ProjectClosed, want: true},
		{name: "closing can reopen", from: ProjectClosing, to: ProjectActive, want: true},
		{name: "closed is terminal", from: ProjectClosed, to: ProjectActive, want: false},
		{name: "unknown state is rejected", from: ProjectStatus("unknown"), to: ProjectActive, want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := CanTransitionProject(test.from, test.to); got != test.want {
				t.Fatalf("CanTransitionProject(%q,%q) = %v, want %v", test.from, test.to, got, test.want)
			}
		})
	}
}

func TestDeviceBatchStateMachinePreservesLifecycleOrder(t *testing.T) {
	validPath := []BatchStatus{
		BatchPrepared,
		BatchInTransit,
		BatchCustoms,
		BatchArrived,
		BatchInstalling,
		BatchOperational,
		BatchRetired,
	}
	for index := 0; index < len(validPath)-1; index++ {
		from := validPath[index]
		to := validPath[index+1]
		if !CanTransitionBatch(from, to) {
			t.Errorf("expected batch transition %s -> %s", from, to)
		}
	}

	invalid := []struct {
		from BatchStatus
		to   BatchStatus
	}{
		{BatchPrepared, BatchCustoms},
		{BatchPrepared, BatchOperational},
		{BatchInTransit, BatchArrived},
		{BatchCustoms, BatchInstalling},
		{BatchArrived, BatchOperational},
		{BatchOperational, BatchInstalling},
		{BatchRetired, BatchOperational},
	}
	for _, transition := range invalid {
		if CanTransitionBatch(transition.from, transition.to) {
			t.Errorf("unexpected batch transition %s -> %s", transition.from, transition.to)
		}
	}
	if !CanTransitionBatch(BatchInstalling, BatchArrived) {
		t.Error("failed installation must be able to return a batch to arrived state")
	}
}

func TestValidateProjectRejectsMissingOrConflictingParties(t *testing.T) {
	base := Project{
		Code: "SEA-100", OwnerOrganizationID: "owner", PartnerOrganizationID: "partner",
		BeneficiaryID: "beneficiary", Region: "SEA",
	}
	tests := []struct {
		name   string
		mutate func(*Project)
		want   string
	}{
		{name: "valid", mutate: func(*Project) {}, want: ""},
		{name: "missing code", mutate: func(p *Project) { p.Code = "" }, want: "required"},
		{name: "missing owner", mutate: func(p *Project) { p.OwnerOrganizationID = "" }, want: "required"},
		{name: "missing partner", mutate: func(p *Project) { p.PartnerOrganizationID = "" }, want: "required"},
		{name: "missing beneficiary", mutate: func(p *Project) { p.BeneficiaryID = "" }, want: "required"},
		{name: "owner equals partner", mutate: func(p *Project) { p.PartnerOrganizationID = p.OwnerOrganizationID }, want: "distinct"},
		{name: "owner equals beneficiary", mutate: func(p *Project) { p.BeneficiaryID = p.OwnerOrganizationID }, want: "distinct"},
		{name: "missing region", mutate: func(p *Project) { p.Region = "" }, want: "region"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			project := base
			test.mutate(&project)
			err := ValidateProject(project)
			if test.want == "" {
				if err != nil {
					t.Fatalf("ValidateProject() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("ValidateProject() error = %v, want substring %q", err, test.want)
			}
		})
	}
}

func TestSiteReadinessSeparatesArrivalFromOperation(t *testing.T) {
	tests := []struct {
		name      string
		site      Site
		arrival   bool
		operation bool
	}{
		{name: "nothing ready", site: Site{}, arrival: false, operation: false},
		{name: "power only", site: Site{PowerReady: true}, arrival: false, operation: false},
		{name: "safety only", site: Site{SafetyReady: true}, arrival: false, operation: false},
		{name: "arrival readiness", site: Site{PowerReady: true, SafetyReady: true}, arrival: true, operation: false},
		{name: "network without safety", site: Site{PowerReady: true, NetworkReady: true}, arrival: false, operation: false},
		{name: "fully operational", site: Site{PowerReady: true, NetworkReady: true, SafetyReady: true}, arrival: true, operation: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := test.site.ReadyForArrival(); got != test.arrival {
				t.Errorf("ReadyForArrival() = %v, want %v", got, test.arrival)
			}
			if got := test.site.ReadyForOperation(); got != test.operation {
				t.Errorf("ReadyForOperation() = %v, want %v", got, test.operation)
			}
		})
	}
}

func TestRolesHaveDistinctBusinessCapabilities(t *testing.T) {
	tests := []struct {
		role    Role
		valid   bool
		manage  bool
		inspect bool
		train   bool
	}{
		{role: RoleCoordinator, valid: true, manage: true, train: true},
		{role: RolePartner, valid: true, manage: true},
		{role: RoleBeneficiary, valid: true},
		{role: RoleEngineer, valid: true},
		{role: RoleTrainer, valid: true, train: true},
		{role: RoleInspector, valid: true, inspect: true},
		{role: Role("unknown"), valid: false},
	}
	for _, test := range tests {
		t.Run(string(test.role), func(t *testing.T) {
			if got := ValidRole(test.role); got != test.valid {
				t.Errorf("ValidRole() = %v, want %v", got, test.valid)
			}
			if got := CanManageProject(test.role); got != test.manage {
				t.Errorf("CanManageProject() = %v, want %v", got, test.manage)
			}
			if got := CanInspect(test.role); got != test.inspect {
				t.Errorf("CanInspect() = %v, want %v", got, test.inspect)
			}
			if got := CanTrain(test.role); got != test.train {
				t.Errorf("CanTrain() = %v, want %v", got, test.train)
			}
		})
	}
}

func TestResourceDerivedValuesDoNotMutateModels(t *testing.T) {
	item := InventoryItem{TotalQuantity: 12, ReservedQuantity: 7}
	if got := item.Available(); got != 5 {
		t.Fatalf("Available() = %d, want 5", got)
	}
	if item.TotalQuantity != 12 || item.ReservedQuantity != 7 {
		t.Fatalf("Available() mutated item: %#v", item)
	}
	session := TrainingSession{Capacity: 20, Enrolled: 13}
	if got := session.SeatsAvailable(); got != 7 {
		t.Fatalf("SeatsAvailable() = %d, want 7", got)
	}
	if session.Capacity != 20 || session.Enrolled != 13 {
		t.Fatalf("SeatsAvailable() mutated session: %#v", session)
	}
}

func TestEngineerAssignmentOverlapUsesHalfOpenWindows(t *testing.T) {
	base := time.Date(2026, 8, 26, 8, 0, 0, 0, time.UTC)
	assignment := EngineerAssignment{StartsAt: base, EndsAt: base.Add(2 * time.Hour)}
	tests := []struct {
		name  string
		other EngineerAssignment
		want  bool
	}{
		{name: "same window", other: EngineerAssignment{StartsAt: base, EndsAt: base.Add(2 * time.Hour)}, want: true},
		{name: "inside", other: EngineerAssignment{StartsAt: base.Add(30 * time.Minute), EndsAt: base.Add(time.Hour)}, want: true},
		{name: "contains", other: EngineerAssignment{StartsAt: base.Add(-time.Hour), EndsAt: base.Add(3 * time.Hour)}, want: true},
		{name: "overlaps start", other: EngineerAssignment{StartsAt: base.Add(-time.Hour), EndsAt: base.Add(time.Minute)}, want: true},
		{name: "overlaps end", other: EngineerAssignment{StartsAt: base.Add(time.Hour), EndsAt: base.Add(3 * time.Hour)}, want: true},
		{name: "adjacent before", other: EngineerAssignment{StartsAt: base.Add(-time.Hour), EndsAt: base}, want: false},
		{name: "adjacent after", other: EngineerAssignment{StartsAt: base.Add(2 * time.Hour), EndsAt: base.Add(3 * time.Hour)}, want: false},
		{name: "separate", other: EngineerAssignment{StartsAt: base.Add(4 * time.Hour), EndsAt: base.Add(5 * time.Hour)}, want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := assignment.Overlaps(test.other); got != test.want {
				t.Fatalf("Overlaps() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestNewIDProducesPrefixedDistinctIdentifiers(t *testing.T) {
	seen := map[string]bool{}
	for index := 0; index < 100; index++ {
		id, err := NewID("project")
		if err != nil {
			t.Fatalf("NewID() error = %v", err)
		}
		if !strings.HasPrefix(id, "project_") {
			t.Fatalf("NewID() = %q, missing prefix", id)
		}
		if len(id) != len("project_")+24 {
			t.Fatalf("NewID() length = %d, want %d", len(id), len("project_")+24)
		}
		if seen[id] {
			t.Fatalf("NewID() duplicated %q", id)
		}
		seen[id] = true
	}
	if _, err := NewID(" "); err == nil {
		t.Fatal("NewID(empty prefix) error = nil")
	}
}

func TestNormalizeEmailTrimsAndFoldsCase(t *testing.T) {
	tests := map[string]string{
		"  Coordinator@Example.TEST ": "coordinator@example.test",
		"PARTNER@example.test":        "partner@example.test",
		"participant@example.test":    "participant@example.test",
		"":                            "",
	}
	for input, want := range tests {
		if got := NormalizeEmail(input); got != want {
			t.Errorf("NormalizeEmail(%q) = %q, want %q", input, got, want)
		}
	}
}
