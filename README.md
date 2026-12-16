# up2date

**Keep the software on your Mac up to date, a few working days behind the newest release.**

`up2date` is a small macOS command-line tool that upgrades your Homebrew formulae and casks, your global npm packages and your global pip packages, but installs a version only after it has been public for at least 3 working days. If a release is broken or compromised, other people and the security scanners have time to find it before it reaches your Mac.

```
$ up2date check
SOURCE  PACKAGE     INSTALLED  LATEST     PUBLISHED   ACTION            NOTE
brew    awscli      2.43.5     2.43.6     2026-12-09  upgrade → 2.43.6
brew    git         2.56.0     2.56.1     2026-12-15  hold              cooldown: published 2026-12-15, eligible Fri 2026-12-18
brew    node        26.14.0    26.15.0    2026-12-08  hold              waits on dependency simdjson
cask    firefox     158.0      158.0.1    2026-12-10  upgrade → 158.0.1
npm     typescript  6.1.2      6.1.4      2026-12-15  upgrade → 6.1.3   latest published 2026-12-15, eligible Fri 2026-12-18
pip     boto3       1.44.21    1.45.1     2026-12-15  hold              cooldown: published 2026-12-15, eligible Fri 2026-12-18

6 outdated: 3 eligible (published ≥ 3 working days ago), 3 held.
```

## What it does

| Rule | Why |
|---|---|
| **A version waits 3 working days** before it is installed | Most bad releases are noticed, yanked or fixed within days. A release from Monday is installed on Thursday. A release from Thursday or Friday waits over the weekend. |
| **Weekends and public holidays do not count** | Fewer people look at new releases on those days, so the wait gets longer, never shorter. |
| **A version without a known publish date is never installed** | No date, no proof of age. `check` says so and you decide. |
| **npm and pip get the newest version that is old enough** | Both registries keep every release, so `up2date` installs an older one when the newest is too fresh. |
| **Homebrew waits as a whole** | Homebrew installs only its current version. A formula waits until that version is old enough, and until every outdated dependency it needs is old enough too. |
| **Nothing breaks what stays behind** | A library is not upgraded while a held formula still links the file the new version removes. |
| **One run every workday morning** | `up2date schedule install` adds a launchd agent. Each run ends with one notification that says what was upgraded, what failed and what is held. |
| **Apps move into Homebrew** | `up2date apps` shows which apps a Homebrew cask can take over, and `up2date adopt` moves them, so they follow the same rule. |

The tool only drives what is already on your Mac: `brew`, `npm`, `pip`, `gh`, `launchd` and `osascript`. It stores nothing except a log. No telemetry.

## Install

Homebrew tap (Apple silicon and Intel):

```sh
brew install lidow/tap/up2date
gh auth login          # once; Homebrew publish dates are read through the GitHub CLI
```

### Homebrew tap trust

Since Homebrew 6.0, formulae from taps outside Homebrew itself load only after you trust them, because a formula is Ruby code that runs with your user's privileges ([Tap Trust](https://docs.brew.sh/Tap-Trust)).

- **Full name, as above.** `brew install lidow/tap/up2date` trusts exactly this formula and nothing else from the tap. Later `brew upgrade` runs keep working.
- **Short name.** If you tapped first and want `brew install up2date`, trust the formula yourself:

  ```sh
  brew tap lidow/tap
  brew trust --formula lidow/tap/up2date
  brew install up2date
  ```

- **Whole tap.** `brew trust lidow/tap` would also trust every formula added to the tap later. Trusting the single formula is the safer habit.

If Homebrew says it is "ignoring formulae … from these taps because tap trust is required" and lists `lidow/tap`, run `brew trust --formula lidow/tap/up2date`. To remove the trust: `brew untrust --formula lidow/tap/up2date`.

From source (Go 1.26 or later):

```sh
go install github.com/lidow/up2date/cmd/up2date@latest
```

Or clone the repository and run `make install`, which builds into `~/.local/bin`.

### What you need

| Tool | Needed for | Without it |
|---|---|---|
| [Homebrew](https://brew.sh) | formulae, casks, the app report | `up2date` reports a problem for the Homebrew source |
| [GitHub CLI](https://cli.github.com) (`gh`), signed in | publish dates of Homebrew formulae and casks | every Homebrew package is held with `no publish date` |
| npm | global npm packages | the npm source is reported as a problem and skipped |
| A [python.org](https://www.python.org/downloads/macos/) Python | global pip packages | nothing to do for pip |

## Quick start

```sh
up2date holidays refresh     # write this year's and next year's public holidays into the config
up2date check                # what is outdated, when it was published, what would happen
up2date upgrade --dry-run    # the exact commands, nothing changes
up2date upgrade              # brew update, then upgrade what is eligible
up2date schedule install     # do it Monday to Friday at 08:00, with a notification
```

`up2date upgrade` never asks you to confirm. Use `--dry-run` first if you want to see the commands.

### A shorter name (optional)

If you want to type `up` instead of `up2date`, add an alias to your shell. For zsh, the default shell on macOS:

```sh
echo 'alias up=up2date' >> ~/.zshrc
```

Open a new terminal, then `up check` runs `up2date check`. The alias exists only in your interactive shell: the scheduled run and scripts keep calling `up2date`. Skip this step if you use another command named `up`, for example the Homebrew formula `up` (Ultimate Plumber), because the alias hides it.

## Commands

| Command | What it does |
|---|---|
| `up2date check [--json] [--update]` | One row per outdated package: newest version, its publish date, and `upgrade → <version>` or `hold` with the reason. `--update` runs `brew update` first. |
| `up2date upgrade [--dry-run] [--notify]` | Runs `brew update`, then upgrades every eligible package. Prints each command before it runs. `--notify` sends one macOS notification with the summary. |
| `up2date schedule install\|remove\|status` | Manages the launchd agent that runs `up2date upgrade --notify` Monday to Friday at 08:00. |
| `up2date apps [--json]` | Every app in `/Applications`: where it came from, whether it updates itself, and the Homebrew cask that can take it over. |
| `up2date adopt [--apply] [app...]` | Moves apps into Homebrew casks. Without `--apply` it only shows the plan. |
| `up2date holidays [refresh [--years Y,Y]]` | Lists the upcoming holidays; `refresh` regenerates them. |
| `up2date version` | Prints the version. |

Exit codes: `0` ok, `1` a command failed, `2` usage or config error.

## How the cooldown counts

A version is eligible on the day when `cooldown_workdays` (default 3) working days have passed since its publish date. The publish day itself does not count.

| Published | Eligible | Days you wait |
|---|---|---|
| Monday | Thursday | 3 |
| Tuesday | Friday | 3 |
| Wednesday | Monday | 5 |
| Thursday | Tuesday | 5 |
| Friday | Wednesday | 5 |

A public holiday in between adds one more day.

Where the publish date comes from:

| Source | Publish date |
|---|---|
| Homebrew formulae and casks | The commit that brought the version into the tap on GitHub (`<name> <version>`), read with `gh api` |
| npm | The registry's publish time of each version (`npm view <package> time`) |
| pip | The upload time of the release's first file on pypi.org |

The details, including what happens with dependencies and with packages that pip cannot upgrade together, are in [docs/how-it-works.md](docs/how-it-works.md).

## Run it every workday

```sh
up2date schedule install    # Monday to Friday 08:00, with a notification
up2date schedule status
up2date schedule remove
```

If the Mac is asleep at 08:00, the run happens when it wakes. The log is `~/Library/Logs/up2date/up2date.log`, rotated at 1 MB.

Every scheduled run ends with one notification, also when there was nothing to do:

| You see | Meaning |
|---|---|
| **Upgraded 5, 3 held** and a list such as `awscli 2.43.6, git 2.56.1, +3 more` | These packages were upgraded. 3 newer versions are still waiting. |
| **Nothing to upgrade, 3 held** | Newer versions exist, but none is old enough yet. `up2date check` shows the dates. |
| **Nothing to upgrade**, `Everything is current.` | Nothing is outdated. |
| **Upgraded 4, 1 failed** and `Failed: npm.` | A command failed. The log has the details. |
| **Did not run** | The config file has an error. The message says which. |

If you miss the banner, the notification stays in Notification Center. A Focus mode can hide the banner.

The agent remembers where `brew`, `gh` and `npm` were when you ran `schedule install`. Run it again after you move one of them, for example after you switch to another Node.js version.

## Apps outside Homebrew

Apps you downloaded from a vendor's website or from the App Store update on their own schedule, outside the cooldown. Homebrew can take most of them over.

```sh
up2date apps                                  # the report
up2date adopt                                 # the plan
up2date adopt --apply                         # every app in the plan
up2date adopt --apply slack "microsoft word"  # only these
```

Name an app by its full name, its first word (`alfred` for Alfred 5) or its cask (`alfred@5`). A name that matches nothing stops `up2date adopt` with an error.

- **Apps you downloaded** are adopted in place (`brew install --cask --adopt`). The app and its settings stay.
- **App Store apps** cannot be adopted. `up2date adopt` moves the App Store copy to the Trash and installs the cask. The Finder asks for your password, because App Store apps belong to the system, and you sign in to the app again afterwards. If the install fails, put the app back from the Trash.
- **Running apps** are skipped. Quit them first.
- **Apps whose cask was matched only by name** are skipped until you name them. Check `brew info --cask <cask>` first.

Some apps keep updating themselves after the move (the `SELF-UPDATES` column). For those, the cooldown applies only when you turn the app's own updater off.

## Holidays

A public holiday in the United States, Great Britain, France, Germany, the Netherlands or Bulgaria does not count as a working day.

```sh
up2date holidays            # upcoming holidays
up2date holidays refresh    # regenerate this year and next
```

The dates are computed by rules in the code (Easter included), so a refresh needs no network. When no upcoming holiday is left in the config, `check`, `upgrade` and the notification show a warning. Run `up2date holidays refresh` once a year, for example in December. To count other days as non-working, list them under `holidays` in the config.

## Settings

`up2date` works without a config file. Create `~/.config/up2date/config.toml` to change something:

```toml
cooldown_workdays = 3
holidays = ["2026-12-31"]        # extra days that do not count
hold = ["npm", "python@3.13"]    # never upgraded
```

Packages you pinned with `brew pin` are never upgraded either. Every key is described in [docs/config.md](docs/config.md).

## What it does not do

- It does not upgrade macOS, App Store apps, or apps that have no Homebrew cask.
- It does not touch project dependencies (`package.json`, `requirements.txt`, lock files), only globally installed packages.
- It does not manage Homebrew's own Pythons with pip (Homebrew marks them as externally managed), `pipx` or `uv` tools.
- It does not install anything new and does not uninstall anything, except the App Store copy that `adopt` replaces.
- A package that releases more often than every 3 working days never becomes eligible through Homebrew. `check` shows it as held; upgrade it by hand when you trust the release.

## Uninstall

```sh
up2date schedule remove
brew uninstall up2date
rm -rf ~/.config/up2date ~/Library/Logs/up2date
```

## Development

```sh
make test     # go test, go vet
make lint     # golangci-lint
make vuln     # govulncheck
make build    # ./up2date
```

Unit tests never run `brew`, `npm`, `pip` or `gh` and never use the network: every command goes through the `Runner` interface, every HTTP request through `Fetcher`, and the tests inject fakes.

```
cmd/up2date/     entry point: version stamp, hands off to internal/app
internal/app/    verbs, sources (brew, npm, pip), cooldown, holidays, apps, schedule, summary
docs/            how it works, config reference, releasing
```

See [CONTRIBUTING.md](CONTRIBUTING.md). Releases are automatic: Conventional Commits on `main` drive the version and the changelog, and GitHub Actions publishes the release and updates the Homebrew formula. See [docs/releasing.md](docs/releasing.md).

## License

[MIT](LICENSE) © 2026 DevJestic.
