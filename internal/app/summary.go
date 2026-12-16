package app

import (
	"encoding/json"
	"fmt"
	"strings"
)

// runSummary is the outcome of one upgrade run, for the output, the log and the notification.
type runSummary struct {
	upgraded   []Item
	failed     []Item
	held       int
	failedCmds int
	problems   []string
	warning    string
}

// notifyNames is how many packages a notification names before "+N more".
const notifyNames = 6

// text returns the headline (the notification subtitle) and the details (its body).
func (s runSummary) text() (headline, body string) {
	var head, parts []string
	if len(s.upgraded) > 0 {
		head = append(head, fmt.Sprintf("Upgraded %d", len(s.upgraded)))
		parts = append(parts, names(s.upgraded, true)+".")
	}
	if len(s.failed) > 0 {
		head = append(head, fmt.Sprintf("%d failed", len(s.failed)))
		parts = append(parts, "Failed: "+names(s.failed, false)+".")
	}
	if len(head) == 0 {
		head = append(head, "Nothing to upgrade")
		if s.held > 0 {
			parts = append(parts, fmt.Sprintf("%d newer version(s) are held; \"up2date check\" shows why.", s.held))
		} else {
			parts = append(parts, "Everything is current.")
		}
	}
	if s.held > 0 {
		head = append(head, fmt.Sprintf("%d held", s.held))
	}
	if s.warning != "" {
		parts = append(parts, "Warning: "+s.warning+".")
	}
	if s.failedCmds > 0 || len(s.problems) > 0 {
		parts = append(parts, fmt.Sprintf("%d failed command(s), %d problem(s): see ~/Library/Logs/%s/%s.log.", s.failedCmds, len(s.problems), name, name))
	}
	return strings.Join(head, ", "), strings.Join(parts, " ")
}

// names lists the first notifyNames packages, with the installed version when asked.
func names(items []Item, withVersion bool) string {
	var parts []string
	for i, it := range items {
		if i == notifyNames {
			parts = append(parts, fmt.Sprintf("+%d more", len(items)-i))
			break
		}
		name := it.Name
		if withVersion {
			name += " " + shownVersion(it)
		}
		parts = append(parts, name)
	}
	return strings.Join(parts, ", ")
}

// shownVersion is the target version without Homebrew's revision and cask build part.
func shownVersion(it Item) string {
	if it.Source == "brew" || it.Source == "cask" {
		return brewVersion(it.Target)
	}
	return it.Target
}

// unfinished returns the items of a failed step that were not upgraded. A failed brew upgrade may
// have upgraded some of its packages before it stopped: only those brew still lists as outdated failed.
func (a *app) unfinished(s Step, items []Item) []int {
	if s.Argv[0] != "brew" {
		return s.Items
	}
	out, code, err := a.runner.Run("brew", "outdated", "--json=v2")
	var od brewOutdated
	if err != nil || code != 0 || json.Unmarshal([]byte(out), &od) != nil {
		return s.Items
	}
	listed := map[string]bool{}
	for _, e := range od.Formulae {
		listed["brew:"+e.Name] = true
	}
	for _, e := range od.Casks {
		listed["cask:"+e.Name] = true
	}
	var left []int
	for _, i := range s.Items {
		if listed[items[i].Source+":"+items[i].Name] {
			left = append(left, i)
		}
	}
	return left
}

// pipSettle corrects the items of a successful pip install to what pip did: it resolves name<=target
// against the other packages' requirements, so it may install an older version (the item's Target is
// set to it) or keep the installed one. It returns the items pip kept.
func (a *app) pipSettle(s Step, items []Item) []int {
	out, code, err := a.runner.Run(s.Argv[0], "-m", "pip", "list", "--format=json", "--disable-pip-version-check")
	var list []struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	if err != nil || code != 0 || json.Unmarshal([]byte(firstJSON(out)), &list) != nil {
		return nil
	}
	now := map[string]string{}
	for _, p := range list {
		now[pipName(p.Name)] = p.Version
	}
	var kept []int
	for _, i := range s.Items {
		switch v := now[pipName(items[i].Name)]; v {
		case "":
		case items[i].Installed:
			kept = append(kept, i)
		default:
			items[i].Target = v
		}
	}
	return kept
}

// pipName normalizes a project name the way PyPI does: lower case, runs of - _ . are one -.
func pipName(n string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(n), func(r rune) bool { return r == '-' || r == '_' || r == '.' }), "-")
}

// notify shows one macOS notification; a failure (no GUI session, notifications off) is ignored.
func (a *app) notify(headline, body string) {
	script := fmt.Sprintf("display notification %q with title %q subtitle %q", body, name, headline)
	_, _, _ = a.runner.Run("osascript", "-e", script)
}
