package ui

import (
	"context"

	"github.com/nsgo-dev/nsgo/ui"

	"github.com/txchen/govault/cmd/govault/locales"
	"github.com/txchen/govault/internal/vaultcore/state"
)

// uploadBrowserLogins saves the logins the Firefox extension queued while
// the app was closed. It runs after each successful sync, so the server
// is reachable and the vault is current; a login that fails stays queued
// for the next sync.
func (m *AppModel) uploadBrowserLogins() {
	upload := m.Hooks.UploadBrowserLogins
	if upload == nil || m.uploadingBrowserLogins || m.LockState.Get() != state.StatusUnlocked || m.LocalOnly.Get() || !m.writesAllowed() {
		return
	}
	gen := m.LockGeneration()
	ctx, cancel, err := m.Core.SessionContext(context.Background())
	if err != nil {
		return
	}
	m.uploadingBrowserLogins = true
	go func() {
		defer cancel()
		n, err := upload(ctx)
		m.Scope.Post(func() {
			m.uploadingBrowserLogins = false
			if !m.StillUnlocked(gen) {
				return
			}
			if n > 0 {
				m.RefreshVaultData()
				m.ShowToast(ui.ToastSuccess, locales.BrowserLoginsSaved(m.Scope, n), locales.BrowserLoginsSavedDetail(m.Scope))
			}
			if err != nil {
				m.ShowToast(ui.ToastWarning, locales.BrowserLoginsFailed(m.Scope), m.errorText(err))
			}
		})
	}()
}
