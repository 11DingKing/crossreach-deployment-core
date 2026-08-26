package identity

import (
	"context"
	"fmt"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
	"github.com/11DingKing/crossreach-deployment-core/internal/repository"
)

func Bootstrap(ctx context.Context, repo repository.Identity, coordinatorEmail, password string, now time.Time) error {
	hash, err := HashPassword(password)
	if err != nil {
		return fmt.Errorf("bootstrap password: %w", err)
	}
	organizations := []domain.Organization{
		{ID: "org_robot", Name: "CrossReach Robotics", Kind: domain.OrganizationRobotCompany, Region: "SEA", CreatedAt: now},
		{ID: "org_partner", Name: "Regional Deployment Partner", Kind: domain.OrganizationLocalPartner, Region: "SEA", CreatedAt: now},
		{ID: "org_beneficiary", Name: "Public Service Recipient", Kind: domain.OrganizationBeneficiary, Region: "SEA", CreatedAt: now},
		{ID: "org_inspector", Name: "Independent Acceptance Council", Kind: domain.OrganizationInspector, Region: "SEA", CreatedAt: now},
	}
	users := []domain.User{
		{ID: "usr_coordinator", OrganizationID: "org_robot", Email: coordinatorEmail, PasswordHash: hash, Role: domain.RoleCoordinator, Region: "SEA", Active: true, CreatedAt: now},
		{ID: "usr_partner", OrganizationID: "org_partner", Email: "partner@example.test", PasswordHash: hash, Role: domain.RolePartner, Region: "SEA", Active: true, CreatedAt: now},
		{ID: "usr_beneficiary", OrganizationID: "org_beneficiary", Email: "beneficiary@example.test", PasswordHash: hash, Role: domain.RoleBeneficiary, Region: "SEA", Active: true, CreatedAt: now},
		{ID: "usr_engineer", OrganizationID: "org_robot", Email: "engineer@example.test", PasswordHash: hash, Role: domain.RoleEngineer, Region: "SEA", Active: true, CreatedAt: now},
		{ID: "usr_trainer", OrganizationID: "org_robot", Email: "trainer@example.test", PasswordHash: hash, Role: domain.RoleTrainer, Region: "SEA", Active: true, CreatedAt: now},
		{ID: "usr_inspector", OrganizationID: "org_inspector", Email: "inspector@example.test", PasswordHash: hash, Role: domain.RoleInspector, Region: "SEA", Active: true, CreatedAt: now},
	}
	return repo.BootstrapIdentity(ctx, organizations, users)
}
