package state

import (
	"errors"
	"testing"

	"github.com/txchen/govault/internal/fakeserver"
	"github.com/txchen/govault/internal/vaultcore/api"
	"github.com/txchen/govault/internal/vaultcore/store"
)

// countingSecrets records reads, to show unlocking does not read the
// sign-in.
type countingSecrets struct {
	*memSecretStore
	reads int
}

func (c *countingSecrets) Get(k string) (string, bool, error) {
	c.reads++
	return c.memSecretStore.Get(k)
}

func TestSavedSignInSyncsAnotherProgramsVault(t *testing.T) {
	srv := fakeserver.New()
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	shared := newMemSecretStore()
	app, err := NewService(ServiceConfig{Store: store.NewFileStore(dir), Secrets: shared, DeviceID: "app", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Login(t.Context(), LoginRequest{ServerURL: srv.URL(), Email: fakeserver.Email, MasterPassword: []byte(fakeserver.Password)}); err != nil {
		t.Fatal(err)
	}
	account := app.Account().ID
	app.Lock()

	counted := &countingSecrets{memSecretStore: shared}
	tokens, err := NewSavedSignIn(ServiceConfig{Store: store.NewFileStore(dir), Secrets: counted, AccountID: account, HTTPClient: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	helper, err := NewService(ServiceConfig{Store: store.NewFileStore(dir), Tokens: tokens, AccountID: account, HTTPClient: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	if err := helper.UnlockWithPassword(t.Context(), []byte(fakeserver.Password)); err != nil {
		t.Fatal(err)
	}
	if counted.reads != 0 {
		t.Fatalf("unlock read the saved sign-in %d times", counted.reads)
	}
	if helper.LocalOnly() {
		t.Fatal("helper is local only")
	}
	created, err := helper.SaveCipher(t.Context(), &Cipher{Type: api.CipherTypeLogin, Name: "from helper", Login: &Login{Username: "u", Password: "p"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := helper.SyncNow(t.Context()); err != nil {
		t.Fatal(err)
	}
	if counted.reads == 0 {
		t.Fatal("the saved sign-in was never used")
	}
	helper.Lock()

	// The app sees the helper's item after its own unlock and sync.
	if err := app.UnlockWithPassword(t.Context(), []byte(fakeserver.Password)); err != nil {
		t.Fatal(err)
	}
	defer app.Lock()
	if err := app.SyncNow(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := app.GetCipher(created.ID); err != nil {
		t.Fatalf("app does not see the helper's item: %v", err)
	}
}

func TestSavedSignInWithoutSignIn(t *testing.T) {
	if _, err := NewSavedSignIn(ServiceConfig{Store: store.NewFileStore(t.TempDir()), Secrets: newMemSecretStore()}); !errors.Is(err, ErrLoggedOut) {
		t.Fatalf("no account = %v", err)
	}
}
