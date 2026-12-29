package nativemsg

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/txchen/govault/internal/vaultcore/privatefile"
)

const (
	// HostName is the name the extension passes to connectNative.
	HostName = "dev.govault.browser"
	// FirefoxExtensionID is the add-on ID in extension/firefox/manifest.json.
	FirefoxExtensionID = "govault-browser@pucicu.github.io"
)

// FirefoxManifest is Firefox's registration of a native messaging host.
type FirefoxManifest struct {
	Name              string   `json:"name"`
	Description       string   `json:"description"`
	Path              string   `json:"path"`
	Type              string   `json:"type"`
	AllowedExtensions []string `json:"allowed_extensions"`
}

// NewFirefoxManifest registers the host program at exe.
func NewFirefoxManifest(exe string) FirefoxManifest {
	return FirefoxManifest{
		Name:              HostName,
		Description:       "GoVault browser extension host",
		Path:              exe,
		Type:              "stdio",
		AllowedExtensions: []string{FirefoxExtensionID},
	}
}

// FirefoxManifestDir is where Firefox looks for a user's native messaging
// hosts on macOS and Linux. Windows registers hosts in the registry, which
// comes later (roadmap 5.1).
func FirefoxManifestDir(goos, home string) (string, error) {
	switch goos {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Mozilla", "NativeMessagingHosts"), nil
	case "linux":
		return filepath.Join(home, ".mozilla", "native-messaging-hosts"), nil
	}
	return "", fmt.Errorf("registering with Firefox is not supported on %s yet", goos)
}

// FirefoxManifestPath is this user's registration file of the host.
func FirefoxManifestPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir, err := FirefoxManifestDir(runtime.GOOS, home)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, HostName+".json"), nil
}

// RegisterFirefox registers the host program at exe for this user.
func RegisterFirefox(exe string) (string, error) {
	path, err := FirefoxManifestPath()
	if err != nil {
		return "", err
	}
	// Firefox runs the path as given; resolve links so that the Keychain
	// sees the same program each time.
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return "", err
	}
	buf, err := json.MarshalIndent(NewFirefoxManifest(exe), "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	return path, privatefile.WriteFile(path, append(buf, '\n'))
}

// UnregisterFirefox removes this user's registration of the host.
func UnregisterFirefox() (string, error) {
	path, err := FirefoxManifestPath()
	if err != nil {
		return "", err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return path, nil
}

// FirefoxRegistered returns the program the registration names, or "" if
// there is none or it cannot be read.
func FirefoxRegistered() string {
	path, err := FirefoxManifestPath()
	if err != nil {
		return ""
	}
	buf, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var m FirefoxManifest
	if json.Unmarshal(buf, &m) != nil || m.Name != HostName {
		return ""
	}
	return m.Path
}
