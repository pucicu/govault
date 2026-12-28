package ui

import (
	"testing"

	"github.com/txchen/govault/internal/vaultcore/api"
)

func TestNoteKeyNormalizesLabels(t *testing.T) {
	for in, want := range map[string]string{
		"Führerschein-Nr.": "fuehrerscheinnr",
		"  E-Mail ":        "email",
		"Straße":           "strasse",
		"SWIFT/BIC":        "swiftbic",
		"Пароль":           "пароль",
	} {
		if got := noteKey(in); got != want {
			t.Errorf("noteKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNoteValuesSkipsWebAddressesAndProse(t *testing.T) {
	got := noteValues("https://bank.example\nBenutzer: alice\n\nJust some text\nPIN = 1234\nURL: https://x.example/a:b")
	want := []noteValue{{"benutzer", "alice"}, {"pin", "1234"}, {"url", "https://x.example/a:b"}}
	if len(got) != len(want) {
		t.Fatalf("noteValues = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("noteValues[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestSuggestBankAccount(t *testing.T) {
	d := &EditDraft{Type: api.CipherTypeBankAccount}
	notes := "Bank: Sparkasse Musterstadt\nKontoinhaber: Erika Mustermann\nBIC: SPKADE2HXXX\nOnline-PIN: 4711\nTelefon: +49 30 1234"
	fields := []EditFieldDraft{{Name: "IBAN", Value: "DE89 3704 0044 0532 0130 00"}}
	n := suggestFromNotes(d, notes, fields)
	b := d.BankAccount
	if b.BankName != "Sparkasse Musterstadt" || b.NameOnAccount != "Erika Mustermann" || b.SwiftCode != "SPKADE2HXXX" ||
		b.IBAN != "DE89 3704 0044 0532 0130 00" || b.BankContactPhone != "+49 30 1234" {
		t.Fatalf("bank account = %+v", b)
	}
	if b.Pin != "" {
		t.Fatalf("an unknown label %q filled the PIN", "Online-PIN")
	}
	if n != 5 {
		t.Fatalf("filled %d, want 5", n)
	}
}

func TestSuggestIBANWithoutLabel(t *testing.T) {
	d := &EditDraft{Type: api.CipherTypeBankAccount}
	if n := suggestFromNotes(d, "Girokonto bei der Musterbank\nDE89370400440532013000\n", nil); n != 1 || d.BankAccount.IBAN != "DE89370400440532013000" {
		t.Fatalf("filled %d, IBAN %q", n, d.BankAccount.IBAN)
	}
}

func TestSuggestLogin(t *testing.T) {
	d := &EditDraft{Type: api.CipherTypeLogin, URIs: []EditURIDraft{{URI: ""}}}
	notes := "E-Mail: alice@example.com\nBenutzername: alice\nKennwort: s3cret:with=colon\nLogin page https://example.com/login.\nTOTP: JBSWY3DPEHPK3PXP"
	suggestFromNotes(d, notes, nil)
	if d.Username != "alice" {
		t.Fatalf("username %q: the user name label must win over the e-mail", d.Username)
	}
	if d.Password != "s3cret:with=colon" || d.TOTP != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("password %q, TOTP %q", d.Password, d.TOTP)
	}
	if len(d.URIs) != 1 || d.URIs[0].URI != "https://example.com/login" {
		t.Fatalf("URIs = %+v", d.URIs)
	}
}

func TestSuggestLoginFallsBackToEmail(t *testing.T) {
	d := &EditDraft{Type: api.CipherTypeLogin}
	suggestFromNotes(d, "E-Mail: alice@example.com", nil)
	if d.Username != "alice@example.com" {
		t.Fatalf("username %q, want the e-mail", d.Username)
	}
}

func TestSuggestCardExpiry(t *testing.T) {
	for notes, want := range map[string][2]string{
		"Gültig bis: 03/27":    {"3", "2027"},
		"Expiry: 12/2029":      {"12", "2029"},
		"Ablauf: 13/27":        {"", ""},
		"Läuft ab: 7.2030":     {"7", "2030"},
		"Kartennummer: 4111 1": {"", ""},
	} {
		d := &EditDraft{Type: api.CipherTypeCard}
		suggestFromNotes(d, notes, nil)
		if d.ExpMonth != want[0] || d.ExpYear != want[1] {
			t.Errorf("%q: expiry %q/%q, want %q/%q", notes, d.ExpMonth, d.ExpYear, want[0], want[1])
		}
	}
}

func TestSuggestSSHKey(t *testing.T) {
	notes := "server key\n-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXktdjEAAAAA\n-----END OPENSSH PRIVATE KEY-----\nssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIBx alice@host\n"
	d := &EditDraft{Type: api.CipherTypeSSHKey}
	if n := suggestFromNotes(d, notes, nil); n != 2 {
		t.Fatalf("filled %d, want the private and public key", n)
	}
	if d.SSHPublic != "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIBx alice@host" || d.SSHPrivate[:10] != "-----BEGIN" {
		t.Fatalf("keys = %q / %q", d.SSHPrivate, d.SSHPublic)
	}
}

func TestSuggestKeepsFilledFieldsAndPassport(t *testing.T) {
	d := &EditDraft{Type: api.CipherTypePassport}
	d.PassportDoc.Surname = "Given"
	suggestFromNotes(d, "Nachname: Mustermann\nVorname: Erika\nPassnummer: C01X00T47\nGültig bis: 2031-08-01", nil)
	p := d.PassportDoc
	if p.Surname != "Given" || p.GivenName != "Erika" || p.PassportNumber != "C01X00T47" || p.ExpirationDate != "2031-08-01" {
		t.Fatalf("passport = %+v", p)
	}
}

func TestSuggestNothingForSecureNote(t *testing.T) {
	d := &EditDraft{Type: api.CipherTypeSecureNote}
	if n := suggestFromNotes(d, "Passwort: x\nIBAN: DE89370400440532013000", nil); n != 0 {
		t.Fatalf("a secure note took %d values", n)
	}
}
