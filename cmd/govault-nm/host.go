package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/txchen/govault/internal/nativemsg"
	"github.com/txchen/govault/internal/vaultcore/crypto"
	"github.com/txchen/govault/internal/vaultcore/state"
	"github.com/txchen/govault/internal/vaultcore/store"
)

// request is one message from the extension. ID is echoed in the
// response so the extension can match them.
type request struct {
	ID       json.RawMessage `json:"id"`
	Type     string          `json:"type"`
	Account  string          `json:"account,omitempty"`
	Password string          `json:"password,omitempty"`
	URL      string          `json:"url,omitempty"`
	Item     string          `json:"item,omitempty"`
	Field    string          `json:"field,omitempty"`
	Query    string          `json:"query,omitempty"`
	AnyPage  bool            `json:"anyPage,omitempty"`
	Category string          `json:"category,omitempty"`
	// Username and Password of a "check" or "save" are the credentials
	// the page sent; Password of an "unlock" is the master password.
	Username string           `json:"username,omitempty"`
	Options  *generateOptions `json:"options,omitempty"`
}

type response struct {
	ID json.RawMessage `json:"id,omitempty"`
	// Event names a message the host sends on its own, without an ID:
	// "state" when the vault was locked or unlocked.
	Event  string     `json:"event,omitempty"`
	Result any        `json:"result,omitempty"`
	Error  *hostError `json:"error,omitempty"`
}

type hostError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// syncWait is how long the "sync" request waits for a sync it runs itself.
const syncWait = 70 * time.Second

type host struct {
	dataDir string
	vault   *vault
	// wmu keeps responses and events from interleaving on the output.
	wmu sync.Mutex
}

func (h *host) write(w io.Writer, msg response) error {
	h.wmu.Lock()
	defer h.wmu.Unlock()
	return nativemsg.Write(w, msg)
}

// events tells the extension about every change of the lock state, also
// those it did not ask for (the app locked, the idle timer ran out), so
// that its toolbar icon shows the state.
func (h *host) events(w io.Writer, changed <-chan struct{}, done <-chan struct{}) {
	last := false
	for {
		select {
		case <-done:
			return
		case <-changed:
		}
		now := h.vault.unlocked()
		if now == last {
			continue
		}
		last = now
		_ = h.write(w, response{Event: "state", Result: map[string]any{"locked": !now}})
	}
}

// serve answers requests from r on w, one at a time, until r ends.
func (h *host) serve(r io.Reader, w io.Writer) error {
	done := make(chan struct{})
	defer close(done)
	if h.vault.changed != nil {
		go h.events(w, h.vault.changed, done)
	}
	for {
		var req request
		err := nativemsg.Read(r, &req)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			// After a bad frame the stream cannot be trusted to be in
			// step; answer once and stop.
			_ = h.write(w, response{Error: &hostError{Code: "bad_request", Message: err.Error()}})
			return err
		}
		if err := h.write(w, h.handle(req)); err != nil {
			return err
		}
	}
}

func (h *host) handle(req request) response {
	resp := response{ID: req.ID}
	switch req.Type {
	case "ping":
		resp.Result = map[string]any{"version": version}
	case "status":
		// The popup opened: a good moment to bring the copy up to date.
		h.vault.syncSoon(false)
		resp.Result = h.status()
	case "unlock":
		account := req.Account
		if account == "" {
			if list := h.accounts(); len(list) > 0 {
				account = list[0].ID
			}
		}
		if account == "" {
			resp.Error = errorOf(errNoAccount)
			break
		}
		if err := h.vault.unlock(account, []byte(req.Password)); err != nil {
			resp.Error = errorOf(err)
			break
		}
		resp.Result = h.status()
	case "sync":
		via, err := h.vault.syncNow(syncWait)
		if err != nil {
			resp.Error = errorOf(err)
			break
		}
		st := h.status()
		st["via"] = via
		resp.Result = st
	case "lock":
		h.vault.lockAll()
		resp.Result = h.status()
	case "forget":
		h.vault.lock()
		if err := h.vault.forget(req.Account); err != nil {
			resp.Error = errorOf(err)
			break
		}
		resp.Result = h.status()
	case "items":
		items, err := h.vault.items(req.URL)
		if err != nil {
			resp.Error = errorOf(err)
			break
		}
		resp.Result = map[string]any{"items": items}
	case "search":
		items, err := h.vault.search(req.Query)
		if err != nil {
			resp.Error = errorOf(err)
			break
		}
		resp.Result = map[string]any{"items": items}
	case "overview":
		resp.Result, resp.Error = result(h.vault.overview())
	case "browse":
		items, err := h.vault.browse(req.Category)
		resp.Result, resp.Error = result(map[string]any{"items": items}, err)
	case "detail":
		resp.Result, resp.Error = result(h.vault.detail(req.Item))
	case "formValues":
		resp.Result, resp.Error = result(h.vault.formValuesOf(req.Item))
	case "check":
		resp.Result, resp.Error = result(h.vault.check(req.URL, req.Username, req.Password))
	case "save":
		id, err := h.vault.save(req.URL, req.Username, req.Password, req.Item)
		if err == nil {
			h.vault.syncSoon(true)
		}
		resp.Result, resp.Error = result(map[string]any{"item": id}, err)
	case "generate":
		var o generateOptions
		if req.Options != nil {
			o = *req.Options
		}
		pw, err := generate(o)
		resp.Result, resp.Error = result(map[string]any{"value": pw}, err)
	case "secret":
		value, err := h.vault.secret(req.Item, req.URL, req.Field, req.AnyPage)
		if err != nil {
			resp.Error = errorOf(err)
			break
		}
		resp.Result = map[string]any{"value": value}
	default:
		resp.Error = &hostError{Code: "unknown_type", Message: "unknown request type " + quote(req.Type)}
	}
	return resp
}

// result pairs a value with its error for a response: one or the other.
func result[T any](v T, err error) (any, *hostError) {
	if err != nil {
		return nil, errorOf(err)
	}
	return v, nil
}

// status reports the saved vaults, which of them Touch ID can open, and
// the one that is unlocked, if any.
func (h *host) status() map[string]any {
	list := h.accounts()
	for i := range list {
		list[i].TouchID = h.vault.enrolled(list[i].ID)
	}
	h.vault.mu.Lock()
	unlocked, checked := h.vault.account, h.vault.lastOK
	h.vault.mu.Unlock()
	// A sync that found nothing new leaves the snapshot's time as it was;
	// show when the server was last asked.
	for i := range list {
		if list[i].ID == unlocked && !checked.IsZero() && (list[i].LastSync == nil || checked.After(*list[i].LastSync)) {
			t := checked.UTC()
			list[i].LastSync = &t
		}
	}
	return map[string]any{"locked": unlocked == "", "unlocked": unlocked, "accounts": list}
}

// errorOf turns err into a code the extension can act on. Messages of
// unexpected errors are kept short and carry no vault data.
func errorOf(err error) *hostError {
	codes := []struct {
		err  error
		code string
	}{
		{errLocked, "locked"},
		{errNotEnrolled, "not_enrolled"},
		{errNoAccount, "no_account"},
		{errNotFound, "not_found"},
		{errReprompt, "reprompt"},
		{errHidden, "hidden"},
		{errBadField, "bad_field"},
		{errBadPage, "bad_page"},
		{errNoPassword, "no_password"},
		{errReadOnly, "read_only"},
		{errBadCategory, "bad_category"},
		{errNotFillable, "not_fillable"},
		{errTouchIDCancelled, "touchid_cancelled"},
		{errTouchIDFailed, "touchid_failed"},
		{errTouchIDUnavailable, "touchid_unavailable"},
		{errNoSignIn, "no_sign_in"},
		{errSyncSlow, "sync_slow"},
	}
	if errors.Is(err, errSyncFailed) || errors.Is(err, errUploadFailed) {
		// The cause (offline, server refused) helps; it carries no vault data.
		return &hostError{Code: "sync_failed", Message: err.Error()}
	}
	if errors.Is(err, crypto.ErrInvalidMAC) {
		return &hostError{Code: "wrong_password", Message: "wrong master password"}
	}
	if errors.Is(err, state.ErrLoggedOut) {
		return &hostError{Code: "no_account", Message: errNoAccount.Error()}
	}
	for _, c := range codes {
		if errors.Is(err, c.err) {
			return &hostError{Code: c.code, Message: c.err.Error()}
		}
	}
	return &hostError{Code: "failed", Message: err.Error()}
}

func quote(s string) string {
	if len(s) > 40 {
		s = s[:40] + "…"
	}
	b, _ := json.Marshal(s)
	return string(b)
}

// account is what the extension may know of a saved vault before unlock:
// no secrets, and nothing it could not show in its own settings.
type account struct {
	ID       string     `json:"id"`
	Email    string     `json:"email"`
	Server   string     `json:"server"`
	LastSync *time.Time `json:"lastSync,omitempty"`
	TouchID  bool       `json:"touchId"`
}

// accounts lists the vault snapshots in the data directory, the most
// recently written first, as the app's account switcher does.
func (h *host) accounts() []account {
	entries, err := os.ReadDir(h.dataDir)
	if err != nil {
		return []account{}
	}
	fs := store.NewFileStore(h.dataDir)
	type found struct {
		account
		modified time.Time
	}
	var list []found
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasPrefix(name, "vault_") || !strings.HasSuffix(name, ".enc.json") {
			continue
		}
		id := strings.TrimSuffix(strings.TrimPrefix(name, "vault_"), ".enc.json")
		info, err := e.Info()
		if err != nil {
			continue
		}
		snap, err := fs.LoadSnapshot(id)
		if err != nil {
			continue
		}
		a := account{ID: id, Email: snap.Email, Server: snap.ServerURL}
		if !snap.LastSyncAt.IsZero() {
			t := snap.LastSyncAt
			a.LastSync = &t
		}
		list = append(list, found{a, info.ModTime()})
	}
	slices.SortFunc(list, func(a, b found) int { return b.modified.Compare(a.modified) })
	out := make([]account, 0, len(list))
	for _, f := range list {
		out = append(out, f.account)
	}
	return out
}
