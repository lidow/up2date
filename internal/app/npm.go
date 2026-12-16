package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// npmItems lists global npm packages with a newer stable release and the newest eligible one.
func (a *app) npmItems() ([]Item, error) {
	out, _, err := a.runner.Run("npm", "ls", "-g", "--json", "--depth=0")
	if err != nil {
		return nil, fmt.Errorf("npm: %v", err)
	}
	var tree struct {
		Dependencies map[string]struct {
			Version string `json:"version"`
		} `json:"dependencies"`
	}
	if err := json.Unmarshal([]byte(out), &tree); err != nil {
		return nil, fmt.Errorf("npm ls: %w", err)
	}
	var items []Item
	for name, d := range tree.Dependencies {
		items = append(items, Item{Source: "npm", Name: name, Installed: d.Version})
	}
	parallel(len(items), 8, func(i int) { a.npmResolve(&items[i]) })
	var outdated []Item
	for _, it := range items {
		if it.Latest != "" && compareVersions(it.Latest, it.Installed) > 0 {
			outdated = append(outdated, it)
		}
	}
	return outdated, nil
}

func (a *app) npmResolve(it *Item) {
	out, code, err := a.runner.Run("npm", "view", it.Name, "time", "dist-tags", "--json")
	if err != nil || code != 0 {
		it.Action, it.Reason, it.Latest = "hold", "npm view failed", it.Installed+"?"
		return
	}
	var v struct {
		Time     map[string]string `json:"time"`
		DistTags map[string]string `json:"dist-tags"`
	}
	if json.Unmarshal([]byte(out), &v) != nil {
		it.Action, it.Reason = "hold", "npm view: bad JSON"
		return
	}
	it.Latest = v.DistTags["latest"]
	var cands []candidate
	for ver, ts := range v.Time {
		if ver == "created" || ver == "modified" {
			continue
		}
		t, err := time.Parse(time.RFC3339, ts)
		if err != nil {
			continue
		}
		cands = append(cands, candidate{ver, t})
		if ver == it.Latest {
			it.LatestPublished = t
		}
	}
	a.decide(it, "npm", cands)
}

// decide sets Target/Action/Reason for registries that can install an older version.
func (a *app) decide(it *Item, ecosystem string, cands []candidate) {
	it.Action = "hold"
	if why := a.holds[it.Name]; why != "" {
		it.Reason = why
		return
	}
	c, ok := a.pick(it.Installed, it.Latest, ecosystem, cands)
	if !ok {
		it.Reason = a.waitReason(it.LatestPublished)
		return
	}
	it.Target, it.TargetPublished, it.Action = c.Version, c.Published, "upgrade"
	if c.Version != it.Latest {
		it.Reason = "latest " + strings.TrimPrefix(a.waitReason(it.LatestPublished), "cooldown: ")
	}
}
