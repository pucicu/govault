package ui

import (
	"context"

	"github.com/txchen/govault/internal/vaultcore/crypto"
	"github.com/txchen/govault/internal/vaultcore/state"
)

// UnlockFromBrowser opens the vault with the user key that the Firefox
// helper sent after the user unlocked there (Touch ID or master
// password). The helper's signature was checked when it connected; the
// key must also open this account's vault copy, or the unlock fails like
// any other. Nothing happens unless the app is locked and idle on that
// account. It takes ownership of raw and clears it.
func (m *AppModel) UnlockFromBrowser(accountID string, raw []byte) {
	defer crypto.ZeroBytes(raw)
	if m.LockState.Get() != state.StatusLocked || m.LockBusy.Get() || m.pendingBiometric != nil ||
		accountID == "" || accountID != m.Prefs.Get().AccountID {
		return
	}
	key, err := crypto.SymmetricKeyFromBytes(raw)
	if err != nil {
		return
	}
	m.LockBusy.Set(true)
	m.LockError.Set("")
	gen := m.LockGeneration()
	ctx := state.WithAuthAttempt(context.Background(), m.Core.AuthAttempt())
	go func() {
		defer key.Zero()
		err := m.Core.UnlockWithUserKey(ctx, key)
		m.Scope.Post(func() {
			if gen != m.LockGeneration() || accountID != m.Prefs.Get().AccountID {
				return
			}
			if err != nil {
				// A key that does not fit is not the user's mistake;
				// the lock screen stays as it was.
				m.LockBusy.Set(false)
				return
			}
			m.LockBusy.Set(false)
			m.finishUnlock()
		})
	}()
}

// LockFromBrowser locks the app because the user locked in Firefox.
func (m *AppModel) LockFromBrowser() {
	if m.LockState.Get() != state.StatusUnlocked {
		return
	}
	m.Lock()
	m.clearAuthInputs()
}
