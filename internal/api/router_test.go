package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kubedeskpro/kubedesk-helper/internal/session"
)

func newTestHandler(t *testing.T) http.Handler {
	t.Helper()
	mgr := session.NewManager()
	t.Cleanup(mgr.Shutdown)
	return NewHandler("test", mgr, 47823)
}

func TestHealthReportsAPIVersionAndFeatures(t *testing.T) {
	rec := httptest.NewRecorder()
	newTestHandler(t).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://localhost:47823/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d", rec.Code)
	}
	var health HealthResponse
	if err := json.NewDecoder(rec.Body).Decode(&health); err != nil {
		t.Fatal(err)
	}
	if health.APIVersion != 2 || health.Version != "test" || health.Status != "ok" {
		t.Errorf("health: %+v", health)
	}
	found := false
	for _, f := range health.Features {
		found = found || f == "local-only"
	}
	if !found {
		t.Errorf("features: %v", health.Features)
	}
}

func TestEveryRouteIsBehindTheLocalCheck(t *testing.T) {
	handler := newTestHandler(t)
	for _, path := range []string{"/health", "/kubectl", "/exec-auth", "/shell/start", "/helm/list", "/proxy/start"} {
		req := httptest.NewRequest(http.MethodPost, "http://localhost:47823"+path, strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "https://evil.example")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s from a web page: got %d, want 403", path, rec.Code)
		}
	}
}

func TestRemovedRoutesAreGone(t *testing.T) {
	handler := newTestHandler(t)
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/proxy/0123abcd/api/v1/secrets"},
		{http.MethodPost, "/helm/command"},
	} {
		req := httptest.NewRequest(tc.method, "http://localhost:47823"+tc.path, strings.NewReader(`{"args":["version"]}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s %s: got %d, want 404/405", tc.method, tc.path, rec.Code)
		}
	}
}
