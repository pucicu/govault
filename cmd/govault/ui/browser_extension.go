package ui

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
	"github.com/txchen/govault/cmd/govault/locales"
)

// BrowserExtension registers the Firefox helper that the app bundle
// carries (govault-nm) with Firefox.
type BrowserExtension interface {
	// Registration reports whether Firefox uses this app's helper, and
	// otherwise the other helper it is registered to use, if any.
	Registration() BrowserExtensionState
	SetRegistered(on bool) error
}

// BrowserExtensionState is what Settings shows of the registration.
type BrowserExtensionState struct {
	On    bool
	Other string
}

// RefreshBrowserExtension reads the registration off the UI thread.
func (m *AppModel) RefreshBrowserExtension() {
	ext := m.Hooks.BrowserExtension
	if ext == nil {
		return
	}
	go func() {
		st := ext.Registration()
		m.Scope.Post(func() { m.BrowserExtension.Set(st) })
	}()
}

// SetBrowserExtension registers or unregisters the helper.
func (m *AppModel) SetBrowserExtension(on bool) {
	ext := m.Hooks.BrowserExtension
	if ext == nil {
		return
	}
	go func() {
		err := ext.SetRegistered(on)
		st := ext.Registration()
		m.Scope.Post(func() {
			m.BrowserExtension.Set(st)
			if err != nil {
				m.ShowToast(ui.ToastError, locales.FirefoxExtensionFailed(m.Scope), m.errorText(err))
			}
		})
	}()
}

func browserExtensionSection(m *AppModel) core.Node {
	m.RefreshBrowserExtension()
	return section(locales.BrowserSection(m.Scope), core.Dynamic(func(cx *core.Scope) core.Node {
		st := m.BrowserExtension.Get()
		detail := locales.FirefoxExtensionDetail(cx)
		if !st.On && st.Other != "" {
			detail += "\n" + locales.FirefoxExtensionOther(cx, st.Other)
		}
		return card(settingsRow(
			locales.FirefoxExtension(cx),
			detail,
			ui.Switch{
				TestID:   "settings-firefox-extension",
				Label:    locales.FirefoxExtension(cx),
				Checked:  func() bool { return m.BrowserExtension.Get().On },
				OnChange: m.SetBrowserExtension,
			},
		))
	}))
}
