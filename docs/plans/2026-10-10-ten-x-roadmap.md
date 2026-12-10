# pretty-hooks 10x Roadmap Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Implement eight independent increments that take pretty-hooks from MVP to the last-mile-before-CI standard: fewer round trips, faster red-to-green, zero maintenance.

**Architecture:** All increments extend the existing pipeline (config → runner → render → CLI) with optional YAML keys and flags. Every increment ships independently behind no feature flags because every addition is backward compatible: existing configs behave exactly as today.

**Tech Stack:** Go, stdlib-first. Existing deps only (lipgloss, yaml.v3, x/term). A new dependency needs written justification in the task.

## Global Constraints

- Single multi-call binary. No new binaries, no daemons.
- Fail-fast between sequential steps stays the default. No `--no-fail-fast` flag.
- No per-framework test-output parsing. One narrow exception: Phase 6 annotation regex.
- User-facing copy follows ASD STE100. No slang, no filler.
- Never modify the user's shell rc files. Never touch files outside the repo except `.git/`.
- Steps run via `sh -c`. Linux and darwin, amd64 and arm64.
- New YAML keys are always optional. Old configs keep working unchanged.
- Tag a minor version after each merged phase (`v0.2.0` …).

---

## File Map

Existing files and what each phase touches:

- `main.go` — CLI dispatch. Phases 1 (flag), 2, 4 (flag), 5, 6 (flag/env), 7, 8.
- `internal/config/config.go` — `Step` struct, validation. Phases 1, 3, 4.
- `internal/config/presets.go` — scaffold templates. Phase 8.
- `internal/runner/runner.go` — execution core. Phases 1, 2, 3, 4, 6.
- `internal/render/render.go` — output. Phases 3 (mutex), 4 (cached status), 6 (CI mode).
- `internal/initcmd/init.go` — shims. Phase 8 (all config hooks).
- New: `internal/cache/cache.go` (4), `internal/doctor/doctor.go` (5), `internal/stats/stats.go` (7), `internal/upgrade/upgrade.go` (8).

---

## Phase 1: --fix Mode and {staged_files}

**Goal:** A failing format step repairs the files, re-stages them, and re-runs once.

**Design (locked):**

- `Step` gains `fix: string` (command, optional).
- `{staged_files}` expands in `run` and `fix` to the step's file list: staged files filtered by `only_if_changed` when set, else all staged files. Each path is shell-quoted (single quotes, embedded quotes escaped).
- Trigger: step fails AND (`--fix` flag OR `PH_FIX=1`) AND `step.fix != ""`.
- Fix flow: record staged set S0 before fix. Run fix command (streamed, dimmed). Re-add each expanded path that still exists on disk. Re-run the step exactly once. Second failure ends the run (no loops).
- Restage rule: only `git add`, never unstage. Files the fix touched outside the expanded list stay as they are.

### Task 1.1: Placeholder expansion and quoting

**Files:**
- Modify: `internal/runner/runner.go` (add `expandPlaceholders`, `shellQuote`)
- Test: `internal/runner/runner_test.go`

**Interfaces:**
- Consumes: `Options.Staged []string`, `Step.OnlyIfChanged []string`
- Produces: `expandPlaceholders(cmd string, s Step, staged []string) string`

- [ ] **Step 1: Write the failing test**

```go
func TestExpandPlaceholders(t *testing.T) {
	s := config.Step{Name: "x", Run: "gofmt -l {staged_files}", OnlyIfChanged: []string{"*.go"}}
	got := expandPlaceholders(s.Run, s, []string{"a.go", "docs/b.md", "o'Brien.go"})
	want := "gofmt -l 'a.go' 'o'Brien.go'"
	_ = want
	if got != "gofmt -l 'a.go' 'o'\\''Brien.go'" {
		t.Errorf("got %q", got)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/runner/ -run TestExpandPlaceholders -v`
Expected: FAIL with "undefined: expandPlaceholders"

- [ ] **Step 3: Write minimal implementation**

```go
// expandPlaceholders replaces {staged_files} with the shell-quoted file list:
// staged files filtered by OnlyIfChanged when set, else all staged files.
func expandPlaceholders(cmd string, s Step, staged []string) string {
	if !strings.Contains(cmd, "{staged_files}") {
		return cmd
	}
	var kept []string
	for _, f := range staged {
		if len(s.OnlyIfChanged) == 0 || matchAny(s.OnlyIfChanged, []string{f}) {
			kept = append(kept, shellQuote(f))
		}
	}
	return strings.ReplaceAll(cmd, "{staged_files}", strings.Join(kept, " "))
}

// shellQuote wraps s in single quotes for sh.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}
```

Add `"strings"` to the imports of `internal/runner/runner.go`.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/runner/ -run TestExpandPlaceholders -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/runner/runner.go internal/runner/runner_test.go
git commit -m "feat: expand {staged_files} with shell quoting"
```

### Task 1.2: Fix flow with single re-run

**Files:**
- Modify: `internal/runner/runner.go` (fix execution in `Run`, restage helper)
- Modify: `internal/config/config.go` (add `Fix string` field)
- Test: `internal/runner/runner_test.go`

**Interfaces:**
- Consumes: `expandPlaceholders` from Task 1.1
- Produces: `Run` honors `Options.Fix bool`; restage is internal

- [ ] **Step 1: Write the failing test**

```go
func TestFixRepairsAndReruns(t *testing.T) {
	dir := t.TempDir()
	flag := filepath.Join(dir, "dirty.txt")
	os.WriteFile(flag, []byte("dirty\n"), 0o644)
	var sb strings.Builder
	r := render.New(&sb)
	steps := []config.Step{{
		Name: "fmt",
		Run:  "test ! -f dirty.txt",
		Fix:  "rm dirty.txt",
	}}
	results, err := Run(steps, r, &sb, Options{RootDir: dir, Fix: true})
	if err != nil {
		t.Fatalf("expected recovery, got %v", err)
	}
	if len(results) != 1 || results[0].Status != render.Pass {
		t.Fatalf("got %+v", results)
	}
	if _, statErr := os.Stat(flag); !os.IsNotExist(statErr) {
		t.Error("fix did not remove the file")
	}
}
```

Fix flow implementation: on step failure with `opts.Fix && s.Fix != ""`, run the expanded fix command through the same streaming path, re-add expanded paths that exist (`git add -- <paths>` in RootDir), then execute the step once more. Record the second result. Return the second failure if it fails again.

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/runner/ -run TestFixRepairsAndReruns -v`
Expected: FAIL (no Fix field, no fix flow)

- [ ] **Step 3: Write minimal implementation** (config field, `Options.Fix`, fix branch in `Run`, `restage` helper using `git add --`)
- [ ] **Step 4: Run full package tests**

Run: `go test -count=1 ./...`
Expected: all PASS

- [ ] **Step 5: Commit**

```bash
git add internal/config/config.go internal/runner/runner.go internal/runner/runner_test.go
git commit -m "feat: --fix repairs files, re-stages, and re-runs once"
```

### Task 1.3: CLI flag, env, docs, e2e

**Files:**
- Modify: `main.go` (`--fix` flag, `PH_FIX=1` env, `Options.Fix` wiring, usage text)
- Modify: `README.md` (fix section, STE100 wording)

- [ ] Add `--fix` to the manual arg parser in `cmdRun` (same pattern as `--skip`), plus `fix := fixFlag || os.Getenv("PH_FIX") == "1"`. Update usage line.
- [ ] Document: flag, env, single-retry rule, restage-only rule.
- [ ] E2E in a scratch repo: stage a gofmt-dirty `.go` file with a `fix: gofmt -w {staged_files}` step. `ph run pre-commit` fails. `ph run pre-commit --fix` passes, file is formatted, file is still staged.
- [ ] Commit: `git commit -m "feat: --fix flag and PH_FIX env"`

**Acceptance for Phase 1:** the e2e above passes; `go test -count=1 ./...` green; README documents the feature.

---

## Phase 2: Stash-Unstaged Mode

**Goal:** Pre-commit tests what is staged, not what is in the worktree.

**Design (locked):**

- Hook-level key: `stash: true` under a hook in YAML (`hooks.pre-commit.stash`). Default false. Only meaningful for pre-commit; ignored elsewhere.
- Flow in `Run` (new `Options.Stash bool`, set by main only for pre-commit): if `git status --porcelain` shows unstaged modifications to tracked files, run `git stash push --keep-index -m "pretty-hooks"`. Execute steps. Pop the stash on every exit path. If `git stash pop` conflicts, keep the stash, print recovery instructions (`git stash list`, `git checkout --theirs …` guidance), exit 1. A failed pop never deletes user work.
- Untracked files are ignored (tracked-only stash). Document this.
- If the tree is clean, skip stash entirely (no-op, no output beyond normal).

### Tasks

- [ ] Task 2.1: `stashPushIfDirty(root) (didStash bool, err error)` + `stashPop(root) error` helpers in `internal/runner/stash.go`. Tests use a scratch git repo (`git init`, commit a file, modify without staging): push hides unstaged change, pop restores it. Test the conflict path by committing a conflicting change mid-stash? Simpler: test pop-failure surfacing by popping twice (second pop reports no stash — assert error propagates, not success). Commit.
- [ ] Task 2.2: Wire `Options.Stash` through `Run` with pop-on-all-paths (success, step failure, --fix path). Test: failing step still restores unstaged change. Commit.
- [ ] Task 2.3: Config `Stash bool` on `Hook`, main sets it for pre-commit only, README documents tracked-only rule. E2E: staged fix + unstaged change; step asserts staged content only; unstaged change intact afterwards. Commit.

**Acceptance:** e2e above; failure-path restore proven by test.

---

## Phase 3: Parallel Step Groups

**Goal:** Independent steps run concurrently; groups stay ordered and fail-fast.

**Design (locked):**

- `Step` gains `group: string` (optional). Consecutive steps sharing a group run concurrently. A step without a group is a group of one. Groups execute in listed order; a failed group stops the run (first `FailedError` returned).
- Within a group: run-all (every step runs, all failures collected and reported).
- Output: live stream with per-step label prefix `name │ line`. Implement in runner (`emit` closure prefixes); no render signature changes.
- Thread safety: add `sync.Mutex` to `render.Renderer`, lock in `println`. One-line-per-`Fprintln` writes stay intact.
- No worker pool: one goroutine per step in the group. Groups are small by construction.

### Tasks

- [ ] Task 3.1: Renderer mutex. Test: concurrent `StepLine` calls produce whole lines (no interleave). Commit.
- [ ] Task 3.2: Group execution in `Run`: partition consecutive equal-group steps, run group members with `sync.WaitGroup`, preserve result order, collect all group failures, stop before next group on failure. Tests: (a) two slow steps in one group overlap in time (measure: total < sum, generous margins); (b) group failure prevents next group; (c) results stay in listed order. Commit.
- [ ] Task 3.3: Label-prefixed streaming + README (group semantics, run-all-within-group rule). E2E with a YAML using groups. Commit.

**Acceptance:** timing test proves overlap; ordering and fail-fast tests green.

---

## Phase 4: Content-Hash Step Cache

**Goal:** Steps whose inputs are unchanged since the last green run are skipped.

**Design (locked):**

- `Step` gains `cache: true` and optional `cache_inputs: [globs]` (same matching rules as `only_if_changed`). If `cache: true` with no inputs and no `only_if_changed`, warn once and run normally (never silently cache everything).
- New `internal/cache/cache.go`: `Key(run, workdir, env, fileHashes) string` (sha256 hex). Inputs resolved against `git ls-files` filtered by the globs. Store `.git/ph-cache/<hook>/<sanitized-step-name>.json` as `{hash, at}`. Atomic write (temp file + rename). Only passing results are stored; failures are never cached.
- Hit behavior: new `render.Cached` status; summary prints `N cached` alongside passed/failed/skipped. `--no-cache` flag bypasses read and write.
- Env participates in the hash (sorted `k=v`). Command string participates. Workdir participates.

### Tasks

- [ ] Task 4.1: `internal/cache/cache.go` with key computation, load/store, atomic write. Unit tests: determinism, command-change invalidates, file-change invalidates, corrupt cache file treated as miss. Commit.
- [ ] Task 4.2: Runner integration (`Options.NoCache`, cache lookup before exec, store after pass, `Cached` result). Render: `Cached` status + summary count. Tests: second identical run skips; failing step never caches (run twice, both execute). Commit.
- [ ] Task 4.3: `--no-cache` flag, README (inputs rule, storage location, warn-without-inputs rule). E2E: run twice, second run shows cached. Commit.

**Acceptance:** e2e shows cache hit on repeat; invalidation tests green.

---

## Phase 5: Doctor (Environment and Pin Parity)

**Goal:** `ph doctor` catches the class of outage that broke golem CI (linter version skew) before push.

**Design (locked):**

- New command `ph doctor [--config PATH]`. Table output, one row per check: ok / warn / fail. Exit 1 on any fail, 0 otherwise.
- Checks: (1) config loads and validates; (2) shims installed for every hook in config and contain the marker; (3) first-token binary resolution for step commands, skipping shell builtins `{sh, echo, cd, test, command, git}` and compound commands (if the first token contains a space/special char, skip the check); (4) golangci-lint pin parity — only when a step references `golangci-lint` or a workflow uses the action: parse `.github/workflows/*.yml` minimally for `golangci/golangci-lint-action` `with.version`, compare major version against local `golangci-lint version` output. Mismatch is a fail. No workflows directory: skip with note.
- Warnings never fail the exit code. Only fails do.

### Tasks

- [ ] Task 5.1: `internal/doctor/doctor.go` with check interface `{Name() string, Run() (level, detail)}`. Unit tests per check using fixture directories (valid/invalid configs, marker/non-marker shims, skew/matching workflow pins). Commit.
- [ ] Task 5.2: CLI wiring + README. E2E: fixture repo with skew produces fail + exit 1; healthy repo exits 0. Commit.

**Acceptance:** skew fixture fails loudly; healthy fixture passes.

---

## Phase 6: CI Annotations Mode

**Goal:** The same config renders natively in GitHub Actions logs.

**Design (locked):**

- Auto-enable when `GITHUB_ACTIONS == "true"`, or `--ci` flag. Renderer holds `ci bool`.
- In CI mode: `StepBegin` emits `::group::<name> — <cmd>`; `StepOK`/`StepFail`/`StepSkipped` emit `::endgroup::` first (group always closes, all paths). No color (ASCII profile forced). Summary stays plain.
- Annotation regex on failing-step output lines only: `^([^:\s]+\.(go|js|ts|tsx|jsx|py|rb|java|tf)):(\d+):?\d*:?\s*(.*)$` emits `::error file=<p>,line=<n>::<msg>`. This is the single sanctioned parsing exception; it emits annotations, never decoration.
- README documents the "same config locally and in CI" snippet.

### Tasks

- [ ] Task 6.1: CI renderer mode + regex unit tests (Go vet line, tsc line, non-matching line stays silent). Commit.
- [ ] Task 6.2: Runner integration (all close paths emit endgroup), auto-detect env, `--ci` flag. E2E with `GITHUB_ACTIONS=true` asserting markers and no ANSI bytes. Commit.

**Acceptance:** e2e output contains balanced groups and correct `::error` lines.

---

## Phase 7: Timing and Failure Stats

**Goal:** Data on which steps are slow and which fail, per clone.

**Design (locked):**

- After each run, append one JSON line per step to `.git/ph-stats.jsonl`: `{hook, step, ms, status, at}`. If the file exceeds 2500 lines, trim to the last 2000 on write.
- `ph stats [--hook NAME]`: plain-text table `STEP  RUNS  AVG  MAX  FAILS`, sorted by avg descending. No new dependencies (hand-aligned columns).
- Stats writing never fails a run: errors are swallowed with a warning.

### Tasks

- [ ] Task 7.1: `internal/stats/stats.go` (append, trim, aggregate). Unit tests on fixture logs. Commit.
- [ ] Task 7.2: Runner hook-in (best-effort write), `stats` command, README. E2E: run twice, `ph stats` shows 2 runs. Commit.

**Acceptance:** counts and averages correct on fixture data.

---

## Phase 8: Self-Update and Hygiene Presets

**Goal:** painless upgrades and team-hygiene templates.

**Design (locked):**

- `ph upgrade`: refuse on `dev` builds. GET `https://api.github.com/repos/RndmCodeGuy20/pretty-hooks/releases/latest`, compare semver with build version. Select asset `pretty-hooks_<ver>_<Os>_<Arch>.tar.gz` with `Os` mapped (`linux`→`Linux`, `darwin`→`Darwin`), arch as-is. Download to temp, extract (stdlib `archive/tar` + `compress/gzip`), `chmod +x`, rename current binary to `.bak`, move new into place, remove `.bak`; any error restores `.bak`. Prerequisite: a published release with goreleaser assets must exist — cut `v0.1.0` first (manual task below).
- Init change: install shims for **every hook key present in the written config**, not just pre-commit/pre-push. This is what unlocks `commit-msg` presets.
- Hook-arg passthrough: shims append `"$@"`; main exports `PH_NARGS` and `PH_ARG_0..N` to step environments.
- `hygiene` preset: `commit-msg` conventional-commit check (`head -n1 "$PH_ARG_0" | grep -Eq '^(feat|fix|docs|chore|refactor|test|ci|perf|revert)(\(.*\))?(!)?: .'`), pre-commit conflict-marker guard (`git diff --cached -G'^(<{7}|={7}|>{7}|\\|{7})' --name-only` fails when output non-empty), large-file guard (fail over 5MB staged), gitleaks step with graceful-skip when absent. All thresholds live in the rendered file, editable by the repo.

### Tasks

- [ ] Task 8.0 (manual): cut release `v0.1.0` (tag + `goreleaser release`, needs `GITHUB_TOKEN`). Record the asset names; they pin the upgrade mapping test.
- [ ] Task 8.1: upgrade command with unit-tested version compare and asset selection; network path tested manually once. Commit.
- [ ] Task 8.2: init installs all config hooks + arg passthrough env. Test: config with `commit-msg` yields three shims; `PH_ARG_0` reaches the step. Commit.
- [ ] Task 8.3: hygiene preset + validity test (add to `TestPresetsParse` loop — it picks up new presets automatically) + e2e of each guard. README documents the preset. Commit.

**Acceptance:** `ph upgrade` dry-path tested; hygiene guards proven in scratch repos.

---

## Self-Review

1. **Spec coverage:** generic runner untouched (all features shell-level) — yes. Lip Gloss built-in, no gum dependency — yes, untouched. YAML customisation extended only with optional keys — yes. Binary+init distribution extended by upgrade — yes. Fail-fast default preserved; Phase 3 keeps it between groups — yes. No test parsing except Phase 6 annotation exception, documented — yes. STE100 copy required per task docs step — yes.
2. **Placeholder scan:** no TBD/TODO/later items above; every task names files, interfaces, tests, acceptance.
3. **Type consistency:** `Options` grows `Fix`, `Stash`, `NoCache` across phases — additive, no renames. `Result.Status` gains `Cached` in Phase 4 — render and runner updated in the same phase. `PH_ARG_*` env defined once in Phase 8.

## Execution Handoff

Plan complete and saved to `docs/plans/2026-10-10-ten-x-roadmap.md`. Two execution options:

**1. Phase-by-phase inline (recommended)** — I execute Phase 1 now in this session, you review, we continue. Small diffs, you stay in control.

**2. Review first** — you read the doc, veto or reshape phases, then I start.

Which approach?

---

## Execution Notes (added during implementation, 2026-10-10)

- Phase 2: stash restore uses `git checkout stash@{0} -- .` plus `git stash drop`, not `git stash pop`. Plain pop merges and conflicts whenever unstaged edits overlap staged hunks, which `--keep-index` all but guarantees. Proven by a failing test during development.
- Phase 8: `init` keeps an existing config and only scaffolds when missing (`--force` overwrites). This doubles as the per-developer shim installer, so no separate `install` command was needed.
- Phase 8: conflict-marker guard uses `git grep --cached` (index content), not `git diff -G` (which matches removed lines and has regex-flavor pitfalls).
- All phases shipped with TDD tests, e2e proofs in scratch repos, and per-task commits. Released as v0.1.0.
