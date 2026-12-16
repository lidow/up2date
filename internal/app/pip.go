package app

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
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
	a.decide(it, "pip", cands)
}
