package ui

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/txchen/govault/internal/vaultcore/state"
)

func TestBrowserUnlocksAndLocksTheApp(t *testing.T) {
	svc := newMockVaultService(state.StatusLocked)
	app, m, _ := startSecurityApp(t, svc, PlatformHooks{})
	const account = "A"
	app.Post(func() { m.UpdatePrefs(func(p UserPrefs) UserPrefs { p.AccountID = account; return p }) })
	app.Settle()

	// Another account's key is ignored.
	app.Post(func() { m.UnlockFromBrowser("someone-else", bytes.Repeat([]byte{1}, 64)) })
	app.Settle()
	if m.LockState.Get() != state.StatusLocked {
		t.Fatal("unlocked with another account's key")
	}

	raw := bytes.Repeat([]byte{1}, 64)
	app.Post(func() { m.UnlockFromBrowser(account, raw) })
	app.WaitUntil(2*time.Second, func() bool { return m.LockState.Get() == state.StatusUnlocked })
	if !bytes.Equal(raw, make([]byte, 64)) {
		t.Fatal("the key was not cleared")
	}

	app.Post(m.LockFromBrowser)
	app.WaitUntil(2*time.Second, func() bool { return m.LockState.Get() == state.StatusLocked })
}

func TestBrowserKeyThatDoesNotFitKeepsTheAppLocked(t *testing.T) {
	svc := newMockVaultService(state.StatusLocked)
	svc.mu.Lock()
	svc.userKeyErr = errors.New("decrypt failed")
	svc.mu.Unlock()
	app, m, _ := startSecurityApp(t, svc, PlatformHooks{})
	app.Post(func() {
		m.UpdatePrefs(func(p UserPrefs) UserPrefs { p.AccountID = "A"; return p })
		m.UnlockFromBrowser("A", bytes.Repeat([]byte{1}, 64))
	})
	app.WaitUntil(2*time.Second, func() bool { return !m.LockBusy.Get() })
	app.Settle()
	if m.LockState.Get() != state.StatusLocked || m.LockError.Get() != "" {
		t.Fatalf("state %v, error %q", m.LockState.Get(), m.LockError.Get())
	}
}
