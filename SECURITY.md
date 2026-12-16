# Security policy

`up2date` decides which software versions are installed on your Mac and runs the package managers that install them. A bug here can install a release earlier than you wanted, or run a command you did not expect. Reports are welcome and taken seriously.

## Supported versions

The latest release on the `main` branch. Older tags receive no fixes.

## Reporting a vulnerability

Use GitHub's private vulnerability reporting: open the repository's **Security** tab and choose **Report a vulnerability**. Do not open a public issue for anything that could install a version before its cooldown ended, run a command the user did not see, or make `up2date` trust a publish date an attacker controls.

Include the macOS version, the `up2date` version (`up2date version`), your config without the generated holiday block, and the exact steps. You will get an acknowledgement within 7 days and a fix or a workaround as soon as one exists; the advisory is published with the release that fixes it.

## What the tool does on your Mac

- It runs `brew`, `npm`, `pip`, `gh`, `launchctl`, `pkgutil`, `plutil`, `pgrep` and `osascript` as you. It never calls `sudo` and never reads or stores a password. A Homebrew cask that installs a package may ask for your password itself; under the schedule, where no terminal exists, such an upgrade fails and is reported as failed.
- `up2date upgrade` prints every command before it runs and logs it with its exit code.
- `up2date adopt --apply` is the only verb that removes something: it moves the App Store copy of an app to the Trash before it installs the cask. For apps owned by the system it asks the Finder to do so, and the Finder asks for your password.
- The schedule is a launchd **user** agent without privileges.
- Files: `~/.config/up2date/` (config), `~/Library/Logs/up2date/` (log), `~/Library/LaunchAgents/io.github.lidow.up2date.plist`, and bottles in Homebrew's own cache.
- Network: GitHub's API through `gh`, the npm registry through `npm`, `pypi.org` and `formulae.brew.sh` over HTTPS, and whatever Homebrew, npm and pip download. No telemetry. The list is in [docs/how-it-works.md](docs/how-it-works.md#network-access).

## What the cooldown does and does not protect against

The cooldown keeps a release away from your Mac for its first working days, the period in which most broken or malicious releases are found and withdrawn. It does not inspect what a package does, and it does not help against a bad release that stays unnoticed for longer than the cooldown. Publish dates come from GitHub, the npm registry and pypi.org; `up2date` trusts them.

## Automated checks

Every pull request runs `go vet`, golangci-lint, `govulncheck` and CodeQL. Dependabot opens pull requests for Go modules and GitHub Actions weekly. OpenSSF Scorecard runs weekly on `main`.
