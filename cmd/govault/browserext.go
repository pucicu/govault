package main

import (
	"os"
	"path/filepath"

	"github.com/txchen/govault/cmd/govault/ui"
	"github.com/txchen/govault/internal/nativemsg"
)

// browserHelperName is the Firefox helper's file beside the app's
// executable (scripts/build-app-local.sh puts it there).
const browserHelperName = "govault-nm"

// firefoxHelper registers the helper the app carries with Firefox.
type firefoxHelper struct{ exe string }

// newFirefoxHelper finds the bundled helper; false if the app has none.
func newFirefoxHelper() (*firefoxHelper, bool) {
	self, err := os.Executable()
	if err != nil {
		return nil, false
	}
	if self, err = filepath.EvalSymlinks(self); err != nil {
		return nil, false
	}
	exe := filepath.Join(filepath.Dir(self), browserHelperName)
	if info, err := os.Stat(exe); err != nil || !info.Mode().IsRegular() {
		return nil, false
	}
	if _, err := nativemsg.FirefoxManifestPath(); err != nil {
		return nil, false
	}
	return &firefoxHelper{exe: exe}, true
}

func (h *firefoxHelper) Registration() ui.BrowserExtensionState {
	got := nativemsg.FirefoxRegistered()
	if got == "" {
		return ui.BrowserExtensionState{}
	}
	if got == h.exe {
		return ui.BrowserExtensionState{On: true}
	}
	return ui.BrowserExtensionState{Other: got}
}

func (h *firefoxHelper) SetRegistered(on bool) error {
	if on {
		_, err := nativemsg.RegisterFirefox(h.exe)
		return err
	}
	if h.Registration().On {
		_, err := nativemsg.UnregisterFirefox()
		return err
	}
	// Another helper is registered (a developer build): leave it.
	return nil
}

// followMovedApp keeps an existing registration of this app's helper
// working after the app was moved or replaced: a registration that names
// a helper that no longer exists is pointed at this one.
func (h *firefoxHelper) followMovedApp() {
	got := nativemsg.FirefoxRegistered()
	if got == "" || got == h.exe || filepath.Base(got) != browserHelperName {
		return
	}
	if _, err := os.Stat(got); err == nil {
		return
	}
	_, _ = nativemsg.RegisterFirefox(h.exe)
}
