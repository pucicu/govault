package pending

import (
	"context"
	"errors"

	"github.com/txchen/govault/internal/vaultcore/api"
	"github.com/txchen/govault/internal/vaultcore/state"
)

// Vault is what Upload needs of an unlocked, signed-in state.Service.
type Vault interface {
	Sealer
	Account() state.Account
	GetCipher(id string) (*state.Cipher, error)
	SaveCipher(ctx context.Context, c *state.Cipher) (*state.Cipher, error)
}

// Upload saves the logins queued for the open account to the server and
// removes each from the queue once the server has it. It returns how many
// it saved; a login that fails stays queued for the next attempt and its
// error is returned with the others.
func Upload(ctx context.Context, dataDir string, v Vault) (int, error) {
	account := v.Account().ID
	if account == "" {
		return 0, nil
	}
	q, err := New(dataDir, account)
	if err != nil {
		return 0, err
	}
	queued, listErr := q.List(v)
	saved := 0
	errs := []error{listErr}
	for _, l := range queued {
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
			break
		}
		if err := uploadOne(ctx, v, l); err != nil {
			errs = append(errs, err)
			continue
		}
		saved++
		if err := q.Remove(l.ID); err != nil {
			errs = append(errs, err)
		}
	}
	return saved, errors.Join(errs...)
}

func uploadOne(ctx context.Context, v Vault, l Login) error {
	if l.ItemID != "" {
		cur, err := v.GetCipher(l.ItemID)
		switch {
		case err == nil && cur.Login != nil && cur.DeletedDate == nil:
			c := *cur
			login := *cur.Login
			// SaveCipher keeps the old password in the item's history.
			login.Username, login.Password = l.Username, l.Password
			c.Login = &login
			_, err = v.SaveCipher(ctx, &c)
			return err
		case err != nil && !errors.Is(err, state.ErrCipherNotFound):
			return err
		}
		// The item is gone or no longer a login: keep the credentials as
		// a new login rather than lose them.
	}
	_, err := v.SaveCipher(ctx, &state.Cipher{
		Type:  api.CipherTypeLogin,
		Name:  l.Name,
		Login: &state.Login{Username: l.Username, Password: l.Password, URIs: []state.LoginURI{{URI: l.URI}}},
	})
	return err
}
