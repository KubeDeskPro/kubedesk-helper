package api

import (
	"fmt"
	"sync"
)

// HelmOperationLock tracks active Helm operations to prevent conflicts
type HelmOperationLock struct {
	mu     sync.RWMutex
	locks  map[string]string // releaseKey -> operationId
}

// NewHelmOperationLock creates a new operation lock registry
func NewHelmOperationLock() *HelmOperationLock {
	return &HelmOperationLock{
		locks: make(map[string]string),
	}
}

// releaseKey generates a unique key for a release
// Format: clusterHash:namespace:releaseName
func releaseKey(clusterHash, namespace, releaseName string) string {
	return fmt.Sprintf("%s:%s:%s", clusterHash, namespace, releaseName)
}

// TryLock attempts to acquire a lock for a release
// Returns (operationId, true) if lock acquired
// Returns (existingOperationId, false) if lock already held
func (l *HelmOperationLock) TryLock(clusterHash, namespace, releaseName, operationId string) (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	key := releaseKey(clusterHash, namespace, releaseName)
	
	// Check if already locked
	if existingOpId, exists := l.locks[key]; exists {
		return existingOpId, false
	}

	// Acquire lock
	l.locks[key] = operationId
	return operationId, true
}

// Unlock releases a lock for a release
func (l *HelmOperationLock) Unlock(clusterHash, namespace, releaseName string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	key := releaseKey(clusterHash, namespace, releaseName)
	delete(l.locks, key)
}

// UnlockByOperationId releases a lock by operation ID
// This is useful when we only have the operation ID (e.g., from session)
func (l *HelmOperationLock) UnlockByOperationId(operationId string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	// Find and remove the lock with this operation ID
	for key, opId := range l.locks {
		if opId == operationId {
			delete(l.locks, key)
			return
		}
	}
}

// IsLocked checks if a release is currently locked
func (l *HelmOperationLock) IsLocked(clusterHash, namespace, releaseName string) (bool, string) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	key := releaseKey(clusterHash, namespace, releaseName)
	opId, exists := l.locks[key]
	return exists, opId
}

// GetActiveLocks returns all active locks
// Returns map of releaseKey -> operationId
func (l *HelmOperationLock) GetActiveLocks() map[string]string {
	l.mu.RLock()
	defer l.mu.RUnlock()

	// Return a copy to avoid race conditions
	result := make(map[string]string, len(l.locks))
	for k, v := range l.locks {
		result[k] = v
	}
	return result
}

