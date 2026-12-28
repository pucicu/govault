package ui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/txchen/govault/cmd/govault/locales"
	"github.com/txchen/govault/internal/vaultcore/api"
	"github.com/txchen/govault/internal/vaultcore/state"
)

// startConvert selects id and asks to convert it to t, answering the
// confirmation with answer (1 converts, 0 cancels). It returns the
// confirmation's message.
func startConvert(t *testing.T, svc *mockVaultService, id string, to api.CipherType, answer int) (*AppModel, func(trash bool), string) {
	t.Helper()
	app, m, root := startSecurityApp(t, svc, PlatformHooks{})
	app.Post(func() { m.SelectCipher(root, id) })
	app.WaitFor("id:detail-convert", 2*time.Second)
	app.Post(func() { m.ConvertActive(root, to) })
	app.Settle()
	alerts := app.Alerts()
	if len(alerts) != 1 {
		t.Fatalf("%d alerts shown, want the confirmation", len(alerts))
	}
	message := alerts[0].Message
	app.Answer(answer)
	// save saves the new item, then answers whether to move the old one
	// to Trash.
	save := func(trash bool) {
		t.Helper()
		app.Press("id:editor-save")
		app.WaitUntil(2*time.Second, func() bool { return !m.EditMode.Get() && len(app.Alerts()) > 0 })
		if got, want := app.Alerts()[0].Title, locales.In("en").ConvertKeepTitle(); got != want {
			t.Fatalf("after saving, alert %q shows, want %q", got, want)
		}
		if trash {
			app.Answer(1)
		} else {
			app.Answer(0)
		}
		app.Settle()
	}
	return m, save, message
}

func TestConvertNoteToBankAccount(t *testing.T) {
	svc := newMockVaultService(state.StatusUnlocked)
	note := svc.ciphers["c-note"]
	note.FolderID = new("f-work")
	note.Fields = []state.CustomField{{Name: "IBAN", Value: "DE00 1234"}}
	note.Notes = "Keep safe\nBank: Musterbank"
	m, save, msg := startConvert(t, svc, "c-note", api.CipherTypeBankAccount, 1)
	if strings.Contains(msg, "not carried over") {
		t.Fatalf("converting a note without history warns of lost data: %q", msg)
	}
	d := m.EditDraft.Get()
	if d == nil || !d.IsNew || d.Type != api.CipherTypeBankAccount || d.ConvertFrom != "c-note" {
		t.Fatalf("draft = %+v, want a new bank account converting c-note", d)
	}
	if d.Name != "SSH Recovery Note" || d.Notes != "Keep safe\nBank: Musterbank" || d.FolderID != "f-work" || len(d.Fields) != 1 {
		t.Fatalf("draft lost data: %+v", d)
	}
	if d.BankAccount.BankName != "Musterbank" || d.BankAccount.IBAN != "DE00 1234" {
		t.Fatalf("bank account suggestions = %+v, want the bank from the notes and the IBAN from the field", d.BankAccount)
	}
	save(true)

	created := svc.ciphers["c-new"]
	if created == nil || created.Type != api.CipherTypeBankAccount || created.BankAccount == nil || created.BankAccount.BankName != "Musterbank" || created.Name != "SSH Recovery Note" {
		t.Fatalf("created %+v, want the note's data as a bank account", created)
	}
	if svc.ciphers["c-note"].DeletedDate == nil {
		t.Fatal("the converted note was not moved to Trash")
	}
	if m.SelectedID.Get() != "c-new" {
		t.Fatalf("selected %q, want the new item", m.SelectedID.Get())
	}
}

func TestConvertLoginWarnsAndDropsLinkedFields(t *testing.T) {
	svc := newMockVaultService(state.StatusUnlocked)
	login := svc.ciphers["c-github"]
	login.Fields = []state.CustomField{{Name: "kept", Value: "v"}, {Name: "linked", Type: 3, LinkedID: new(100)}}
	m, save, msg := startConvert(t, svc, "c-github", api.CipherTypeSecureNote, 1)
	if want := locales.In("en").ConvertLosesData(locales.In("en").TypeLogin()); !strings.Contains(msg, want) {
		t.Fatalf("message %q lacks %q", msg, want)
	}
	if d := m.EditDraft.Get(); len(d.Fields) != 1 || d.Fields[0].Name != "kept" {
		t.Fatalf("draft fields = %+v, want only the unlinked one", d.Fields)
	}
	save(true)
	if c := svc.ciphers["c-new"]; c == nil || c.Type != api.CipherTypeSecureNote || c.Login != nil {
		t.Fatalf("created %+v, want a note without login data", c)
	}
}

func TestConvertCancelledChangesNothing(t *testing.T) {
	svc := newMockVaultService(state.StatusUnlocked)
	m, _, _ := startConvert(t, svc, "c-note", api.CipherTypeLogin, 0)
	if m.EditMode.Get() || svc.creates != 0 || svc.ciphers["c-note"].DeletedDate != nil {
		t.Fatal("cancelling the conversion changed something")
	}
}

func TestConvertKeepsBothWhenTrashFails(t *testing.T) {
	svc := newMockVaultService(state.StatusUnlocked)
	svc.softDeleteErr = errors.New("server refused")
	_, save, _ := startConvert(t, svc, "c-note", api.CipherTypeLogin, 1)
	save(true)
	if c := svc.ciphers["c-new"]; c == nil || c.Type != api.CipherTypeLogin {
		t.Fatalf("created %+v, want the new login", c)
	}
	if svc.ciphers["c-note"].DeletedDate != nil {
		t.Fatal("the note was trashed although the server refused")
	}
}

func TestConvertAsksForMasterPassword(t *testing.T) {
	svc := newMockVaultService(state.StatusUnlocked)
	svc.ciphers["c-note"].Reprompt = 1
	app, m, root := startSecurityApp(t, svc, PlatformHooks{})
	app.Post(func() { m.SelectCipher(root, "c-note") })
	app.WaitFor("id:detail-convert", 2*time.Second)
	app.Post(func() { m.ConvertActive(root, api.CipherTypeLogin) })
	app.Settle()
	app.Answer(1)
	verifyReprompt(app, m)
	app.WaitUntil(2*time.Second, func() bool { return m.EditMode.Get() })
	if d := m.EditDraft.Get(); d.ConvertFrom != "c-note" || !d.Reprompt {
		t.Fatalf("draft = %+v, want the conversion keeping the reprompt", d)
	}
}

func TestConvertBlockedWithAttachments(t *testing.T) {
	svc := newMockVaultService(state.StatusUnlocked)
	svc.ciphers["c-note"].Attachments = []state.Attachment{{ID: "a-1", FileName: "scan.pdf"}}
	app, m, root := startSecurityApp(t, svc, PlatformHooks{})
	app.Post(func() { m.SelectCipher(root, "c-note") })
	app.WaitFor("id:detail-convert", 2*time.Second)
	c := m.ActiveCipher.Get()
	if m.CanConvert(c) {
		t.Fatal("an item with attachments may be converted")
	}
	items := m.convertMenu(root, c)
	if len(items) != 1 || !items[0].Disabled || items[0].Label != locales.In("en").ConvertAttachmentsBlocked() {
		t.Fatalf("menu = %+v, want one disabled line explaining why", items)
	}
	app.Post(func() { m.ConvertActive(root, api.CipherTypeLogin) })
	app.Settle()
	if m.EditMode.Get() {
		t.Fatal("ConvertActive opened the editor for an item with attachments")
	}
}

func TestConvertMenuListsOtherTypes(t *testing.T) {
	svc := newMockVaultService(state.StatusUnlocked)
	app, m, root := startSecurityApp(t, svc, PlatformHooks{})
	app.Post(func() { m.SelectCipher(root, "c-note") })
	app.WaitFor("id:detail-convert", 2*time.Second)
	items := m.convertMenu(root, m.ActiveCipher.Get())
	if len(items) != len(convertTypes)-1 {
		t.Fatalf("menu has %d types, want %d", len(items), len(convertTypes)-1)
	}
	for _, it := range items {
		if it.Disabled || it.Label == locales.In("en").TypeSecureNote() {
			t.Fatalf("menu item %+v: want enabled and not the current type", it)
		}
	}
}

func TestConvertCanKeepPreviousItem(t *testing.T) {
	svc := newMockVaultService(state.StatusUnlocked)
	_, save, _ := startConvert(t, svc, "c-note", api.CipherTypeLogin, 1)
	if svc.creates != 0 || svc.ciphers["c-note"].DeletedDate != nil {
		t.Fatal("opening the conversion changed the vault before saving")
	}
	save(false)
	if c := svc.ciphers["c-new"]; c == nil || c.Type != api.CipherTypeLogin {
		t.Fatalf("created %+v, want the new login", c)
	}
	if svc.ciphers["c-note"].DeletedDate != nil {
		t.Fatal("the note was moved to Trash although the user kept it")
	}
}

func TestConvertOrganizationItemKeepsWritableCollections(t *testing.T) {
	svc := teamVault()
	m, save, _ := startConvert(t, svc, "c-github", api.CipherTypeSecureNote, 1)
	if d := m.EditDraft.Get(); d.OwnerID != "a" {
		t.Fatalf("draft owner %q, want the item's organization", d.OwnerID)
	}
	save(true)
	c, err := svc.GetCipher("c-new")
	if err != nil || c.Type != api.CipherTypeSecureNote || ownerID(c) != "a" || !slices.Equal(c.CollectionIDs, []string{"dev"}) {
		t.Fatalf("created %+v, %v; want an organization note in the writable collection dev", c, err)
	}
	if svc.ciphers["c-github"].DeletedDate == nil {
		t.Fatal("the organization item was not moved to Trash")
	}
}

func TestConvertNeedsWriteAccessToOrganizationItem(t *testing.T) {
	for name, collections := range map[string][]string{"read-only": {"ro"}, "hidden passwords": {"hidden"}} {
		t.Run(name, func(t *testing.T) {
			svc := teamVault()
			svc.ciphers["c-github"].CollectionIDs = collections
			app, m, root := startSecurityApp(t, svc, PlatformHooks{})
			app.Post(func() { m.SelectCipher(root, "c-github") })
			app.WaitFor("id:detail-convert", 2*time.Second)
			c := m.ActiveCipher.Get()
			if m.CanConvert(c) {
				t.Fatal("an item the user cannot edit may be converted")
			}
			for _, it := range m.convertMenu(root, c) {
				if !it.Disabled {
					t.Fatalf("menu item %q is enabled", it.Label)
				}
			}
			app.Post(func() { m.ConvertActive(root, api.CipherTypeSecureNote) })
			app.Settle()
			if len(app.Alerts()) != 0 || m.EditMode.Get() {
				t.Fatal("ConvertActive went ahead for an item the user cannot edit")
			}
		})
	}
}
