package main

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/txchen/govault/internal/fakeserver"
	"github.com/txchen/govault/internal/nativemsg"
	"github.com/txchen/govault/internal/vaultcore/api"
	"github.com/txchen/govault/internal/vaultcore/applink"
	"github.com/txchen/govault/internal/vaultcore/crypto"
	"github.com/txchen/govault/internal/vaultcore/keyring"
	"github.com/txchen/govault/internal/vaultcore/state"
	"github.com/txchen/govault/internal/vaultcore/store"
)

// testHost signs in to a fake server once, as the app would, and saves a
// few items; the returned host then works on that snapshot alone.
func testHost(t *testing.T) (*host, string, *int) {
	t.Helper()
	srv := fakeserver.New()
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	app, err := state.NewService(state.ServiceConfig{Store: store.NewFileStore(dir), Secrets: keyringSecrets{keyring.NewMemory(), appKeychainService}, DeviceID: "test", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Login(t.Context(), state.LoginRequest{ServerURL: srv.URL(), Email: fakeserver.Email, MasterPassword: []byte(fakeserver.Password)}); err != nil {
		t.Fatal(err)
	}
	exactMatch := 3
	items := []*state.Cipher{
		{Type: api.CipherTypeLogin, Name: "Example", Login: &state.Login{Username: "ada", Password: "pw-example", TOTP: "JBSWY3DPEHPK3PXP", URIs: []state.LoginURI{{URI: "https://example.com/login"}}}},
		{Type: api.CipherTypeLogin, Name: "Exact", Login: &state.Login{Username: "bob", Password: "pw-exact", URIs: []state.LoginURI{{URI: "https://example.com/a", Match: &exactMatch}}}},
		{Type: api.CipherTypeLogin, Name: "Guarded", Reprompt: 1, Login: &state.Login{Username: "eve", Password: "pw-guarded", URIs: []state.LoginURI{{URI: "example.com"}}}},
		{Type: api.CipherTypeLogin, Name: "Other", Login: &state.Login{Username: "mal", Password: "pw-other", URIs: []state.LoginURI{{URI: "https://other.org"}}}},
		{Type: api.CipherTypeSecureNote, Name: "Note", SecureNote: &state.SecureNote{}},
	}
	for _, c := range items {
		if _, err := app.SaveCipher(t.Context(), c); err != nil {
			t.Fatal(err)
		}
	}
	app.Lock()
	var prompts int
	h := &host{dataDir: dir}
	h.vault = &vault{dataDir: dir, kr: keyring.NewMemory(), now: time.Now, auth: func(string) error { prompts++; return nil }}
	t.Cleanup(h.vault.lock)
	list := h.accounts()
	if len(list) != 1 {
		t.Fatalf("accounts = %v", list)
	}
	return h, list[0].ID, &prompts
}

func call(h *host, req request) response { return h.handle(req) }

func TestUnlockSetupThenTouchID(t *testing.T) {
	h, id, prompts := testHost(t)

	if r := call(h, request{Type: "unlock"}); r.Error == nil || r.Error.Code != "not_enrolled" {
		t.Fatalf("Touch ID before setup = %+v", r.Error)
	}
	if r := call(h, request{Type: "unlock", Password: "wrong"}); r.Error == nil || r.Error.Code != "wrong_password" {
		t.Fatalf("wrong password = %+v", r.Error)
	}
	if r := call(h, request{Type: "unlock", Account: id, Password: fakeserver.Password}); r.Error != nil {
		t.Fatalf("password unlock: %+v", r.Error)
	}
	if st := h.status(); st["locked"] != false || st["unlocked"] != id || !st["accounts"].([]account)[0].TouchID {
		t.Fatalf("status after setup = %v", st)
	}
	if *prompts != 0 {
		t.Fatalf("password unlock asked for Touch ID %d times", *prompts)
	}

	call(h, request{Type: "lock"})
	if r := call(h, request{Type: "items", URL: "https://example.com/"}); r.Error == nil || r.Error.Code != "locked" {
		t.Fatalf("items while locked = %+v", r.Error)
	}
	if r := call(h, request{Type: "unlock"}); r.Error != nil || *prompts != 1 {
		t.Fatalf("Touch ID unlock: %+v, prompts %d", r.Error, *prompts)
	}
	if !h.vault.unlocked() {
		t.Fatal("still locked after Touch ID")
	}
}

func TestTouchIDRefusedStaysLocked(t *testing.T) {
	h, id, _ := testHost(t)
	if r := call(h, request{Type: "unlock", Account: id, Password: fakeserver.Password}); r.Error != nil {
		t.Fatal(r.Error)
	}
	call(h, request{Type: "lock"})
	h.vault.auth = func(string) error { return errTouchIDCancelled }
	if r := call(h, request{Type: "unlock"}); r.Error == nil || r.Error.Code != "touchid_cancelled" {
		t.Fatalf("cancelled Touch ID = %+v", r.Error)
	}
	if h.vault.unlocked() {
		t.Fatal("unlocked without Touch ID")
	}

	if r := call(h, request{Type: "forget", Account: id}); r.Error != nil {
		t.Fatal(r.Error)
	}
	if h.vault.enrolled(id) {
		t.Fatal("forget kept the key")
	}
}

func TestItemsAndSecretsFollowThePage(t *testing.T) {
	h, _, _ := testHost(t)
	if r := call(h, request{Type: "unlock", Password: fakeserver.Password}); r.Error != nil {
		t.Fatal(r.Error)
	}
	r := call(h, request{Type: "items", URL: "https://www.example.com/a?x=1"})
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	got := r.Result.(map[string]any)["items"].([]item)
	byName := map[string]item{}
	for _, l := range got {
		byName[l.Name] = l
	}
	// "Exact" matches only https://example.com/a itself; "Other" and
	// the note never match.
	for _, name := range []string{"Exact", "Other", "Note"} {
		if _, ok := byName[name]; ok {
			t.Fatalf("items include %q: %v", name, got)
		}
	}
	ex, guarded := byName["Example"], byName["Guarded"]
	if ex.ID == "" || guarded.ID == "" || !ex.HasTOTP || !guarded.Reprompt {
		t.Fatalf("items = %+v", got)
	}
	if r := call(h, request{Type: "items", URL: "https://example.com/a"}); len(r.Result.(map[string]any)["items"].([]item)) != len(got)+1 {
		t.Fatalf("exact URL did not add Exact: %+v", r.Result)
	}
	example := ex.ID

	secret := func(item, url, field string) (string, *hostError) {
		r := call(h, request{Type: "secret", Item: item, URL: url, Field: field})
		if r.Error != nil {
			return "", r.Error
		}
		return r.Result.(map[string]any)["value"].(string), nil
	}
	if v, err := secret(example, "https://example.com/", "password"); err != nil || v != "pw-example" {
		t.Fatalf("password = %q, %+v", v, err)
	}
	if v, err := secret(example, "https://example.com/", "totp"); err != nil || len(v) != 6 {
		t.Fatalf("totp = %q, %+v", v, err)
	}
	// A page of another site must not read the item.
	if _, err := secret(example, "https://evil.test/", "password"); err == nil || err.Code != "not_found" {
		t.Fatalf("other site = %+v", err)
	}
	if _, err := secret(example, "https://example.com/", "notes"); err == nil || err.Code != "bad_field" {
		t.Fatalf("bad field = %+v", err)
	}
	if v, err := secret(guarded.ID, "https://example.com/", "username"); err != nil || v != "eve" {
		t.Fatalf("reprompt username = %q, %+v", v, err)
	}
	if _, err := secret(guarded.ID, "https://example.com/", "password"); err == nil || err.Code != "reprompt" {
		t.Fatalf("reprompt password = %+v", err)
	}
	if _, err := secret("missing", "https://example.com/", "password"); err == nil || err.Code != "not_found" {
		t.Fatalf("missing = %+v", err)
	}
}

func TestErrorCodesHideDetails(t *testing.T) {
	if e := errorOf(errors.New("boom")); e.Code != "failed" {
		t.Fatalf("code = %q", e.Code)
	}
}

func TestSearchAndCopyFromAnyPage(t *testing.T) {
	h, _, _ := testHost(t)
	if r := call(h, request{Type: "search", Query: "x"}); r.Error == nil || r.Error.Code != "locked" {
		t.Fatalf("search while locked = %+v", r.Error)
	}
	if r := call(h, request{Type: "unlock", Password: fakeserver.Password}); r.Error != nil {
		t.Fatal(r.Error)
	}
	find := func(q string) []item {
		r := call(h, request{Type: "search", Query: q})
		if r.Error != nil {
			t.Fatal(r.Error)
		}
		return r.Result.(map[string]any)["items"].([]item)
	}
	if got := find("   "); len(got) != 0 {
		t.Fatalf("empty query = %v", got)
	}
	// By username, ignoring case; the note never shows.
	got := find("MAL")
	if len(got) != 1 || got[0].Name != "Other" || got[0].Host != "other.org" {
		t.Fatalf("search MAL = %+v", got)
	}
	if got := find("other.org"); len(got) != 1 {
		t.Fatalf("search by URI = %+v", got)
	}
	// Search covers every type, not only logins.
	if got := find("Note"); len(got) != 1 || got[0].Type != int(api.CipherTypeSecureNote) {
		t.Fatalf("search Note = %+v", got)
	}

	other := got[0].ID
	r := call(h, request{Type: "secret", Item: other, URL: "https://example.com/", Field: "password"})
	if r.Error == nil || r.Error.Code != "not_found" {
		t.Fatalf("fill for another site = %+v", r.Error)
	}
	r = call(h, request{Type: "secret", Item: other, Field: "password", AnyPage: true})
	if r.Error != nil || r.Result.(map[string]any)["value"] != "pw-other" {
		t.Fatalf("copy from popup = %+v", r)
	}
}

func unlocked(t *testing.T) *host {
	t.Helper()
	h, _, _ := testHost(t)
	if r := call(h, request{Type: "unlock", Password: fakeserver.Password}); r.Error != nil {
		t.Fatal(r.Error)
	}
	return h
}

func TestOverviewBrowseAndDetail(t *testing.T) {
	h := unlocked(t)
	r := call(h, request{Type: "overview"})
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	o := r.Result.(overview)
	if o.Types["1"] < 4 || o.Types["2"] < 1 {
		t.Fatalf("overview = %+v", o)
	}
	r = call(h, request{Type: "browse", Category: "type:2"})
	notes := r.Result.(map[string]any)["items"].([]item)
	for _, it := range notes {
		if it.Type != 2 {
			t.Fatalf("type:2 holds %+v", it)
		}
	}
	if r := call(h, request{Type: "browse", Category: "bogus"}); r.Error == nil || r.Error.Code != "bad_category" {
		t.Fatalf("bad category = %+v", r.Error)
	}

	ex := findItem(t, h, "Example")
	r = call(h, request{Type: "detail", Item: ex.ID})
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	d := r.Result.(detail)
	keys := map[string]field{}
	for _, f := range d.Fields {
		keys[f.Key] = f
	}
	if keys["username"].Value != "ada" || keys["password"].Value != "" || !keys["password"].Secret || keys["uri:0"].Value == "" {
		t.Fatalf("detail fields = %+v", d.Fields)
	}
	g := findItem(t, h, "Guarded")
	r = call(h, request{Type: "detail", Item: g.ID})
	for _, f := range r.Result.(detail).Fields {
		if f.Key == "password" && !f.Blocked {
			t.Fatalf("reprompt password not blocked: %+v", f)
		}
	}
}

func findItem(t *testing.T, h *host, name string) item {
	t.Helper()
	r := call(h, request{Type: "search", Query: name})
	for _, it := range r.Result.(map[string]any)["items"].([]item) {
		if it.Name == name {
			return it
		}
	}
	t.Fatalf("no item %q", name)
	return item{}
}

func TestSaveQueuesForTheApp(t *testing.T) {
	h := unlocked(t)
	page := "https://new.example.org/signup"
	check := func(user, pw string) saveCheck {
		t.Helper()
		r := call(h, request{Type: "check", URL: page, Username: user, Password: pw})
		if r.Error != nil {
			t.Fatal(r.Error)
		}
		return r.Result.(saveCheck)
	}
	if c := check("neo", "first"); c.State != "new" || c.Name != "new.example.org" {
		t.Fatalf("check new = %+v", c)
	}
	r := call(h, request{Type: "save", URL: page, Username: "neo", Password: "first"})
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	id := r.Result.(map[string]any)["item"].(string)
	if c := check("neo", "first"); c.State != "known" {
		t.Fatalf("check after save = %+v", c)
	}
	// Queued logins fill at once.
	items := call(h, request{Type: "items", URL: "https://new.example.org/login"}).Result.(map[string]any)["items"].([]item)
	if len(items) != 1 || items[0].ID != id || !items[0].Pending {
		t.Fatalf("items = %+v", items)
	}
	if v, _ := h.vault.secret(id, "https://new.example.org/login", "password", false); v != "first" {
		t.Fatalf("queued password = %q", v)
	}

	// A new password for the queued login replaces it.
	c := check("neo", "second")
	if c.State != "changed" || c.Item != id {
		t.Fatalf("check changed = %+v", c)
	}
	r = call(h, request{Type: "save", URL: page, Username: "neo", Password: "second", Item: id})
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	if len(h.vault.pending) != 1 || h.vault.pending[0].Password != "second" {
		t.Fatalf("queue = %+v", h.vault.pending)
	}

	// A new password for a synced login queues an update of that item.
	ex := findItem(t, h, "Example")
	r = call(h, request{Type: "save", URL: "https://example.com/", Username: "ada", Password: "pw-new", Item: ex.ID})
	if r.Error != nil || r.Result.(map[string]any)["item"] != ex.ID {
		t.Fatalf("update = %+v", r)
	}
	if v, _ := h.vault.secret(ex.ID, "https://example.com/", "password", false); v != "pw-new" {
		t.Fatalf("updated password = %q", v)
	}
	// The queue survives a new unlock.
	call(h, request{Type: "lock"})
	if r := call(h, request{Type: "unlock", Password: fakeserver.Password}); r.Error != nil {
		t.Fatal(r.Error)
	}
	if len(h.vault.pending) != 2 {
		t.Fatalf("queue after unlock = %+v", h.vault.pending)
	}

	for _, bad := range []request{
		{Type: "save", URL: "file:///etc/passwd", Password: "x"},
		{Type: "save", URL: page, Username: "neo"},
		{Type: "save", URL: "https://evil.test/", Password: "x", Item: ex.ID},
	} {
		if r := call(h, bad); r.Error == nil {
			t.Errorf("save %+v succeeded", bad)
		}
	}
}

func TestGenerate(t *testing.T) {
	h := newTestHost(t.TempDir())
	r := call(h, request{Type: "generate", Options: &generateOptions{Length: 24, Digits: 2, Symbols: 2}})
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	pw := r.Result.(map[string]any)["value"].(string)
	if len(pw) != 24 {
		t.Fatalf("password %q", pw)
	}
	r = call(h, request{Type: "generate", Options: &generateOptions{Length: 4, Words: true}})
	if r.Error != nil || len(strings.Split(r.Result.(map[string]any)["value"].(string), "-")) != 4 {
		t.Fatalf("passphrase = %+v", r)
	}
}

func TestFormValues(t *testing.T) {
	srv := fakeserver.New()
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	app, err := state.NewService(state.ServiceConfig{Store: store.NewFileStore(dir), Secrets: keyringSecrets{keyring.NewMemory(), appKeychainService}, DeviceID: "test", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Login(t.Context(), state.LoginRequest{ServerURL: srv.URL(), Email: fakeserver.Email, MasterPassword: []byte(fakeserver.Password)}); err != nil {
		t.Fatal(err)
	}
	card, err := app.SaveCipher(t.Context(), &state.Cipher{Type: api.CipherTypeCard, Name: "Visa", Card: &state.Card{CardholderName: "Ada L", Number: "4111 1111 1111 1111", ExpMonth: "03", ExpYear: "27", Code: "123"}})
	if err != nil {
		t.Fatal(err)
	}
	ident, err := app.SaveCipher(t.Context(), &state.Cipher{Type: api.CipherTypeIdentity, Name: "Home", Identity: &state.Identity{FirstName: "Ada", LastName: "Lovelace", City: "Potsdam", PostalCode: "14473"}})
	if err != nil {
		t.Fatal(err)
	}
	guarded, err := app.SaveCipher(t.Context(), &state.Cipher{Type: api.CipherTypeCard, Name: "Guarded", Reprompt: 1, Card: &state.Card{Number: "5500000000000004"}})
	if err != nil {
		t.Fatal(err)
	}
	login, err := app.SaveCipher(t.Context(), &state.Cipher{Type: api.CipherTypeLogin, Name: "Site", Login: &state.Login{Username: "u", Password: "p"}})
	if err != nil {
		t.Fatal(err)
	}
	app.Lock()
	h := newTestHost(dir)
	if r := call(h, request{Type: "formValues", Item: card.ID}); r.Error == nil || r.Error.Code != "locked" {
		t.Fatalf("locked = %+v", r.Error)
	}
	if r := call(h, request{Type: "unlock", Password: fakeserver.Password}); r.Error != nil {
		t.Fatal(r.Error)
	}
	r := call(h, request{Type: "formValues", Item: card.ID})
	got := r.Result.(formValues)
	want := map[string]string{"name": "Ada L", "number": "4111111111111111", "expMonth": "3", "expYear": "2027", "code": "123"}
	if got.Kind != "card" || len(got.Values) != len(want) {
		t.Fatalf("card = %+v", got)
	}
	for k, v := range want {
		if got.Values[k] != v {
			t.Errorf("card %s = %q, want %q", k, got.Values[k], v)
		}
	}
	r = call(h, request{Type: "formValues", Item: ident.ID})
	if v := r.Result.(formValues); v.Kind != "identity" || v.Values["fullName"] != "Ada Lovelace" || v.Values["postalCode"] != "14473" || v.Values["email"] != "" {
		t.Fatalf("identity = %+v", v)
	}
	if r := call(h, request{Type: "formValues", Item: guarded.ID}); r.Error == nil || r.Error.Code != "reprompt" {
		t.Fatalf("reprompt = %+v", r.Error)
	}
	if r := call(h, request{Type: "formValues", Item: login.ID}); r.Error == nil || r.Error.Code != "not_fillable" {
		t.Fatalf("login = %+v", r.Error)
	}
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// signedInApp signs in as the app would, keeping its sign-in in appKR
// under the app's keychain service, and returns the app's service.
func signedInApp(t *testing.T, dir string, appKR keyring.Store) (*state.Service, *fakeserver.Server) {
	t.Helper()
	srv := fakeserver.New()
	t.Cleanup(srv.Close)
	app, err := state.NewService(state.ServiceConfig{Store: store.NewFileStore(dir), Secrets: keyringSecrets{appKR, appKeychainService}, DeviceID: "app", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Login(t.Context(), state.LoginRequest{ServerURL: srv.URL(), Email: fakeserver.Email, MasterPassword: []byte(fakeserver.Password)}); err != nil {
		t.Fatal(err)
	}
	return app, srv
}

func TestSyncsWithTheAppsSignInWhenAppIsClosed(t *testing.T) {
	dir := t.TempDir()
	appKR := keyring.NewMemory()
	app, srv := signedInApp(t, dir, appKR)
	app.Lock() // the app quits
	v := &vault{dataDir: dir, kr: keyring.NewMemory(), appKR: appKR, now: time.Now, httpClient: srv.Client(), auth: func(string) error { return nil }}
	h := &host{dataDir: dir, vault: v}
	t.Cleanup(v.lock)
	if r := call(h, request{Type: "unlock", Password: fakeserver.Password}); r.Error != nil {
		t.Fatal(r.Error)
	}
	r := call(h, request{Type: "save", URL: "https://new.example.net/join", Username: "neo", Password: "s3cret"})
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	posted := func() bool {
		return srv.Count(func(q fakeserver.Request) bool {
			return q.Method == "POST" && strings.HasPrefix(q.Path, "/api/ciphers")
		}) > 0
	}
	waitUntil(t, "upload", func() bool { return posted() && !v.busy() })
	v.mu.Lock()
	left := len(v.pending)
	v.mu.Unlock()
	if left != 0 {
		t.Fatalf("queue after upload = %d", left)
	}
	// The uploaded login is in the vault itself now, no longer queued.
	items := call(h, request{Type: "items", URL: "https://new.example.net/"}).Result.(map[string]any)["items"].([]item)
	if len(items) != 1 || items[0].Pending || strings.HasPrefix(items[0].ID, pendingPrefix) {
		t.Fatalf("items = %+v", items)
	}
}

func TestSharesTheRunningAppsUnlock(t *testing.T) {
	dir := t.TempDir()
	app, _ := signedInApp(t, dir, keyring.NewMemory())
	t.Cleanup(app.Lock)

	sock, err := os.MkdirTemp("/tmp", "nmlink")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(sock) })
	var mu sync.Mutex
	appOpen := true
	current := func() applink.State {
		mu.Lock()
		defer mu.Unlock()
		if !appOpen {
			return applink.State{Account: app.Account().ID}
		}
		var kc keyCopy
		if err := app.EnableBiometricUnlock(&kc); err != nil {
			t.Error(err)
		}
		return applink.State{Unlocked: true, Account: app.Account().ID, Key: kc.raw}
	}
	srv := &applink.Server{Path: applink.DefaultPath(sock), Verify: func(*net.UnixConn) error { return nil }, Current: current}
	if err := srv.Listen(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)

	prompts := 0
	v := &vault{dataDir: dir, kr: keyring.NewMemory(), now: time.Now, auth: func(string) error { prompts++; return nil }}
	v.link = &applink.Client{Path: srv.Path, Retry: 20 * time.Millisecond, OnState: v.appState, OnSynced: v.appSynced, OnDisconnect: v.appGone}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go v.link.Run(ctx)
	t.Cleanup(v.lock)
	h := &host{dataDir: dir, vault: v}

	waitUntil(t, "unlock from the app", v.unlocked)
	if prompts != 0 {
		t.Fatal("asked for Touch ID although the app is unlocked")
	}

	// The app saves an item and syncs: the browser reloads its copy.
	if _, err := app.SaveCipher(t.Context(), &state.Cipher{Type: api.CipherTypeLogin, Name: "Made in app", Login: &state.Login{Username: "x", Password: "y"}}); err != nil {
		t.Fatal(err)
	}
	srv.NotifySynced()
	waitUntil(t, "reload", func() bool {
		r := call(h, request{Type: "search", Query: "Made in app"})
		return r.Error == nil && len(r.Result.(map[string]any)["items"].([]item)) == 1
	})

	// The sync button asks the running app and waits for its report; the
	// time shown is that of the report, though nothing changed.
	reported := make(chan struct{})
	go func() {
		time.Sleep(100 * time.Millisecond)
		srv.NotifySynced()
		close(reported)
	}()
	before := time.Now()
	r := call(h, request{Type: "sync"})
	<-reported
	if r.Error != nil || r.Result.(map[string]any)["via"] != "app" {
		t.Fatalf("sync with the app running = %+v", r)
	}
	accts := r.Result.(map[string]any)["accounts"].([]account)
	if len(accts) != 1 || accts[0].LastSync == nil || accts[0].LastSync.Before(before) {
		t.Fatalf("last sync after the app's report = %+v", accts)
	}

	// The app locks: the browser locks with it.
	mu.Lock()
	appOpen = false
	mu.Unlock()
	srv.NotifyState()
	waitUntil(t, "lock with the app", func() bool { return !v.unlocked() })
}

// lockedBuffer is a bytes.Buffer safe for the event writer and the test.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) events(t *testing.T) []bool {
	t.Helper()
	b.mu.Lock()
	data := bytes.NewReader(b.buf.Bytes())
	b.mu.Unlock()
	var locked []bool
	for data.Len() > 0 {
		var msg struct {
			Event  string `json:"event"`
			Result struct {
				Locked bool `json:"locked"`
			} `json:"result"`
		}
		if err := nativemsg.Read(data, &msg); err != nil {
			t.Fatal(err)
		}
		if msg.Event != "state" {
			t.Fatalf("event = %q", msg.Event)
		}
		locked = append(locked, msg.Result.Locked)
	}
	return locked
}

func TestReportsLockChangesToTheExtension(t *testing.T) {
	h, _, _ := testHost(t)
	h.vault.changed = make(chan struct{}, 1)
	var out lockedBuffer
	done := make(chan struct{})
	defer close(done)
	go h.events(&out, h.vault.changed, done)

	if r := call(h, request{Type: "unlock", Password: fakeserver.Password}); r.Error != nil {
		t.Fatal(r.Error)
	}
	waitUntil(t, "unlocked event", func() bool { return len(out.events(t)) == 1 })
	// A lock nobody asked for, as when the app locks or the timer runs out.
	h.vault.idle()
	waitUntil(t, "locked event", func() bool { return len(out.events(t)) == 2 })
	if got := out.events(t); got[0] || !got[1] {
		t.Fatalf("events locked = %v, want [false true]", got)
	}
}

func TestBrowserUnlockAndLockReachTheApp(t *testing.T) {
	dir := t.TempDir()
	app, _ := signedInApp(t, dir, keyring.NewMemory())
	app.Lock()
	t.Cleanup(app.Lock)

	sock, err := os.MkdirTemp("/tmp", "nmlink")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(sock) })
	var mu sync.Mutex
	locks := 0
	srv := &applink.Server{
		Path:    applink.DefaultPath(sock),
		Verify:  func(*net.UnixConn) error { return nil },
		Current: func() applink.State { return applink.State{Account: app.Account().ID} },
		// As the app does: the key must open the vault.
		Unlock: func(account string, raw []byte) {
			k, err := crypto.SymmetricKeyFromBytes(raw)
			if err != nil || account != app.Account().ID {
				t.Errorf("unlock for %q: %v", account, err)
				return
			}
			defer k.Zero()
			if err := app.UnlockWithUserKey(context.Background(), k); err != nil {
				t.Error(err)
			}
		},
		Lock: func() { mu.Lock(); locks++; mu.Unlock(); app.Lock() },
	}
	if err := srv.Listen(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)

	v := &vault{dataDir: dir, kr: keyring.NewMemory(), now: time.Now, auth: func(string) error { return nil }}
	v.link = &applink.Client{Path: srv.Path, Retry: 20 * time.Millisecond, OnState: v.appState, OnSynced: v.appSynced, OnDisconnect: v.appGone}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go v.link.Run(ctx)
	t.Cleanup(v.lock)
	h := &host{dataDir: dir, vault: v}
	waitUntil(t, "connect", v.link.Connected)

	if r := call(h, request{Type: "unlock", Password: fakeserver.Password}); r.Error != nil {
		t.Fatal(r.Error)
	}
	waitUntil(t, "app unlocked by the browser", func() bool { return app.Status() == state.StatusUnlocked })

	if r := call(h, request{Type: "lock"}); r.Error != nil {
		t.Fatal(r.Error)
	}
	waitUntil(t, "app locked by the browser", func() bool { mu.Lock(); defer mu.Unlock(); return locks == 1 })
	if app.Status() != state.StatusLocked || v.unlocked() {
		t.Fatalf("app %v, browser unlocked %v", app.Status(), v.unlocked())
	}
}

func TestSyncButton(t *testing.T) {
	dir := t.TempDir()
	appKR := keyring.NewMemory()
	app, srv := signedInApp(t, dir, appKR)
	app.Lock()
	v := &vault{dataDir: dir, kr: keyring.NewMemory(), appKR: appKR, now: time.Now, httpClient: srv.Client(), auth: func(string) error { return nil }}
	h := &host{dataDir: dir, vault: v}
	t.Cleanup(v.lock)

	if r := call(h, request{Type: "sync"}); r.Error == nil || r.Error.Code != "locked" {
		t.Fatalf("sync while locked = %+v", r)
	}
	if r := call(h, request{Type: "unlock", Password: fakeserver.Password}); r.Error != nil {
		t.Fatal(r.Error)
	}
	waitUntil(t, "sync after unlock", func() bool { return !v.busy() })
	syncs := func() int {
		// A sync asks for the revision date first and loads the vault
		// only if it changed.
		return srv.Count(func(q fakeserver.Request) bool { return strings.HasPrefix(q.Path, "/api/") })
	}
	before := syncs()
	r := call(h, request{Type: "sync"})
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	if via := r.Result.(map[string]any)["via"]; via != "helper" {
		t.Fatalf("via = %v", via)
	}
	if syncs() <= before {
		t.Fatal("the button did not sync")
	}
	if last := r.Result.(map[string]any)["accounts"].([]account)[0].LastSync; last == nil || time.Since(*last) > 5*time.Second {
		t.Fatalf("last sync shown = %v, want now although nothing changed", last)
	}

	// The server is gone: the popup hears why.
	srv.Close()
	if r := call(h, request{Type: "sync"}); r.Error == nil || r.Error.Code != "sync_failed" {
		t.Fatalf("sync without server = %+v", r)
	}
}
