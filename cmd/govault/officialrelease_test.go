package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGitHubReleases(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		version    string
		url        string
		fails      bool
	}{
		{name: "release", status: 200, body: `{"tag_name":"v0.10.2","html_url":"https://github.com/txchen/govault/releases/tag/v0.10.2"}`, version: "0.10.2", url: "https://github.com/txchen/govault/releases/tag/v0.10.2"},
		{name: "foreign page", status: 200, body: `{"tag_name":"v0.10.2","html_url":"https://evil.example/"}`, version: "0.10.2"},
		{name: "prerelease", status: 200, body: `{"tag_name":"v0.11.0","prerelease":true}`, fails: true},
		{name: "rate limit", status: 403, body: `{}`, fails: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("User-Agent") != "GoVault" {
					t.Errorf("User-Agent %q", r.Header.Get("User-Agent"))
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			g := newGitHubReleases()
			g.url = srv.URL
			rel, err := g.Latest(t.Context())
			if tc.fails {
				if err == nil {
					t.Fatalf("no error, got %+v", rel)
				}
				return
			}
			if err != nil || rel.Version != tc.version || rel.URL != tc.url {
				t.Fatalf("got %+v, %v", rel, err)
			}
		})
	}
}
