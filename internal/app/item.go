package app

import (
	"fmt"
	"sort"
	"sync"
	"time"
)

// Item is one outdated package and what up2date does with it.
type Item struct {
	Source          string    `json:"source"` // brew, cask, npm, pip
	Name            string    `json:"name"`
	Installed       string    `json:"installed"`
	Latest          string    `json:"latest"`
	LatestPublished time.Time `json:"latest_published,omitempty"`
	Target          string    `json:"target,omitempty"` // version to install; "" = hold
	TargetPublished time.Time `json:"target_published,omitempty"`
	Action          string    `json:"action"` // upgrade | hold
	Reason          string    `json:"reason,omitempty"`
	Python          string    `json:"python,omitempty"`
	deps            []string
	cands           []candidate // pip: every published version, for a version pip settles on
}

// candidate is one published version of a package.
type candidate struct {
	Version   string
	Published time.Time
}

// pick returns the newest stable candidate above installed and not above latest that is eligible.
func (a *app) pick(installed, latest, ecosystem string, cands []candidate) (candidate, bool) {
	var best candidate
	ok := false
	for _, c := range cands {
		if !stable(c.Version, ecosystem) || compareVersions(c.Version, installed) <= 0 || compareVersions(c.Version, latest) > 0 {
			continue
		}
		if !eligible(c.Published, a.now(), a.cfg.CooldownWorkdays, a.holidays()) {
			continue
		}
		if !ok || compareVersions(c.Version, best.Version) > 0 {
			best, ok = c, true
		}
	}
	return best, ok
}

func (a *app) waitReason(published time.Time) string {
	if published.IsZero() {
		return "no publish date"
	}
	from := eligibleFrom(published, a.cfg.CooldownWorkdays, a.holidays())
	return fmt.Sprintf("cooldown: published %s, eligible %s", published.In(time.Local).Format("2006-01-02"), from.Format("Mon 2006-01-02"))
}

// parallel runs f for every index with at most n at a time.
func parallel(count, n int, f func(i int)) {
	sem := make(chan struct{}, n)
	var wg sync.WaitGroup
	for i := 0; i < count; i++ {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			f(i)
		}(i)
	}
	wg.Wait()
}

func sortItems(items []Item) {
	order := map[string]int{"brew": 0, "cask": 1, "npm": 2, "pip": 3}
	sort.SliceStable(items, func(i, j int) bool {
		if order[items[i].Source] != order[items[j].Source] {
			return order[items[i].Source] < order[items[j].Source]
		}
		return items[i].Name < items[j].Name
	})
}
