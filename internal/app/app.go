// Package app implements the up2date command: the verbs, the sources (Homebrew, npm, pip), the
// cooldown rule, the app report and the launchd schedule.
package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/BurntSushi/toml"
)

// name is the binary, the config folder and the log folder.
const name = "up2date"

// version is the release stamp Run receives; the User-Agent and the generated holiday block carry it.
var version = "dev"

const usage = `up2date — upgrade software only after a cooldown in working days

Usage:
  up2date check [--json] [--update]          outdated packages, publish dates, what would be upgraded or held
  up2date upgrade [--dry-run] [--notify]     brew update, then upgrade every eligible package
  up2date apps [--json]                      apps in /Applications: source, self-updates, Homebrew cask to adopt
  up2date adopt [--apply] [app...]           move apps into Homebrew casks (default: show the plan)
  up2date schedule install|remove|status     launchd agent: upgrade --notify, Monday to Friday 08:00
  up2date holidays [refresh [--years Y,Y]]   upcoming non-working days; refresh regenerates US, GB, FR, DE, NL, BG
  up2date version

A version is eligible once cooldown_workdays (default 3) Monday-to-Friday days have passed since it was
published; Homebrew dates come from the tap's GitHub history (gh), npm and PyPI from their registries.
Config: ~/.config/up2date/config.toml (cooldown_workdays, holidays, hold, pythons, [[holiday]] table).
Holidays in any of the six countries do not count as working days; up2date warns when none is upcoming.
Exit codes: 0 ok · 1 a command failed · 2 usage or config error
`

type exitError struct {
	code int
	msg  string
}

func (e *exitError) Error() string { return e.msg }

func exitf(code int, format string, a ...any) error {
	return &exitError{code: code, msg: fmt.Sprintf(format, a...)}
}

// Config is ~/.config/up2date/config.toml; every key is optional.
type Config struct {
	CooldownWorkdays int       `toml:"cooldown_workdays"`
	Holidays         []string  `toml:"holidays"`
	Hold             []string  `toml:"hold"`
	Pythons          []string  `toml:"pythons"`
	Holiday          []Holiday `toml:"holiday"`
}

type app struct {
	runner Runner
	fetch  Fetcher
	now    func() time.Time
	home   string
	cfg    Config
	holds  map[string]string // package name -> reason
	// kegLinks and bottleFiles feed the dependent check; tests inject fakes, nil switches it off.
	kegLinks    func(formula string) []libRef
	bottleFiles func(formula string) (map[string]bool, bool)
	prefix      string
	stdout      io.Writer
	stderr      io.Writer
	dryRun      bool
	logFile     string
}

// Run executes one up2date command line and returns the process exit code.
func Run(args []string, stdout, stderr io.Writer, ver string) int {
	if ver != "" {
		version = ver
	}
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "--help", "-h", "help":
		fmt.Fprint(stdout, usage)
		return 0
	case "version", "--version":
		fmt.Fprintln(stdout, name, version)
		return 0
	}
	home, _ := os.UserHomeDir()
	a := &app{runner: execRunner{}, fetch: httpFetch, now: time.Now, home: home, stdout: stdout, stderr: stderr}
	a.kegLinks, a.bottleFiles = a.machoLinks, a.fetchedBottleFiles
	return a.exit(a.dispatch(args))
}

func (a *app) exit(err error) int {
	if err == nil {
		return 0
	}
	var ee *exitError
	if errors.As(err, &ee) {
		if ee.msg != "" {
			fmt.Fprintln(a.stderr, name+":", ee.msg)
		}
		return ee.code
	}
	fmt.Fprintln(a.stderr, name+":", err)
	return 1
}

func (a *app) dispatch(args []string) error {
	if err := a.loadConfig(); err != nil {
		if args[0] == "upgrade" && slices.Contains(args[1:], "--notify") {
			a.notify("Did not run", err.Error())
		}
		return exitf(2, "%v", err)
	}
	switch args[0] {
	case "check":
		return a.cmdCheck(args[1:])
	case "upgrade":
		return a.cmdUpgrade(args[1:])
	case "apps":
		return a.cmdApps(args[1:])
	case "schedule":
		return a.cmdSchedule(args[1:])
	case "holidays":
		return a.cmdHolidays(args[1:])
	case "adopt":
		return a.cmdAdopt(args[1:])
	}
	return exitf(2, "unknown verb %s\n%s", args[0], usage)
}

func (a *app) loadConfig() error {
	a.cfg = Config{CooldownWorkdays: 3}
	path := a.configPath()
	if _, err := os.Stat(path); err == nil {
		if _, err := toml.DecodeFile(path, &a.cfg); err != nil {
			return fmt.Errorf("config %s: %w", path, err)
		}
	}
	if a.cfg.CooldownWorkdays < 1 {
		a.cfg.CooldownWorkdays = 3
	}
	a.holds = map[string]string{}
	for _, h := range a.cfg.Hold {
		a.holds[h] = "hold in config"
	}
	return nil
}

func (a *app) configPath() string { return filepath.Join(a.home, ".config", name, "config.toml") }

func (a *app) logPath() string {
	if a.logFile != "" {
		return a.logFile
	}
	return filepath.Join(a.home, "Library", "Logs", name, name+".log")
}

// logLine appends one line to the log (rotated at 1 MB); a log that cannot be written is ignored.
func (a *app) logLine(format string, args ...any) {
	if a.home == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(a.logPath()), 0o755)
	if st, err := os.Stat(a.logPath()); err == nil && st.Size() > 1<<20 {
		_ = os.Rename(a.logPath(), a.logPath()+".1")
	}
	f, err := os.OpenFile(a.logPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
}
