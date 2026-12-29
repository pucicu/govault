package main

import (
	"log"
	"net"

	"github.com/txchen/govault/internal/vaultcore/applink"
	"github.com/txchen/govault/internal/vaultcore/codesign"
	"github.com/txchen/govault/internal/vaultcore/state"
	"github.com/txchen/govault/internal/vaultcore/store"
)

// browserHelperID is the code-signing identifier of govault-nm, the
// Firefox extension's helper (scripts/build-nm.sh).
const browserHelperID = "dev.govault.browser"

// startBrowserLink lets the Firefox helper share this app's unlock: it
// receives the vault key while the app is unlocked and locks with it.
// Only a helper signed with this app's own certificate is let in, so an
// ad-hoc or unsigned build offers nothing.
func (s *DesktopShell) startBrowserLink() {
	leaf, err := codesign.SelfLeaf()
	if err != nil {
		return
	}
	req, err := codesign.SameSignerRequirement(browserHelperID, leaf)
	if err != nil {
		return
	}
	srv := &applink.Server{
		Path: applink.DefaultPath(s.dataDir),
		Verify: func(conn *net.UnixConn) error {
			token, err := codesign.PeerAuditToken(conn)
			if err != nil {
				return err
			}
			return codesign.CheckAuditToken(token, req)
		},
		Current: s.browserLinkState,
		Sync: func() {
			s.scope.Post(func() {
				if s.model != nil {
					s.model.SyncNow(true)
				}
			})
		},
		// The user locked or unlocked in Firefox; the app follows. The
		// model only accepts a key that opens this account's vault.
		Lock: func() {
			s.scope.Post(func() {
				if s.model != nil {
					s.model.LockFromBrowser()
				}
			})
		},
		Unlock: func(account string, key []byte) {
			key = append([]byte(nil), key...)
			s.scope.Post(func() {
				if s.model != nil {
					s.model.UnlockFromBrowser(account, key)
				} else {
					clear(key)
				}
			})
		},
	}
	if err := srv.Listen(); err != nil {
		log.Printf("browser link: %v", err)
		return
	}
	s.browserLink = srv
	s.scope.Cleanup(srv.Close)
}

func (s *DesktopShell) browserLinkState() applink.State {
	svc := s.service
	if svc == nil {
		return applink.State{}
	}
	account := svc.Account().ID
	if svc.Status() != state.StatusUnlocked {
		return applink.State{Account: account}
	}
	var keys keyCopy
	if err := svc.EnableBiometricUnlock(&keys); err != nil || len(keys.raw) == 0 {
		return applink.State{Account: account}
	}
	return applink.State{Unlocked: true, Account: keys.account, Key: keys.raw}
}

func (s *DesktopShell) notifyBrowserState() {
	if l := s.browserLink; l != nil {
		go l.NotifyState()
	}
}

func (s *DesktopShell) notifyBrowserSynced() {
	if l := s.browserLink; l != nil {
		go l.NotifySynced()
	}
}

// keyCopy receives a copy of the open vault's user key from
// state.Service.EnableBiometricUnlock, which hands it to a
// store.SessionUserKeys instead of saving it.
type keyCopy struct {
	account string
	raw     []byte
}

func (k *keyCopy) SetUserKey(account string, raw []byte) {
	k.account, k.raw = account, append([]byte(nil), raw...)
}
func (k *keyCopy) CopyUserKey(string) []byte        { return append([]byte(nil), k.raw...) }
func (k *keyCopy) Get(string) (string, bool, error) { return "", false, nil }
func (k *keyCopy) Set(string, string) error         { return nil }
func (k *keyCopy) Delete(string) error              { return nil }

var (
	_ store.SecretStore     = (*keyCopy)(nil)
	_ store.SessionUserKeys = (*keyCopy)(nil)
)
