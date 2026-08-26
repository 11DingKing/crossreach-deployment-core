package httpapi

import (
	"net/http"

	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
	projectsvc "github.com/11DingKing/crossreach-deployment-core/internal/projects"
)

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) {
	var input projectsvc.CreateInput
	if err := readJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	project, site, err := s.projects.Create(r.Context(), principal(r.Context()), input)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"project": project, "site": site})
}

func (s *Server) listProjects(w http.ResponseWriter, r *http.Request) {
	limit, err := positiveInt(r.URL.Query().Get("limit"), 25)
	if err != nil {
		writeError(w, r, err)
		return
	}
	projects, next, err := s.projects.List(r.Context(), principal(r.Context()),
		r.URL.Query().Get("status"), limit, r.URL.Query().Get("cursor"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"projects": projects, "next_cursor": next})
}

func (s *Server) transitionProject(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ExpectedVersion int64                `json:"expected_version"`
		Status          domain.ProjectStatus `json:"status"`
		ContractStage   domain.ContractStage `json:"contract_stage"`
	}
	if err := readJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	project, err := s.projects.Transition(r.Context(), principal(r.Context()), r.PathValue("id"),
		input.ExpectedVersion, input.Status, input.ContractStage)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"project": project})
}

func (s *Server) updateSiteReadiness(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ExpectedVersion int64 `json:"expected_version"`
		PowerReady      bool  `json:"power_ready"`
		NetworkReady    bool  `json:"network_ready"`
		SafetyReady     bool  `json:"safety_ready"`
	}
	if err := readJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	site, err := s.projects.UpdateSiteReadiness(r.Context(), principal(r.Context()), r.PathValue("id"),
		input.ExpectedVersion, input.PowerReady, input.NetworkReady, input.SafetyReady)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"site": site})
}
