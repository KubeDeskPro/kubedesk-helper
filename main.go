package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/kubedeskpro/kubedesk-helper/internal/api"
	"github.com/kubedeskpro/kubedesk-helper/internal/appkey"
	"github.com/kubedeskpro/kubedesk-helper/internal/logging"
	"github.com/kubedeskpro/kubedesk-helper/internal/session"
)

// version is set via ldflags during build: -ldflags "-X main.version=x.y.z"
var version = "dev"

const (
	port = 47823
)

func main() {
	// Setup async structured logging for zero-overhead logging
	logLevel := slog.LevelInfo
	if os.Getenv("LOG_LEVEL") == "debug" {
		logLevel = slog.LevelDebug
	} else if os.Getenv("LOG_LEVEL") == "warn" {
		logLevel = slog.LevelWarn
	}

	// Create async logger with 10000 entry queue
	logger := logging.NewAsyncLogger(os.Stdout, logLevel, 10000)
	slog.SetDefault(logger)

	slog.Info("Starting KubeDesk Helper", "version", version, "port", port, "logLevel", logLevel.String())
	makeLogFilesPrivate()

	// The key KubeDesk must send. Without it nothing but /health works, so don't start.
	keyDir, err := appkey.Dir()
	if err != nil {
		log.Fatalf("No folder for the app key: %v", err)
	}
	key, err := appkey.LoadOrCreate(keyDir)
	if err != nil {
		log.Fatalf("Could not create the app key in %s: %v", keyDir, err)
	}
	slog.Info("App key ready", "folder", keyDir)
	// Put it back if the folder is deleted or the file changes, so the app recovers without a
	// restart.
	stopKeeping := make(chan struct{})
	go appkey.Keep(keyDir, key, 3*time.Second, stopKeeping)

	// Create session manager
	sessionMgr := session.NewManager()

	// Create HTTP server
	server := &http.Server{
		Handler:           api.NewHandler(version, sessionMgr, port, key),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		// No WriteTimeout: it cut off every response after 15s, while /exec may run for minutes
		// and kubectl for 30s. Each handler limits its own command, and a client that goes away
		// cancels it.
		IdleTimeout: 60 * time.Second,
	}

	// Loopback only: other computers on the network can't connect. Both IPv4 and IPv6, so
	// "localhost" connects at once whichever the client tries first.
	listeners, err := listenLoopback(port)
	if err != nil {
		log.Fatalf("Server failed to start: %v", err)
	}
	for _, listener := range listeners {
		go func(l net.Listener) {
			slog.Info("Server listening", "addr", l.Addr().String())
			if err := server.Serve(l); err != nil && err != http.ErrServerClosed {
				log.Fatalf("Server failed: %v", err)
			}
		}(listener)
	}

	// Wait for interrupt signal
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	slog.Info("Shutting down server...")

	// Graceful shutdown
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Stop cleanup goroutines
	close(stopKeeping)
	sessionMgr.Shutdown()

	// Stop all sessions
	sessionMgr.StopAll()

	// Shutdown HTTP server
	if err := server.Shutdown(ctx); err != nil {
		slog.Error("Server forced to shutdown", "error", err)
	}

	slog.Info("Server stopped")

	// Flush async logs before exit
	if asyncLogger, ok := slog.Default().Handler().(*logging.AsyncHandler); ok {
		asyncLogger.Close()
	}
}

// listenLoopback listens on 127.0.0.1 and, when the Mac has it, ::1.
func listenLoopback(port int) ([]net.Listener, error) {
	v4, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return nil, err
	}
	listeners := []net.Listener{v4}
	if v6, err := net.Listen("tcp6", fmt.Sprintf("[::1]:%d", port)); err == nil {
		listeners = append(listeners, v6)
	} else if !errors.Is(err, syscall.EADDRNOTAVAIL) {
		slog.Warn("Not listening on ::1", "error", err)
	}
	return listeners, nil
}

// makeLogFilesPrivate makes the log files only readable by the user. launchd creates them
// (Homebrew's service writes stdout and stderr to var/log) readable by everyone.
func makeLogFilesPrivate() {
	for _, f := range []*os.File{os.Stdout, os.Stderr} {
		if info, err := f.Stat(); err == nil && info.Mode().IsRegular() {
			if err := f.Chmod(0o600); err != nil {
				slog.Warn("Could not make the log file private", "file", f.Name(), "error", err)
			}
		}
	}
}
