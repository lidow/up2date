# How up2date decides

`up2date check` and `up2date upgrade` take the same steps: list what is outdated, find when each version was published, decide what is eligible. `upgrade` then runs the commands.

## Eligibility

A version is eligible on run date D when at least `cooldown_workdays` working days lie after its publish date, up to and including D. Working days are Monday to Friday, minus the holidays in the config. Dates are compared in your Mac's time zone. A version without a known publish date is never eligible.

## Homebrew

Homebrew's own data has no publish date, so `up2date` reads the history of the formula or cask file in its tap on GitHub: `gh api repos/<tap repository>/commits?path=<file>`. The tap `homebrew/core` is the repository `Homebrew/homebrew-core`; a tap `user/name` is `user/homebrew-name`.

- The publish date is the date of the newest commit whose subject starts with `<name> <version>`. That is how homebrew-core and homebrew-cask record a version.
- If no commit matches (a revision bump, or a tap with other commit subjects), the date of the newest commit that touched the file is used. It is the same day or later than the real one, so the wait can only get longer.
- When `gh` is missing, not signed in, or GitHub does not answer, the package is held with `no publish date`.

Homebrew installs only its current version, and `brew upgrade` upgrades outdated dependencies along with a formula. So:

1. A formula or cask is upgraded only when its current version is eligible.
2. A formula also waits while an outdated formula it depends on, directly or through other formulae, is not eligible. `check` names the dependency: `waits on dependency <name>`.
3. A formula waits when its new version removes a library file that a held formula still loads. Homebrew would not rebuild the held formula, and it would stop starting. `check` says `would break held <name>: <file> is gone in <version>`. To find out, `up2date` reads the libraries the held formula's binaries load and lists the files in the new version's bottle, which it downloads into Homebrew's cache (`brew fetch`; `brew upgrade` reuses the download).
4. Formulae pinned with `brew pin` and packages under `hold` in the config are never upgraded.
5. When Homebrew's current version is lower than the installed one, `up2date` looks at the reason:
   - **Homebrew moved the formula down on purpose**, for example to a long-term support line (`openssl@3` from 3.6 to 3.5). Homebrew raises the formula's version scheme when it does that, and `brew outdated` then lists the higher installed version as outdated. `up2date` follows like for any other new version, after the cooldown, and the note says `Homebrew moved <name> to a lower version on purpose (version scheme N)`.
   - **Anything else**: a formula without a raised version scheme, or a cask (a cask has no version scheme; the app may have updated itself past the cask). The package is held with the note `latest is lower than installed; upgrade by hand`.

`up2date` runs one `brew upgrade --formula …` and one `brew upgrade --cask …` with these settings:

| Setting | Why |
|---|---|
| `HOMEBREW_NO_AUTO_UPDATE=1` | `up2date` already ran `brew update`; the decision must match what is installed |
| `HOMEBREW_NO_INSTALLED_DEPENDENTS_CHECK=1` | stops Homebrew from also upgrading installed formulae that are not eligible |
| `HOMEBREW_NO_ASK=1` | no confirmation prompt, so a run by hand behaves like the scheduled one |

Casks that update themselves (`auto_updates`) are not listed by `brew outdated`, so the cooldown does not cover them. `up2date apps` shows which ones they are.

## npm

`npm ls -g` lists the global packages and `npm view <package> time dist-tags` gives every version with its publish time. `up2date` installs the newest stable version that is above the installed one, not above `latest`, and eligible: `npm install -g <package>@<version>`. Pre-releases (a version with a `-` suffix) are never picked.

## pip

`up2date` looks at the Pythons installed from python.org (`/Library/Frameworks/Python.framework/Versions/*/bin/python3`), or at the ones under `pythons` in the config. `pip list --outdated` lists the packages, and the pypi.org JSON API gives the upload time of every release. Yanked files and pre-releases are skipped.

For each Python, one `pip install --upgrade` names every outdated package:

- `name<=version` for a package with an eligible version, where the version is the newest eligible one;
- `name==installed` for a held package, so pip cannot upgrade it as a side effect.

An upper bound instead of an exact pin lets pip's resolver settle on an older version when another package requires it (for example `botocore` requiring `python-dateutil<3`).

Before it shows or runs anything, `up2date` asks pip what that install would do (`pip install --dry-run --report -`, which changes nothing):

- **pip would keep the installed version.** The package is shown as held, and the note names the installed package that does not allow the newer version, read from `pip inspect`:

  ```
  pip  python-dateutil  2.9.0.post0  4.0.0  2026-11-01  hold  botocore 1.44.23 requires python-dateutil<3.0.0,>=2.1
  ```

- **pip would settle on an older version.** That version is installed only when it is old enough itself; otherwise the package is held and the note says which version pip would pick and when it becomes eligible.

Requirements that apply only to an optional extra are ignored when the note is written. When pip cannot give a preview (a pip older than 22.2, or no network), the rows stay as computed and pip decides during the upgrade. After the install, `up2date` reads `pip list` again: a package pip kept at the installed version is counted as held, not as upgraded.

## The run summary

Each upgrade command carries the packages it upgrades. After the commands ran, every eligible package is either upgraded or failed:

- The command exited 0: its packages are upgraded.
- An `npm install` or `pip install` failed: its packages failed.
- A `brew upgrade` failed: Homebrew may have upgraded some packages before it stopped. `up2date` runs `brew outdated` again; packages still listed failed, the others are upgraded.

A failing source does not stop the run: the next source still runs, and the exit code is 1. `upgrade` prints the summary, writes one log line per upgraded and per failed package, and with `--notify` sends exactly one notification.

## Apps

`up2date apps` scans `/Applications` and, for each app, checks:

- an App Store receipt inside the bundle (`Contents/_MASReceipt`);
- whether an installed cask owns the app (its `app` artifact, or the installer receipt of a pkg cask);
- a Sparkle update feed in the app's `Info.plist` (`SUFeedURL`), which means the app updates itself;
- which cask in Homebrew's catalog (`formulae.brew.sh/api/cask.json`) installs an app bundle of the same name. If none does, a cask whose name matches the app's name is offered as a name-only match.

## Network access

| To | Through | What |
|---|---|---|
| api.github.com | `gh api` | commit history of formula and cask files in public taps |
| registry.npmjs.org | `npm view` | versions and publish times |
| pypi.org | HTTPS GET | release upload times |
| formulae.brew.sh | HTTPS GET | the cask catalog (`apps`, `adopt`) |
| Homebrew's download hosts | `brew update`, `brew fetch`, `brew upgrade` | what Homebrew itself downloads |

Nothing about your Mac is sent anywhere, beyond what these tools send in a normal request.
