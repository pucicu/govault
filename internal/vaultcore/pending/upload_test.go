package pending

import (
	"context"
	"testing"

	"github.com/txchen/govault/internal/fakeserver"
	"github.com/txchen/govault/internal/vaultcore/api"
	"github.com/txchen/govault/internal/vaultcore/keyring"
	"github.com/txchen/govault/internal/vaultcore/state"
	"github.com/txchen/govault/internal/vaultcore/store"
)

type memSecrets struct{ m map[string]string }

func (s memSecrets) Get(k string) (string, bool, error) { v, ok := s.m[k]; return v, ok, nil }
func (s memSecrets) Set(k, v string) error              { s.m[k] = v; return nil }
func (s memSecrets) Delete(k string) error              { delete(s.m, k); return nil }

func signedIn(t *testing.T) (*state.Service, string) {
	t.Helper()
	srv := fakeserver.New()
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	s, err := state.NewService(state.ServiceConfig{Store: store.NewFileStore(dir), Secrets: memSecrets{map[string]string{}}, LocalUnlockStore: func() (keyring.Store, error) { return keyring.NewMemory(), nil }, DeviceID: "test", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Login(t.Context(), state.LoginRequest{ServerURL: srv.URL(), Email: fakeserver.Email, MasterPassword: []byte(fakeserver.Password)}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Lock)
	return s, dir
}

func byName(s *state.Service, name string) *state.Cipher {
	for _, c := range s.AllCiphers() {
		if c.Name == name && c.DeletedDate == nil {
			return c
		}
	}
	return nil
}

func TestUploadCreatesAndUpdates(t *testing.T) {
	s, dir := signedIn(t)
	existing, err := s.SaveCipher(t.Context(), &state.Cipher{Type: api.CipherTypeLogin, Name: "Shop", Login: &state.Login{Username: "ada", Password: "old", URIs: []state.LoginURI{{URI: "https://shop.example"}}}})
	if err != nil {
		t.Fatal(err)
	}
	q, _ := New(dir, s.Account().ID)
	for _, l := range []Login{
		{Name: "new.example", Username: "neo", Password: "fresh", URI: "https://new.example"},
		{ItemID: existing.ID, Name: "Shop", Username: "ada", Password: "changed"},
		{ItemID: "gone-item", Name: "gone.example", Username: "x", Password: "kept", URI: "https://gone.example"},
	} {
		if _, err := q.Add(s, l); err != nil {
			t.Fatal(err)
		}
	}

	n, err := Upload(t.Context(), dir, s)
	if err != nil || n != 3 {
		t.Fatalf("upload = %d, %v", n, err)
	}
	if left, _ := q.List(s); len(left) != 0 {
		t.Fatalf("queue not emptied: %+v", left)
	}
	created := byName(s, "new.example")
	if created == nil || created.Login.Username != "neo" || created.Login.Password != "fresh" || created.Login.URIs[0].URI != "https://new.example" {
		t.Fatalf("created = %+v", created)
	}
	shop, _ := s.GetCipher(existing.ID)
	if shop.Login.Password != "changed" || len(shop.PasswordHistory) != 1 || shop.PasswordHistory[0].Password != "old" {
		t.Fatalf("updated = %+v / %+v", shop.Login, shop.PasswordHistory)
	}
	if byName(s, "gone.example") == nil {
		t.Fatal("login for a missing item was dropped")
	}
}

func TestUploadKeepsFailures(t *testing.T) {
	s, dir := signedIn(t)
	q, _ := New(dir, s.Account().ID)
	if _, err := q.Add(s, Login{Name: "x", Password: "p", URI: "https://x.example"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if n, err := Upload(ctx, dir, s); err == nil || n != 0 {
		t.Fatalf("cancelled upload = %d, %v", n, err)
	}
	if left, _ := q.List(s); len(left) != 1 {
		t.Fatalf("queue after failure = %+v", left)
	}
}
