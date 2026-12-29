package nativemsg

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestFirefoxManifest(t *testing.T) {
	m := NewFirefoxManifest("/Applications/GoVault.app/Contents/MacOS/govault-nm")
	if m.Name != HostName || m.Type != "stdio" || len(m.AllowedExtensions) != 1 || m.AllowedExtensions[0] != FirefoxExtensionID {
		t.Fatalf("manifest %+v", m)
	}
	for goos, want := range map[string]string{
		"darwin": "/Users/a/Library/Application Support/Mozilla/NativeMessagingHosts",
		"linux":  "/Users/a/.mozilla/native-messaging-hosts",
	} {
		if got, err := FirefoxManifestDir(goos, "/Users/a"); err != nil || got != want {
			t.Errorf("%s: %q, %v", goos, got, err)
		}
	}
	if _, err := FirefoxManifestDir("windows", "C:/"); err == nil {
		t.Error("windows: no error, though it needs the registry")
	}
}

func TestRegisterAndUnregisterFirefox(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("Firefox registration is a file only on macOS and Linux")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	exe := filepath.Join(home, "govault-nm")
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := FirefoxRegistered(); got != "" {
		t.Fatalf("registered before: %q", got)
	}
	path, err := RegisterFirefox(exe)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(exe)
	if got := FirefoxRegistered(); got != want {
		t.Fatalf("registered %q, want %q", got, want)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("manifest file %v, %v", info, err)
	}
	if _, err := UnregisterFirefox(); err != nil {
		t.Fatal(err)
	}
	if got := FirefoxRegistered(); got != "" {
		t.Fatalf("registered after removal: %q", got)
	}
	if _, err := UnregisterFirefox(); err != nil {
		t.Fatal("removing twice:", err)
	}
}
