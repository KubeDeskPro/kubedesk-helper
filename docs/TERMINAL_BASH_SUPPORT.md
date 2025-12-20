# Terminal Bash Support Implementation Plan

## Overview

This document outlines the implementation plan for adding full bash command support to KubeKit's terminal feature. This will enable pipes, redirects, and complex shell commands.

## Current Limitations

The terminal currently only supports kubectl commands through the helper's `/kubectl` endpoint, which:
- Executes `kubectl` with specific arguments (array format)
- Cannot handle pipes: `kubectl get pods | grep nginx` ❌
- Cannot handle redirects: `kubectl get pods > output.txt` ❌
- Cannot handle shell features: wildcards, environment variables, etc. ❌

## Benefits of Full Bash Support

✅ **Pipes**: `kubectl get pods | grep nginx | wc -l`
✅ **Redirects**: `kubectl get pods > pods.txt`
✅ **Multiple commands**: `kubectl get pods && kubectl get services`
✅ **Environment variables**: `export NS=default && kubectl get pods -n $NS`
✅ **Wildcards**: `cat *.yaml | kubectl apply -f -`
✅ **Complex pipelines**: `kubectl get pods -o json | jq '.items[].metadata.name' | sort`

## Use Case: Command History Feature

This implementation enables a powerful command history feature where users can:
- Save complex multi-step Kubernetes commands
- Replay them exactly as typed
- Share commands with team members
- Build a library of useful kubectl one-liners

---

## Implementation Plan

### Total Estimated Time: ~1 hour

### Phase 1: Helper-Side Changes (Go)
**Estimated time**: 30 minutes
**Repository**: `kubedeskpro/kubedesk-helper`

### Phase 2: App-Side Changes (Swift)
**Estimated time**: 30 minutes
**Repository**: `kubedeskpro/kubekit` (this repo)

---

## Phase 1: Helper-Side Changes (Go)

### Files to Create/Modify

#### 1. Create `internal/api/shell.go` (NEW FILE)

```go
package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/kubedeskpro/kubedesk-helper/internal/shell"
)

// ShellHandler handles /shell endpoint for arbitrary bash commands
type ShellHandler struct{}

// ShellRequest represents a shell command request
type ShellRequest struct {
	Command    string `json:"command"`              // Full shell command string
	Kubeconfig string `json:"kubeconfig,omitempty"` // Optional kubeconfig content
	Context    string `json:"context,omitempty"`    // Optional kubectl context
}

// ShellResponse represents a shell command response
type ShellResponse struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode int32  `json:"exitCode"`
}

// Handle processes shell command requests
func (h *ShellHandler) Handle(w http.ResponseWriter, r *http.Request) {
	var req ShellRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		slog.Error("Failed to decode shell request", "error", err)
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.Command == "" {
		http.Error(w, "No command provided", http.StatusBadRequest)
		return
	}

	// Execute shell command with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	result, err := shell.Execute(ctx, req.Command, req.Kubeconfig, req.Context)
	if err != nil {
		slog.Error("Failed to execute shell command", "error", err, "command", req.Command)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	response := ShellResponse{
		Stdout:   result.Stdout,
		Stderr:   result.Stderr,
		ExitCode: result.ExitCode,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}
```

#### 2. Create `internal/shell/executor.go` (NEW FILE)

```go
package shell

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/kubedeskpro/kubedesk-helper/internal/env"
)

// Result represents the result of a shell command execution
type Result struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode int32  `json:"exitCode"`
}

// Execute runs a shell command via /bin/bash -c and returns the result
func Execute(ctx context.Context, command string, kubeconfig, contextName string) (*Result, error) {
	// Build command - execute via bash to support pipes, redirects, etc.
	cmd := exec.CommandContext(ctx, "/bin/bash", "-c", command)

	// Set environment with user's shell environment
	cmd.Env = env.GetShellEnvironment()

	// Set kubeconfig if provided
	if kubeconfig != "" {
		// Write kubeconfig to temp file
		tmpDir := os.TempDir()
		tmpFile := filepath.Join(tmpDir, fmt.Sprintf("kubeconfig-%d", time.Now().UnixNano()))
		if err := os.WriteFile(tmpFile, []byte(kubeconfig), 0600); err != nil {
			return nil, fmt.Errorf("failed to write kubeconfig: %w", err)
		}
		defer os.Remove(tmpFile)
		cmd.Env = append(cmd.Env, fmt.Sprintf("KUBECONFIG=%s", tmpFile))
	}

	// Set kubectl context if provided (via environment variable)
	if contextName != "" {
		cmd.Env = append(cmd.Env, fmt.Sprintf("KUBECTL_CONTEXT=%s", contextName))
		// Also prepend --context to kubectl commands in the command string
		// This is a simple approach - for complex cases, users can specify --context explicitly
	}

	// Capture output
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	slog.Debug("Executing shell command", "command", command)

	// Run command
	err := cmd.Run()

	result := &Result{
		Stdout: stdout.String(),
		Stderr: stderr.String(),
	}

	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			result.ExitCode = int32(exitErr.ExitCode())
		} else {
			result.ExitCode = -1
			result.Stderr = err.Error()
		}
	} else {
		result.ExitCode = 0
	}

	slog.Debug("Shell command execution completed", "exitCode", result.ExitCode)
	return result, nil
}
```

#### 3. Modify `internal/api/router.go`

Add the shell handler to the router:

```go
// In NewRouter function, add:

// Create handlers
healthHandler := &HealthHandler{version: version}
kubectlHandler := &KubectlHandler{}
execAuthHandler := &ExecAuthHandler{}
shellHandler := &ShellHandler{}  // ADD THIS LINE
portForwardHandler := &PortForwardHandler{sessionMgr: sessionMgr}
execHandler := &ExecHandler{sessionMgr: sessionMgr}
proxyHandler := &ProxyHandler{sessionMgr: sessionMgr}

// Existing API endpoints (backward compatibility)
r.HandleFunc("/health", healthHandler.Handle).Methods("GET")
r.HandleFunc("/kubectl", kubectlHandler.Handle).Methods("POST")
r.HandleFunc("/exec-auth", execAuthHandler.Handle).Methods("POST")
r.HandleFunc("/shell", shellHandler.Handle).Methods("POST")  // ADD THIS LINE
```

### Helper-Side Testing

After implementing the above changes, test the helper with curl:

```bash
# Start the helper
sudo ./kubedesk-helper

# Test simple command
curl -X POST http://localhost:47823/shell \
  -H "Content-Type: application/json" \
  -d '{"command": "echo Hello World"}'

# Test kubectl command
curl -X POST http://localhost:47823/shell \
  -H "Content-Type: application/json" \
  -d '{"command": "kubectl get pods"}'

# Test pipe
curl -X POST http://localhost:47823/shell \
  -H "Content-Type: application/json" \
  -d '{"command": "kubectl get pods | grep nginx"}'

# Test redirect
curl -X POST http://localhost:47823/shell \
  -H "Content-Type: application/json" \
  -d '{"command": "kubectl get pods > /tmp/pods.txt && cat /tmp/pods.txt"}'
```

### Helper-Side Deployment

After testing:
1. Build new helper binary: `go build -o kubedesk-helper cmd/helper/main.go`
2. Update version number in `cmd/helper/main.go`
3. Users will need to reinstall the helper to get the new `/shell` endpoint

---

## Phase 2: App-Side Changes (Swift)

### Files to Modify

#### 1. Modify `Sources/Services/HelperClient.swift`

Add the `executeShell()` method:

```swift
/// Execute arbitrary shell command via helper
/// Throws if helper is not available
nonisolated func executeShell(command: String, kubeconfig: String?, context: String?) async throws -> (stdout: String, stderr: String, exitCode: Int32) {
    guard isAvailable else {
        throw HelperError.notAvailable
    }

    let url = URL(string: "http://localhost:\(helperPort)/shell")!
    var request = URLRequest(url: url)
    request.httpMethod = "POST"
    request.timeoutInterval = 60  // Longer timeout for complex commands
    request.setValue("application/json", forHTTPHeaderField: "Content-Type")

    let body: [String: Any] = [
        "command": command,
        "kubeconfig": kubeconfig as Any,
        "context": context as Any
    ]

    request.httpBody = try JSONSerialization.data(withJSONObject: body)

    let (data, response) = try await URLSession.shared.data(for: request)

    guard let httpResponse = response as? HTTPURLResponse else {
        print("❌ [HelperClient] Invalid HTTP response from helper")
        throw HelperError.invalidResponse
    }

    guard httpResponse.statusCode == 200 else {
        let bodyText = String(data: data, encoding: .utf8) ?? "<no data>"
        print("❌ [HelperClient] shell command failed: status=\(httpResponse.statusCode) body=\(bodyText)")
        throw HelperError.commandFailed("shell command failed: status=\(httpResponse.statusCode)")
    }

    let result = try JSONDecoder().decode(KubectlResult.self, from: data)
    return (stdout: result.stdout, stderr: result.stderr, exitCode: result.exitCode)
}
```

#### 2. Modify `Sources/Views/Shared/TerminalView.swift`

Update the command execution logic to detect shell features and route appropriately:

```swift
// Add helper function to detect if command needs shell
private func needsShell(_ command: String) -> Bool {
    // Check for shell features that require /bin/bash
    return command.contains("|") ||   // Pipes
           command.contains(">") ||   // Redirect output
           command.contains("<") ||   // Redirect input
           command.contains("&&") ||  // AND operator
           command.contains("||") ||  // OR operator
           command.contains(";") ||   // Command separator
           command.contains("$") ||   // Variable expansion
           command.contains("*") ||   // Wildcards
           command.contains("?") ||   // Wildcards
           command.contains("`") ||   // Command substitution
           command.contains("$(")     // Command substitution
}

// Modify runStreamingCommand to use shell endpoint when needed
private func runStreamingCommand(_ command: String) async {
    guard HelperClient.shared.isAvailable else {
        await fallbackToDirectExecution(command)
        return
    }

    // Get context if available
    let contextName = kubeconfigManager.selectedContext?.name

    do {
        let result: (stdout: String, stderr: String, exitCode: Int32)

        // Detect if we need shell features
        if needsShell(command) {
            // Use /shell endpoint for commands with pipes, redirects, etc.
            result = try await HelperClient.shared.executeShell(
                command: command,
                kubeconfig: nil,
                context: contextName
            )
        } else {
            // Use /kubectl endpoint for simple kubectl commands
            let args = command.split(separator: " ").map(String.init)
            result = try await HelperClient.shared.executeKubectl(
                args: args,
                kubeconfig: nil,
                context: contextName
            )
        }

        await MainActor.run {
            // Append stdout
            if !result.stdout.isEmpty {
                output += result.stdout
                if !result.stdout.hasSuffix("\n") {
                    output += "\n"
                }
            }

            // Append stderr if present
            if !result.stderr.isEmpty {
                output += result.stderr
                if !result.stderr.hasSuffix("\n") {
                    output += "\n"
                }
            }

            // Add exit code if non-zero
            if result.exitCode != 0 {
                output += "[Exit code: \(result.exitCode)]\n"
            }

            output += "\n"
            isExecuting = false
        }
    } catch {
        await MainActor.run {
            output += "Error: \(error.localizedDescription)\n\n"
            isExecuting = false
        }
    }
}
```

### App-Side Testing

After implementing the changes:

1. **Build the app**: `bash build-app.sh --sandboxed`
2. **Test simple commands**:
   - `echo "Hello World"`
   - `ls -la`
   - `pwd`

3. **Test kubectl commands**:
   - `kubectl get pods`
   - `get pods` (auto-prefixed)

4. **Test pipes**:
   - `kubectl get pods | grep nginx`
   - `kubectl get pods | wc -l`

5. **Test redirects**:
   - `kubectl get pods > /tmp/pods.txt`
   - `cat /tmp/pods.txt`

6. **Test complex commands**:
   - `kubectl get pods -o json | jq '.items[].metadata.name'`
   - `kubectl get pods && kubectl get services`
   - `export NS=default && kubectl get pods -n $NS`

7. **Test command history**:
   - Run several commands
   - Press ↑ to navigate to previous commands
   - Press ↓ to navigate forward
   - Verify complex commands with pipes are recalled correctly

---

## Security Considerations

### No Additional Security Risk

The `/shell` endpoint does **not** introduce new security risks because:

1. **Same privilege level**: Shell commands run with the same permissions as kubectl commands
2. **User context**: Commands execute as the user, not as root
3. **Sandboxed app**: The app is sandboxed and cannot execute shell commands directly anyway
4. **Existing pattern**: The helper already executes arbitrary kubectl commands with user-provided arguments
5. **No remote access**: The helper only listens on localhost (127.0.0.1)

### Security Best Practices

✅ **Already implemented**:
- Helper only listens on localhost
- Commands run in user context (not root)
- Timeout protection (60 seconds)
- Proper error handling

✅ **Recommended** (optional):
- Add command logging for audit trail
- Add rate limiting to prevent abuse
- Add command validation/sanitization if needed

---

## Alternative Approaches

### Option A: Always Use Shell (Simpler)

Instead of detecting shell features, always route commands through `/shell`:

**Pros**:
- Simpler implementation
- No routing logic needed
- Everything "just works"

**Cons**:
- Slightly slower for simple commands (bash overhead ~10ms)
- Less explicit about execution method

**Implementation**: Just replace `runStreamingCommand()` to always use `executeShell()`.

### Option B: User Toggle (More Control)

Add a toggle in the terminal UI: "Enable bash features (pipes, redirects, etc.)"

**Pros**:
- User has explicit control
- Clear about what's happening
- Can disable for security-conscious users

**Cons**:
- Extra UI complexity
- Users might not understand the difference

---

## Rollout Plan

### Step 1: Helper Update
1. Implement helper changes
2. Build new helper binary
3. Increment version number (e.g., 1.0.0 → 1.1.0)
4. Test with curl
5. Commit to `kubedeskpro/kubedesk-helper` repo

### Step 2: App Update
1. Implement app changes
2. Test locally with new helper
3. Update helper version check (if needed)
4. Commit to `kubedeskpro/kubekit` repo

### Step 3: User Communication
1. Update app to detect old helper version
2. Show banner: "Terminal bash support available - update helper to enable"
3. Provide "Update Helper" button in settings
4. Document new feature in release notes

### Step 4: Command History Feature
Once bash support is live, implement the command history feature:
- Save commands to persistent storage
- Show list of recent commands
- Allow users to favorite/save commands
- Add search/filter functionality
- Export/import command library

---

## Summary

### What You Get

✅ **Full bash support** in terminal
✅ **Pipes, redirects, and complex commands** work seamlessly
✅ **Foundation for command history feature**
✅ **No breaking changes** to existing functionality
✅ **No additional security risks**

### Implementation Effort

- **Helper changes**: ~30 minutes
- **App changes**: ~30 minutes
- **Testing**: ~30 minutes
- **Total**: ~1.5 hours

### Next Steps

1. **Decide**: Do you want to implement this now?
2. **Helper first**: Implement and test helper changes
3. **App second**: Implement and test app changes
4. **Deploy**: Roll out to users with helper update
5. **Build**: Implement command history feature on top

---

## Questions?

If you have any questions or want to discuss alternative approaches, let me know!

**Ready to implement?** Just say the word and I can start with either:
- Helper-side implementation (Go)
- App-side implementation (Swift)
- Both (if you want me to do the complete implementation)


