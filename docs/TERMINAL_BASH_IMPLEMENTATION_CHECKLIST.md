# Terminal Bash Support - Implementation Checklist

Quick reference for implementing full bash command support in KubeKit terminal.

---

## 🔧 HELPER SIDE (Go) - `kubedeskpro/kubedesk-helper`

### ✅ Step 1: Create `internal/shell/executor.go`

**New file** - Shell command executor (similar to kubectl executor)

**Key points**:
- Execute via `/bin/bash -c "command"`
- Inherit user's environment
- Support kubeconfig and context
- Return stdout, stderr, exitCode

**Estimated time**: 15 minutes

---

### ✅ Step 2: Create `internal/api/shell.go`

**New file** - HTTP handler for `/shell` endpoint

**Key points**:
- Accept JSON: `{"command": "...", "kubeconfig": "...", "context": "..."}`
- Call `shell.Execute()`
- Return JSON: `{"stdout": "...", "stderr": "...", "exitCode": 0}`
- 60 second timeout

**Estimated time**: 10 minutes

---

### ✅ Step 3: Modify `internal/api/router.go`

**Add to existing file**:

```go
shellHandler := &ShellHandler{}  // Add this line

// Later in the routes section:
r.HandleFunc("/shell", shellHandler.Handle).Methods("POST")  // Add this line
```

**Estimated time**: 2 minutes

---

### ✅ Step 4: Test Helper

```bash
# Build
cd kubedesk-helper
go build -o kubedesk-helper cmd/helper/main.go

# Run
sudo ./kubedesk-helper

# Test in another terminal
curl -X POST http://localhost:47823/shell \
  -H "Content-Type: application/json" \
  -d '{"command": "echo Hello World"}'

curl -X POST http://localhost:47823/shell \
  -H "Content-Type: application/json" \
  -d '{"command": "kubectl get pods | grep nginx"}'
```

**Estimated time**: 5 minutes

---

### ✅ Step 5: Commit & Version Bump

```bash
git add .
git commit -m "Add /shell endpoint for full bash command support"
# Bump version in cmd/helper/main.go (e.g., 1.0.0 → 1.1.0)
git push
```

**Estimated time**: 3 minutes

---

## 📱 APP SIDE (Swift) - `kubedeskpro/kubekit`

### ✅ Step 1: Add `executeShell()` to `Sources/Services/HelperClient.swift`

**Add new method** (similar to `executeKubectl()`):

```swift
nonisolated func executeShell(command: String, kubeconfig: String?, context: String?) async throws -> (stdout: String, stderr: String, exitCode: Int32)
```

**Key points**:
- POST to `http://localhost:47823/shell`
- 60 second timeout
- Same response format as kubectl

**Estimated time**: 10 minutes

---

### ✅ Step 2: Add shell detection to `Sources/Views/Shared/TerminalView.swift`

**Add helper function**:

```swift
private func needsShell(_ command: String) -> Bool {
    return command.contains("|") || command.contains(">") || 
           command.contains("<") || command.contains("&&") || 
           command.contains("||") || command.contains(";")
}
```

**Estimated time**: 5 minutes

---

### ✅ Step 3: Update `runStreamingCommand()` in `TerminalView.swift`

**Modify existing function** to route based on command type:

```swift
if needsShell(command) {
    // Use /shell endpoint
    result = try await HelperClient.shared.executeShell(...)
} else {
    // Use /kubectl endpoint
    result = try await HelperClient.shared.executeKubectl(...)
}
```

**Estimated time**: 10 minutes

---

### ✅ Step 4: Test App

```bash
# Build
bash build-app.sh --sandboxed

# Run
open KubeDesk.app

# Test in terminal:
# - Simple: kubectl get pods
# - Pipe: kubectl get pods | grep nginx
# - Redirect: kubectl get pods > /tmp/test.txt
# - Complex: kubectl get pods -o json | jq '.items[].metadata.name'
```

**Estimated time**: 10 minutes

---

### ✅ Step 5: Commit

```bash
git add .
git commit -m "Add bash command support to terminal (pipes, redirects, etc.)"
git push
```

**Estimated time**: 2 minutes

---

## 📊 Total Time Estimate

| Phase | Time |
|-------|------|
| Helper implementation | 30 min |
| App implementation | 30 min |
| Testing | 15 min |
| **TOTAL** | **~75 min** |

---

## 🧪 Test Cases

### Must Pass Before Merging

- [ ] Simple command: `echo "Hello World"`
- [ ] Kubectl command: `kubectl get pods`
- [ ] Pipe: `kubectl get pods | grep nginx`
- [ ] Redirect: `kubectl get pods > /tmp/test.txt`
- [ ] Multiple commands: `kubectl get pods && kubectl get services`
- [ ] Environment variable: `export NS=default && kubectl get pods -n $NS`
- [ ] Complex pipeline: `kubectl get pods -o json | jq '.items[].metadata.name'`
- [ ] Command history (↑/↓ arrows) works with complex commands
- [ ] Auto-scroll works
- [ ] Error handling (invalid command, timeout, etc.)

---

## 🚀 Deployment

### Helper Update Required

Users will need to **reinstall the helper** to get the new `/shell` endpoint.

**App should detect old helper version and show**:
- Banner: "Terminal bash support available - update helper to enable"
- Button: "Update Helper" → Opens helper settings dialog

---

## 📝 Notes

- **No breaking changes**: Existing kubectl commands still work
- **Backward compatible**: App works with old helper (just no bash features)
- **Security**: Same security model as existing kubectl execution
- **Performance**: Bash overhead is minimal (~10ms)

---

## 🎯 Next Steps After Implementation

Once bash support is live, you can build the **Command History Feature**:

1. Save commands to persistent storage (UserDefaults or file)
2. Show list of recent commands in UI
3. Allow users to favorite/save commands
4. Add search/filter functionality
5. Export/import command library
6. Share commands with team

This will be much more powerful with full bash support! 🚀

