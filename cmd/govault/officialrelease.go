package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/updater"
	"github.com/txchen/govault/cmd/govault/ui"
)

// officialReleasesURL is the newest release of the official GoVault
// (nsgo.yaml's release.github), as GitHub's API reports it.
const officialReleasesURL = "https://api.github.com/repos/txchen/govault/releases/latest"

// githubReleases looks up official releases for a self-built copy.
type githubReleases struct {
	client *http.Client
	url    string
}

func newGitHubReleases() *githubReleases {
	return &githubReleases{client: &http.Client{Timeout: 30 * time.Second}, url: officialReleasesURL}
}

func (g *githubReleases) Latest(ctx context.Context) (ui.OfficialRelease, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.url, nil)
	if err != nil {
		return ui.OfficialRelease{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "GoVault")
	resp, err := g.client.Do(req)
	if err != nil {
		return ui.OfficialRelease{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ui.OfficialRelease{}, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	var rel struct {
		Tag        string `json:"tag_name"`
		URL        string `json:"html_url"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rel); err != nil {
		return ui.OfficialRelease{}, err
	}
	version := strings.TrimPrefix(rel.Tag, "v")
	if version == "" || rel.Draft || rel.Prerelease {
		return ui.OfficialRelease{}, errors.New("GitHub named no release")
	}
	// Only GitHub's own pages are opened.
	if !strings.HasPrefix(rel.URL, "https://github.com/") {
		rel.URL = ""
	}
	return ui.OfficialRelease{Version: version, URL: rel.URL}, nil
}

// checkForUpdates runs the updater, or in a self-built copy the search for
// official releases, shown in Settings.
func (s *DesktopShell) checkForUpdates() {
	if s.model != nil && s.model.Hooks.OfficialReleases != nil {
		s.OpenMainWindow()
		s.model.OpenSettings()
		s.model.CheckOfficialRelease(true)
		return
	}
	updater.Check(s.scope)
}

// watchOfficialReleases runs the daily search while the app is open.
func (s *DesktopShell) watchOfficialReleases() {
	if s.model == nil || s.model.Hooks.OfficialReleases == nil {
		return
	}
	s.model.CheckOfficialReleaseIfDue()
	t := time.NewTicker(time.Hour)
	s.scope.Cleanup(t.Stop)
	go func() {
		for range t.C {
			s.scope.Post(s.model.CheckOfficialReleaseIfDue)
		}
	}()
}
