package state

import "github.com/txchen/govault/internal/vaultcore/api"

// ConvertedTo returns a new, unsaved item of type t made from c: it keeps
// the name, notes, custom fields, folder, favorite, reprompt setting and
// owner with its collections, and starts the fields of t empty.
//
// Neither Bitwarden nor Vaultwarden changes the type of an existing item
// (SaveCipher refuses to ask them), so a conversion saves this item as a
// new one and leaves c for the caller to keep or move to Trash. What
// belongs to c alone is left out: its ID, key, revision and dates,
// attachments, password history, passkeys and custom fields linked to
// fields of its type.
func (c *Cipher) ConvertedTo(t api.CipherType) *Cipher {
	out := cloneCipher(c)
	out.ID = ""
	out.Type = t
	out.Login, out.SecureNote, out.Card, out.Identity, out.SSHKey = nil, nil, nil, nil, nil
	out.BankAccount, out.DriversLicense, out.Passport = nil, nil, nil
	out.Attachments = nil
	out.PasswordHistory = nil
	out.RevisionDate = nil
	out.CreationDate = nil
	out.DeletedDate = nil
	out.ArchivedDate = nil
	out.Key = nil
	out.Data = nil
	out.EncryptedFor = nil
	out.EncryptedByKeyID = nil
	out.ReadOnly = false
	out.HidePassword = false
	out.Fields = nil
	for _, f := range c.Fields {
		if f.LinkedID == nil {
			out.Fields = append(out.Fields, f)
		}
	}
	switch t {
	case api.CipherTypeLogin:
		out.Login = &Login{}
	case api.CipherTypeSecureNote:
		out.SecureNote = &SecureNote{}
	case api.CipherTypeCard:
		out.Card = &Card{}
	case api.CipherTypeIdentity:
		out.Identity = &Identity{}
	case api.CipherTypeSSHKey:
		out.SSHKey = &SSHKey{}
	case api.CipherTypeBankAccount:
		out.BankAccount = &BankAccount{}
	case api.CipherTypeDriversLicense:
		out.DriversLicense = &DriversLicense{}
	case api.CipherTypePassport:
		out.Passport = &Passport{}
	}
	return out
}
