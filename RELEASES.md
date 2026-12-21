# Release notes

Release notes for `gtms`, newest version first.

These notes are published in the `gtms-cli` repository and linked from each
GitHub Release from v0.3.3 onward. Full documentation is in `USER-GUIDE.md`;
install instructions are in `README.md`.

---

## v0.4.2

Runs. Name a run when you execute, read it back later, and compare two runs side by side. GTMS also records who or what ran each test, and can record results from a JUnit XML file.

**Changes**

- `--run <name>` on `gtms execute` and `gtms prime` names a run. `gtms status --run <name>` reads it back, and `--no-run` reads the results recorded with no run name.
- `gtms compare <run-a> <run-b>` lines up two runs and shows where they differ (`--all` shows every pair), with what ran each side and, when known, who. A new starter skill, `gtms-compare`, builds a side-by-side page from it.
- `gtms import <file> --framework <name> --run <name>` records results from a JUnit XML file, for test cases that are already linked to a test.
- `gtms show <tc-id>` prints a test case spec; `--path` gives its file and `--json` its fields.
- `gtms status` labels each result by its source: `[manual]`, `[agent]` or the framework. `gtms status` and `gtms map` can filter with `--framework agent` or `--framework manual`. The execution record identifies who ran the test, the commit, and the version of the spec or the test file, when known.
- A recorded manual result keeps a copy of its result file as evidence. The read views tell a filled-in result from a recorded one, and mark a result whose spec changed afterwards. `gtms prime <tc-id> --env <name>` stamps the environment, which `gtms execute` records.
- Triage notes are kept per run: `gtms triage <tc-id> --run <name> --value <value>` writes one, and `gtms triage --list --run <name>` or `gtms triage --list --no-run` lists them.
- `gtms init` records the project's preset, so a bare `gtms init --force` refreshes it. `--force` and `--demo` merge `gtms.config` instead of replacing it.
- A manual result file with invalid steps or evidence fields is refused before an execute task is created. On a bats or playwright project, `gtms create` and `gtms status` suggest automating a test case that is not yet linked or primed. Fixed: crashes reading YAML merge keys, and cycles in a manual result file; a BATS test read as a skip because of a word in its title.

**Upgrading**

- Run `gtms init --force` to refresh the starter skills and the scaffolded scripts, then copy a refreshed skill again if you installed it into your agent's own skills folder. For a file the refresh can upgrade, GTMS keeps your edits and puts the shipped version beside it as a `.gtms-new` file; for BATS, apply the classifier's changes before the runner's.
- Scripts and CI: a single `gtms execute <tc-id>` now exits non-zero when the test fails or errors, and the `Next:` hints of `status`, `gaps` and `map` have moved to standard error. JSON has new keys.
- Changed meanings: `--framework manual` no longer includes results an agent recorded (use `--framework agent`), and a script framework no longer shows manual results. In the plain `status` and `gaps` summaries `manual_recorded` counts only results confirmed as recorded, and `manual_coverage` has new values. `git_dirty` no longer counts changes in the folders GTMS writes its results and records into; an uncommitted link record still counts.
- Custom adapters: on execute GTMS now owns `run`, `completed`, `environment` and `executed_by` in the result contract, and on prime `run` and `environment`; write `executed_at` for when a test ran. Rename any framework called `agent`, and any execute adapter called `import-junit`, before upgrading.
- Commit each new `*.manual-result.yaml` copy under `gtms/execution/` with its execution record, and edit a stamped result file in place so that it keeps its run and environment. The committed execution record now names who ran the test: the first non-blank of `--executed-by`, `GTMS_EXECUTED_BY` and your git `user.name`, and no name when there is none. Do not use an older `gtms` on a project that holds the new triage notes.

**Known limitations**

- An import records no commit, no environment and no name for who ran the tests.
- The by-run views (`--run`, `--no-run`) and `gtms compare` show neither the changed-spec mark nor whether a manual result is filled in or recorded, and one execution record GTMS cannot read stops them.
- A passing BATS test whose title itself contains a space and then `# skip`, at its end or before another space, is still read as a skip.

---

## v0.4.1

Enhanced execution evidence, clearer refusals and stricter filesystem boundaries. Script-only wiring
drift is now relaxed by default, and a new navigation skill helps with large test-case collections.

**Changes**

- `gtms execute` accepts a changed automation script when the spec is unchanged; opt back into refusal with `execute.on-script-change: refuse`.
- The four manual execute adapters are manual-only and synchronous. Tier 2 execute adapters must
  leave a usable terminal result; missing, unreadable or invalid results are errors.
- Atomic handoff I/O rejects unsafe links, special files and paths outside the project. Reporting
  and cleanup still show safe partial results, but exit non-zero.
- Bounded YAML alias keys prevent reader hangs. `init` and `create` also refuse links and junctions that escape their allowed boundary.
- Forced init saves a named config backup and refreshes supported unedited assets. Fresh BATS
  projects get a runnable skeleton, and `gtms-okf-index` adds safe index-building guidance.
- Execute refusals include recovery steps. Bulk output distinguishes passed, failed, errored,
  skipped and not-run test cases, and refused cases make the command exit non-zero.

**Upgrading**

- For the manual execute adapters, remove non-manual framework flags, configure `framework: manual` and use `mode: sync`.
- On Windows, remove `GODEBUG=winsymlink=1` if it was set. Use `gtms init --force --preset
  <preset>` (or `--demo`) to add missing starter skills and refresh supported unedited assets.

**Known limitations**

- An exhausted result-write failure can leave a readable pass that affects a later skip. Run
  `gtms reset <tc-id>` and re-run, or use `--force` in bulk.
- Filesystems without directory fsync refuse durable handoff writes rather than claiming success.

---

## v0.4.0

A new test case spec format, `test-case/v2`. Every spec now starts with a
versioned header, and GTMS reads only specs that carry it. This release breaks
existing projects: convert your specs before you use it.

**Changes**

- Every test case spec opens with `gtms_schema: "test-case/v2"`,
  `type: Test Case Spec` and `test_type`. The test category moves from `type`
  to `test_type`, keeping its value.
- The format is GTMS's profile of the Open Knowledge Format (OKF) v0.2, so each
  spec GTMS creates is also a valid OKF concept. The full definition is in
  `USER-GUIDE.md`, "GTMS test case OKF profile".
- A spec without the header is refused, never guessed at. The error names the
  file and the exact line to add.
- `gtms create` rejects adapter output with an old, partial or unreadable header,
  or with no `test_case_id`, instead of listing it by filename.
- `gtms status`, `map`, `gaps` and `triage --list` find test cases by the ID
  inside each spec. A duplicated ID or an unreadable spec is left out, named on
  stderr, and the command exits 1. Asked about one such test case directly,
  `status`, `map` and `triage --list` refuse it.
- Adapters see the category as `GTMS_TEST_TYPE`; `GTMS_TC_TYPE` is gone.
- Release binaries need macOS 12 or later, or Linux kernel 3.2 or later.
  Building from source needs Go 1.26.

**Upgrading**

- Commit or back up your project first, then convert your specs as described in
  `USER-GUIDE.md` under "Converting test case specs from an earlier version",
  by hand or with an AI coding agent, and run `gtms link --refresh <folder> -r`.
- Scripts and CI that run the read commands may now see exit 1 until duplicate
  or unreadable specs are fixed.
- Need help migrating? Contact us through www.TestManagement.com.

**Known limitations**

- Editing an automation script marks every test case wired to it stale; run
  `gtms link --refresh <folder>` after a deliberate edit. A bulk
  `gtms execute` that skips stale test cases still exits 0, so check its output
  in CI.
- A test-case ID pasted with a trailing non-breaking space is reported as an
  invalid folder name. Delete the character and retry.

---

## v0.3.3

Configurable triage. You define what a failure can be classified as, GTMS
records it and shows it back, and it never acts on your behalf. Plus honest
outcomes from Playwright runs and from adapter result contracts.

**Changes**

- Triage values are yours. A `triage:` block in `gtms.config` lists the keys a
  classification may use; `gtms init` scaffolds six, and a project with no
  block gets those same defaults. Classify with
  `gtms triage <test-case-id> --value <key>`, optionally `--summary` and
  `--defect`, and `--resolve` once it is dealt with.
- A classification is a record, not an action. Nothing is queued, no spec is
  edited, no result changes. One git-tracked YAML record per test case and
  framework lands under `gtms/triage/`, holding a snapshot of what it classified.
- Read it back with `gtms triage --show` and `--list`, which takes a folder or
  a test-case ID, filters by value, and prints JSON. `gtms status --show-triage`
  adds triage to the dashboard, `--triage <value>` filters to it, and
  `gtms gaps` counts triaged against untriaged. Status output without the flag
  is unchanged.
- Results recorded through the built-in `manual` framework can be classified
  too. Having no wiring record, they were invisible to triage before.
- `--automation-wrong`, `--test-wrong` and `--app-wrong` are gone. All three
  names remain valid values, so classify with `--value` instead.
- The shipped Playwright runner reads Playwright's JSON report instead of the
  exit code. A run where every test skipped is recorded as skipped, not passed,
  and a missing or malformed report is an error rather than a test outcome.
  Node must be installed alongside `npx`.
- The BATS and Playwright runners `gtms init` ships write their log block as
  `log: |2`. The old form let YAML infer the indent from your tool's first
  output line, so ordinary indented output could make the contract unreadable.
- An adapter result contract GTMS cannot use is an error, never a pass. Invalid
  YAML, missing or unreadable all record `status: error`.

**Upgrading**

- Re-run any Playwright suite that reported a pass while skipping everything.
  Those passes were never evidence of a passing test.
- `gtms init --force --preset bats` or `--preset playwright` upgrades a shipped
  runner you have not edited. An edited one is left alone and the current
  version written beside it as `.gtms-new` to merge.

**Known limitations**

- A test-case ID pasted with a trailing non-breaking space is reported as an
  invalid folder name. The character is invisible; delete it and retry.

---

## v0.3.2

Reliability and usability. Fixes from the first v0.3.1 field install, both
v0.3.1 known issues closed, and a destructive write removed from `gtms triage`.
No new commands.

**Changes**

- `gtms delete` keeps your test scripts by default. `--force-artefact-deletion`
  removes them -- and even then, a script still referenced by a test case
  outside what you are deleting is kept.
- Folder arguments behave identically across every folder-aware command: mixed
  case, either separator, trailing separator, folder-qualified test case IDs.
  Closes both known issues shipped with v0.3.1.
- `gtms triage --test-wrong` no longer rewrites your test case spec. Decisions
  append to `gtms/triage-history/<test-case-id>.md`, and `--defect` is recorded
  there rather than printed and forgotten.
- `gtms link --refresh --dry-run` previews a refresh at any scope without
  writing anything.
- Git problems are diagnosed precisely, including a repository that exists but
  cannot be used from the current shell -- where GTMS no longer suggests a
  `git init` that would make things worse.
- `gtms init` handles a repository with no origin remote instead of recording a
  placeholder URL. HTTPS remote inference also fixed.
- `gtms automate` against a manual preset names both ways forward instead of
  dead-ending.
- A manual failure no longer shows a pass icon, and a stale error no longer
  hides a newer manual result.

**Docs.** User guide, adapter guide and the built-in `gtms agent` cheat sheet
refreshed together. New: worked adapter architectures under
`reference/adapter-architectures/`, taken from real installs.

**Known limitations**

- Triage decisions are recorded but nothing reads them back yet, and a later
  passing run does not clear or flag an earlier decision. Fixed in v0.3.3.
- Test case IDs are unique per folder, not across your whole tree. If the same
  ID exists in two folders, `gtms delete` on one folder also deletes the
  other's spec. Check for duplicates first; `--dry-run` lists what would go.
