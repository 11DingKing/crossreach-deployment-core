package sqlite

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
)

func TestConcurrentEngineerAssignmentsCannotBothClaimSameWindow(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "engineer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.DB()
	for _, statement := range []string{
		`INSERT INTO organizations(id,name,kind,region,created_at) VALUES('owner','Owner','robot_company','AF',1),('partner','Partner','local_partner','AF',1),('buyer','Buyer','beneficiary','AF',1)`,
		`INSERT INTO users(id,organization_id,email,password_hash,role,region,active,created_at) VALUES('engineer','owner','eng@example.test',x'01','field_engineer','AF',1,1),('coordinator','owner','coord@example.test',x'01','robot_company_coordinator','AF',1,1)`,
		`INSERT INTO projects(id,code,owner_organization_id,partner_organization_id,beneficiary_organization_id,region,contract_stage,status,version,created_at,updated_at) VALUES('project','AF-ENG','owner','partner','buyer','AF','delivering','active',1,1,1)`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Date(2026, 9, 1, 8, 0, 0, 0, time.UTC)
	end := start.Add(8 * time.Hour)
	ready := make(chan struct{}, 2)
	release := make(chan struct{})
	errs := make(chan error, 2)
	var group sync.WaitGroup
	for index := 1; index <= 2; index++ {
		index := index
		group.Add(1)
		go func() {
			defer group.Done()
			if err := store.CheckEngineerAvailability(ctx, "engineer", start, end); err != nil {
				errs <- err
				return
			}
			ready <- struct{}{}
			<-release
			assignment := domain.EngineerAssignment{ID: fmt.Sprintf("assignment-%d", index), ProjectID: "project", EngineerID: "engineer", Region: "AF", StartsAt: start, EndsAt: end, Status: "confirmed", CreatedAt: start}
			audit := domain.AuditEvent{ID: fmt.Sprintf("audit-%d", index), OrganizationID: "owner", ActorUserID: "coordinator", RequestID: "request", Action: "engineer.assign", ObjectType: "engineer_assignment", ObjectID: assignment.ID, Outcome: "success", Detail: []byte(`{}`), CreatedAt: start}
			errs <- store.InsertEngineerAssignment(ctx, assignment, audit)
		}()
	}
	<-ready
	<-ready
	close(release)
	group.Wait()
	close(errs)
	successes := 0
	for err := range errs {
		if err == nil {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("successful overlapping assignments = %d, want exactly 1", successes)
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM engineer_assignments WHERE engineer_user_id='engineer'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("persisted overlapping assignments = %d, want 1", count)
	}
}
