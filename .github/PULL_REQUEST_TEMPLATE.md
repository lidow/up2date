## What this changes

<!-- One or two sentences. Link the issue if there is one. -->

## How you tested it

- [ ] `make check` passes locally
- [ ] `up2date check` and `up2date upgrade --dry-run` on a real Mac show what you expect
- [ ] Tested on macOS version: <!-- for example 15.2 on a MacBook Pro M4 -->

## Checklist

- [ ] Every external command goes through `Runner` and every HTTP request through `Fetcher`, and a test covers the change with fakes
- [ ] No change makes a version eligible earlier than the cooldown allows
- [ ] The pull request title is a Conventional Commit (`feat: …`, `fix: …`); it becomes the changelog entry
- [ ] Documentation updated (README, `docs/`) if behavior changed
