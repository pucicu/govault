package uri

import "testing"

func TestMatches(t *testing.T) {
	m := func(v int) *int { return &v }
	for _, c := range []struct {
		saved string
		match *int
		page  string
		want  bool
	}{
		{"https://github.com", nil, "https://gist.github.com/x", true},
		{"github.com", nil, "https://github.com/login", true},
		{"https://github.com", nil, "https://github.com.evil.example/", false},
		{"https://github.com", nil, "https://notgithub.com/", false},
		{"https://example.co.uk", nil, "https://shop.example.co.uk", true},
		{"https://example.co.uk", nil, "https://other.co.uk", false},
		{"https://github.com", nil, "file:///etc/passwd", false},
		{"https://github.com", nil, "javascript:alert(1)", false},
		{"https://github.com", nil, "moz-extension://abc/popup.html", false},
		{"https://login.example.com", m(MatchHost), "https://login.example.com/a", true},
		{"https://login.example.com", m(MatchHost), "https://www.example.com/a", false},
		{"https://login.example.com:8443", m(MatchHost), "https://login.example.com/a", false},
		{"https://login.example.com:443", m(MatchHost), "https://login.example.com/a", true},
		{"https://example.com/app", m(MatchStartsWith), "https://example.com/app/login", true},
		{"https://example.com/app", m(MatchStartsWith), "https://example.com/other", false},
		{"https://example.com/login", m(MatchExact), "https://example.com/login", true},
		{"https://example.com/login", m(MatchExact), "https://example.com/login?x=1", false},
		{`^https://(a|b)\.example\.com/`, m(MatchRegex), "https://B.example.com/x", true},
		{`^https://(a|b)\.example\.com/`, m(MatchRegex), "https://c.example.com/x", false},
		{`(`, m(MatchRegex), "https://example.com", false},
		{"https://github.com", m(MatchNever), "https://github.com", false},
		{"http://localhost:3000", nil, "http://localhost:3000/x", true},
		{"http://192.168.1.10", nil, "http://192.168.1.10/admin", true},
		{"", nil, "https://example.com", false},
	} {
		if got := Matches(c.saved, c.match, c.page, MatchDomain); got != c.want {
			t.Errorf("Matches(%q, %v, %q) = %v, want %v", c.saved, c.match, c.page, got, c.want)
		}
	}
}
