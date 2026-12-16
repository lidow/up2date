package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"
)

// collect gathers outdated items from every source; a failing source is reported and skipped.
func (a *app) collect() ([]Item, []string) {
	var items []Item
	var problems []string
	sources := []struct {
		name string
		f    func() ([]Item, error)
	}{{"homebrew", a.brewItems}, {"npm", a.npmItems}, {"pip", a.pipItems}}
	for _, s := range sources {
		got, err := s.f()
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", s.name, err))
		}
		items = append(items, got...)
	}
	sortItems(items)
	return items, problems
}

func (a *app) cmdCheck(args []string) error {
	asJSON, update := false, false
	for _, arg := range args {
		switch arg {
		case "--json":
			asJSON = true
		case "--update":
			update = true
		default:
			return exitf(2, "check: unknown option %s", arg)
		}
	}
	if update {
		if _, code, err := a.runner.Run("brew", "update", "--quiet"); err != nil || code != 0 {
			fmt.Fprintln(a.stderr, name+": brew update failed; using the last fetched data")
		}
	}
	items, problems := a.collect()
	if asJSON {
		b, _ := json.MarshalIndent(map[string]any{"cooldown_workdays": a.cfg.CooldownWorkdays, "items": items, "problems": problems}, "", "  ")
		fmt.Fprintln(a.stdout, string(b))
	} else {
		a.printItems(items)
		a.printSummary(items, problems)
	}
	return nil
}

func (a *app) printItems(items []Item) {
	tw := tabwriter.NewWriter(a.stdout, 2, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "SOURCE\tPACKAGE\tINSTALLED\tLATEST\tPUBLISHED\tACTION\tNOTE")
	for _, it := range items {
		action := "hold"
		if it.Action == "upgrade" {
			action = "upgrade → " + it.Target
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", it.Source, it.Name, it.Installed, it.Latest, day(it.LatestPublished), action, it.Reason)
	}
	_ = tw.Flush()
}

func (a *app) printSummary(items []Item, problems []string) {
	up, hold := counts(items)
	fmt.Fprintf(a.stdout, "\n%d outdated: %d eligible (published ≥ %d working days ago), %d held.\n", len(items), up, a.cfg.CooldownWorkdays, hold)
	if w := a.holidayWarning(); w != "" {
		fmt.Fprintln(a.stdout, "warning:", w)
	}
	for _, p := range problems {
		fmt.Fprintln(a.stdout, "problem:", p)
	}
}

func counts(items []Item) (up, hold int) {
	for _, it := range items {
		if it.Action == "upgrade" {
			up++
		} else {
			hold++
		}
	}
	return
}

func day(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.In(time.Local).Format("2006-01-02")
}

// Step is one upgrade command and the items it upgrades (indexes into the planned items).
type Step struct {
	Env   []string
	Argv  []string
	Items []int
}

// String is the command as it can be pasted into a shell: pip specifiers such as name<=1.2 are quoted.
func (s Step) String() string {
	parts := make([]string, len(s.Argv))
	for i, arg := range s.Argv {
		if strings.ContainsAny(arg, "<> ") {
			arg = "'" + arg + "'"
		}
		parts[i] = arg
	}
	return strings.Join(parts, " ")
}

// HOMEBREW_NO_ASK: brew 7 asks "Do you want to proceed?" on a terminal when its plan holds more than
// the named packages; up2date never asks.
var brewEnv = []string{"HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_INSTALLED_DEPENDENTS_CHECK=1", "HOMEBREW_NO_ASK=1"}

// plan turns eligible items into commands: one brew call per kind, one npm install per package,
// one pip install per Python that names every outdated package: name<=target for an eligible one, so
// pip's resolver settles on an older version when another package requires it, name==installed for a held one.
func plan(items []Item) []Step {
	var formulae, casks []string
	var formulaIdx, caskIdx []int
	var steps []Step
	pip := map[string][]string{}
	pipUp := map[string][]int{}
	var pys []string
	for i, it := range items {
		switch it.Source {
		case "brew":
			if it.Action == "upgrade" {
				formulae, formulaIdx = append(formulae, it.Name), append(formulaIdx, i)
			}
		case "cask":
			if it.Action == "upgrade" {
				casks, caskIdx = append(casks, it.Name), append(caskIdx, i)
			}
		case "npm":
			if it.Action == "upgrade" {
				steps = append(steps, Step{Argv: []string{"npm", "install", "-g", it.Name + "@" + it.Target}, Items: []int{i}})
			}
		case "pip":
			if _, ok := pip[it.Python]; !ok {
				pys = append(pys, it.Python)
			}
			spec := it.Name + "==" + it.Installed
			if it.Action == "upgrade" {
				spec, pipUp[it.Python] = it.Name+"<="+it.Target, append(pipUp[it.Python], i)
			}
			pip[it.Python] = append(pip[it.Python], spec)
		}
	}
	var head []Step
	if len(formulae) > 0 {
		head = append(head, Step{Env: brewEnv, Argv: append([]string{"brew", "upgrade", "--formula"}, formulae...), Items: formulaIdx})
	}
	if len(casks) > 0 {
		head = append(head, Step{Env: brewEnv, Argv: append([]string{"brew", "upgrade", "--cask"}, casks...), Items: caskIdx})
	}
	for _, py := range pys {
		if len(pipUp[py]) > 0 {
			steps = append(steps, Step{Argv: append([]string{py, "-m", "pip", "install", "--upgrade", "--disable-pip-version-check"}, pip[py]...), Items: pipUp[py]})
		}
	}
	return append(head, steps...)
}

func (a *app) cmdUpgrade(args []string) error {
	notify := false
	for _, arg := range args {
		switch arg {
		case "--dry-run":
			a.dryRun = true
		case "--notify":
			notify = true
		default:
			return exitf(2, "upgrade: unknown option %s", arg)
		}
	}
	if a.dryRun {
		fmt.Fprintln(a.stdout, "dry run: brew update skipped, nothing changes")
	} else {
		fmt.Fprintln(a.stdout, "+ brew update")
		code, err := a.runner.Stream(nil, "brew", "update")
		a.logLine("brew update → exit %d", code)
		if err != nil || code != 0 {
			fmt.Fprintln(a.stderr, name+": brew update failed; using the last fetched data")
		}
	}
	items, problems := a.collect()
	a.printItems(items)
	a.printSummary(items, problems)
	steps := plan(items)
	failed := 0
	notDone, kept := map[int]bool{}, map[int]bool{}
	for _, s := range steps {
		fmt.Fprintln(a.stdout, "+", s)
		if a.dryRun {
			continue
		}
		code, err := a.runner.Stream(s.Env, s.Argv[0], s.Argv[1:]...)
		a.logLine("%s → exit %d", s, code)
		if err != nil || code != 0 {
			failed++
			fmt.Fprintf(a.stderr, "%s: failed (exit %d): %s\n", name, code, s)
			for _, i := range a.unfinished(s, items) {
				notDone[i] = true
			}
		} else if items[s.Items[0]].Source == "pip" {
			for _, i := range a.pipSettle(s, items) {
				kept[i] = true
			}
		}
	}
	sum := runSummary{failedCmds: failed, problems: problems, warning: a.holidayWarning()}
	var held []string
	for i, it := range items {
		switch {
		case it.Action != "upgrade":
			held = append(held, it.Name)
		case kept[i]:
			held = append(held, it.Name)
			a.logLine("kept: pip %s %s (no version up to %s fits the other packages' requirements)", it.Name, it.Installed, it.Target)
		case notDone[i]:
			sum.failed = append(sum.failed, it)
		default:
			sum.upgraded = append(sum.upgraded, it)
		}
	}
	sum.held = len(held)
	if sum.warning != "" {
		a.logLine("warning: %s", sum.warning)
	}
	if !a.dryRun {
		for _, it := range sum.upgraded {
			a.logLine("upgraded: %s %s %s → %s", it.Source, it.Name, it.Installed, it.Target)
		}
		for _, it := range sum.failed {
			a.logLine("failed: %s %s %s → %s", it.Source, it.Name, it.Installed, it.Target)
		}
		a.logLine("upgrade: %d upgraded, %d failed, %d held (%s), %d command(s) failed, problems: %s", len(sum.upgraded), len(sum.failed), sum.held, strings.Join(held, " "), failed, strings.Join(problems, "; "))
		headline, body := sum.text()
		fmt.Fprintf(a.stdout, "\n%s. %s\n", headline, body)
		if notify {
			a.notify(headline, body)
		}
	}
	if failed > 0 {
		return exitf(1, "%d command(s) failed", failed)
	}
	return nil
}
