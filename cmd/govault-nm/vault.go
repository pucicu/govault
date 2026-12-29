package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/txchen/govault/internal/vaultcore/applink"
	"github.com/txchen/govault/internal/vaultcore/crypto"
	"github.com/txchen/govault/internal/vaultcore/keyring"
	"github.com/txchen/govault/internal/vaultcore/pending"
	"github.com/txchen/govault/internal/vaultcore/state"
	"github.com/txchen/govault/internal/vaultcore/store"
)

var (
	errTouchIDUnavailable = errors.New("Touch ID is unavailable")
	errTouchIDCancelled   = errors.New("Touch ID was cancelled")
	errTouchIDFailed      = errors.New("Touch ID did not recognise you")
	errLocked             = errors.New("the vault is locked")
	errNotEnrolled        = errors.New("Touch ID is not set up for this vault; unlock once with the master password")
	errNoAccount          = errors.New("no vault found; sign in once in the GoVault app")
	errNotFound           = errors.New("no such item for this page")
	errReprompt           = errors.New("this item asks for the master password; copy it in the GoVault app")
	errHidden             = errors.New("the organization hides this item's password")
	errBadField           = errors.New("unknown field")
	errNoSignIn           = errors.New("no saved sign-in; sign in once in the GoVault app")
	errSyncFailed         = errors.New("sync failed")
	errUploadFailed       = errors.New("logins saved in the browser could not be uploaded")
	errSyncSlow           = errors.New("the sync is taking long; it goes on in the background")
)

// appSyncWait is how long the popup's sync waits for the running app.
const appSyncWait = 30 * time.Second

const (
	// keyringService names the host's own login Keychain items. They are
	// apart from the app's, so the app's access list stays as it is.
	keyringService = "GoVault Browser"
	// userKeyPrefix is how state.Service names a saved user key.
	userKeyPrefix = "userkey:"
	idleTimeout   = 15 * time.Minute
	touchIDReason = "unlock GoVault in your browser"
	// appKeychainService is where the GoVault app keeps its sign-in: NSGo
	// names its keychain items after the app's ID.
	appKeychainService = "dev.txchen.govault"
	// syncEvery is how old the vault copy may get before opening the
	// popup syncs it, when the app is not running.
	syncEvery = 5 * time.Minute
)

// keyringSecrets is a store.SecretStore over one service of a keychain:
// the host's own items (the user key for Touch ID), or the app's.
type keyringSecrets struct {
	kr      keyring.Store
	service string
}

var errNoKeychain = errors.New("the login keychain is unavailable")

func (s keyringSecrets) Get(account string) (string, bool, error) {
	if s.kr == nil {
		return "", false, nil
	}
	b, err := s.kr.Get(s.service, account)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return string(b), true, nil
}

func (s keyringSecrets) Set(account, value string) error {
	if s.kr == nil {
		return errNoKeychain
	}
	return s.kr.Set(s.service, account, []byte(value))
}

func (s keyringSecrets) Delete(account string) error {
	if s.kr == nil {
		return nil
	}
	err := s.kr.Delete(s.service, account)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}

// appSignIn exposes only the app's sign-in from its keychain items: the
// refresh token, which the host renews and writes back when the server
// rotates it, and the record of the server it belongs to. It never
// deletes them.
type appSignIn struct{ keyringSecrets }

func (a appSignIn) relevant(key string) bool {
	return strings.HasPrefix(key, "refresh_token:") || strings.HasPrefix(key, "signin:")
}

func (a appSignIn) Get(key string) (string, bool, error) {
	if !a.relevant(key) {
		return "", false, nil
	}
	return a.keyringSecrets.Get(key)
}

func (a appSignIn) Set(key, value string) error {
	if !a.relevant(key) {
		return nil
	}
	return a.keyringSecrets.Set(key, value)
}

func (a appSignIn) Delete(string) error { return nil }

var (
	_ store.SecretStore = keyringSecrets{}
	_ store.SecretStore = appSignIn{}
)

// keyCopy receives a copy of the open vault's user key from
// state.Service.EnableBiometricUnlock.
type keyCopy struct{ raw []byte }

func (k *keyCopy) SetUserKey(_ string, raw []byte)  { k.raw = append([]byte(nil), raw...) }
func (k *keyCopy) CopyUserKey(string) []byte        { return append([]byte(nil), k.raw...) }
func (k *keyCopy) Get(string) (string, bool, error) { return "", false, nil }
func (k *keyCopy) Set(string, string) error         { return nil }
func (k *keyCopy) Delete(string) error              { return nil }

// vault is the host's one unlocked vault, or none.
type vault struct {
	dataDir string
	// kr holds the host's own items; appKR is the keychain with the
	// app's sign-in, nil to never contact the server.
	kr    keyring.Store
	appKR keyring.Store
	auth  func(reason string) error
	now   func() time.Time
	// link is the connection to the running app, nil if not wanted.
	link *applink.Client
	// httpClient is for tests; nil means the default.
	httpClient *http.Client

	mu      sync.Mutex
	svc     *state.Service
	account string
	key     []byte // a copy of the user key while open, to reload
	timer   *time.Timer
	// queue holds the logins saved from the browser for upload;
	// pending is what it held when last read.
	queue   pending.Queue
	pending []pending.Login
	// appUnlocked is the app's last reported state; the host locks when
	// it changes from unlocked to locked.
	appUnlocked bool
	syncing     bool
	syncAgain   bool
	lastSync    time.Time
	lastSyncErr error
	// lastOK is when a sync of the open account last succeeded, here or
	// in the app; synced counts the app's reports of a finished sync.
	lastOK time.Time
	synced int
	// changed, if set, receives a signal when the vault may have been
	// locked or unlocked. It never blocks: one pending signal is enough,
	// because the reader asks for the current state.
	changed chan struct{}
}

// signalLocked reports a possible change of the lock state.
func (v *vault) signalLocked() {
	if v.changed == nil {
		return
	}
	select {
	case v.changed <- struct{}{}:
	default:
	}
}

func (v *vault) secrets() keyringSecrets { return keyringSecrets{v.kr, keyringService} }

func (v *vault) enrolled(account string) bool {
	_, ok, err := v.secrets().Get(userKeyPrefix + account)
	return err == nil && ok
}

func (v *vault) unlocked() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.svc != nil
}

// lock zeroes the key and drops the decrypted vault.
func (v *vault) lock() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.lockLocked()
}

func (v *vault) lockLocked() {
	if v.timer != nil {
		v.timer.Stop()
		v.timer = nil
	}
	if v.svc != nil {
		v.svc.Lock()
		v.svc = nil
		v.signalLocked()
	}
	clear(v.key)
	v.key = nil
	v.account = ""
	v.queue, v.pending = pending.Queue{}, nil
}

// touch restarts the idle timer of an unlocked vault.
func (v *vault) touchLocked() {
	if v.timer != nil {
		v.timer.Stop()
	}
	v.timer = time.AfterFunc(idleTimeout, v.idle)
}

// idle locks after idleTimeout without a request, unless the app is
// unlocked: then the browser follows the app's lock.
func (v *vault) idle() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.appUnlocked && v.svc != nil {
		v.touchLocked()
		return
	}
	v.lockLocked()
}

func (v *vault) newService(account string) (*state.Service, error) {
	cfg := state.ServiceConfig{
		Store:      store.NewFileStore(v.dataDir),
		Secrets:    v.secrets(),
		AccountID:  account,
		DeviceID:   "govault-browser",
		HTTPClient: v.httpClient,
	}
	if v.appKR != nil {
		// The app's sign-in, read only when a sync needs it.
		tokens, err := state.NewSavedSignIn(state.ServiceConfig{
			Store:      store.NewFileStore(v.dataDir),
			Secrets:    appSignIn{keyringSecrets{v.appKR, appKeychainService}},
			AccountID:  account,
			HTTPClient: v.httpClient,
		})
		if err == nil {
			cfg.Tokens = tokens
		}
	}
	return state.NewService(cfg)
}

// unlock opens account's vault: with password, which also saves the user
// key for Touch ID, or else with Touch ID and the saved key.
func (v *vault) unlock(account string, password []byte) error {
	defer clear(password)
	var key []byte
	if len(password) > 0 {
		svc, err := v.newService(account)
		if err != nil {
			return err
		}
		if err := svc.UnlockWithPassword(context.Background(), password); err != nil {
			return err
		}
		var kc keyCopy
		err = svc.EnableBiometricUnlock(&kc)
		svc.Lock()
		if err != nil {
			return err
		}
		key = kc.raw
		if v.kr != nil {
			if err := v.secrets().Set(userKeyPrefix+account, base64.StdEncoding.EncodeToString(key)); err != nil {
				clear(key)
				return err
			}
		}
	} else {
		if !v.enrolled(account) {
			return errNotEnrolled
		}
		if err := v.auth(touchIDReason); err != nil {
			return err
		}
		enc, _, err := v.secrets().Get(userKeyPrefix + account)
		if err != nil {
			return err
		}
		if key, err = base64.StdEncoding.DecodeString(enc); err != nil {
			return err
		}
	}
	defer clear(key)
	if err := v.open(account, key, true); err != nil {
		return err
	}
	// The user unlocked here: the app follows if it runs and is locked.
	v.mu.Lock()
	appLocked := !v.appUnlocked
	v.mu.Unlock()
	if appLocked && v.link != nil {
		v.link.RequestUnlock(account, key)
	}
	v.syncSoon(true)
	return nil
}

// lockAll locks here and, because the user asked for it, the app too.
func (v *vault) lockAll() {
	v.lock()
	if v.link != nil {
		v.link.RequestLock()
	}
}

// open decrypts account's vault copy with key and makes it the open
// vault. touch restarts the idle timer; a reload after a sync does not.
func (v *vault) open(account string, key []byte, touch bool) error {
	k, err := crypto.SymmetricKeyFromBytes(key)
	if err != nil {
		return err
	}
	defer k.Zero()
	svc, err := v.newService(account)
	if err != nil {
		return err
	}
	if err := svc.UnlockWithUserKey(context.Background(), k); err != nil {
		return err
	}
	queue, err := pending.New(v.dataDir, account)
	if err != nil {
		svc.Lock()
		return err
	}
	// A queued login that cannot be read is left for the app to report.
	queued, _ := queue.List(svc)
	v.mu.Lock()
	defer v.mu.Unlock()
	timer := v.timer
	if !touch && v.account == account && timer != nil {
		v.timer = nil // keep it running across the reload
	}
	if v.account != account {
		v.lastOK = time.Time{}
	}
	v.lockLocked()
	v.svc, v.account, v.key = svc, account, append([]byte(nil), key...)
	v.queue, v.pending = queue, queued
	v.signalLocked()
	if !touch && timer != nil {
		v.timer = timer
	} else {
		v.touchLocked()
	}
	return nil
}

// forget removes account's saved user key, turning Touch ID off for it.
func (v *vault) forget(account string) error {
	return v.secrets().Delete(userKeyPrefix + account)
}

// ---- The running app ----

// appState follows the app's lock: its unlock opens the browser's vault
// without Touch ID, and its lock locks it.
func (v *vault) appState(st applink.State) {
	v.mu.Lock()
	was := v.appUnlocked
	v.appUnlocked = st.Unlocked
	open, account := v.svc != nil, v.account
	v.mu.Unlock()
	if st.Unlocked {
		if !open || account != st.Account {
			if err := v.open(st.Account, st.Key, true); err != nil {
				log.Printf("open from app: %v", err)
			}
		}
		return
	}
	if was && open {
		v.lock()
	}
}

// appGone forgets the app's state when it quits; the browser keeps its
// own lock from then on.
func (v *vault) appGone() {
	v.mu.Lock()
	v.appUnlocked = false
	v.mu.Unlock()
}

// appSynced runs when the app reports a finished sync: the copy is read
// again and the sync counts as this account's.
func (v *vault) appSynced() {
	v.reload()
	v.mu.Lock()
	v.lastOK = v.now()
	v.synced++
	v.mu.Unlock()
}

// reload reads the vault copy again after the app wrote a new one.
func (v *vault) reload() {
	v.mu.Lock()
	account, key := v.account, append([]byte(nil), v.key...)
	v.mu.Unlock()
	defer clear(key)
	if account == "" {
		return
	}
	if err := v.open(account, key, false); err != nil {
		log.Printf("reload: %v", err)
	}
}

// ---- Syncing ----

// syncSoon brings the vault copy up to date in the background: through
// the app when it runs, else with the app's sign-in, uploading the queued
// logins too. Without force it does nothing if the copy is recent.
func (v *vault) syncSoon(force bool) {
	v.mu.Lock()
	if v.svc == nil || (!force && v.now().Sub(v.lastSync) < syncEvery) {
		v.mu.Unlock()
		return
	}
	if v.syncing {
		// A save during a sync: run once more afterwards, so its login
		// is uploaded now and not with the next sync.
		v.syncAgain = v.syncAgain || force
		v.mu.Unlock()
		return
	}
	v.syncing = true
	v.mu.Unlock()
	go func() {
		for {
			v.mu.Lock()
			svc := v.svc
			v.mu.Unlock()
			var err error
			byApp := false
			if svc != nil {
				byApp, err = v.syncOnce(svc)
			}
			v.mu.Lock()
			v.lastSync, v.lastSyncErr = v.now(), err
			if err == nil && svc != nil && !byApp {
				v.lastOK = v.lastSync
			}
			if !v.syncAgain || v.svc == nil {
				v.syncing, v.syncAgain = false, false
				v.mu.Unlock()
				return
			}
			v.syncAgain = false
			v.mu.Unlock()
		}
	}()
}

// syncOnce syncs through the app if it runs (true), else here.
func (v *vault) syncOnce(svc *state.Service) (bool, error) {
	if v.link != nil && v.link.RequestSync() {
		// The app syncs and uploads; its "synced" reloads the copy.
		return true, nil
	}
	if v.appKR == nil {
		return false, errNoSignIn
	}
	return false, v.syncWith(svc)
}

// syncNow syncs at once, for the popup's button. With the app running it
// asks the app and returns "app" without waiting: the app reports back
// only when the vault changed. Otherwise it syncs here and returns
// "helper" with the result.
func (v *vault) syncNow(wait time.Duration) (string, error) {
	if !v.unlocked() {
		return "", errLocked
	}
	if v.link != nil {
		v.mu.Lock()
		seen := v.synced
		v.mu.Unlock()
		if v.link.RequestSync() {
			// Wait for the app's report, so the popup shows the result.
			deadline := time.Now().Add(appSyncWait)
			for time.Now().Before(deadline) {
				v.mu.Lock()
				done := v.synced != seen
				v.mu.Unlock()
				if done {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			return "app", nil
		}
	}
	start := v.now()
	v.syncSoon(true)
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		v.mu.Lock()
		done, err := !v.syncing && !v.lastSync.Before(start), v.lastSyncErr
		v.mu.Unlock()
		if done {
			return "helper", err
		}
		time.Sleep(50 * time.Millisecond)
	}
	return "helper", errSyncSlow
}

// syncing reports whether a sync runs, for tests.
func (v *vault) busy() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.syncing
}

func (v *vault) syncWith(svc *state.Service) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := svc.SyncNow(ctx); err != nil {
		log.Printf("sync: %v", err)
		return fmt.Errorf("%w: %v", errSyncFailed, err)
	}
	_, upErr := pending.Upload(ctx, v.dataDir, svc)
	if upErr != nil {
		log.Printf("upload: %v", upErr)
		upErr = fmt.Errorf("%w: %v", errUploadFailed, upErr)
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.svc == svc {
		v.pending, _ = v.queue.List(svc)
	}
	return upErr
}
