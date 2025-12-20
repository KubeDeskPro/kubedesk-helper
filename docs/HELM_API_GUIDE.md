# Helm API Guide - Version 2.4.0

## Overview

The Helm API provides safe, cluster-isolated Helm operations with support for long-running commands, conflict prevention, and proper timeout handling.

## Key Features

✅ **Cluster Isolation** - All operations respect cluster hash validation  
✅ **Conflict Prevention** - Prevents concurrent conflicting operations on same release  
✅ **Long-Running Operations** - Async operations with status polling  
✅ **Timeout Handling** - Configurable timeouts with automatic cleanup  
✅ **Health Check** - Verify Helm availability before operations  
✅ **Comprehensive API** - All common Helm operations supported  

## Architecture

### Operation Types

**Synchronous (Read-Only)**
- `helm list` - List releases
- `helm status` - Get release status
- `helm get values` - Get release values
- `helm get manifest` - Get release manifest
- `helm history` - Get release history

**Asynchronous (Write Operations)**
- `helm install` - Install a release
- `helm upgrade` - Upgrade a release
- `helm rollback` - Rollback a release
- `helm uninstall` - Uninstall a release

### Conflict Prevention

The helper maintains an **operation lock registry** that prevents conflicting operations:

- **Lock Key:** `clusterHash:namespace:releaseName`
- **Lock Acquired:** When async operation starts
- **Lock Released:** When operation completes/fails/cancelled
- **Conflict Detection:** Returns HTTP 409 if lock already held

**Example:**
```
1. App starts: helm install my-app
2. Lock acquired: hash123:default:my-app -> op-abc
3. App tries: helm upgrade my-app
4. Returns: HTTP 409 Conflict (operation op-abc in progress)
5. First operation completes
6. Lock released
7. Now upgrade can proceed
```

### Timeout Handling

**Default Timeouts:**
- Operations with `--wait`: 300 seconds (5 minutes)
- Operations without `--wait`: 60 seconds (1 minute)

**Maximum Timeout:** 1800 seconds (30 minutes)

**Timeout Behavior:**
- Process is killed if timeout exceeded
- Lock is automatically released
- Exit code set to -1
- Status set to "failed"

## API Usage

### 1. Health Check

**Always check Helm availability first:**

```swift
let health = try await helperAPI.get("/helm/health")

guard health.available else {
    showError("Helm not installed: \(health.error)")
    return
}

print("Helm version: \(health.version)")
```

### 2. Synchronous Operations (Read-Only)

**List releases:**
```swift
let response = try await helperAPI.post("/helm/list", body: [
    "namespace": "default",
    "kubeconfig": kubeconfig,
    "context": context,
    "clusterHash": clusterHash
])

if response.exitCode == 0 {
    let releases = parseJSON(response.output)
    displayReleases(releases)
} else {
    showError(response.error)
}
```

**Get release status:**
```swift
let response = try await helperAPI.post("/helm/status", body: [
    "releaseName": "my-app",
    "namespace": "default",
    "kubeconfig": kubeconfig,
    "context": context
])
```

### 3. Asynchronous Operations (Write)

**Install a release:**
```swift
// Start the operation
let startResponse = try await helperAPI.post("/helm/install/start", body: [
    "releaseName": "my-app",
    "chartName": "stable/nginx",
    "namespace": "default",
    "values": [
        "replicaCount": "3",
        "image.tag": "1.0.0"
    ],
    "wait": true,
    "timeout": 300,
    "kubeconfig": kubeconfig,
    "context": context,
    "clusterHash": clusterHash
])

let operationId = startResponse.operationId

// Poll for status
while true {
    let status = try await helperAPI.get("/helm/operation/\(operationId)/status")
    
    if status.status == "stopped" {
        if status.exitCode == 0 {
            print("Install succeeded!")
        } else {
            print("Install failed: \(status.output)")
        }
        break
    } else if status.status == "failed" {
        print("Install failed: \(status.output)")
        break
    }
    
    // Update progress UI
    updateProgress(status.duration)
    
    // Wait before polling again
    try await Task.sleep(nanoseconds: 1_000_000_000) // 1 second
}
```

**Upgrade a release:**
```swift
let response = try await helperAPI.post("/helm/upgrade/start", body: [
    "releaseName": "my-app",
    "chartName": "stable/nginx",
    "namespace": "default",
    "values": ["image.tag": "2.0.0"],
    "wait": true,
    "kubeconfig": kubeconfig,
    "context": context
])
```

**Rollback a release:**
```swift
let response = try await helperAPI.post("/helm/rollback/start", body: [
    "releaseName": "my-app",
    "revision": 0, // 0 = previous revision
    "namespace": "default",
    "wait": true,
    "kubeconfig": kubeconfig,
    "context": context
])
```

**Uninstall a release:**
```swift
let response = try await helperAPI.post("/helm/uninstall/start", body: [
    "releaseName": "my-app",
    "namespace": "default",
    "wait": true,
    "kubeconfig": kubeconfig,
    "context": context
])
```


