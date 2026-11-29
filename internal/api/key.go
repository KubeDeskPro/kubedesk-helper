package api

import (
	"crypto/subtle"
	"log/slog"
	"net/http"
	"strings"
)

// RequireKey accepts a request only when it carries the app key ("Authorization: Bearer
// <key>"). /health stays open so the app can tell "not running" from "running, but I can't
// read the key yet". See package appkey for what the key protects against.
func RequireKey(key string, next http.Handler) http.Handler {
	want := []byte("Bearer " + key)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			next.ServeHTTP(w, r)
			return
		}
		got := []byte(strings.TrimSpace(r.Header.Get("Authorization")))
		if key == "" || subtle.ConstantTimeCompare(got, want) != 1 {
			slog.Warn("Refused request without the app key", "method", r.Method, "path", r.URL.Path)
			http.Error(w, "missing or wrong app key: open KubeDesk's helper settings to connect", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}
