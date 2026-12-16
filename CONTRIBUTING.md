# Contributing

Thanks for helping. Bug reports, questions, documentation fixes and code are all welcome.

## Before you start

- Search the [issues](https://github.com/lidow/up2date/issues) first.
- For a new feature or a change in behavior, open an issue to discuss it before writing code. Small fixes can go straight to a pull request.
- `up2date` installs software on people's Macs without asking. Two rules follow from that: no change may make a version eligible earlier than the cooldown allows, and when something is unknown (no publish date, an unreadable answer) the package is held, not upgraded.

## Development setup

- macOS and Go 1.26 or later. `brew install go golangci-lint` covers the tooling.
- `make build` builds `./up2date`; `make install` puts it in `~/.local/bin`.
- `make test` runs the unit tests and `go vet`. The tests never run `brew`, `npm`, `pip`, `gh`, `launchctl` or `osascript` and never use the network: every command goes through the `Runner` interface and every HTTP request through `Fetcher` (`internal/app/exec.go`), and the tests inject fakes. Keep it that way.
- `make lint` runs golangci-lint with the repository configuration. `make vuln` runs govulncheck.
- To try a change on your Mac without changing anything: `./up2date check` and `./up2date upgrade --dry-run`.

## Pull requests

1. Fork, create a branch from `main`. `main` is protected: changes arrive only through pull requests with green CI (tests on Linux, golangci-lint, govulncheck; a macOS test run reports but does not block), squash-merged.
2. Add or update tests for what you change. A new rule gets a test that shows a package held and a package upgraded.
3. Run `make check` (format, vet, lint, test) locally.
4. Use a Conventional Commit title (`feat:`, `fix:`, `docs:` …): the changelog and the version come from it ([docs/releasing.md](docs/releasing.md)).
5. Open the pull request against `main`. The template asks what you tested on which macOS version; please fill it in, because CI has no outdated packages to upgrade.

Commits use [Conventional Commits](https://www.conventionalcommits.org/) (`feat:`, `fix:`, `docs:`, `test:`, `chore:`); pull requests are squash-merged, so the pull request title becomes the commit. Keep it under 72 characters.

## Style

- Standard `gofmt` formatting, no exceptions.
- Standard library first. The only dependency is the TOML parser; adding another needs a reason in the pull request.
- No cgo.
- Every command is printed before it runs and logged with its exit code.
- Error messages tell the user what to do next (`run: up2date holidays refresh`).
- Documentation is plain language: short sentences, one idea each, no jargon the README has not explained.

## Reporting a security issue

Please do not open a public issue. See [SECURITY.md](SECURITY.md).

## License

By contributing you agree that your contributions are licensed under the [MIT License](LICENSE).
