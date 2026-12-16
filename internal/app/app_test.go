package app

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func d(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", s, time.Local)
	if err != nil {
		panic(err)
	}
	return t
}

func TestEligibleWorkingDays(t *testing.T) {
	cases := []struct {
		pub, run string
		want     bool
	}{
		{"2026-12-07 23:00", "2026-12-09 08:00", false}, // Mon → Wed: 2 working days
		{"2026-12-07 23:00", "2026-12-10 08:00", true},  // Mon → Thu: 3 days
		{"2026-12-10 10:00", "2026-12-14 08:00", false}, // Thu → Mon: Fri, Mon
		{"2026-12-10 10:00", "2026-12-15 08:00", true},  // Thu → Tue: 5 days
		{"2026-12-11 10:00", "2026-12-15 08:00", false}, // Fri → Tue: Mon, Tue
		{"2026-12-11 10:00", "2026-12-16 08:00", true},  // Fri → Wed: 5 days
		{"2026-12-12 10:00", "2026-12-16 08:00", true},  // Sat → Wed: Mon, Tue, Wed
	}
	for _, c := range cases {
		if got := eligible(d(c.pub), d(c.run), 3, nil); got != c.want {
			t.Errorf("%s → %s: got %v, want %v", c.pub, c.run, got, c.want)
		}
	}
	if eligible(time.Time{}, d("2026-12-16 08:00"), 3, nil) {
		t.Error("unknown publish date must never be eligible")
	}
	hol := map[string]bool{"2026-12-09": true}
	if eligible(d("2026-12-07 23:00"), d("2026-12-10 08:00"), 3, hol) {
		t.Error("holiday must not count")
	}
	if got := eligibleFrom(d("2026-12-10 10:00"), 3, nil).Format("2006-01-02"); got != "2026-12-15" {
		t.Errorf("eligibleFrom = %s", got)
	}
}

func TestCompareVersions(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"1.10.0", "1.9.9", 1}, {"2.1.1", "2.1.1", 0}, {"1.0rc1", "1.0", -1}, {"3.8a", "3.8", 1}, {"1.0.0-beta", "1.0.0", -1}, {"2.9.0.post0", "2.9.0", 1},
		{"2026.11.20", "2026.7.22", 1}, {"0.13.14", "0.12.18", 1}, {"3.5.10", "3.6.4", -1},
	} {
		if got := compareVersions(c.a, c.b); got != c.want {
			t.Errorf("compare(%s,%s) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
	if stable("12.0.0-beta.1", "npm") || !stable("12.2.3", "npm") || stable("2.0rc1", "pip") || !stable("2.9.0.post0", "pip") {
		t.Error("stable() misclassifies")
	}
	if brewVersion("4.1.1_1") != "4.1.1" || brewVersion("1.2,abc") != "1.2" || brewVersion("2026-12-03") != "2026-12-03" {
		t.Error("brewVersion")
	}
}

func testApp() *app {
	return &app{now: func() time.Time { return d("2026-12-11 08:00") }, cfg: Config{CooldownWorkdays: 3}, holds: map[string]string{}}
}

func TestPickNewestEligible(t *testing.T) {
	a := testApp()
	cands := []candidate{
		{"1.0.0", d("2026-11-01 10:00")}, {"1.1.0", d("2026-12-01 10:00")},
		{"1.2.0-beta.1", d("2026-12-02 10:00")}, {"1.2.0", d("2026-12-10 10:00")},
	}
	c, ok := a.pick("1.0.0", "1.2.0", "npm", cands)
	if !ok || c.Version != "1.1.0" {
		t.Fatalf("pick = %v %v, want 1.1.0", c, ok)
	}
	if _, ok := a.pick("1.1.0", "1.2.0", "npm", cands); ok {
		t.Error("nothing newer is eligible")
	}
}

func TestBlockingDep(t *testing.T) {
	deps := map[string][]string{"jpeg-xl": {"libpng", "openexr"}, "openexr": {"libdeflate"}}
	pending := map[string]bool{"jpeg-xl": true, "openexr": true, "libdeflate": true}
	ok := map[string]bool{"jpeg-xl": true, "openexr": true, "libdeflate": false}
	if got := blockingDep("jpeg-xl", deps, pending, ok); got != "libdeflate" {
		t.Errorf("blockingDep = %q", got)
	}
	ok["libdeflate"] = true
	if got := blockingDep("jpeg-xl", deps, pending, ok); got != "" {
		t.Errorf("blockingDep = %q, want none", got)
	}
}

type fakeRunner struct{ out map[string]string }

func (f fakeRunner) Run(name string, args ...string) (string, int, error) {
	key := name + " " + strings.Join(args, " ")
	for k, v := range f.out {
		if strings.HasPrefix(key, k) {
			return v, 0, nil
		}
	}
	return "", 1, nil
}

func (f fakeRunner) Stream(_ []string, _ string, _ ...string) (int, error) { return 0, nil }

const commits = `[
 {"commit":{"message":"awscli: update 2.43.6 bottle.","committer":{"date":"2026-12-11T07:55:38Z"}}},
 {"commit":{"message":"awscli 2.43.6\n\nSigned-off-by: x","committer":{"date":"2026-12-09T20:49:45Z"}}},
 {"commit":{"message":"awscli 2.43.5","committer":{"date":"2026-12-08T10:00:00Z"}}}]`

func TestBrewPublishedUsesVersionCommit(t *testing.T) {
	a := testApp()
	a.runner = fakeRunner{out: map[string]string{"gh api repos/Homebrew/homebrew-core/commits": commits}}
	s := brewSource{"Homebrew/homebrew-core", "Formula/a/awscli.rb", "awscli"}
	if got := a.brewPublished(s, "2.43.6").UTC().Format(time.RFC3339); got != "2026-12-09T20:49:45Z" {
		t.Errorf("version commit: %s", got)
	}
	if got := a.brewPublished(s, "").UTC().Format(time.RFC3339); got != "2026-12-11T07:55:38Z" {
		t.Errorf("revision falls back to newest commit: %s", got)
	}
	if got := a.brewPublished(s, "2.43"); got.UTC().Format(time.RFC3339) != "2026-12-11T07:55:38Z" {
		t.Errorf("2.43 must not match 2.43.6: %s", got)
	}
	if tapRepo("homebrew/core") != "Homebrew/homebrew-core" || tapRepo("lidow/tap") != "lidow/homebrew-tap" {
		t.Error("tapRepo")
	}
}

func TestPlanNamesEveryPipPackage(t *testing.T) {
	items := []Item{
		{Source: "brew", Name: "git", Action: "upgrade", Target: "2.56.1"},
		{Source: "brew", Name: "gh", Action: "hold"},
		{Source: "cask", Name: "claude-code", Action: "upgrade", Target: "2.1.332"},
		{Source: "npm", Name: "npm", Action: "upgrade", Target: "12.2.3"},
		{Source: "pip", Name: "boto3", Installed: "1.41.0", Action: "upgrade", Target: "1.44.21", Python: "/py"},
		{Source: "pip", Name: "ruff", Installed: "0.17.6", Action: "hold", Python: "/py"},
	}
	var got []string
	for _, s := range plan(items) {
		got = append(got, s.String())
		if s.Argv[0] == "brew" && !strings.Contains(strings.Join(s.Env, " "), "HOMEBREW_NO_ASK=1") {
			t.Errorf("%s must run without brew's confirmation prompt", s)
		}
	}
	want := []string{
		"brew upgrade --formula git",
		"brew upgrade --cask claude-code",
		"npm install -g npm@12.2.3",
		"/py -m pip install --upgrade --disable-pip-version-check 'boto3<=1.44.21' ruff==0.17.6",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("plan:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestCaskApps(t *testing.T) {
	raw := `{"token":"zoom","artifacts":[{"uninstall":[{"delete":["/Applications/zoom.us.app","/Library/x.plugin"]}]},{"pkg":["z.pkg"]},{"zap":[{"trash":["/Applications/Old.app"]}]}]}`
	var c brewCask
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(c.apps(), ","); got != "zoom.us.app" {
		t.Errorf("apps = %q", got)
	}
	raw = `{"token":"iterm2","artifacts":[{"app":["iTerm.app"],"target":"/Applications/iTerm.app"}]}`
	c = brewCask{}
	json.Unmarshal([]byte(raw), &c)
	if got := strings.Join(c.apps(), ","); got != "iTerm.app" {
		t.Errorf("apps = %q", got)
	}
}

func TestEasterDates(t *testing.T) {
	for y, want := range map[int][2]string{2025: {"2025-04-20", "2025-04-20"}, 2026: {"2026-04-05", "2026-04-12"}, 2027: {"2027-03-28", "2027-05-02"}} {
		if got := westernEaster(y).Format("2006-01-02"); got != want[0] {
			t.Errorf("western %d = %s", y, got)
		}
		if got := orthodoxEaster(y).Format("2006-01-02"); got != want[1] {
			t.Errorf("orthodox %d = %s", y, got)
		}
	}
}

func TestGeneratedHolidays(t *testing.T) {
	got := map[string][]string{}
	for _, h := range generateHolidays([]int{2026, 2027}) {
		got[h.Date] = h.Countries
	}
	has := func(date, country string) bool {
		for _, c := range got[date] {
			if c == country {
				return true
			}
		}
		return false
	}
	for _, c := range []struct{ date, country string }{
		{"2026-01-19", "US"}, {"2026-11-26", "US"}, {"2026-07-03", "US"}, {"2027-12-24", "US"}, {"2027-12-31", "US"},
		{"2026-04-03", "GB"}, {"2026-12-28", "GB"}, {"2027-12-27", "GB"}, {"2027-12-28", "GB"}, {"2026-08-31", "GB"},
		{"2026-05-14", "FR"}, {"2026-05-25", "DE"}, {"2026-04-27", "NL"}, {"2027-04-27", "NL"},
		{"2026-03-03", "BG"}, {"2026-04-10", "BG"}, {"2026-04-13", "BG"}, {"2026-05-25", "BG"}, {"2026-09-07", "BG"},
		{"2027-12-27", "BG"}, {"2027-12-28", "BG"}, {"2027-05-03", "BG"},
	} {
		if !has(c.date, c.country) {
			t.Errorf("missing %s %s (have %v)", c.country, c.date, got[c.date])
		}
	}
}

func TestHolidayWarningAndBlock(t *testing.T) {
	a := testApp()
	if a.holidayWarning() == "" {
		t.Error("no holidays must warn")
	}
	a.cfg.Holiday = []Holiday{{Date: "2026-12-24"}}
	if a.holidayWarning() != "" {
		t.Error("an upcoming holiday must not warn")
	}
	a.cfg.Holiday = []Holiday{{Date: "2026-12-01"}}
	if a.holidayWarning() == "" {
		t.Error("only past holidays must warn")
	}
	block := renderHolidays([]Holiday{{Date: "2026-12-25", Name: "Christmas", Countries: []string{"US"}}}, []int{2026})
	cfg := replaceHolidayBlock(defaultConfig, block)
	again := replaceHolidayBlock(cfg, block)
	if cfg != again || strings.Count(again, holidaysBegin) != 1 {
		t.Error("refresh must replace the block, not append")
	}
}

func TestNameMatches(t *testing.T) {
	r := appRow{App: "Alfred 5", Cask: "alfred@5"}
	for _, n := range []string{"alfred", "alfred 5", "alfred@5"} {
		if !nameMatches(r, n) {
			t.Errorf("%q should select Alfred 5", n)
		}
	}
	for _, n := range []string{"alf", "5", "alfred 4"} {
		if nameMatches(r, n) {
			t.Errorf("%q should not select Alfred 5", n)
		}
	}
}

func TestPkgCaskApps(t *testing.T) {
	var c brewCask
	if err := json.Unmarshal([]byte(`{"token":"tailscale-app","artifacts":[{"uninstall":[{"quit":"io.tailscale.ipn.macsys","pkgutil":"com.tailscale.ipn.macsys"}]},{"pkg":["Tailscale.pkg"]},{"uninstall":[{"pkgutil":"com.example.*"}]}]}`), &c); err != nil {
		t.Fatal(err)
	}
	if ids := c.pkgIDs(); len(ids) != 1 || ids[0] != "com.tailscale.ipn.macsys" {
		t.Fatalf("pkgIDs = %v", ids)
	}
	a := &app{runner: fakeRunner{out: map[string]string{
		"pkgutil --files com.amazon.awsvpnclient": "Applications\nApplications/AWS VPN Client/AWS VPN Client.app\nApplications/AWS VPN Client/AWS VPN Client.app/Contents\nApplications/AWS VPN Client/AWS VPN Client.app/Contents/Helper.app\n",
	}}}
	if got := a.pkgApps("com.amazon.awsvpnclient"); len(got) != 1 || got[0] != "AWS VPN Client.app" {
		t.Fatalf("pkgApps = %v", got)
	}
}

// recRunner records every Run call; Stream fails for commands that start with fail.
type recRunner struct {
	fakeRunner
	fail  string
	mu    *sync.Mutex
	calls *[]string
}

func (r recRunner) Run(name string, args ...string) (string, int, error) {
	r.mu.Lock()
	*r.calls = append(*r.calls, name+" "+strings.Join(args, " "))
	r.mu.Unlock()
	return r.fakeRunner.Run(name, args...)
}

func (r recRunner) Stream(_ []string, name string, args ...string) (int, error) {
	if r.fail != "" && strings.HasPrefix(name+" "+strings.Join(args, " "), r.fail) {
		return 1, nil
	}
	return 0, nil
}

func TestSummaryText(t *testing.T) {
	head, body := runSummary{}.text()
	if head != "Nothing to upgrade" || body != "Everything is current." {
		t.Errorf("nothing outdated: %q / %q", head, body)
	}
	head, body = runSummary{held: 3}.text()
	if head != "Nothing to upgrade, 3 held" || !strings.Contains(body, "3 newer version(s) are held") {
		t.Errorf("only held: %q / %q", head, body)
	}
	var many []Item
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		many = append(many, Item{Source: "brew", Name: n, Target: "1.2_1"})
	}
	s := runSummary{upgraded: many, failed: []Item{{Source: "npm", Name: "npm", Target: "12.2.3"}}, held: 2, failedCmds: 1, warning: "w"}
	head, body = s.text()
	if head != "Upgraded 8, 1 failed, 2 held" {
		t.Errorf("headline: %q", head)
	}
	for _, want := range []string{"a 1.2, b 1.2,", "f 1.2, +2 more.", "Failed: npm.", "Warning: w.", "1 failed command(s)"} {
		if !strings.Contains(body, want) {
			t.Errorf("body %q lacks %q", body, want)
		}
	}
}

func TestUnfinishedAsksBrew(t *testing.T) {
	a := testApp()
	a.runner = fakeRunner{out: map[string]string{"brew outdated": `{"formulae":[{"name":"git"}],"casks":[]}`}}
	items := []Item{{Source: "brew", Name: "gh"}, {Source: "brew", Name: "git"}, {Source: "npm", Name: "npm"}}
	if got := a.unfinished(Step{Argv: []string{"brew", "upgrade", "--formula", "gh", "git"}, Items: []int{0, 1}}, items); len(got) != 1 || got[0] != 1 {
		t.Errorf("brew: only git is still outdated, got %v", got)
	}
	a.runner = fakeRunner{}
	if got := a.unfinished(Step{Argv: []string{"brew", "upgrade", "--formula", "gh", "git"}, Items: []int{0, 1}}, items); len(got) != 2 {
		t.Errorf("brew outdated failed: every item counts as failed, got %v", got)
	}
	if got := a.unfinished(Step{Argv: []string{"npm", "install", "-g", "npm@1"}, Items: []int{2}}, items); len(got) != 1 || got[0] != 2 {
		t.Errorf("npm: %v", got)
	}
}

// TestUpgradeAlwaysNotifies runs the whole upgrade verb: one notification per run, also with
// nothing to upgrade, and a failed command is reported as failed, not as upgraded.
func TestUpgradeAlwaysNotifies(t *testing.T) {
	empty := map[string]string{
		"brew outdated": `{"formulae":[],"casks":[]}`,
		"brew info":     `{"formulae":[],"casks":[]}`,
		"npm ls":        `{"dependencies":{}}`,
	}
	withNpm := map[string]string{
		"brew outdated": empty["brew outdated"],
		"brew info":     empty["brew info"],
		"npm ls":        `{"dependencies":{"foo":{"version":"1.0.0"}}}`,
		"npm view foo":  `{"time":{"1.0.0":"2026-11-01T10:00:00Z","1.1.0":"2026-12-01T10:00:00Z"},"dist-tags":{"latest":"1.1.0"}}`,
	}
	cases := []struct {
		name      string
		out       map[string]string
		fail      string
		want      []string
		wantNot   string
		wantError bool
	}{
		{"nothing outdated", empty, "", []string{`subtitle "Nothing to upgrade"`, "Everything is current."}, "Upgraded", false},
		{"upgraded", withNpm, "", []string{`subtitle "Upgraded 1"`, "foo 1.1.0."}, "Failed", false},
		{"command failed", withNpm, "npm install", []string{`subtitle "1 failed"`, "Failed: foo.", "1 failed command(s)"}, "Upgraded", true},
	}
	for _, c := range cases {
		var calls []string
		var out, errb bytes.Buffer
		a := testApp()
		a.cfg.Pythons = []string{filepath.Join(t.TempDir(), "python3")} // missing: pip is skipped
		a.cfg.Holiday = []Holiday{{Date: "2026-12-25"}}
		a.stdout, a.stderr = &out, &errb
		a.runner = recRunner{fakeRunner: fakeRunner{out: c.out}, fail: c.fail, mu: &sync.Mutex{}, calls: &calls}
		err := a.cmdUpgrade([]string{"--notify"})
		if (err != nil) != c.wantError {
			t.Errorf("%s: err = %v", c.name, err)
		}
		var notes []string
		for _, call := range calls {
			if strings.HasPrefix(call, "osascript ") {
				notes = append(notes, call)
			}
		}
		if len(notes) != 1 {
			t.Errorf("%s: %d notifications, want 1", c.name, len(notes))
			continue
		}
		for _, want := range c.want {
			if !strings.Contains(notes[0], want) {
				t.Errorf("%s: notification %q lacks %q", c.name, notes[0], want)
			}
		}
		if strings.Contains(notes[0], c.wantNot) {
			t.Errorf("%s: notification %q must not say %q", c.name, notes[0], c.wantNot)
		}
	}
}

func TestDryRunDoesNotNotify(t *testing.T) {
	var calls []string
	var out bytes.Buffer
	a := testApp()
	a.cfg.Pythons = []string{filepath.Join(t.TempDir(), "python3")}
	a.stdout, a.stderr = &out, &out
	a.runner = recRunner{fakeRunner: fakeRunner{out: map[string]string{
		"brew outdated": `{"formulae":[],"casks":[]}`, "brew info": `{"formulae":[],"casks":[]}`, "npm ls": `{"dependencies":{}}`,
	}}, mu: &sync.Mutex{}, calls: &calls}
	if err := a.cmdUpgrade([]string{"--dry-run", "--notify"}); err != nil {
		t.Fatal(err)
	}
	for _, call := range calls {
		if strings.HasPrefix(call, "osascript ") {
			t.Errorf("dry run sent a notification: %s", call)
		}
	}
}

func TestPipSettle(t *testing.T) {
	a := testApp()
	a.runner = fakeRunner{out: map[string]string{"/py -m pip list --format=json": `WARNING: x
[{"name":"python-dateutil","version":"2.9.0.post0"},{"name":"boto3","version":"1.44.20"},{"name":"typing_extensions","version":"4.16.0"}]`}}
	items := []Item{
		{Source: "pip", Name: "python_dateutil", Installed: "2.9.0.post0", Target: "4.0.0", Python: "/py"},
		{Source: "pip", Name: "boto3", Installed: "1.41.0", Target: "1.44.23", Python: "/py"},
		{Source: "pip", Name: "typing-extensions", Installed: "4.14.1", Target: "4.16.0", Python: "/py"},
	}
	kept := a.pipSettle(Step{Argv: []string{"/py", "-m", "pip", "install"}, Items: []int{0, 1, 2}}, items)
	if len(kept) != 1 || kept[0] != 0 {
		t.Errorf("pip kept python-dateutil only, got %v", kept)
	}
	if items[1].Target != "1.44.20" || items[2].Target != "4.16.0" {
		t.Errorf("targets must be what pip installed: %s %s", items[1].Target, items[2].Target)
	}
}

// TestHoldForDependents replays a real breakage: node@22 is held and links libsimdjson.33, which the new
// simdjson no longer has. simdjson waits, node (which needs the new simdjson) waits with it, and
// brotli, whose library keeps its name, is upgraded.
func TestHoldForDependents(t *testing.T) {
	newItems := func() []Item {
		return []Item{
			{Source: "brew", Name: "brotli", Latest: "1.3.0", Target: "1.3.0", Action: "upgrade"},
			{Source: "brew", Name: "node", Latest: "26.15.0", Target: "26.15.0", Action: "upgrade"},
			{Source: "brew", Name: "node@22", Latest: "22.24.0", Action: "hold", Reason: "waits on dependency icu4c@78"},
			{Source: "brew", Name: "simdjson", Latest: "5.4.1", Target: "5.4.1", Action: "upgrade"},
			{Source: "cask", Name: "firefox", Target: "150.0", Action: "upgrade"},
		}
	}
	deps := map[string][]string{"node": {"brotli", "simdjson"}, "node@22": {"brotli", "icu4c@78", "simdjson"}}
	pending := map[string]bool{"brotli": true, "node": true, "node@22": true, "simdjson": true}
	a := testApp()
	a.kegLinks = func(formula string) []libRef {
		if formula == "node@22" {
			return []libRef{{"brotli", "lib/libbrotlidec.1.dylib"}, {"simdjson", "lib/libsimdjson.33.dylib"}}
		}
		return []libRef{{"brotli", "lib/libbrotlidec.1.dylib"}}
	}
	bottles := map[string]map[string]bool{
		"brotli":   {"lib/libbrotlidec.1.dylib": true},
		"simdjson": {"lib/libsimdjson.39.dylib": true, "lib/libsimdjson.dylib": true},
	}
	a.bottleFiles = func(name string) (map[string]bool, bool) { return bottles[name], bottles[name] != nil }

	items := newItems()
	a.holdForDependents(items, deps, pending, map[string]bool{"brotli": true, "node": true, "simdjson": true})
	want := map[string]string{"brotli": "upgrade", "node": "hold", "node@22": "hold", "simdjson": "hold", "firefox": "upgrade"}
	for _, it := range items {
		if it.Action != want[it.Name] || (it.Action == "hold") != (it.Target == "") {
			t.Errorf("%s: action %s target %q, want %s (%s)", it.Name, it.Action, it.Target, want[it.Name], it.Reason)
		}
	}
	if r := items[3].Reason; !strings.Contains(r, "node@22") || !strings.Contains(r, "lib/libsimdjson.33.dylib") {
		t.Errorf("simdjson reason: %q", r)
	}
	if items[1].Reason != "waits on dependency simdjson" {
		t.Errorf("node reason: %q", items[1].Reason)
	}

	delete(bottles, "simdjson") // no bottle to inspect: stay on the safe side
	items = newItems()
	a.holdForDependents(items, deps, pending, map[string]bool{"brotli": true, "node": true, "simdjson": true})
	if items[3].Action != "hold" || !strings.Contains(items[3].Reason, "could not be inspected") {
		t.Errorf("unknown bottle: %s %q", items[3].Action, items[3].Reason)
	}

	bottles["simdjson"] = map[string]bool{"lib/libsimdjson.33.dylib": true} // same library name: nothing breaks
	items = newItems()
	a.holdForDependents(items, deps, pending, map[string]bool{"brotli": true, "node": true, "simdjson": true})
	if items[3].Action != "upgrade" || items[1].Action != "upgrade" {
		t.Errorf("compatible upgrade must go through: simdjson %s, node %s", items[3].Action, items[1].Action)
	}
}

func TestBottleListing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x--simdjson--5.4.1.arm64.bottle.tar.gz")
	f, _ := os.Create(path)
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for _, name := range []string{"simdjson/5.4.1/", "simdjson/5.4.1/lib/", "simdjson/5.4.1/lib/libsimdjson.39.dylib"} {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644})
	}
	tw.Close()
	gz.Close()
	f.Close()
	files, ok := bottleListing(path)
	if !ok || !files["lib/libsimdjson.39.dylib"] || !files["lib"] || files["lib/libsimdjson.33.dylib"] {
		t.Errorf("listing = %v %v", files, ok)
	}
	if _, ok := bottleListing(filepath.Join(t.TempDir(), "missing.tar.gz")); ok {
		t.Error("a missing bottle is not known")
	}
}

func TestRunVersionAndUsage(t *testing.T) {
	var out, errb bytes.Buffer
	if code := Run([]string{"version"}, &out, &errb, "1.2.3"); code != 0 || out.String() != "up2date 1.2.3\n" {
		t.Errorf("version: exit %d, %q", code, out.String())
	}
	out.Reset()
	if code := Run(nil, &out, &errb, ""); code != 2 || !strings.Contains(errb.String(), "Usage:") {
		t.Errorf("no arguments: exit %d, %q", code, errb.String())
	}
	out.Reset()
	if code := Run([]string{"--help"}, &out, &errb, ""); code != 0 || !strings.Contains(out.String(), "up2date check") {
		t.Errorf("--help: exit %d, %q", code, out.String())
	}
}

func TestConfigHoldsAndBadConfig(t *testing.T) {
	a := testApp()
	a.home = t.TempDir()
	dir := filepath.Join(a.home, ".config", "up2date")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(dir, "config.toml")
	os.WriteFile(cfg, []byte("cooldown_workdays = 5\nhold = [\"npm\"]\n"), 0o644)
	if err := a.loadConfig(); err != nil {
		t.Fatal(err)
	}
	if a.cfg.CooldownWorkdays != 5 || a.holds["npm"] != "hold in config" {
		t.Errorf("config = %+v, holds = %v", a.cfg, a.holds)
	}
	os.WriteFile(cfg, []byte("cooldown_workdays = \n"), 0o644)
	if err := a.loadConfig(); err == nil {
		t.Error("a config that does not parse must be an error")
	}
}

func TestStableExe(t *testing.T) {
	cases := map[string]string{
		"/opt/homebrew/Cellar/up2date/0.1.0/bin/up2date": "/opt/homebrew/opt/up2date/bin/up2date",
		"/usr/local/Cellar/up2date/1.2.3_1/bin/up2date":  "/usr/local/opt/up2date/bin/up2date",
		"/Users/me/.local/bin/up2date":                   "/Users/me/.local/bin/up2date",
	}
	for in, want := range cases {
		if got := stableExe(in); got != want {
			t.Errorf("stableExe(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestAgentPathAndPlist(t *testing.T) {
	look := func(tool string) (string, error) {
		switch tool {
		case "brew", "gh":
			return "/opt/homebrew/bin/" + tool, nil
		case "npm":
			return "/opt/homebrew/opt/node@22/bin/npm", nil
		case "osascript":
			return "/usr/bin/osascript", nil
		}
		return "", os.ErrNotExist
	}
	path := agentPath(look)
	if want := "/opt/homebrew/bin:/opt/homebrew/opt/node@22/bin:/usr/bin:/usr/local/bin:/bin:/usr/sbin:/sbin"; path != want {
		t.Errorf("agentPath = %s, want %s", path, want)
	}
	plist := agentPlist("/opt/homebrew/opt/up2date/bin/up2date", path, "/Users/a&b/Library/Logs/up2date/up2date.log")
	for _, want := range []string{
		"<string>io.github.lidow.up2date</string>",
		"<array><string>/opt/homebrew/opt/up2date/bin/up2date</string><string>upgrade</string><string>--notify</string></array>",
		"<string>" + path + "</string>",
		"/Users/a&amp;b/Library/Logs/up2date/up2date.log",
	} {
		if !strings.Contains(plist, want) {
			t.Errorf("plist lacks %s", want)
		}
	}
	if n := strings.Count(plist, "<key>Weekday</key>"); n != 5 {
		t.Errorf("%d weekdays, want 5", n)
	}
}

func TestSpecAllows(t *testing.T) {
	for _, c := range []struct {
		spec, version string
		allows, known bool
	}{
		{"<3.0.0,>=2.1", "4.0.0", false, true}, {"<3.0.0,>=2.1", "2.9.0.post0", true, true}, {"<3", "3.0.0", false, true},
		{">=1.25.4,!=2.2.0,<3", "2.2.0", false, true}, {"==2.0", "2.0.0", true, true}, {"==1.4.*", "1.4.7", true, true},
		{"!=1.4.*", "1.4.7", false, true}, {"~=2.2", "2.9", true, true}, {"~=2.2", "3.0", false, true}, {"~=1.4.5", "1.5.0", false, true},
		{"@https://example.org/x.whl", "1.0", false, false},
	} {
		if allows, known := specAllows(c.spec, c.version); allows != c.allows || known != c.known {
			t.Errorf("specAllows(%q, %q) = %v %v, want %v %v", c.spec, c.version, allows, known, c.allows, c.known)
		}
	}
}

// TestPipPreview: pip's dry run says what the install would do. A package another one holds back is
// shown as held with that requirement; a version pip settles on is installed only when it is old enough.
func TestPipPreview(t *testing.T) {
	const inspect = `{"installed":[
 {"metadata":{"name":"botocore","version":"1.44.23","requires_dist":["jmespath<2.0.0,>=0.7.1","python-dateutil (<3.0.0,>=2.1)","urllib3!=2.2.0,<3,>=1.25.4; python_version >= \"3.10\""]}},
 {"metadata":{"name":"hypothesis","version":"6.173.2","requires_dist":["python-dateutil>=1.4 ; extra == 'dateutil'"]}},
 {"metadata":{"name":"boto3","version":"1.44.23","requires_dist":["s3transfer<0.20.0,>=0.19.0"]}}]}`
	newItems := func() []Item {
		return []Item{
			{Source: "pip", Name: "python-dateutil", Installed: "2.9.0.post0", Latest: "4.0.0", Target: "4.0.0", Action: "upgrade", Python: "/py"},
			{Source: "pip", Name: "s3transfer", Installed: "0.19.3", Latest: "0.20.1", Target: "0.20.1", Action: "upgrade", Python: "/py",
				cands: []candidate{{"0.19.4", d("2026-12-01 10:00")}, {"0.19.5", d("2026-12-10 10:00")}, {"0.20.1", d("2026-11-20 10:00")}}},
			{Source: "pip", Name: "PyYAML", Installed: "6.0.4", Latest: "6.0.5", Target: "6.0.5", Action: "upgrade", Python: "/py"},
			{Source: "pip", Name: "urllib3", Installed: "2.8.0", Latest: "2.8.1", Action: "hold", Reason: "cooldown", Python: "/py"},
		}
	}
	report := func(s3 string) string {
		return `{"version":"1","install":[{"metadata":{"name":"s3transfer","version":"` + s3 + `"}},{"metadata":{"name":"pyyaml","version":"6.0.5"}}]}`
	}
	a := testApp()
	a.runner = fakeRunner{out: map[string]string{
		"/py -m pip install --upgrade --dry-run --quiet --disable-pip-version-check --report - python-dateutil<=4.0.0 s3transfer<=0.20.1 PyYAML<=6.0.5 urllib3==2.8.0": report("0.19.4"),
		"/py -m pip inspect": inspect,
	}}
	items := newItems()
	a.pipPreview("/py", items)
	if it := items[0]; it.Action != "hold" || it.Target != "" || it.Reason != "botocore 1.44.23 requires python-dateutil<3.0.0,>=2.1" {
		t.Errorf("python-dateutil: %+v", it)
	}
	if it := items[1]; it.Action != "upgrade" || it.Target != "0.19.4" || it.Reason != "boto3 1.44.23 requires s3transfer<0.20.0,>=0.19.0" || !it.TargetPublished.Equal(d("2026-12-01 10:00")) {
		t.Errorf("s3transfer settles on 0.19.4: %+v", it)
	}
	if it := items[2]; it.Action != "upgrade" || it.Target != "6.0.5" || it.Reason != "" {
		t.Errorf("PyYAML is untouched: %+v", it)
	}
	if got := plan(items)[0].String(); !strings.Contains(got, "python-dateutil==2.9.0.post0") || !strings.Contains(got, "'s3transfer<=0.19.4'") {
		t.Errorf("the install must follow the preview: %s", got)
	}

	// the version pip settles on is one day old: it waits like any other version
	a.runner = fakeRunner{out: map[string]string{"/py -m pip install --upgrade --dry-run": report("0.19.5"), "/py -m pip inspect": inspect}}
	items = newItems()
	a.pipPreview("/py", items)
	if it := items[1]; it.Action != "hold" || it.Target != "" || !strings.HasPrefix(it.Reason, "pip would pick 0.19.5, cooldown: published 2026-12-10") {
		t.Errorf("s3transfer 0.19.5 is too fresh: %+v", it)
	}

	// no preview (old pip, offline): the items stay as they are
	a.runner = fakeRunner{out: map[string]string{}}
	items = newItems()
	a.pipPreview("/py", items)
	if items[0].Action != "upgrade" || items[0].Target != "4.0.0" {
		t.Errorf("without a preview nothing changes: %+v", items[0])
	}

	// pip keeps a package and no requirement explains it
	a.runner = fakeRunner{out: map[string]string{"/py -m pip install --upgrade --dry-run": `{"install":[]}`, "/py -m pip inspect": `{"installed":[]}`}}
	items = newItems()
	a.pipPreview("/py", items)
	if it := items[2]; it.Action != "hold" || it.Reason != "pip keeps 6.0.4: no version up to 6.0.5 fits the other packages' requirements" {
		t.Errorf("PyYAML: %+v", it)
	}
}

func TestLowerThanInstalled(t *testing.T) {
	for _, c := range []struct {
		source, installed, latest string
		want                      bool
	}{
		{"cask", "3.10,3.10.0.90010", "3.10.1,3.10.1.90348", false}, // the build id after the comma does not count
		{"cask", "3.5.452,261201b6psn2xzb", "3.5.484,261209ais40n9kx", false},
		{"cask", "2.0,500", "1.9,900", true},
		{"cask", "1.2,abc", "1.2,abd", false},
		{"brew", "3.6.4", "3.5.10", true},
		{"brew", "4.1.1", "4.1.1_1", false},
	} {
		if got := lowerThanInstalled(Item{Source: c.source, Installed: c.installed, Latest: c.latest}); got != c.want {
			t.Errorf("%s %s -> %s: got %v, want %v", c.source, c.installed, c.latest, got, c.want)
		}
	}
}

// TestFollowsHomebrewDowngrade: Homebrew moved netpbm and openssl@3 to a lower version on purpose and
// raised their version scheme, so brew lists the higher installed versions as outdated. up2date follows
// after the cooldown. Without a version scheme a lower version stays a case for the user.
func TestFollowsHomebrewDowngrade(t *testing.T) {
	a := testApp() // 2026-12-11 08:00
	a.runner = fakeRunner{out: map[string]string{
		"brew outdated --json=v2": `{"formulae":[
 {"name":"netpbm","installed_versions":["11.02.30"],"current_version":"10.86.51","pinned":false},
 {"name":"openssl@3","installed_versions":["3.6.4"],"current_version":"3.5.10","pinned":false},
 {"name":"curl","installed_versions":["8.20.0"],"current_version":"8.21.0","pinned":false},
 {"name":"oldtool","installed_versions":["2.0"],"current_version":"1.0","pinned":false}],
 "casks":[{"name":"someapp","installed_versions":["2.0,500"],"current_version":"1.9,900"}]}`,
		"brew info --json=v2 --installed": `{"formulae":[
 {"name":"netpbm","full_name":"netpbm","tap":"homebrew/core","ruby_source_path":"Formula/n/netpbm.rb","dependencies":[],"version_scheme":2},
 {"name":"openssl@3","full_name":"openssl@3","tap":"homebrew/core","ruby_source_path":"Formula/o/openssl@3.rb","dependencies":[],"version_scheme":1},
 {"name":"curl","full_name":"curl","tap":"homebrew/core","ruby_source_path":"Formula/c/curl.rb","dependencies":["openssl@3"],"version_scheme":0},
 {"name":"oldtool","full_name":"oldtool","tap":"homebrew/core","ruby_source_path":"Formula/o/oldtool.rb","dependencies":[],"version_scheme":0}],
 "casks":[{"token":"someapp","full_token":"someapp","tap":"homebrew/cask","ruby_source_path":"Casks/s/someapp.rb"}]}`,
		"gh api repos/Homebrew/homebrew-core/commits": `[
 {"commit":{"message":"openssl@3 3.5.10","committer":{"date":"2026-12-10T10:00:00Z"}}},
 {"commit":{"message":"curl 8.21.0","committer":{"date":"2026-12-01T10:00:00Z"}}},
 {"commit":{"message":"netpbm 10.86.51 (downgrade to super stable)","committer":{"date":"2026-10-18T10:00:00Z"}}},
 {"commit":{"message":"oldtool 1.0","committer":{"date":"2026-10-01T10:00:00Z"}}}]`,
		"gh api repos/Homebrew/homebrew-cask/commits": `[{"commit":{"message":"someapp 1.9,900","committer":{"date":"2026-10-01T10:00:00Z"}}}]`,
	}}
	items, err := a.brewItems()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Item{}
	for _, it := range items {
		got[it.Name] = it
	}
	if it := got["netpbm"]; it.Action != "upgrade" || it.Target != "10.86.51" || it.Reason != "Homebrew moved netpbm to a lower version on purpose (version scheme 2)" {
		t.Errorf("netpbm follows Homebrew: %+v", it)
	}
	if it := got["openssl@3"]; it.Action != "hold" || !strings.HasPrefix(it.Reason, "cooldown: published 2026-12-10") {
		t.Errorf("openssl@3 3.5.10 is one day old and waits: %+v", it)
	}
	if it := got["curl"]; it.Action != "hold" || it.Reason != "waits on dependency openssl@3" {
		t.Errorf("curl waits for openssl@3: %+v", it)
	}
	if it := got["oldtool"]; it.Action != "hold" || it.Reason != "latest is lower than installed; upgrade by hand" {
		t.Errorf("no version scheme, no automatic downgrade: %+v", it)
	}
	if it := got["someapp"]; it.Action != "hold" || it.Reason != "latest is lower than installed; upgrade by hand" {
		t.Errorf("a cask is never moved down: %+v", it)
	}
}
