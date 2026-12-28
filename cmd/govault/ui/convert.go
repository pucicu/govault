package ui

import (
	"context"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/ui"
	"github.com/txchen/govault/cmd/govault/locales"
	"github.com/txchen/govault/internal/vaultcore/api"
	"github.com/txchen/govault/internal/vaultcore/state"
)

// convertTypes are the types an item can be converted to, in the order the
// editor lists them.
var convertTypes = []api.CipherType{
	api.CipherTypeLogin, api.CipherTypeSecureNote, api.CipherTypeCard, api.CipherTypeIdentity,
	api.CipherTypeSSHKey, api.CipherTypeBankAccount, api.CipherTypeDriversLicense, api.CipherTypePassport,
}

// CanConvert reports whether c may be converted to another type.
//
// Neither Bitwarden nor Vaultwarden changes the type of an existing item:
// Bitwarden keeps the old type and rejects the request, Vaultwarden stores
// the new data under the old type. A conversion therefore creates a new
// item and then offers to move c to Trash, which needs write access to c
// and to its owner. Attachments would stay behind with c, so items with attachments
// are not converted.
func (m *AppModel) CanConvert(c *state.Cipher) bool {
	return c != nil && c.ID != "" && c.ValidRecordBody() && c.DeletedDate == nil && len(c.Attachments) == 0 &&
		!m.EditMode.Get() && m.writesAllowed() && m.canEditItem(c) && !m.PasswordHidden(c)
}

// convertMenu is the Convert To submenu for c: one item per other type, or
// a disabled line saying why c cannot be converted.
func (m *AppModel) convertMenu(cx *core.Scope, c *state.Cipher) []desktop.MenuItem {
	if c != nil && len(c.Attachments) > 0 {
		return []desktop.MenuItem{{Label: locales.ConvertAttachmentsBlocked(cx), Disabled: true}}
	}
	can := m.CanConvert(c)
	var items []desktop.MenuItem
	for _, t := range convertTypes {
		if c != nil && t == c.Type {
			continue
		}
		items = append(items, desktop.MenuItem{
			Label:    CipherTypeLabel(cx, t),
			Disabled: !can,
			OnSelect: func() { m.ConvertActive(cx, t) },
		})
	}
	return items
}

// convertLoses reports whether converting c drops data: the fields of its
// type (a secure note has none), its password history, passkeys and
// custom fields linked to fields of its type.
func convertLoses(c *state.Cipher) bool {
	if c.Type != api.CipherTypeSecureNote || len(c.PasswordHistory) > 0 {
		return true
	}
	for _, f := range c.Fields {
		if f.LinkedID != nil {
			return true
		}
	}
	return false
}

// ConvertActive asks to convert the selected item to t and, once
// confirmed and after a master password reprompt where the item asks for
// one, opens the editor on the new item. Saving it creates the item; then
// askTrashConverted asks whether to keep the old one.
func (m *AppModel) ConvertActive(cx *core.Scope, t api.CipherType) {
	c := m.ActiveCipher.Get()
	if !m.CanConvert(c) || c.Type == t {
		return
	}
	m.ResetIdleTimer()
	msg := locales.ConvertMessage(cx, CipherTypeLabel(cx, t))
	if convertLoses(c) {
		msg += "\n\n" + locales.ConvertLosesData(cx, CipherTypeLabel(cx, c.Type))
	}
	cx.ShowAlert(core.AlertConfig{
		Title:   locales.ConvertTitle(cx, c.Name, CipherTypeLabel(cx, t)),
		Message: msg,
		Actions: []core.AlertAction{
			{Label: locales.Cancel(cx), Role: core.AlertCancel},
			{Label: locales.ConvertAction(cx), Role: core.AlertDefault},
		},
		Cancelable: true,
	}, func(idx int) {
		if idx != 1 {
			return
		}
		// Converting shows and rewrites the item, so it asks as editing does.
		m.GateReprompt(cx, c, RepromptEditItem, func() {
			if m.CanConvert(c) {
				m.openConversion(c, t)
			}
		})
	})
}

// openConversion opens the editor on c.ConvertedTo(t), with the values
// the notes label filled in.
func (m *AppModel) openConversion(c *state.Cipher, t api.CipherType) {
	draft := draftFromCipher(c.ConvertedTo(t))
	draft.IsNew = true
	draft.ConvertFrom = c.ID
	if t == api.CipherTypeLogin {
		draft.URIs = []EditURIDraft{{URI: ""}}
	}
	// Values the notes label, as "IBAN: …", are offered in the new
	// fields; the user checks them before saving, and the notes stay.
	suggested := suggestFromNotes(draft, c.Notes, draft.Fields)
	m.openDraft(draft)
	m.EditDirty.Set(true)
	m.EditError.Set("")
	m.EditMode.Set(true)
	if suggested > 0 {
		m.ShowToast(ui.ToastInfo, locales.ConvertSuggested(m.Scope, suggested), locales.ConvertSuggestedDetail(m.Scope))
	}
}

// askTrashConverted asks, once the converted item is saved, whether to keep
// the item it was converted from or move that one to Trash. Keeping is the
// default, so nothing is removed without the user choosing it.
func (m *AppModel) askTrashConverted(cx *core.Scope, draft *EditDraft) {
	typeLabel := CipherTypeLabel(m.Scope, draft.Type)
	oldID, gen := draft.ConvertFrom, m.LockGeneration()
	cx.ShowAlert(core.AlertConfig{
		Title:   locales.ConvertKeepTitle(cx),
		Message: locales.ConvertKeepMessage(cx, draft.Name, typeLabel),
		Actions: []core.AlertAction{
			{Label: locales.ConvertKeepAction(cx), Role: core.AlertCancel},
			{Label: locales.MoveToTrash(cx), Role: core.AlertDestructive},
		},
		Cancelable: true,
	}, func(idx int) {
		if !m.StillUnlocked(gen) {
			return
		}
		if idx != 1 {
			m.ShowToast(ui.ToastSuccess, locales.ConvertDone(m.Scope, typeLabel), locales.ConvertKeptDetail(m.Scope))
			return
		}
		ctx, cancel, err := m.Core.SessionContext(context.Background())
		if err != nil {
			m.ShowToast(ui.ToastWarning, locales.ConvertTrashFailed(m.Scope), m.errorText(err))
			return
		}
		go func() {
			defer cancel()
			err := m.Core.SoftDeleteCipher(ctx, oldID)
			m.Scope.Post(func() {
				if !m.StillUnlocked(gen) {
					return
				}
				m.RefreshVaultData()
				if err != nil {
					m.ShowToast(ui.ToastWarning, locales.ConvertTrashFailed(m.Scope), m.errorText(err))
					return
				}
				m.ShowToast(ui.ToastSuccess, locales.ConvertDone(m.Scope, typeLabel), locales.ConvertDoneDetail(m.Scope))
			})
		}()
	})
}
