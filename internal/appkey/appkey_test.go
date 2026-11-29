package appkey

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCreatesAPrivateFolderAndKey(t *testing.T) {
	dir := filepath.Join(t.TempDir(), FolderName)
	key, err := LoadOrCreate(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !Valid(key) {
		t.Fatalf("key %q is not valid", key)
	}
	assertMode(t, dir, 0o700)
	assertMode(t, filepath.Join(dir, FileName), 0o600)
}

func TestKeepsTheKeyAcrossRestarts(t *testing.T) {
	dir := filepath.Join(t.TempDir(), FolderName)
	first, err := LoadOrCreate(dir)
	if err != nil {
		t.Fatal(err)
	}
	second, err := LoadOrCreate(dir)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Error("the key changed on restart: the app would have to read it again")
	}
}

func TestUsesAFolderTheAppCreated(t *testing.T) {
	// KubeDesk creates the folder (readable by others, as a Save dialog may) before the
	// helper is installed.
	dir := filepath.Join(t.TempDir(), FolderName)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOrCreate(dir); err != nil {
		t.Fatal(err)
	}
	assertMode(t, dir, 0o700)
}

func TestReplacesSomethingThatIsNotAKey(t *testing.T) {
	dir := filepath.Join(t.TempDir(), FolderName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, FileName)
	if err := os.WriteFile(path, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	key, err := LoadOrCreate(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !Valid(key) {
		t.Fatalf("key %q", key)
	}
	assertMode(t, path, 0o600)
}

func TestRefusesASymlinkInsteadOfTheKey(t *testing.T) {
	// A link could point the helper at a file another program controls.
	dir := filepath.Join(t.TempDir(), FolderName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "elsewhere")
	known := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	if err := os.WriteFile(target, []byte(known), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, FileName)); err != nil {
		t.Fatal(err)
	}
	key, err := LoadOrCreate(dir)
	if err != nil {
		t.Fatal(err)
	}
	if key == known {
		t.Error("used the key behind the link")
	}
	if info, err := os.Lstat(filepath.Join(dir, FileName)); err != nil || !info.Mode().IsRegular() {
		t.Error("the link was not replaced with a key file")
	}
}

func TestRefusesAFileInPlaceOfTheFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), FolderName)
	if err := os.WriteFile(dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOrCreate(dir); err == nil {
		t.Error("accepted a file as the folder")
	}
}

func TestValid(t *testing.T) {
	for s, want := range map[string]bool{
		"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef": true,
		"0123456789abcdef": false,
		"zz23456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef": false,
		"": false,
	} {
		if got := Valid(s); got != want {
			t.Errorf("Valid(%q) = %v", s, got)
		}
	}
}

func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Errorf("%s: mode %o, want %o", filepath.Base(path), got, want)
	}
}

func TestRestorePutsTheSameKeyBack(t *testing.T) {
	// The user deleted the folder; KubeDesk created it again, empty.
	dir := filepath.Join(t.TempDir(), FolderName)
	key, err := LoadOrCreate(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Restore(dir, key); err != nil {
		t.Fatal(err)
	}
	again, err := LoadOrCreate(dir)
	if err != nil {
		t.Fatal(err)
	}
	if again != key {
		t.Error("restored a different key")
	}
	assertMode(t, dir, 0o700)
	assertMode(t, filepath.Join(dir, FileName), 0o600)
}

func TestRestoreReplacesAChangedKey(t *testing.T) {
	dir := filepath.Join(t.TempDir(), FolderName)
	key, err := LoadOrCreate(dir)
	if err != nil {
		t.Fatal(err)
	}
	other := "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(other), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Restore(dir, key); err != nil {
		t.Fatal(err)
	}
	if got, _ := LoadOrCreate(dir); got != key {
		t.Error("kept the changed key")
	}
}

func TestKeepRestoresUntilStopped(t *testing.T) {
	dir := filepath.Join(t.TempDir(), FolderName)
	key, err := LoadOrCreate(dir)
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { Keep(dir, key, 10*time.Millisecond, stop); close(done) }()
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if data, err := os.ReadFile(filepath.Join(dir, FileName)); err == nil && strings.TrimSpace(string(data)) == key {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the key was not restored")
		}
		time.Sleep(10 * time.Millisecond)
	}
	close(stop)
	<-done
}
