package app

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// workdays counts Monday-to-Friday dates in (published, run], skipping holidays (YYYY-MM-DD), in local time.
func workdays(published, run time.Time, holidays map[string]bool) int {
	p := dateOf(published)
	r := dateOf(run)
	n := 0
	for d := p.AddDate(0, 0, 1); !d.After(r); d = d.AddDate(0, 0, 1) {
		if wd := d.Weekday(); wd == time.Saturday || wd == time.Sunday || holidays[d.Format("2006-01-02")] {
			continue
		}
		n++
	}
	return n
}

// eligible: the publish date is known and at least n working days have passed.
func eligible(published, run time.Time, n int, holidays map[string]bool) bool {
	return !published.IsZero() && workdays(published, run, holidays) >= n
}

// eligibleFrom is the first date on which a version published at p becomes eligible.
func eligibleFrom(p time.Time, n int, holidays map[string]bool) time.Time {
	d := dateOf(p)
	for workdays(p, d, holidays) < n {
		d = d.AddDate(0, 0, 1)
	}
	return d
}

func dateOf(t time.Time) time.Time {
	t = t.In(time.Local)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local)
}

var tokenRE = regexp.MustCompile(`\d+|[A-Za-z]+`)

// compareVersions orders dotted versions. A pre-release marker sorts before the release (1.0rc1 < 1.0,
// 1.0-beta < 1.0); any other suffix sorts after it (tmux 3.8a > 3.8, 2.9.0.post0 > 2.9.0).
func compareVersions(a, b string) int {
	ta, tb := tokenRE.FindAllString(a, -1), tokenRE.FindAllString(b, -1)
	for i := 0; i < len(ta) || i < len(tb); i++ {
		switch {
		case i >= len(ta):
			if preMarker(tb, i) {
				return 1
			}
			return -1
		case i >= len(tb):
			if preMarker(ta, i) {
				return -1
			}
			return 1
		}
		x, y := ta[i], tb[i]
		switch {
		case isNum(x) && isNum(y):
			if c := cmpNum(x, y); c != 0 {
				return c
			}
		case isNum(x):
			return 1
		case isNum(y):
			return -1
		default:
			if c := strings.Compare(strings.ToLower(x), strings.ToLower(y)); c != 0 {
				return c
			}
		}
	}
	return 0
}

// preMarker: tokens[i] starts a pre-release (alpha, beta, rc, dev, pre; a/b/c only before a number).
func preMarker(tokens []string, i int) bool {
	switch strings.ToLower(tokens[i]) {
	case "alpha", "beta", "rc", "dev", "pre", "preview", "canary", "next":
		return true
	case "a", "b", "c":
		return i+1 < len(tokens) && isNum(tokens[i+1])
	}
	return false
}

func isNum(s string) bool { return s != "" && s[0] >= '0' && s[0] <= '9' }

func cmpNum(x, y string) int {
	x, y = strings.TrimLeft(x, "0"), strings.TrimLeft(y, "0")
	if len(x) != len(y) {
		if len(x) < len(y) {
			return -1
		}
		return 1
	}
	return strings.Compare(x, y)
}

var (
	semverPre = regexp.MustCompile(`-`)
	pep440Pre = regexp.MustCompile(`(?i)\d(a|b|c|rc|alpha|beta|pre|preview|dev)\d*`)
)

// stable reports whether a version is a final release (npm: no "-" suffix; PyPI: no a/b/rc/dev).
func stable(v, ecosystem string) bool {
	if ecosystem == "npm" {
		return !semverPre.MatchString(v)
	}
	return !pep440Pre.MatchString(v)
}

// brewVersion drops Homebrew's revision (_1) and the cask build part after a comma.
func brewVersion(v string) string {
	if i := strings.IndexByte(v, ','); i >= 0 {
		v = v[:i]
	}
	if i := strings.LastIndexByte(v, '_'); i > 0 {
		if _, err := strconv.Atoi(v[i+1:]); err == nil {
			v = v[:i]
		}
	}
	return v
}
