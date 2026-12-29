// Command govault-nm is GoVault's native messaging host for the browser
// extension. The browser starts it and talks to it over stdin and stdout;
// see docs/browser-extension.md.
//
//	govault-nm install-firefox    register the host with Firefox for this user
//	govault-nm uninstall-firefox  remove that registration
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/txchen/govault/internal/vaultcore/applink"
	"github.com/txchen/govault/internal/vaultcore/keyring"
)

// version is the protocol version the host speaks.
const version = 1

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "install-firefox", "uninstall-firefox":
			if err := manageFirefox(os.Args[1] == "install-firefox"); err != nil {
				fmt.Fprintln(os.Stderr, "govault-nm:", err)
				os.Exit(1)
			}
			return
		case "-h", "--help", "help":
			fmt.Println("usage: govault-nm [install-firefox | uninstall-firefox]")
			fmt.Println("Firefox starts govault-nm itself; it is not meant to be run by hand.")
			return
		}
	}
	// stdout carries the protocol, so logs go to stderr, which Firefox
	// shows in its browser console.
	log.SetOutput(os.Stderr)
	log.SetPrefix("govault-nm: ")
	dir := dataDir()
	kr, err := keyring.System()
	if err != nil {
		// Without a keychain the host still opens vaults with the master
		// password; it just cannot offer Touch ID.
		log.Print(err)
		kr = nil
	}
	v := &vault{dataDir: dir, kr: kr, appKR: kr, auth: authenticate, now: time.Now, changed: make(chan struct{}, 1)}
	// Share the running app's unlock (it checks this program's signature
	// before it answers) and hear when it synced.
	v.link = &applink.Client{Path: applink.DefaultPath(dir), OnState: v.appState, OnSynced: v.appSynced, OnDisconnect: v.appGone}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go v.link.Run(ctx)
	go exitWhenReplaced()
	h := &host{dataDir: dir, vault: v}
	defer h.vault.lock()
	if err := h.serve(os.Stdin, os.Stdout); err != nil && err != io.EOF {
		log.Print(err)
		os.Exit(1)
	}
}

// dataDir is the GoVault app's data directory, which holds the encrypted
// vault snapshots. GOVAULT_DATA_DIR overrides it, for tests and for builds
// with another bundle ID.
func dataDir() string {
	if dir := os.Getenv("GOVAULT_DATA_DIR"); dir != "" {
		return dir
	}
	base, err := os.UserConfigDir()
	if err != nil {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, ".govault")
	}
	return filepath.Join(base, "dev.txchen.govault")
}

// exitWhenReplaced ends the host once its program file has been replaced,
// as by an update. macOS then no longer considers the running process
// validly signed, so the app would refuse it the shared unlock. Firefox
// notices the exit, and the extension starts the new program.
func exitWhenReplaced() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return
	}
	start, err := os.Stat(exe)
	if err != nil {
		return
	}
	for range time.Tick(5 * time.Second) {
		now, err := os.Stat(exe)
		if err == nil && os.SameFile(start, now) && now.ModTime().Equal(start.ModTime()) {
			continue
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		log.Print("program file replaced; exiting")
		os.Exit(0)
	}
}
