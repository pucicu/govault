package state

import (
	"context"
	"errors"
	"testing"

	"github.com/txchen/govault/internal/vaultcore/api"
)

// Neither Bitwarden nor Vaultwarden changes an item's type on update:
// Bitwarden keeps the old type, Vaultwarden stores the new data under it.
// SaveCipher must refuse the change before it reaches the server.
func TestService_SaveCipherRefusesTypeChange(t *testing.T) {
	env := newVaultTestEnv(t)
	svc := loggedInTestService(t, env)
	c, err := svc.GetCipher("c-1")
	if err != nil {
		t.Fatal(err)
	}
	if c.Type != api.CipherTypeLogin {
		t.Fatalf("c-1 is type %v, want a login", c.Type)
	}
	c.Type = api.CipherTypeSecureNote
	c.Login = nil
	c.SecureNote = &SecureNote{}
	if _, err := svc.SaveCipher(context.Background(), c); !errors.Is(err, ErrInvalidCipherBody) {
		t.Fatalf("SaveCipher with a new type = %v, want ErrInvalidCipherBody", err)
	}
	if got, _ := svc.GetCipher("c-1"); got.Type != api.CipherTypeLogin || got.Login == nil {
		t.Fatalf("after the refused change c-1 = %+v", got)
	}
}
