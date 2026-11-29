// Package appkey keeps the key KubeDesk sends with every request, so only programs that can
// read the user's files can use the helper.
//
// Loopback-only listening and the browser checks keep other computers and web pages out, but
// any program on this Mac can still connect to 127.0.0.1: other users' programs, and sandboxed
// apps that may make network connections but can't read the user's files. The key stops
// both. KubeDesk reads it from a folder the user lets it open; programs running as the user
// can read it too, but they can already run kubectl with the user's kubeconfig.
package appkey

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// FolderName is the folder in the user's Application Support (os.UserConfigDir on macOS).
// KubeDesk looks for it by this name: change both together.
const FolderName = "KubeDesk Helper"

// FileName is the key's file in that folder.
const FileName = "app-key"

// keyBytes of randomness, written as hex.
const keyBytes = 32

// Dir is where the key lives: ~/Library/Application Support/KubeDesk Helper on macOS.
func Dir() (string, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(config, FolderName), nil
}

// LoadOrCreate returns the key in dir, creating the folder and a new key when there is none.
// The folder may already exist: KubeDesk creates it when the user allows access before the
// helper is installed. The key stays the same across restarts, so the app reads it once.
func LoadOrCreate(dir string) (string, error) {
	if err := ensurePrivateDir(dir); err != nil {
		return "", err
	}
	path := filepath.Join(dir, FileName)
	key, err := read(path)
	if err == nil {
		return key, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		// Unreadable, not a plain file, or not a key: replace it rather than refuse to start.
		_ = os.Remove(path)
	}
	key, err = newKey()
	if err != nil {
		return "", err
	}
	return key, write(dir, path, key)
}

// Restore puts key back when the folder or file has gone or changed, as when the user
// deleted the folder and KubeDesk created it again. The helper keeps using the key it started
// with, so the app reads that one.
func Restore(dir, key string) error {
	if err := ensurePrivateDir(dir); err != nil {
		return err
	}
	path := filepath.Join(dir, FileName)
	if current, err := read(path); err == nil && current == key {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		_ = os.Remove(path)
	}
	return write(dir, path, key)
}

// Keep calls Restore every interval until stop is closed.
func Keep(dir, key string, interval time.Duration, stop <-chan struct{}) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			if err := Restore(dir, key); err != nil {
				slog.Warn("Could not restore the app key", "folder", dir, "error", err)
			}
		}
	}
}

// Valid reports whether s looks like a key this package wrote.
func Valid(s string) bool {
	if len(s) != keyBytes*2 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// ensurePrivateDir creates dir, or checks the existing one is a real folder owned by this
// user, and makes it readable by the user only.
func ensurePrivateDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a folder", dir)
	}
	if !ownedByMe(info) {
		return fmt.Errorf("%s belongs to another user", dir)
	}
	if info.Mode().Perm() != 0o700 {
		return os.Chmod(dir, 0o700)
	}
	return nil
}

func read(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || !ownedByMe(info) {
		return "", fmt.Errorf("%s is not a key file", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	key := strings.TrimSpace(string(data))
	if !Valid(key) {
		return "", fmt.Errorf("%s does not hold a key", path)
	}
	if info.Mode().Perm() != 0o600 {
		if err := os.Chmod(path, 0o600); err != nil {
			return "", err
		}
	}
	return key, nil
}

func newKey() (string, error) {
	raw := make([]byte, keyBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

// write puts key in a temporary file and renames it into place, so a reader never sees half
// a key.
func write(dir, path, key string) error {
	tmp, err := os.CreateTemp(dir, ".app-key-*") // created 0600
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after the rename
	if _, err := tmp.WriteString(key + "\n"); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func ownedByMe(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return !ok || int(stat.Uid) == os.Getuid()
}
