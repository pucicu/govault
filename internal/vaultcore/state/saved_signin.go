package state

import (
	"context"
	"sync"
)

// SavedSignIn is a TokenSource that renews access tokens with the refresh
// token another Service saved for an account, such as the GoVault app's
// for the browser helper. It reads the saved token only when a request
// needs one, so a Service using it unlocks without touching the secret
// store, and saves a token the server rotates back where it found it.
//
// Two programs renewing the same token at once can invalidate each
// other's on a server that rotates refresh tokens; the caller uses this
// only while the program that signed in is not running.
type SavedSignIn struct {
	s *Service

	mu     sync.Mutex
	access string
}

// NewSavedSignIn reads the account's sign-in from cfg.Secrets and its
// server from the snapshot in cfg.Store; cfg.AccountID is required.
func NewSavedSignIn(cfg ServiceConfig) (*SavedSignIn, error) {
	cfg.Tokens = nil
	s, err := NewService(cfg)
	if err != nil {
		return nil, err
	}
	if cfg.AccountID == "" || cfg.Secrets == nil {
		return nil, ErrLoggedOut
	}
	return &SavedSignIn{s: s}, nil
}

// AccessToken returns a valid access token other than stale.
func (t *SavedSignIn) AccessToken(ctx context.Context, stale string) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.access != "" && t.access != stale {
		return t.access, nil
	}
	snap, err := t.s.loadCurrentSnapshot()
	if err != nil {
		return "", err
	}
	refresh, err := t.s.loadRefreshToken(snap.AccountID, snap.ServerURL)
	if err != nil {
		return "", err
	}
	client, err := t.s.newAPIClient(snap.ServerURL)
	if err != nil {
		return "", err
	}
	resp, err := client.RefreshToken(ctx, refresh)
	if err != nil {
		return "", err
	}
	if resp.RefreshToken != "" && resp.RefreshToken != refresh {
		if err := t.s.saveRefreshToken(snap.AccountID, snap.ServerURL, resp.RefreshToken); err != nil {
			return "", err
		}
	}
	t.access = resp.AccessToken
	return t.access, nil
}
