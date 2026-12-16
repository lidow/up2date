# AGENTS.md

Instructions for coding agents (Claude Code, Codex, Gemini CLI, Cursor, Copilot and others) that work on this repository. People should read [CONTRIBUTING.md](CONTRIBUTING.md); the rules are the same.

## What this project is

`up2date` is a macOS command-line tool in Go. It upgrades Homebrew formulae and casks, global npm packages and global pip packages, but only to versions that have been public for a number of working days (the cooldown). [README.md](README.md) is the user's view, [docs/how-it-works.md](docs/how-it-works.md) the rules, [docs/config.md](docs/config.md) the config.

## Layout

```
cmd/up2date/main.go      version stamp, calls app.Run
internal/app/app.go      Run, verb dispatch, config, log
internal/app/check.go    collect, check, plan (the upgrade commands), upgrade
internal/app/cooldown.go working days, eligibility, version comparison
internal/app/brew.go     Homebrew: outdated, publish dates from the tap's history, dependency rule
internal/app/dependents.go   hold a formula whose new version would break a held formula
internal/app/npm.go, pip.go  registries that can install an older version
internal/app/item.go     Item, picking the newest eligible version
internal/app/summary.go  run summary and the notification
internal/app/apps.go, adopt.go   app report, moving apps into casks
internal/app/holidays.go holiday rules for six countries, the generated config block
internal/app/schedule.go launchd agent
internal/app/exec.go     Runner (external commands) and Fetcher (HTTP)
```

## Commands

```sh
make test     # go vet and go test -race
make lint     # golangci-lint, the configuration CI uses
make check    # gofmt, test, lint: run before every pull request
make build    # ./up2date
./up2date check && ./up2date upgrade --dry-run   # try a change on a real Mac without changing it
```

## Rules

1. **Never earlier than the cooldown.** No change may make a version eligible sooner. When a fact is unknown (no publish date, a command that failed, JSON that does not parse), hold the package.
2. **Tests use fakes only.** External commands go through `Runner`, HTTP through `Fetcher`; tests inject fakes and never run `brew`, `npm`, `pip`, `gh`, `launchctl`, `osascript` or the network. Do not run `up2date upgrade` (without `--dry-run`), `up2date adopt --apply` or `up2date schedule install` on the user's Mac unless asked.
3. **Every behavior change has a test** and updates the documentation that describes it (README, `docs/`), in the same pull request.
4. **Standard library first.** The only dependency is `github.com/BurntSushi/toml`. No cgo.
5. **`main` is protected.** Work on a branch, open a pull request, wait for the required checks (Test (ubuntu-latest), golangci-lint, govulncheck; "Test on macOS" reports but is not required), squash-merge. Never push to `main`, never force-push a shared branch.
6. **Conventional Commits.** The pull request title becomes the commit and the changelog entry: `feat:` (minor), `fix:` (patch), `docs:`, `test:`, `chore:`, `ci:`. Do not edit `CHANGELOG.md`, `.release-please-manifest.json` or tags by hand; do not edit the formula in the tap. [docs/releasing.md](docs/releasing.md) explains the automation.
7. **Writing.** US English, plain language, short sentences. Documentation starts with the content. State only what the code does; when a fact is not known, say so instead of guessing.
8. **Names.** The copyright holder is DevJestic. No person's name and no other company's name appears in code, documentation, commits or releases.
9. **Secrets.** Never print, commit or log a token or key. The release secrets live only in the repository's Actions secrets.
