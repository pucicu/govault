package state

import (
	"errors"
	"slices"
	"testing"

	"github.com/txchen/govault/internal/fakeserver"
	"github.com/txchen/govault/internal/vaultcore/api"
)

// A conversion saves c.ConvertedTo as a new item, then the caller may move
// the old one to Trash. These tests run it against the fake server.

func TestConvertedToKeepsSharedDataOnly(t *testing.T) {
	folder, org := "f", "o"
	linked := 100
	c := &Cipher{
		ID: "old", Type: api.CipherTypeLogin, Name: "n", Notes: "notes", FolderID: &folder, Favorite: true, Reprompt: 1,
		OrganizationID: &org, CollectionIDs: []string{"a"}, Key: new("key"),
		Login:           &Login{Username: "u", Password: "p"},
		Fields:          []CustomField{{Name: "kept", Value: "v"}, {Name: "linked", Type: 3, LinkedID: &linked}},
		PasswordHistory: []PasswordHistoryEntry{{Password: "old"}},
		Attachments:     []Attachment{{ID: "att"}},
	}
	got := c.ConvertedTo(api.CipherTypeBankAccount)
	if got.ID != "" || got.Key != nil || got.Login != nil || got.BankAccount == nil || got.Type != api.CipherTypeBankAccount {
		t.Fatalf("converted item = %+v", got)
	}
	if got.Name != "n" || got.Notes != "notes" || *got.FolderID != "f" || !got.Favorite || got.Reprompt != 1 || *got.OrganizationID != "o" || !slices.Equal(got.CollectionIDs, []string{"a"}) {
		t.Fatalf("shared data lost: %+v", got)
	}
	if len(got.Fields) != 1 || got.Fields[0].Name != "kept" || got.PasswordHistory != nil || got.Attachments != nil {
		t.Fatalf("fields %+v, history %+v, attachments %+v", got.Fields, got.PasswordHistory, got.Attachments)
	}
	if c.Login == nil || len(c.Fields) != 2 || c.ID != "old" {
		t.Fatal("ConvertedTo changed the original item")
	}
	if !got.ValidRecordBody() {
		t.Fatal("the converted item has no body of its type")
	}
}

func TestConvertPersonalNoteOnServer(t *testing.T) {
	s, srv := teamVault(t, nil)
	ctx := t.Context()
	note, err := s.GetCipher(fakeserver.ItemNote)
	if err != nil || note.Type != api.CipherTypeSecureNote {
		t.Fatalf("note = %+v, %v", note, err)
	}
	draft := note.ConvertedTo(api.CipherTypeBankAccount)
	draft.BankAccount.IBAN = "DE89370400440532013000"
	created, err := s.SaveCipher(ctx, draft)
	if err != nil {
		t.Fatal(err)
	}
	if created.ID == note.ID || created.Type != api.CipherTypeBankAccount || created.BankAccount.IBAN != "DE89370400440532013000" || created.Name != note.Name || created.Notes != note.Notes {
		t.Fatalf("created %+v", created)
	}
	if stored := srv.Item(created.ID); stored == nil || int(stored["type"].(float64)) != int(api.CipherTypeBankAccount) {
		t.Fatalf("server holds %+v", stored)
	}
	if old := srv.Item(note.ID); old == nil || old["deletedDate"] != nil || int(old["type"].(float64)) != int(api.CipherTypeSecureNote) {
		t.Fatal("saving the converted item changed the old one")
	}
	if err := s.SoftDeleteCipher(ctx, note.ID); err != nil {
		t.Fatal(err)
	}
	if old := srv.Item(note.ID); old == nil || old["deletedDate"] == nil {
		t.Fatal("the old item is not in Trash on the server")
	}
}

func TestConvertOrganizationItemOnServer(t *testing.T) {
	s, srv := teamVault(t, nil)
	ctx := t.Context()
	item, err := s.GetCipher(shared)
	if err != nil {
		t.Fatal(err)
	}
	created, err := s.SaveCipher(ctx, item.ConvertedTo(api.CipherTypeSecureNote))
	if err != nil {
		t.Fatal(err)
	}
	if created.Type != api.CipherTypeSecureNote || !sameOrg(created.OrganizationID, item.OrganizationID) || !slices.Equal(created.CollectionIDs, []string{eng}) || created.Key == nil {
		t.Fatalf("created %+v, want an organization note in %s with its own key", created, eng)
	}
	if created.Name != item.Name {
		t.Fatalf("name %q, want %q", created.Name, item.Name)
	}
	if srv.Count(func(r fakeserver.Request) bool { return r.Method == "POST" && r.Path == "/api/ciphers/create" }) != 1 {
		t.Fatal("the organization item was not created through the organization route")
	}
	if err := s.SoftDeleteCipher(ctx, item.ID); err != nil {
		t.Fatal(err)
	}
}

func TestConvertFailureLeavesOldItem(t *testing.T) {
	s, srv := teamVault(t, nil)
	ctx := t.Context()
	srv.Configure(func(c *fakeserver.Config) { c.OrganizationWriteFails = true })
	sharedItem, err := s.GetCipher(shared)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveCipher(ctx, sharedItem.ConvertedTo(api.CipherTypeCard)); err == nil {
		t.Fatal("the failing create reported success")
	}
	if old := srv.Item(shared); old == nil || old["deletedDate"] != nil {
		t.Fatal("a failed conversion touched the old item")
	}
	if got, _ := s.GetCipher(shared); got.Type != api.CipherTypeLogin || got.DeletedDate != nil {
		t.Fatalf("local item after the failure = %+v", got)
	}
}

func TestConvertInPlaceIsRefusedBeforeTheServer(t *testing.T) {
	s, srv := teamVault(t, nil)
	note, err := s.GetCipher(fakeserver.ItemNote)
	if err != nil {
		t.Fatal(err)
	}
	before := cipherWrites(srv)
	changed := note.ConvertedTo(api.CipherTypeLogin)
	changed.ID = note.ID
	if _, err := s.SaveCipher(t.Context(), changed); !errors.Is(err, ErrInvalidCipherBody) {
		t.Fatalf("in-place type change = %v, want ErrInvalidCipherBody", err)
	}
	if cipherWrites(srv) != before {
		t.Fatal("the refused type change reached the server")
	}
}
