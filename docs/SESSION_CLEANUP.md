# Session Cleanup

## Overview

The kubedesk-helper implements an automatic session cleanup mechanism to prevent resource leaks when clients crash, disconnect, or forget to clean up sessions. This ensures the helper doesn't accumulate zombie processes, memory leaks, or orphaned temporary files.

## Problem Statement

Without automatic cleanup, several issues can occur:

1. **Crashed Clients**: If a client crashes without calling the stop endpoint, sessions remain active indefinitely
2. **Long-Running Processes**: Commands like `watch`, `tail -f`, or port-forwards continue running forever
3. **Memory Leaks**: Output buffers accumulate data indefinitely
4. **Temporary File Leaks**: Kubeconfig files written to `/tmp` are never cleaned up
5. **Resource Exhaustion**: Eventually the system runs out of resources

## Solution: Inactivity-Based Cleanup

The helper tracks session activity and automatically removes sessions that have been inactive for too long.

### How It Works

1. **Activity Tracking**: Every time a client reads output from a session (via `GET /*/output/{sessionId}`), the `lastReadTime` is updated
2. **Background Cleanup**: A goroutine runs every 1 minute checking for inactive sessions
3. **Timeout-Based Removal**: Sessions are removed based on their status and inactivity:
   - **Completed sessions** (status: `stopped` or `failed`): Removed after **5 minutes** of inactivity
   - **Running sessions** (status: `running`): Removed after **30 minutes** of inactivity

### Cleanup Actions

When a session is removed, the following cleanup actions occur:

1. **Process Termination**: If the process is still running, it's killed via `Process.Kill()`
2. **Temporary File Cleanup**: All temporary files (e.g., kubeconfig files) are deleted
3. **Memory Cleanup**: Session is removed from the session map, allowing garbage collection
4. **Callback Execution**: Optional cleanup callback is executed (if configured)

## Configuration

### Default Timeouts

```go
inactivityTimeout: 30 * time.Minute  // Running sessions
completedTimeout:  5 * time.Minute   // Completed sessions
cleanupInterval:   1 * time.Minute   // How often to check
```

### Customizing Timeouts

```go
sessionMgr := session.NewManager()

// Set custom inactivity timeout for running sessions
sessionMgr.SetInactivityTimeout(60 * time.Minute)

// Set custom timeout for completed sessions
sessionMgr.SetCompletedTimeout(10 * time.Minute)
```

### Cleanup Callback

You can register a callback that's called when sessions are cleaned up:

```go
sessionMgr.SetCleanupCallback(func(sessionID string) {
    log.Printf("Session %s was cleaned up", sessionID)
    // Custom cleanup logic here
})
```

## Session Lifecycle

```
┌─────────────────────────────────────────────────────────────┐
│ Session Created                                             │
│ • lastReadTime = now                                        │
│ • Status = running                                          │
└─────────────────────────────────────────────────────────────┘
                            │
                            ▼
┌─────────────────────────────────────────────────────────────┐
│ Client Reads Output (GET /*/output/{sessionId})            │
│ • lastReadTime = now (activity updated)                    │
│ • Session stays alive                                       │
└─────────────────────────────────────────────────────────────┘
                            │
                            ▼
┌─────────────────────────────────────────────────────────────┐
│ Process Completes                                           │
│ • Status = stopped                                          │
│ • exitCode set                                              │
│ • lastReadTime unchanged                                    │
└─────────────────────────────────────────────────────────────┘
                            │
                            ▼
┌─────────────────────────────────────────────────────────────┐
│ Cleanup Check (every 1 minute)                             │
│                                                             │
│ IF status == stopped AND (now - lastReadTime) > 5min:      │
│   → Remove session                                          │
│                                                             │
│ IF status == running AND (now - lastReadTime) > 30min:     │
│   → Kill process, remove session                            │
└─────────────────────────────────────────────────────────────┘
```

## Best Practices for Clients

### Keep Sessions Alive

If you have a long-running session that you want to keep alive, periodically read the output:

```bash
# Poll every 20 minutes to keep session alive (< 30 min timeout)
while true; do
    curl -s "http://localhost:47823/shell/output/$SESSION_ID" > /dev/null
    sleep 1200  # 20 minutes
done
```

### Clean Up Explicitly

Always try to clean up sessions explicitly when done:

```bash
# When done with a session
curl -X DELETE "http://localhost:47823/shell/stop/$SESSION_ID"
```

### Handle Completed Sessions

For short-lived commands, read the output and stop the session promptly:

```bash
# Start command
SESSION_ID=$(curl -s -X POST http://localhost:47823/shell/start \
    -d '{"command": "kubectl get pods"}' | jq -r '.sessionId')

# Wait for completion
sleep 2

# Read output
curl -s "http://localhost:47823/shell/output/$SESSION_ID"

# Stop session (don't wait for 5-minute timeout)
curl -X DELETE "http://localhost:47823/shell/stop/$SESSION_ID"
```

## Monitoring

### Check Active Sessions

```bash
# List all shell sessions
curl -s http://localhost:47823/shell/list | jq

# List all exec sessions
curl -s http://localhost:47823/exec/list | jq

# List all port-forward sessions
curl -s http://localhost:47823/port-forward/list | jq

# List all proxy sessions
curl -s http://localhost:47823/proxy/list | jq
```

### Cleanup Logs

The helper logs cleanup activity:

```json
{"level":"INFO","msg":"Cleaning up session","id":"abc123","type":"shell","reason":"inactivity timeout","lastReadTime":"...","age":"35m"}
{"level":"INFO","msg":"Cleanup completed","removed":3,"remaining":5}
```

## Testing

See `test-session-cleanup.sh` and `test-inactivity-cleanup.sh` for comprehensive tests of the cleanup functionality.

## Implementation Details

- **Thread-Safe**: All session operations use mutex locks
- **Graceful Shutdown**: On helper shutdown, all sessions are stopped and cleaned up
- **No Polling**: Cleanup uses a ticker-based approach, not busy polling
- **Efficient**: Only iterates through sessions once per minute
- **Atomic**: Session removal is atomic (lock held during entire operation)

