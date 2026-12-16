package app

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"
)

type brewOutdated struct {
	Formulae []brewOutdatedEntry `json:"formulae"`
	Casks    []brewOutdatedEntry `json:"casks"`
}

type brewOutdatedEntry struct {
	Name              string   `json:"name"`
	InstalledVersions []string `json:"installed_versions"`
	CurrentVersion    string   `json:"current_version"`
	Pinned            bool     `json:"pinned"`
}

type brewInfo struct {
	Formulae []struct {
		Name           string   `json:"name"`
		FullName       string   `json:"full_name"`
		Tap            string   `json:"tap"`
		RubySourcePath string   `json:"ruby_source_path"`
		Dependencies   []string `json:"dependencies"`
		VersionScheme  int      `json:"version_scheme"`
	} `json:"formulae"`
	Casks []brewCask `json:"casks"`
}

type brewCask struct {
	Token          string            `json:"token"`
	FullToken      string            `json:"full_token"`
	Tap            string            `json:"tap"`
	RubySourcePath string            `json:"ruby_source_path"`
	AutoUpdates    bool              `json:"auto_updates"`
	Disabled       bool              `json:"disabled"`
	Installed      string            `json:"installed"`
	Artifacts      []json.RawMessage `json:"artifacts"`
}

// apps returns the .app bundle names a cask installs: its app artifacts, and for pkg casks (Zoom,
// Google Drive, Office) the /Applications/*.app paths its uninstall stanza deletes.
func (c brewCask) apps() []string {
	seen := map[string]bool{}
	var names []string
	addName := func(s string) {
		if n := s[strings.LastIndex(s, "/")+1:]; !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	for _, raw := range c.Artifacts {
		var art map[string]json.RawMessage
		if json.Unmarshal(raw, &art) != nil {
			continue
		}
		for key, val := range art {
			if key == "zap" {
				continue
			}
			for _, s := range jsonStrings(val) {
				switch {
				case key == "app" && strings.HasSuffix(s, ".app"):
					addName(s)
				case key == "uninstall" && strings.HasPrefix(s, "/Applications/") && strings.HasSuffix(s, ".app"):
					addName(s)
				}
			}
		}
	}
	return names
}

// pkgIDs returns the installer receipt ids the cask removes on uninstall (pkg casks), skipping wildcards.
func (c brewCask) pkgIDs() []string {
	var ids []string
	for _, raw := range c.Artifacts {
		var art map[string]json.RawMessage
		if json.Unmarshal(raw, &art) != nil || art["uninstall"] == nil {
			continue
		}
		var stanzas []map[string]json.RawMessage
		if json.Unmarshal(art["uninstall"], &stanzas) != nil {
			continue
		}
		for _, st := range stanzas {
			for _, id := range jsonStrings(st["pkgutil"]) {
				if !strings.Contains(id, "*") {
					ids = append(ids, id)
				}
			}
		}
	}
	return ids
}

// jsonStrings returns every string anywhere inside a JSON value.
func jsonStrings(raw json.RawMessage) []string {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	var out []string
	var walk func(any)
	walk = func(x any) {
		switch t := x.(type) {
		case string:
			out = append(out, t)
		case []any:
			for _, e := range t {
				walk(e)
			}
		case map[string]any:
			for _, e := range t {
				walk(e)
			}
		}
	}
	walk(v)
	return out
}

type brewSource struct {
	repo, path, short string
}

// tapRepo maps a tap to its GitHub repository: homebrew/core → Homebrew/homebrew-core, user/x → user/homebrew-x.
func tapRepo(tap string) string {
	user, repo, ok := strings.Cut(tap, "/")
	if !ok {
		return ""
	}
	if user == "homebrew" {
		user = "Homebrew"
	}
	return user + "/homebrew-" + repo
}

// brewItems lists outdated formulae and casks with publish dates and the dependency rule.
func (a *app) brewItems() ([]Item, error) {
	out, code, err := a.runner.Run("brew", "outdated", "--json=v2")
	if err != nil || code != 0 {
		return nil, fmt.Errorf("brew outdated: %v %s", err, strings.TrimSpace(out))
	}
	var od brewOutdated
	if err := json.Unmarshal([]byte(out), &od); err != nil {
		return nil, fmt.Errorf("brew outdated: %w", err)
	}
	out, code, err = a.runner.Run("brew", "info", "--json=v2", "--installed")
	if err != nil || code != 0 {
		return nil, fmt.Errorf("brew info: %v", err)
	}
	var info brewInfo
	if err := json.Unmarshal([]byte(out), &info); err != nil {
		return nil, fmt.Errorf("brew info: %w", err)
	}
	src := map[string]brewSource{}
	deps := map[string][]string{}
	scheme := map[string]int{} // formula short name → version scheme
	for _, f := range info.Formulae {
		s := brewSource{tapRepo(f.Tap), f.RubySourcePath, f.Name}
		src["brew:"+f.Name], src["brew:"+f.FullName] = s, s
		deps[f.Name] = f.Dependencies
		scheme[f.Name] = f.VersionScheme
	}
	for _, c := range info.Casks {
		s := brewSource{tapRepo(c.Tap), c.RubySourcePath, c.Token}
		src["cask:"+c.Token], src["cask:"+c.FullToken] = s, s
	}

	var items []Item
	add := func(kind string, e brewOutdatedEntry) {
		it := Item{Source: kind, Name: e.Name, Latest: e.CurrentVersion}
		if n := len(e.InstalledVersions); n > 0 {
			it.Installed = e.InstalledVersions[n-1]
		}
		if kind == "brew" {
			it.deps = deps[e.Name[strings.LastIndex(e.Name, "/")+1:]]
		}
		if e.Pinned {
			it.Reason = "brew pin"
		}
		items = append(items, it)
	}
	for _, e := range od.Formulae {
		add("brew", e)
	}
	for _, e := range od.Casks {
		add("cask", e)
	}

	parallel(len(items), 8, func(i int) {
		s, ok := src[items[i].Source+":"+items[i].Name]
		if !ok || s.repo == "" || s.path == "" {
			return
		}
		latest := items[i].Latest
		if j := strings.IndexByte(latest, ','); j >= 0 {
			latest = latest[:j]
		}
		ver := brewVersion(latest)
		if ver != latest { // revision bump (_N): the version commit is older than the new bottle
			ver = ""
		}
		items[i].LatestPublished = a.brewPublished(s, ver)
	})

	now, hol, n := a.now(), a.holidays(), a.cfg.CooldownWorkdays
	ok := map[string]bool{} // formula short name → eligible
	pending := map[string]bool{}
	for _, it := range items {
		if it.Source == "brew" {
			short := it.Name[strings.LastIndex(it.Name, "/")+1:]
			pending[short] = true
			ok[short] = it.Reason == "" && a.holds[short] == "" && eligible(it.LatestPublished, now, n, hol) &&
				(!lowerThanInstalled(it) || movedDown(it, scheme[short]))
		}
	}
	for i := range items {
		it := &items[i]
		short := it.Name[strings.LastIndex(it.Name, "/")+1:]
		switch {
		case it.Reason != "":
		case a.holds[short] != "":
			it.Reason = a.holds[short]
		case lowerThanInstalled(*it) && !movedDown(*it, scheme[short]):
			it.Reason = "latest is lower than installed; upgrade by hand"
		case !eligible(it.LatestPublished, now, n, hol):
			it.Reason = a.waitReason(it.LatestPublished)
		default:
			if it.Source == "brew" {
				if blocker := blockingDep(short, deps, pending, ok); blocker != "" {
					it.Reason = "waits on dependency " + blocker
					break
				}
			}
			it.Target, it.TargetPublished = it.Latest, it.LatestPublished
		}
		it.Action = "hold"
		if it.Target != "" {
			it.Action = "upgrade"
			if movedDown(*it, scheme[short]) {
				it.Reason = fmt.Sprintf("Homebrew moved %s to a lower version on purpose (version scheme %d)", short, scheme[short])
			}
		}
	}
	a.holdForDependents(items, deps, pending, ok)
	return items, nil
}

// blockingDep returns an outdated, not eligible formula in the dependency closure of name.
func blockingDep(name string, deps map[string][]string, pending, ok map[string]bool) string {
	seen := map[string]bool{name: true}
	queue := append([]string(nil), deps[name]...)
	for len(queue) > 0 {
		d := queue[0]
		queue = queue[1:]
		if seen[d] {
			continue
		}
		seen[d] = true
		if pending[d] && !ok[d] {
			return d
		}
		queue = append(queue, deps[d]...)
	}
	return ""
}

type ghCommit struct {
	Commit struct {
		Message   string `json:"message"`
		Committer struct {
			Date time.Time `json:"date"`
		} `json:"committer"`
	} `json:"commit"`
}

// brewPublished is the merge date of the commit "<name> <version>" in the tap; otherwise (or when ver is
// empty) the newest commit touching the file, never earlier than the real publish date. Zero when unknown.
func (a *app) brewPublished(s brewSource, ver string) time.Time {
	// Retry with a shorter page: GitHub answers 500 when a long file history times out, and its
	// secondary rate limit trips on bursts.
	var out string
	ok := false
	for i, per := range []int{30, 10, 3} {
		if i > 0 {
			time.Sleep(time.Second)
		}
		q := fmt.Sprintf("repos/%s/commits?path=%s&per_page=%d", s.repo, url.QueryEscape(s.path), per)
		o, code, err := a.runner.Run("gh", "api", q)
		if err == nil && code == 0 {
			out, ok = o, true
			break
		}
	}
	if !ok {
		return time.Time{}
	}
	var commits []ghCommit
	if json.Unmarshal([]byte(out), &commits) != nil || len(commits) == 0 {
		return time.Time{}
	}
	if ver == "" {
		return commits[0].Commit.Committer.Date
	}
	prefix := s.short + " " + ver
	for _, c := range commits {
		subject, _, _ := strings.Cut(c.Commit.Message, "\n")
		if rest, found := strings.CutPrefix(subject, prefix); found && (rest == "" || rest[0] == ' ' || rest[0] == ':' || rest[0] == '(') {
			return c.Commit.Committer.Date
		}
	}
	return commits[0].Commit.Committer.Date
}

// lowerThanInstalled: Homebrew's current version sorts below the installed one. A cask version such
// as 3.10.1,3.10.1.90348 is a version and a build id, and only the version says which one is newer.
func lowerThanInstalled(it Item) bool {
	latest, installed := it.Latest, it.Installed
	if it.Source == "cask" {
		latest, _, _ = strings.Cut(latest, ",")
		installed, _, _ = strings.Cut(installed, ",")
	}
	return compareVersions(latest, installed) < 0
}

// movedDown: Homebrew lowered the version of a formula on purpose, for example to follow a long-term
// support line. It raises the formula's version scheme when it does, and that is why brew lists the
// higher installed version as outdated. up2date follows such a move like any other new version.
// A cask has no version scheme, so a lower cask version is never followed.
func movedDown(it Item, scheme int) bool {
	return it.Source == "brew" && scheme > 0 && lowerThanInstalled(it)
}
