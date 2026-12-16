package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"
)

const caskCatalogue = "https://formulae.brew.sh/api/cask.json"

// AppRow is one application bundle and how it could be kept current.
type AppRow struct {
	App         string `json:"app"`
	Version     string `json:"version"`
	Source      string `json:"source"`       // app-store | homebrew | other
	SelfUpdates string `json:"self_updates"` // sparkle | vendor | app-store | -
	Cask        string `json:"cask,omitempty"`
	NameMatch   bool   `json:"name_match,omitempty"` // cask found by name only, not by its bundle
	Path        string `json:"path"`
	Note        string `json:"note,omitempty"`
	Duplicate   string `json:"duplicate_of,omitempty"` // the app the same cask installed (Bartender 7.app for Bartender 5.app)
}

// pkgApps lists the top-level .app bundles an installer receipt put on disk.
func (a *app) pkgApps(id string) []string {
	out, code, err := a.runner.Run("pkgutil", "--files", id)
	if err != nil || code != 0 {
		return nil
	}
	var apps []string
	for _, f := range strings.Split(out, "\n") {
		if f = strings.TrimSpace(f); strings.HasSuffix(f, ".app") && !strings.Contains(strings.TrimSuffix(f, ".app"), ".app/") {
			apps = append(apps, filepath.Base(f))
		}
	}
	return apps
}

func (a *app) appBundles(dir string) []string {
	var list []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		switch {
		case strings.HasSuffix(e.Name(), ".app"):
			list = append(list, p)
		case e.IsDir() && e.Name() != "Utilities":
			sub, _ := filepath.Glob(filepath.Join(p, "*.app"))
			list = append(list, sub...)
		}
	}
	return list
}

func (a *app) plistValue(bundle, key string) string {
	out, code, err := a.runner.Run("plutil", "-extract", key, "raw", "-o", "-", filepath.Join(bundle, "Contents", "Info.plist"))
	if err != nil || code != 0 {
		return ""
	}
	return strings.TrimSpace(out)
}

func (a *app) appRows() ([]AppRow, error) {
	out, code, err := a.runner.Run("brew", "info", "--json=v2", "--installed")
	if err != nil || code != 0 {
		return nil, fmt.Errorf("brew info: %v", err)
	}
	var info brewInfo
	if err := json.Unmarshal([]byte(out), &info); err != nil {
		return nil, fmt.Errorf("brew info: %w", err)
	}
	installed := map[string]brewCask{}
	installedApp := map[string]string{} // cask token → an app it installed
	for _, c := range info.Casks {
		apps := c.apps()
		for _, id := range c.pkgIDs() { // pkg casks rarely name their app; the installer receipt does
			apps = append(apps, a.pkgApps(id)...)
		}
		for _, app := range apps {
			installed[app] = c
			if installedApp[c.Token] == "" {
				installedApp[c.Token] = app
			}
		}
	}
	body, err := a.fetch(caskCatalogue)
	if err != nil {
		return nil, fmt.Errorf("cask catalogue: %w", err)
	}
	var all []brewCask
	if err := json.Unmarshal(body, &all); err != nil {
		return nil, fmt.Errorf("cask catalogue: %w", err)
	}
	candidates := map[string][]brewCask{}
	byToken := map[string]brewCask{}
	for _, c := range all {
		if c.Disabled { // cannot be installed any more (e.g. chatgpt-atlas, discontinued upstream)
			continue
		}
		byToken[c.Token] = c
		for _, app := range c.apps() {
			candidates[app] = append(candidates[app], c)
		}
	}
	for app := range candidates {
		cs := candidates[app]
		want := slug(strings.TrimSuffix(app, ".app"))
		sort.SliceStable(cs, func(i, j int) bool { // the app's own name (microsoft-word), then plain tokens before @beta, …
			if ei, ej := cs[i].Token == want, cs[j].Token == want; ei != ej {
				return ei
			}
			ai, aj := strings.Contains(cs[i].Token, "@"), strings.Contains(cs[j].Token, "@")
			if ai != aj {
				return !ai
			}
			return cs[i].Token < cs[j].Token
		})
	}

	var rows []AppRow
	for _, b := range a.appBundles("/Applications") {
		name := filepath.Base(b)
		r := AppRow{App: strings.TrimSuffix(name, ".app"), Path: b, Version: a.plistValue(b, "CFBundleShortVersionString"), SelfUpdates: "-"}
		sparkle := a.plistValue(b, "SUFeedURL") != ""
		var match *brewCask
		byName := false
		if c, ok := byToken[slug(r.App)]; ok && len(candidates[name]) > 0 {
			match = &c // e.g. microsoft-word rather than the microsoft-office suite, which also deletes it
		} else if cs := candidates[name]; len(cs) > 0 {
			match = &cs[0]
		} else {
			for _, tok := range nameTokens(r.App) {
				if c, ok := byToken[tok]; ok {
					match, byName = &c, true
					break
				}
			}
		}
		if match != nil {
			r.Cask, r.NameMatch = match.Token, byName
		}
		switch {
		case isDir(filepath.Join(b, "Contents", "_MASReceipt")):
			r.Source, r.SelfUpdates = "app-store", "app-store"
			if match != nil {
				r.Note = "cask exists; moving means uninstalling the App Store copy and installing the cask"
			}
		case installed[name].Token != "":
			r.Source, r.Cask = "homebrew", installed[name].Token
			if installed[name].AutoUpdates {
				r.SelfUpdates = "vendor"
			}
		case strings.HasPrefix(b, "/Applications/Utilities") || strings.HasPrefix(a.plistValue(b, "CFBundleIdentifier"), "com.apple."):
			r.Source = "macos"
		default:
			r.Source = "other"
			if other := installedApp[r.Cask]; byName && other != "" {
				r.Duplicate = other
				r.Note = "older copy: cask " + r.Cask + " is installed as " + other + "; move this one to the Trash when you no longer need it"
			} else if match != nil {
				r.Note = "brew install --cask --adopt " + match.Token
				if byName {
					r.Note += " (matched by name only; check brew info --cask " + match.Token + ")"
				}
				if match.AutoUpdates {
					r.SelfUpdates = "vendor"
				}
			} else {
				r.Note = "no cask; vendor download"
			}
		}
		if sparkle {
			r.SelfUpdates = "sparkle"
		}
		rows = append(rows, r)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		o := map[string]int{"other": 0, "app-store": 1, "homebrew": 2, "macos": 3}
		if o[rows[i].Source] != o[rows[j].Source] {
			return o[rows[i].Source] < o[rows[j].Source]
		}
		return strings.ToLower(rows[i].App) < strings.ToLower(rows[j].App)
	})
	return rows, nil
}

func slug(s string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), " ", "-"))
}

// nameTokens are cask tokens an app could have when no cask lists its bundle: "Google Drive" →
// google-drive, google-drive-app; "Bartender 5" → also bartender.
func nameTokens(app string) []string {
	s := slug(app)
	list := []string{s, s + "-app"}
	if i := strings.LastIndexByte(s, '-'); i > 0 && isNum(s[i+1:]) {
		list = append(list, s[:i])
	}
	return list
}

func isDir(p string) bool { st, err := os.Stat(p); return err == nil && st.IsDir() }

func (a *app) cmdApps(args []string) error {
	asJSON := false
	for _, arg := range args {
		if arg != "--json" {
			return exitf(2, "apps: unknown option %s", arg)
		}
		asJSON = true
	}
	rows, err := a.appRows()
	if err != nil {
		return exitf(1, "%v", err)
	}
	if asJSON {
		b, _ := json.MarshalIndent(rows, "", "  ")
		fmt.Fprintln(a.stdout, string(b))
		return nil
	}
	tw := tabwriter.NewWriter(a.stdout, 2, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "APP\tVERSION\tSOURCE\tSELF-UPDATES\tCASK\tNOTE")
	adoptable := 0
	for _, r := range rows {
		if r.Source == "other" && r.Cask != "" {
			adoptable++
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", r.App, r.Version, r.Source, r.SelfUpdates, dash(r.Cask), r.Note)
	}
	tw.Flush()
	fmt.Fprintf(a.stdout, "\n%d app(s) installed outside Homebrew and the App Store have a cask (adopt keeps the app and its settings).\n", adoptable)
	return nil
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
