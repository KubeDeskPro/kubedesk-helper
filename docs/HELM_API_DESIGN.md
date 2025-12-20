# Helm API Design

## Overview

The Helm API provides safe, cluster-isolated Helm operations with support for long-running commands, conflict prevention, and proper timeout handling.

## Key Requirements

1. **Cluster Isolation** - All operations must respect cluster hash validation
2. **Conflict Prevention** - Prevent concurrent conflicting operations (e.g., two rollbacks on same release)
3. **Long-Running Operations** - Support for `--wait` flag with proper timeout handling
4. **Health Check** - Top-level endpoint to verify Helm availability
5. **Session Management** - Background operations with status polling

## Helm Operations

### Read-Only Operations (Synchronous)
- `helm list` - List releases
- `helm status <release>` - Get release status
- `helm get values <release>` - Get release values
- `helm get manifest <release>` - Get release manifest
- `helm history <release>` - Get release history
- `helm version` - Get Helm version

### Write Operations (Async with Session Management)
- `helm install <release> <chart>` - Install a release (supports --wait)
- `helm upgrade <release> <chart>` - Upgrade a release (supports --wait)
- `helm rollback <release> <revision>` - Rollback a release (supports --wait)
- `helm uninstall <release>` - Uninstall a release (supports --wait)

## API Design

### Health Check
```
GET /helm/health
```
Returns Helm version and availability status.

### Read-Only Operations (Synchronous)
```
POST /helm/list
POST /helm/status
POST /helm/get/values
POST /helm/get/manifest
POST /helm/history
```

### Write Operations (Async)
```
POST /helm/install/start
POST /helm/upgrade/start
POST /helm/rollback/start
POST /helm/uninstall/start
```

### Session Management
```
GET /helm/operation/{operationId}/status
GET /helm/operation/{operationId}/output
DELETE /helm/operation/{operationId}/cancel
GET /helm/operations/list
```

## Conflict Prevention Strategy

### Operation Lock Registry
- Track active operations per release: `map[releaseKey]operationId`
- `releaseKey = clusterHash:namespace:releaseName`
- Before starting operation, check if release is locked
- Lock is released when operation completes/fails/cancelled

### Conflicting Operations
- **Install** conflicts with: Install, Upgrade, Rollback, Uninstall (same release)
- **Upgrade** conflicts with: Install, Upgrade, Rollback, Uninstall (same release)
- **Rollback** conflicts with: Install, Upgrade, Rollback, Uninstall (same release)
- **Uninstall** conflicts with: Install, Upgrade, Rollback, Uninstall (same release)

### Non-Conflicting Operations
- Multiple read operations (list, status, get values, history) can run concurrently
- Operations on different releases can run concurrently

## Session Type

Add new session type to `internal/session/manager.go`:
```go
TypeHelmOperation SessionType = "helm-operation"
```

## Timeout Handling

### Default Timeouts
- Install/Upgrade with `--wait`: 300 seconds (5 minutes)
- Rollback with `--wait`: 300 seconds (5 minutes)
- Uninstall with `--wait`: 300 seconds (5 minutes)
- Operations without `--wait`: 60 seconds (1 minute)

### Client-Specified Timeouts
- App can override default timeout via `timeout` field in request
- Maximum timeout: 1800 seconds (30 minutes)

## Error Handling

### HTTP Status Codes
- `200` - Success
- `400` - Invalid request (missing required fields)
- `404` - Release not found
- `409` - Conflict (operation already in progress for this release)
- `500` - Helm command failed
- `503` - Helm not available
- `504` - Operation timeout

## Implementation Files

1. `internal/api/helm.go` - Main Helm handler
2. `internal/api/helm_lock.go` - Operation lock registry
3. `internal/api/helm_test.go` - Unit tests
4. `internal/api/helm_integration_test.go` - Integration tests
5. Update `internal/session/manager.go` - Add TypeHelmOperation
6. Update `internal/api/router.go` - Add Helm routes
7. Update `spec/kubedesk-helper-api-spec.yaml` - API documentation

## Next Steps

1. Implement operation lock registry
2. Implement health check endpoint
3. Implement read-only operations
4. Implement async write operations
5. Add comprehensive tests
6. Update API spec

