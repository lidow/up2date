package app

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// pythons are the python.org framework interpreters (Homebrew Pythons are externally managed).
func (a *app) pythons() []string {
	if len(a.cfg.Pythons) > 0 {
		return a.cfg.Pythons
	}
	matches, _ := filepath.Glob("/Library/Frameworks/Python.framework/Versions/*/bin/python3")
	seen := map[string]bool{}
	var list []string
	for _, m := range matches {
		resolved, err := filepath.EvalSymlinks(m)
		if err != nil {
			continue
		}
		dir := filepath.Dir(filepath.Dir(resolved))
		if seen[dir] {
			continue
		}
		seen[dir] = true
		list = append(list, filepath.Join(dir, "bin", "python3"))
	}
	sort.Strings(list)
	return list
}

func (a *app) pipItems() ([]Item, error) {
	var items []Item
	for _, py := range a.pythons() {
		if _, err := os.Stat(py); err != nil {
			continue
		}
		out, code, err := a.runner.Run(py, "-m", "pip", "list", "--outdated", "--format=json", "--disable-pip-version-check")
		if err != nil || code != 0 {
			return items, fmt.Errorf("%s pip list: %v %s", py, err, strings.TrimSpace(out))
		}
		var list []struct {
			Name    string `json:"name"`
			Version string `json:"version"`
			Latest  string `json:"latest_version"`
		}
		if err := json.Unmarshal([]byte(firstJSON(out)), &list); err != nil {
			return items, fmt.Errorf("%s pip list: %w", py, err)
		}
		start := len(items)
		for _, p := range list {
			items = append(items, Item{Source: "pip", Name: p.Name, Installed: p.Version, Latest: p.Latest, Python: py})
		}
		batch := items[start:]
		parallel(len(batch), 8, func(i int) { a.pypiResolve(&batch[i]) })
		a.pipPreview(py, batch)
	}
	return items, nil
}

// firstJSON skips pip's warnings printed before the JSON array.
func firstJSON(s string) string {
	if i := strings.IndexByte(s, '['); i >= 0 {
		return s[i:]
	}
	return s
}

func (a *app) pypiResolve(it *Item) {
	body, err := a.fetch("https://pypi.org/pypi/" + url.PathEscape(it.Name) + "/json")
	if err != nil {
		it.Action, it.Reason = "hold", "pypi.org: "+err.Error()
		return
	}
	var meta struct {
		Releases map[string][]struct {
			Uploaded time.Time `json:"upload_time_iso_8601"`
			Yanked   bool      `json:"yanked"`
		} `json:"releases"`
	}
	if json.Unmarshal(body, &meta) != nil {
		it.Action, it.Reason = "hold", "pypi.org: bad JSON"
		return
	}
	var cands []candidate
	for ver, files := range meta.Releases {
		var first time.Time
		for _, f := range files {
			if f.Yanked {
				continue
			}
			if first.IsZero() || f.Uploaded.Before(first) {
				first = f.Uploaded
			}
		}
		if first.IsZero() {
			continue
		}
		cands = append(cands, candidate{ver, first})
		if ver == it.Latest {
			it.LatestPublished = first
		}
	}
	it.cands = cands
	a.decide(it, "pip", cands)
}

// pipSpec is the requirement one pip install names for an item: an upper bound for an eligible
// package, so pip's resolver can settle on an older version, and the installed version for a held one.
func pipSpec(it Item) string {
	if it.Action == "upgrade" {
		return it.Name + "<=" + it.Target
	}
	return it.Name + "==" + it.Installed
}

// pipPreview asks pip's resolver what the planned install would do (a dry run changes nothing) and
// corrects the eligible items. When another installed package does not allow the target, pip keeps
// the installed version or settles on an older one; the note names the package that requires it.
// Without a preview (old pip, offline) the items stay as they are and pip decides during the upgrade.
func (a *app) pipPreview(py string, items []Item) {
	args := []string{"-m", "pip", "install", "--upgrade", "--dry-run", "--quiet", "--disable-pip-version-check", "--report", "-"}
	eligibleItems := 0
	for _, it := range items {
		args = append(args, pipSpec(it))
		if it.Action == "upgrade" {
			eligibleItems++
		}
	}
	if eligibleItems == 0 {
		return
	}
	out, code, err := a.runner.Run(py, args...)
	var report struct {
		Install []struct {
			Metadata struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"metadata"`
		} `json:"install"`
	}
	start := strings.IndexByte(out, '{')
	if err != nil || code != 0 || start < 0 || json.NewDecoder(strings.NewReader(out[start:])).Decode(&report) != nil {
		return
	}
	planned := map[string]string{}
	for _, p := range report.Install {
		planned[pipName(p.Metadata.Name)] = p.Metadata.Version
	}
	var reqs map[string][]pipReq
	for i := range items {
		it := &items[i]
		v := planned[pipName(it.Name)]
		if it.Action != "upgrade" || v == it.Target {
			continue
		}
		if reqs == nil {
			reqs = a.pipRequirements(py)
		}
		why := requiredBy(it.Name, it.Target, reqs[pipName(it.Name)])
		target := it.Target
		it.Target, it.TargetPublished, it.Action = "", time.Time{}, "hold"
		if v == "" || v == it.Installed {
			if it.Reason = why; why == "" {
				it.Reason = fmt.Sprintf("pip keeps %s: no version up to %s fits the other packages' requirements", it.Installed, target)
			}
			continue
		}
		// pip settles on an older version: it is installed only when it is old enough itself.
		published := time.Time{}
		for _, c := range it.cands {
			if c.Version == v {
				published = c.Published
			}
		}
		if !eligible(published, a.now(), a.cfg.CooldownWorkdays, a.holidays()) {
			it.Reason = strings.TrimSuffix(fmt.Sprintf("pip would pick %s, %s; %s", v, a.waitReason(published), why), "; ")
			continue
		}
		it.Target, it.TargetPublished, it.Action = v, published, "upgrade"
		if it.Reason = why; why == "" {
			it.Reason = fmt.Sprintf("newest version that fits the other packages' requirements (%s does not)", target)
		}
	}
}

// pipReq is one requirement an installed package places on another: by "botocore 1.44.23", spec "<3.0.0,>=2.1".
type pipReq struct{ by, spec string }

// requirementRE splits a requirement such as `python-dateutil (<3.0.0,>=2.1) ; python_version >= "3.9"`
// into name, version specifier and environment marker.
var requirementRE = regexp.MustCompile(`^\s*([A-Za-z0-9][A-Za-z0-9._-]*)\s*(?:\[[^\]]*\])?\s*\(?\s*([^;()]*?)\s*\)?\s*(?:;(.*))?$`)

// pipRequirements reads what every installed package requires (pip inspect), by required project.
// Requirements that apply only to an optional extra are left out.
func (a *app) pipRequirements(py string) map[string][]pipReq {
	reqs := map[string][]pipReq{}
	out, code, err := a.runner.Run(py, "-m", "pip", "inspect", "--disable-pip-version-check")
	var doc struct {
		Installed []struct {
			Metadata struct {
				Name     string   `json:"name"`
				Version  string   `json:"version"`
				Requires []string `json:"requires_dist"`
			} `json:"metadata"`
		} `json:"installed"`
	}
	start := strings.IndexByte(out, '{')
	if err != nil || code != 0 || start < 0 || json.NewDecoder(strings.NewReader(out[start:])).Decode(&doc) != nil {
		return reqs
	}
	for _, p := range doc.Installed {
		for _, r := range p.Metadata.Requires {
			m := requirementRE.FindStringSubmatch(r)
			if m == nil || m[2] == "" || strings.Contains(m[3], "extra") {
				continue
			}
			name := pipName(m[1])
			reqs[name] = append(reqs[name], pipReq{by: p.Metadata.Name + " " + p.Metadata.Version, spec: strings.ReplaceAll(m[2], " ", "")})
		}
	}
	return reqs
}

// requiredBy names the installed packages whose requirement does not allow version: the reason pip
// does not install it. "" when no such requirement is found.
func requiredBy(name, version string, reqs []pipReq) string {
	var why []string
	for _, r := range reqs {
		if allows, known := specAllows(r.spec, version); known && !allows {
			why = append(why, fmt.Sprintf("%s requires %s%s", r.by, name, r.spec))
		}
	}
	sort.Strings(why)
	if len(why) > 2 {
		why = append(why[:2], fmt.Sprintf("+%d more", len(why)-2))
	}
	return strings.Join(why, "; ")
}

var clauseRE = regexp.MustCompile(`^(===|==|!=|<=|>=|~=|<|>)(.+)$`)

// specAllows reports whether a version specifier such as "<3.0.0,>=2.1" allows version. known is
// false for a specifier it cannot read (a URL, an unknown operator).
func specAllows(spec, version string) (allows, known bool) {
	have := trimZeros(version)
	for _, clause := range strings.Split(spec, ",") {
		m := clauseRE.FindStringSubmatch(strings.TrimSpace(clause))
		if m == nil {
			return false, false
		}
		op, want := m[1], strings.TrimSpace(m[2])
		series := strings.HasSuffix(want, ".*") // ==1.4.* and !=1.4.* match every 1.4.x
		want = strings.TrimSuffix(want, ".*")
		cmp := compareVersions(have, trimZeros(want))
		ok := false
		switch op {
		case "==", "===":
			ok = cmp == 0 || (series && inSeries(version, want))
		case "!=":
			ok = cmp != 0 && (!series || !inSeries(version, want))
		case "<=":
			ok = cmp <= 0
		case ">=":
			ok = cmp >= 0
		case "<":
			ok = cmp < 0
		case ">":
			ok = cmp > 0
		case "~=": // compatible release: at least want, and in the series of want without its last part
			i := strings.LastIndexByte(want, '.')
			if i < 0 {
				return false, false
			}
			ok = cmp >= 0 && inSeries(version, want[:i])
		}
		if !ok {
			return false, true
		}
	}
	return true, true
}

// trimZeros drops trailing ".0" parts, so that 3.0.0 and 3 compare as equal.
func trimZeros(v string) string {
	for strings.HasSuffix(v, ".0") {
		v = strings.TrimSuffix(v, ".0")
	}
	return v
}

// inSeries: version is prefix itself or continues it (1.4.2 is in the series 1.4).
func inSeries(version, prefix string) bool {
	return version == prefix || strings.HasPrefix(version, prefix+".")
}
