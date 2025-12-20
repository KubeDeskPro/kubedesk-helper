package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/kubedeskpro/kubedesk-helper/internal/cluster"
	"github.com/kubedeskpro/kubedesk-helper/internal/env"
	"github.com/kubedeskpro/kubedesk-helper/internal/session"
)

// HelmHandler handles Helm-related requests
type HelmHandler struct {
	sessionMgr *session.Manager
	opLock     *HelmOperationLock
}

// NewHelmHandler creates a new Helm handler
func NewHelmHandler(sessionMgr *session.Manager) *HelmHandler {
	return &HelmHandler{
		sessionMgr: sessionMgr,
		opLock:     NewHelmOperationLock(),
	}
}

// Request/Response types

type HelmHealthResponse struct {
	Available bool   `json:"available"`
	Version   string `json:"version,omitempty"`
	Error     string `json:"error,omitempty"`
}

type HelmListRequest struct {
	Namespace   string `json:"namespace,omitempty"`
	AllNamespaces bool `json:"allNamespaces,omitempty"`
	Kubeconfig  string `json:"kubeconfig,omitempty"`
	Context     string `json:"context,omitempty"`
	ClusterHash string `json:"clusterHash,omitempty"`
}

type HelmStatusRequest struct {
	ReleaseName string `json:"releaseName"`
	Namespace   string `json:"namespace,omitempty"`
	Kubeconfig  string `json:"kubeconfig,omitempty"`
	Context     string `json:"context,omitempty"`
	ClusterHash string `json:"clusterHash,omitempty"`
}

type HelmGetValuesRequest struct {
	ReleaseName string `json:"releaseName"`
	Namespace   string `json:"namespace,omitempty"`
	Revision    int    `json:"revision,omitempty"`
	Kubeconfig  string `json:"kubeconfig,omitempty"`
	Context     string `json:"context,omitempty"`
	ClusterHash string `json:"clusterHash,omitempty"`
}

type HelmHistoryRequest struct {
	ReleaseName string `json:"releaseName"`
	Namespace   string `json:"namespace,omitempty"`
	Kubeconfig  string `json:"kubeconfig,omitempty"`
	Context     string `json:"context,omitempty"`
	ClusterHash string `json:"clusterHash,omitempty"`
}



type HelmRollbackRequest struct {
	ReleaseName string `json:"releaseName"`
	Revision    int    `json:"revision,omitempty"` // 0 means previous revision
	Namespace   string `json:"namespace,omitempty"`
	Wait        bool   `json:"wait,omitempty"`
	Timeout     int    `json:"timeout,omitempty"` // seconds
	Kubeconfig  string `json:"kubeconfig,omitempty"`
	Context     string `json:"context,omitempty"`
	ClusterHash string `json:"clusterHash,omitempty"`
}

type HelmUninstallRequest struct {
	ReleaseName string `json:"releaseName"`
	Namespace   string `json:"namespace,omitempty"`
	Wait        bool   `json:"wait,omitempty"`
	Timeout     int    `json:"timeout,omitempty"` // seconds
	Kubeconfig  string `json:"kubeconfig,omitempty"`
	Context     string `json:"context,omitempty"`
	ClusterHash string `json:"clusterHash,omitempty"`
}

type HelmOperationResponse struct {
	OperationId string `json:"operationId"`
	Status      string `json:"status"`
	Message     string `json:"message,omitempty"`
}

type HelmOperationStatusResponse struct {
	OperationId string `json:"operationId"`
	Status      string `json:"status"`
	Output      string `json:"output"`
	ExitCode    *int32 `json:"exitCode,omitempty"`
	StartedAt   string `json:"startedAt"`
	Duration    float64 `json:"duration,omitempty"`
}

type HelmSyncResponse struct {
	Output   string `json:"output"`
	ExitCode int32  `json:"exitCode"`
	Duration float64 `json:"duration"`
	Error    string `json:"error,omitempty"`
}

// Health handles GET /helm/health
func (h *HelmHandler) Health(w http.ResponseWriter, r *http.Request) {
	helmPath, err := exec.LookPath("helm")
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(HelmHealthResponse{
			Available: false,
			Error:     "Helm not found in PATH. Please install Helm: https://helm.sh/docs/intro/install/",
		})
		return
	}

	// Get Helm version
	cmd := exec.Command(helmPath, "version", "--short")
	output, err := cmd.CombinedOutput()
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(HelmHealthResponse{
			Available: false,
			Error:     fmt.Sprintf("Helm found but failed to get version: %v", err),
		})
		return
	}

	version := strings.TrimSpace(string(output))

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(HelmHealthResponse{
		Available: true,
		Version:   version,
	})
}

// validateAndRegisterClusterHash validates or computes cluster hash
func (h *HelmHandler) validateAndRegisterClusterHash(kubeconfig, context, clusterHash string) (string, error) {
	// Always compute the hash from kubeconfig+context
	computedHash := cluster.ComputeAndRegister(kubeconfig, context)

	// If client provided a hash, validate it matches
	if clusterHash != "" && clusterHash != computedHash {
		return "", fmt.Errorf("cluster hash mismatch: expected %s, got %s", computedHash, clusterHash)
	}

	return computedHash, nil
}

// createTempKubeconfig creates a temporary kubeconfig file
func (h *HelmHandler) createTempKubeconfig(kubeconfig string) (string, error) {
	if kubeconfig == "" {
		return "", nil
	}

	tmpDir := os.TempDir()
	tmpFile := filepath.Join(tmpDir, fmt.Sprintf("kubeconfig-helm-%d", time.Now().UnixNano()))

	if err := os.WriteFile(tmpFile, []byte(kubeconfig), 0600); err != nil {
		return "", fmt.Errorf("failed to create temp kubeconfig: %w", err)
	}

	return tmpFile, nil
}

// List handles POST /helm/list
func (h *HelmHandler) List(w http.ResponseWriter, r *http.Request) {
	var req HelmListRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	// Validate cluster hash
	clusterHash, err := h.validateAndRegisterClusterHash(req.Kubeconfig, req.Context, req.ClusterHash)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Execute helm list
	result := h.executeHelmCommand(r.Context(), "list", req.Kubeconfig, req.Context, clusterHash, func(args []string) []string {
		if req.AllNamespaces {
			args = append(args, "--all-namespaces")
		} else if req.Namespace != "" {
			args = append(args, "--namespace", req.Namespace)
		}
		args = append(args, "--output", "json")
		return args
	})

	h.sendSyncResponse(w, result)
}

// Status handles POST /helm/status
func (h *HelmHandler) Status(w http.ResponseWriter, r *http.Request) {
	var req HelmStatusRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.ReleaseName == "" {
		http.Error(w, "Missing required field: releaseName", http.StatusBadRequest)
		return
	}

	// Validate cluster hash
	clusterHash, err := h.validateAndRegisterClusterHash(req.Kubeconfig, req.Context, req.ClusterHash)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Execute helm status
	result := h.executeHelmCommand(r.Context(), "status", req.Kubeconfig, req.Context, clusterHash, func(args []string) []string {
		args = append(args, req.ReleaseName)
		if req.Namespace != "" {
			args = append(args, "--namespace", req.Namespace)
		}
		args = append(args, "--output", "json")
		return args
	})

	h.sendSyncResponse(w, result)
}

// GetValues handles POST /helm/get/values
func (h *HelmHandler) GetValues(w http.ResponseWriter, r *http.Request) {
	var req HelmGetValuesRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.ReleaseName == "" {
		http.Error(w, "Missing required field: releaseName", http.StatusBadRequest)
		return
	}

	// Validate cluster hash
	clusterHash, err := h.validateAndRegisterClusterHash(req.Kubeconfig, req.Context, req.ClusterHash)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Execute helm get values
	result := h.executeHelmCommand(r.Context(), "get values", req.Kubeconfig, req.Context, clusterHash, func(args []string) []string {
		args = append(args, req.ReleaseName)
		if req.Namespace != "" {
			args = append(args, "--namespace", req.Namespace)
		}
		if req.Revision > 0 {
			args = append(args, "--revision", strconv.Itoa(req.Revision))
		}
		args = append(args, "--output", "json")
		return args
	})

	h.sendSyncResponse(w, result)
}

// GetManifest handles POST /helm/get/manifest
func (h *HelmHandler) GetManifest(w http.ResponseWriter, r *http.Request) {
	var req HelmGetValuesRequest // Reuse same request type
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.ReleaseName == "" {
		http.Error(w, "Missing required field: releaseName", http.StatusBadRequest)
		return
	}

	// Validate cluster hash
	clusterHash, err := h.validateAndRegisterClusterHash(req.Kubeconfig, req.Context, req.ClusterHash)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Execute helm get manifest
	result := h.executeHelmCommand(r.Context(), "get manifest", req.Kubeconfig, req.Context, clusterHash, func(args []string) []string {
		args = append(args, req.ReleaseName)
		if req.Namespace != "" {
			args = append(args, "--namespace", req.Namespace)
		}
		if req.Revision > 0 {
			args = append(args, "--revision", strconv.Itoa(req.Revision))
		}
		return args
	})

	h.sendSyncResponse(w, result)
}

// History handles POST /helm/history
func (h *HelmHandler) History(w http.ResponseWriter, r *http.Request) {
	var req HelmHistoryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.ReleaseName == "" {
		http.Error(w, "Missing required field: releaseName", http.StatusBadRequest)
		return
	}

	// Validate cluster hash
	clusterHash, err := h.validateAndRegisterClusterHash(req.Kubeconfig, req.Context, req.ClusterHash)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Execute helm history
	result := h.executeHelmCommand(r.Context(), "history", req.Kubeconfig, req.Context, clusterHash, func(args []string) []string {
		args = append(args, req.ReleaseName)
		if req.Namespace != "" {
			args = append(args, "--namespace", req.Namespace)
		}
		args = append(args, "--output", "json")
		return args
	})

	h.sendSyncResponse(w, result)
}

// executeHelmCommand executes a Helm command synchronously
func (h *HelmHandler) executeHelmCommand(
	ctx context.Context,
	operation string,
	kubeconfig string,
	kubectlContext string,
	clusterHash string,
	buildArgs func([]string) []string,
) HelmSyncResponse {
	startTime := time.Now()

	helmPath, err := exec.LookPath("helm")
	if err != nil {
		return HelmSyncResponse{
			ExitCode: -1,
			Error:    "Helm not found in PATH",
		}
	}

	// Build base args
	args := strings.Split(operation, " ")
	args = buildArgs(args)

	// Add context if provided
	if kubectlContext != "" {
		args = append(args, "--kube-context", kubectlContext)
	}

	slog.Info("Executing Helm command",
		"operation", operation,
		"args", args,
		"clusterHash", clusterHash,
		"context", kubectlContext,
	)

	// Create temp kubeconfig if needed
	var tmpFile string
	if kubeconfig != "" {
		tmpFile, err = h.createTempKubeconfig(kubeconfig)
		if err != nil {
			return HelmSyncResponse{
				ExitCode: -1,
				Error:    err.Error(),
			}
		}
		defer func() {
			if err := os.Remove(tmpFile); err != nil && !os.IsNotExist(err) {
				slog.Warn("Failed to remove temp kubeconfig", "file", tmpFile, "error", err)
			}
		}()
	}

	// Execute command
	cmd := exec.CommandContext(ctx, helmPath, args...)
	cmd.Env = env.GetShellEnvironment()
	if tmpFile != "" {
		cmd.Env = append(cmd.Env, fmt.Sprintf("KUBECONFIG=%s", tmpFile))
	}

	output, err := cmd.CombinedOutput()
	duration := time.Since(startTime).Seconds()

	var exitCode int32
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = int32(exitErr.ExitCode())
		} else if ctx.Err() == context.DeadlineExceeded {
			exitCode = -1
			return HelmSyncResponse{
				Output:   string(output),
				ExitCode: exitCode,
				Duration: duration,
				Error:    "Command timeout",
			}
		} else {
			exitCode = -1
		}
	}

	result := HelmSyncResponse{
		Output:   string(output),
		ExitCode: exitCode,
		Duration: duration,
	}

	if exitCode != 0 {
		result.Error = string(output)
	}

	return result
}

// sendSyncResponse sends a synchronous response
func (h *HelmHandler) sendSyncResponse(w http.ResponseWriter, result HelmSyncResponse) {
	w.Header().Set("Content-Type", "application/json")

	if result.ExitCode == 0 {
		w.WriteHeader(http.StatusOK)
	} else if result.Error == "Command timeout" {
		w.WriteHeader(http.StatusGatewayTimeout)
	} else {
		w.WriteHeader(http.StatusInternalServerError)
	}

	json.NewEncoder(w).Encode(result)
}

// RawCommand handles POST /helm/command - executes raw helm commands
func (h *HelmHandler) RawCommand(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Args        []string `json:"args"`
		Kubeconfig  string   `json:"kubeconfig,omitempty"`
		Context     string   `json:"context,omitempty"`
		ClusterHash string   `json:"clusterHash,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if len(req.Args) == 0 {
		http.Error(w, "Missing required field: args", http.StatusBadRequest)
		return
	}

	// Validate cluster hash
	clusterHash, err := h.validateAndRegisterClusterHash(req.Kubeconfig, req.Context, req.ClusterHash)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Execute raw helm command
	result := h.executeHelmCommand(r.Context(), strings.Join(req.Args, " "), req.Kubeconfig, req.Context, clusterHash, func(args []string) []string {
		return req.Args
	})

	h.sendSyncResponse(w, result)
}

// Rollback handles POST /helm/rollback - synchronous rollback
func (h *HelmHandler) Rollback(w http.ResponseWriter, r *http.Request) {
	var req HelmRollbackRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.ReleaseName == "" {
		http.Error(w, "Missing required field: releaseName", http.StatusBadRequest)
		return
	}

	// Validate cluster hash
	clusterHash, err := h.validateAndRegisterClusterHash(req.Kubeconfig, req.Context, req.ClusterHash)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Execute synchronously
	result := h.executeHelmCommand(r.Context(), "rollback", req.Kubeconfig, req.Context, clusterHash, func(args []string) []string {
		args = append(args, req.ReleaseName)
		if req.Revision > 0 {
			args = append(args, strconv.Itoa(req.Revision))
		}
		if req.Namespace != "" {
			args = append(args, "--namespace", req.Namespace)
		}
		if req.Wait {
			args = append(args, "--wait")
		}
		if req.Timeout > 0 {
			args = append(args, "--timeout", fmt.Sprintf("%ds", req.Timeout))
		}
		return args
	})

	h.sendSyncResponse(w, result)
}

// RollbackStart handles POST /helm/rollback/start - async rollback
func (h *HelmHandler) RollbackStart(w http.ResponseWriter, r *http.Request) {
	var req HelmRollbackRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.ReleaseName == "" {
		http.Error(w, "Missing required field: releaseName", http.StatusBadRequest)
		return
	}

	// Validate cluster hash
	clusterHash, err := h.validateAndRegisterClusterHash(req.Kubeconfig, req.Context, req.ClusterHash)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Check for conflicting operations
	namespace := req.Namespace
	if namespace == "" {
		namespace = "default"
	}

	if locked, opId := h.opLock.IsLocked(clusterHash, namespace, req.ReleaseName); locked {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error":              "Operation already in progress for this release",
			"releaseName":        req.ReleaseName,
			"namespace":          namespace,
			"conflictingOpId":    opId,
			"action":             "Wait for the existing operation to complete or cancel it",
		})
		return
	}

	// Start async operation
	h.startAsyncOperation(w, "rollback", clusterHash, namespace, req.ReleaseName, req.Kubeconfig, req.Context, req.Wait, req.Timeout, func(args []string) []string {
		args = append(args, req.ReleaseName)
		if req.Revision > 0 {
			args = append(args, strconv.Itoa(req.Revision))
		}
		if req.Namespace != "" {
			args = append(args, "--namespace", req.Namespace)
		}
		if req.Wait {
			args = append(args, "--wait")
		}
		if req.Timeout > 0 {
			args = append(args, "--timeout", fmt.Sprintf("%ds", req.Timeout))
		}
		return args
	})
}

// Uninstall handles POST /helm/uninstall - synchronous uninstall
func (h *HelmHandler) Uninstall(w http.ResponseWriter, r *http.Request) {
	var req HelmUninstallRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.ReleaseName == "" {
		http.Error(w, "Missing required field: releaseName", http.StatusBadRequest)
		return
	}

	// Validate cluster hash
	clusterHash, err := h.validateAndRegisterClusterHash(req.Kubeconfig, req.Context, req.ClusterHash)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Execute synchronously
	result := h.executeHelmCommand(r.Context(), "uninstall", req.Kubeconfig, req.Context, clusterHash, func(args []string) []string {
		args = append(args, req.ReleaseName)
		if req.Namespace != "" {
			args = append(args, "--namespace", req.Namespace)
		}
		if req.Wait {
			args = append(args, "--wait")
		}
		if req.Timeout > 0 {
			args = append(args, "--timeout", fmt.Sprintf("%ds", req.Timeout))
		}
		return args
	})

	h.sendSyncResponse(w, result)
}

// UninstallStart handles POST /helm/uninstall/start - async uninstall
func (h *HelmHandler) UninstallStart(w http.ResponseWriter, r *http.Request) {
	var req HelmUninstallRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.ReleaseName == "" {
		http.Error(w, "Missing required field: releaseName", http.StatusBadRequest)
		return
	}

	// Validate cluster hash
	clusterHash, err := h.validateAndRegisterClusterHash(req.Kubeconfig, req.Context, req.ClusterHash)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Check for conflicting operations
	namespace := req.Namespace
	if namespace == "" {
		namespace = "default"
	}

	if locked, opId := h.opLock.IsLocked(clusterHash, namespace, req.ReleaseName); locked {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error":              "Operation already in progress for this release",
			"releaseName":        req.ReleaseName,
			"namespace":          namespace,
			"conflictingOpId":    opId,
			"action":             "Wait for the existing operation to complete or cancel it",
		})
		return
	}

	// Start async operation
	h.startAsyncOperation(w, "uninstall", clusterHash, namespace, req.ReleaseName, req.Kubeconfig, req.Context, req.Wait, req.Timeout, func(args []string) []string {
		args = append(args, req.ReleaseName)
		if req.Namespace != "" {
			args = append(args, "--namespace", req.Namespace)
		}
		if req.Wait {
			args = append(args, "--wait")
		}
		if req.Timeout > 0 {
			args = append(args, "--timeout", fmt.Sprintf("%ds", req.Timeout))
		}
		return args
	})
}

// startAsyncOperation starts an async Helm operation
func (h *HelmHandler) startAsyncOperation(
	w http.ResponseWriter,
	operation string,
	clusterHash string,
	namespace string,
	releaseName string,
	kubeconfig string,
	kubectlContext string,
	wait bool,
	timeout int,
	buildArgs func([]string) []string,
) {
	// Create session
	sess := h.sessionMgr.Create(session.TypeHelmOperation)
	sess.HelmOperation = operation
	sess.ReleaseName = releaseName
	sess.Namespace = namespace
	sess.Context = kubectlContext
	sess.ClusterHash = clusterHash
	sess.Kubeconfig = kubeconfig

	// Acquire lock
	if _, acquired := h.opLock.TryLock(clusterHash, namespace, releaseName, sess.ID); !acquired {
		// This shouldn't happen as we checked before, but be safe
		h.sessionMgr.Stop(sess.ID)
		http.Error(w, "Failed to acquire operation lock", http.StatusConflict)
		return
	}

	// Set default timeout
	if timeout == 0 {
		if wait {
			timeout = 300 // 5 minutes for operations with --wait
		} else {
			timeout = 60 // 1 minute for operations without --wait
		}
	}

	// Maximum timeout: 30 minutes
	if timeout > 1800 {
		timeout = 1800
	}

	slog.Info("Starting async Helm operation",
		"operationId", sess.ID,
		"operation", operation,
		"releaseName", releaseName,
		"namespace", namespace,
		"clusterHash", clusterHash,
		"context", kubectlContext,
		"wait", wait,
		"timeout", timeout,
	)

	// Create temp kubeconfig if needed
	var tmpFile string
	if kubeconfig != "" {
		var err error
		tmpFile, err = h.createTempKubeconfig(kubeconfig)
		if err != nil {
			h.sessionMgr.Stop(sess.ID)
			h.opLock.UnlockByOperationId(sess.ID)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		sess.TempFiles = append(sess.TempFiles, tmpFile)
	}

	// Find helm
	helmPath, err := exec.LookPath("helm")
	if err != nil {
		h.sessionMgr.Stop(sess.ID)
		h.opLock.UnlockByOperationId(sess.ID)
		http.Error(w, "Helm not found in PATH", http.StatusServiceUnavailable)
		return
	}

	// Build command
	args := []string{operation}
	args = buildArgs(args)

	// Add context if provided
	if kubectlContext != "" {
		args = append(args, "--kube-context", kubectlContext)
	}

	slog.Info("Executing async Helm command",
		"operationId", sess.ID,
		"command", helmPath,
		"args", args,
	)

	cmd := exec.Command(helmPath, args...)
	cmd.Env = env.GetShellEnvironment()
	if tmpFile != "" {
		cmd.Env = append(cmd.Env, fmt.Sprintf("KUBECONFIG=%s", tmpFile))
	}

	sess.Cmd = cmd

	// Start command
	if err := cmd.Start(); err != nil {
		h.sessionMgr.Stop(sess.ID)
		h.opLock.UnlockByOperationId(sess.ID)
		http.Error(w, fmt.Sprintf("Failed to start Helm command: %v", err), http.StatusInternalServerError)
		return
	}

	// Monitor in background
	go h.monitorHelmOperation(sess, timeout)

	// Return operation ID
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(HelmOperationResponse{
		OperationId: sess.ID,
		Status:      "running",
		Message:     fmt.Sprintf("Helm %s operation started", operation),
	})
}

// monitorHelmOperation monitors a Helm operation in the background
func (h *HelmHandler) monitorHelmOperation(sess *session.Session, timeoutSeconds int) {
	defer func() {
		// Always unlock when operation completes
		h.opLock.UnlockByOperationId(sess.ID)

		// Clean up temp files
		for _, tmpFile := range sess.TempFiles {
			if err := os.Remove(tmpFile); err != nil && !os.IsNotExist(err) {
				slog.Warn("Failed to remove temp file", "file", tmpFile, "error", err)
			} else {
				slog.Debug("Removed temp file", "file", tmpFile)
			}
		}
	}()

	// Create timeout context
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutSeconds)*time.Second)
	defer cancel()

	// Wait for command to complete or timeout
	done := make(chan error, 1)
	go func() {
		done <- sess.Cmd.Wait()
	}()

	select {
	case err := <-done:
		// Command completed
		var exitCode int32
		if err != nil {
			if exitErr, ok := err.(*exec.ExitError); ok {
				exitCode = int32(exitErr.ExitCode())
			} else {
				exitCode = -1
			}
			sess.Status = session.StatusFailed
		} else {
			exitCode = 0
			sess.Status = session.StatusStopped
		}
		sess.ExitCode = &exitCode

		slog.Info("Helm operation completed",
			"operationId", sess.ID,
			"operation", sess.HelmOperation,
			"releaseName", sess.ReleaseName,
			"exitCode", exitCode,
			"status", sess.Status,
		)

	case <-ctx.Done():
		// Timeout - kill the process
		slog.Warn("Helm operation timeout - killing process",
			"operationId", sess.ID,
			"operation", sess.HelmOperation,
			"releaseName", sess.ReleaseName,
			"timeout", timeoutSeconds,
		)

		if sess.Cmd.Process != nil {
			sess.Cmd.Process.Kill()
		}

		exitCode := int32(-1)
		sess.ExitCode = &exitCode
		sess.Status = session.StatusFailed
	}
}

// OperationStatus handles GET /helm/operation/{operationId}/status
func (h *HelmHandler) OperationStatus(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	operationId := vars["operationId"]

	sess, exists := h.sessionMgr.Get(operationId)
	if !exists {
		http.Error(w, "Operation not found", http.StatusNotFound)
		return
	}

	if sess.Type != session.TypeHelmOperation {
		http.Error(w, "Not a Helm operation", http.StatusBadRequest)
		return
	}

	// Get output if available
	output := ""
	if sess.Cmd != nil && sess.Cmd.Stdout != nil {
		// For now, we don't capture stdout/stderr in real-time
		// This could be enhanced later if needed
		output = "Output capture not implemented yet"
	}

	duration := time.Since(sess.StartedAt).Seconds()

	response := HelmOperationStatusResponse{
		OperationId: sess.ID,
		Status:      string(sess.Status),
		Output:      output,
		ExitCode:    sess.ExitCode,
		StartedAt:   sess.StartedAt.Format(time.RFC3339),
		Duration:    duration,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// OperationCancel handles DELETE /helm/operation/{operationId}/cancel
func (h *HelmHandler) OperationCancel(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	operationId := vars["operationId"]

	sess, exists := h.sessionMgr.Get(operationId)
	if !exists {
		http.Error(w, "Operation not found", http.StatusNotFound)
		return
	}

	if sess.Type != session.TypeHelmOperation {
		http.Error(w, "Not a Helm operation", http.StatusBadRequest)
		return
	}

	if sess.Status != session.StatusRunning {
		http.Error(w, "Operation is not running", http.StatusBadRequest)
		return
	}

	slog.Info("Cancelling Helm operation",
		"operationId", operationId,
		"operation", sess.HelmOperation,
		"releaseName", sess.ReleaseName,
	)

	// Kill the process
	if sess.Cmd != nil && sess.Cmd.Process != nil {
		if err := sess.Cmd.Process.Kill(); err != nil {
			slog.Error("Failed to kill Helm process", "error", err)
			http.Error(w, fmt.Sprintf("Failed to cancel operation: %v", err), http.StatusInternalServerError)
			return
		}
	}

	// Update status
	sess.Status = session.StatusStopped
	exitCode := int32(-1)
	sess.ExitCode = &exitCode

	// Unlock
	h.opLock.UnlockByOperationId(operationId)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"status": "cancelled",
		"operationId": operationId,
	})
}

// OperationsList handles GET /helm/operations/list
func (h *HelmHandler) OperationsList(w http.ResponseWriter, r *http.Request) {
	sessions := h.sessionMgr.List(session.TypeHelmOperation)

	var operations []map[string]interface{}
	for _, sess := range sessions {
		op := map[string]interface{}{
			"operationId":   sess.ID,
			"operation":     sess.HelmOperation,
			"releaseName":   sess.ReleaseName,
			"namespace":     sess.Namespace,
			"status":        string(sess.Status),
			"startedAt":     sess.StartedAt.Format(time.RFC3339),
			"clusterHash":   sess.ClusterHash,
			"context":       sess.Context,
		}
		if sess.ExitCode != nil {
			op["exitCode"] = *sess.ExitCode
		}
		operations = append(operations, op)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"operations": operations,
	})
}


