package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	acceptancesvc "github.com/11DingKing/crossreach-deployment-core/internal/acceptance"
	"github.com/11DingKing/crossreach-deployment-core/internal/apperr"
	deliverysvc "github.com/11DingKing/crossreach-deployment-core/internal/delivery"
	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
	"github.com/11DingKing/crossreach-deployment-core/internal/identity"
	maintenancesvc "github.com/11DingKing/crossreach-deployment-core/internal/maintenance"
	projectsvc "github.com/11DingKing/crossreach-deployment-core/internal/projects"
	resourcesvc "github.com/11DingKing/crossreach-deployment-core/internal/resources"
	trainingsvc "github.com/11DingKing/crossreach-deployment-core/internal/training"
)

type Readiness interface {
	Ping(context.Context) error
}

type Server struct {
	identity    *identity.Service
	projects    *projectsvc.Service
	delivery    *deliverysvc.Service
	resources   *resourcesvc.Service
	training    *trainingsvc.Service
	acceptance  *acceptancesvc.Service
	maintenance *maintenancesvc.Service
	ready       Readiness
	logger      *slog.Logger
	mux         *http.ServeMux
}

type Dependencies struct {
	Identity    *identity.Service
	Projects    *projectsvc.Service
	Delivery    *deliverysvc.Service
	Resources   *resourcesvc.Service
	Training    *trainingsvc.Service
	Acceptance  *acceptancesvc.Service
	Maintenance *maintenancesvc.Service
	Readiness   Readiness
	Logger      *slog.Logger
}

func New(deps Dependencies) *Server {
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	server := &Server{identity: deps.Identity, projects: deps.Projects, delivery: deps.Delivery,
		resources: deps.Resources, training: deps.Training, acceptance: deps.Acceptance,
		maintenance: deps.Maintenance, ready: deps.Readiness, logger: logger, mux: http.NewServeMux()}
	server.routes()
	return server
}

func (s *Server) Handler() http.Handler {
	return s.recoverPanic(s.requestID(s.accessLog(s.mux)))
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.health)
	s.mux.HandleFunc("GET /readyz", s.readiness)
	s.mux.HandleFunc("POST /v1/auth/login", s.login)
	s.mux.Handle("POST /v1/auth/logout", s.requireAuth(http.HandlerFunc(s.logout)))
	s.mux.Handle("POST /v1/projects", s.requireAuth(http.HandlerFunc(s.createProject)))
	s.mux.Handle("GET /v1/projects", s.requireAuth(http.HandlerFunc(s.listProjects)))
	s.mux.Handle("POST /v1/projects/{id}/transition", s.requireAuth(http.HandlerFunc(s.transitionProject)))
	s.mux.Handle("PUT /v1/sites/{id}/readiness", s.requireAuth(http.HandlerFunc(s.updateSiteReadiness)))
	s.mux.Handle("POST /v1/device-batches", s.requireAuth(http.HandlerFunc(s.createBatch)))
	s.mux.Handle("POST /v1/device-batches/{id}/advance", s.requireAuth(http.HandlerFunc(s.advanceBatch)))
	s.mux.Handle("POST /v1/device-batches/{id}/installation", s.requireAuth(http.HandlerFunc(s.beginInstallation)))
	s.mux.Handle("POST /v1/deliveries/arrivals", s.requireAuth(http.HandlerFunc(s.confirmArrival)))
	s.mux.Handle("POST /v1/resources/inventory", s.requireAuth(http.HandlerFunc(s.addInventory)))
	s.mux.Handle("POST /v1/resources/reservations", s.requireAuth(http.HandlerFunc(s.reserveResource)))
	s.mux.Handle("POST /v1/engineer-assignments", s.requireAuth(http.HandlerFunc(s.assignEngineer)))
	s.mux.Handle("POST /v1/training/sessions", s.requireAuth(http.HandlerFunc(s.createTraining)))
	s.mux.Handle("POST /v1/training/sessions/{id}/enrollments", s.requireAuth(http.HandlerFunc(s.enrollTraining)))
	s.mux.Handle("POST /v1/acceptances", s.requireAuth(http.HandlerFunc(s.submitAcceptance)))
	s.mux.Handle("GET /v1/projects/{id}/acceptances", s.requireAuth(http.HandlerFunc(s.listAcceptances)))
	s.mux.Handle("POST /v1/maintenance", s.requireAuth(http.HandlerFunc(s.openMaintenance)))
	s.mux.Handle("POST /v1/maintenance/{id}/resolve", s.requireAuth(http.HandlerFunc(s.resolveMaintenance)))
	s.mux.Handle("POST /v1/projects/{id}/prepare-exit", s.requireAuth(http.HandlerFunc(s.prepareExit)))
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "service": "crossreach-deployment-core"})
}

func (s *Server) readiness(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.ready.Ping(ctx); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ready", "database": "available"})
}

func readJSON(w http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return apperr.Wrap(apperr.CodeInvalid, "invalid JSON request", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return apperr.New(apperr.CodeInvalid, "request must contain one JSON value")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	code := apperr.CodeOf(err)
	status := map[apperr.Code]int{
		apperr.CodeInvalid: http.StatusBadRequest, apperr.CodeUnauthenticated: http.StatusUnauthorized,
		apperr.CodeForbidden: http.StatusForbidden, apperr.CodeNotFound: http.StatusNotFound,
		apperr.CodeConflict: http.StatusConflict, apperr.CodeCapacity: http.StatusConflict,
		apperr.CodeState: http.StatusUnprocessableEntity, apperr.CodeCanceled: 499,
		apperr.CodeDeadline: http.StatusGatewayTimeout, apperr.CodeUnavailable: http.StatusServiceUnavailable,
		apperr.CodeInternal: http.StatusInternalServerError,
	}[code]
	if status == 0 {
		status = http.StatusInternalServerError
	}
	writeJSON(w, status, map[string]any{"error": map[string]any{
		"code": code, "message": apperr.MessageOf(err), "request_id": RequestID(r.Context()),
	}})
}

func principal(ctx context.Context) domain.Principal {
	value, _ := ctx.Value(principalKey{}).(domain.Principal)
	return value
}

func positiveInt(raw string, fallback int) (int, error) {
	if strings.TrimSpace(raw) == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		return 0, apperr.New(apperr.CodeInvalid, fmt.Sprintf("value %q must be a positive integer", raw))
	}
	return value, nil
}
