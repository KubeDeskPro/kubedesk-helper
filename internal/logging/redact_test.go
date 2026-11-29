package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

func logLine(t *testing.T, level slog.Level, build func(*slog.Logger)) map[string]any {
	t.Helper()
	var buf bytes.Buffer
	logger := slog.New(NewRedactingHandler(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: level})))
	build(logger)
	var entry map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &entry); err != nil {
		t.Fatalf("not one JSON line: %q", buf.String())
	}
	return entry
}

func TestKubeconfigIsNeverLogged(t *testing.T) {
	kubeconfig := "users:\n- name: admin\n  user:\n    token: abc123"
	for _, level := range []slog.Level{slog.LevelDebug, slog.LevelError} {
		entry := logLine(t, level, func(l *slog.Logger) {
			l.Log(context.Background(), level, "validation failed", "kubeconfig", kubeconfig, "authToken", "abc123", "context", "prod")
		})
		if entry["kubeconfig"] != redacted || entry["authToken"] != redacted {
			t.Errorf("level %v: secrets logged: %v", level, entry)
		}
		if entry["context"] != "prod" {
			t.Errorf("level %v: context should be kept: %v", level, entry)
		}
	}
}

func TestCommandsOnlyAtDebugLevel(t *testing.T) {
	info := logLine(t, slog.LevelInfo, func(l *slog.Logger) {
		l.Info("Starting shell session", "sessionId", "s1", "command", "kubectl create secret generic x --from-literal=p=hunter2")
	})
	if info["command"] != hidden || info["sessionId"] != "s1" {
		t.Errorf("info: %v", info)
	}
	debug := logLine(t, slog.LevelDebug, func(l *slog.Logger) {
		l.Debug("Executing kubectl", "args", []string{"get", "pods"})
	})
	if debug["args"] == hidden {
		t.Errorf("debug should show args: %v", debug)
	}
}

func TestGroupsAndWithAttrsAreRedacted(t *testing.T) {
	entry := logLine(t, slog.LevelInfo, func(l *slog.Logger) {
		l.With("kubeconfig", "secret-content").Info("request", slog.Group("req", "command", "rm -rf /", "path", "/kubectl"))
	})
	raw, _ := json.Marshal(entry)
	for _, leaked := range []string{"secret-content", "rm -rf"} {
		if strings.Contains(string(raw), leaked) {
			t.Errorf("leaked %q: %s", leaked, raw)
		}
	}
	if group, ok := entry["req"].(map[string]any); !ok || group["path"] != "/kubectl" {
		t.Errorf("group members that aren't secret are kept: %s", raw)
	}
}
