package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func guarded() http.Handler {
	return LocalOnly(47823, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
}

func send(t *testing.T, req *http.Request) int {
	t.Helper()
	rec := httptest.NewRecorder()
	guarded().ServeHTTP(rec, req)
	return rec.Code
}

func jsonPost(host string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "http://"+host+"/kubectl", strings.NewReader(`{"args":["version"]}`))
	req.Host = host
	req.Header.Set("Content-Type", "application/json")
	return req
}

func TestLocalOnlyAcceptsTheApp(t *testing.T) {
	for _, host := range []string{"localhost:47823", "127.0.0.1:47823", "[::1]:47823", "LOCALHOST:47823", "localhost"} {
		if code := send(t, jsonPost(host)); code != http.StatusOK {
			t.Errorf("host %q: got %d, want 200", host, code)
		}
	}
	charset := jsonPost("localhost:47823")
	charset.Header.Set("Content-Type", "application/json; charset=utf-8")
	if code := send(t, charset); code != http.StatusOK {
		t.Errorf("JSON with charset: got %d", code)
	}
	get := httptest.NewRequest(http.MethodGet, "http://localhost:47823/health", nil)
	if code := send(t, get); code != http.StatusOK {
		t.Errorf("GET without body: got %d", code)
	}
	del := httptest.NewRequest(http.MethodDelete, "http://localhost:47823/shell/stop/abc", nil)
	if code := send(t, del); code != http.StatusOK {
		t.Errorf("DELETE without body: got %d", code)
	}
	typed := httptest.NewRequest(http.MethodGet, "http://localhost:47823/health", nil)
	typed.Header.Set("Sec-Fetch-Site", "none")
	if code := send(t, typed); code != http.StatusOK {
		t.Errorf("address typed in a browser: got %d", code)
	}
}

func TestLocalOnlyRefusesOtherHostNames(t *testing.T) {
	// DNS rebinding: evil.example resolves to 127.0.0.1, but the browser sends its own name.
	for _, host := range []string{"evil.example:47823", "evil.example", "192.168.1.20:47823", "localhost.evil.example:47823", "127.0.0.1:80"} {
		if code := send(t, jsonPost(host)); code != http.StatusForbidden {
			t.Errorf("host %q: got %d, want 403", host, code)
		}
	}
}

func TestLocalOnlyRefusesBrowsers(t *testing.T) {
	withOrigin := jsonPost("localhost:47823")
	withOrigin.Header.Set("Origin", "https://evil.example")
	if code := send(t, withOrigin); code != http.StatusForbidden {
		t.Errorf("Origin: got %d, want 403", code)
	}
	nullOrigin := jsonPost("localhost:47823")
	nullOrigin.Header.Set("Origin", "null")
	if code := send(t, nullOrigin); code != http.StatusForbidden {
		t.Errorf("Origin null (sandboxed iframe): got %d, want 403", code)
	}
	for _, site := range []string{"cross-site", "same-site", "same-origin"} {
		img := httptest.NewRequest(http.MethodGet, "http://localhost:47823/health", nil)
		img.Header.Set("Sec-Fetch-Site", site)
		if code := send(t, img); code != http.StatusForbidden {
			t.Errorf("Sec-Fetch-Site %s: got %d, want 403", site, code)
		}
	}
}

func TestLocalOnlyRefusesBodiesThatAreNotJSON(t *testing.T) {
	// What a page can send without a preflight: text/plain, form, multipart, or no type at all.
	for _, contentType := range []string{"text/plain", "application/x-www-form-urlencoded", "multipart/form-data; boundary=x", ""} {
		req := jsonPost("localhost:47823")
		if contentType == "" {
			req.Header.Del("Content-Type")
		} else {
			req.Header.Set("Content-Type", contentType)
		}
		if code := send(t, req); code != http.StatusUnsupportedMediaType {
			t.Errorf("Content-Type %q: got %d, want 415", contentType, code)
		}
	}
}
