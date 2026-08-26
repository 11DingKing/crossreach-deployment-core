package httpapi

import (
	"net/http"

	deliverysvc "github.com/11DingKing/crossreach-deployment-core/internal/delivery"
	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
)

func (s *Server) createBatch(w http.ResponseWriter, r *http.Request) {
	var input deliverysvc.CreateBatchInput
	if err := readJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	batch, milestone, err := s.delivery.CreateBatch(r.Context(), principal(r.Context()), input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"device_batch": batch, "arrival_milestone": milestone})
}

func (s *Server) advanceBatch(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ExpectedVersion int64              `json:"expected_version"`
		Status          domain.BatchStatus `json:"status"`
	}
	if err := readJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	batch, err := s.delivery.Advance(r.Context(), principal(r.Context()), r.PathValue("id"), input.ExpectedVersion, input.Status)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"device_batch": batch})
}

func (s *Server) beginInstallation(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ExpectedVersion int64 `json:"expected_version"`
	}
	if err := readJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	batch, err := s.delivery.BeginInstallation(r.Context(), principal(r.Context()), r.PathValue("id"), input.ExpectedVersion)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"device_batch": batch})
}

func (s *Server) confirmArrival(w http.ResponseWriter, r *http.Request) {
	var input deliverysvc.ConfirmArrivalInput
	if err := readJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	input.IdempotencyKey = r.Header.Get("Idempotency-Key")
	batch, err := s.delivery.ConfirmArrival(r.Context(), principal(r.Context()), input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"device_batch": batch, "receipt": "accepted"})
}
