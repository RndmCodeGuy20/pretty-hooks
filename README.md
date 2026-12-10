# pretty-hooks

pretty-hooks runs project checks before `git commit` and `git push`.
It shows the result of each step.

## Installation

Install the tool:

```sh
go install github.com/RndmCodeGuy20/pretty-hooks@latest
```

Without a Go toolchain, download the archive for your system from the
releases page. Archives follow this pattern:

```text
pretty-hooks_<version>_<os>_<arch>.tar.gz
```

Example: `pretty-hooks_0.2.1_darwin_arm64.tar.gz`.
Each archive holds both the `pretty-hooks` and the `ph` binary.

Optional: add a short name:

```sh
alias ph=pretty-hooks
```

## First Use

Go to the root of the project. Run this command:

```sh
pretty-hooks init --preset go
```

This command creates `.pretty-hooks.yml` and installs the git hooks.
Use `--preset node` for Node.js projects.
Use `--preset minimal` for an empty file.

## Configuration

Edit `.pretty-hooks.yml` to change the steps. Example:

```yaml
hooks:
  pre-push:
    steps:
      - name: build
        run: go build ./...
      - name: test
        run: go test -count=1 ./...
```

Rules:

- Steps run in sequence. The run stops at the first failure.
- `only_if_changed` limits a step to commits that change matching files.
  It applies to `pre-commit` only.
- `{staged_files}` expands to the quoted staged file list.
- Output uses color on a terminal. Output is plain text in pipes and CI systems.

## Named Workflows

Define a sequence once and run it from your terminal, a Git hook, or CI.

```yaml
workflows:
  verify:
    steps:
      - name: vet
        run: go vet ./...
      - name: test
        run: go test ./...
hooks:
  pre-push:
    workflow: verify
```

Run `pretty-hooks workflow run verify` from your terminal or add `--ci` for
GitHub Actions output. Run `pretty-hooks init` to install the configured
hook. A hook can define inline `steps` or reference one `workflow`.
The `hooks` section is optional for standalone workflows.

Direct runs use the working tree and run every step unless it is skipped
or cached. `only_if_changed` filters steps in pre-commit. Steps that use
`{staged_files}` need the pre-commit entry point. With `--fix`, direct runs
can repair files in the working tree while leaving staging to you.

Use `pretty-hooks stats --hook workflow:verify` to view timing history for
direct runs of `verify`.

## Parallel Groups

Steps with the same `group` run at the same time:

```yaml
- { name: lint, run: npm run lint, group: fast }
- { name: vet, run: go vet ./..., group: fast }
- { name: test, run: go test ./... }
```

Groups run in sequence. A failed group stops the run.
Steps in a group all run, and each line of output carries the step name.

## Repair Failures

A step can declare a `fix` command:

```yaml
- name: gofmt
  run: test -z "$(gofmt -l .)" || exit 1
  fix: gofmt -w {staged_files}
  only_if_changed: ["*.go"]
```

Run with `--fix` (or `PH_FIX=1`). On failure, the tool runs the fix
command, re-stages the repaired files, and runs the step one more time.
The tool never unstages files.

## Test Staged Content Only

Unstaged edits change what steps test. Set `stash` on `pre-commit`:

```yaml
hooks:
  pre-commit:
    stash: true
    steps:
      - name: test
        run: go test ./...
```

The tool hides unstaged changes while steps run, then restores them.
It restores them also when a step fails. Untracked files stay in place.
If a repair overlaps an unstaged edit and Git cannot apply it, the run fails
and keeps the stash for recovery.

## Skip Unchanged Steps

A step with `cache` skips when its inputs did not change since the last
passing run:

```yaml
- name: vet
  run: go vet ./...
  cache: true
  cache_inputs: ["*.go"]
```

Inputs default to `only_if_changed`. Entries live under `.git/ph-cache`
and never get committed. Failures never cache. `--no-cache` bypasses
reads and writes.

## Use in CI

The same config runs in CI systems. The tool detects `GITHUB_ACTIONS`
and switches to plain log output with collapsible groups and file
annotations. Force the mode with `--ci`:

```yaml
- run: pretty-hooks run pre-push --ci
```

## Commands

- `pretty-hooks run pre-push` runs the steps for a hook.
- `pretty-hooks run pre-push --skip test` skips a step.
- `pretty-hooks doctor` checks the setup: installed shims, required
  binaries, and linter version parity with CI workflows.
- `pretty-hooks stats` shows step timing history: runs, averages, failures.
  History lives under `.git` and never gets committed.
- `pretty-hooks upgrade` updates the binary to the latest release.
- `HOOKS_OFF=1` skips all hooks. Use it only when the tool blocks urgent work.
- `git push --no-verify` bypasses the hooks.

## Presets

`init --preset` accepts `go`, `node`, `hygiene`, or `minimal`.
The hygiene preset checks commit message format, conflict markers,
large files, and secrets. The file is yours after scaffolding.

## License

MIT. Refer to LICENSE.
