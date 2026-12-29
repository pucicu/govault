package ui

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/txchen/govault/internal/vaultcore/state"
)

func TestSyncUploadsBrowserLogins(t *testing.T) {
	for _, tc := range []struct {
		name  string
		n     int
		err   error
		toast string
	}{
		{"saved", 2, nil, "text:Saved 2 logins from Firefox"},
		{"failed", 0, errors.New("boom"), "text:Some logins from Firefox could not be saved yet"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			svc := newMockVaultService(state.StatusUnlocked)
			app, m, _ := startSecurityApp(t, svc, PlatformHooks{
				UploadBrowserLogins: func(context.Context) (int, error) {
					calls.Add(1)
					return tc.n, tc.err
				},
			})
			app.Post(func() { m.SyncNow(true) })
			app.WaitUntil(2*time.Second, func() bool { return app.Exists(tc.toast) })
			if calls.Load() != 1 {
				t.Fatalf("upload calls = %d", calls.Load())
			}
		})
	}
}

func TestNoBrowserUploadWithoutSync(t *testing.T) {
	var calls atomic.Int32
	svc := newMockVaultService(state.StatusUnlocked)
	svc.mu.Lock()
	svc.syncErrs = []error{errors.New("offline")}
	svc.mu.Unlock()
	app, m, _ := startSecurityApp(t, svc, PlatformHooks{
		UploadBrowserLogins: func(context.Context) (int, error) { calls.Add(1); return 0, nil },
	})
	app.Post(func() { m.SyncNow(true) })
	app.WaitUntil(2*time.Second, func() bool { return m.SyncState.Get() == SyncOffline })
	app.Settle()
	if calls.Load() != 0 {
		t.Fatal("uploaded after a failed sync")
	}
}

func TestEverySyncIsReported(t *testing.T) {
	var reports atomic.Int32
	svc := newMockVaultService(state.StatusUnlocked)
	app, m, _ := startSecurityApp(t, svc, PlatformHooks{Synced: func() { reports.Add(1) }})
	app.Post(func() { m.SyncNow(true) })
	app.WaitUntil(2*time.Second, func() bool { return reports.Load() == 1 })
}
