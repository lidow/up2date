package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const agentLabel = "io.github.lidow.up2date"

func (a *app) plistPath() string {
	return filepath.Join(a.home, "Library", "LaunchAgents", agentLabel+".plist")
}

// agentTools are the commands a scheduled run starts; launchd gives an agent a bare PATH, so the
// folders they live in at install time are written into the agent.
var agentTools = []string{"brew", "gh", "npm", "osascript"}

// agentPath is the PATH of the launchd agent: the folder of every tool found, then the system folders.
func agentPath(lookPath func(string) (string, error)) string {
	seen := map[string]bool{}
	var dirs []string
	add := func(dir string) {
		if dir != "" && !seen[dir] {
			seen[dir] = true
			dirs = append(dirs, dir)
		}
	}
	for _, tool := range agentTools {
		if p, err := lookPath(tool); err == nil {
			add(filepath.Dir(p))
		}
	}
	for _, dir := range []string{"/usr/local/bin", "/usr/bin", "/bin", "/usr/sbin", "/sbin"} {
		add(dir)
	}
	return strings.Join(dirs, ":")
}

var cellarRE = regexp.MustCompile(`^(.*)/Cellar/([^/]+)/[^/]+/bin/([^/]+)$`)

// stableExe maps a binary inside a Homebrew keg (Cellar/<formula>/<version>/bin) to its opt path,
// which survives upgrades; any other path is returned as it is.
func stableExe(exe string) string {
	if m := cellarRE.FindStringSubmatch(exe); m != nil {
		return filepath.Join(m[1], "opt", m[2], "bin", m[3])
	}
	return exe
}

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

func agentPlist(exe, path, log string) string {
	var days strings.Builder
	for wd := 1; wd <= 5; wd++ {
		fmt.Fprintf(&days, "\t\t<dict><key>Weekday</key><integer>%d</integer><key>Hour</key><integer>8</integer><key>Minute</key><integer>0</integer></dict>\n", wd)
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>%s</string>
	<key>ProgramArguments</key>
	<array><string>%s</string><string>upgrade</string><string>--notify</string></array>
	<key>StartCalendarInterval</key>
	<array>
%s	</array>
	<key>EnvironmentVariables</key>
	<dict><key>PATH</key><string>%s</string></dict>
	<key>StandardOutPath</key><string>%s</string>
	<key>StandardErrorPath</key><string>%s</string>
</dict>
</plist>
`, agentLabel, xmlEscape(exe), days.String(), xmlEscape(path), xmlEscape(log), xmlEscape(log))
}

func (a *app) cmdSchedule(args []string) error {
	if len(args) != 1 {
		return exitf(2, "usage: up2date schedule install|remove|status")
	}
	target := "gui/" + strconv.Itoa(os.Getuid())
	switch args[0] {
	case "install":
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		exe = stableExe(exe)
		_ = os.MkdirAll(filepath.Dir(a.plistPath()), 0o755)
		_ = os.MkdirAll(filepath.Dir(a.logPath()), 0o755)
		if err := os.WriteFile(a.plistPath(), []byte(agentPlist(exe, agentPath(exec.LookPath), a.logPath())), 0o644); err != nil {
			return err
		}
		_, _, _ = a.runner.Run("launchctl", "bootout", target+"/"+agentLabel)
		if out, code, err := a.runner.Run("launchctl", "bootstrap", target, a.plistPath()); err != nil || code != 0 {
			return exitf(1, "launchctl bootstrap failed: %s", strings.TrimSpace(out))
		}
		fmt.Fprintf(a.stdout, "installed %s: Monday to Friday 08:00, %s upgrade --notify\n", agentLabel, exe)
	case "remove":
		_, _, _ = a.runner.Run("launchctl", "bootout", target+"/"+agentLabel)
		_ = os.Remove(a.plistPath())
		fmt.Fprintf(a.stdout, "removed %s\n", agentLabel)
	case "status":
		if _, code, _ := a.runner.Run("launchctl", "print", target+"/"+agentLabel); code != 0 {
			fmt.Fprintf(a.stdout, "%s: not loaded\n", agentLabel)
			return exitf(1, "")
		}
		fmt.Fprintf(a.stdout, "%s: loaded (%s)\n", agentLabel, a.plistPath())
	default:
		return exitf(2, "schedule: unknown action %s", args[0])
	}
	return nil
}
