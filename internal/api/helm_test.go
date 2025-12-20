package api

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestHelmOperationLock(t *testing.T) {
	lock := NewHelmOperationLock()

	t.Run("TryLock succeeds when not locked", func(t *testing.T) {
		opId, acquired := lock.TryLock("hash1", "default", "my-release", "op-123")
		assert.True(t, acquired)
		assert.Equal(t, "op-123", opId)
	})

	t.Run("TryLock fails when already locked", func(t *testing.T) {
		lock := NewHelmOperationLock()
		
		// First lock succeeds
		_, acquired := lock.TryLock("hash1", "default", "my-release", "op-123")
		assert.True(t, acquired)

		// Second lock fails
		existingOpId, acquired := lock.TryLock("hash1", "default", "my-release", "op-456")
		assert.False(t, acquired)
		assert.Equal(t, "op-123", existingOpId)
	})

	t.Run("IsLocked returns correct status", func(t *testing.T) {
		lock := NewHelmOperationLock()
		
		// Not locked initially
		locked, _ := lock.IsLocked("hash1", "default", "my-release")
		assert.False(t, locked)

		// Lock it
		lock.TryLock("hash1", "default", "my-release", "op-123")

		// Now locked
		locked, opId := lock.IsLocked("hash1", "default", "my-release")
		assert.True(t, locked)
		assert.Equal(t, "op-123", opId)
	})

	t.Run("Unlock releases the lock", func(t *testing.T) {
		lock := NewHelmOperationLock()
		
		// Lock it
		lock.TryLock("hash1", "default", "my-release", "op-123")

		// Unlock it
		lock.Unlock("hash1", "default", "my-release")

		// Should be unlocked now
		locked, _ := lock.IsLocked("hash1", "default", "my-release")
		assert.False(t, locked)

		// Should be able to lock again
		_, acquired := lock.TryLock("hash1", "default", "my-release", "op-456")
		assert.True(t, acquired)
	})

	t.Run("UnlockByOperationId releases the lock", func(t *testing.T) {
		lock := NewHelmOperationLock()
		
		// Lock it
		lock.TryLock("hash1", "default", "my-release", "op-123")

		// Unlock by operation ID
		lock.UnlockByOperationId("op-123")

		// Should be unlocked now
		locked, _ := lock.IsLocked("hash1", "default", "my-release")
		assert.False(t, locked)
	})

	t.Run("Different releases don't conflict", func(t *testing.T) {
		lock := NewHelmOperationLock()
		
		// Lock release 1
		_, acquired1 := lock.TryLock("hash1", "default", "release-1", "op-123")
		assert.True(t, acquired1)

		// Lock release 2 (should succeed)
		_, acquired2 := lock.TryLock("hash1", "default", "release-2", "op-456")
		assert.True(t, acquired2)
	})

	t.Run("Different namespaces don't conflict", func(t *testing.T) {
		lock := NewHelmOperationLock()
		
		// Lock in namespace 1
		_, acquired1 := lock.TryLock("hash1", "ns1", "my-release", "op-123")
		assert.True(t, acquired1)

		// Lock in namespace 2 (should succeed)
		_, acquired2 := lock.TryLock("hash1", "ns2", "my-release", "op-456")
		assert.True(t, acquired2)
	})

	t.Run("Different clusters don't conflict", func(t *testing.T) {
		lock := NewHelmOperationLock()
		
		// Lock in cluster 1
		_, acquired1 := lock.TryLock("hash1", "default", "my-release", "op-123")
		assert.True(t, acquired1)

		// Lock in cluster 2 (should succeed)
		_, acquired2 := lock.TryLock("hash2", "default", "my-release", "op-456")
		assert.True(t, acquired2)
	})

	t.Run("GetActiveLocks returns all locks", func(t *testing.T) {
		lock := NewHelmOperationLock()
		
		// Lock multiple releases
		lock.TryLock("hash1", "default", "release-1", "op-123")
		lock.TryLock("hash1", "default", "release-2", "op-456")
		lock.TryLock("hash2", "default", "release-1", "op-789")

		locks := lock.GetActiveLocks()
		assert.Equal(t, 3, len(locks))
		assert.Equal(t, "op-123", locks["hash1:default:release-1"])
		assert.Equal(t, "op-456", locks["hash1:default:release-2"])
		assert.Equal(t, "op-789", locks["hash2:default:release-1"])
	})

	t.Run("releaseKey format is correct", func(t *testing.T) {
		key := releaseKey("abc123", "my-namespace", "my-release")
		assert.Equal(t, "abc123:my-namespace:my-release", key)
	})
}

func TestReleaseKey(t *testing.T) {
	tests := []struct {
		name        string
		clusterHash string
		namespace   string
		releaseName string
		expected    string
	}{
		{
			name:        "standard case",
			clusterHash: "abc123",
			namespace:   "default",
			releaseName: "my-app",
			expected:    "abc123:default:my-app",
		},
		{
			name:        "with special characters",
			clusterHash: "xyz789",
			namespace:   "kube-system",
			releaseName: "my-app-v2",
			expected:    "xyz789:kube-system:my-app-v2",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := releaseKey(tt.clusterHash, tt.namespace, tt.releaseName)
			assert.Equal(t, tt.expected, result)
		})
	}
}

