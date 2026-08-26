package domain

import "time"

type ReservationStatus string

const (
	ReservationHeld     ReservationStatus = "held"
	ReservationConsumed ReservationStatus = "consumed"
	ReservationReleased ReservationStatus = "released"
	ReservationExpired  ReservationStatus = "expired"
)

type InventoryItem struct {
	ID                  string
	OwnerOrganizationID string
	Region              string
	SKU                 string
	TotalQuantity       int
	ReservedQuantity    int
	Version             int64
	UpdatedAt           time.Time
}

func (i InventoryItem) Available() int { return i.TotalQuantity - i.ReservedQuantity }

type ResourceReservation struct {
	ID              string
	ProjectID       string
	InventoryItemID string
	Quantity        int
	Status          ReservationStatus
	Version         int64
	ExpiresAt       time.Time
	CreatedAt       time.Time
}

type EngineerAssignment struct {
	ID         string
	ProjectID  string
	EngineerID string
	Region     string
	StartsAt   time.Time
	EndsAt     time.Time
	Status     string
	CreatedAt  time.Time
}

func (a EngineerAssignment) Overlaps(other EngineerAssignment) bool {
	return a.StartsAt.Before(other.EndsAt) && other.StartsAt.Before(a.EndsAt)
}

type TrainingSession struct {
	ID        string
	ProjectID string
	SiteID    string
	TrainerID string
	Capacity  int
	Enrolled  int
	Status    string
	StartsAt  time.Time
	Version   int64
}

type TrainingEnrollment struct {
	ID            string
	SessionID     string
	ParticipantID string
	Status        string
	CreatedAt     time.Time
}

func (s TrainingSession) SeatsAvailable() int { return s.Capacity - s.Enrolled }
