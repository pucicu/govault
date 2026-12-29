package state

import "github.com/txchen/govault/internal/vaultcore/crypto"

// SealLocal encrypts plain with the unlocked vault's user key, in the
// EncString form the server uses, for data that stays on this device
// until the vault can take it, such as logins the browser helper queued
// for the app to upload.
func (s *Service) SealLocal(plain []byte) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.status != StatusUnlocked || s.userKey == nil {
		return "", ErrLocked
	}
	enc, err := crypto.EncryptBytes(plain, s.userKey)
	if err != nil {
		return "", err
	}
	return enc.String(), nil
}

// OpenLocal decrypts what SealLocal returned, with the same user key.
func (s *Service) OpenLocal(sealed string) ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.status != StatusUnlocked || s.userKey == nil {
		return nil, ErrLocked
	}
	enc, err := crypto.ParseEncString(sealed)
	if err != nil {
		return nil, err
	}
	return crypto.DecryptBytes(enc, s.userKey)
}
