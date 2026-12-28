package main

import (
	"slices"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/txchen/govault/cmd/govault/locales"
)

// settingsMenu is the app menu's Settings item on macOS. Open runs when it
// is chosen; Available, read inside the menu's effect, says whether it is
// enabled, so the menu follows it as it changes.
type settingsMenu struct {
	Open      func()
	Available func() bool
}

// installApplicationMenu sets the menu bar for goos, again in each
// language the app shows as it changes. accounts, when not nil, gives the
// items of an Account menu, which is left out while it gives none.
func installApplicationMenu(app *core.Scope, goos string, checkUpdates func(), settings *settingsMenu, accounts func() []desktop.MenuItem) {
	app.Effect(func() {
		msgs := locales.For(app)
		menu := applicationMenu(msgs, goos, checkUpdates, settings)
		if accounts != nil {
			if items := accounts(); len(items) > 0 {
				at := len(menu)
				if goos == "darwin" {
					at-- // before the Window menu
				}
				menu = slices.Insert(menu, at, desktop.MenuItem{Label: msgs.Account(), Items: items})
			}
		}
		desktop.SetApplicationMenu(app, menu)
	})
}

// applicationMenu is the menu bar for goos, in the language of msgs. Check for Updates does not depend
// on the vault, so it works while logged out or locked and without the
// tray icon.
//
// On macOS it keeps the standard app, Edit and Window menus and their
// system shortcuts. The edit roles have no handlers of their own, so they go
// down the responder chain exactly as NSGo's default menu does. Elsewhere the
// window draws the menu bar itself; it stays hidden until Alt (see
// OpenMainWindow), so it only offers the app items.
//
// settings, when not nil, adds Settings… with ⌘, after About on macOS, as
// macOS apps place it.
func applicationMenu(msgs locales.Messages, goos string, checkUpdates func(), settings *settingsMenu) []desktop.MenuItem {
	update := desktop.MenuItem{Label: msgs.CheckForUpdatesMenu(), OnSelect: checkUpdates}
	if goos != "darwin" {
		return []desktop.MenuItem{{Label: "GoVault", Items: []desktop.MenuItem{
			update,
			{Separator: true},
			{Role: desktop.MenuQuit},
		}}}
	}
	app := []desktop.MenuItem{{Role: desktop.MenuAbout}, {Separator: true}}
	if settings != nil {
		app = append(app, desktop.MenuItem{
			Label:    msgs.SettingsMenu(),
			Shortcut: "mod+,",
			Disabled: settings.Available != nil && !settings.Available(),
			OnSelect: settings.Open,
		}, desktop.MenuItem{Separator: true})
	}
	return []desktop.MenuItem{
		{Label: "GoVault", Items: append(app, []desktop.MenuItem{
			update,
			{Separator: true},
			{Role: desktop.MenuHide},
			{Role: desktop.MenuHideOthers},
			{Role: desktop.MenuShowAll},
			{Separator: true},
			{Role: desktop.MenuQuit},
		}...)},
		{Label: msgs.EditMenu(), Items: []desktop.MenuItem{
			{Role: desktop.MenuUndo},
			{Role: desktop.MenuRedo},
			{Separator: true},
			{Role: desktop.MenuCut},
			{Role: desktop.MenuCopy},
			{Role: desktop.MenuPaste},
			{Role: desktop.MenuSelectAll},
		}},
		{Label: msgs.WindowMenu(), Role: desktop.MenuWindowMenu, Items: []desktop.MenuItem{
			{Role: desktop.MenuMinimize},
			{Role: desktop.MenuZoom},
			{Separator: true},
			{Role: desktop.MenuClose},
		}},
	}
}
