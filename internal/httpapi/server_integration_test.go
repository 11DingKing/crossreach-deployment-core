package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	acceptancesvc "github.com/11DingKing/crossreach-deployment-core/internal/acceptance"
	deliverysvc "github.com/11DingKing/crossreach-deployment-core/internal/delivery"
	"github.com/11DingKing/crossreach-deployment-core/internal/identity"
	maintenancesvc "github.com/11DingKing/crossreach-deployment-core/internal/maintenance"
	projectsvc "github.com/11DingKing/crossreach-deployment-core/internal/projects"
	resourcesvc "github.com/11DingKing/crossreach-deployment-core/internal/resources"
	"github.com/11DingKing/crossreach-deployment-core/internal/storage/sqlite"
	trainingsvc "github.com/11DingKing/crossreach-deployment-core/internal/training"
)

type integrationAPI struct {
	handler http.Handler
	store   *sqlite.Store
	now     time.Time
}

func newIntegrationAPI(t *testing.T) *integrationAPI {
	t.Helper()
	store, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "http.db"))
	if err != nil {
		t.Fatalf("sqlite.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	now := time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC)
	if err := identity.Bootstrap(context.Background(), store, "coordinator@example.test", "a-secure-bootstrap-password", now); err != nil {
		t.Fatalf("identity.Bootstrap() error = %v", err)
	}
	clock := func() time.Time { return now }
	identityService := identity.New(store, time.Hour, clock)
	projectService := projectsvc.New(store, clock)
	deliveryService := deliverysvc.New(store, store, clock)
	resourceService := resourcesvc.New(store, store, clock)
	trainingService := trainingsvc.New(store, store, clock)
	acceptanceService := acceptancesvc.New(store, store, store, clock)
	maintenanceService := maintenancesvc.New(store, store, store, clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	server := New(Dependencies{
		Identity: identityService, Projects: projectService, Delivery: deliveryService,
		Resources: resourceService, Training: trainingService, Acceptance: acceptanceService,
		Maintenance: maintenanceService, Readiness: store, Logger: logger,
	})
	return &integrationAPI{handler: server.Handler(), store: store, now: now}
}

func performJSON(t *testing.T, handler http.Handler, method, path, token string, body any, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var payload []byte
	var err error
	if body != nil {
		payload, err = json.Marshal(body)
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
	}
	request := httptest.NewRequest(method, path, bytes.NewReader(payload))
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func decodeObject(t *testing.T, recorder *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var result map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode response %q: %v", recorder.Body.String(), err)
	}
	return result
}

func loginToken(t *testing.T, api *integrationAPI, email string) string {
	t.Helper()
	recorder := performJSON(t, api.handler, http.MethodPost, "/v1/auth/login", "",
		map[string]any{"email": email, "password": "a-secure-bootstrap-password"}, nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("login status = %d body = %s", recorder.Code, recorder.Body.String())
	}
	response := decodeObject(t, recorder)
	token, ok := response["token"].(string)
	if !ok || token == "" {
		t.Fatalf("login token = %#v", response["token"])
	}
	return token
}

func TestHealthAndReadinessExposeSeparateContracts(t *testing.T) {
	api := newIntegrationAPI(t)
	health := performJSON(t, api.handler, http.MethodGet, "/healthz", "", nil, nil)
	if health.Code != http.StatusOK {
		t.Fatalf("health status = %d body=%s", health.Code, health.Body.String())
	}
	healthBody := decodeObject(t, health)
	if healthBody["status"] != "ok" || healthBody["service"] != "crossreach-deployment-core" {
		t.Fatalf("health body = %#v", healthBody)
	}
	if health.Header().Get("X-Request-ID") == "" {
		t.Fatal("health response missing X-Request-ID")
	}

	ready := performJSON(t, api.handler, http.MethodGet, "/readyz", "", nil,
		map[string]string{"X-Request-ID": "caller-request-id"})
	if ready.Code != http.StatusOK {
		t.Fatalf("ready status = %d body=%s", ready.Code, ready.Body.String())
	}
	readyBody := decodeObject(t, ready)
	if readyBody["status"] != "ready" || readyBody["database"] != "available" {
		t.Fatalf("ready body = %#v", readyBody)
	}
	if ready.Header().Get("X-Request-ID") != "caller-request-id" {
		t.Fatalf("ready request ID = %q", ready.Header().Get("X-Request-ID"))
	}
}

func TestProtectedEndpointReturnsStableAuthenticationError(t *testing.T) {
	api := newIntegrationAPI(t)
	recorder := performJSON(t, api.handler, http.MethodGet, "/v1/projects", "", nil,
		map[string]string{"X-Request-ID": "auth-request"})
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	response := decodeObject(t, recorder)
	errorBody, ok := response["error"].(map[string]any)
	if !ok {
		t.Fatalf("error response = %#v", response)
	}
	if errorBody["code"] != "unauthenticated" || errorBody["request_id"] != "auth-request" {
		t.Fatalf("error body = %#v", errorBody)
	}
}

func TestLoginRejectsUnknownJSONAndInvalidCredentials(t *testing.T) {
	api := newIntegrationAPI(t)
	unknown := performJSON(t, api.handler, http.MethodPost, "/v1/auth/login", "",
		map[string]any{"email": "coordinator@example.test", "password": "a-secure-bootstrap-password", "unexpected": true}, nil)
	if unknown.Code != http.StatusBadRequest {
		t.Fatalf("unknown JSON status = %d body=%s", unknown.Code, unknown.Body.String())
	}
	unknownBody := decodeObject(t, unknown)
	if unknownBody["error"].(map[string]any)["code"] != "invalid_argument" {
		t.Fatalf("unknown JSON error = %#v", unknownBody)
	}

	invalid := performJSON(t, api.handler, http.MethodPost, "/v1/auth/login", "",
		map[string]any{"email": "coordinator@example.test", "password": "wrong-password"}, nil)
	if invalid.Code != http.StatusUnauthorized {
		t.Fatalf("invalid credentials status = %d body=%s", invalid.Code, invalid.Body.String())
	}
	invalidBody := decodeObject(t, invalid)
	if invalidBody["error"].(map[string]any)["message"] != "invalid credentials" {
		t.Fatalf("invalid credentials body = %#v", invalidBody)
	}
}

func TestRoleAuthorizationProjectLifecycleAndPagination(t *testing.T) {
	api := newIntegrationAPI(t)
	coordinator := loginToken(t, api, "coordinator@example.test")
	partner := loginToken(t, api, "partner@example.test")

	input := map[string]any{
		"code": "sea-robot-001", "partner_organization_id": "org_partner",
		"beneficiary_id": "org_beneficiary", "region": "SEA",
		"site_name": "Ho Chi Minh Assembly", "country_code": "vn",
	}
	forbidden := performJSON(t, api.handler, http.MethodPost, "/v1/projects", partner, input, nil)
	if forbidden.Code != http.StatusForbidden {
		t.Fatalf("partner create status = %d body=%s", forbidden.Code, forbidden.Body.String())
	}

	created := performJSON(t, api.handler, http.MethodPost, "/v1/projects", coordinator, input,
		map[string]string{"X-Request-ID": "project-create-request"})
	if created.Code != http.StatusCreated {
		t.Fatalf("coordinator create status = %d body=%s", created.Code, created.Body.String())
	}
	createdBody := decodeObject(t, created)
	project := createdBody["project"].(map[string]any)
	site := createdBody["site"].(map[string]any)
	projectID := project["ID"].(string)
	siteID := site["ID"].(string)
	if project["Code"] != "SEA-ROBOT-001" || project["Status"] != "planned" || project["Version"] != float64(1) {
		t.Fatalf("created project = %#v", project)
	}
	if site["CountryCode"] != "VN" || site["Version"] != float64(1) {
		t.Fatalf("created site = %#v", site)
	}
	var auditCount int
	if err := api.store.DB().QueryRow(`SELECT COUNT(*) FROM audit_events WHERE request_id='project-create-request' AND object_id=?`, projectID).Scan(&auditCount); err != nil {
		t.Fatalf("count project audit: %v", err)
	}
	if auditCount != 1 {
		t.Fatalf("project audit count = %d, want 1", auditCount)
	}

	listed := performJSON(t, api.handler, http.MethodGet, "/v1/projects?status=planned&limit=1", coordinator, nil, nil)
	if listed.Code != http.StatusOK {
		t.Fatalf("list status = %d body=%s", listed.Code, listed.Body.String())
	}
	listedBody := decodeObject(t, listed)
	projects := listedBody["projects"].([]any)
	if len(projects) != 1 || projects[0].(map[string]any)["ID"] != projectID {
		t.Fatalf("listed projects = %#v", projects)
	}

	transition := performJSON(t, api.handler, http.MethodPost, "/v1/projects/"+projectID+"/transition", coordinator,
		map[string]any{"expected_version": 1, "status": "active", "contract_stage": "delivering"}, nil)
	if transition.Code != http.StatusOK {
		t.Fatalf("transition status = %d body=%s", transition.Code, transition.Body.String())
	}
	transitioned := decodeObject(t, transition)["project"].(map[string]any)
	if transitioned["Status"] != "active" || transitioned["ContractStage"] != "delivering" || transitioned["Version"] != float64(2) {
		t.Fatalf("transitioned project = %#v", transitioned)
	}

	readiness := performJSON(t, api.handler, http.MethodPut, "/v1/sites/"+siteID+"/readiness", partner,
		map[string]any{"expected_version": 1, "power_ready": true, "network_ready": true, "safety_ready": true}, nil)
	if readiness.Code != http.StatusOK {
		t.Fatalf("site readiness status = %d body=%s", readiness.Code, readiness.Body.String())
	}
	readySite := decodeObject(t, readiness)["site"].(map[string]any)
	if readySite["PowerReady"] != true || readySite["NetworkReady"] != true || readySite["SafetyReady"] != true {
		t.Fatalf("ready site = %#v", readySite)
	}
}

func TestLogoutRevokesBearerTokenForSubsequentRequests(t *testing.T) {
	api := newIntegrationAPI(t)
	token := loginToken(t, api, "coordinator@example.test")
	before := performJSON(t, api.handler, http.MethodGet, "/v1/projects", token, nil, nil)
	if before.Code != http.StatusOK {
		t.Fatalf("authorized list status = %d body=%s", before.Code, before.Body.String())
	}
	logout := performJSON(t, api.handler, http.MethodPost, "/v1/auth/logout", token, nil, nil)
	if logout.Code != http.StatusNoContent {
		t.Fatalf("logout status = %d body=%s", logout.Code, logout.Body.String())
	}
	after := performJSON(t, api.handler, http.MethodGet, "/v1/projects", token, nil, nil)
	if after.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token status = %d body=%s", after.Code, after.Body.String())
	}
}

func TestInvalidPaginationMapsToPublicBadRequest(t *testing.T) {
	api := newIntegrationAPI(t)
	token := loginToken(t, api, "coordinator@example.test")
	for _, value := range []string{"zero", "0", "-1"} {
		recorder := performJSON(t, api.handler, http.MethodGet, "/v1/projects?limit="+value, token, nil, nil)
		if recorder.Code != http.StatusBadRequest {
			t.Errorf("limit %q status = %d body=%s", value, recorder.Code, recorder.Body.String())
			continue
		}
		body := decodeObject(t, recorder)
		if body["error"].(map[string]any)["code"] != "invalid_argument" {
			t.Errorf("limit %q body = %#v", value, body)
		}
	}
}

func TestRequestBodyLimitAndSingleJSONValueAreEnforced(t *testing.T) {
	api := newIntegrationAPI(t)
	request := httptest.NewRequest(http.MethodPost, "/v1/auth/login", strings.NewReader(`{"email":"a","password":"b"} {"extra":true}`))
	recorder := httptest.NewRecorder()
	api.handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("multiple JSON status = %d body=%s", recorder.Code, recorder.Body.String())
	}

	oversized := bytes.Repeat([]byte("x"), (1<<20)+100)
	request = httptest.NewRequest(http.MethodPost, "/v1/auth/login", bytes.NewReader(oversized))
	recorder = httptest.NewRecorder()
	api.handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("oversized JSON status = %d body=%s", recorder.Code, recorder.Body.String())
	}
}
