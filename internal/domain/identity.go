package domain

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

type OrganizationKind string

const (
	OrganizationRobotCompany OrganizationKind = "robot_company"
	OrganizationLocalPartner OrganizationKind = "local_partner"
	OrganizationBeneficiary  OrganizationKind = "beneficiary"
	OrganizationInspector    OrganizationKind = "inspection_body"
)

type Role string

const (
	RoleCoordinator Role = "robot_coordinator"
	RolePartner     Role = "local_partner"
	RoleBeneficiary Role = "beneficiary_manager"
	RoleEngineer    Role = "field_engineer"
	RoleTrainer     Role = "trainer"
	RoleInspector   Role = "independent_inspector"
)

type Organization struct {
	ID        string
	Name      string
	Kind      OrganizationKind
	Region    string
	CreatedAt time.Time
}

type User struct {
	ID             string
	OrganizationID string
	Email          string
	PasswordHash   []byte
	Role           Role
	Region         string
	Active         bool
	CreatedAt      time.Time
}

type Principal struct {
	UserID         string
	OrganizationID string
	Role           Role
	Region         string
	SessionID      string
}

type Session struct {
	ID        string
	UserID    string
	TokenHash []byte
	ExpiresAt time.Time
	RevokedAt *time.Time
	CreatedAt time.Time
	LastSeen  time.Time
}

func NewID(prefix string) (string, error) {
	if strings.TrimSpace(prefix) == "" {
		return "", fmt.Errorf("id prefix is empty")
	}
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate id: %w", err)
	}
	return prefix + "_" + hex.EncodeToString(raw), nil
}

func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func ValidRole(role Role) bool {
	switch role {
	case RoleCoordinator, RolePartner, RoleBeneficiary, RoleEngineer, RoleTrainer, RoleInspector:
		return true
	default:
		return false
	}
}

func CanManageProject(role Role) bool {
	return role == RoleCoordinator || role == RolePartner
}

func CanInspect(role Role) bool { return role == RoleInspector }

func CanTrain(role Role) bool { return role == RoleTrainer || role == RoleCoordinator }
