package uri

import (
	"regexp"
	"strings"
)

// Bitwarden's URI match types, as stored in a login URI's match field.
const (
	MatchDomain     = 0
	MatchHost       = 1
	MatchStartsWith = 2
	MatchExact      = 3
	MatchRegex      = 4
	MatchNever      = 5
)

// Matches reports whether page, the address of a web page, matches the
// login URI saved with match type match; nil uses defaultMatch, as
// Bitwarden's "default URI match detection" setting does.
//
// Only http and https pages match: a filler must never offer a login to
// a file:, data: or extension page.
func Matches(saved string, match *int, page string, defaultMatch int) bool {
	p := Parse(page)
	if p == nil || p.Scheme != "http" && p.Scheme != "https" {
		return false
	}
	mode := defaultMatch
	if match != nil {
		mode = *match
	}
	saved = strings.TrimSpace(saved)
	if saved == "" {
		return false
	}
	switch mode {
	case MatchDomain:
		d := Domain(saved)
		return d != "" && d == Domain(page)
	case MatchHost:
		s := Parse(saved)
		if s == nil {
			return false
		}
		return Hostname(saved) == Hostname(page) && effectivePort(s.Scheme, s.Port()) == effectivePort(p.Scheme, p.Port())
	case MatchStartsWith:
		return strings.HasPrefix(page, saved)
	case MatchExact:
		return page == saved
	case MatchRegex:
		re, err := regexp.Compile("(?i)" + saved)
		return err == nil && re.MatchString(page)
	}
	return false
}

func effectivePort(scheme, port string) string {
	if port != "" {
		return port
	}
	if scheme == "https" {
		return "443"
	}
	return "80"
}
