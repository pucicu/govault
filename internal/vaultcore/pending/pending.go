// Package pending keeps logins the browser helper saved while it cannot
// reach the server, until the GoVault app uploads them.
//
// Each login is a file of its own, encrypted with the vault's user key,
// so the helper adding one and the app removing another never rewrite
// the same file.
package pending

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/txchen/govault/internal/vaultcore/privatefile"
)

// Sealer encrypts and decrypts with the vault's user key;
// state.Service's SealLocal and OpenLocal do.
type Sealer interface {
	SealLocal(plain []byte) (string, error)
	OpenLocal(sealed string) ([]byte, error)
}

// Login is one queued login. With ItemID it changes the username and
// password of that existing item instead of creating one.
type Login struct {
	ID       string    `json:"-"`
	ItemID   string    `json:"itemId,omitempty"`
	Created  time.Time `json:"created"`
	Name     string    `json:"name"`
	Username string    `json:"username"`
	Password string    `json:"password"`
	URI      string    `json:"uri"`
}

type file struct {
	Version int    `json:"version"`
	Data    string `json:"data"`
}

const version = 1

// ErrBadID means an ID that cannot name a queued login.
var ErrBadID = errors.New("pending: invalid id")

// Queue is the queue of one account.
type Queue struct{ dir string }

// New returns account's queue in the app's data directory.
func New(dataDir, account string) (Queue, error) {
	if account == "" || strings.ContainsAny(account, `/\.`) {
		return Queue{}, ErrBadID
	}
	return Queue{dir: filepath.Join(dataDir, "browser-pending", account)}, nil
}

func validID(id string) bool {
	if len(id) != 32 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

// Add queues l and returns its new ID.
func (q Queue) Add(s Sealer, l Login) (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	id := hex.EncodeToString(raw[:])
	if l.Created.IsZero() {
		l.Created = time.Now().UTC()
	}
	plain, err := json.Marshal(l)
	if err != nil {
		return "", err
	}
	sealed, err := s.SealLocal(plain)
	clear(plain)
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(file{Version: version, Data: sealed})
	if err != nil {
		return "", err
	}
	if err := privatefile.MkdirAll(q.dir); err != nil {
		return "", err
	}
	return id, privatefile.WriteFile(filepath.Join(q.dir, id+".json"), data)
}

// List returns the queued logins, oldest first. A file that cannot be
// read or decrypted, as after a change of the master password's key, is
// left in place and reported in the error; the others are returned.
func (q Queue) List(s Sealer) ([]Login, error) {
	entries, err := os.ReadDir(q.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Login
	var errs []error
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if e.IsDir() || !ok || !validID(id) {
			continue
		}
		l, err := q.read(s, id)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		out = append(out, l)
	}
	slices.SortFunc(out, func(a, b Login) int { return a.Created.Compare(b.Created) })
	return out, errors.Join(errs...)
}

func (q Queue) read(s Sealer, id string) (Login, error) {
	data, err := os.ReadFile(filepath.Join(q.dir, id+".json"))
	if err != nil {
		return Login{}, err
	}
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return Login{}, err
	}
	if f.Version != version {
		return Login{}, errors.New("pending: unknown version")
	}
	plain, err := s.OpenLocal(f.Data)
	if err != nil {
		return Login{}, err
	}
	defer clear(plain)
	var l Login
	if err := json.Unmarshal(plain, &l); err != nil {
		return Login{}, err
	}
	l.ID = id
	return l, nil
}

// Remove deletes a queued login; removing one that is gone is no error.
func (q Queue) Remove(id string) error {
	if !validID(id) {
		return ErrBadID
	}
	err := os.Remove(filepath.Join(q.dir, id+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
