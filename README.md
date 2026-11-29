# KubeDesk Helper

A lightweight Go-based helper service for KubeDesk, providing advanced Kubernetes operations that require unsandboxed access.

## Installation

### Via Homebrew (Recommended)

```bash
brew tap kubedeskpro/tap
brew install kubedesk-helper
brew services start kubedesk-helper
```

### Manual Installation

```bash
# Clone the repository
git clone https://github.com/kubedeskpro/kubedesk-helper.git
cd kubedesk-helper

# Build universal binary (amd64 + arm64)
make build-universal

# Install to /usr/local/bin
make install
```

## Usage

The helper runs as a background service on port **47823**.

### Who can use it

- It listens on `127.0.0.1` and `::1` only: other computers on the network can't connect.
- It refuses requests from web browsers: any request with an `Origin` header or a
  `Sec-Fetch-Site` other than `none`, and any request addressed to a host name other than
  `localhost`, `127.0.0.1` or `[::1]` (DNS rebinding). Requests with a body must be
  `Content-Type: application/json`.
- Every request but `/health` must carry the app key (`Authorization: Bearer <key>`). On
  first start the helper writes a random key to
  `~/Library/Application Support/KubeDesk Helper/app-key`, readable by you only. KubeDesk
  reads it once you let it open that folder. Other users on the Mac, and sandboxed apps
  that can connect to `127.0.0.1` but can't read your files, can't use the helper.
- Programs running as you can read the key. The helper runs commands as you, so it gives
  such a program nothing it couldn't do already.
- Logs leave out kubeconfigs and tokens, and show commands and their output only with
  `LOG_LEVEL=debug`. The log files are readable by you only.

### Start the Helper

```bash
# Via Homebrew services
brew services start kubedesk-helper

# Or run directly
kubedesk-helper
```

### Stop the Helper

```bash
# Via Homebrew services
brew services stop kubedesk-helper

# Or kill the process
pkill kubedesk-helper
```

## API Endpoints

### Health Check
```bash
GET /health
Response: {"version": "2.2.0", "status": "ok", "apiVersion": 3,
           "features": ["kubectl", "exec-auth", "shell", "exec", "port-forward", "proxy", "helm", "local-only", "app-key"]}
# apiVersion is missing from helpers that listened on every interface (before 2).
```

Every other endpoint needs the app key:

```bash
KEY=$(cat ~/Library/Application\ Support/KubeDesk\ Helper/app-key)
curl -H "Authorization: Bearer $KEY" localhost:47823/shell/list
```

### Execute kubectl Command
```bash
POST /kubectl
Request: {
  "args": ["get", "pods", "-n", "default"],
  "kubeconfig": "...",  # optional
  "context": "minikube" # optional
}
Response: {
  "stdout": "...",
  "stderr": "...",
  "exitCode": 0
}
```

### Execute Exec-Auth Command
```bash
POST /exec-auth
Request: {
  "command": "aws",
  "args": ["eks", "get-token", "--cluster-name", "my-cluster"],
  "env": {"AWS_PROFILE": "default"}
}
Response: {
  "stdout": "...",
  "stderr": "...",
  "exitCode": 0
}
```

### Port-Forwarding

#### Start Port-Forward
```bash
POST /port-forward/start
Request: {
  "namespace": "default",
  "resourceType": "service",
  "resourceName": "my-service",
  "servicePort": "8080",
  "localPort": "8080",
  "kubeconfig": "...",
  "context": "minikube"
}
Response: {
  "sessionId": "uuid",
  "status": "running"
}
```

#### Stop Port-Forward
```bash
DELETE /port-forward/stop/{sessionId}
Response: {"status": "stopped"}
```

#### List Port-Forwards
```bash
GET /port-forward/list
Response: {
  "sessions": [...]
}
```

### Exec Sessions

#### Start Exec Session
```bash
POST /exec/start
Request: {
  "namespace": "default",
  "podName": "my-pod",
  "container": "main",
  "command": ["/bin/sh"],
  "kubeconfig": "...",
  "context": "minikube"
}
Response: {
  "sessionId": "uuid",
  "status": "running"
}
```

#### Send Input to Exec Session
```bash
POST /exec/input/{sessionId}
Request: {"input": "ls -la\n"}
Response: {"status": "ok"}
```

#### Read Output from Exec Session
```bash
GET /exec/output/{sessionId}
Response: {
  "output": "...",
  "timestamp": "...",
  "status": "running"
}
```

#### Stop Exec Session
```bash
DELETE /exec/stop/{sessionId}
Response: {"status": "stopped"}
```

### kubectl Proxy

#### Start Proxy
```bash
POST /proxy/start
Request: {
  "port": 8001,
  "kubeconfig": "...",
  "context": "minikube"
}
Response: {
  "sessionId": "uuid",
  "port": 8001,
  "status": "running"
}
```

#### Stop Proxy
```bash
DELETE /proxy/stop/{sessionId}
Response: {"status": "stopped"}
```

#### List Proxies
```bash
GET /proxy/list
Response: {
  "sessions": [...]
}
```

## Development

### Build

```bash
# Build for current architecture
make build

# Build universal binary
make build-universal

# Clean build artifacts
make clean
```

### Test

```bash
make test
```

### Run Locally

```bash
make run
```

## Requirements

- **macOS**: 11.0+ (Big Sur and later)
- **Go**: 1.21+ (for building)
- **kubectl**: Any version (must be in PATH)


