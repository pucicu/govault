package ui

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/txchen/govault/internal/vaultcore/state"
)

type fakeReleases struct {
	rel   OfficialRelease
	calls atomic.Int32
}

func (f *fakeReleases) Latest(context.Context) (OfficialRelease, error) {
	f.calls.Add(1)
	return f.rel, nil
}

func TestCompareVersions(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"0.10.2", "0.10.1", 1},
		{"v0.10.1", "0.10.1", 0},
		{"0.9.9", "0.10.0", -1},
		{"1.0", "0.99.99", 1},
		{"0.10", "0.10.0", 0},
	} {
		if got := compareVersions(tc.a, tc.b); got != tc.want {
			t.Errorf("compareVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func startOfficialApp(t *testing.T, rel *fakeReleases) (*nsgotest.App, *AppModel) {
	t.Helper()
	var model *AppModel
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		model = NewAppModel(cx, newMockVaultService(state.StatusUnlocked), PlatformHooks{OfficialReleases: rel})
		model.MainWinVisible.Set(true)
		return MainWindowView(cx, model)
	}, nsgotest.Size(1100, 760))
	return app, model
}

func TestSelfBuiltCopyAnnouncesOfficialRelease(t *testing.T) {
	rel := &fakeReleases{rel: OfficialRelease{Version: "99.0.0", URL: "https://github.com/txchen/govault/releases/tag/v99.0.0"}}
	app, m := startOfficialApp(t, rel)
	app.Post(func() { m.Route.Set(RouteSettings) })
	app.WaitFor("id:settings-check-official", 2*time.Second)
	if app.Exists("id:settings-check-updates") {
		t.Fatal("the updater's button shows in a self-built copy")
	}
	app.Press("id:settings-check-official")
	app.WaitFor("id:settings-official-page", 2*time.Second)
	if !app.Exists("text:GoVault 99.0.0 is out") {
		t.Fatal("no notice of the new release")
	}
	if m.Prefs.Get().OfficialNotified != "99.0.0" {
		t.Fatalf("notified = %q", m.Prefs.Get().OfficialNotified)
	}

	// The daily search announces a release once, and not at all when off.
	app.Post(func() {
		m.UpdatePrefs(func(p UserPrefs) UserPrefs { p.OfficialChecked = time.Time{}; return p })
		m.CheckOfficialReleaseIfDue()
	})
	app.WaitUntil(2*time.Second, func() bool { return rel.calls.Load() == 2 && !m.OfficialRelease.Get().Checking })
	app.Post(func() { m.CheckOfficialReleaseIfDue() })
	app.Settle()
	if rel.calls.Load() != 2 {
		t.Fatal("searched again within the day")
	}
	app.Press("id:settings-official-checks")
	app.Post(func() {
		m.UpdatePrefs(func(p UserPrefs) UserPrefs { p.OfficialChecked = time.Time{}; return p })
		m.CheckOfficialReleaseIfDue()
	})
	app.Settle()
	if rel.calls.Load() != 2 || m.Prefs.Get().OfficialChecksEnabled() {
		t.Fatal("searched although turned off")
	}
}

func TestOfficialBuildKeepsTheUpdater(t *testing.T) {
	var model *AppModel
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		model = NewAppModel(cx, newMockVaultService(state.StatusUnlocked), PlatformHooks{})
		model.MainWinVisible.Set(true)
		return MainWindowView(cx, model)
	}, nsgotest.Size(1100, 760))
	app.Post(func() { model.Route.Set(RouteSettings) })
	app.WaitFor("id:settings-check-updates", 2*time.Second)
	if app.Exists("id:settings-check-official") {
		t.Fatal("official build shows the self-built search")
	}
}
