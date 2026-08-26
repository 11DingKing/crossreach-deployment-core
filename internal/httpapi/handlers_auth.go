package httpapi

import (
	"net/http"
)

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := readJSON(w, r, &input); err != nil {
		writeError(w, r, err)
		return
	}
	result, err := s.identity.Login(r.Context(), input.Email, input.Password)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token": result.Token, "expires_at": result.ExpiresAt,
		"user": map[string]any{"id": result.Principal.UserID, "organization_id": result.Principal.OrganizationID,
			"role": result.Principal.Role, "region": result.Principal.Region},
	})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if err := s.identity.Logout(r.Context(), principal(r.Context())); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
