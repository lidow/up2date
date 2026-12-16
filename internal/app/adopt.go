package app

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// adoptStep moves one app into Homebrew: adopt in place (direct download) or replace (App Store copy
// to the Trash, then install the cask).
type adoptStep struct {
	row   appRow
	kind  string // adopt | replace
	argv  []string
	skip  string
	named bool
}

func (a *app) running(bundle string) bool {
	_, code, _ := a.runner.Run("pgrep", "-f", filepath.Join(bundle, "Contents", "MacOS")+"/")
	return code == 0
}

// nameMatches reports whether a name the user typed selects the app: the full app name, its leading
// words ("alfred" for "Alfred 5"), the cask token, or the token without its @ suffix ("alfred@5").
func nameMatches(r appRow, name string) bool {
	app := strings.ToLower(r.App)
	base, _, _ := strings.Cut(r.Cask, "@")
	return name == app || strings.HasPrefix(app, name+" ") || name == r.Cask || name == base
}

func (a *app) adoptPlan(rows []appRow, only map[string]bool) []adoptStep {
	var steps []adoptStep
	for _, r := range rows {
		if r.Cask == "" || r.Duplicate != "" || (r.Source != "other" && r.Source != "app-store") {
			continue
		}
		named := false
		for name := range only {
			if nameMatches(r, name) {
				named, only[name] = true, true
			}
		}
		if len(only) > 0 && !named {
			continue
		}
		s := adoptStep{row: r, named: named, kind: "adopt", argv: []string{"brew", "install", "--cask", "--adopt", r.Cask}}
		if r.Source == "app-store" {
			s.kind, s.argv = "replace", []string{"brew", "install", "--cask", r.Cask}
		}
		switch {
		case r.NameMatch && !named:
			s.skip = "cask matched by name only; check `brew info --cask " + r.Cask + "`, then name the app to include it"
		case a.running(r.Path):
			s.skip = "running; quit it first"
		}
		steps = append(steps, s)
	}
	return steps
}

func (a *app) cmdAdopt(args []string) error {
	apply := false
	only := map[string]bool{}
	for _, arg := range args {
		if arg == "--apply" {
			apply = true
			continue
		}
		if strings.HasPrefix(arg, "--") {
			return exitf(2, "adopt: unknown option %s", arg)
		}
		only[strings.ToLower(arg)] = false
	}
	rows, err := a.appRows()
	if err != nil {
		return exitf(1, "%v", err)
	}
	steps := a.adoptPlan(rows, only)
	var unknown []string
	for name, found := range only {
		if !found {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return exitf(2, "adopt: no movable app matches %s; run `up2date adopt` for the list", strings.Join(unknown, ", "))
	}
	if len(steps) == 0 {
		fmt.Fprintln(a.stdout, "nothing to move: every app with a cask is already in Homebrew")
		return nil
	}
	trash := filepath.Join(a.home, ".Trash")
	failed := 0
	for _, s := range steps {
		label := fmt.Sprintf("%-22s %-8s %s", s.row.App, s.kind, strings.Join(s.argv, " "))
		if s.kind == "replace" {
			label = fmt.Sprintf("%-22s %-8s App Store copy → Trash; %s (sign in again)", s.row.App, s.kind, strings.Join(s.argv, " "))
		}
		if s.skip != "" {
			fmt.Fprintf(a.stdout, "skip  %s — %s\n", label, s.skip)
			continue
		}
		if !apply {
			fmt.Fprintf(a.stdout, "plan  %s\n", label)
			continue
		}
		fmt.Fprintf(a.stdout, "+     %s\n", label)
		if s.kind == "replace" {
			dest := filepath.Join(trash, fmt.Sprintf("%s (App Store %s).app", s.row.App, time.Now().Format("2006-01-02")))
			if err := a.trash(s.row.Path, dest); err != nil {
				failed++
				fmt.Fprintf(a.stderr, "%s: %s: move to Trash failed (%v); skipped\n", name, s.row.App, err)
				a.logLine("adopt %s: move to Trash failed: %v", s.row.App, err)
				continue
			}
			a.logLine("adopt %s: App Store copy moved to the Trash", s.row.App)
		}
		code, err := a.runner.Stream(nil, s.argv[0], s.argv[1:]...)
		a.logLine("adopt %s: %s → exit %d", s.row.App, strings.Join(s.argv, " "), code)
		if err != nil || code != 0 {
			failed++
			fmt.Fprintf(a.stderr, "%s: %s failed (exit %d)\n", name, strings.Join(s.argv, " "), code)
			if s.kind == "replace" {
				fmt.Fprintf(a.stderr, "%s: the App Store copy of %s is in the Trash; put it back from there\n", name, s.row.App)
			}
		}
	}
	if !apply {
		fmt.Fprintln(a.stdout, "\nRun `up2date adopt --apply` (optionally with app names) to do it. Adopted apps that update themselves keep doing so.")
	}
	if failed > 0 {
		return exitf(1, "%d app(s) failed", failed)
	}
	return nil
}

// trash moves an app to the Trash. App Store apps are owned by root, so a plain rename is refused; the
// Finder then does it and asks for the user's password in a dialog.
func (a *app) trash(path, dest string) error {
	err := os.Rename(path, dest)
	if err == nil || !errors.Is(err, fs.ErrPermission) {
		return err
	}
	fmt.Fprintf(a.stdout, "      %s is owned by root; the Finder moves it to the Trash and asks for your password\n", filepath.Base(path))
	script := fmt.Sprintf(`tell application "Finder" to delete (POSIX file %q as alias)`, path)
	out, code, _ := a.runner.Run("osascript", "-e", script)
	if code != 0 {
		return fmt.Errorf("the Finder refused: %s", strings.TrimSpace(out))
	}
	return nil
}
