package api

import (
	"encoding/json"
	"net/http"
)

// APIVersion goes up when the app needs to tell this helper apart from older ones.
//
//	1: (no field) listens on every network interface, accepts any request
//	2: loopback only, refuses requests from browsers, /proxy/{hash}/ and /helm/command removed
//	3: every route but /health needs the app key (package appkey)
const APIVersion = 3

// Features this helper supports, so the app can check instead of guessing from the version.
var Features = []string{"kubectl", "exec-auth", "shell", "exec", "port-forward", "proxy", "helm", "local-only", "app-key"}

// HealthHandler handles /health endpoint
type HealthHandler struct {
	version string
}

// HealthResponse represents the health check response
type HealthResponse struct {
	Version    string   `json:"version"`
	Status     string   `json:"status"`
	APIVersion int      `json:"apiVersion"`
	Features   []string `json:"features"`
}

// Handle processes health check requests
func (h *HealthHandler) Handle(w http.ResponseWriter, r *http.Request) {
	response := HealthResponse{
		Version:    h.version,
		Status:     "ok",
		APIVersion: APIVersion,
		Features:   Features,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}
