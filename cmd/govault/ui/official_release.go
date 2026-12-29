package ui

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
	"github.com/txchen/govault/cmd/govault/locales"
)

// OfficialReleases looks up the newest official GoVault release. A
// self-built copy with its own additions (scripts/build-app-local.sh)
// does not install official packages, which would drop those additions;
// it only says that a new release is out, to be merged and built again.
type OfficialReleases interface {
	Latest(ctx context.Context) (OfficialRelease, error)
}

// OfficialRelease is one official release.
type OfficialRelease struct {
	Version string // without a leading "v", such as 0.10.2
	URL     string // its release page
}

// OfficialReleaseState is what Settings shows of the last search.
type OfficialReleaseState struct {
	Checking bool
	// Newer is the newest release when it is newer than this copy.
	Newer OfficialRelease
	// Current is true after a search that found nothing newer.
	Current bool
	Err     string
}

// officialCheckEvery is how often the background search runs.
const officialCheckEvery = 24 * time.Hour

// CheckOfficialRelease searches for a newer official release. A search the
// user started reports its result in Settings and a notice; one in the
// background announces each newer release once.
func (m *AppModel) CheckOfficialRelease(manual bool) {
	src := m.Hooks.OfficialReleases
	if src == nil || m.OfficialRelease.Get().Checking {
		return
	}
	m.OfficialRelease.Set(OfficialReleaseState{Checking: true})
	running := core.App().Version
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		rel, err := src.Latest(ctx)
		m.Scope.Post(func() {
			m.UpdatePrefs(func(p UserPrefs) UserPrefs { p.OfficialChecked = time.Now(); return p })
			if err != nil {
				m.OfficialRelease.Set(OfficialReleaseState{Err: m.errorText(err)})
				if manual {
					m.ShowToast(ui.ToastError, locales.OfficialCheckFailed(m.Scope), m.errorText(err))
				}
				return
			}
			if compareVersions(rel.Version, running) <= 0 {
				m.OfficialRelease.Set(OfficialReleaseState{Current: true})
				if manual {
					m.ShowToast(ui.ToastSuccess, locales.OfficialUpToDate(m.Scope), "")
				}
				return
			}
			m.OfficialRelease.Set(OfficialReleaseState{Newer: rel})
			if manual || m.Prefs.Get().OfficialNotified != rel.Version {
				m.UpdatePrefs(func(p UserPrefs) UserPrefs { p.OfficialNotified = rel.Version; return p })
				m.ShowToast(ui.ToastInfo, locales.OfficialReleaseOut(m.Scope, rel.Version), locales.OfficialReleaseHowTo(m.Scope))
			}
		})
	}()
}

// CheckOfficialReleaseIfDue runs the background search once a day.
func (m *AppModel) CheckOfficialReleaseIfDue() {
	p := m.Prefs.Get()
	if m.Hooks.OfficialReleases == nil || !p.OfficialChecksEnabled() || time.Since(p.OfficialChecked) < officialCheckEvery {
		return
	}
	m.CheckOfficialRelease(false)
}

// compareVersions compares dotted numeric versions such as 0.10.2; a part
// that is not a number counts as 0.
func compareVersions(a, b string) int {
	pa := strings.Split(strings.TrimPrefix(a, "v"), ".")
	pb := strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := range max(len(pa), len(pb)) {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

// officialReleaseRows replace the updater's row in Settings for a
// self-built copy.
func officialReleaseRows(cx *core.Scope, m *AppModel) []core.Node {
	st := m.OfficialRelease.Get()
	detail := locales.SelfBuiltDetail(cx)
	switch {
	case st.Newer.Version != "":
		detail = locales.OfficialReleaseOut(cx, st.Newer.Version) + "\n" + locales.OfficialReleaseHowTo(cx)
	case st.Current:
		detail += "\n" + locales.OfficialUpToDate(cx)
	case st.Err != "":
		detail += "\n" + locales.OfficialCheckFailed(cx) + ": " + st.Err
	}
	buttons := []core.Node{ui.Button{
		TestID:  "settings-check-official",
		Text:    locales.CheckOfficialRelease(cx),
		Variant: ui.ButtonSecondary,
		Busy:    func() bool { return m.OfficialRelease.Get().Checking },
		OnPress: func() { m.CheckOfficialRelease(true) },
	}}
	if url := st.Newer.URL; url != "" {
		buttons = append(buttons, ui.Button{
			TestID:  "settings-official-page",
			Text:    locales.OpenReleasePage(cx),
			Variant: ui.ButtonSecondary,
			OnPress: func() { m.openOfficialPage(cx, url) },
		})
	}
	return []core.Node{
		settingsRow(
			locales.AppVersion(cx, appVersionLabel(cx)),
			detail,
			core.View{Class: "flex-row items-center gap-2", Children: buttons},
		),
		settingsRow(
			locales.OfficialChecks(cx),
			locales.OfficialChecksDetail(cx),
			ui.Switch{
				TestID:  "settings-official-checks",
				Label:   locales.OfficialChecks(cx),
				Checked: func() bool { return m.Prefs.Get().OfficialChecksEnabled() },
				OnChange: func(on bool) {
					m.UpdatePrefs(func(p UserPrefs) UserPrefs { p.OfficialChecks = &on; return p })
					if on {
						m.CheckOfficialReleaseIfDue()
					}
				},
			},
		),
	}
}

func (m *AppModel) openOfficialPage(cx *core.Scope, url string) {
	if m.Hooks.OpenURL != nil {
		m.Hooks.OpenURL(url)
		return
	}
	cx.OpenURL(url, func(bool) {})
}
