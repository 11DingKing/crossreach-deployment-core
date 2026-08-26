package httpapi

import (
	"net/http"

	acceptancesvc "github.com/11DingKing/crossreach-deployment-core/internal/acceptance"
	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
	trainingsvc "github.com/11DingKing/crossreach-deployment-core/internal/training"
)

func (s *Server) createTraining(w http.ResponseWriter, r *http.Request) {
	var input trainingsvc.CreateInput
	if err := readJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	session, err := s.training.Create(r.Context(), principal(r.Context()), input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"training_session": session})
}

func (s *Server) enrollTraining(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ParticipantID   string `json:"participant_id"`
		ExpectedVersion int64  `json:"expected_version"`
	}
	if err := readJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	enrollment, err := s.training.Enroll(r.Context(), principal(r.Context()), r.PathValue("id"), input.ParticipantID, input.ExpectedVersion)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"training_enrollment": enrollment})
}

func (s *Server) submitAcceptance(w http.ResponseWriter, r *http.Request) {
	var input acceptancesvc.SubmitInput
	if err := readJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	item, err := s.acceptance.Submit(r.Context(), principal(r.Context()), input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"acceptance": item})
}

func (s *Server) listAcceptances(w http.ResponseWriter, r *http.Request) {
	items, err := s.acceptance.List(r.Context(), principal(r.Context()), r.PathValue("id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"acceptances": items})
}

func (s *Server) openMaintenance(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ProjectID     string `json:"project_id"`
		DeviceBatchID string `json:"device_batch_id"`
		Severity      string `json:"severity"`
	}
	if err := readJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	item, err := s.maintenance.Open(r.Context(), principal(r.Context()), input.ProjectID, input.DeviceBatchID, input.Severity)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"maintenance_case": item})
}

func (s *Server) resolveMaintenance(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ExpectedVersion int64  `json:"expected_version"`
		Resolution      string `json:"resolution"`
	}
	if err := readJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.maintenance.Resolve(r.Context(), principal(r.Context()), r.PathValue("id"), input.ExpectedVersion, input.Resolution); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) prepareExit(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ExpectedVersion int64 `json:"expected_version"`
	}
	if err := readJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	project, err := s.maintenance.PrepareExit(r.Context(), principal(r.Context()), r.PathValue("id"), input.ExpectedVersion)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"project": project, "contract_stage": domain.ContractExit})
}
