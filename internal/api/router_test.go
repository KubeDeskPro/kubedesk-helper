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
	return NewHandler("test", mgr, 47823, testKey)
}

const testKey = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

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
	if health.APIVersion != 3 || health.Version != "test" || health.Status != "ok" {
		t.Errorf("health: %+v", health)
	}
	found := false
	for _, f := range health.Features {
		found = found || f == "app-key"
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
		req.Header.Set("Authorization", "Bearer "+testKey)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s %s: got %d, want 404/405", tc.method, tc.path, rec.Code)
		}
	}
}

func TestEveryRouteButHealthNeedsTheKey(t *testing.T) {
	handler := newTestHandler(t)
	for _, auth := range []string{"", "Bearer ", "Bearer wrong", testKey, "Bearer " + testKey + "x", "Basic " + testKey} {
		for _, path := range []string{"/kubectl", "/exec-auth", "/shell/start", "/exec", "/helm/list", "/proxy/start", "/port-forward/start"} {
			req := httptest.NewRequest(http.MethodPost, "http://localhost:47823"+path, strings.NewReader(`{}`))
			req.Header.Set("Content-Type", "application/json")
			if auth != "" {
				req.Header.Set("Authorization", auth)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("%s with Authorization %q: got %d, want 401", path, auth, rec.Code)
			}
		}
	}
	for _, path := range []string{"/shell/list", "/helm/health", "/proxy/list"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://localhost:47823"+path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("GET %s without the key: got %d, want 401", path, rec.Code)
		}
	}
}

func TestTheKeyOpensTheRoutes(t *testing.T) {
	handler := newTestHandler(t)
	req := httptest.NewRequest(http.MethodGet, "http://localhost:47823/proxy/list", nil)
	req.Header.Set("Authorization", "Bearer "+testKey)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("/proxy/list with the key: got %d, want 200", rec.Code)
	}
}

func TestHealthNeedsNoKey(t *testing.T) {
	rec := httptest.NewRecorder()
	newTestHandler(t).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://localhost:47823/health", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("got %d", rec.Code)
	}
}

func TestAnEmptyKeyOpensNothing(t *testing.T) {
	mgr := session.NewManager()
	t.Cleanup(mgr.Shutdown)
	handler := NewHandler("test", mgr, 47823, "")
	req := httptest.NewRequest(http.MethodGet, "http://localhost:47823/proxy/list", nil)
	req.Header.Set("Authorization", "Bearer ")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("got %d, want 401", rec.Code)
	}
}
