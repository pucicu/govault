package ui

import (
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/txchen/govault/internal/vaultcore/state"
)

type fakeBrowserExtension struct {
	mu    sync.Mutex
	state BrowserExtensionState
	calls []bool
}

func (f *fakeBrowserExtension) Registration() BrowserExtensionState {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state
}

func (f *fakeBrowserExtension) SetRegistered(on bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, on)
	f.state = BrowserExtensionState{On: on}
	return nil
}

func (f *fakeBrowserExtension) on() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state.On
}

func TestSettingsRegistersTheFirefoxHelper(t *testing.T) {
	ext := &fakeBrowserExtension{state: BrowserExtensionState{Other: "/Users/a/dev/govault-nm"}}
	var model *AppModel
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		model = NewAppModel(cx, newMockVaultService(state.StatusUnlocked), PlatformHooks{BrowserExtension: ext})
		model.MainWinVisible.Set(true)
		return MainWindowView(cx, model)
	}, nsgotest.Size(1100, 760))
	app.Post(func() { model.Route.Set(RouteSettings) })
	app.WaitFor("id:settings-firefox-extension", 2*time.Second)
	app.WaitUntil(2*time.Second, func() bool { return app.Exists("text:Firefox currently uses another helper: /Users/a/dev/govault-nm") })

	app.Press("id:settings-firefox-extension")
	app.WaitUntil(2*time.Second, func() bool { return model.BrowserExtension.Get().On })
	app.Press("id:settings-firefox-extension")
	app.WaitUntil(2*time.Second, func() bool { return !model.BrowserExtension.Get().On })
	if ext.on() {
		t.Fatal("still registered")
	}
}

func TestNoFirefoxSettingWithoutTheHelper(t *testing.T) {
	var model *AppModel
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		model = NewAppModel(cx, newMockVaultService(state.StatusUnlocked), PlatformHooks{})
		model.MainWinVisible.Set(true)
		return MainWindowView(cx, model)
	}, nsgotest.Size(1100, 760))
	app.Post(func() { model.Route.Set(RouteSettings) })
	app.WaitFor("id:settings-export", 2*time.Second)
	if app.Exists("id:settings-firefox-extension") {
		t.Fatal("Firefox setting shown without a bundled helper")
	}
}
